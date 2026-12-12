package main

import (
	"image"
	"image/color"
	"os"
)

// Indexed output, so Ikemen can swap a character's colours per player.
//
// The player's own colours live in palette RAM banks 0x100-0x17F (eight
// 16-colour palettes, see playerpal.go). Those 128 entries map to indices
// 1-128 of one shared 256-colour palette, so swapping in the second colour
// set is a palette change. Every other colour a sprite uses (effects, common
// banks) is fixed and gets one of indices 129-255, allocated as met. Index 0
// is transparent.
const (
	playerBankLo = 0x100
	playerBankHi = 0x180
	fixedFirst   = 129
)

type Indexer struct {
	ram   []color.RGBA // palette RAM the fixed colours are taken from
	fixed map[int]uint8
	order []int // palette RAM index of each fixed slot, in allocation order
}

func NewIndexer(ram []color.RGBA) *Indexer {
	return &Indexer{ram: ram, fixed: map[int]uint8{}}
}

func (ix *Indexer) Index(ramIdx int) uint8 {
	if ramIdx >= playerBankLo && ramIdx < playerBankHi {
		return uint8(1 + ramIdx - playerBankLo)
	}
	if v, ok := ix.fixed[ramIdx]; ok {
		return v
	}
	if fixedFirst+len(ix.order) <= 255 {
		v := uint8(fixedFirst + len(ix.order))
		ix.fixed[ramIdx] = v
		ix.order = append(ix.order, ramIdx)
		return v
	}
	// Out of slots: reuse the closest fixed colour.
	want, best, bestD := ix.ram[ramIdx], uint8(fixedFirst), 1<<30
	for i, r := range ix.order {
		c := ix.ram[r]
		d := sq(int(c.R)-int(want.R)) + sq(int(c.G)-int(want.G)) + sq(int(c.B)-int(want.B))
		if d < bestD {
			best, bestD = uint8(fixedFirst+i), d
		}
	}
	ix.fixed[ramIdx] = best
	return best
}

func sq(v int) int { return v * v }

// Palette builds the 256-entry palette for one colour set: the player banks
// from ram, the fixed slots from the indexer's own palette RAM image.
func (ix *Indexer) Palette(ram []color.RGBA) color.Palette {
	pal := make(color.Palette, 256)
	pal[0] = color.RGBA{}
	for i := 0; i < playerBankHi-playerBankLo; i++ {
		pal[1+i] = ram[playerBankLo+i]
	}
	for i, r := range ix.order {
		pal[fixedFirst+i] = ix.ram[r]
	}
	for i := fixedFirst + len(ix.order); i < 256; i++ {
		pal[i] = color.RGBA{A: 255}
	}
	return pal
}

// ToIndexed converts a composite drawn with ComposeRAM indices into a
// paletted image.
func (ix *Indexer) ToIndexed(c *CompositeRAM, pal color.Palette) *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, c.W, c.H), pal)
	for i, v := range c.Idx {
		if v >= 0 {
			img.Pix[i] = ix.Index(v)
		}
	}
	return img
}

// WriteACT writes a palette in the MUGEN .act layout: 256 RGB triples, last
// colour first (Ikemen's loader reverses them back).
func WriteACT(path string, pal color.Palette) error {
	b := make([]byte, 768)
	for i := 0; i < 256; i++ {
		c := color.RGBAModel.Convert(pal[i]).(color.RGBA)
		o := (255 - i) * 3
		b[o], b[o+1], b[o+2] = c.R, c.G, c.B
	}
	return os.WriteFile(path, b, 0o644)
}

// CompositeRAM is a composed frame that keeps palette RAM indices instead of
// colours (-1 = transparent), so it can be coloured with any palette later.
type CompositeRAM struct {
	W, H         int
	Idx          []int
	AxisX, AxisY int
	Missing      []int
}

func ComposeRAM(fr Frame, t *pieceTables, g *Game1, sprs []*SprFile) (*CompositeRAM, error) {
	type drawn struct {
		s      *Indexed
		x0, y0 int
	}
	var ds []drawn
	c := &CompositeRAM{}
	minX, minY, maxX, maxY := 1<<30, 1<<30, -(1 << 30), -(1 << 30)
	for _, p := range t.order(fr) {
		var src *SprFile
		for _, f := range sprs {
			if f.Has(p.id) {
				src = f
				break
			}
		}
		if src == nil {
			c.Missing = append(c.Missing, p.id)
			continue
		}
		s, err := src.Decode(p.id)
		if err != nil {
			return nil, err
		}
		pv := g.Pivot(p.id)
		d := drawn{s: s, x0: -pv.X, y0: -pv.Y}
		ds = append(ds, d)
		minX, minY = min(minX, d.x0), min(minY, d.y0)
		maxX, maxY = max(maxX, d.x0+s.W), max(maxY, d.y0+s.H)
	}
	if len(ds) == 0 {
		c.W, c.H, c.Idx = 1, 1, []int{-1}
		return c, nil
	}
	c.W, c.H = maxX-minX, maxY-minY
	c.Idx = make([]int, c.W*c.H)
	for i := range c.Idx {
		c.Idx[i] = -1
	}
	for _, d := range ds {
		for y := 0; y < d.s.H; y++ {
			for x := 0; x < d.s.W; x++ {
				i := y*d.s.W + x
				if d.s.Opaque[i] {
					c.Idx[(d.y0-minY+y)*c.W+(d.x0-minX+x)] = (int(d.s.Bank) + int(d.s.Pix[i])) & 0xfff
				}
			}
		}
	}
	c.AxisX, c.AxisY = -minX, -minY
	return c, nil
}
