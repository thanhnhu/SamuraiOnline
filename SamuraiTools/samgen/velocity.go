package main

import "encoding/binary"

// Per-character velocities. FUN_0048CA54 takes D0 = flags<<8 | index and
// reads {s16 vx, s16 vy} (8.8 px per tick) from the table whose pointer for
// character n is at 0x4A34E2 + 4n; flag 0x20 clear adds 0x10 to the index,
// 0x10 clear marks the object airborne, 0x08 advances the script, 0x04 ends
// the action, 0x02 only returns the pair. The script helpers shared by every
// character use:
//
//	0x3000 / 0x3001 (0x48D935 / 0x48D944)   walk forward / back: index 0, 1
//	0x2802 / 0x2803 / 0x2804                jump forward / back / up: 2, 3, 4
//	0x3205 (0x46B4B8, every airborne tick)  gravity: vy of index 5
//
// Projectiles read the same table with their owner's index (proj.go).
const velocityTableVA = 0x4a34e2

type Velocities struct {
	WalkFwd, WalkBack   float64
	JumpFwdX, JumpBackX float64
	JumpY               float64 // straight up; Ikemen uses one jump height
	JumpFwdY, JumpBackY float64
	Gravity             float64 // added to vy every airborne tick (0x46B4B8, index 5)
}

func velocityPair(e *Exe, ch, index int) (vx, vy float64, ok bool) {
	t, ok := e.u32(velocityTableVA + 4*uint32(ch))
	if !ok || t == 0 {
		return 0, 0, false
	}
	b := e.Bytes(t+4*uint32(index), 4)
	if b == nil {
		return 0, 0, false
	}
	return float64(int16(binary.LittleEndian.Uint16(b))) / 256, float64(int16(binary.LittleEndian.Uint16(b[2:]))) / 256, true
}

// CharacterVelocities reads walk and jump speeds; ok is false when the
// table is missing.
func CharacterVelocities(ch *Character) (v Velocities, ok bool) {
	var oks [5]bool
	v.WalkFwd, _, oks[0] = velocityPair(ch.Exe, ch.No, 0)
	v.WalkBack, _, oks[1] = velocityPair(ch.Exe, ch.No, 1)
	v.JumpFwdX, v.JumpFwdY, oks[2] = velocityPair(ch.Exe, ch.No, 2)
	v.JumpBackX, v.JumpBackY, oks[3] = velocityPair(ch.Exe, ch.No, 3)
	_, v.JumpY, oks[4] = velocityPair(ch.Exe, ch.No, 4)
	_, v.Gravity, _ = velocityPair(ch.Exe, ch.No, 5)
	for _, o := range oks {
		if !o {
			return v, false
		}
	}
	// A table that does not look like walk/jump data (forward walk not
	// forward, no upward jump) is not used.
	return v, v.WalkFwd > 0 && v.WalkBack < 0 && v.JumpY < 0 && v.Gravity > 0
}
