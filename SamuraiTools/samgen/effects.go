package main

import (
	"fmt"
	"strings"
)

// Effects. Actions start tasks of their own through 0x46C820 (dust, smoke,
// afterimages, feathers; the number in D0 picks one from the table at
// 0x46C921), and thrown things start more. An effect shows an animation of the
// fighter's own file or of the common class 0x13, and moves however its code
// says.
//
// samgen runs the action in a duel with all its tasks and writes what each one
// shows as an Explod whose action has the whole path in its frame offsets: one
// frame for every picture and place, so any motion comes out exact.

const (
	effectAction   = 31000 // + n: a path
	commonClass    = 0x13
	effectRun      = 400      // ticks an action may take
	effectTail     = 150      // ticks its effects may go on after it
	groundDustVA   = 0x46cc21 // somebody hit the ground
	maxEffectTicks = 240
)

// effectTick is one tick of an effect: where it is from where it began
// (forward as its owner looked then, and down), and what it shows.
type effectTick struct {
	Anim, Frame int
	X, Y        int
	Shown       bool
}

// Effect is one task's show.
type Effect struct {
	Start    int // tick of the action it appears
	X, Y     int // from the owner then
	Flip     bool
	Common   bool // animation of class 0x13, not of the fighter
	Mask     int
	Follows  bool // stays on the owner
	Behind   bool // drawn behind the fighter
	OfVictim bool // the opponent's doing, not the owner's
	Shot     bool // a projectile it threw
	FromShot bool // started by one
	Late     int  // ticks between the action's end and its start
	Ticks    []effectTick
	Task     uint32 // the handler, to name it by
}

type effectObj struct {
	Effect
	class, first   int
	ox, oy         int
	sign           int
	parent         uint32
	moved, strayed bool
	relX, relY     int
	plx, ply       int
}

// effectLog follows the tasks of a duel run.
type effectLog struct {
	kind, id   int
	air        bool
	held       uint32
	w          *projWorld
	tick       int // of the action, -1 before it
	end        int // tick the action ended, -1 before
	hit        int // tick it hit, -1
	parent     map[uint32]uint32
	shot       map[uint32]bool // projectiles
	mark       map[uint32]bool // hit sparks (sparks.go) and what they start
	objs       map[uint32]*effectObj
	order      []uint32
	plx, ply   int
	sign       int
	plPriority int
	alive      bool  // something of it was on screen this tick
	anims      []int // the fighter's, by tick
}

func (l *effectLog) begin(w *projWorld) {
	l.w, l.tick, l.end, l.hit = w, -1, -1, -1
	l.parent, l.shot, l.mark, l.objs = map[uint32]uint32{}, map[uint32]bool{}, map[uint32]bool{}, map[uint32]*effectObj{}
	m := w.m
	m.Write(redBloodVA, 1, 1)
	delete(m.stubs, effectSpawnVA)
	create := m.stubs[taskCreateVA]
	m.Stub(taskCreateVA, func(m *Emu) error {
		by := m.R32(regA6)
		task := m.R32(regA0)
		err := create(m)
		o := m.R32(regA1)
		l.parent[o] = by
		l.mark[o] = l.mark[by] || task == markTaskVA
		return err
	})
	m.Stub(projSpawnVA, func(m *Emu) error {
		n := len(w.spawned)
		f := m.stubs[projSpawnVA]
		delete(m.stubs, projSpawnVA)
		err := m.Call(projSpawnVA)
		m.stubs[projSpawnVA] = f
		for _, o := range w.spawned[n:] {
			l.shot[o] = true
		}
		return err
	})
}

// force starts the action: a special on the ground as the command reader
// does, anything else the way TraceAction does.
func (l *effectLog) force() {
	m, pl := l.w.m, l.w.player()
	if l.kind == 1 && !l.air {
		m.Write(pl+0xf7, 1, uint32(l.id))
		return
	}
	m.Write(pl+0xe6, 1, uint32(l.id))
	m.Write(pl+0xe7, 1, uint32(l.kind))
	m.Write(pl+0xc4, 2, 0xffff)
	if l.air {
		m.Write(pl+0xee, 1, 1)
		m.Write(pl+0x50, 2, groundY-80)
	}
}

func (l *effectLog) s16(a uint32) int { return int(int16(l.w.m.R16(a))) }

// see notes object o, which just ran; drawn says it put a sprite on screen.
func (l *effectLog) see(o uint32, drawn bool) {
	m, pl := l.w.m, l.w.player()
	if l.tick < 0 && o == pl && int(m.R8(pl+0xe7)) == l.kind && int(m.R8(pl+0xe6)) == l.id {
		l.tick = 0
	}
	if l.tick < 0 {
		return
	}
	opp := pl + objSize
	if o == pl {
		if l.end < 0 {
			l.anims = append(l.anims, l.s16(pl+0x66))
			l.plx, l.ply, l.sign = l.s16(pl+0x4e), l.s16(pl+0x50), 1
			if m.R8(pl+0x7f) != 0 {
				l.sign = -1
			}
			l.plPriority = l.s16(pl + 0x76)
		}
		return
	}
	if o == opp || l.mark[o] || l.s16(o+0x68) < 0 {
		return
	}
	l.alive = l.alive || drawn
	x, y := l.s16(o+0x4e), l.s16(o+0x50)
	e := l.objs[o]
	if e == nil {
		if !drawn || l.end >= 0 && l.parent[o] == pl {
			return
		}
		e = &effectObj{class: l.s16(o + 0x64), first: l.tick, ox: x, oy: y, sign: l.sign, plx: l.plx, ply: l.ply}
		e.Start, e.X, e.Y = l.tick, (x-l.plx)*l.sign, y-l.ply
		if l.end >= 0 {
			e.Start, e.Late = l.end-1, l.tick-l.end+1
		}
		e.relX, e.relY = e.X, e.Y
		e.Flip = (m.R8(o+0x7f) != 0) != (l.sign < 0)
		e.Common, e.Mask, e.Task = e.class == commonClass, bankMask(m.R8(o+0x88)), m.R32(o)&0xffffff
		e.Shot = l.shot[o]
		for p := o; p != 0 && p != pl; p = l.parent[p] {
			if l.shot[p] && p != o {
				e.FromShot = true
			}
			if p == opp {
				e.OfVictim = true
			}
		}
		l.objs[o] = e
		l.order = append(l.order, o)
	}
	e.Behind = l.s16(o+0x76) < l.plPriority
	if l.end < 0 {
		e.moved = e.moved || l.plx != e.plx || l.ply != e.ply
		e.strayed = e.strayed || (x-l.plx)*l.sign != e.relX || y-l.ply != e.relY
	}
	if len(e.Ticks) < maxEffectTicks {
		e.Ticks = append(e.Ticks, effectTick{Anim: l.s16(o + 0x68), Frame: int(m.R8(o + 0x7c)),
			X: (x - e.ox) * e.sign, Y: y - e.oy, Shown: drawn})
	}
}

// next ends a tick and reports whether the run is over.
func (l *effectLog) next(kind, id int, hit bool) bool {
	if l.tick < 0 {
		return false
	}
	if hit && l.hit < 0 {
		l.hit = l.tick
	}
	if l.end < 0 && l.tick > 0 && kind != l.kind && (kind == 0 || kind == 3) || l.kind == 0 && id != l.id && l.end < 0 {
		l.end = l.tick
	}
	l.tick++
	alive := l.alive
	l.alive = false
	return l.end >= 0 && (!alive || l.tick > l.end+effectTail)
}

// effects are the tasks' shows, in order.
func (l *effectLog) effects(ch *Character) (out []Effect) {
	for _, o := range l.order {
		e := l.objs[o]
		if e.class != commonClass && e.class != ch.No {
			continue
		}
		e.Follows = e.moved && !e.strayed
		out = append(out, e.Effect)
	}
	return out
}

// traceEffects runs an action and returns its effects. With contact the
// opponent can be hit, and only what the action's owner shows is kept: what
// the victim shows belongs to its reaction.
func traceEffects(ch *Character, l *effectLog, dist int, contact, rage bool) ([]Effect, error) {
	d := Duel{NoContact: !contact, fx: l}
	if _, _, err := traceDuel(ch, l.id, dist, effectRun+effectTail, rage, &d); err != nil {
		return nil, err
	}
	var out []Effect
	for _, e := range l.effects(ch) {
		if !e.OfVictim {
			out = append(out, e)
		}
	}
	return out, nil
}

// segment is a stretch of ticks showing one animation.
type segment struct{ anim, from, to int }

func segments(n int, anim func(int) int) (out []segment) {
	for i := 0; i < n; i++ {
		if k := len(out) - 1; k >= 0 && out[k].anim == anim(i) {
			out[k].to = i + 1
		} else {
			out = append(out, segment{anim(i), i, i + 1})
		}
	}
	return out
}

// tickMap takes a tick of the run anims to the tick of path that shows the same:
// the two were traced in different ways and a script step may take a tick more
// in one. The end of a stretch goes to the end of the other's.
func tickMap(anims []int, path []PathTick) func(t int, end bool) int {
	a := segments(len(anims), func(i int) int { return anims[i] })
	b := segments(len(path), func(i int) int { return path[i].Anim })
	return func(t int, end bool) int {
		t = min(max(t, 0), max(len(path)-1, 0))
		for i, s := range a {
			if i >= len(b) || b[i].anim != s.anim {
				break
			}
			if t >= s.from && t < s.to {
				if end && t == s.to-1 {
					return b[i].to - 1
				}
				return min(b[i].from+t-s.from, b[i].to-1)
			}
		}
		return t
	}
}

// AddEffects adds the art of every effect and the controllers that show it to
// the states of the specials and the reactions.
func (b *Built) AddEffects(ch *Character, normals []Normal, sprs []*SprFile) error {
	b.effects, b.paths = map[int]string{}, map[string]int{}
	for i, n := range normals {
		if n.ActionID == 0 || !strings.HasPrefix(n.Button, "special:") || n.Marker != nil || len(n.Path) == 0 {
			continue
		}
		if n.Internal {
			continue // with the special it continues, below
		}
		dist := 400
		if n.CloseDist > 0 {
			dist = closeDistance
		}
		far := &effectLog{kind: 1, id: n.ActionID, air: n.Stance == "A"}
		all, err := traceEffects(ch, far, dist, false, n.Rage)
		if err != nil {
			return err
		}
		var fx []Effect
		known, shots := map[[2]int]bool{}, 0
		for _, e := range all {
			known[[2]int{int(e.Task), e.Ticks[0].Anim}] = true
			if e.Shot {
				if shots++; shots == 1 && n.Projectile != nil {
					continue // the state fires it (writeProjectile, writeEffect)
				}
			}
			fx = append(fx, e)
		}
		if err := b.showEffects(ch, sprs, n.State, fx, tickMap(far.anims, n.Path), ""); err != nil {
			return err
		}
		if n.Stance == "A" || n.CloseDist > 0 {
			continue
		}
		// What it only shows once it hits.
		hitDist := -1
		for _, d := range hitDistances {
			if r, err := cachedDuel(ch, n.ActionID, d, 400, n.Rage); err == nil && r.Hit >= 0 {
				hitDist = d
				break
			}
		}
		if hitDist < 0 {
			continue
		}
		hit := &effectLog{kind: 1, id: n.ActionID}
		if all, err = traceEffects(ch, hit, hitDist, true, n.Rage); err != nil {
			return err
		}
		if n.OnHit != nil && n.OnHit.State > 0 && i+1 < len(normals) && normals[i+1].State == n.OnHit.State {
			from := n.OnHit.Tick
			fx = nil
			for _, e := range all {
				if e.Start >= from && !e.Shot && !e.FromShot {
					e.Start -= from
					fx = append(fx, e)
				}
			}
			after := hit.anims[min(from, len(hit.anims)):]
			err = b.showEffects(ch, sprs, n.OnHit.State, fx, tickMap(after, normals[i+1].Path), "")
		} else {
			fx = nil
			for _, e := range all {
				if !known[[2]int{int(e.Task), e.Ticks[0].Anim}] && !e.Shot && !e.FromShot && hit.hit >= 0 {
					fx = append(fx, e)
				}
			}
			err = b.showEffects(ch, sprs, n.State, fx, tickMap(hit.anims, n.Path), "MoveHit")
		}
		if err != nil {
			return err
		}
	}
	for _, id := range customReactions(ch) {
		if isAirReaction(id) {
			continue
		}
		tr, err := TraceAction(ch, 3, id, 400, false, false)
		if err != nil || len(tr) < 2 {
			continue
		}
		l := &effectLog{kind: 3, id: id}
		fx, err := traceEffects(ch, l, 400, false, false)
		if err != nil {
			continue // the state falls back, too
		}
		if err := b.showEffects(ch, sprs, reactionState+id, fx, tickMap(l.anims, tracePath(tr, 0)), ""); err != nil {
			return err
		}
	}
	return b.addGroundDust(ch, sprs)
}

// pathAction is the action that plays an effect after delay empty ticks: every
// picture where the effect was when it showed it.
func (b *Built) pathAction(ch *Character, sprs []*SprFile, e Effect, delay int) (no int, shows bool, err error) {
	var out []airFrame
	if delay > 0 {
		out = append(out, airFrame{group: -1, time: delay})
	}
	for _, t := range e.Ticks {
		f := airFrame{group: -1}
		if t.Shown {
			if e.Common {
				fs, err := b.commonArt(ch, sprs, commonPicture{t.Anim, e.Mask})
				if err != nil {
					return 0, false, err
				}
				if t.Frame < len(fs) {
					f = fs[t.Frame]
				}
			} else {
				for _, g := range b.raw[t.Anim].frames {
					if g.src == t.Frame {
						f = airFrame{group: g.group, number: g.number, offX: g.offX, offY: g.offY, flip: g.flip}
					}
				}
			}
		}
		if f.group < 0 {
			f = airFrame{group: -1}
		} else {
			shows = true
			// The offsets turn with the explod.
			if e.Flip {
				f.offX -= t.X
			} else {
				f.offX += t.X
			}
			f.offY += t.Y
		}
		f.time, f.src = 1, 0
		if k := len(out) - 1; k >= 0 && (k > 0 || delay == 0) {
			if p := out[k]; p.group == f.group && p.number == f.number && p.offX == f.offX && p.offY == f.offY && p.flip == f.flip {
				out[k].time++
				continue
			}
		}
		out = append(out, f)
	}
	if !shows {
		return 0, false, nil
	}
	key := fmt.Sprint(out)
	no, ok := b.paths[key]
	if !ok {
		no = effectAction + len(b.paths)
		b.paths[key] = no
		b.Actions = append(b.Actions, airAction{no: no, name: fmt.Sprintf("effect task %X, animation %d", e.Task, e.Ticks[0].Anim), frames: out})
	}
	return no, true, nil
}

// showEffects writes the controllers of one state. at takes a tick of the run the
// effects come from to one of the state; cond is a further trigger.
func (b *Built) showEffects(ch *Character, sprs []*SprFile, state int, fx []Effect, at func(int, bool) int, cond string) error {
	var sb strings.Builder
	fromShot := false
	type run struct {
		Effect
		no, to int
	}
	var runs []run
next:
	for _, e := range fx {
		no, shows, err := b.pathAction(ch, sprs, e, e.Late)
		if err != nil {
			return err
		}
		if !shows {
			continue
		}
		// Dust of a run: the same thing tick after tick is one controller.
		for i := range runs {
			r := &runs[i]
			if r.no == no && r.Flip == e.Flip && r.Y == e.Y && e.X-r.X <= 4 && r.X-e.X <= 4 && e.Start-r.to <= 1 && e.Late == 0 {
				r.to = max(r.to, e.Start)
				continue next
			}
		}
		runs = append(runs, run{e, no, e.Start})
	}
	for _, r := range runs {
		from, to := at(r.Start, false), at(r.Start, false)
		if r.to > r.Start {
			to = at(r.to, true)
		}
		when, once := fmt.Sprintf("Time = %d", from), "persistent = 0\nignorehitpause = 1\n"
		if to > from {
			when, once = fmt.Sprintf("Time = [%d, %d]", from, to), ""
		}
		if cond != "" {
			when += " && " + cond
		}
		life := r.Late + len(r.Ticks)
		facing, priority, extra := 1, 3, ""
		if r.Flip {
			facing = -1
		}
		if r.Behind {
			priority = 1
		}
		if r.Follows {
			extra = "bindtime = -1\nremoveonchangestate = 1\n"
		}
		if r.FromShot {
			fromShot = true
			extra += fmt.Sprintf("id = %d\n", effectAction+state)
		}
		fmt.Fprintf(&sb, `[State %d, Effect %X]
type = Explod
trigger1 = %s
%sanim = %d
postype = p1
pos = %d, %d
facing = %d
removetime = %d
sprpriority = %d
ownpal = 1
%s
`, state, r.Task, when, once, r.no, r.X, r.Y, facing, life, priority, extra)
	}
	if fromShot {
		b.effects[-2] += fmt.Sprintf(`[State -2, Shot landed]
type = RemoveExplod
trigger1 = NumExplod(%[1]d) > 0 && ProjContactTime(%[2]d) = [0, 2]
id = %[1]d

`, effectAction+state, state)
	}
	b.effects[state] += sb.String()
	return nil
}

// addGroundDust raises the dust of a fall where Ikemen's own states throw the
// victim down.
func (b *Built) addGroundDust(ch *Character, sprs []*SprFile) error {
	for _, id := range customReactions(ch) {
		l := &effectLog{kind: 3, id: id}
		fx, err := traceEffects(ch, l, 400, false, false)
		if err != nil {
			continue
		}
		done := map[int]bool{}
		for _, e := range fx {
			if e.Task != groundDustVA || done[e.Ticks[0].Anim] || e.Late > 0 {
				continue
			}
			done[e.Ticks[0].Anim] = true
			no, shows, err := b.pathAction(ch, sprs, e, 0)
			if err != nil {
				return err
			}
			if shows {
				b.effects[-2] += fmt.Sprintf(`[State -2, Ground dust]
type = Explod
trigger1 = StateNo = 5100 && Time = 0
anim = %d
postype = p1
pos = 0, 0
removetime = %d
sprpriority = 3
ownpal = 1

`, no, len(e.Ticks))
			}
		}
		if len(done) > 0 {
			return nil
		}
	}
	return nil
}
