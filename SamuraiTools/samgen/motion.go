package main

import (
	"fmt"
	"slices"
	"strings"
)

// A normal moves the character only when its script gives it a velocity
// (a few lunging slashes and kicks); the frames' move commands just shift
// the sprite (.air offsets). The movement is read by running the action in
// the game's own code with the hit check off (OwnMotion), at a distance
// where the game picks the animation the state shows.

// ownPath is the per-tick movement of action id while the game shows slot,
// or nil when it does not move (or the game never picks slot).
func ownPath(ch *Character, id, slot int, near bool) []PathTick {
	// Near: the farthest distance the game still picks slot at, where
	// bodies (a kick's reaches forward) are least likely to meet and push.
	dists := []int{600}
	if near {
		dists = nil
		for d := 150; d >= 30; d -= 10 {
			dists = append(dists, d)
		}
	}
	for _, d := range dists {
		tr, err := OwnMotion(ch, id, d, 400)
		if err != nil || len(tr) == 0 || tr[0].Anim != slot {
			continue
		}
		p := tracePath(tr, 0)
		for _, t := range p {
			if t.DX != 0 || t.DY != 0 {
				return p
			}
		}
		return nil
	}
	return nil
}

// writeOwnMotion emits the game's own movement of a ground normal: PosAdd
// on each tick it moves, for the near and (when the state can show it) the
// far animation.
func writeOwnMotion(sb *strings.Builder, ch *Character, n Normal, slots []int) {
	if n.ActionID <= 0 || n.Stance == "A" || n.Internal {
		return
	}
	type run struct {
		slot int
		path []PathTick
	}
	runs := []run{{n.Near, ownPath(ch, n.ActionID, n.Near, n.Stance == "S")}}
	g := strings.Index("xyzabc", n.Button)
	if n.Stance == "S" && len(n.Button) == 1 && g >= 0 && n.Far != 0 && n.Far != n.Near && len(n.Chain) == 0 && slices.Contains(slots, n.Far) {
		runs = append(runs, run{n.Far, ownPath(ch, int(normalIDs["F"][g]), n.Far, false)})
	}
	for _, r := range runs {
		cond := ""
		if len(runs) > 1 {
			cond = fmt.Sprintf(" && Anim = %d", rawBase+r.slot)
		}
		for t, p := range r.path {
			if p.DX != 0 || p.DY != 0 {
				fmt.Fprintf(sb, "[State %d, Motion]\ntype = PosAdd\ntrigger1 = Time = %d%s\nx = %d\ny = %d\n\n", n.State, t, cond, p.DX, p.DY)
			}
		}
	}
}
