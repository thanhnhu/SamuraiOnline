package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
)

// SAMURAI2.EXE carries several data files inside its .data section and looks
// them up by name before trying the disk (FUN_004e0610). The table at VA
// 0x706908 is {char *name, void *data, u32 size}, terminated by a null name.
// PLY_xx.PRG - the per-character animation scripts - exist only there.
const embeddedTableVA = 0x706908

type peSection struct {
	va, vsize, raw, rawSize uint32
}

type Exe struct {
	b        []byte
	sections []peSection
	Embedded map[string][]byte
}

func LoadExe(path string) (*Exe, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 0x40 || string(b[:2]) != "MZ" {
		return nil, fmt.Errorf("%s: not a PE image", path)
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	if string(b[pe:pe+4]) != "PE\x00\x00" {
		return nil, fmt.Errorf("%s: missing PE signature", path)
	}
	n := int(binary.LittleEndian.Uint16(b[pe+6:]))
	optSize := int(binary.LittleEndian.Uint16(b[pe+20:]))
	base := binary.LittleEndian.Uint32(b[pe+24+28:])
	e := &Exe{b: b, Embedded: map[string][]byte{}}
	for i := 0; i < n; i++ {
		s := b[pe+24+optSize+40*i:]
		e.sections = append(e.sections, peSection{
			va:      base + binary.LittleEndian.Uint32(s[12:]),
			vsize:   binary.LittleEndian.Uint32(s[8:]),
			rawSize: binary.LittleEndian.Uint32(s[16:]),
			raw:     binary.LittleEndian.Uint32(s[20:]),
		})
	}
	if err := e.readEmbedded(); err != nil {
		return nil, err
	}
	return e, nil
}

// Bytes returns n bytes at virtual address va, or nil when the range is not
// backed by file data.
func (e *Exe) Bytes(va uint32, n int) []byte {
	for _, s := range e.sections {
		if va >= s.va && va+uint32(n) <= s.va+s.rawSize {
			off := s.raw + (va - s.va)
			return e.b[off : off+uint32(n)]
		}
	}
	return nil
}

func (e *Exe) cstr(va uint32) string {
	var sb strings.Builder
	for i := uint32(0); i < 64; i++ {
		c := e.Bytes(va+i, 1)
		if c == nil || c[0] == 0 {
			break
		}
		sb.WriteByte(c[0])
	}
	return sb.String()
}

func (e *Exe) readEmbedded() error {
	for va := uint32(embeddedTableVA); ; va += 12 {
		ent := e.Bytes(va, 12)
		if ent == nil {
			return fmt.Errorf("embedded file table runs off the image at 0x%X", va)
		}
		name := binary.LittleEndian.Uint32(ent)
		if name == 0 {
			break
		}
		data := binary.LittleEndian.Uint32(ent[4:])
		size := int(binary.LittleEndian.Uint32(ent[8:]))
		d := e.Bytes(data, size)
		if d == nil {
			return fmt.Errorf("embedded file at 0x%X is not backed by the image", data)
		}
		e.Embedded[strings.ToUpper(e.cstr(name))] = d
	}
	if len(e.Embedded) == 0 {
		return fmt.Errorf("no embedded files found; is this the 1997 SAMURAI2.EXE?")
	}
	return nil
}
