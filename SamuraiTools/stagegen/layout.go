package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
)

// How the game puts a stage together, read out of SAMURAI2.EXE:
//
//   - stageLayerTable has one 4-byte entry per character number n: a u16
//     timer value, then the main and the far layer's record ID + 1. The
//     record may sit in any .BGR file: Haohmaru's (0) and Ukyo's (5) stages
//     share B001.BGR, Earthquake's sky (10) also hangs over Cham Cham's.
//   - stageSetupTable points at the stage's setup code (FUN_0042146e jumps
//     through it), which calls 0x421597 with a far plane kind and an ID + 1.
//   - farKindTable, 8 bytes a kind: u16, x, y, scroll mode.
//
// Scroll modes (jump table 0x4220E1): 2 follows the camera and only drops
// into view when the game zooms out, 3 and 4 follow at half speed at a fixed
// height, 9 drifts half a pixel a frame whatever the camera does.
//
// A plane at (x, y) is drawn at screen (-x, -(y+16)): the picture starts on
// Neo Geo line 16. This matched the running game to the pixel (frames in
// capture/play1: main layer at -304 at rest, half-speed skies at -26).
const (
	stageLayerTable = 0x421bf6
	stageSetupTable = 0x42154f
	farKindTable    = 0x42160f
	farPlaneCall    = 0x421597
	stageUnused     = 0x0a

	pictureTop  = 16
	mainRestY   = 0x120 // camera Y at rest, 0x42146E
	tilemapRows = 512
)

// Scroll modes of the far plane.
const (
	farNone  = 0
	farZoom  = 2
	farHalf  = 3
	farHalf2 = 4
	farDrift = 9
)

// StageLayout is what one character's stage is made of.
type StageLayout struct {
	Main    uint16 // record ID of the main layer
	Far     uint16 // record ID of the far layer, when FarMode is not farNone
	FarMode int
	FarY    int // screen Y of the far layer's top line
}

// LoadLayout reads the layout of character n's stage; ok is false when the
// character has none.
func LoadLayout(exe []byte, n int) (StageLayout, bool, error) {
	var l StageLayout
	if n < 0 || n >= stagePalCount-1 || n == stageUnused {
		return l, false, nil
	}
	entry, err := exeVA(exe, stageLayerTable+4*uint32(n), 4)
	if err != nil {
		return l, false, err
	}
	if entry[2] == 0 {
		return l, false, nil
	}
	l.Main = uint16(entry[2]) - 1

	ptr, err := exeVA(exe, stageSetupTable+4*uint32(n), 4)
	if err != nil {
		return l, false, err
	}
	kind, id, found, err := farPlaneArgs(exe, binary.LittleEndian.Uint32(ptr))
	if err != nil || !found {
		return l, err == nil, err
	}
	k, err := exeVA(exe, farKindTable+8*kind, 8)
	if err != nil {
		return l, false, err
	}
	l.Far = uint16(id) - 1
	l.FarMode = int(k[6])
	l.FarY = -(int(binary.LittleEndian.Uint16(k[4:])) + pictureTop)
	return l, true, nil
}

// farPlaneArgs walks a stage's setup code for its call to farPlaneCall and
// returns the two arguments, stored just before it in the emulated registers
// 0x614DA0 and 0x614DA4. The code is straight-line up to its RET.
func farPlaneArgs(exe []byte, va uint32) (kind, id uint32, found bool, err error) {
	for i := 0; i < 64; i++ {
		op, err := exeVA(exe, va, 10)
		if err != nil {
			return 0, 0, false, err
		}
		switch {
		case op[0] == 0xc7 && op[1] == 0x05: // MOV dword [addr], imm32
			switch v := binary.LittleEndian.Uint32(op[6:]); binary.LittleEndian.Uint32(op[2:]) {
			case 0x614da0:
				kind = v
			case 0x614da4:
				id = v
			}
			va += 10
		case op[0] == 0xe8: // CALL rel32
			to := va + 5 + binary.LittleEndian.Uint32(op[1:])
			if to == farPlaneCall {
				return kind, id, true, nil
			}
			va += 5
		case op[0] == 0xc3: // RET
			return 0, 0, false, nil
		case op[0] == 0x8b && op[1] == 0x3d: // MOV EDI, [addr]
			va += 6
		case op[0] == 0x66 && op[1] == 0x8b && op[2] == 0x47: // MOV AX, [EDI+d8]
			va += 4
		case op[0] == 0x66 && op[1] == 0xa3: // MOV [addr], AX
			va += 6
		default:
			return 0, 0, false, fmt.Errorf("stage setup at %#x: unexpected code % x", va, op[:4])
		}
	}
	return 0, 0, false, fmt.Errorf("stage setup does not end")
}

// unwrap turns a 512-line tilemap into the picture the camera sees. The game
// scrolls past the bottom line back to line 0, so the floor's front edge,
// from the fighters' feet down, is stored at the top of the layer. The result
// starts at the highest line the camera reaches and ends below the screen.
func unwrap(src *image.NRGBA, from, rows int) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), rows))
	for y := 0; y < rows; y++ {
		sy := b.Min.Y + (from+y)%b.Dy()
		draw.Draw(dst, image.Rect(0, y, b.Dx(), y+1), src, image.Pt(b.Min.X, sy), draw.Src)
	}
	return dst
}
