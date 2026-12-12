package main

import (
	"fmt"
	"strings"
)

// Command grabs. Some specials catch the opponent without an attack box:
// the script starts a task that checks the distance itself (Hanzo's and
// Galford's F,D,DF + kick: task 0x49FCAD, reach table 0x4A388C/0x4A3AB0,
// checks 0x4A00F1/0x4A02C2) and, in reach, puts the opponent in a reaction
// and carries it along (0x49FDB5 copies the grabber's position every tick)
// until the slam lets it go. TraceDuel runs all of that, so the hit branch
// already holds the grabber's run; what Ikemen lacks is the catch itself,
// which only a HitDef can make. samgen gives such a special a copy of its
// animation with an invisible catching box as far as the game's reach, a
// throw HitDef that sends the opponent into a held state of the grabber's,
// binds it to the grabber through the run and lets it go where the run
// lands from its flight.
const (
	grabAnimBase = 20000 // + slot: the animation with the catching box
	grabHeld     = 990   // the victim, carried (the grabber's state)
	grabRelease  = 991   // the victim, thrown off
	grabDamage   = 160   // Ikemen units when no throw of the character says otherwise
)

// isGrab reports whether the run up to the hit shows no attack box: the
// catch is the game's own distance check, not a box.
func isGrab(ch *Character, tr []ActionTick, hit int) bool {
	for t := 0; t <= hit && t < len(tr); t++ {
		if ok, _ := animHits(ch, tr[t].Anim); ok {
			return false
		}
	}
	return true
}

// grabReach is the farthest distance (between the two, in game pixels) at
// which the game's run of the special catches a standing opponent.
func grabReach(ch *Character, id int, rage bool) int {
	reach := 0
	for d := 16; d <= 160; d += 4 {
		if r, err := cachedDuel(ch, id, d, 400, rage); err == nil && r.Hit >= 0 {
			reach = d
		}
	}
	return reach
}

// releaseTick is where a branch run that flies (rises off the ground) comes
// back down; without a flight, its last tick.
func releaseTick(p []PathTick) int {
	y, flew := 0, false
	for t, s := range p {
		y += s.DY
		if y < -16 {
			flew = true
		}
		if flew && y >= 0 {
			return t
		}
	}
	return max(len(p)-1, 0)
}

// grabAction is slot's animation with a catching box reach px ahead on
// every frame.
func (b *Built) grabAction(slot, reach int) int {
	no := grabAnimBase + slot
	for _, a := range b.Actions {
		if a.no == no {
			return no
		}
	}
	src := b.raw[slot]
	box := Box{Attr: 1, A: 0, B: int8(max(reach-12, 8) / 4), C: -24, D: 24, Attack: true}
	a := airAction{no: no, name: fmt.Sprintf("game animation %d, catching (samgen grab.go)", slot), loop: src.loop}
	for _, f := range src.frames {
		f.attack = []Box{box}
		a.frames = append(a.frames, f)
	}
	b.Actions = append(b.Actions, a)
	return no
}

// writeGrab adds the catch to the special n (n.OnHit.Grab set).
func (b *Built) writeGrab(sb *strings.Builder, n Normal) {
	anim := b.grabAction(n.Near, n.OnHit.Grab)
	fmt.Fprintf(sb, `[State %[1]d, Catching]
type = ChangeAnim
trigger1 = Time = 0
value = %[2]d

[State %[1]d, Catch]
type = HitDef
trigger1 = Time = 0
attr = S, NT
hitflag = M-
priority = 6, Hit
damage = 0
pausetime = 0, 0
sparkno = -1
hitsound = -1
guardsound = -1
p1facing = 1
p2facing = 1
p1stateno = %[3]d
p2stateno = %[4]d
p2getp1state = 1
guard.dist = 0

`, n.State, anim, n.OnHit.State, grabHeld)
}

// writeGrabBranch carries the victim through the hit branch and lets it go.
func (b *Built) writeGrabBranch(sb *strings.Builder, n Normal, release, damage int) {
	fmt.Fprintf(sb, `[State %[1]d, Carry]
type = TargetBind
trigger1 = Time < %[2]d
pos = 0, 0
time = 1

[State %[1]d, Slam]
type = TargetLifeAdd
trigger1 = Time = %[2]d
value = -%[3]d

[State %[1]d, Let go]
type = TargetState
trigger1 = Time = %[2]d
value = %[4]d

`, n.State, release, damage, grabRelease)
}

// grabVictimStates are the grabber's states its victim runs in.
func grabVictimStates() string {
	return fmt.Sprintf(`; caught by a command grab (grab.go): carried by the grabber
[Statedef %[1]d]
type = A
movetype = H
physics = N
ctrl = 0
velset = 0, 0
anim = 5030

; thrown off when the grab lands
[Statedef %[2]d]
type = A
movetype = H
physics = N
ctrl = 0
anim = 5030

[State %[2]d, Off]
type = VelSet
trigger1 = Time = 0
x = -3
y = -6

[State %[2]d, Gravity]
type = VelAdd
trigger1 = Time > 0
y = 0.45

[State %[2]d, Ground]
type = SelfState
trigger1 = Time > 2 && Vel Y > 0 && Pos Y >= 0
value = 5100

`, grabHeld, grabRelease)
}

// throwDamage is the strongest damage of the character's throws, the
// estimate for its grabs (their damage is dealt by code samgen does not
// follow).
func throwDamage(ch *Character) int {
	dmg := 0
	for _, t := range CharacterThrows(ch) {
		for _, a := range t.Anims {
			if _, d := animHits(ch, a); d > dmg {
				dmg = d
			}
		}
	}
	if dmg == 0 {
		return grabDamage
	}
	return dmg
}
