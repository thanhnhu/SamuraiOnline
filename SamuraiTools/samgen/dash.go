package main

import (
	"fmt"
	"strings"
)

// Dash and back hop. A double tap forward starts kind-0 action 0x1E: a
// start animation, then the run, which goes on while forward is held
// (+0xE9 bit 3) and otherwise ends after a minimum run (sooner with back
// held) in a stop animation that slows down. A double tap back starts
// action 0x1D, a short low hop backwards. Both are traced in the game's
// own code (traceActionHeld) and written as Ikemen states 100 (start, run),
// 101 (stop) and 105 (back hop), replacing the common states, whose
// velocities are not the game's.
const (
	dashID    = 0x1e
	backHopID = 0x1d
	dashStop  = 101
)

type dashRun struct {
	start, run, stop int        // animations
	startTicks       int        // ticks of the start animation
	minRun           int        // tick the stop begins without forward held
	backStop         int        // the same with back held
	speed            float64    // run speed, pixels per tick
	path             []PathTick // forward released: start, minimum run, stop
}

func traceDash(ch *Character) (dashRun, bool) {
	var d dashRun
	rel, err := traceActionHeld(ch, 0, dashID, 400, false, false, 0)
	if err != nil || len(rel) < 3 {
		return d, false
	}
	d.path = tracePath(rel, 0)
	d.start = rel[0].Anim
	for d.startTicks < len(rel) && rel[d.startTicks].Anim == d.start {
		d.startTicks++
	}
	if d.startTicks >= len(rel) {
		return d, false
	}
	d.run = rel[d.startTicks].Anim
	stopAt := func(tr []ActionTick) int {
		for i := d.startTicks; i < len(tr); i++ {
			if tr[i].Anim != d.run {
				return i
			}
		}
		return len(tr)
	}
	d.minRun = stopAt(rel)
	if d.minRun < len(rel) {
		d.stop = rel[d.minRun].Anim
	}
	if back, err := traceActionHeld(ch, 0, dashID, 400, false, false, heldBack); err == nil {
		d.backStop = stopAt(back)
	}
	// Held forward, the run's steady speed.
	held, err := traceActionHeld(ch, 0, dashID, 120, false, false, heldForward)
	if err != nil || len(held) <= d.startTicks+10 {
		return d, false
	}
	a, b := d.startTicks, len(held)-1
	for b > a && held[b].Anim != d.run {
		b--
	}
	if b-a < 10 {
		return d, false
	}
	d.speed = float64(held[b].X-held[a].X) / float64(b-a)
	return d, d.speed > 0
}

// WriteDash writes the dash and back hop states and their .cmd entries
// (FF and BB are declared by WriteCmd).
func (b *Built) WriteDash(ch *Character) (cns, cmd string) {
	var sb, cb strings.Builder
	f := func(x float64) string { return fmt.Sprintf("%.4g", x) }
	has := func(a int) bool { _, ok := b.raw[a]; return ok }
	if d, ok := traceDash(ch); ok && has(d.start) && has(d.run) {
		fmt.Fprintf(&sb, `; dash (game action 0x%X, animations %d %d %d)
[Statedef 100]
type = S
movetype = I
physics = N
anim = %d
sprpriority = 1
velset = 0, 0

[State 100, NoTurn]
type = AssertSpecial
trigger1 = 1
flag = noautoturn
flag2 = nowalk

`, dashID, d.start, d.run, d.stop, rawBase+d.start)
		for t := 0; t < d.startTicks; t++ {
			if p := d.path[t]; p.DX != 0 || p.DY != 0 {
				fmt.Fprintf(&sb, "[State 100, Start]\ntype = PosAdd\ntrigger1 = Time = %d\nx = %d\ny = %d\n\n", t, p.DX, p.DY)
			}
		}
		fmt.Fprintf(&sb, `[State 100, Run]
type = ChangeAnim
trigger1 = Time = %d
value = %d

[State 100, Speed]
type = VelSet
trigger1 = Time >= %d
x = %s

`, d.startTicks, rawBase+d.run, d.startTicks, f(d.speed))
		if has(d.stop) && d.minRun < len(d.path) {
			fmt.Fprintf(&sb, "[State 100, Stop]\ntype = ChangeState\ntrigger1 = Time >= %d && command != \"holdfwd\"\n", d.minRun)
			if d.backStop > 0 && d.backStop < d.minRun {
				fmt.Fprintf(&sb, "trigger2 = Time >= %d && command = \"holdback\"\n", d.backStop)
			}
			fmt.Fprintf(&sb, "value = %d\n\n", dashStop)
			stop := d.path[d.minRun:]
			fmt.Fprintf(&sb, `; dash stop
[Statedef %d]
type = S
movetype = I
physics = N
ctrl = 0
anim = %d
velset = 0, 0

`, dashStop, rawBase+d.stop)
			for t, p := range stop {
				if p.DX != 0 || p.DY != 0 {
					fmt.Fprintf(&sb, "[State %d, Slide]\ntype = PosAdd\ntrigger1 = Time = %d\nx = %d\ny = %d\n\n", dashStop, t, p.DX, p.DY)
				}
			}
			fmt.Fprintf(&sb, "[State %d, End]\ntype = ChangeState\ntrigger1 = Time >= %d\nvalue = 0\nctrl = 1\n\n", dashStop, len(stop))
		} else {
			sb.WriteString("[State 100, Stop]\ntype = ChangeState\ntrigger1 = command != \"holdfwd\"\nvalue = 0\n\n")
		}
		cb.WriteString(`[State -1, Dash]
type = ChangeState
value = 100
trigger1 = command = "FF" && statetype = S && ctrl && stateno != 100

`)
	}
	if hop, err := TraceAction(ch, 0, backHopID, 120, false, false); err == nil && len(hop) > 0 && has(hop[0].Anim) {
		path := tracePath(hop, 0)
		fmt.Fprintf(&sb, `; back hop (game action 0x%X)
[Statedef 105]
type = A
movetype = I
physics = N
ctrl = 0
anim = %d
sprpriority = 1
velset = 0, 0

`, backHopID, rawBase+hop[0].Anim)
		writePath(&sb, 105, path)
		fmt.Fprintf(&sb, `[State 105, Land]
type = PosSet
trigger1 = Time >= %d
y = 0

[State 105, End]
type = ChangeState
trigger1 = Time >= %d
value = 0
ctrl = 1

`, len(path), len(path))
		cb.WriteString(`[State -1, Back Hop]
type = ChangeState
value = 105
trigger1 = command = "BB" && statetype = S && ctrl

`)
	}
	return sb.String(), cb.String()
}
