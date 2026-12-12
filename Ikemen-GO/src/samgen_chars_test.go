package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Characters from SamuraiTools/samgen are built from the user's own game data
// and never committed, so every test here skips when none are present.

func samgenChars(t *testing.T) []string {
	t.Helper()
	dirs, _ := filepath.Glob(filepath.Join("..", "chars", "ss2_*"))
	var out []string
	for _, d := range dirs {
		name := filepath.Base(d)
		if _, err := os.Stat(filepath.Join(d, name+".def")); err == nil {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		t.Skip("no samgen characters generated")
	}
	return out
}

func TestSamgenCharactersLoad(t *testing.T) {
	chars := samgenChars(t)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(".."); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	saved := sys.chars[0]
	sys.chars[0] = []*Char{newChar(0, 0)}
	t.Cleanup(func() { sys.chars[0] = saved })

	for _, c := range chars {
		sffPath := filepath.Join("chars", c, c+".sff")
		sff, err := loadSff(sffPath, true, false, false)
		if err != nil {
			t.Errorf("%s: sff: %v", c, err)
			continue
		}
		// Indexed sprites carry the game's two colour sets as palettes 1,1
		// and 1,2, and every sprite draws through palette 1,1.
		for _, key := range [][2]uint16{{1, 1}, {1, 2}} {
			if _, ok := sff.palList.PalTable[key]; !ok {
				t.Errorf("%s: palette %v missing", c, key)
			}
		}
		if spr := sff.GetSprite(0, 0); spr == nil || spr.palidx != 0 {
			t.Errorf("%s: sprite 0,0 missing or not using palette 1,1", c)
		}
		// The game's own voices and effects, cut from its sound banks.
		if sndPath := filepath.Join("chars", c, c+".snd"); func() bool { _, err := os.Stat(sndPath); return err == nil }() {
			snd, err := LoadSndFiltered(sndPath, func([2]int32) bool { return true }, 0)
			if err != nil || len(snd.table) == 0 {
				t.Errorf("%s: snd: %v (%d sounds)", c, err, len(snd.table))
			}
		}
		airPath := filepath.Join("chars", c, c+".air")
		str, err := LoadText(airPath)
		if err != nil {
			t.Errorf("%s: air: %v", c, err)
			continue
		}
		lines, i := SplitAndTrim(str, "\n"), 0
		at := ReadAnimationTable(airPath, sff, &sff.palList, lines, &i, false)
		for _, no := range []int32{0, 11, 20, 21, 41, 130, 5000} {
			if a := at.get(no); a == nil || len(a.frames) == 0 {
				t.Errorf("%s: action %d missing", c, no)
			}
		}
		states, err := newCharCompiler().Compile(0, filepath.Join("chars", c, c+".def"), nil)
		if err != nil {
			t.Errorf("%s: compile: %v", c, err)
			continue
		}
		if _, ok := states[-1]; !ok {
			t.Errorf("%s: command state -1 did not compile", c)
		}
	}
}

func TestSamgenCharactersHaveCommonAnims(t *testing.T) {
	chars := samgenChars(t)
	required := requiredCommonAnims(readCommonStates(t))
	for _, c := range chars {
		air := readCharFile(t, c, c+".air")
		for no := range required {
			if _, optional := optionalCommonAnims[no]; optional {
				continue
			}
			if !strings.Contains(air, "[Begin Action "+itoa(no)+"]") {
				t.Errorf("%s: common states need action %d", c, no)
			}
		}
		for _, no := range []int{10, 12, 40, 47, 120, 121, 122, 140, 141, 142, 5030, 5040, 5100, 5200} {
			for _, line := range actionFrameLines(air, no) {
				parts := strings.Split(line, ",")
				if strings.TrimSpace(parts[len(parts)-1]) == "-1" {
					t.Errorf("%s: action %d holds forever, so animTime never reaches 0", c, no)
				}
			}
		}
	}
}
