package main

import (
	"fmt"
	"strings"
)

// Bodies and slow motion: what samgen hands to the engine's samsho2.go.
//
// Each player has one body box per posture for pushing (0x473F3C, 16 bytes a
// character: standing, crouching +4, airborne +8, lying +12; each {half width,
// left/2 - 256, half height, top/2 - 256}, forward positive). A player moves
// the opponent out of its box by at most 4 px a tick (0x473DFF). Actions with
// bit 7 of descriptor byte 5 (+0xFF) neither push nor are pushed: Ukyo's dash
// slash runs through its victim, and nobody bumps into a fallen player.
//
// A hit slows the match to half speed for a number of ticks (0x46AADE) taken
// from 0x4A55D8 by damage/4 in 128ths of a life bar, 0x4A55F8 from 64 up and
// 0x4A55FA when a special does the hitting.
const (
	bodyBoxVA     = 0x473f3c
	bodyStepVA    = 0x473e0f // the 4 of "at most 4 px"
	hitSlowVA     = 0x4a55d8
	hitSlowBigVA  = 0x4a55f8
	hitSlowSpecVA = 0x4a55fa
	noBodyFlag    = 0x80
	hitSlowMap    = "_iksys_hitslow"
)

// bodyBox is x1, y1, x2, y2 of a posture: 0 standing, 1 crouching, 2 in the
// air, 3 lying.
func bodyBox(ch *Character, posture int) ([4]int, bool) {
	b := ch.Exe.Bytes(bodyBoxVA+16*uint32(ch.No)+4*uint32(posture), 4)
	if b == nil || b[0] == 0 {
		return [4]int{}, false
	}
	x, y := 2*(int(b[1])-256), 2*(int(b[3])-256)
	return [4]int{x, y, x + 2*int(b[0]), y + 2*int(b[2])}, true
}

// WriteBodies is the size boxes for [Size] and the [Constants] that turn the
// game's way of pushing on.
func WriteBodies(ch *Character) (size, constants string) {
	for i, name := range []string{"stand", "crouch", "air", "down"} {
		b, ok := bodyBox(ch, i)
		if !ok {
			return "", ""
		}
		size += fmt.Sprintf("%s.sizebox = %d, %d, %d, %d\n", name, b[0], b[1], b[2], b[3])
	}
	step, _ := ch.Exe.u32(bodyStepVA)
	return size, fmt.Sprintf("[Constants]\npush.step = %d\n\n", step&0xffff)
}

// bodiless says whether action id of a kind leaves the body out of play.
func bodiless(ch *Character, kind, id int) bool {
	base, ok := ch.Exe.u32(actionDescVA + 4*uint32((ch.No*2)*8+kind))
	if !ok || base == 0 {
		return false
	}
	b := ch.Exe.Bytes(base+8*uint32(id), 8)
	return b != nil && b[5]&noBodyFlag != 0
}

func writeBodiless(sb *strings.Builder, state int) {
	fmt.Fprintf(sb, "[State %d, Through]\ntype = PlayerPush\ntrigger1 = 1\nvalue = 0\nignorehitpause = 1\n\n", state)
}

// hitSlowTicks is how long a hit of damage (128ths of a bar) slows the match.
func hitSlowTicks(e *Exe, damage int, special bool) int {
	switch {
	case special:
		return exeWord(e, hitSlowSpecVA)
	case damage >= 64:
		return exeWord(e, hitSlowBigVA)
	}
	return exeWord(e, hitSlowVA+2*uint32(damage/4))
}

// WriteHitSlow starts the slow motion from the victim (state -2), on the
// first tick of a reaction, as firstHit says. Being thrown is left out: its
// damage comes later, so GetHitVar still holds that of an earlier hit.
func WriteHitSlow(e *Exe, firstHit string) string {
	d := fmt.Sprintf("(GetHitVar(damage) * %d / LifeMax)", lifeFull)
	expr := fmt.Sprint(hitSlowTicks(e, 0, false))
	for i := 4; i <= 64; i += 4 {
		expr = fmt.Sprintf("ifelse(%s >= %d, %d, %s)", d, i, hitSlowTicks(e, i, false), expr)
	}
	return fmt.Sprintf(`; the match slows down after a hit (bodies.go)
[State -2, Slow motion]
type = MapSet
trigger1 = MoveType = H && Time = 0 && !GetHitVar(guarded) && %s && StateNo != [%d, %d]
map = "%s"
value = ifelse((EnemyNear, StateNo) >= 1000 && (EnemyNear, MoveType = A), %d, %s)

`, firstHit, thrownState, thrownState+19, hitSlowMap, hitSlowTicks(e, 0, true), expr)
}
