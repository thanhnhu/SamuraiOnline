package main

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// The ninjas' and Earthquake's vanishing trick (F,B,DB,D,DF,F + slash).
// Its script (step 0x4A066C) does not move the character by a distance:
// it puts it at a place on the screen, 80 px from the left edge of the
// camera's view (x - screen x), and a decoy (object type 8, a still copy)
// 160 px further on, facing each other; with the move's other strength
// (id other than 0x29, or 0x2F for Earthquake, 0x4A0754) the two swap
// sides. A traced path cannot say that, so the jump becomes a PosSet from
// the camera and the decoy an Explod.
const (
	teleportStepVA = 0x4a066c
	teleportNear   = 80  // px from the screen's left edge
	teleportFar    = 240 // the decoy's, or the character's when swapped
	teleportJump   = 100 // a path step this long is the vanish, not movement
)

// teleportMove reports whether action id is the trick, and whether the
// character comes out on the left.
func teleportMove(ch *Character, id int) (ok, left bool) {
	p := actionScript(ch.Exe, ch.No, 0, 1, byte(id))
	if p == 0 {
		return false, false
	}
	for k := uint32(0); k < 24; k++ {
		r := ch.Exe.Bytes(p+6*k, 6)
		if r == nil {
			break
		}
		if binary.LittleEndian.Uint32(r)&0xffffff == teleportStepVA {
			base := 0x29
			if ch.No == 0x08 {
				base = 0x2f
			}
			return true, id == base
		}
	}
	return false, false
}

// teleportPath is path without the vanishing jumps, and the tick of the
// first of them (-1 when there is none).
func teleportPath(path []PathTick) ([]PathTick, int) {
	out := append([]PathTick(nil), path...)
	at := -1
	for t, p := range out {
		if p.DX >= teleportJump || p.DX <= -teleportJump {
			if at < 0 {
				at = t
			}
			out[t].DX = 0
		}
	}
	return out, at
}

func (b *Built) writeTeleport(sb *strings.Builder, n Normal, at int, left bool) {
	x, face := teleportNear-160, 1
	if !left {
		x, face = teleportFar-160, -1
	}
	fmt.Fprintf(sb, `[State %[1]d, Vanish]
type = PosSet
trigger1 = Time = %[2]d
x = CameraPos X + %[3]d

[State %[1]d, Face]
type = Turn
trigger1 = Time = %[2]d && Facing != %[4]d

`, n.State, at, x, face)
	if n.Projectile == nil || len(n.Projectile.Ticks) == 0 {
		return
	}
	decoy := n.Projectile.Ticks[0].Anim
	if _, ok := b.raw[decoy]; !ok {
		return
	}
	// The decoy stands 160 px in front, facing back.
	fmt.Fprintf(sb, `[State %[1]d, Decoy]
type = Explod
trigger1 = Time = %[2]d + 1
anim = %[3]d
postype = p1
pos = %[4]d, 0
facing = -1
removetime = 90
sprpriority = 1
ownpal = 1

`, n.State, at, rawBase+decoy, teleportFar-teleportNear)
}
