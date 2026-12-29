package main

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Throws. The ground throw check is 0x4AA6EA: the thrower holds forward or
// back (+0xE9 & 0x0C), its state allows throwing (+0x100 bit 0), the
// opponent can be thrown (+0x100 bit 4), neither is airborne or already in
// a throw, and the button just pressed is of a type the table at 0x4AA9B2
// allows. Button types come from 0x469830 (indexed by the pressed buttons
// A=1 B=2 C=4 D=8): A 1, B 2, A+B 3, C 4, D 5, C+D 6. The opponent must be
// within the thrower's range, a word per character in GAME1.PRG at
// 0x549E32 (0x549E56 disarmed). Then (0x4AAB79) the thrower starts kind-4
// action t and the opponent kind-5 action t, t = 0x4AAE13[type]; a victim
// that is Earthquake or Kuroko (the big ones) always gets t = 4.
//
// Air throws (0x4AAE96, started at 0x4AB474) need the thrower holding down,
// both airborne, a button type allowed by 0x4AA9BA (B, A+B) and the
// opponent inside a box from the thrower's table at 0x4AB42C + 4n (only
// Nakoruru, Hanzo, Galford and Sieger have one); t = 0x4AB5BC[type], or
// 0x4AB5C4[type] for the big victims. 0x4AAE13 gives B 0, A+B 1,
// D 2, C+D 3. The kind-4 script is the
// throw itself, with an attack box; the kind-5 script is the victim's own
// animation of being thrown.
const (
	buttonTypeVA   = 0x469830
	throwAllowedVA = 0x4aa9b2
	throwIDVA      = 0x4aae13
	airAllowedVA   = 0x4aa9ba
	airTableVA     = 0x4ab42c
	airIDVA        = 0x4ab5bc
	airBigIDVA     = 0x4ab5c4
	bigThrowID     = 4
	throwRangeVA   = 0x549e32 // in GAME1.PRG
	throwState     = 800      // + 10*t, thrower
	thrownState    = 950      // + t, victim (in its own file), clear of 800..900
)

type Throw struct {
	ID      int
	Buttons []string // .cmd buttons: y z b c
	Anims   []int    // thrower's animations (kind 4)
	Air     bool     // an air throw
	VsBig   bool     // used on Earthquake and Kuroko
}

// bigVictims are the characters every throw treats differently.
var bigVictims = []int{0x08, 0x11}

var throwButtonCmd = map[int]string{1: "x", 2: "y", 3: "z", 4: "a", 5: "b", 6: "c"}

// typePressed is the button value whose type the table gives, per type.
var typePressed = map[int]int{1: 0x1, 2: 0x2, 3: 0x3, 4: 0x4, 5: 0x8, 6: 0xc}

func byteAt(e *Exe, va uint32) int {
	b := e.Bytes(va, 1)
	if b == nil {
		return -1
	}
	return int(b[0])
}

// ThrowRange is the character's throw range in game pixels, or 0.
func ThrowRange(ch *Character) int {
	o := throwRangeVA - game1VA + 2*ch.No
	if o+2 > len(ch.Game1.b) {
		return 0
	}
	return int(binary.LittleEndian.Uint16(ch.Game1.b[o:]))
}

// CharacterThrows lists the character's throws, one per action id and
// victim size, with the buttons that start each.
func CharacterThrows(ch *Character) []Throw {
	starts := scriptStarts(ch.Exe, ch.No)
	type key struct {
		id         int
		air, isBig bool
	}
	byKey := map[key]int{}
	var out []Throw
	add := func(id int, air, big bool, typ int) {
		k := key{id, air, big}
		if i, ok := byKey[k]; ok {
			out[i].Buttons = append(out[i].Buttons, throwButtonCmd[typ])
			return
		}
		var anims []int
		for _, a := range ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 0, 4, byte(id)), byte(id), starts) {
			if a > 0 && a < len(ch.Ply.Anims) && len(ch.Ply.Anims[a].Frames) > 0 {
				anims = append(anims, a)
			}
		}
		if len(anims) == 0 {
			return
		}
		byKey[k] = len(out)
		out = append(out, Throw{ID: id, Buttons: []string{throwButtonCmd[typ]}, Anims: anims, Air: air, VsBig: big})
	}
	hasAir := false
	if t, ok := ch.Exe.u32(airTableVA + 4*uint32(ch.No)); ok && t != 0 {
		hasAir = true
	}
	for typ := 1; typ <= 6; typ++ {
		// Check the type really is the one the pressed buttons map to.
		if byteAt(ch.Exe, buttonTypeVA+uint32(typePressed[typ])) != typ {
			continue
		}
		if byteAt(ch.Exe, throwAllowedVA+uint32(typ)) > 0 {
			if id := byteAt(ch.Exe, throwIDVA+uint32(typ)); id >= 0 {
				add(id, false, false, typ)
			}
			add(bigThrowID, false, true, typ)
		}
		if hasAir && byteAt(ch.Exe, airAllowedVA+uint32(typ)) > 0 {
			if id := byteAt(ch.Exe, airIDVA+uint32(typ)); id >= 0 {
				add(id, true, false, typ)
			}
			if id := byteAt(ch.Exe, airBigIDVA+uint32(typ)); id >= 0 {
				add(id, true, true, typ)
			}
		}
	}
	return out
}

// AirThrowBox is the reach of the character's air throw: the widest x span
// and y span of its box table (0x4AB42C), in game pixels.
func AirThrowBox(ch *Character) (x, y int) {
	t, ok := ch.Exe.u32(airTableVA + 4*uint32(ch.No))
	if !ok || t == 0 {
		return 0, 0
	}
	b := ch.Exe.Bytes(t, 20)
	if b == nil {
		return 0, 0
	}
	w := func(i int) int { return int(int16(binary.LittleEndian.Uint16(b[2*i:]))) }
	abs := func(v int) int { return max(v, -v) }
	x = max(abs(w(0)), abs(w(1)))
	y = max(abs(w(6)), abs(w(7)))
	return x, y
}

// ThrownAnims is the animation sequence the character shows while being
// thrown with action id t (kind 5).
func ThrownAnims(ch *Character, id int) []int {
	var out []int
	for _, a := range ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 0, 5, byte(id)), byte(id), scriptStarts(ch.Exe, ch.No)) {
		if a > 0 && a < len(ch.Ply.Anims) && len(ch.Ply.Anims[a].Frames) > 0 {
			out = append(out, a)
		}
	}
	return out
}

// thrownIDs are every throw id any thrower can use, so each character has
// a victim state for all of them.
var thrownIDs = []int{0, 1, 2, 3, 4, 7, 8, 9, 10}

// WriteThrows writes the throw states (as thrower and as victim).
func (b *Built) WriteThrows(ch *Character) string {
	var sb strings.Builder
	seqState := func(state int, anims []int) {
		prev := anims[0]
		for _, a := range anims[1:] {
			fmt.Fprintf(&sb, "[State %d, Next]\ntype = ChangeAnim\ntrigger1 = Anim = %d && AnimTime = 0\nvalue = %d\n\n", state, rawBase+prev, rawBase+a)
			prev = a
		}
		// Frame move commands only shift the sprite (the .air offsets);
		// the thrower stays where it is (TraceAction, kind 4).
	}
	usable := func(anims []int) []int {
		var out []int
		for _, a := range anims {
			if _, ok := b.raw[a]; ok {
				out = append(out, a)
			}
		}
		return out
	}
	for _, t := range CharacterThrows(ch) {
		anims := usable(t.Anims)
		if len(anims) == 0 {
			continue
		}
		state := throwState + 10*t.ID
		stype, phys, endState := "S", "S", "0"
		if t.Air {
			stype, phys, endState = "A", "N", "50"
		}
		fmt.Fprintf(&sb, `; throw %d (game kind-4 action %d, animations %v)
[Statedef %d]
type = %s
movetype = A
physics = %s
juggle = 0
ctrl = 0
velset = 0, 0
anim = %d
sprpriority = 2

`, t.ID, t.ID, anims, state, stype, phys, rawBase+anims[0])
		seqState(state, anims)
		hitAnim, hitElem, damage := 0, 0, 0
		for _, a := range anims {
			for i, f := range ch.Ply.Anims[a].Frames {
				for _, bx := range f.Boxes {
					if bx.Hits() {
						if hitAnim == 0 {
							hitAnim, hitElem = a, i+1
						}
						if damage == 0 {
							damage = bx.IkemenDamage() // the first box is the one that counts
						}
					}
				}
			}
		}
		if hitAnim == 0 {
			hitAnim, hitElem = anims[0], 1
		}
		fmt.Fprintf(&sb, `[State %d, Throw]
type = HitDef
trigger1 = Anim = %d && AnimElem = %d
attr = %s, NT
hitflag = %s
priority = 1, Miss
damage = %d
sparkno = -1
hitsound = 5, 0
p1facing = 1
p2facing = 1
p2stateno = %d
p2getp1state = 0
guard.dist = 0
fall = 1

[State %d, End]
type = ChangeState
trigger1 = AnimTime = 0 && Anim = %d
value = %s
ctrl = 1

`, state, rawBase+hitAnim, hitElem, stype, map[bool]string{false: "M-", true: "A"}[t.Air], damage, thrownState+t.ID, state, rawBase+anims[len(anims)-1], endState)
	}
	for _, id := range thrownIDs {
		anims := usable(ThrownAnims(ch, id))
		if len(anims) == 0 {
			continue
		}
		state := thrownState + id
		fmt.Fprintf(&sb, `; thrown with game throw %d (kind-5 action %d, animations %v)
[Statedef %d]
type = A
movetype = H
physics = N
ctrl = 0
velset = 0, 0
anim = %d

`, id, id, anims, state, rawBase+anims[0])
		seqState(state, anims)
		// The game's script already lands and gets up (the last
		// animations), so the state ends standing.
		fmt.Fprintf(&sb, `[State %d, Land]
type = PosSet
trigger1 = AnimTime = 0 && Anim = %d
y = 0

[State %[1]d, Defeated]
type = SelfState
trigger1 = !Alive && AnimTime = 0 && Anim = %[2]d
value = 5110

[State %d, End]
type = SelfState
trigger1 = AnimTime = 0 && Anim = %d
value = 0
ctrl = 1

`, state, rawBase+anims[len(anims)-1], state, rawBase+anims[len(anims)-1])
	}
	return sb.String()
}

// WriteThrowCmd writes the state -1 entries that start throws. They go
// before the normals: the buttons are the same, the throw wins when close.
func WriteThrowCmd(ch *Character, throws []Throw) string {
	rng := ThrowRange(ch)
	airX, airY := AirThrowBox(ch)
	var big []string
	for _, no := range bigVictims {
		big = append(big, fmt.Sprintf("p2name = %q", characterName(no)))
	}
	isBig := "(" + strings.Join(big, " || ") + ")"
	var sb strings.Builder
	for _, t := range throws {
		var bs []string
		for _, b := range t.Buttons {
			bs = append(bs, fmt.Sprintf("command = %q", b))
			switch b {
			case "z":
				bs = append(bs, `command = "x+y"`)
			case "c":
				bs = append(bs, `command = "a+b"`)
			}
		}
		victim := "!" + isBig
		if t.VsBig {
			victim = isBig
		}
		var cond, reach string
		if t.Air {
			if airX == 0 {
				continue
			}
			cond = `statetype = A && ctrl && command = "holddown"`
			reach = fmt.Sprintf("P2Dist X <= %d && P2Dist X >= -%d && P2Dist Y <= %d && P2Dist Y >= -%d && p2statetype = A", airX, airX, airY, airY)
		} else {
			if rng == 0 {
				continue
			}
			cond = `statetype = S && ctrl && (command = "holdfwd" || command = "holdback")`
			reach = fmt.Sprintf("P2Dist X <= %d && P2Dist X >= -%d && p2statetype != A", rng, rng)
		}
		fmt.Fprintf(&sb, `[State -1, throw %d]
type = ChangeState
value = %d
trigger1 = %s
trigger1 = (%s)
trigger1 = %s && p2movetype != H && %s
trigger1 = p2stateno != [%d, %d]

`, t.ID, throwState+10*t.ID, cond, strings.Join(bs, " || "), reach, victim, thrownState, thrownState+19)
	}
	return sb.String()
}
