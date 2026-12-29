package main

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Ukyo's dash slash (kind-1 actions 0x2F..0x31, QCF + kick). Its script
// (first step 0x4BBB71) throws a marker task ("TAMA", 0x4781C0) and keeps
// a stance until the marker stops, then runs after it and ends within
// markerArrive px of it. The marker (0x4BBD41, then 0x4BBE88) flies with
// the velocity and acceleration of its strength from the table at
// 0x4BBC80 (a pointer per strength to: vx, ax in 8.8, life in ticks, trail
// rate), and stops once its life is out, at a wall, or within markerReach
// px of an opponent on the ground (0x4BBF34). Stopped, it shows the slash
// animation of its strength (0x4BBFDD), whose attack boxes do the hitting.
// The runner uses the same velocity and acceleration (0x4BBC0E).
//
// TraceDuel runs all of this, but a fixed path cannot say where the marker
// stops, so samgen writes it as an Ikemen helper the character follows.
const (
	markerStepVA     = 0x4bbb71
	markerMotionVA   = 0x4bbc80
	markerStopAnimVA = 0x4bbfdd
	markerBaseID     = 0x2f
	markerFlyAnim    = 0xf9 // set by 0x4BBD41
	markerReach      = 16   // 0x4BBF76
	markerArrive     = 8    // 0x4BBCDC
	markerTimeout    = 600  // the runner's own limit (+0xD4, 0x4BBB81)
	markerState      = 1600 // + 10*strength: flying; +1 slashing; +2 done; +3 image
)

type MarkerDash struct {
	Strength int
	VX, AX   float64 // px per tick, px per tick squared
	Life     int
	StopAnim int
	Trail    int // ticks between the images it leaves
}

// markerDash recognises the dash slash by its first script step and reads
// the marker's numbers for action id.
func markerDash(ch *Character, script uint32, id byte) *MarkerDash {
	if script == 0 || id < markerBaseID {
		return nil
	}
	r := ch.Exe.Bytes(script, 6)
	if r == nil || binary.LittleEndian.Uint32(r)&0xffffff != markerStepVA {
		return nil
	}
	s := int(id - markerBaseID)
	p, ok := ch.Exe.u32(markerMotionVA + 4*uint32(s))
	if !ok {
		return nil
	}
	m := ch.Exe.Bytes(p, 8)
	a := ch.Exe.Bytes(markerStopAnimVA+2*uint32(s), 2)
	if m == nil || a == nil {
		return nil
	}
	w := func(i int) int { return int(int16(binary.LittleEndian.Uint16(m[2*i:]))) }
	return &MarkerDash{Strength: s, VX: float64(w(0)) / 256, AX: float64(w(1)) / 256, Life: w(2), Trail: w(3),
		StopAnim: int(binary.LittleEndian.Uint16(a))}
}

// writeMarkerDash writes the special n (n.Marker set) and its marker's
// helper states.
func (b *Built) writeMarkerDash(sb *strings.Builder, ch *Character, n Normal) {
	d := n.Marker
	f := func(x float64) string { return fmt.Sprintf("%.4g", x) }
	fly := markerState + 10*d.Strength
	slash, done := fly+1, fly+2
	id := n.State
	fmt.Fprintf(sb, `; %s: throws a marker, then runs after it (game animations [%d], marker %d then %d)
[Statedef %d]
type = S
movetype = A
physics = N
juggle = 1
ctrl = 0
anim = %d
sprpriority = 2
velset = 0, 0

[State %[5]d, Marker]
type = Helper
trigger1 = Time = 0
helpertype = normal
name = "dash marker"
id = %[5]d
stateno = %[7]d
pos = 0, 0
postype = p1
keyctrl = 0
ownpal = 1

`, n.Name, n.Near, markerFlyAnim, d.StopAnim, id, rawBase+n.Near, fly)
	if bodiless(ch, 1, n.ActionID) {
		writeBodiless(sb, id)
	}
	for _, s := range n.Sounds {
		if s.Tick <= 2 && b.sounds[s.Code] {
			g, k := sndKey(s.Code)
			fmt.Fprintf(sb, "[State %d, Sound]\ntype = PlaySnd\ntrigger1 = Time = %d\nvalue = %d, %d\n\n", id, s.Tick, g, k)
		}
	}
	// The run: once the marker has stopped, the marker's own speed.
	fmt.Fprintf(sb, `[State %[1]d, Run]
type = VelSet
trigger1 = NumHelper(%[1]d)
trigger1 = Helper(%[1]d),StateNo != %[2]d && Vel X = 0
x = %[3]s

`, id, fly, f(d.VX))
	if d.AX != 0 {
		fmt.Fprintf(sb, "[State %d, Faster]\ntype = VelAdd\ntrigger1 = Vel X > 0\nx = %s\n\n", id, f(d.AX))
	}
	arrived := fmt.Sprintf(`trigger1 = NumHelper(%[1]d)
trigger1 = Helper(%[1]d),StateNo != %[2]d && abs(Helper(%[1]d),Pos X - Pos X) <= %[3]d
trigger2 = !NumHelper(%[1]d) && Time > 0
trigger3 = Vel X > 0 && FrontEdgeBodyDist <= 0
trigger4 = Time >= %[4]d`, id, fly, markerArrive, markerTimeout)
	fmt.Fprintf(sb, `[State %[1]d, Halt]
type = VelSet
%[2]s
x = 0

[State %[1]d, Done]
type = ChangeState
%[2]s
value = 0
ctrl = 1

`, id, arrived)

	gone := fmt.Sprintf("[State %%d, Gone]\ntype = DestroySelf\ntrigger1 = Parent,StateNo != %d\n\n", id)
	fmt.Fprintf(sb, `; dash marker, strength %[1]d (game task 0x4BBE88)
[Statedef %[2]d]
type = A
movetype = I
physics = N
anim = %[3]d
ctrl = 0
velset = %[4]s, 0
sprpriority = 3

`, d.Strength, fly, rawBase+markerFlyAnim, f(d.VX))
	if d.AX != 0 {
		fmt.Fprintf(sb, "[State %d, Faster]\ntype = VelAdd\ntrigger1 = Time > 0\nx = %s\n\n", fly, f(d.AX))
	}
	fmt.Fprintf(sb, `[State %[1]d, Stop]
type = ChangeState
trigger1 = Time >= %[2]d
trigger2 = abs(P2Dist X) <= %[3]d && P2StateType != A
trigger3 = FrontEdgeDist <= 0
value = %[4]d

`, fly, d.Life, markerReach, slash)
	if d.Trail > 0 {
		// Images left behind (0x4BC0B0) wait for the marker to stop, then
		// run up to it and vanish (0x4BC162).
		fmt.Fprintf(sb, `[State %[1]d, Image]
type = Helper
trigger1 = Time > 0 && Time %% %[2]d = 0
helpertype = normal
name = "dash image"
id = %[3]d
stateno = %[3]d
pos = 0, 0
postype = p1
keyctrl = 0
ownpal = 1

`, fly, d.Trail, fly+3)
	}
	fmt.Fprintf(sb, gone, fly)
	if d.Trail > 0 {
		fmt.Fprintf(sb, `[Statedef %[1]d]
type = A
movetype = I
physics = N
anim = %[2]d
ctrl = 0
velset = 0, 0
sprpriority = 1

[State %[1]d, Run]
type = VelSet
trigger1 = Parent,StateNo != %[3]d && Vel X = 0
x = %[4]s

[State %[1]d, Faster]
type = VelAdd
trigger1 = Vel X > 0
x = %[5]s

[State %[1]d, Gone]
type = DestroySelf
trigger1 = Root,StateNo != %[6]d
trigger2 = Parent,StateNo != %[3]d && abs(ParentDist X) <= %[7]d

`, fly+3, rawBase+markerFlyAnim, fly, f(d.VX), f(d.AX), id, markerArrive)
	}
	fmt.Fprintf(sb, `[Statedef %[1]d]
type = A
movetype = A
physics = N
anim = %[2]d
ctrl = 0
velset = 0, 0
sprpriority = 3

`, slash, rawBase+d.StopAnim)
	b.writeHitDef(sb, ch, n, slash, d.StopAnim)
	fmt.Fprintf(sb, "[State %d, Over]\ntype = ChangeState\ntrigger1 = AnimTime = 0\nvalue = %d\n\n", slash, done)
	fmt.Fprintf(sb, gone, slash)
	// Over, it keeps its last frame until the runner reaches it.
	last := 1
	if a, ok := b.raw[d.StopAnim]; ok {
		last = len(a.frames)
	}
	fmt.Fprintf(sb, `[Statedef %[1]d]
type = A
movetype = I
physics = N
anim = %[2]d
ctrl = 0
velset = 0, 0
sprpriority = 3

[State %[1]d, Hold]
type = ChangeAnim
trigger1 = 1
value = %[2]d
elem = %[3]d

`, done, rawBase+d.StopAnim, last)
	fmt.Fprintf(sb, gone, done)
}
