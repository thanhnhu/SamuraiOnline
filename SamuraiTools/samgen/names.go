package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Character names by PLY number, matched by eye against -roster. PLY_0A does
// not exist; 0x10 and 0x11 are the two bosses.
var characterNames = map[int]string{
	0x00: "Haohmaru", 0x01: "Nakoruru", 0x02: "Hattori Hanzo", 0x03: "Galford",
	0x04: "Wan-Fu", 0x05: "Tachibana Ukyo", 0x06: "Senryo Kyoshiro", 0x07: "Gen-an",
	0x08: "Earthquake", 0x09: "Yagyu Jubei", 0x0b: "Charlotte", 0x0c: "Kibagami Genjuro",
	0x0d: "Cham Cham", 0x0e: "Neinhalt Sieger", 0x0f: "Nicotine Caffeine",
	0x10: "Mizuki", 0x11: "Kuroko",
}

func characterName(no int) string {
	if n, ok := characterNames[no]; ok {
		return n
	}
	return fmt.Sprintf("SS2 Fighter %02X", no)
}

const (
	registerBegin = "; --- samgen characters: generated from local game data, do not commit ---"
	registerEnd   = "; --- end samgen characters ---"
)

// Register adds the generated characters to select.def inside a marked block,
// replacing any previous block, so the select screen offers them. The block
// names data that is not in the repository: remove it with -unregister before
// committing select.def.
func Register(selectDef string, bases []string) error {
	b, err := os.ReadFile(selectDef)
	if err != nil {
		return err
	}
	text := stripRegistered(string(b))
	if bases == nil {
		return os.WriteFile(selectDef, []byte(text), 0o644)
	}
	stagesDir := filepath.Join(filepath.Dir(filepath.Dir(selectDef)), "stages", "samsho2")
	stage := "stages/kfm.def"
	if m, _ := filepath.Glob(filepath.Join(stagesDir, "*.def")); len(m) > 0 {
		stage = "stages/samsho2/" + filepath.Base(m[0])
	}
	var block strings.Builder
	block.WriteString(registerBegin + "\n")
	for _, base := range bases {
		fmt.Fprintf(&block, "%s, %s\n", base, stage)
	}
	block.WriteString(registerEnd + "\n")
	i := strings.Index(text, "\nrandomselect")
	if i < 0 {
		i = strings.Index(text, "\n[ExtraStages]")
	}
	if i < 0 {
		return fmt.Errorf("%s: no [Characters] insertion point found", selectDef)
	}
	text = text[:i+1] + block.String() + text[i+1:]
	return os.WriteFile(selectDef, []byte(text), 0o644)
}

func stripRegistered(s string) string {
	a := strings.Index(s, registerBegin)
	if a < 0 {
		return s
	}
	e := strings.Index(s[a:], registerEnd)
	if e < 0 {
		return s
	}
	end := a + e + len(registerEnd)
	if end < len(s) && s[end] == '\n' {
		end++
	}
	return s[:a] + s[end:]
}
