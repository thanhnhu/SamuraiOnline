package main

// Three pieces of Samurai Shodown II that Ikemen has no equivalent of. They are
// asked for by the characters samgen generates; other characters never see them.
//
// Bodies (game 0x473BA9). Each tick, each player checks its body box against
// the opponent's and moves the *opponent* out of it, by at most a few pixels.
// So whoever walks pushes, and players that end up inside each other drift
// apart instead of being snapped apart. While they touch, both move at half
// speed (0x45DCF2). The constant "push.step" turns this on; the boxes are the
// four size boxes.
//
// Slow motion (game 0x46AADE and 0x416450). A hit makes the whole match run at
// half speed for a number of ticks that grows with the damage. The game does it
// by holding every other tick, while still reading the joysticks every tick;
// that is what leaves time to follow a hit with another move. The map
// "_iksys_hitslow" of a player starts it.
//
// Hit point (game 0x472244). Sparks and blood start in the middle of where the
// attack box and the body box overlap, a quarter of the way towards the
// victim's axis (0x47327E). CNS cannot see the boxes, so the engine leaves the
// point in the victim's maps "_iksys_hitx" and "_iksys_hity" (forward and down
// from its axis), and the HitDef's id, which samgen uses for the kind of spark,
// in "_iksys_hitspark".

const (
	pushStepConst = "push.step"
	hitSlowMap    = "_iksys_hitslow"
	hitSparkMap   = "_iksys_hitspark"
	hitXMap       = "_iksys_hitx"
	hitYMap       = "_iksys_hity"
)

func (c *Char) pushStep() float32 {
	if !c.isPlayerType() {
		return 0
	}
	return c.gi().constants[pushStepConst]
}

// pushOut is how far the opponent at ox moves so that its box (left edge ol,
// right edge or) leaves the box of the player at sx, at most step.
func pushOut(sx, sl, sr, ox, ol, or, step float32) float32 {
	var overlap float32
	if sl <= ol {
		overlap = sr - ol
	} else {
		overlap = or - sl
	}
	if overlap <= 0 {
		return 0
	}
	if sx < ox {
		return Min(overlap, step)
	}
	return -Min(overlap, step)
}

func (c *Char) sizeBoxOnStage() (box [4]float32, ok bool) {
	b := c.getAnySizeBox()
	if b == nil {
		return box, false
	}
	l, r := b[0]*c.localscl, b[2]*c.localscl
	if c.facing < 0 {
		l, r = -r, -l
	}
	x, y := c.pos[0]*c.localscl, c.pos[1]*c.localscl
	return [4]float32{l + x, b[1]*c.localscl + y, r + x, b[3]*c.localscl + y}, true
}

// stepPush is one player's turn to push. It reports whether the player uses
// this rule, so the stock one is skipped.
func (cl *CharList) stepPush(c *Char) bool {
	step := c.pushStep()
	if step <= 0 {
		return false
	}
	if sys.pausetime > 0 || sys.supertime > 0 || c.hitPause() {
		return true
	}
	c.touching = false
	solid := func(p *Char) bool {
		return p.csf(CSF_playerpush) && !p.scf(SCF_standby) && !p.scf(SCF_disabled) && p.ss.stateType != ST_L
	}
	if !solid(c) {
		return true
	}
	for _, o := range cl.runOrder {
		if o.teamside == c.teamside || o.pushStep() <= 0 || !solid(o) {
			continue
		}
		cb, ok1 := c.sizeBoxOnStage()
		ob, ok2 := o.sizeBoxOnStage()
		if !ok1 || !ok2 || Min(cb[3], ob[3]) <= Max(cb[1], ob[1]) {
			continue
		}
		move := pushOut(c.pos[0]*c.localscl, cb[0], cb[2], o.pos[0]*o.localscl, ob[0], ob[2], step)
		if move == 0 {
			continue
		}
		c.touching, o.touching = true, true
		c.pushed, o.pushed = true, true
		want := o.pos[0] + move/o.localscl
		o.setPosX(want, true)
		o.xScreenBound()
		// Against the edge the opponent cannot give way: the player does.
		if left := (want - o.pos[0]) * o.localscl; left != 0 {
			o.setPosX(o.pos[0], true)
			c.setPosX(c.pos[0]-left/c.localscl, true)
			c.xScreenBound()
			c.setPosX(c.pos[0], true)
		}
	}
	return true
}

// hitSlowTick counts the slow motion down by one tick and says whether the
// match stands still during it.
func hitSlowTick(left int32) (int32, bool) {
	if left <= 0 {
		return 0, false
	}
	return left - 1, left&1 != 0
}

// stepHitSlow runs once per tick, after the pause timers.
func (s *System) stepHitSlow() {
	idle := true
	for _, p := range s.chars {
		if len(p) == 0 {
			continue
		}
		c := p[0]
		if v := c.mapArray[hitSlowMap]; v > 0 {
			c.mapArray[hitSlowMap] = 0
			// A hit during the slow motion does not lengthen it.
			if s.hitslow == 0 {
				s.hitslow = int32(v)
			}
		}
		if c.ss.moveType != MT_I {
			idle = false
		}
	}
	// It ends early once nobody attacks or reels, and gives way to the KO's own.
	if idle || s.getSlowtime() > 0 || s.roundState() != 2 {
		s.hitslow = 0
	}
	var hold bool
	s.hitslow, hold = hitSlowTick(s.hitslow)
	if hold && s.supertime <= 0 && s.pausetime <= 0 {
		s.pausetime = 1
		s.pausebg = true
		s.pauseendcmdbuftime = 1 // a command finished meanwhile still counts
	}
}

// boxAt is a collision box on the stage.
func boxAt(b [4]float32, scl, pos [2]float32, facing float32) [4]float32 {
	l, r := b[0]*scl[0], b[2]*scl[0]
	if facing < 0 {
		l, r = -r, -l
	}
	return [4]float32{l + pos[0], b[1]*scl[1] + pos[1], r + pos[0], b[3]*scl[1] + pos[1]}
}

// overlapCentre is the middle of the first pair that overlaps, in the order
// the game looks: every body box for each attack box.
func overlapCentre(attack, body [][4]float32) (x, y float32, ok bool) {
	for _, a := range attack {
		for _, b := range body {
			l, r := Max(a[0], b[0]), Min(a[2], b[2])
			t, u := Max(a[1], b[1]), Min(a[3], b[3])
			if l < r && t < u {
				return (l + r) / 2, (t + u) / 2, true
			}
		}
	}
	return 0, 0, false
}

// markHit tells a victim where it was hit by c, or by c's projectile p.
func (c *Char) markHit(getter *Char, p *Projectile, id int32) {
	if c.gi().constants[pushStepConst] <= 0 || getter.pushStep() <= 0 || id <= 0 {
		return
	}
	var attack, body [][4]float32
	if p != nil {
		if p.anim == nil || p.anim.CurrentFrame() == nil {
			return
		}
		scl := [2]float32{p.clsnScale[0] * p.localscl * p.zScale, p.clsnScale[1] * p.localscl * p.zScale}
		for _, b := range p.anim.CurrentFrame().Clsn1 {
			attack = append(attack, boxAt(b, scl, [2]float32{p.pos[0] * p.localscl, p.pos[1] * p.localscl}, p.facing))
		}
	} else {
		attack = c.boxesOnStage(1)
	}
	body = getter.boxesOnStage(2)
	x, y, ok := overlapCentre(attack, body)
	if !ok {
		return
	}
	if getter.mapArray == nil {
		getter.mapArray = make(map[string]float32)
	}
	getter.mapArray[hitXMap] = (x/getter.localscl - getter.pos[0]) * getter.facing * 3 / 4
	getter.mapArray[hitYMap] = y/getter.localscl - getter.pos[1]
	getter.mapArray[hitSparkMap] = float32(id)
}

func (c *Char) boxesOnStage(group int32) (out [][4]float32) {
	pos := [2]float32{(c.pos[0] + c.offsetX()) * c.localscl, (c.pos[1] + c.offsetY()) * c.localscl}
	for _, b := range c.getClsn(group) {
		out = append(out, boxAt(b, c.clsnScale, pos, c.facing))
	}
	return out
}
