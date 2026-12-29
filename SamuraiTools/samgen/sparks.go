package main

import (
	"fmt"
	"image/color"
	"path/filepath"
	"sort"
	"strings"
)

// What shows where a hit lands. The hit code (0x471882) starts a "MARK" task
// (0x47327E) in the middle of the overlap of the two boxes; the low five bits
// of the attack box's second attribute byte are the kind of spark. From the
// table at 0x4735E7 ({flags, spark animation, blood, 0} a kind) it shows a
// spark, blood and drops of it, or a string of puffs; against a guard, the
// clash of blades. All of it is animations of class 0x13 and goes on while the
// hit freezes the fighters.
//
// samgen runs that task under Emu for every kind and writes what it shows as
// Explods of the victim. The engine says where the hit landed (samsho2.go).
const (
	markTaskVA  = 0x47327e
	sparkKinds  = 31 // 1-30; the row after them is no longer the table
	sparkAction = 30000
	sparkGroup  = 5
	sparkTicks  = 120
	redBloodVA  = 0x770af8 // option: blood is red, as in the captures
)

// sparkObject is one thing a hit shows: an animation that starts delay ticks
// after the hit at X,Y (forward and down as the victim sees it).
type sparkObject struct {
	Anim, Delay, Life int
	X, Y              int
	VX, VY, AX, AY    float64
	Fixed             bool // drawn facing right whoever is hit
	Mask              int  // of its palette entries
}

// How the victim took the hit.
const (
	sparkHit = iota
	sparkGuard
	sparkGuardBare // guarded without its weapon
)

// SparkObjects is what a hit of a kind shows.
func SparkObjects(ch *Character, kind, taken int) []sparkObject {
	const x0, y0 = 300, 150
	w := newProjWorld(ch)
	if !w.useRealAnims() {
		return nil
	}
	m := w.m
	delete(m.stubs, effectSpawnVA) // here the effects are the point
	m.Write(redBloodVA, 1, 1)
	victim := w.player() + objSize
	m.Write(victim+0x4e, 2, x0)
	if taken != sparkHit {
		m.Write(victim+0xfd, 1, 1)
	}
	if taken == sparkGuardBare {
		m.Write(victim+0xf4, 1, 1)
	}
	mark := w.alloc()
	m.Write(mark, 4, markTaskVA)
	m.Write(mark+0x68, 4, 0xffffffff)
	m.Write(mark+0x26, 2, 0xffff)
	m.Write(mark+0x3a, 2, 0xffff)
	m.Write(mark+0x4e, 2, x0)
	m.Write(mark+0x50, 2, y0)
	m.Write(mark+0xcc, 4, victim)
	m.Write(mark+0xd4, 2, uint32(kind))
	w.spawned = append(w.spawned, mark)

	s16 := func(a uint32) int { return int(int16(m.R16(a))) }
	type seen struct {
		sparkObject
		vx, vy int
	}
	found := map[uint32]*seen{}
	var order []uint32
	for t := 0; t < sparkTicks; t++ {
		w.resetSprites()
		for i := 0; i < len(w.spawned); i++ { // tasks started now run now
			o := w.spawned[i]
			if w.dead[o] {
				continue
			}
			if err := w.runHandler(o); err != nil {
				w.dead[o] = true
				continue
			}
			if w.dead[o] || s16(o+0x68) < 0 {
				continue
			}
			s := found[o]
			if s == nil {
				// The simulated victim faces left, so forward is -x.
				s = &seen{sparkObject: sparkObject{Anim: s16(o + 0x68), Delay: t, X: x0 - s16(o+0x4e), Y: s16(o+0x50) - y0,
					Fixed: m.R8(o+0x7f) != m.R8(victim+0x7f)}, vx: s16(o + 0x52), vy: s16(o + 0x56)}
				s.Mask = bankMask(m.R8(o + 0x88))
				found[o] = s
				order = append(order, o)
			} else if s.Life == 1 {
				vx, vy := s16(o+0x52), s16(o+0x56)
				s.VX, s.VY = -float64(vx)/256, float64(vy)/256
				s.AX, s.AY = -float64(vx-s.vx)/256, float64(vy-s.vy)/256
			}
			s.Life++
		}
	}
	var out []sparkObject
	for _, o := range order {
		out = append(out, found[o].sparkObject)
	}
	return out
}

// bankMask is what the display list builder (0x4DC825) ands an object's palette
// entries with, from its flags at +0x88: one file entry serves two looks.
func bankMask(flags uint32) int {
	switch {
	case flags&0x20 != 0:
		return 0xff
	case flags&0x08 != 0:
		return 0x1ff
	}
	return 0xfff
}

// sparkSprites are the files class 0x13 draws from.
func sparkSprites(game string) ([]*SprFile, error) {
	var out []*SprFile
	files, _ := filepath.Glob(filepath.Join(game, "DATA", "F*.SPR"))
	for _, f := range files {
		s, err := LoadSpr(f)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// AddSparks adds the art of every spark to the character and returns the
// state -2 controllers that show them on it.
func (b *Built) AddSparks(ch *Character, sprs []*SprFile) (string, error) {
	when := map[sparkObject]map[int][]int{} // object -> how taken -> kinds
	var objects []sparkObject
	for taken := sparkHit; taken <= sparkGuardBare; taken++ {
		for kind := 1; kind < sparkKinds; kind++ {
			for _, o := range SparkObjects(ch, kind, taken) {
				if when[o] == nil {
					when[o] = map[int][]int{}
					objects = append(objects, o)
				}
				if ks := when[o][taken]; len(ks) == 0 || ks[len(ks)-1] != kind {
					when[o][taken] = append(ks, kind)
				}
			}
		}
	}
	type start struct {
		commonPicture
		delay int
	}
	actions := map[start]int{}
	var sb strings.Builder
	sb.WriteString("; sparks and blood where the hit landed (sparks.go)\n")
	for _, o := range objects {
		k := start{commonPicture{o.Anim, o.Mask}, o.Delay}
		no, ok := actions[k]
		if !ok {
			f, err := b.commonArt(ch, sprs, k.commonPicture)
			if err != nil {
				return "", err
			}
			if o.Delay > 0 {
				f = append([]airFrame{{group: -1, time: o.Delay}}, f...)
			}
			no = sparkAction + len(actions)
			actions[k] = no
			b.Actions = append(b.Actions, airAction{no: no, name: fmt.Sprintf("effect %d after %d ticks", o.Anim, o.Delay), frames: f})
		}
		var on []string
		for taken, cond := range []string{
			"!GetHitVar(guarded)",
			fmt.Sprintf("GetHitVar(guarded) && var(%d) = 0", varDisarmed),
			fmt.Sprintf("GetHitVar(guarded) && var(%d) > 0", varDisarmed),
		} {
			if ks := when[o][taken]; len(ks) > 0 {
				on = append(on, fmt.Sprintf("trigger%d = %s && (%s)", len(on)+1, cond, kindTest(ks)))
			}
		}
		facing := "1"
		if o.Fixed {
			facing = "Facing"
		}
		// Velocity and acceleration only start to count from the second
		// tick, so a moving thing must not be delayed; none is.
		fmt.Fprintf(&sb, `[State -2, Spark]
type = Explod
triggerall = Map(%s) > 0
%s
anim = %d
postype = p1
pos = Map(%s) + %d, Map(%s) + %d
facing = %s
velocity = %g, %g
accel = %g, %g
removetime = %d
sprpriority = 6
ownpal = 1
ignorehitpause = 1
pausemovetime = -1
supermovetime = -1

`, hitSparkMap, strings.Join(on, "\n"), no, hitXMap, o.X, hitYMap, o.Y, facing, o.VX, o.VY, o.AX, o.AY, o.Delay+o.Life)
	}
	fmt.Fprintf(&sb, "[State -2, Spark shown]\ntype = MapSet\ntrigger1 = Map(%[1]s) > 0\nmap = \"%[1]s\"\nvalue = 0\n\n", hitSparkMap)
	return sb.String(), nil
}

// commonPicture is an animation of class 0x13 under a palette mask.
type commonPicture struct{ anim, mask int }

// commonArt draws one, once: a frame for each of the script's, with group -1
// for those that show nothing.
func (b *Built) commonArt(ch *Character, sprs []*SprFile, p commonPicture) ([]airFrame, error) {
	if f, ok := b.common[p]; ok {
		return f, nil
	}
	an, err := ch.Game1.MenuAnim(p.anim)
	if err != nil {
		return nil, err
	}
	ram := ch.Game1.FightPalette()
	seen := make([]color.RGBA, len(ram))
	for i := range seen {
		seen[i] = ram[i&p.mask]
	}
	if b.common == nil {
		b.common = map[commonPicture][]airFrame{}
	}
	next := 0
	for _, fs := range b.common {
		for _, f := range fs {
			if f.group >= 0 {
				next++
			}
		}
	}
	var out []airFrame
	for _, fr := range an.Frames {
		c, err := composeSpark(fr, ch, sprs, seen)
		if err != nil {
			return nil, err
		}
		f := airFrame{group: -1, time: fr.Time + 1, offX: fr.DX, offY: fr.DY}
		if c != nil {
			c.Group, c.Number = sparkGroup, uint16(next)
			b.Sprites = append(b.Sprites, *c)
			f.group, f.number, f.flip = sparkGroup, next, fr.Flags&0x8000 != 0
			next++
		}
		out = append(out, f)
	}
	b.common[p] = out
	return out, nil
}

// The victim's maps the engine fills on a hit (samsho2.go).
const (
	hitSparkMap = "_iksys_hitspark"
	hitXMap     = "_iksys_hitx"
	hitYMap     = "_iksys_hity"
)

// kindTest is true for the kinds in ks.
func kindTest(ks []int) string {
	sort.Ints(ks)
	var parts []string
	for i := 0; i < len(ks); {
		j := i
		for j+1 < len(ks) && ks[j+1] == ks[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, fmt.Sprintf("Map(%s) = %d", hitSparkMap, ks[i]))
		} else {
			parts = append(parts, fmt.Sprintf("Map(%s) = [%d, %d]", hitSparkMap, ks[i], ks[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, " || ")
}

// composeSpark draws one frame, or nil when the frame shows nothing. The
// sprites carry their own colours: the character's palette has no room.
func composeSpark(fr Frame, ch *Character, sprs []*SprFile, ram []color.RGBA) (*SffSprite, error) {
	c, err := Compose(fr, ch.Tables, ch.Game1, sprs, ram)
	if err != nil {
		return nil, err
	}
	if len(c.Missing) == len(fr.Sprites) || c.Img == nil {
		return nil, nil
	}
	return &SffSprite{AxisX: int16(c.AxisX), AxisY: int16(c.AxisY), Img: c.Img}, nil
}
