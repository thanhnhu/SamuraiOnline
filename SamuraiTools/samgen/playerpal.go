package main

import (
	"encoding/binary"
	"fmt"
	"image/color"
)

// Player palettes, from FUN_00422da2 / FUN_00422fa1.
//
// Each player gets eight 16-colour palettes copied into palette RAM at
// 0x780200 (player 1, banks 0x100-0x170) or 0x780300 (player 2, banks
// 0x180-0x1F0 - the blitter adds 0x80 through the object's palette add).
// The source is entry
//
//	slotTable[charNo] + colour
//
// of the pointer table at 0x422F11, where slotTable is the byte table at
// 0x422D90 and colour is 0 for the first colour set and 18 for the second.
// The pointers land in GAME1.PRG + 0x14200.., which is therefore a palette
// store rather than a run-time snapshot.
const (
	palSlotTableVA = 0x422d90
	palPtrTableVA  = 0x422f11
	palPtrCount    = 36
	palSetColours  = 8 * 16
)

func playerPaletteOffset(e *Exe, no, colour int) (int, error) {
	slots := e.Bytes(palSlotTableVA, 18)
	ptrs := e.Bytes(palPtrTableVA, palPtrCount*4)
	if slots == nil || ptrs == nil {
		return 0, fmt.Errorf("palette tables not in image")
	}
	if no < 0 || no >= len(slots) {
		return 0, fmt.Errorf("character %d has no palette slot", no)
	}
	idx := int(slots[no]) + 18*colour
	if idx >= palPtrCount {
		return 0, fmt.Errorf("palette index %d out of range", idx)
	}
	va := binary.LittleEndian.Uint32(ptrs[idx*4:])
	return int(va) - game1LoadVA, nil
}

// PlayerPalette returns palette RAM as the game sets it up for a fight with
// this character on the player 1 side: the base image with banks
// 0x100-0x17F replaced by the character's colours.
func (ch *Character) PlayerPalette(colour int) ([]color.RGBA, error) {
	ram := ch.Game1.FightPalette()
	off, err := playerPaletteOffset(ch.Exe, ch.No, colour)
	if err != nil {
		return nil, err
	}
	for i := 0; i < palSetColours; i++ {
		p := off + i*2
		if p+1 >= len(ch.Game1.b) {
			return nil, fmt.Errorf("palette at GAME1+0x%X runs off the file", off)
		}
		ram[0x100+i] = rgb555(binary.LittleEndian.Uint16(ch.Game1.b[p:]))
	}
	return ram, nil
}
