package main

import (
	"fmt"
	"strings"
)

// Round-start and round-end poses: kind-6 actions. At the end of a round
// (0x4270ED) the winner gets an id from 0x427163 (0-3, or 4-7 for the other
// variant) and the loser 8, 9 or 0x0B (0x42707F); a winner left with at most
// 0x10 of 0x80 life once the opponent is down takes 0x0D instead
// (0x48EB15); the round-start sequence (0x770AD5) puts both in 0x0C, the
// ready stance (0x48D809). Their scripts wait on the round
// sequence, so samgen reads their animations from the script and plays
// them one after another, holding the last.
var roundEndStates = []struct {
	state int
	ids   []int // kind-6 actions, first that has animations wins
	name  string
}{
	{190, []int{0x0c}, "intro: ready stance"},
	{180, []int{0}, "win"},
	{181, []int{1, 3}, "win (other pose)"},
	{182, []int{0x0d}, "win with little life left"},
	{170, []int{8, 9}, "lose by time over"},
	{175, []int{0x0b, 8}, "draw game"},
}

func roundEndAnims(ch *Character, b *Built, ids []int) []int {
	starts := scriptStarts(ch.Exe, ch.No)
	for _, id := range ids {
		var out []int
		for _, a := range ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 0, 6, byte(id)), byte(id), starts) {
			if _, ok := b.raw[a]; ok {
				out = append(out, a)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// leavingRun is the pose of ids as the game runs it when it walks the
// character off the screen (Ukyo flees, Kyoshiro strides away), up to the
// tick it is out of sight; nil for a pose struck on the spot.
func leavingRun(ch *Character, ids []int) []PathTick {
	const gone = 360 // px: past the far edge from anywhere on screen
	for _, id := range ids {
		tr, err := TraceAction(ch, 6, id, 400, false, false)
		if err != nil || !validAnims(ch, tr) {
			continue
		}
		for t := range tr {
			if tr[t].X >= gone || tr[t].X <= -gone {
				return tracePath(tr[:t+1], 0)
			}
		}
		return nil
	}
	return nil
}

func validAnims(ch *Character, tr []ActionTick) bool {
	for _, t := range tr {
		if t.Anim <= 0 || t.Anim >= len(ch.Ply.Anims) || len(ch.Ply.Anims[t.Anim].Frames) == 0 {
			return false
		}
	}
	return len(tr) > 0
}

// writeLeaving follows a leavingRun: free of the screen's edge and of the
// loser, then out of sight. The round waits for it.
func writeLeaving(sb *strings.Builder, state int, path []PathTick) {
	fmt.Fprintf(sb, `[State %[1]d, Free]
type = ScreenBound
trigger1 = 1
value = 0
movecamera = 0, 0

[State %[1]d, Through]
type = PlayerPush
trigger1 = 1
value = 0

[State %[1]d, Wait]
type = AssertSpecial
trigger1 = Time < %[2]d
flag = RoundNotOver

[State %[1]d, Gone]
type = AssertSpecial
trigger1 = Time >= %[2]d
flag = Invisible
flag2 = NoShadow

`, state, len(path))
	writePath(sb, state, path)
}

// WriteRoundEnd writes the win, lose and draw states. Ikemen ends the
// round on its own clock; the states show the poses, and the
// two that leave the screen (writeLeaving).
func (b *Built) WriteRoundEnd(ch *Character) string {
	var sb strings.Builder
	anims := map[int][]int{}
	for _, r := range roundEndStates {
		anims[r.state] = roundEndAnims(ch, b, r.ids)
	}
	for _, r := range roundEndStates {
		a := anims[r.state]
		if len(a) == 0 {
			continue
		}
		var leaving []PathTick
		if r.state == 180 || r.state == 181 {
			leaving = leavingRun(ch, r.ids)
		}
		physics := "S"
		if len(leaving) > 0 {
			physics = "N"
		}
		fmt.Fprintf(&sb, `; %s (game kind-6 action, animations %v)
[Statedef %d]
type = S
movetype = I
physics = %s
ctrl = 0
velset = 0, 0
anim = %d

`, r.name, a, r.state, physics, rawBase+a[0])
		if r.state == 180 && len(anims[182]) > 0 {
			sb.WriteString("[State 180, Weary]\ntype = ChangeState\ntrigger1 = Time = 0 && Life * 128 <= LifeMax * 16\nvalue = 182\n\n")
		}
		if r.state == 180 && len(anims[181]) > 0 {
			// The game has two win poses; pick one.
			sb.WriteString("[State 180, Other]\ntype = ChangeState\ntrigger1 = Time = 0 && Random < 500\nvalue = 181\n\n")
		}
		if r.state == 190 {
			// Ikemen waits for the intro flag to clear before the fight.
			// The engine hands out control itself, on "FIGHT!".
			sb.WriteString("[State 190, Intro]\ntype = AssertSpecial\ntrigger1 = Time < 60\nflag = Intro\n\n")
			sb.WriteString("[State 190, End]\ntype = ChangeState\ntrigger1 = Time >= 60\nvalue = 0\nctrl = 0\n\n")
		}
		if len(leaving) > 0 {
			writeLeaving(&sb, r.state, leaving)
			continue
		}
		prev := a[0]
		for _, n := range a[1:] {
			fmt.Fprintf(&sb, "[State %d, Next]\ntype = ChangeAnim\ntrigger1 = Anim = %d && AnimTime = 0\nvalue = %d\n\n", r.state, rawBase+prev, rawBase+n)
			prev = n
		}
	}
	return sb.String()
}
