package main

// Normal attacks, read from the game's action descriptors (see commands.go).
// The common button code turns a press into an action id, and kind 1 of a
// character's descriptor table maps each id to its script:
//
//	0x01 0x06 0x0B 0x10 0x15 0x1A   standing (near) A B A+B C D C+D
//	0x1F 0x20 0x21 0x22 0x23 0x24   standing far
//	0x02 0x07 0x0C 0x11 0x16 0x1B   crouching
//	0x03 0x08 0x0D 0x12 0x17 0x1C   jumping (two more ids each follow for
//	                                the other jump directions)
//
// A normal's script is one step whose argument is the animation slot.
var normalIDs = map[string][6]byte{
	"S": {0x01, 0x06, 0x0b, 0x10, 0x15, 0x1a},
	"F": {0x1f, 0x20, 0x21, 0x22, 0x23, 0x24},
	"C": {0x02, 0x07, 0x0c, 0x11, 0x16, 0x1b},
	"A": {0x03, 0x08, 0x0d, 0x12, 0x17, 0x1c},
}

// normalSlot is the animation the armed character's action id shows, or 0.
func normalSlot(ch *Character, id byte) int {
	p := actionScript(ch.Exe, ch.No, 0, 1, id)
	if p == 0 {
		return 0
	}
	if a := ScriptAnims(ch.Exe, p, id, nil); len(a) > 0 {
		return a[0]
	}
	return 0
}

// CharacterNormals builds the normal-attack list for one character from its
// own descriptors. A slot that is out of range or carries no attack box in
// this character's scripts keeps the slot of the common layout
// (defaultNormals).
func CharacterNormals(ch *Character) []Normal {
	out := append([]Normal(nil), defaultNormals...)
	usable := func(slot int) bool {
		if slot <= 0 || slot >= len(ch.Ply.Anims) {
			return false
		}
		for _, f := range ch.Ply.Anims[slot].Frames {
			for _, b := range f.Boxes {
				if b.Hits() {
					return true
				}
			}
		}
		return false
	}
	pick := func(stance string, g int, cur int) int {
		if s := normalSlot(ch, normalIDs[stance][g]); usable(s) {
			return s
		}
		return cur
	}
	buttons := "xyzabc"
	for i := range out {
		n := &out[i]
		g := indexByte(buttons, n.Button)
		n.Near = pick(n.Stance, g, n.Near)
		n.ActionID = int(normalIDs[n.Stance][g])
		// The disarmed row of the descriptors (+0xF4 = 1).
		if p := actionScript(ch.Exe, ch.No, 1, 1, normalIDs[n.Stance][g]); p != 0 {
			if a := ScriptAnims(ch.Exe, p, normalIDs[n.Stance][g], nil); len(a) > 0 && a[0] != n.Near {
				n.Disarmed = a[0]
			}
		}
		if n.Stance == "S" {
			n.Far = pick("F", g, n.Far)
		}
		if n.Stance != "A" {
			if near, far, dist := nearFar(ch, n.ActionID); far != 0 && usable(near) && usable(far) {
				n.Near, n.Far, n.FarDist = near, far, dist
			} else if near != 0 && usable(near) {
				n.Near, n.Far = near, 0
			}
		}
	}
	return out
}

// nearFar runs a ground normal with the opponent at growing distances and
// returns the animation it shows close, the one it shows far (0: always
// the same) and the nearest centre distance at which the far one comes out.
// The game picks it in the action itself, per character and per button
// (Ukyo's crouching power slash switches at about 70 px, Kyoshiro's
// standing one at about 120), so no layout of ids tells it.
func nearFar(ch *Character, id int) (near, far, dist int) {
	anim := func(d int) int {
		r, err := cachedDuel(ch, id, d, 3, false)
		if err != nil || len(r.Run) == 0 {
			return 0
		}
		return r.Run[min(1, len(r.Run)-1)].Anim // the first animation it sets: later ticks may move on
	}
	near, far = anim(8), anim(320)
	if far == near || far == 0 {
		return near, 0, 0
	}
	lo, hi := 8, 320 // anim(lo) = near, anim(hi) = far
	for hi-lo > 2 {
		mid := (lo + hi) / 2
		if anim(mid) == near {
			lo = mid
		} else {
			hi = mid
		}
	}
	return near, far, hi
}

func indexByte(s, c string) int {
	for i := 0; i < len(s); i++ {
		if s[i:i+1] == c {
			return i
		}
	}
	return 0
}
