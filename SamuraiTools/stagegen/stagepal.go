package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The palette a stage is drawn with is palette RAM (0x780000), which the
// game fills from the bank library in GAME1.PRG (from 0x14000, 32 bytes a
// bank of 16 colours) rather than using the library as it lies:
//
//	RAM banks 0-15     library banks 0-15    (FUN_00422ae5, 0x514D60)
//	RAM banks 32-207   library banks 288-463 (0x517160: 0x3F + 0x2F + ... banks)
//	RAM banks 208-255  the stage's own block: the pointer at stagePalTable
//	                   + 4*n for the home stage of character n (B0nn, nn = n+1)
//
// This was read off the running game: palette RAM during a fight on
// Kyoshiro's stage matched this layout bank for bank.
const (
	game1Base     = 0x500d60 // where GAME1.PRG is loaded
	stagePalTable = 0x422d44 // 19 pointers, one per character's stage
	stagePalCount = 19
	stageBanks    = 48 // RAM banks 208-255
	commonFrom    = 32
	commonTo      = 208
	commonLibrary = 288
)

// exeVA reads a little-endian u32 at a virtual address of SAMURAI2.EXE.
func exeVA(exe []byte, va uint32, n int) ([]byte, error) {
	pe := int(binary.LittleEndian.Uint32(exe[0x3c:]))
	secs := int(binary.LittleEndian.Uint16(exe[pe+6:]))
	opt := int(binary.LittleEndian.Uint16(exe[pe+20:]))
	base := binary.LittleEndian.Uint32(exe[pe+24+28:])
	for i := 0; i < secs; i++ {
		s := exe[pe+24+opt+40*i:]
		vaddr, raw, ptr := binary.LittleEndian.Uint32(s[12:]), binary.LittleEndian.Uint32(s[16:]), binary.LittleEndian.Uint32(s[20:])
		if va >= base+vaddr && va+uint32(n) <= base+vaddr+raw {
			o := ptr + va - base - vaddr
			return exe[o : o+uint32(n)], nil
		}
	}
	return nil, fmt.Errorf("address %#x not in the executable", va)
}

// StagePalette builds palette RAM for stage base (B001..B013); ok is false
// for stages without an entry in the table (the special stages).
func StagePalette(prg, exe []byte, base string) (*Palette, bool) {
	lib := func(bank int) []byte {
		o := PaletteOffsetInPRG + 32*bank
		if o+32 > len(prg) {
			return nil
		}
		return prg[o : o+32]
	}
	var p Palette
	put := func(ram, libBank int) {
		if b := lib(libBank); b != nil {
			for i := 0; i < 16; i++ {
				p[16*ram+i] = binary.LittleEndian.Uint16(b[2*i:])
			}
		}
	}
	for b := 0; b < 16; b++ {
		put(b, b)
	}
	for b := commonFrom; b < commonTo; b++ {
		put(b, commonLibrary+b-commonFrom)
	}
	no, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(base), "B0"), 16, 32)
	if err != nil || !strings.HasPrefix(strings.ToUpper(base), "B0") || no < 1 || no > stagePalCount {
		return &p, false
	}
	ptr, err := exeVA(exe, stagePalTable+4*uint32(no-1), 4)
	if err != nil {
		return &p, false
	}
	first := (int(binary.LittleEndian.Uint32(ptr)) - game1Base - PaletteOffsetInPRG) / 32
	for b := 0; b < stageBanks; b++ {
		put(commonTo+b, first+b)
	}
	return &p, true
}

func loadExe(data string) []byte {
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Clean(data)), "SAMURAI2.EXE"))
	if err != nil {
		return nil
	}
	return b
}
