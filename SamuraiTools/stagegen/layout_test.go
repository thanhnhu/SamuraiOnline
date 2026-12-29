package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The floor from the feet down is stored at the top of the tilemap, so line
// 512 of the picture has to come from line 0 of the layer.
func TestUnwrapContinuesAtTheTop(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, tilemapRows))
	for y := 0; y < tilemapRows; y++ {
		src.SetNRGBA(0, y, color.NRGBA{uint8(y >> 8), uint8(y), 0, 255})
	}
	dst := unwrap(src, mainFrom, mainRows)
	for _, y := range []int{0, tilemapRows - mainFrom - 1, tilemapRows - mainFrom, mainRows - 1} {
		if got, want := dst.NRGBAAt(0, y), src.NRGBAAt(0, (mainFrom+y)%tilemapRows); got != want {
			t.Errorf("line %d is %v, want %v", y, got, want)
		}
	}
	if y := -(mainRestY + pictureTop) + tilemapRows; y != groundLine {
		t.Errorf("line 512 is drawn at %d, the feet stand at %d", y, groundLine)
	}
}

func TestMainLayerIsCentredAndMasked(t *testing.T) {
	def := buildDef("B009", testLayers(), StageOptions{})
	for _, want := range []string{"start = -320, 0", "mask = 1", "zoffset = 208", "localcoord = 320, 224", "zoomout = 0.6875"} {
		if !strings.Contains(def, want) {
			t.Errorf("def lacks %q", want)
		}
	}
}

// Layouts checked against the running game: Earthquake (8), Ukyo (5) and
// Cham Cham (13) are the stages of the recorded session.
func TestLoadLayoutFromTheGame(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	exe := loadExe(filepath.Join(game, "DATA"))
	if exe == nil {
		t.Fatal("no SAMURAI2.EXE")
	}
	want := map[int]StageLayout{
		0:    {Main: 0, Far: 5, FarMode: farHalf, FarY: -26},
		2:    {Main: 27},
		3:    {Main: 23, Far: 24, FarMode: farHalf2, FarY: -26},
		4:    {Main: 28, Far: 44, FarMode: farZoom, FarY: -240},
		5:    {Main: 6, Far: 7, FarMode: farHalf, FarY: -26},
		8:    {Main: 13, Far: 10, FarMode: farHalf, FarY: -26},
		0x0d: {Main: 9, Far: 10, FarMode: farHalf, FarY: -26},
		0x0e: {Main: 15, Far: 16, FarMode: farDrift, FarY: -26},
	}
	found := 0
	for n := 0; n < stagePalCount; n++ {
		got, ok, err := LoadLayout(exe, n)
		if err != nil {
			t.Fatalf("stage %d: %v", n, err)
		}
		if ok {
			found++
		}
		if w, check := want[n]; check && (!ok || got != w) {
			t.Errorf("stage %d: %+v %v, want %+v", n, got, ok, w)
		}
	}
	if found != 17 {
		t.Errorf("%d stages, want 17", found)
	}
}
