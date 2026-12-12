package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
)

// Minimal SFF v2 writer, grown from SamuraiTools/chargen/sff.go.
//
// Sprites are embedded PNG files: format 10 (8-bit, paletted) when the sprite
// carries a palette index, otherwise format 12 (32-bit RGBA). Paletted sprites
// all use palette 1,1, which Ikemen replaces with the pal1/pal2 .act files
// named in the .def - that is what gives player 2 a different colour set.
const (
	sffSignature   = "ElecbyteSpr\x00"
	sffHeaderSize  = 64
	sffSpriteHdr   = 28
	sffPaletteHdr  = 16
	sffFormatPNG8  = 10
	sffFormatPNG32 = 12
)

type SffSprite struct {
	Group  uint16
	Number uint16
	AxisX  int16
	AxisY  int16
	Img    image.Image // *image.Paletted for format 10, anything else for format 12
}

func WriteSff(path string, sprites []SffSprite, palettes []color.Palette) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return writeSffTo(f, sprites, palettes)
}

func writeSffTo(w io.Writer, sprites []SffSprite, palettes []color.Palette) error {
	// Compressed formats carry a 4-byte length prefix that the reader skips
	// before the real payload, so PNG data has to sit behind one too.
	payloads := make([][]byte, len(sprites))
	formats := make([]byte, len(sprites))
	for i, s := range sprites {
		var buf bytes.Buffer
		formats[i] = sffFormatPNG32
		if _, ok := s.Img.(*image.Paletted); ok && len(palettes) > 0 {
			formats[i] = sffFormatPNG8
		}
		if err := png.Encode(&buf, s.Img); err != nil {
			return err
		}
		var framed bytes.Buffer
		putU32(&framed, uint32(buf.Len()))
		framed.Write(buf.Bytes())
		payloads[i] = framed.Bytes()
	}
	palData := make([][]byte, len(palettes))
	for i, p := range palettes {
		var buf bytes.Buffer
		for _, c := range p {
			r, g, b, _ := c.RGBA()
			buf.Write([]byte{byte(r >> 8), byte(g >> 8), byte(b >> 8), 0})
		}
		palData[i] = buf.Bytes()
	}

	spriteHdrOfs := uint32(sffHeaderSize)
	palHdrOfs := spriteHdrOfs + uint32(len(sprites)*sffSpriteHdr)
	dataOfs := palHdrOfs + uint32(len(palettes)*sffPaletteHdr)

	var out bytes.Buffer
	out.WriteString(sffSignature)
	out.Write([]byte{0, 0, 0, 2}) // version 2.0.0.0, low byte first
	putU32(&out, 0)
	for i := 0; i < 4; i++ {
		putU32(&out, 0)
	}
	putU32(&out, spriteHdrOfs)
	putU32(&out, uint32(len(sprites)))
	putU32(&out, palHdrOfs)
	putU32(&out, uint32(len(palettes)))
	putU32(&out, dataOfs) // ldata block start
	putU32(&out, 0)       // ldata length, unused by the reader
	putU32(&out, 0)       // tdata block start
	if out.Len() != sffHeaderSize {
		panic("sff header size drifted")
	}

	// Palettes come first in ldata, then sprite payloads.
	var rel uint32
	palRel := make([]uint32, len(palettes))
	for i := range palettes {
		palRel[i] = rel
		rel += uint32(len(palData[i]))
	}
	for i, s := range sprites {
		b := s.Img.Bounds()
		putU16(&out, s.Group)
		putU16(&out, s.Number)
		putU16(&out, uint16(b.Dx()))
		putU16(&out, uint16(b.Dy()))
		putI16(&out, s.AxisX)
		putI16(&out, s.AxisY)
		putU16(&out, uint16(i)) // link to self: not a linked sprite
		out.WriteByte(formats[i])
		if formats[i] == sffFormatPNG8 {
			out.WriteByte(8)
		} else {
			out.WriteByte(32)
		}
		putU32(&out, rel) // relative to the ldata block
		putU32(&out, uint32(len(payloads[i])))
		putU16(&out, 0) // palette index: palette 1,1
		putU16(&out, 0) // flags bit0 = 0 -> offsets are ldata-relative
		rel += uint32(len(payloads[i]))
	}
	for i := range palettes {
		putU16(&out, 1)           // group
		putU16(&out, uint16(i+1)) // number
		putU16(&out, uint16(len(palettes[i])))
		putU16(&out, 0) // link
		putU32(&out, palRel[i])
		putU32(&out, uint32(len(palData[i])))
	}
	for _, p := range palData {
		out.Write(p)
	}
	for _, p := range payloads {
		out.Write(p)
	}
	_, err := w.Write(out.Bytes())
	return err
}

func putU16(b *bytes.Buffer, v uint16) { _ = binary.Write(b, binary.LittleEndian, v) }
func putI16(b *bytes.Buffer, v int16)  { _ = binary.Write(b, binary.LittleEndian, v) }
func putU32(b *bytes.Buffer, v uint32) { _ = binary.Write(b, binary.LittleEndian, v) }
