package main

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Which reaction an attack causes. On a hit (0x471BBA) the victim's
// pending reaction (+0xCA) is a word of the table at 0x4AF5B0, row
// (class + rank) * 16: rank is byte 6 of the attack's action descriptor
// (+0xC8), class comes from 0x471B99 by the victim's +0x116 (0 for a
// normal victim). In the row, +4 is used for a standing victim, +8 for a
// crouching one, +12 in the air; bit 15 only clears a flag. Normals mostly
// give the basic reactions (1, 4, 7 ...) whose numbers are in 0x4A4D68
// (hitreact.go); specials give their own (0x47 knocked down, 0x82 thrown
// high, ...), which samgen plays on the victim from its own traced run.
const (
	reactionRowVA   = 0x4af5b0
	reactionClassVA = 0x471b99
	reactionState   = 6000 // + id, in every character
)

// ReactionID is the reaction a standing victim gets from action id of
// kind 1, or -1.
//
// boxHi is the high byte of the attack box's attribute: the hit copies it
// to the victim's +0x116, whose low 5 bits pick the class (0x471B99) and
// whose bit 7 moves a standing victim from +4 to +8 in the row (0x471C82).
func ReactionID(ch *Character, id byte, boxHi int) int {
	base, ok := ch.Exe.u32(actionDescVA + 4*uint32((ch.No*2)*8+1))
	if !ok || base == 0 {
		return -1
	}
	d := ch.Exe.Bytes(base+8*uint32(id), 8)
	cls := byteAt(ch.Exe, reactionClassVA+uint32(boxHi&0x1f))
	if d == nil || cls < 0 {
		return -1
	}
	off := uint32(4)
	if boxHi&0x80 != 0 {
		off += 4
	}
	w := ch.Exe.Bytes(reactionRowVA+16*uint32(cls+int(d[6]))+off, 2)
	if w == nil {
		return -1
	}
	return int(binary.LittleEndian.Uint16(w) & 0xff)
}

// customReactions are the reaction ids any attack can cause that are not
// basic ones: the union over the whole row table, so every character can
// receive every one.
func customReactions(ch *Character) []int {
	seen := map[int]bool{}
	var out []int
	for row := 0; row < 0x100; row++ {
		b := ch.Exe.Bytes(reactionRowVA+16*uint32(row), 16)
		if b == nil {
			break
		}
		for k := 2; k < 8; k += 2 { // standing, crouching, air
			id := int(binary.LittleEndian.Uint16(b[2*k:]) & 0xff)
			if id == 0 || seen[id] {
				continue
			}
			seen[id] = true
			if _, basic := HitReactionFor(ch, id); !basic {
				out = append(out, id)
			}
		}
	}
	return out
}

// WriteReactions writes this character's own states for the custom
// reactions: the game's run of kind-3 action id on this character, tick by
// tick, ending standing.
func (b *Built) WriteReactions(ch *Character) string {
	var sb strings.Builder
	for _, id := range customReactions(ch) {
		state := reactionState + id
		tr, err := TraceAction(ch, 3, id, 400, false, false)
		ok := err == nil && len(tr) >= 2 && len(tr) < 400
		for i := 0; ok && i < len(tr); i++ {
			_, ok = b.raw[tr[i].Anim]
		}
		if !ok {
			// Every character needs every reaction state an opponent's
			// HitDef can name; without a usable run, fall as from a hit.
			fmt.Fprintf(&sb, "; hit reaction %02X (no usable run: falls)\n[Statedef %d]\ntype = A\nmovetype = H\nphysics = N\nctrl = 0\n\n[State %d, Fall]\ntype = SelfState\ntrigger1 = 1\nvalue = 5050\n\n", id, state, state)
			continue
		}
		fmt.Fprintf(&sb, `; hit reaction %02X (game kind-3 action, traced on this character)
[Statedef %d]
type = A
movetype = H
physics = N
ctrl = 0
velset = 0, 0
anim = %d

`, id, state, rawBase+tr[0].Anim)
		writePath(&sb, state, tracePath(tr, 0))
		if ch.Disarms[id] && ch.No != 0x10 && ch.No != 0x11 {
			// This reaction knocks the weapon away (0x4AFF61).
			fmt.Fprintf(&sb, "[State %d, Disarm]\ntype = VarSet\ntrigger1 = Time = 0\nvar(%d) = 1\n\n", state, varDisarmed)
			fmt.Fprintf(&sb, "[State %d, Drop]\ntype = VarSet\ntrigger1 = Time = 0\nfvar(%d) = Pos X + CameraPos X\n\n", state, varDropX)
		}
		if v := ch.Voices[id]; len(v) > 0 && b.sounds[v[0]] {
			g, k := sndKey(v[0])
			fmt.Fprintf(&sb, "[State %d, Voice]\ntype = PlaySnd\ntrigger1 = Time = 0\nvalue = %d, %d\nchannel = 1\n\n", state, g, k)
		}
		// Knocked out: stay down where the run lands (the common 5110
		// moves on to lying defeated) instead of getting up with it, or
		// the round waits for the loser before the win poses.
		fmt.Fprintf(&sb, `[State %[1]d, Defeated]
type = SelfState
trigger1 = !Alive && Time >= %[2]d && Pos Y >= 0
value = 5110

`, state, releaseTick(tracePath(tr, 0)))
		fmt.Fprintf(&sb, `[State %d, Land]
type = PosSet
trigger1 = Time >= %d
y = 0

[State %d, Done]
type = SelfState
trigger1 = Time >= %d
value = 0
ctrl = 1

`, state, len(tr), state, len(tr))
	}
	return sb.String()
}
