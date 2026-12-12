package main

import (
	"encoding/binary"
	"fmt"
)

// PLY_xx.PRG holds one character's animation scripts. It is loaded at
// 0x521060 for player 1 and 0x52B060 for player 2, and interpreted by
// FUN_0041ffc4 every frame. Layout, as read by that routine:
//
//	u32 offset[n]          offset of animation i, from the file start;
//	                       n = offset[0] / 4
//
// An animation is a run of frames:
//
//	u8   b0     bits 0-5: command slot count, bits 6-7: sprite pieces - 1
//	u8   time   frame length in ticks; the counter at object +0x7D
//	u16  flags  stored at object +0x74; bit 15 flips the frame
//	     commands, each a u16 whose high byte & 0xFC is the opcode
//	u16  sprite[pieces]  global sprite numbers, bit 15 masked off
//
// Opcodes (jump table at 0x42014F):
//
//	0x00  end: hold this frame for good                        1 slot
//	0x04  loop: restart the animation                           1 slot
//	0x08  call 0x419EEC with arg & 0x3FF on the first tick      1 slot
//	0x0C  call 0x419EC7 with arg & 0x3FF and x on the first tick 1 slot
//	0x10  set object +0x78 = arg & 0x3FF on the first tick      1 slot
//	0x20  move: s9 dx, s9 dy (sign bits in byte 0)              2 slots
//	0x24  boxes: n = byte 0 + 1, then n * {u16 attr, u8 a,b,c,d} 3n+1 slots
//
// A 0x24 box whose attribute byte 0 has bit 7 set goes to the list at object
// +0x26, otherwise to the list at +0x3A.

type Box struct {
	Attr       uint16
	A, B, C, D int8
	Attack     bool // landed in the +0x26 list
}

type Frame struct {
	Time    int
	Flags   uint16
	Sprites []int
	Boxes   []Box
	Calls   []Call
	DX, DY  int
	SetFlag int // -1 when the frame does not set +0x78
	End     bool
	Loop    bool
}

type Call struct {
	Op  int
	Arg int
}

type Anim struct {
	No     int
	Frames []Frame
}

type Ply struct {
	Anims []Anim
	// Warnings lists slots whose script does not decode. The game would hit
	// INT3 on an opcode above 0x27, so such slots are never played; they are
	// kept empty rather than failing the whole character.
	Warnings []string
}

func ParsePly(b []byte) (*Ply, error) {
	if len(b) < 4 {
		return nil, fmt.Errorf("PLY too short")
	}
	first := int(binary.LittleEndian.Uint32(b))
	if first%4 != 0 || first > len(b) || first == 0 {
		return nil, fmt.Errorf("PLY: implausible table size %d", first)
	}
	n := first / 4
	p := &Ply{}
	for i := 0; i < n; i++ {
		off := int(binary.LittleEndian.Uint32(b[i*4:]))
		var a Anim
		var err error
		if off >= len(b) {
			err = fmt.Errorf("offset 0x%X past end of file", off)
		} else {
			a, err = parseAnim(b, off)
		}
		if err != nil {
			p.Warnings = append(p.Warnings, fmt.Sprintf("animation %d: %v", i, err))
			a = Anim{}
		}
		a.No = i
		p.Anims = append(p.Anims, a)
	}
	return p, nil
}

// maxFrames bounds a script that never reaches an end or loop opcode. The
// game would run off into the next animation; so do we, but not forever.
const maxFrames = 64

func parseAnim(b []byte, off int) (Anim, error) {
	var a Anim
	for f := 0; f < maxFrames; f++ {
		if off+4 > len(b) {
			return a, fmt.Errorf("frame %d header past end of file", f)
		}
		fr := Frame{SetFlag: -1}
		b0 := b[off]
		slots := int(b0 & 0x3f)
		pieces := int(b0>>6) + 1
		fr.Time = int(b[off+1])
		fr.Flags = binary.LittleEndian.Uint16(b[off+2:])
		off += 4
		for slots > 0 {
			if off+2 > len(b) {
				return a, fmt.Errorf("frame %d command past end of file", f)
			}
			op := int(b[off+1] & 0xfc)
			arg := int(binary.LittleEndian.Uint16(b[off:]) & 0x3ff)
			switch op {
			case 0x00:
				fr.End = true
				off += 2
				slots = 0
				continue
			case 0x04:
				fr.Loop = true
				off += 2
				slots = 0
				continue
			case 0x08, 0x0c:
				fr.Calls = append(fr.Calls, Call{Op: op, Arg: arg})
				off += 2
				slots--
			case 0x10:
				fr.SetFlag = arg
				off += 2
				slots--
			case 0x20:
				if off+4 > len(b) {
					return a, fmt.Errorf("frame %d move past end of file", f)
				}
				dx, dy := int(b[off+2]), int(b[off+3])
				if b[off]&2 != 0 {
					dx -= 0x100
				}
				if b[off]&1 != 0 {
					dy -= 0x100
				}
				fr.DX += dx
				fr.DY += dy
				off += 4
				slots -= 2
			case 0x24:
				n := int(b[off]) + 1
				off += 2
				if off+6*n > len(b) {
					return a, fmt.Errorf("frame %d boxes past end of file", f)
				}
				for k := 0; k < n; k++ {
					fr.Boxes = append(fr.Boxes, Box{
						Attr:   binary.LittleEndian.Uint16(b[off:]),
						Attack: b[off]&0x80 != 0,
						A:      int8(b[off+2]), B: int8(b[off+3]),
						C: int8(b[off+4]), D: int8(b[off+5]),
					})
					off += 6
				}
				slots -= 3*n + 1
			default:
				return a, fmt.Errorf("frame %d: unknown opcode 0x%02X at 0x%X", f, op, off)
			}
		}
		if off+2*pieces > len(b) {
			return a, fmt.Errorf("frame %d sprites past end of file", f)
		}
		for k := 0; k < pieces; k++ {
			fr.Sprites = append(fr.Sprites, int(binary.LittleEndian.Uint16(b[off+2*k:])&0x7fff))
		}
		off += 2 * pieces
		a.Frames = append(a.Frames, fr)
		if fr.End || fr.Loop {
			return a, nil
		}
	}
	return a, nil
}
