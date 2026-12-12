package main

import (
	"encoding/binary"
	"fmt"
	"os"
)

// .SPR containers, as decoded by sprtool (see ARCHITECTURE.md section 5):
//
//	0x00 u16 magic 0x1053   0x02 u16 count   0x04 u32 data size
//	0x08 count * 12-byte records, then pixel data
//
// Record: u16 type (0 = sprite), u16 palette bank, u16 w, u16 h, u32 offset.
//
// The record index is the game's global sprite number. Every character file
// spans the whole 0..0x3FFF range and fills only its own slots, which is why
// one table in GAME1.PRG can hold the pivots of every sprite in the game.

const sprMagic = 0x1053

type SprRecord struct {
	Bank   uint16
	W, H   int
	Offset uint32
}

type SprFile struct {
	Path    string
	data    []byte
	dataOff int
	recs    []SprRecord
	present []bool
}

func LoadSpr(path string) (*SprFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 8 || binary.LittleEndian.Uint16(b) != sprMagic {
		return nil, fmt.Errorf("%s: not an SPR container", path)
	}
	n := int(binary.LittleEndian.Uint16(b[2:]))
	f := &SprFile{Path: path, data: b, dataOff: 8 + n*12,
		recs: make([]SprRecord, n), present: make([]bool, n)}
	for i := 0; i < n; i++ {
		r := b[8+i*12:]
		if binary.LittleEndian.Uint16(r) != 0 {
			continue
		}
		f.recs[i] = SprRecord{
			Bank:   binary.LittleEndian.Uint16(r[2:]),
			W:      int(binary.LittleEndian.Uint16(r[4:])),
			H:      int(binary.LittleEndian.Uint16(r[6:])),
			Offset: binary.LittleEndian.Uint32(r[8:]),
		}
		f.present[i] = f.recs[i].W > 0 && f.recs[i].H > 0
	}
	return f, nil
}

func (f *SprFile) Has(id int) bool { return id >= 0 && id < len(f.recs) && f.present[id] }

func (f *SprFile) Record(id int) SprRecord { return f.recs[id] }

// Indexed is a decoded sprite: palette indices plus an opacity mask, because
// index 0 is a real colour and transparency comes from the skip runs.
type Indexed struct {
	W, H   int
	Pix    []byte
	Opaque []bool
	Bank   uint16
}

// Decode transcribes the game's blitter (FUN_004dc8e0): each row starts with
// its own u16 byte length, then control bytes - b&0x80 is a literal run of
// b&0x7F indices, otherwise a skip of b transparent pixels.
func (f *SprFile) Decode(id int) (*Indexed, error) {
	if !f.Has(id) {
		return nil, fmt.Errorf("sprite 0x%X not in %s", id, f.Path)
	}
	r := f.recs[id]
	s := &Indexed{W: r.W, H: r.H, Pix: make([]byte, r.W*r.H), Opaque: make([]bool, r.W*r.H), Bank: r.Bank}
	p := f.dataOff + int(r.Offset)
	for y := 0; y < r.H; y++ {
		if p+2 > len(f.data) {
			return nil, fmt.Errorf("sprite 0x%X row %d: past end of file", id, y)
		}
		rowLen := int(binary.LittleEndian.Uint16(f.data[p:]))
		if rowLen < 2 || p+rowLen > len(f.data) {
			return nil, fmt.Errorf("sprite 0x%X row %d: bad length %d", id, y, rowLen)
		}
		src := f.data[p+2 : p+rowLen]
		x := 0
		for i := 0; i < len(src); {
			c := src[i]
			i++
			n := int(c & 0x7f)
			if c&0x80 == 0 {
				x += n
				continue
			}
			for k := 0; k < n && i+k < len(src); k++ {
				if x >= 0 && x < r.W {
					s.Pix[y*r.W+x] = src[i+k]
					s.Opaque[y*r.W+x] = true
				}
				x++
			}
			i += n
		}
		p += rowLen
	}
	return s, nil
}
