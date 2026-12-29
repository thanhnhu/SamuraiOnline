package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// Projectiles. A special's script step spawns one by calling 0x4781C0 with
// the projectile type in D0 (table 0x4783E1: 24-bit handler per type), often
// only on one frame of its animation (CMP +0x7C). The spawner copies the
// owner's position and facing into a new object, which then runs its own
// handlers: they pick animations from per-type tables, set velocities
// through the owner's velocity table (velocity.go) and move once per tick
// (0x418CEA: v += +0xD0/+0xD2, then position). samgen runs both the spawning
// step and the projectile under Emu and records what they do.

const (
	projSpawnVA   = 0x4781c0
	taskCreateVA  = 0x418d60
	taskDeleteVA  = 0x418f1a
	collisionVA   = 0x4711f0
	playerPtrP1VA = 0x770a46
	playerPtrP2VA = 0x770a4a
	opponentPtrVA = 0x770a5e
	objBase       = 0x10000000 // fake object memory, outside the image
	objSize       = 0x400
	groundY       = 0xe0 // the ground line the player code checks (+0x50)
	// traceOpponentDistance places the opponent for TraceAction: far enough
	// that distance-dependent branches take their "out of reach" path.
	defaultOpponentDistance = 0x100
)

var traceOpponentDistance = defaultOpponentDistance

// Animation interpreter entry points (FUN_0041ffc4 and its wrappers).
var animStepVAs = []uint32{0x41ffc4, 0x41ffbf, 0x41ffa7}

// Calls whose effects samgen does not model: sound, effects, bookkeeping.
var emuNoops = []uint32{0x46cae5}

// Sound requests: 0x419EEC plays request D0; 0x419EC7 first adds 1 or 2
// by the screen x in D1 (left, middle, right channel variants).
const (
	soundVA    = 0x419eec
	soundPosVA = 0x419ec7
)

// effectSpawnVA starts a visual effect object and returns it in A1; samgen
// hands back a dummy whose animation is already over.
const effectSpawnVA = 0x46c820

// roundTimerVA is the round clock; actions that wait end when it is zero.
const roundTimerVA = 0x770ac6

type ProjTick struct {
	Anim       int
	X, Y       int // relative to the owner at spawn, game pixels, facing right
	VX, VY     int // 8.8
	AccX, AccY int
}

type Projectile struct {
	Type      int
	Strength  int
	Step      int // script step that spawns it
	OwnerAnim int // animation the owner shows at that step
	Frame     int // animation frame (0-based) of that step, -1 when on entry
	Ticks     []ProjTick
	Err       error // why the emulation stopped early, if it did
}

type animState struct {
	anim, frame, timer int
}

// projWorld is one emulated scene: the owner, its opponent, and whatever
// gets spawned.
type projWorld struct {
	m       *Emu
	ch      *Character
	next    uint32
	anims   map[uint32]*animState
	spawned []uint32
	dead    map[uint32]bool
	sounds  []soundReq // sound requests made since the last tick was recorded
	victim  []int      // the opponent's requests taken so far
}

func newProjWorld(ch *Character) *projWorld {
	w := &projWorld{m: NewEmu(ch.Exe), ch: ch, next: objBase, anims: map[uint32]*animState{}, dead: map[uint32]bool{}}
	m := w.m
	m.game1 = ch.Game1.b
	m.Budget = 400000
	player, opp := w.alloc(), w.alloc()
	m.Write(playerPtrP1VA, 4, player)
	m.Write(playerPtrP2VA, 4, opp)
	m.Write(opponentPtrVA, 4, opp)
	for _, o := range []uint32{player, opp} {
		m.Write(o+0x68, 4, 0xffffffff) // no animation shown yet: the first one starts fresh
		m.Write(o+0x26, 2, 0xffff)     // empty attack box list
		m.Write(o+0x3a, 2, 0xffff)     // empty body box list
		m.Write(o+0x64, 2, uint32(ch.No))
		m.Write(o+0xf6, 1, uint32(ch.No))
		m.Write(o+0x50, 2, groundY) // on the ground
	}
	m.Write(opp+0xef, 1, 1)
	m.Write(opp+0x7f, 1, 1)
	m.Write(opp+0x4e, 2, uint32(0x80+traceOpponentDistance))
	m.Write(player+0x4e, 2, 0x80)
	m.Stub(taskCreateVA, func(m *Emu) error {
		o := w.alloc()
		m.Write(regA1, 4, o)
		m.Write(o+0x68, 4, 0xffffffff)
		m.Write(o+0x26, 2, 0xffff)
		m.Write(o+0x3a, 2, 0xffff)
		// The new task's handler and class, as 0x418D60 sets them from A0.
		m.Write(o, 4, m.R32(regA0))
		w.spawned = append(w.spawned, o)
		return nil
	})
	m.Stub(taskDeleteVA, func(m *Emu) error {
		w.dead[m.R32(regA6)] = true
		return errEmuStop
	})
	m.Stub(collisionVA, func(m *Emu) error { m.zf = true; return nil })
	for _, a := range animStepVAs {
		m.Stub(a, func(m *Emu) error { w.animTick(m.R32(regA6)); return nil })
	}
	m.Write(roundTimerVA, 2, 0x9900)
	m.Stub(effectSpawnVA, func(m *Emu) error {
		o := w.alloc()
		m.Write(o+0xfa, 1, 1)
		m.Write(regA1, 4, o)
		return nil
	})
	m.Stub(soundVA, func(m *Emu) error {
		w.sounds = append(w.sounds, soundReq{m.R32(regA6), int(m.R16(regD0))})
		return nil
	})
	m.Stub(soundPosVA, func(m *Emu) error {
		req, x := int(m.R16(regD0)), int(int16(m.R16(regD0+4)))
		if x >= 0x60 {
			req++
		}
		if x >= 0xe0 {
			req++
		}
		w.sounds = append(w.sounds, soundReq{m.R32(regA6), req})
		return nil
	})
	for _, a := range emuNoops {
		m.Stub(a, func(*Emu) error { return nil })
	}
	return w
}

func (w *projWorld) alloc() uint32 {
	o := w.next
	w.next += objSize
	return o
}

func (w *projWorld) player() uint32 { return objBase }

// animTick advances an object's animation one tick the way the script
// interpreter does: +0x7C frame index, +0xFA set once a non-looping
// animation has shown its last frame; in-frame movement is left for a
// script helper to commit, as the game does.
func (w *projWorld) animTick(o uint32) {
	m := w.m
	no := int(m.R16(o + 0x66))
	st := w.anims[o]
	m.Write(o+0x68, 2, uint32(no)) // the interpreter keeps the shown animation here
	if o != w.player() && o != w.player()+objSize {
		// Where it is drawn, which a projectile's off-screen check
		// (0x418C3B) reads: left at 0, every projectile would leave the
		// screen on its first tick (Ukyo's swallow did). Kept mid-screen,
		// a projectile only ends for reasons of its own; leaving the
		// screen is Ikemen's to handle. (The players' own screen clamp,
		// 0x45E247, is left out too: the camera would follow them.)
		m.Write(o+0x5c, 2, 0xa0)
		m.Write(o+0x5e, 2, 0x70)
	}
	if st == nil || st.anim != no {
		st = &animState{anim: no}
		w.anims[o] = st
		m.Write(o+0xfa, 1, 0)
	} else {
		st.timer++
	}
	if no <= 0 || no >= len(w.ch.Ply.Anims) || len(w.ch.Ply.Anims[no].Frames) == 0 {
		m.Write(o+0xfa, 1, 1)
		return
	}
	frames := w.ch.Ply.Anims[no].Frames
	if st.timer > frames[st.frame].Time {
		st.timer = 0
		if st.frame+1 < len(frames) {
			st.frame++
		} else if frames[st.frame].Loop {
			st.frame = 0
		} else {
			m.Write(o+0xfa, 1, 1)
		}
	}
	f := frames[st.frame]
	m.Write(o+0x7c, 1, uint32(st.frame))
	// The frame's move command (0x420820) only shifts where the sprite is
	// drawn (+0x5C) and leaves the step in +0x60/+0x62, cleared on every
	// tick; the object moves only when a script helper commits it
	// (0x48D1E8 adds it to +0x4E/+0x50).
	m.Write(o+0x60, 4, 0)
	if f.DX != 0 || f.DY != 0 {
		dx := f.DX
		if m.R8(o+0x7f) != 0 {
			dx = -dx
		}
		m.Write(o+0x60, 2, uint32(int16(dx)))
		m.Write(o+0x62, 2, uint32(int16(f.DY)))
	}
}

// postStepVA is the scheduler's table of per-class routines run after an
// object's handler (+0x20: 1 move + animate, 2 also accelerate by
// +0xD0/+0xD2, ...).
const postStepVA = 0x416097

// runHandler is one tick of the task scheduler (0x415F6A) for an object:
// count down +0x24, run the handler stored in its first long, then the
// post-step routine of its class.
func (w *projWorld) runHandler(o uint32) error {
	m := w.m
	m.Write(regA6, 4, o)
	if t := m.R16(o + 0x24); t != 0 {
		m.Write(o+0x24, 2, t-1)
	}
	h := m.R32(o) & 0xffffff
	if h == 0 {
		return errEmuStop
	}
	if err := m.Call(h); err != nil {
		if errors.Is(err, errEmuStop) {
			return nil
		}
		return err
	}
	if w.dead[o] {
		return nil
	}
	m.Write(regA6, 4, o)
	if class := m.R8(o + 0x20); class != 0 && class < 5 {
		if post := m.R32(postStepVA + 4*class); post != 0 {
			if err := m.Call(post); err != nil && !errors.Is(err, errEmuStop) {
				return err
			}
		}
	}
	return nil
}

// SpecialProjectile looks for a projectile spawned by the special whose
// script starts at p, within the steps ScriptAnims would walk.
func SpecialProjectile(ch *Character, p uint32, id byte, starts map[uint32]bool, air bool) *Projectile {
	if p == 0 {
		return nil
	}
	anim := -1 // animation the owner shows at step k
	for k := 0; k < 24; k++ {
		if k > 0 && starts[p+6*uint32(k)] {
			return nil
		}
		r := ch.Exe.Bytes(p+6*uint32(k), 6)
		if r == nil {
			return nil
		}
		h := binary.LittleEndian.Uint32(r) & 0xffffff
		if h < 0x401000 || ch.Exe.Bytes(h, 1) == nil {
			return nil
		}
		if arg := binary.LittleEndian.Uint16(r[4:]); arg < 0x8000 {
			anim = int(arg)
			if arg&0x4000 != 0 {
				anim = int(arg & 0x3ff)
			}
		}
		info := analyzeStep(ch.Exe, h, id)
		if info.anim >= 0 {
			anim = info.anim
		}
		if !callsSpawn(ch.Exe, h) {
			if info.ends {
				return nil
			}
			continue
		}
		for f := 0; f < 40; f++ {
			if pr := trySpawn(ch, p, k, f, id, air); pr != nil {
				if f == 0 && trySpawn(ch, p, k, 9, id, air) != nil {
					pr.Frame = -1 // not tied to a frame: on entering the step
				}
				pr.OwnerAnim = anim
				return pr
			}
		}
		return nil
	}
	return nil
}

// callsSpawn reports whether the straight-line code of a step handler may
// spawn a projectile: it calls the spawner, or calls through a pointer (a
// per-move table, as Kuroko's borrowed moves do) - trySpawn then finds out.
func callsSpawn(e *Exe, h uint32) bool {
	found := false
	walkCode(e, h, func(target uint32) { found = found || target == projSpawnVA })
	return found || callsIndirect(e, h)
}

func trySpawn(ch *Character, script uint32, step, frame int, id byte, air bool) *Projectile {
	w := newProjWorld(ch)
	m := w.m
	pl := w.player()
	m.Write(pl+0xe6, 1, uint32(id))
	m.Write(pl+0xe7, 1, 1)
	m.Write(pl+0xf9, 1, uint32(step))
	if air {
		// An air special: spawned on the ground, a projectile that flies
		// down (Ukyo's swallow) lands at once.
		m.Write(pl+0xee, 1, 1)
		m.Write(pl+0x50, 2, groundY-80)
	}
	if frame >= 0 {
		m.Write(pl+0x7c, 1, uint32(frame))
	}
	r := ch.Exe.Bytes(script+6*uint32(step), 6)
	arg := binary.LittleEndian.Uint16(r[4:])
	if arg < 0x8000 {
		m.Write(pl+0x66, 2, uint32(arg&0x3ff))
	}
	if os.Getenv("SAMGEN_DEBUG") != "" {
		m.OnWrite = func(a uint32, n int, v uint32) { fmt.Printf("w %x/%d=%x eip=%x\n", a, n, v, m.eip) }
	}
	var typ = -1
	m.Stub(projSpawnVA, func(m *Emu) error {
		typ = int(m.R8(regD0))
		// Run the real spawner, now without its own stub.
		delete(m.stubs, projSpawnVA)
		err := m.Call(projSpawnVA)
		m.stubs[projSpawnVA] = func(*Emu) error { return nil }
		return err
	})
	m.Write(regA6, 4, pl)
	if err := m.Call(binary.LittleEndian.Uint32(r) & 0xffffff); err != nil && !errors.Is(err, errEmuStop) {
		return nil
	}
	if typ < 0 || len(w.spawned) == 0 {
		return nil
	}
	o := w.spawned[0]
	pr := &Projectile{Type: typ, Strength: int(m.R8(o + 0xf0)), Step: step, Frame: frame}
	ox, oy := int16(m.R16(pl+0x4e)), int16(m.R16(pl+0x50))
	for t := 0; t < 120 && !w.dead[o]; t++ {
		if err := w.runHandler(o); err != nil {
			pr.Err = err
			break
		}
		if w.dead[o] {
			break
		}
		pr.Ticks = append(pr.Ticks, ProjTick{
			Anim: int(m.R16(o + 0x66)),
			X:    int(int16(m.R16(o+0x4e)) - ox), Y: int(int16(m.R16(o+0x50)) - oy),
			VX: int(int16(m.R16(o + 0x52))), VY: int(int16(m.R16(o + 0x56))),
			AccX: int(int16(m.R16(o + 0xd0))), AccY: int(int16(m.R16(o + 0xd2))),
		})
	}
	return pr
}

// ProjSpec is a projectile as an Ikemen Projectile controller sees it.
type ProjSpec struct {
	Anim       int     // projectile animation (game slot), the first that can hit
	Delay      int     // ticks from the spawning frame to that animation
	OffX, OffY int     // position then, relative to the owner (facing right)
	VX, VY     float64 // px per tick
	AX, AY     float64 // px per tick squared
	Life       int     // ticks it lasts, -1 until it leaves the screen
	Damage     int     // Ikemen units
	RemAnim    int     // what it shows once it stops hitting, or -1
	BoxHi      int     // high attribute byte of its strongest attack box
}

func animHits(ch *Character, a int) (hits bool, damage int) {
	hits, damage, _ = animHitBox(ch, a)
	return hits, damage
}

// animHitBox also gives the high attribute byte of the strongest box.
func animHitBox(ch *Character, a int) (hits bool, damage, hi int) {
	if a <= 0 || a >= len(ch.Ply.Anims) {
		return false, 0, 0
	}
	for _, f := range ch.Ply.Anims[a].Frames {
		for _, b := range f.Boxes {
			if b.Hits() {
				hits = true
				if b.IkemenDamage() > damage {
					damage, hi = b.IkemenDamage(), int(b.Attr>>8)
				}
			}
		}
	}
	return hits, damage, hi
}

// Spec reduces the recorded ticks to one Ikemen projectile: the first
// animation with an attack box, its offset, and its speed - the velocity
// the code set or, for projectiles that move by their animation or jump
// along (flame pillars), the average step over the time they can hit.
// Effects that never carry an attack box give false.
func (p *Projectile) Spec(ch *Character) (ProjSpec, bool) {
	first := -1
	for i, t := range p.Ticks {
		if ok, _ := animHits(ch, t.Anim); ok {
			first = i
			break
		}
	}
	if first < 0 {
		return ProjSpec{}, false
	}
	t0 := p.Ticks[first]
	s := ProjSpec{Anim: t0.Anim, Delay: first, OffX: t0.X, OffY: t0.Y, Life: -1}
	_, s.Damage, s.BoxHi = animHitBox(ch, t0.Anim)
	last := first
	for last+1 < len(p.Ticks) {
		if ok, _ := animHits(ch, p.Ticks[last+1].Anim); !ok {
			break
		}
		last++
	}
	if len(p.Ticks) < 120 || last+1 < len(p.Ticks) {
		s.Life = last - first + 1
	}
	s.RemAnim = -1
	if last+1 < len(p.Ticks) && p.Ticks[last+1].Anim != t0.Anim {
		s.RemAnim = p.Ticks[last+1].Anim
	}
	if t0.VX != 0 || t0.VY != 0 {
		s.VX, s.VY = float64(t0.VX)/256, float64(t0.VY)/256
		s.AX, s.AY = float64(t0.AccX)/256, float64(t0.AccY)/256
	} else if last > first {
		n := float64(last - first)
		s.VX = float64(p.Ticks[last].X-t0.X) / n
		s.VY = float64(p.Ticks[last].Y-t0.Y) / n
		if s.VX > 30 || s.VX < -30 || s.VY > 30 || s.VY < -30 {
			s.VX, s.VY = 0, 0
		}
	}
	return s, true
}

// ActionTick is one tick of an emulated player action.
type ActionTick struct {
	Anim     int
	Elem     int   // frame of the animation (0-based, +0x7C)
	Sounds   []int // sound requests made during the tick
	Disarmed bool  // its weapon is gone (+0xF4)
	Kind, ID int
	X, Y     int
}

const actionRunnerVA = 0x46afcb // per-tick script runner of the player object

// TraceAction runs a player action under Emu for up to n ticks, the way the
// player's main loop drives it: the script runner, then motion and the
// animation. It stops when the action returns to neutral (kind 0, id 0).
func TraceAction(ch *Character, kind, id, n int, rage, air bool) ([]ActionTick, error) {
	return traceActionHeld(ch, kind, id, n, rage, air, 0)
}

// Directions the player holds (+0xE9), facing right.
const (
	heldBack    = 0x04
	heldForward = 0x08
)

// traceActionHeld is TraceAction with directions held throughout.
func traceActionHeld(ch *Character, kind, id, n int, rage, air bool, held uint32) ([]ActionTick, error) {
	w := newProjWorld(ch)
	m := w.m
	pl := w.player()
	m.Write(pl+0xe6, 1, uint32(id))
	m.Write(pl+0xe7, 1, uint32(kind))
	m.Write(pl+0xc4, 2, 0xffff) // "previous action": forces a fresh start
	if rage {
		m.Write(pl+0xf0, 1, 0x20) // full rage gauge, which rage moves check
	}
	if air {
		m.Write(pl+0xee, 1, 1) // airborne, well above the ground
		m.Write(pl+0x50, 2, groundY-80)
	}
	var out []ActionTick
	for t := 0; t < n; t++ {
		if held != 0 {
			m.Write(pl+0xe9, 1, held)
		}
		m.Write(regA6, 4, pl)
		if c := m.R16(pl + 0x24); c != 0 { // the scheduler's countdown
			m.Write(pl+0x24, 2, c-1)
		}
		if err := m.Call(actionRunnerVA); err != nil && !errors.Is(err, errEmuStop) {
			return out, err
		}
		m.Write(regA6, 4, pl)
		// Player motion: velocity into position, then the animation.
		for _, f := range []uint32{0x41d500, 0x41d536} {
			if err := m.Call(f); err != nil {
				return out, err
			}
		}
		w.animTick(pl)
		// Back to a neutral action (kind 0, other than the one started):
		// that tick already belongs to standing.
		if k, i := int(m.R8(pl+0xe7)), int(m.R8(pl+0xe6)); k == 0 && (kind != 0 || i != id) {
			break
		}
		out = append(out, ActionTick{Anim: int(m.R16(pl + 0x66)), Sounds: w.takeSounds(), Disarmed: m.R8(pl+0xf4) != 0, Kind: int(m.R8(pl + 0xe7)), ID: int(m.R8(pl + 0xe6)),
			X: int(int16(m.R16(pl+0x4e))) - 0x80, Y: int(int16(m.R16(pl+0x50))) - groundY})
	}
	return out, nil
}

// PathTick is one tick of a traced move: the animation shown and how far the
// character moved in it (game pixels, facing right).
type PathTick struct {
	Anim, DX, DY int
}

// tracePath turns a trace into per-tick steps. The first tick moves from
// the starting position.
func tracePath(tr []ActionTick, startY int) []PathTick {
	out := make([]PathTick, len(tr))
	px, py := 0, startY
	for i, t := range tr {
		out[i] = PathTick{Anim: t.Anim, DX: t.X - px, DY: t.Y - py}
		px, py = t.X, t.Y
	}
	return out
}

// Real animation interpreter. The game keeps each player's PLY file at
// 0x521060 + base, base from the word table 0x614E68 and the long table
// 0x520FE0 (both by character, filled when the files load: P1 at +0,
// P2 at +0xA000). useRealAnims loads the character's file there so
// FUN_0041FFC4 itself runs the animations - frame timing, in-frame
// movement and, above all, the attack and body box lists (+0x26, +0x3A)
// that collision reads.
const (
	plyBaseVA      = 0x521060
	plyWordTableVA = 0x614e68
	plyLongTableVA = 0x520fe0
)

func (w *projWorld) useRealAnims() bool {
	name := fmt.Sprintf("PLY_%02X.PRG", w.ch.No)
	raw, ok := w.ch.Exe.Embedded[name]
	if !ok {
		return false
	}
	m := w.m
	for i, b := range raw {
		m.mem[plyBaseVA+uint32(i)] = b
	}
	m.Write(plyWordTableVA+2*uint32(w.ch.No), 2, 0)
	m.Write(plyLongTableVA+4*uint32(w.ch.No), 4, 0)
	for _, a := range animStepVAs {
		delete(m.stubs, a)
	}
	return true
}

const spriteNodeVA = 0x770a42 // the next free node of the sprite list

// resetSprites does what the frame loop does at 0x415E43 before objects
// run: an empty sprite list (head 0x771000, tail 0x771FC0, nodes from
// 0x771040 on), which the animation interpreter links its sprites into.
func (w *projWorld) resetSprites() {
	m := w.m
	m.Write(spriteNodeVA, 4, 0x771040)
	m.Write(0x771000+2, 2, 0x1fc0)
	m.Write(0x771fc0, 2, 0x1000)
	m.Write(0x771fc0+4, 2, 0xffff)
}

const (
	playerTaskVA  = 0x45c800 // the player task: set-up, then the per-frame list
	atrCheckVA    = 0x471576 // the "-ATR CHK" task: hits between the players
	screenClampVA = 0x45e247 // keeps a player on screen
)

// TraceDuel runs a special the way a match does: both players as the
// game's own player tasks (input, commands, actions, the real animation
// interpreter and its box lists), the spawned tasks, and the hit check, the
// opponent standing dist pixels away and doing nothing. It returns the
// attacker's run from the tick the special starts to the tick it is back to
// neutral, and the index of the first tick the opponent is hit (-1 if not).
func TraceDuel(ch *Character, id, dist, n int, rage bool) ([]ActionTick, int, error) {
	r, err := DuelRun(ch, id, dist, n, rage)
	return r.Run, r.Hit, err
}

// Duel is a TraceDuel run with what happened to the opponent: the reaction
// it got (its +0xCA or kind-3 action at the hit) and the sound requests it
// made from the hit on (its voice).
type Duel struct {
	Run          []ActionTick
	Hit          int
	Reaction     int
	VictimSounds []int
	Disarmed     bool // the hit knocked the opponent's weapon away (+0xF4)
	NoContact    bool // run without the hit check: the attacker's own movement

	fx *effectLog // notes the tasks the run starts (effects.go)
}

func DuelRun(ch *Character, id, dist, n int, rage bool) (Duel, error) {
	var d Duel
	tr, hit, err := traceDuel(ch, id, dist, n, rage, &d)
	d.Run, d.Hit = tr, hit
	return d, err
}

// OwnMotion runs a ground action with the opponent dist pixels away but no
// hit check, so neither hits nor guards push the attacker: what is left is
// the movement the action's script gives it (in-frame move commands only
// shift the sprite, see animTick). The game still picks near or far
// animations by the distance.
func OwnMotion(ch *Character, id, dist, n int) ([]ActionTick, error) {
	d := Duel{NoContact: true}
	tr, _, err := traceDuel(ch, id, dist, n, false, &d)
	return tr, err
}

func traceDuel(ch *Character, id, dist, n int, rage bool, d *Duel) ([]ActionTick, int, error) {
	w := newProjWorld(ch)
	if !w.useRealAnims() {
		return nil, -1, fmt.Errorf("no PLY file")
	}
	m := w.m
	pl, opp := w.player(), w.player()+objSize
	m.Write(opp+0x4e, 2, uint32(0x80+dist))
	for _, o := range []uint32{pl, opp} {
		m.Write(o, 4, playerTaskVA)
	}
	if rage {
		m.Write(pl+0xf0, 1, 0x20)
	}
	if d.fx != nil {
		d.fx.begin(w)
	}
	if d.NoContact {
		// 0x45E247 keeps a player within 120 px of the screen centre
		// (+0x5C) and flags the wall (+0xE8). In a match the camera
		// follows; here it stays put, so it would cut a long run short.
		m.Stub(screenClampVA, func(m *Emu) error {
			m.Write(m.R32(regA6)+0xe8, 1, 0)
			return nil
		})
	}
	var out []ActionTick
	hit, started := -1, false
	for t := 0; t < n; t++ {
		if t == 2 && d.fx != nil {
			d.fx.force()
		} else if t == 2 {
			m.Write(pl+0xf7, 1, uint32(id)) // what the command reader leaves
		}
		if d.NoContact {
			// The opponent stays put (left alone it walks in), so the
			// players' bodies do not meet and push each other.
			m.Write(opp+0x4e, 2, uint32(0x80+dist))
		}
		w.resetSprites()
		// A task created this tick joins the end of the list and runs in
		// the same tick, as in the game's scheduler: Ukyo's dash slash
		// waits on the marker it throws having set itself up.
		for i := 0; i < 2+len(w.spawned); i++ {
			o := pl
			switch {
			case i == 1:
				o = opp
			case i > 1:
				o = w.spawned[i-2]
			}
			if w.dead[o] {
				continue
			}
			node := m.R32(spriteNodeVA)
			if err := w.runHandler(o); err != nil && (o == pl || o == opp) {
				return out, hit, err
			}
			if d.fx != nil && !w.dead[o] {
				d.fx.see(o, m.R32(spriteNodeVA) != node)
			}
		}
		if !d.NoContact {
			m.Write(regA6, 4, pl)
			if err := m.Call(atrCheckVA); err != nil && !errors.Is(err, errEmuStop) {
				return out, hit, err
			}
		}
		kind, cur := int(m.R8(pl+0xe7)), int(m.R8(pl+0xe6))
		if d.fx != nil {
			if d.fx.next(kind, cur, m.R8(opp+0xe7) == 3 || m.R16(opp+0xca) != 0) {
				break
			}
			continue
		}
		if !started {
			if kind == 1 && cur == id {
				started = true
			} else {
				w.takeSounds()
				continue
			}
		}
		if kind == 0 || kind == 3 { // neutral again, or hit itself
			break
		}
		if hit < 0 && (m.R8(opp+0xe7) == 3 || m.R16(opp+0xca) != 0) {
			hit = len(out)
			if m.R8(opp+0xe7) == 3 {
				d.Reaction = int(m.R8(opp + 0xe6))
			} else {
				d.Reaction = int(m.R16(opp+0xca)) & 0xff
			}
			w.victim = nil // its voice from here on
		}
		out = append(out, ActionTick{Anim: int(m.R16(pl + 0x66)), Elem: int(m.R8(pl + 0x7c)), Sounds: w.takeSounds(), Kind: kind, ID: cur,
			X: int(int16(m.R16(pl+0x4e))) - 0x80, Y: int(int16(m.R16(pl+0x50))) - groundY})
	}
	if hit >= 0 {
		d.VictimSounds = w.victim
		d.Disarmed = m.R8(opp+0xf4) != 0
	}
	return out, hit, nil
}

type soundReq struct {
	obj uint32
	req int
}

// takeSounds hands over the sound requests made since the last call,
// except those of the opponent (the second object).
func (w *projWorld) takeSounds() []int {
	var out []int
	for _, s := range w.sounds {
		if s.obj != w.player()+objSize {
			out = append(out, s.req)
		} else {
			w.victim = append(w.victim, s.req)
		}
	}
	w.sounds = nil
	return out
}
