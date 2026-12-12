package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// Synthetic script exercising every opcode the interpreter at 0x41FFC4
// accepts, laid out byte for byte as PLY_xx.PRG stores it.
func TestParsePlyOpcodes(t *testing.T) {
	var b []byte
	u16 := func(v uint16) { b = binary.LittleEndian.AppendUint16(b, v) }
	b = binary.LittleEndian.AppendUint32(b, 4) // one animation, at offset 4

	// Frame 0: 2 pieces, time 5, flags 0x1240, commands:
	//   0x24 with two boxes (one attack), 0x20 move (-4, +3), 0x08 call 7.
	// Slots: 0x24 takes 3*2+1 = 7, move 2, call 1 -> 10.
	b = append(b, 0x40|10, 5)
	u16(0x1240)
	b = append(b, 1, 0x24)                    // two boxes
	b = append(b, 0x80, 0x00, 2, 16, 0xf2, 2) // attack box
	b = append(b, 0x00, 0x00, 0xfa, 11, 0xea, 17)
	b = append(b, 2, 0x20, 0xfc, 3) // dx sign bit set: -4, dy +3
	u16(0x0800 | 7)
	u16(0x068f)
	u16(0x8695) // bit 15 is masked off
	// Frame 1: one piece, loop.
	b = append(b, 0x01, 3)
	u16(0)
	u16(0x0400)
	u16(0x0698)

	p, err := ParsePly(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Anims) != 1 || len(p.Anims[0].Frames) != 2 {
		t.Fatalf("got %+v", p.Anims)
	}
	f := p.Anims[0].Frames[0]
	if f.Time != 5 || f.Flags != 0x1240 || f.DX != -4 || f.DY != 3 {
		t.Errorf("frame 0 header/move: %+v", f)
	}
	if len(f.Sprites) != 2 || f.Sprites[0] != 0x68f || f.Sprites[1] != 0x695 {
		t.Errorf("frame 0 sprites: %X", f.Sprites)
	}
	if len(f.Boxes) != 2 || !f.Boxes[0].Attack || f.Boxes[1].Attack {
		t.Errorf("frame 0 boxes: %+v", f.Boxes)
	}
	if len(f.Calls) != 1 || f.Calls[0] != (Call{Op: 8, Arg: 7}) {
		t.Errorf("frame 0 calls: %+v", f.Calls)
	}
	if !p.Anims[0].Frames[1].Loop {
		t.Error("frame 1 should loop")
	}
}

// The collision routine scales every box byte by four: left = 4a, width = 4b.
func TestBoxRect(t *testing.T) {
	x1, y1, x2, y2 := Box{A: -6, B: 11, C: -22, D: 17}.Rect()
	if x1 != -24 || x2 != 20 || y1 != -88 || y2 != -20 {
		t.Errorf("got %d,%d %d,%d", x1, y1, x2, y2)
	}
}

func TestPivotSignExtension(t *testing.T) {
	g := &Game1{b: make([]byte, pivotTableOff+maxSpriteID*3)}
	copy(g.b[pivotTableOff+3:], []byte{0xC0 | 0x10, 0x20, 0x30}) // x hi -1, y hi +1
	p := g.Pivot(1)
	if p.X != -256+0x20 || p.Y != 256+0x30 {
		t.Errorf("got %+v", p)
	}
}

// With the user's own game data present (SAMSHO2_GAME pointing at the folder
// holding SAMURAI2.EXE), every embedded script must decode.
func TestRealData(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	if _, err := os.Stat(filepath.Join(game, "SAMURAI2.EXE")); err != nil {
		t.Skip(err)
	}
	nos := AllCharacters(game)
	if len(nos) != 17 {
		t.Errorf("expected 17 characters, found %d", len(nos))
	}
	for _, no := range nos {
		ch, err := LoadCharacter(game, no)
		if err != nil {
			t.Fatal(err)
		}
		if len(ch.Ply.Anims) < 600 || len(ch.Ply.Warnings) > 2 {
			t.Errorf("character %d: %d animations, %d undecodable", no, len(ch.Ply.Anims), len(ch.Ply.Warnings))
		}
	}
}
