package main

import (
	"encoding/binary"
	"fmt"
)

// Hit reactions. A hit puts the victim into a kind-3 action whose
// parameters are 16 bytes per id at 0x4A4D68: +0 hit pause added to the
// global freeze (0x770AD4), +4 the slide speed (+0xB4, 8.8), +6 a further
// pause. Every tick the slide moves 0x100 towards zero and carries the
// victim (0x45DC74); the reaction waits for it to stop, then for its
// animation to end. Ids 1-3 are the standing light, medium and heavy hits
// (4-9 repeat them for the other heights).
const hitReactionVA = 0x4a4d68

type HitReaction struct {
	Pause     int     // ticks both players freeze
	Velocity  float64 // average slide speed, px per tick (backwards)
	SlideTime int     // ticks the slide lasts
	HitTime   int     // ticks until the victim recovers

	Height, Type string // the pose: ground.type and animtype of the HitDef
	AirPause     int    // Pause when the victim is in the air
	Own          int    // the victim's own state for it, when it is not a pose
}

// pauseExpr is the hit pause as the attacker's HitDef works it out.
func (r HitReaction) pauseExpr() string {
	if r.AirPause <= 0 || r.AirPause == r.Pause {
		return fmt.Sprint(r.Pause)
	}
	return fmt.Sprintf("ifelse(P2StateType = A, %d, %d)", r.AirPause, r.Pause)
}

// setAir is for a victim in the air, which gets reaction id instead.
func (r *HitReaction) setAir(ch *Character, id int) {
	if isAirReaction(id) {
		r.AirPause = exeWord(ch.Exe, hitReactionVA+16*uint32(id))
	}
}

// standing is the p2stateno line for a victim not known to be in the air.
func (r HitReaction) standing(line string) string {
	if r.Own == 0 {
		return line
	}
	return fmt.Sprintf("p2stateno = %d\np2getp1state = 0\n", r.Own)
}

// reactionPose is which of Ikemen's standing poses a basic reaction shows:
// ground.type and animtype. The reactions past 6 borrow the animation of one
// of the first six (0x2E-0x30, from jumping attacks, those of 1-3).
func reactionPose(ch *Character, id int) (height, strength string) {
	anim := func(id int) int {
		if a := ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 0, 3, byte(id)), byte(id), nil); len(a) > 0 {
			return a[0]
		}
		return -1
	}
	level := (id - 1) % 3
	low := id >= 4 && id <= 6
	if id > 6 {
		want := anim(id)
		for basic := 1; basic <= 6; basic++ {
			if want >= 0 && anim(basic) == want {
				level, low = (basic-1)%3, basic >= 4
				break
			}
		}
	}
	height = "High"
	if low {
		height = "Low"
	}
	return height, []string{"Light", "Medium", "Hard"}[level]
}

// HitReactionFor reads reaction id (1 light, 2 medium, 3 heavy). The
// recovery time uses the reaction's animation in this character's scripts,
// as the attacker's file cannot know the victim's.
func HitReactionFor(ch *Character, id int) (HitReaction, bool) {
	b := ch.Exe.Bytes(hitReactionVA+16*uint32(id), 8)
	if b == nil {
		return HitReaction{}, false
	}
	r := HitReaction{Pause: int(binary.LittleEndian.Uint16(b)) + int(int16(binary.LittleEndian.Uint16(b[6:])))}
	// The slide slows by 0x100 a tick; Ikemen keeps one speed for
	// slidetime, so use the speed that covers the same distance.
	slide := int(int16(binary.LittleEndian.Uint16(b[4:])))
	dist := 0
	for v := slide; v > 0; v -= 0x100 {
		dist += max(v-0x100, 0)
		r.SlideTime++
	}
	if r.SlideTime == 0 {
		return HitReaction{}, false
	}
	r.Velocity = float64(dist) / 256 / float64(r.SlideTime)
	anim := 0
	if a := ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 0, 3, byte(id)), byte(id), nil); len(a) > 0 {
		anim = a[0]
	}
	animTicks := 0
	if anim > 0 && anim < len(ch.Ply.Anims) {
		for _, f := range ch.Ply.Anims[anim].Frames {
			animTicks += f.Time + 1
		}
	}
	r.HitTime = max(r.SlideTime, animTicks)
	return r, true
}

// hitLevel picks the reaction for an attack: by button for normals, by
// damage otherwise.
func hitLevel(n Normal, damage int) int {
	switch n.Button {
	case "x", "a":
		return 1
	case "y", "b":
		return 2
	case "z", "c":
		return 3
	}
	switch {
	case damage >= 148:
		return 3
	case damage >= 85:
		return 2
	}
	return 1
}
