package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The spark and blood of every kind must be those of the game's own table.
func TestSparksMatchTable(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	table := ch.Exe.Bytes(0x4735e7, 4*sparkKinds)
	for kind := 1; kind < sparkKinds; kind++ {
		row := table[4*kind:]
		anims := map[int]int{}
		for _, o := range SparkObjects(ch, kind, sparkHit) {
			anims[o.Anim]++
		}
		if anims[int(row[1])] != 1 {
			t.Errorf("kind %d: spark %d missing from %v", kind, row[1], anims)
		}
		if puffs := anims[0x1c] > 0; puffs != (row[2]&0x80 != 0) {
			t.Errorf("kind %d: puffs %v, table says %02X", kind, puffs, row[2])
		}
		guarded := map[int]bool{}
		for _, o := range SparkObjects(ch, kind, sparkGuard) {
			guarded[o.Anim] = true
		}
		if !guarded[12] && !guarded[13] {
			t.Errorf("kind %d: no clash when guarded: %v", kind, guarded)
		}
	}
}

// Outside the players' and the stage's lines, palette RAM of a captured fight
// is FightPalette, and its blood is painted in the two colours samgen uses.
func TestRecordedFightPalette(t *testing.T) {
	game, rec := gameDirs(t)
	g, err := LoadGame1(filepath.Join(game, "DATA", "GAME1.PRG"))
	if err != nil {
		t.Fatal(err)
	}
	ram := g.FightPalette()
	got := words(t, filepath.Join(rec, "f00456.pal"))
	for i := range got {
		if line := i >> 4; line >= 0x10 && line < 0x20 || line >= 0xd0 || i&15 == 0 || i&15 == 15 {
			continue
		}
		if rgb555(got[i]) != ram[i] {
			t.Errorf("entry %03X: captured %v, samgen %v", i, rgb555(got[i]), ram[i])
		}
	}

	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	sprs, err := sparkSprites(game)
	if err != nil {
		t.Fatal(err)
	}
	mask := 0
	for _, o := range SparkObjects(ch, 3, sparkHit) {
		if o.Anim == 16 {
			mask = o.Mask
		}
	}
	an, err := ch.Game1.MenuAnim(16)
	if err != nil {
		t.Fatal(err)
	}
	for _, fr := range an.Frames[:2] {
		for _, s := range sprs {
			if !s.Has(fr.Sprites[0]) {
				continue
			}
			img, err := s.Decode(fr.Sprites[0])
			if err != nil {
				t.Fatal(err)
			}
			for i, on := range img.Opaque {
				if e := (int(img.Bank) + int(img.Pix[i])) & mask; on && e != 0x36 && e != 0xf6 {
					t.Fatalf("blood drawn with entry %03X, captured 036 and 0F6", e)
				}
			}
			break
		}
	}
}
