package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestAppendSff(t *testing.T) {
	var stock bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	if err := writeSffTo(&stock, []SffSprite{{Group: 1, Img: img}}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := appendSff(stock.Bytes(), []SffSprite{{Group: cursorGroup, Number: 1, AxisY: 16, Img: img}})
	if err != nil {
		t.Fatal(err)
	}
	if n := got[40]; n != 2 {
		t.Fatalf("%d sprites, want 2", n)
	}
	list := int(got[36]) | int(got[37])<<8
	head := got[list+sffSpriteHdr:]
	if g := int(head[0]) | int(head[1])<<8; g != cursorGroup || head[10] != 16 {
		t.Errorf("appended sprite header % x", head[:sffSpriteHdr])
	}
	lofs := int(got[52]) | int(got[53])<<8
	at := lofs + int(head[16]) | int(head[17])<<8
	if !bytes.HasPrefix(got[at+4:], []byte("\x89PNG")) {
		t.Errorf("no picture at the appended sprite's offset")
	}
	if _, err := appendSff([]byte("nonsense"), nil); err == nil {
		t.Error("accepted a file that is not a sprite file")
	}
}

func TestSelectArtReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	g, err := LoadGame1(filepath.Join(game, "DATA", "GAME1.PRG"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := LoadExe(filepath.Join(game, "SAMURAI2.EXE"))
	if err != nil {
		t.Fatal(err)
	}
	bg, err := selectBackground(e, game, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{0, 0}, {511, 223}, {160, 112}} {
		if _, _, _, a := bg.At(p.X, p.Y).RGBA(); a == 0 {
			t.Errorf("landscape empty at %v", p)
		}
	}
	slots, err := SelectLayout(e)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, s := range slots {
		seen[faceIndex(e, s.No)] = true
	}
	if len(seen) != selectSlots || seen[-1] {
		t.Errorf("the %d slots do not each have a face: %v", selectSlots, seen)
	}
}
