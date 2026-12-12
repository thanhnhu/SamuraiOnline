package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegisterIsIdempotentAndRemovable(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "select.def")
	orig := "[Characters]\njubei, stages/kfm.def\nrandomselect\n\n[ExtraStages]\n"
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Register(p, []string{"ss2_00", "ss2_03"}); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(p)
	if strings.Count(string(b), "ss2_00,") != 1 || strings.Count(string(b), registerBegin) != 1 {
		t.Fatalf("registering twice duplicated the block:\n%s", b)
	}
	if strings.Index(string(b), "ss2_03") > strings.Index(string(b), "randomselect") {
		t.Errorf("block must precede randomselect:\n%s", b)
	}
	if err := Register(p, nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if string(b) != orig {
		t.Errorf("unregister left changes:\n%s", b)
	}
}

func TestPlayerPaletteOffsets(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	exe, err := LoadExe(filepath.Join(game, "SAMURAI2.EXE"))
	if err != nil {
		t.Fatal(err)
	}
	// Galford (3) uses slot 7: GAME1 + 0x14200 + 7*0x200; his second colour
	// set sits 0x100 further on.
	for _, c := range []struct{ no, colour, want int }{{3, 0, 0x15000}, {3, 1, 0x15100}, {0, 0, 0x14a00}} {
		got, err := playerPaletteOffset(exe, c.no, c.colour)
		if err != nil || got != c.want {
			t.Errorf("character %d colour %d: got 0x%X, %v; want 0x%X", c.no, c.colour, got, err, c.want)
		}
	}
}
