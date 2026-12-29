// stagegen turns Samurai Shodown II stage data into Ikemen stages.
//
// It reads the .BGR backgrounds and .WAV music from a copy of the game you
// supply. Nothing it reads or writes belongs in this repository: the game is
// still sold by SNK, so the conversion happens on your machine, the same way
// chargen handles characters.
//
//	stagegen -data "$GAME/DATA" -out ../../Ikemen-GO/stages/samsho2
//
// Then play one:
//
//	./Ikemen_GO_Linux -p1 jubei -p2 jubei2 -s samsho2/B001
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	data := flag.String("data", "", "the game's DATA directory")
	out := flag.String("out", "", "where to write the converted stages")
	snapshot := flag.Int("palette", 0, "which palette snapshot in GAME1.PRG to use, 0..5")
	withMusic := flag.Bool("music", false, "copy DATA/SND_*.WAV as stage music (they are character sound banks, not music: see copyMusic)")
	dumpOnly := flag.Bool("dump", false, "only write the backgrounds as PNG, no stage files")
	flag.Parse()

	if *data == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*data, *out, *snapshot, *withMusic, *dumpOnly); err != nil {
		fmt.Fprintf(os.Stderr, "stagegen: %v\n", err)
		os.Exit(1)
	}
}

func run(data, out string, snapshot int, withMusic, dumpOnly bool) error {
	prg, err := os.ReadFile(filepath.Join(data, "GAME1.PRG"))
	if err != nil {
		return fmt.Errorf("the palette lives in GAME1.PRG: %w", err)
	}
	pal, err := LoadPalette(prg, snapshot)
	if err != nil {
		return err
	}

	exe := loadExe(data)
	files, err := filepath.Glob(filepath.Join(data, "*.BGR"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no .BGR files in %s", data)
	}
	sort.Strings(files)

	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	music := map[string]string{}
	if withMusic && !dumpOnly {
		music, err = copyMusic(data, out)
		if err != nil {
			return err
		}
	}

	archives := map[string]*Archive{}
	home := map[uint16]string{} // record ID -> the file holding it
	var decoded, failed int
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		archive, err := Parse(raw)
		if err != nil {
			fmt.Printf("%-10s %v\n", base, err)
			failed++
			continue
		}
		archives[base] = archive
		for _, rec := range archive.Records {
			if _, ok := home[rec.ID]; !ok {
				home[rec.ID] = base
			}
		}
	}

	if dumpOnly {
		for _, path := range files {
			base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			archive := archives[base]
			if archive == nil {
				continue
			}
			for i, rec := range archive.Records {
				img, err := archive.Decode(rec, stagePalette(prg, exe, base, pal))
				if err != nil {
					fmt.Printf("%-10s layer %d: %v\n", base, i, err)
					failed++
					continue
				}
				if err := writePNG(filepath.Join(out, fmt.Sprintf("%s_%d_id%d.png", base, i, rec.ID)), img); err != nil {
					return err
				}
				decoded++
			}
		}
		fmt.Printf("\n%d layers decoded, %d failed\n", decoded, failed)
		return failure(failed)
	}

	if exe == nil {
		return fmt.Errorf("SAMURAI2.EXE is needed beside DATA: it holds the stage layouts")
	}
	decode := func(id uint16, base string) (*image.NRGBA, error) {
		archive := archives[home[id]]
		if archive == nil {
			return nil, fmt.Errorf("no .BGR file holds layer %d", id)
		}
		for _, rec := range archive.Records {
			if rec.ID == id {
				return archive.Decode(rec, stagePalette(prg, exe, base, pal))
			}
		}
		return nil, fmt.Errorf("no layer %d in %s", id, home[id])
	}

	stages := 0
	for n := 0; n < stagePalCount; n++ {
		layout, ok, err := LoadLayout(exe, n)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		base := fmt.Sprintf("B0%02X", n+1)
		layers, err := buildLayers(layout, func(id uint16) (*image.NRGBA, error) { return decode(id, base) })
		if err != nil {
			fmt.Printf("%-10s %v\n", base, err)
			failed++
			continue
		}
		if err := WriteStage(out, base, layers, StageOptions{Name: base, Music: music[base]}); err != nil {
			return err
		}
		fmt.Printf("%-10s main layer %d, far layer %d (mode %d)\n", base, layout.Main, layout.Far, layout.FarMode)
		stages++
	}
	fmt.Printf("\n%d stages written, %d failed\n", stages, failed)
	return failure(failed)
}

// buildLayers decodes a stage's planes, back to front. The far plane that
// only shows when zoomed out hangs in front of the scenery.
func buildLayers(l StageLayout, decode func(uint16) (*image.NRGBA, error)) ([]Layer, error) {
	main, err := decode(l.Main)
	if err != nil {
		return nil, err
	}
	if h := main.Bounds().Dy(); h != tilemapRows {
		return nil, fmt.Errorf("main layer %d is %d lines high, want %d", l.Main, h, tilemapRows)
	}
	layers := []Layer{{
		ID:    l.Main,
		Image: unwrap(main, mainFrom, mainRows),
		Y:     -(mainRestY + pictureTop) + mainFrom,
	}}
	if l.FarMode == farNone {
		return layers, nil
	}
	img, err := decode(l.Far)
	if err != nil {
		return nil, err
	}
	far := Layer{ID: l.Far, Image: img, Mode: l.FarMode, Y: l.FarY}
	if l.FarMode == farZoom {
		return append(layers, far), nil
	}
	return append([]Layer{far}, layers...), nil
}

// stagePalette is the stage's own palette RAM (stagepal.go), or the snapshot
// for the pictures that table does not cover.
func stagePalette(prg, exe []byte, base string, fallback *Palette) *Palette {
	if exe != nil {
		if p, ok := StagePalette(prg, exe, base); ok {
			return p
		}
	}
	return fallback
}

func writePNG(path string, img image.Image) error {
	fh, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(fh, img); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

func failure(n int) error {
	if n > 0 {
		return fmt.Errorf("%d failed", n)
	}
	return nil
}

// copyMusic puts the game's .WAV files beside the stages and returns, per stage
// base name, the path a .def should reference.
//
// These files are NOT music. SND_xx.WAV is character xx's sound bank (voices
// and effects, cut up by the SND_xx.PAT tables in the EXE; SND_17 holds the
// shared effects - see samgen's snd.go). The game's music is CD audio, played
// through MCI "cdaudio" (FUN_004d80c0): sound codes 0x21-0x47 select CD tracks
// 2-0x26 (FUN_004d8330). A copy of the game without its CD tracks has no music,
// so -music is off by default and only kept for comparison.
func copyMusic(data, out string) (map[string]string, error) {
	wavs, err := filepath.Glob(filepath.Join(data, "SND_*.WAV"))
	if err != nil {
		return nil, err
	}
	if len(wavs) == 0 {
		return map[string]string{}, nil
	}

	soundDir := filepath.Join(out, "sound")
	if err := os.MkdirAll(soundDir, 0o755); err != nil {
		return nil, err
	}

	// The engine resolves bgmusic from its own root, so record the path from
	// there rather than from the output directory.
	prefix := relativeToEngine(out)

	byNumber := map[string]string{}
	for _, w := range wavs {
		name := filepath.Base(w)
		b, err := os.ReadFile(w)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(soundDir, name), b, 0o644); err != nil {
			return nil, err
		}
		num := strings.TrimSuffix(strings.TrimPrefix(name, "SND_"), ".WAV")
		byNumber[strings.ToUpper(num)] = prefix + "/sound/" + name
	}

	stageMusic := map[string]string{}
	bgrs, _ := filepath.Glob(filepath.Join(data, "*.BGR"))
	for _, g := range bgrs {
		base := strings.TrimSuffix(filepath.Base(g), filepath.Ext(g))
		if len(base) < 3 {
			continue
		}
		// B001 -> 01, B00A -> 0A, B100 -> 00
		if m, ok := byNumber[strings.ToUpper(base[len(base)-2:])]; ok {
			stageMusic[base] = m
		}
	}
	return stageMusic, nil
}

// relativeToEngine turns an output directory into the path the engine will see,
// which is whatever follows the Ikemen-GO root.
func relativeToEngine(out string) string {
	abs, err := filepath.Abs(out)
	if err != nil {
		return filepath.Base(out)
	}
	parts := strings.Split(filepath.ToSlash(abs), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] == "Ikemen-GO" {
			return strings.Join(parts[i+1:], "/")
		}
	}
	return filepath.Base(out)
}
