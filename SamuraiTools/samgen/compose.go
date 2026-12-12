package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"sort"
)

// Piece ordering, from FUN_0041ffc4 and the allocator FUN_00420b92.
//
// For a frame with p pieces the game walks four u16 byte offsets into the
// sprite list, taken from the table at 0x4204B2 - or 0x4204D2 when flags bit
// 14 is set - starting at entry (p-1)*4. Each piece gets priority
// prio[((flags>>12)&7)*4 + offset/2] from the table at 0x420214, and the
// allocator keeps the sprite list sorted by ascending priority, which is the
// order the renderer draws in. Lower priority is therefore further back.
type pieceTables struct {
	orderA, orderB [16]uint16
	prio           [32]int16
	palSlot        [4]int16 // object offset supplying each piece's palette add
}

func readPieceTables(e *Exe) (*pieceTables, error) {
	t := &pieceTables{}
	rd := func(va uint32, n int) ([]byte, error) {
		b := e.Bytes(va, n)
		if b == nil {
			return nil, fmt.Errorf("table at 0x%X not in image", va)
		}
		return b, nil
	}
	a, err := rd(0x4204b2, 32)
	if err != nil {
		return nil, err
	}
	b, err := rd(0x4204d2, 32)
	if err != nil {
		return nil, err
	}
	p, err := rd(0x420214, 64)
	if err != nil {
		return nil, err
	}
	s, err := rd(0x4204aa, 8)
	if err != nil {
		return nil, err
	}
	for i := 0; i < 16; i++ {
		t.orderA[i] = binary.LittleEndian.Uint16(a[i*2:])
		t.orderB[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	for i := 0; i < 32; i++ {
		t.prio[i] = int16(binary.LittleEndian.Uint16(p[i*2:]))
	}
	for i := 0; i < 4; i++ {
		t.palSlot[i] = int16(binary.LittleEndian.Uint16(s[i*2:]))
	}
	return t, nil
}

type placedPiece struct {
	id       int
	prio     int
	seq      int
	paletted bool // palette add comes from the object, i.e. a recolourable piece
}

func (t *pieceTables) order(fr Frame) []placedPiece {
	n := len(fr.Sprites)
	tab := t.orderA
	if fr.Flags&0x4000 != 0 {
		tab = t.orderB
	}
	group := int(fr.Flags>>12) & 7
	var out []placedPiece
	for k := 0; k < n; k++ {
		off := int(tab[(n-1)*4+k])
		idx := off / 2
		if idx >= n {
			continue
		}
		out = append(out, placedPiece{
			id:       fr.Sprites[idx],
			prio:     int(t.prio[group*4+idx]),
			seq:      k,
			paletted: t.palSlot[idx] != 0,
		})
	}
	// The allocator inserts before the first entry whose priority is not
	// lower, so equal priorities end up in reverse allocation order.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].prio != out[j].prio {
			return out[i].prio < out[j].prio
		}
		return out[i].seq > out[j].seq
	})
	return out
}

// Composite is one frame flattened into a single RGBA image, which is what
// an Ikemen sprite has to be. Axis is the pivot in image coordinates.
type Composite struct {
	Img     *image.RGBA
	AxisX   int
	AxisY   int
	Missing []int
}

// Compose draws a frame's pieces back to front. A pixel's colour is palette
// RAM entry bank + index: the blitter adds the record's bank to the display
// list's palette add (zero for the pieces of a player at rest) and indexes
// from there. Frames whose flags flip the image are composed unflipped; the
// AIR writer marks them with H instead.
func Compose(fr Frame, t *pieceTables, g *Game1, sprs []*SprFile, ram []color.RGBA) (*Composite, error) {
	type drawn struct {
		s      *Indexed
		x0, y0 int
	}
	var ds []drawn
	c := &Composite{}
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
		c.Img = image.NewRGBA(image.Rect(0, 0, 1, 1))
		return c, nil
	}
	img := image.NewRGBA(image.Rect(0, 0, maxX-minX, maxY-minY))
	for _, d := range ds {
		for y := 0; y < d.s.H; y++ {
			for x := 0; x < d.s.W; x++ {
				i := y*d.s.W + x
				if !d.s.Opaque[i] {
					continue
				}
				idx := (int(d.s.Bank) + int(d.s.Pix[i])) & 0xfff
				img.SetRGBA(d.x0-minX+x, d.y0-minY+y, ram[idx])
			}
		}
	}
	c.Img = img
	c.AxisX = -minX
	c.AxisY = -minY
	return c, nil
}
