// samgen builds Ikemen GO characters from the user's own copy of Samurai
// Shodown II (PC, 1997): animation scripts embedded in SAMURAI2.EXE, sprite
// pivots and palettes from GAME1.PRG, and sprites from the F*.SPR files.
// Nothing from the game is stored in this repository; the output must not be
// committed or distributed either.
package main

import (
	"flag"
	"fmt"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	game := flag.String("game", "", "directory holding SAMURAI2.EXE and DATA/")
	ply := flag.Int("ply", 0, "character number: PLY_xx.PRG, sprites F0C(xx+1).SPR")
	preview := flag.String("preview", "", "write a PNG strip of -anim here")
	animNo := flag.Int("anim", 0, "animation for -preview")
	animList := flag.String("anims", "", "comma-separated animations for -preview, one row each")
	pal := flag.Int("pal", -1, "use this GAME1.PRG palette image instead of the character's own colours")
	colour := flag.Int("colour", 0, "character colour set: 0 or 1")
	summary := flag.Bool("summary", false, "print one line per animation")
	commands := flag.Bool("commands", false, "print the character's special moves and normals as read from the game")
	dump := flag.Bool("dump", false, "print every animation script")
	zoom := flag.Int("zoom", 1, "scale factor for -preview")
	maxFr := flag.Int("frames", 0, "limit -preview to this many frames (0 = all)")
	from := flag.Int("from", 0, "first animation on the sheet")
	to := flag.Int("to", 1<<20, "animation after the last on the sheet")
	sheet := flag.String("sheet", "", "write a contact sheet of every animation here")
	out := flag.String("out", "", "write an Ikemen character to this directory (with -all: a parent directory)")
	all := flag.Bool("all", false, "with -out, convert every character")
	movesPath := flag.String("moves", "", "file listing special moves: ply slot stance command name")
	rolesPath := flag.String("roles", "", "file overriding the animation role table")
	palRAM := flag.String("palram", "", "8 KiB palette RAM dump (VA 0x780000) to colour sprites with")
	roster := flag.String("roster", "", "write every character's standing pose to this PNG")
	register := flag.String("register", "", "with -out: also list the characters in this select.def")
	unregister := flag.String("unregister", "", "remove the samgen block from this select.def and exit")
	motif := flag.String("motif", "", "write the select-screen motif (data/samsho2) into this Ikemen data directory and exit")
	flag.Parse()
	// Unregistering needs no game data.
	if *unregister != "" {
		if err := Register(*unregister, nil); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *game == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *motif != "" {
		e, err := LoadExe(filepath.Join(*game, "SAMURAI2.EXE"))
		if err != nil {
			log.Fatal(err)
		}
		if err := WriteMotif(e, *game, *motif); err != nil {
			log.Fatal(err)
		}
		if err := WriteHUD(*game, *motif, filepath.Join(*motif, motifDir)); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *roster != "" {
		if err := WriteRoster(*roster, *game); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *out != "" {
		roles, err := LoadRoles(*rolesPath)
		if err != nil {
			log.Fatal(err)
		}
		specials, err := LoadSpecials(*movesPath)
		if err != nil {
			log.Fatal(err)
		}
		nos := []int{*ply}
		if *all {
			nos = AllCharacters(*game)
		}
		var bases []string
		// Which reactions knock the weapon away is decided across the whole
		// roster, as every character must take every reaction alike.
		chars := map[int]*Character{}
		for _, no := range AllCharacters(*game) {
			ch, err := LoadCharacter(*game, no)
			if err != nil {
				log.Fatal(err)
			}
			chars[no] = ch
		}
		disarms := DisarmReactions(chars)
		for _, no := range nos {
			ch := chars[no]
			if ch == nil {
				log.Fatalf("no character %d", no)
			}
			ch.Disarms = disarms
			ram, err := paletteFor(ch, *palRAM, *pal, *colour)
			if err != nil {
				log.Fatal(err)
			}
			for _, w := range ch.Ply.Warnings {
				log.Printf("PLY_%02X: skipped %s", no, w)
			}
			// Default: indexed sprites carrying both of the game's colour sets.
			// A palette dump or an explicit GAME1 image means fixed colours.
			var sets [][]color.RGBA
			if *palRAM == "" && *pal < 0 {
				for c := 0; c < 2; c++ {
					set, err := ch.PlayerPalette(c)
					if err != nil {
						log.Fatal(err)
					}
					sets = append(sets, set)
				}
			}
			b, err := BuildCharacter(ch, ram, sets...)
			if err != nil {
				log.Fatal(err)
			}
			if *rolesPath == "" {
				b.AddRoles(GameRoles(ch)) // read from the game
			} else {
				b.AddRoles(roles)
			}
			base := fmt.Sprintf("ss2_%02x", no)
			dir := *out
			if *all {
				dir = filepath.Join(*out, base)
			}
			name := characterName(no)
			moves, warns := GameSpecials(ch)
			for _, w := range warns {
				log.Printf("PLY_%02X: %s", no, w)
			}
			normals := append(CharacterNormals(ch), moves...)
			normals = append(normals, specialNormals(specials, no)...)
			ch.Voices = AddSounds(ch, normals)
			if err := WriteCharacter(dir, name, base, b, ch, normals); err != nil {
				log.Fatal(err)
			}
			log.Printf("%s (%s): %d sprites, %d actions -> %s", base, name, len(b.Sprites), len(b.Actions), dir)
			bases = append(bases, base)
		}
		if *register != "" {
			if err := Register(*register, bases); err != nil {
				log.Fatal(err)
			}
		}
		return
	}

	ch, err := LoadCharacter(*game, *ply)
	if err != nil {
		log.Fatal(err)
	}
	if *sheet != "" {
		if err := WriteSheet(*sheet, ch, mustPalette(ch, *palRAM, *pal, *colour), 12, *from, *to); err != nil {
			log.Fatal(err)
		}
	}
	if *commands {
		moves, warns := GameSpecials(ch)
		for _, m := range moves {
			fmt.Printf("%d %-22s anims %v rage=%v stance=%s\n", m.State, m.Name, append([]int{m.Near}, m.Chain...), m.Rage, m.Stance)
			for _, c := range m.Commands {
				fmt.Printf("      %s  (time %d)\n", c.Cmd, c.Time)
			}
			if p := m.Projectile; p != nil {
				fmt.Printf("      projectile type %02X strength %d at step %d frame %d, %d ticks:", p.Type, p.Strength, p.Step, p.Frame, len(p.Ticks))
				for i, t := range p.Ticks {
					if i < 6 || i%20 == 0 {
						fmt.Printf(" [a%d %d,%d v%d,%d]", t.Anim, t.X, t.Y, t.VX, t.VY)
					}
				}
				if p.Err != nil {
					fmt.Printf(" (stopped: %v)", p.Err)
				}
				fmt.Println()
			}
		}
		for _, w := range warns {
			fmt.Println("warning:", w)
		}
		for _, n := range CharacterNormals(ch) {
			fmt.Printf("%d %-24s %d/%d\n", n.State, n.Name, n.Near, n.Far)
		}
	}
	if *summary {
		for _, a := range ch.Ply.Anims {
			if len(a.Frames) == 0 {
				fmt.Printf("%3d empty\n", a.No)
				continue
			}
			t, dx, dy, atk, body := 0, 0, 0, 0, 0
			for _, f := range a.Frames {
				t += f.Time + 1
				dx += f.DX
				dy += f.DY
				for _, b := range f.Boxes {
					if b.Attack {
						atk++
					} else {
						body++
					}
				}
			}
			kind := "-"
			if n := len(a.Frames); n > 0 && a.Frames[n-1].Loop {
				kind = "loop"
			} else if n > 0 && a.Frames[n-1].End {
				kind = "end"
			}
			fmt.Printf("%3d f=%-2d t=%-3d dx=%-4d dy=%-4d %-4s atk=%d body=%d spr0=%X\n", a.No, len(a.Frames), t, dx, dy, kind, atk, body, a.Frames[0].Sprites)
		}
	}
	if *dump {
		for _, a := range ch.Ply.Anims {
			fmt.Printf("anim %d: %d frames\n", a.No, len(a.Frames))
			for i, f := range a.Frames {
				fmt.Printf("  %2d t=%-3d fl=%04X spr=%X boxes=%v calls=%v d=(%d,%d) set=%d end=%v loop=%v\n",
					i, f.Time, f.Flags, f.Sprites, f.Boxes, f.Calls, f.DX, f.DY, f.SetFlag, f.End, f.Loop)
			}
		}
	}
	if *preview != "" {
		var rows [][]*Composite
		var rowBoxes [][][]Box
		for _, no := range parseList(*animList, *animNo) {
			if no < 0 || no >= len(ch.Ply.Anims) {
				log.Fatalf("animation %d out of range (0..%d)", no, len(ch.Ply.Anims)-1)
			}
			var cs []*Composite
			var bs [][]Box
			for i, f := range ch.Ply.Anims[no].Frames {
				if *maxFr > 0 && i >= *maxFr {
					break
				}
				c, err := Compose(f, ch.Tables, ch.Game1, ch.Sprites, mustPalette(ch, *palRAM, *pal, *colour))
				if err != nil {
					log.Fatal(err)
				}
				cs = append(cs, c)
				bs = append(bs, f.Boxes)
			}
			rows = append(rows, cs)
			rowBoxes = append(rowBoxes, bs)
		}
		if err := WritePreview(*preview, rows, rowBoxes, *zoom); err != nil {
			log.Fatal(err)
		}
	}
}

type Character struct {
	Exe     *Exe
	No      int
	Ply     *Ply
	Game1   *Game1
	Tables  *pieceTables
	Sprites []*SprFile
	Game    string       // the game directory (sound banks are read from it)
	Voices  Voices       // what it says on each reaction, heard in duels
	Disarms map[int]bool // reactions that knock the weapon away
}

// LoadCharacter reads everything one character needs.
func LoadCharacter(game string, no int) (*Character, error) {
	exe, err := LoadExe(filepath.Join(game, "SAMURAI2.EXE"))
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("PLY_%02X.PRG", no)
	raw, ok := exe.Embedded[name]
	if !ok {
		return nil, fmt.Errorf("%s is not embedded in SAMURAI2.EXE", name)
	}
	p, err := ParsePly(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	g, err := LoadGame1(filepath.Join(game, "DATA", "GAME1.PRG"))
	if err != nil {
		return nil, err
	}
	t, err := readPieceTables(exe)
	if err != nil {
		return nil, err
	}
	ch := &Character{Exe: exe, No: no, Ply: p, Game1: g, Tables: t, Game: game}
	// Own sprites first, then the shared files: the two bosses draw most of
	// their art from F1400-F1A00.
	files := []string{fmt.Sprintf("F0C%02X.SPR", no+1), fmt.Sprintf("F1B%02X.SPR", no+1)}
	for _, s := range []string{"F1400", "F1500", "F1600", "F1700", "F1800", "F1900", "F1A00", "F0806"} {
		files = append(files, s+".SPR")
	}
	for _, f := range files {
		s, err := LoadSpr(filepath.Join(game, "DATA", f))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		ch.Sprites = append(ch.Sprites, s)
	}
	if len(ch.Sprites) == 0 {
		return nil, fmt.Errorf("no sprite file for character %d", no)
	}
	return ch, nil
}

func parseList(s string, def int) []int {
	if s == "" {
		return []int{def}
	}
	var out []int
	for _, f := range strings.Split(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil {
			log.Fatalf("bad animation number %q", f)
		}
		out = append(out, n)
	}
	return out
}

// AllCharacters lists the PLY files embedded in the executable.
func AllCharacters(game string) []int {
	exe, err := LoadExe(filepath.Join(game, "SAMURAI2.EXE"))
	if err != nil {
		log.Fatal(err)
	}
	var nos []int
	for no := 0; no < 0x20; no++ {
		if _, ok := exe.Embedded[fmt.Sprintf("PLY_%02X.PRG", no)]; ok {
			nos = append(nos, no)
		}
	}
	return nos
}

func mustPalette(ch *Character, dump string, image, colour int) []color.RGBA {
	ram, err := paletteFor(ch, dump, image, colour)
	if err != nil {
		log.Fatal(err)
	}
	return ram
}

// paletteFor picks the palette RAM image: by default the one the game sets
// up for this character (PlayerPalette), or a raw dump from paldump.
func paletteFor(ch *Character, dump string, image, colour int) ([]color.RGBA, error) {
	if dump == "" {
		if image >= 0 {
			return ch.Game1.Palette(image), nil
		}
		return ch.PlayerPalette(colour)
	}
	b, err := os.ReadFile(dump)
	if err != nil {
		return nil, err
	}
	if len(b) < 0x2000 {
		return nil, fmt.Errorf("%s: palette RAM dump must be 8192 bytes, got %d", dump, len(b))
	}
	ram := make([]color.RGBA, 4096)
	for i := range ram {
		ram[i] = rgb555(uint16(b[i*2]) | uint16(b[i*2+1])<<8)
	}
	return ram, nil
}
