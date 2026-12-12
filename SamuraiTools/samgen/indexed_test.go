package main

import (
	"os"
	"testing"
)

// Indexed sprites under the first colour set must look exactly like the RGBA
// sprites drawn straight from palette RAM.
func TestIndexedMatchesRGBA(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	for _, no := range []int{0, 3, 7, 0x10} {
		ch, err := LoadCharacter(game, no)
		if err != nil {
			t.Fatal(err)
		}
		ram, err := ch.PlayerPalette(0)
		if err != nil {
			t.Fatal(err)
		}
		ix := NewIndexer(ram)
		for _, slot := range []int{0, 230, 250} {
			for _, f := range ch.Ply.Anims[slot].Frames {
				rgba, err := Compose(f, ch.Tables, ch.Game1, ch.Sprites, ram)
				if err != nil {
					t.Fatal(err)
				}
				craw, err := ComposeRAM(f, ch.Tables, ch.Game1, ch.Sprites)
				if err != nil {
					t.Fatal(err)
				}
				img := ix.ToIndexed(craw, nil)
				img.Palette = ix.Palette(ram)
				b := rgba.Img.Bounds()
				if b.Dx() != img.Bounds().Dx() || b.Dy() != img.Bounds().Dy() {
					t.Fatalf("character %d slot %d: size differs", no, slot)
				}
				for y := 0; y < b.Dy(); y++ {
					for x := 0; x < b.Dx(); x++ {
						want := rgba.Img.RGBAAt(x, y)
						r, g, bb, a := img.At(x, y).RGBA()
						got := [4]uint8{uint8(r >> 8), uint8(g >> 8), uint8(bb >> 8), uint8(a >> 8)}
						if want.A == 0 && got[3] == 0 {
							continue
						}
						if got != [4]uint8{want.R, want.G, want.B, want.A} {
							t.Fatalf("character %d slot %d pixel %d,%d: got %v want %v", no, slot, x, y, got, want)
						}
					}
				}
			}
		}
	}
}
