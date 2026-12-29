package main

import (
	"encoding/binary"
	"fmt"
	"image/color"
	"os"
)

// GAME1.PRG is loaded at VA 0x500D60 (table at 0x615470). Two parts of it
// matter here:
//
//	+0x08000  sprite pivots, 3 bytes per global sprite number, read by
//	          FUN_0041ffc4 through 0x508D60:
//	            b0 bits 7-6  high bits of x, signed
//	            b0 bits 5-4  high bits of y, signed
//	            b1, b2       low bytes of x and y
//	          The sprite's top-left lands at (pos.x - x, pos.y - y - 16).
//	+0x14000  palette snapshots, 4096 RGB555 entries each
const (
	game1LoadVA   = 0x500d60
	pivotTableOff = 0x508d60 - game1LoadVA
	paletteOff    = 0x14000
	maxSpriteID   = 0x4000
)

type Pivot struct{ X, Y int }

type Game1 struct {
	b []byte
}

func LoadGame1(path string) (*Game1, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < pivotTableOff+maxSpriteID*3 || len(b) < paletteOff+0x2000 {
		return nil, fmt.Errorf("%s: too short to be GAME1.PRG", path)
	}
	return &Game1{b: b}, nil
}

func sext2(v byte) int {
	v &= 3
	if v&2 != 0 {
		return int(v) - 4
	}
	return int(v)
}

func (g *Game1) Pivot(id int) Pivot {
	e := g.b[pivotTableOff+id*3:]
	return Pivot{
		X: sext2(e[0]>>6)<<8 | int(e[1]),
		Y: sext2(e[0]>>4)<<8 | int(e[2]),
	}
}

// Palette returns snapshot n of the 4096-entry palette RAM image.
func (g *Game1) Palette(n int) []color.RGBA {
	out := make([]color.RGBA, 4096)
	base := paletteOff + n*0x2000
	for i := range out {
		if base+i*2+1 >= len(g.b) {
			break
		}
		out[i] = rgb555(binary.LittleEndian.Uint16(g.b[base+i*2:]))
	}
	return out
}

// FightPalette is palette RAM as a fight has it (seen in captures): the first
// 16 lines of snapshot 0, the rest of snapshot 1. Lines 0x10-0x1F belong to
// the players (playerpal.go), 0xD0 up to the stage.
func (g *Game1) FightPalette() []color.RGBA {
	return append(g.Palette(0)[:0x100], g.Palette(1)[0x100:]...)
}

func rgb555(c uint16) color.RGBA {
	r, gg, b := (c>>10)&0x1f, (c>>5)&0x1f, c&0x1f
	x := func(v uint16) uint8 { return uint8(v<<3 | v>>2) }
	return color.RGBA{x(r), x(gg), x(b), 255}
}
