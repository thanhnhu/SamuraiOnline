package main

import (
	"fmt"
	"strings"
)

// Losing the weapon. Some reactions knock the victim's weapon away: their
// scripts call 0x4AFF61 (or set +0xF4 themselves), which marks the victim
// disarmed (+0xF4 = 1, never the two bosses) and drops the weapon (effect
// 0x38). In the game these are the reactions of the rage specials (action
// 0x25, the weapon breakers). A disarmed character uses the odd slot after
// each animation and the descriptor row for disarmed (normals); walking
// over the weapon and pressing A or B picks it up (0x46979B: action 0x14,
// or 0x1C).
const (
	varDisarmed = 52 // 1 while the weapon is gone
	varDropX    = 53 // where it fell
	pickupState = 1500
	pickupReach = 24 // px from the weapon at which A or B picks it up
)

// DisarmReactions finds the reactions that disarm: from each victim's own
// run of the reaction, and from duels with every character's rage specials
// (some reactions only disarm through the attacker's code).
func DisarmReactions(chars map[int]*Character) map[int]bool {
	out := map[int]bool{}
	for _, ch := range chars {
		for _, c := range ReadCommands(ch.Exe, ch.No) {
			h, ok := commandHandlers[c.Handler]
			if !ok || !h.rage || h.kind != 1 {
				continue
			}
			if d, ok := firstHit(ch, int(c.ID), true); ok && d.Disarmed {
				out[d.Reaction] = true
			}
		}
		for _, id := range customReactions(ch) {
			if tr, err := TraceAction(ch, 3, id, 400, false, false); err == nil {
				for _, t := range tr {
					if t.Disarmed {
						out[id] = true
						break
					}
				}
			}
		}
		if ch.No == 0x10 || ch.No == 0x11 {
			continue
		}
	}
	return out
}

// disarmedSlot is the disarmed version of a slot: the odd slot after it,
// when the character has it.
func disarmedSlot(b *Built, slot int) (int, bool) {
	if slot%2 != 0 {
		return 0, false
	}
	_, ok := b.raw[slot+1]
	return slot + 1, ok
}

// WriteDisarm writes the weapon systems: bare-handed movement (state -3),
// the pick-up state and its trigger (returned for the .cmd).
func (b *Built) WriteDisarm(ch *Character) (cns, cmd string) {
	if ch.No == 0x10 || ch.No == 0x11 {
		return "", "" // the bosses never lose theirs
	}
	var sb strings.Builder
	sb.WriteString("[Statedef -3]\n\n")
	for _, role := range []int{0, 11, 20, 21, 41, 42, 43, 130, 131} {
		act, ok := b.roleAnim(role)
		if !ok {
			continue
		}
		if d, ok := disarmedSlot(b, act); ok {
			fmt.Fprintf(&sb, "[State -3, Bare %d]\ntype = ChangeAnim\ntrigger1 = var(%d) = 1 && Anim = %d\nvalue = %d\n\n", role, varDisarmed, role, rawBase+d)
		}
	}
	// Picking the weapon up: the game's action 0x14 (kind 0).
	var anims []int
	for _, a := range ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 1, 0, 0x14), 0x14, nil) {
		if _, ok := b.raw[a]; ok {
			anims = append(anims, a)
		}
	}
	if len(anims) == 0 {
		return sb.String(), ""
	}
	fmt.Fprintf(&sb, `; picking the weapon up (game action 0x14, animations %v)
[Statedef %d]
type = S
movetype = I
physics = S
ctrl = 0
velset = 0, 0
anim = %d

`, anims, pickupState, rawBase+anims[0])
	prev := anims[0]
	for _, a := range anims[1:] {
		fmt.Fprintf(&sb, "[State %d, Next]\ntype = ChangeAnim\ntrigger1 = Anim = %d && AnimTime = 0\nvalue = %d\n\n", pickupState, rawBase+prev, rawBase+a)
		prev = a
	}
	fmt.Fprintf(&sb, "[State %d, Rearm]\ntype = VarSet\ntrigger1 = AnimTime = 0 && Anim = %d\nvar(%d) = 0\n\n", pickupState, rawBase+prev, varDisarmed)
	fmt.Fprintf(&sb, "[State %d, End]\ntype = ChangeState\ntrigger1 = AnimTime = 0 && Anim = %d\nvalue = 0\nctrl = 1\n\n", pickupState, rawBase+prev)
	cmd = fmt.Sprintf(`[State -1, pick up weapon]
type = ChangeState
value = %d
trigger1 = var(%d) = 1 && statetype = S && ctrl
trigger1 = (command = "x" || command = "y")
trigger1 = abs(Pos X + CameraPos X - fvar(%d)) <= %d

`, pickupState, varDisarmed, varDropX, pickupReach)
	return sb.String(), cmd
}

// roleAnim is the game slot behind an Ikemen role action.
func (b *Built) roleAnim(action int) (int, bool) {
	a, ok := b.roles[action]
	return a, ok
}
