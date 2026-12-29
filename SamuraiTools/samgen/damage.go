package main

import (
	"fmt"
	"strings"
)

// Damage, as the hit code works it out (0x46A722), in 128ths of a life bar:
//
//	power    = the box's attribute & 0x7F, halved (0x471F5E)
//	exposure = +3 of the victim's action descriptor (+0xF2): 0x80 standing or
//	           reeling, 0x93-0xC6 during an attack of its own (a counter hit)
//	           - 0x4A586C[victim's life/4 - 1]: near death a hit does much less
//	damage   = power * attack / 128 * exposure / 128
//
// with attack from the attacker's life and rage (rage.go). A guarded hit does
// 2, and only when its row of 0x4735E7 says so (0x46A82A): bit 2 against an
// armed guard, bit 3 against a bare-handed one. Ordinary slashes carry bit 3
// only, kicks neither. The arcade ladder's extra adjustment for CPU players
// (0x4A57DC, 0x4A5938) is left out.
const (
	defenceLifeVA = 0x4a586c
	hitFlagsVA    = 0x4735e7
	lifeFull      = 128
	varExposed    = 57 // exposure of the attack under way
	bodyHalf      = 20 // half the width of a standing body box, about
	guardChip     = 2 * 1000 / lifeFull
)

// guardDamage is what guarding a box with this high attribute byte costs: an
// Ikemen expression of the attacker.
func guardDamage(e *Exe, boxHi int) string {
	b := e.Bytes(hitFlagsVA+4*uint32(boxHi&0x1f), 1)
	switch {
	case b != nil && b[0]&4 != 0:
		return fmt.Sprint(guardChip)
	case b != nil && b[0]&8 != 0:
		return fmt.Sprintf("ifelse((EnemyNear, var(%d)) > 0, %d, 0)", varDisarmed, guardChip)
	}
	return "0"
}

// boxHit is one way a frame can hit.
type boxHit struct {
	Damage, BoxHi int
	When          string // further trigger: where the opponent stands
}

// frameHits lists the ways one frame hits. The game takes the first box of the
// list that touches (0x4712B0), so a frame whose boxes differ - weak at the
// hilt, strong at the blade, high or low - asks where the opponent stands.
func frameHits(e *Exe, boxes []Box) []boxHit {
	type reach struct {
		boxHit
		x1, x2 int
	}
	var rs []reach
	for _, b := range boxes {
		if !b.Hits() {
			continue
		}
		x1, _, x2, _ := b.Rect()
		r := reach{boxHit{Damage: b.IkemenDamage(), BoxHi: int(b.Attr >> 8)}, x1 - bodyHalf, x2 + bodyHalf}
		if n := len(rs); n > 0 && rs[n-1].boxHit == r.boxHit {
			// Same hit, further reach.
			rs[n-1].x1, rs[n-1].x2 = min(rs[n-1].x1, r.x1), max(rs[n-1].x2, r.x2)
			continue
		}
		rs = append(rs, r)
	}
	if len(rs) == 0 {
		return nil
	}
	// Which box counts, by distance; out of every reach, the first.
	pick := "0"
	for i := len(rs) - 1; i > 0; i-- {
		pick = fmt.Sprintf("ifelse(P2Dist X >= %d && P2Dist X <= %d, %d, %s)", rs[i].x1, rs[i].x2, i, pick)
	}
	pick = fmt.Sprintf("ifelse(P2Dist X >= %d && P2Dist X <= %d, 0, %s)", rs[0].x1, rs[0].x2, pick)
	out := make([]boxHit, len(rs))
	for i, r := range rs {
		out[i] = r.boxHit
		if len(rs) > 1 {
			out[i].When = fmt.Sprintf(" && %s = %d", pick, i)
		}
	}
	return out
}

// exposure is how hard a hit lands during attack id, in 128ths.
func exposure(ch *Character, id int) int {
	base, ok := ch.Exe.u32(actionDescVA + 4*uint32((ch.No*2)*8+1))
	if !ok {
		return lifeFull
	}
	b := ch.Exe.Bytes(base+8*uint32(id)+3, 1)
	if b == nil {
		return lifeFull
	}
	return int(b[0])
}

func writeExposure(sb *strings.Builder, ch *Character, n Normal) {
	if n.ActionID <= 0 {
		return
	}
	if x := exposure(ch, n.ActionID); x > 0 && x != lifeFull {
		fmt.Fprintf(sb, "[State %d, Exposed]\ntype = VarSet\ntrigger1 = Time = 0\nvar(%d) = %d\n\n", n.State, varExposed, x)
	}
}

// WriteDefence scales the damage taken (state -2).
func WriteDefence(e *Exe) string {
	life := fmt.Sprintf("(Life * %d / LifeMax)", lifeFull)
	// The table by life/4 - 1, from the top down, one step per change.
	at := func(i int) int { return exeWord(e, defenceLifeVA+2*uint32(i)) }
	expr := fmt.Sprint(at(0))
	for i := 1; i < 32; i++ {
		if at(i) != at(i-1) {
			expr = fmt.Sprintf("ifelse(%s >= %d, %d, %s)", life, 4*(i+1), at(i), expr)
		}
	}
	return fmt.Sprintf(`; damage taken (damage.go): more during an attack, less near death
[State -2, Guarded again]
type = VarSet
trigger1 = MoveType != A
var(%[1]d) = 0

[State -2, Defence]
type = DefenceMulSet
trigger1 = 1
value = Max(1, ifelse(var(%[1]d) > 0, var(%[1]d), %[2]d) - %[3]s) / %[2]d.0
onhit = 0
multype = 0

`, varExposed, lifeFull, expr)
}
