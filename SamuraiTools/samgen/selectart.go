package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
)

// The art of the character select, checked pixel for pixel against a frame
// of the original:
//
//   - the landscape is background record 0x23 (B100.BGR), 16 lines down,
//     sliding a pixel a tick;
//   - the fighters' faces are sprites 0x3957-0x3965 of F1400.SPR. A place
//     record (selectPlaceVA) starts with the face's animation, 0x6F for the
//     first; its x,y is the bottom centre of the 32x32 face;
//   - the cursors are the next two sprites, player 1's 16 above the face;
//   - the chosen fighter stands with its feet at (80,144), player 2's
//     mirrored at (240,144); screens.lua draws it (screens.go has the art).
const (
	selectBGRID   = 0x23
	selectBGInset = 16
	faceSprite    = 0x3957
	faceAnim      = 0x6f
	faceSize      = 32
	facePalOff    = 0x1bf80 // in GAME1.PRG, 16 colours a face
	cursorSprite  = 0x3966  // player 1, then player 2
	selectPalOff  = 0x16000 // palette RAM image of the select screen

	cursorGroup = 9100 // in the motif's sprite file
	selectSff   = "select.sff"
	systemSff   = "system.sff"
)

func bankColours(g *Game1, off int) []color.RGBA {
	out := make([]color.RGBA, 16)
	for i := range out {
		if off+2*i+1 < len(g.b) {
			out[i] = rgb555(binary.LittleEndian.Uint16(g.b[off+2*i:]))
		}
	}
	return out
}

func spriteImage(f *SprFile, id int, pal []color.RGBA) (image.Image, error) {
	s, err := f.Decode(id)
	if err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, s.W, s.H))
	for i, on := range s.Opaque {
		if on {
			c := pal[s.Pix[i]&15]
			img.SetNRGBA(i%s.W, i/s.W, color.NRGBA{c.R, c.G, c.B, 255})
		}
	}
	return img, nil
}

// faceIndex is which face of the line-up shows character no, -1 for none.
func faceIndex(e *Exe, no int) int {
	r := e.Bytes(selectPlaceVA+8*uint32(no), 2)
	if r == nil {
		return -1
	}
	if i := int(binary.LittleEndian.Uint16(r)) - faceAnim; i >= 0 && i < selectSlots {
		return i
	}
	return -1
}

// SelectFace is a character's face from the select screen, nil for the two
// bosses, who have none.
func SelectFace(ch *Character) image.Image {
	i := faceIndex(ch.Exe, ch.No)
	if i < 0 {
		return nil
	}
	for _, f := range ch.Sprites {
		if f.Has(faceSprite + i) {
			if img, err := spriteImage(f, faceSprite+i, bankColours(ch.Game1, facePalOff+32*i)); err == nil {
				return img
			}
		}
	}
	return nil
}

// selectBackground draws the landscape, one whole turn of it.
func selectBackground(e *Exe, game string, g *Game1) (image.Image, error) {
	records, err := loadBGR(game, map[int]bool{selectBGRID: true})
	if err != nil {
		return nil, err
	}
	a := &screenArt{exe: e, g1: g, game: game, records: records}
	img, _, err := a.landscape()
	return img, err
}

// writeSelectArt writes the landscape (select.sff) and the stock motif's
// sprites plus the two cursors (system.sff) into dir.
func writeSelectArt(e *Exe, game, stockSff, dir string) error {
	g, err := LoadGame1(filepath.Join(game, "DATA", "GAME1.PRG"))
	if err != nil {
		return err
	}
	bg, err := selectBackground(e, game, g)
	if err != nil {
		return err
	}
	if err := WriteSff(filepath.Join(dir, selectSff), []SffSprite{{Img: bg}}, nil); err != nil {
		return err
	}
	f, err := LoadSpr(filepath.Join(game, "DATA", "F1400.SPR"))
	if err != nil {
		return err
	}
	var cursors []SffSprite
	for p := 0; p < 2; p++ {
		id := cursorSprite + p
		if !f.Has(id) {
			return fmt.Errorf("no cursor sprite 0x%X", id)
		}
		img, err := spriteImage(f, id, bankColours(g, selectPalOff+2*(int(f.Record(id).Bank)&0xfff)))
		if err != nil {
			return err
		}
		cursors = append(cursors, SffSprite{Group: cursorGroup, Number: uint16(p), AxisY: int16(16 * (1 - p)), Img: img})
	}
	stock, err := os.ReadFile(stockSff)
	if err != nil {
		return err
	}
	out, err := appendSff(stock, cursors)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, systemSff), out, 0o644)
}

// appendSff adds true-colour sprites to a version 2 .sff: the file as it is,
// the new pixels after it, then a new sprite list the header points to.
func appendSff(stock []byte, add []SffSprite) ([]byte, error) {
	le := binary.LittleEndian
	if len(stock) < sffHeaderSize || string(stock[:12]) != sffSignature || stock[15] != 2 {
		return nil, fmt.Errorf("not a version 2 sprite file")
	}
	listOfs, count, lofs := int(le.Uint32(stock[36:])), int(le.Uint32(stock[40:])), int(le.Uint32(stock[52:]))
	if listOfs+count*sffSpriteHdr > len(stock) || lofs > len(stock) {
		return nil, fmt.Errorf("sprite list past the end")
	}
	out := bytes.NewBuffer(append([]byte(nil), stock...))
	var heads bytes.Buffer
	for i, s := range add {
		var buf bytes.Buffer
		if err := png.Encode(&buf, s.Img); err != nil {
			return nil, err
		}
		at, r := out.Len()-lofs, s.Img.Bounds()
		putU32(out, uint32(4*r.Dx()*r.Dy()))
		out.Write(buf.Bytes())
		for _, v := range []uint16{s.Group, s.Number, uint16(r.Dx()), uint16(r.Dy()), uint16(s.AxisX), uint16(s.AxisY), uint16(count + i)} {
			putU16(&heads, v)
		}
		heads.Write([]byte{sffFormatPNG32, 32})
		putU32(&heads, uint32(at))
		putU32(&heads, uint32(buf.Len()+4))
		putU32(&heads, 0) // palette 0, offsets relative to ldata
	}
	list := out.Len()
	out.Write(stock[listOfs : listOfs+count*sffSpriteHdr])
	out.Write(heads.Bytes())
	b := out.Bytes()
	le.PutUint32(b[36:], uint32(list))
	le.PutUint32(b[40:], uint32(count+len(add)))
	return b, nil
}
