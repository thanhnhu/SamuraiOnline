package main

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Every game animation is written as Ikemen action rawBase + slot, exactly as
// the script has it. Roles (stand, walk, guard...) are copies placed at the
// action numbers Ikemen's common states expect.
const rawBase = 1000

type airFrame struct {
	group, number int
	offX, offY    int // the frame's move command: where the sprite is drawn
	time          int // -1 holds forever
	flip          bool
	body, attack  []Box
	src           int // frame of the game's script
}

type airAction struct {
	no     int
	name   string
	frames []airFrame
	loop   bool // the script loops; otherwise the last frame holds
}

type Built struct {
	Sprites  []SffSprite
	Actions  []airAction
	Palettes []color.Palette // one per colour set when the sprites are indexed
	raw      map[int]airAction
	sounds   map[int]bool                 // codes the character's .snd holds
	roles    map[int]int                  // Ikemen role action -> game slot
	extra    []string                     // further [Files] lines (sound = ...)
	common   map[commonPicture][]airFrame // class 0x13 art drawn so far (sparks.go)
	effects  map[int]string               // what a state shows besides the fighter (effects.go)
	paths    map[string]int               // actions of effects.go by content
}

// BuildCharacter composes every frame, dedupes identical piece sets into one
// sprite, and turns each script into an action.
//
// With colour sets (palette RAM images, one per set) the sprites are indexed
// and every set becomes a selectable palette; with none, ram colours RGBA
// sprites directly.
func BuildCharacter(ch *Character, ram []color.RGBA, colourSets ...[]color.RGBA) (*Built, error) {
	b := &Built{raw: map[int]airAction{}}
	var ix *Indexer
	if len(colourSets) > 0 {
		ix = NewIndexer(colourSets[0])
		defer func() {
			for _, set := range colourSets {
				b.Palettes = append(b.Palettes, ix.Palette(set))
			}
			for _, s := range b.Sprites {
				if p, ok := s.Img.(*image.Paletted); ok {
					p.Palette = b.Palettes[0]
				}
			}
		}()
	}
	spriteFor := map[string][2]int{}
	next := 0
	for _, a := range ch.Ply.Anims {
		act := airAction{no: rawBase + a.No, name: fmt.Sprintf("game animation %d", a.No)}
		var body []Box
		for src, f := range a.Frames {
			if len(f.Sprites) == 1 && f.Sprites[0] == 0 {
				continue // placeholder slot: no art
			}
			key := fmt.Sprint(f.Sprites, f.Flags&0x7000)
			gn, ok := spriteFor[key]
			if !ok {
				var spr SffSprite
				if ix != nil {
					c, err := ComposeRAM(f, ch.Tables, ch.Game1, ch.Sprites)
					if err != nil {
						return nil, err
					}
					if len(c.Missing) == len(f.Sprites) {
						continue
					}
					spr = SffSprite{AxisX: int16(c.AxisX), AxisY: int16(c.AxisY), Img: ix.ToIndexed(c, nil)}
				} else {
					c, err := Compose(f, ch.Tables, ch.Game1, ch.Sprites, ram)
					if err != nil {
						return nil, err
					}
					if len(c.Missing) == len(f.Sprites) {
						continue
					}
					spr = SffSprite{AxisX: int16(c.AxisX), AxisY: int16(c.AxisY), Img: c.Img}
				}
				gn = [2]int{0, next}
				next++
				spriteFor[key] = gn
				spr.Number = uint16(gn[1])
				b.Sprites = append(b.Sprites, spr)
			}
			// The body list persists until a frame replaces it; the attack
			// list is cleared on every tick (FUN_0041ffc4 writes 0xFFFF to
			// +0x26 before running the frame's commands).
			var attack []Box
			var newBody []Box
			for _, bx := range f.Boxes {
				if bx.Attack {
					if bx.Hits() {
						attack = append(attack, bx)
					}
				} else {
					newBody = append(newBody, bx)
				}
			}
			if newBody != nil {
				body = newBody
			}
			// The move command (opcode 0x20) shifts the sprite while the
			// frame shows; it does not move the character (0x420820 adds
			// it to the drawn position +0x5C only, see animTick).
			act.frames = append(act.frames, airFrame{group: gn[0], number: gn[1],
				offX: f.DX, offY: f.DY, time: f.Time + 1, body: body, attack: attack, src: src})
		}
		if n := len(a.Frames); n > 0 && a.Frames[n-1].Loop {
			act.loop = true
		}
		if len(act.frames) > 0 {
			b.raw[a.No] = act
			b.Actions = append(b.Actions, act)
		}
	}
	if len(b.Sprites) > 0 {
		// Portraits: 9000,0 the face from the select screen (for the two
		// bosses, who have none, a square from the top of the standing
		// pose), 9000,1 the whole first frame of animation 0.
		s := b.Sprites[0]
		if st, ok := b.raw[0]; ok && len(st.frames) > 0 {
			for _, sp := range b.Sprites {
				if int(sp.Group) == st.frames[0].group && int(sp.Number) == st.frames[0].number {
					s = sp
					break
				}
			}
		}
		face := SelectFace(ch)
		if face == nil {
			face = headCrop(s.Img)
		}
		b.Sprites = append(b.Sprites,
			SffSprite{Group: 9000, Number: 0, Img: face},
			SffSprite{Group: 9000, Number: 1, Img: s.Img})
	}
	return b, nil
}

// headCrop is the top square of a standing sprite, a little inset from the
// sides when the sprite is wider than it is tall.
func headCrop(img image.Image) image.Image {
	r := img.Bounds()
	side := min(r.Dx(), r.Dy()*3/5)
	x0 := r.Min.X + (r.Dx()-side)/2
	sq := image.Rect(x0, r.Min.Y, x0+side, r.Min.Y+side)
	if si, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return si.SubImage(sq)
	}
	return img
}

// mustTerminate lists the actions whose common state waits on AnimTime
// before moving on; holding their last frame would trap the character there.
var mustTerminate = map[int]bool{
	10: true, 12: true, 40: true, 47: true, 52: true, 105: true, 110: true,
	120: true, 121: true, 122: true, 140: true, 141: true, 142: true,
	5005: true, 5015: true, 5025: true, 5030: true, 5035: true, 5040: true,
	5100: true, 5120: true, 5200: true,
}

// AddRoles copies scripts to Ikemen's action numbers. A role whose slot has
// no art falls back to standing, so no common state is left without an
// animation - a state waiting on AnimTime with no animation never ends.
func (b *Built) AddRoles(roles []Role) {
	stand, hasStand := b.raw[0]
	b.roles = map[int]int{}
	for _, r := range roles {
		src, ok := b.raw[r.Anim]
		if !ok {
			if !hasStand {
				continue
			}
			src = stand
		} else {
			b.roles[r.Action] = r.Anim
		}
		act := airAction{no: r.Action, name: r.Name + fmt.Sprintf(" (game animation %d)", r.Anim),
			frames: append([]airFrame(nil), src.frames...), loop: src.loop}
		if r.Transition {
			f := act.frames[0]
			f.time = 4
			act.frames = []airFrame{f}
			act.loop = false
		} else if !act.loop && !mustTerminate[r.Action] {
			act.frames[len(act.frames)-1].time = -1
		}
		b.Actions = append(b.Actions, act)
	}
}

func (b *Built) WriteAir(name string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "; %s - generated by SamuraiTools/samgen from the user's own game data.\n", name)
	sb.WriteString("; Not for redistribution. Regenerate rather than edit.\n\n")
	for _, a := range b.Actions {
		fmt.Fprintf(&sb, "; %s\n[Begin Action %d]\n", a.name, a.no)
		for i, f := range a.frames {
			writeClsn(&sb, "Clsn2", f.body)
			writeClsn(&sb, "Clsn1", f.attack)
			if a.loop && i == 0 {
				// Ikemen loops every action by default; nothing to mark.
			}
			flip := ""
			if f.flip {
				flip = ", H"
			}
			fmt.Fprintf(&sb, "%d,%d, %d,%d, %d%s\n", f.group, f.number, f.offX, f.offY, f.time, flip)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func writeClsn(sb *strings.Builder, kind string, boxes []Box) {
	if len(boxes) == 0 {
		return
	}
	fmt.Fprintf(sb, "%s: %d\n", kind, len(boxes))
	for i, bx := range boxes {
		x1, y1, x2, y2 := bx.Rect()
		fmt.Fprintf(sb, " %s[%d] = %d, %d, %d, %d\n", kind, i, x1, y1, x2, y2)
	}
}

// defExtra holds further [Files] lines for the next WriteDef.
var defExtra string

func WriteDef(name, base string, pals ...string) string {
	def := fmt.Sprintf(`; %s - generated by SamuraiTools/samgen from the user's own game data.
[Info]
name = "%s"
displayname = "%s"
versiondate = 01,01,2026
mugenversion = 1.1
author = "converted from Samurai Shodown II (PC) data by samgen"
localcoord = 320, 240

[Files]
cmd = %s.cmd
cns = %s.cns
; st must name the state file: Ikemen never compiles states listed only as cns.
st = %s.cns
sprite = %s.sff
anim = %s.air
stcommon = common1.cns
%s
[Arcade]
intro.storyboard =
ending.storyboard =
`, name, name, name, base, base, base, base, base, defExtra)
	if len(pals) == 0 {
		return def
	}
	// Colour sets: the game's first set on A/x, its second on B/y, and the
	// remaining buttons cycling through the same two.
	var files strings.Builder
	for i, p := range pals {
		fmt.Fprintf(&files, "pal%d = %s\n", i+1, p)
	}
	def = strings.Replace(def, "stcommon = common1.cns\n", "stcommon = common1.cns\n"+files.String(), 1)
	var keys strings.Builder
	keys.WriteString("\n[Palette Keymap]\n")
	for i, k := range []string{"x", "y", "z", "a", "b", "c"} {
		fmt.Fprintf(&keys, "%s = %d\n", k, i%len(pals)+1)
	}
	return def + keys.String()
}

func (b *Built) WriteCns(normals []Normal, ch *Character) string {
	var sb strings.Builder
	// Walk and jump speeds come from the character's velocity table
	// (velocity.go); the fallbacks are the old estimates.
	vel := Velocities{WalkFwd: 2.4, WalkBack: -2.2, JumpFwdX: 2.5, JumpBackX: -2.55, JumpY: -10.5, Gravity: 0.5}
	if v, ok := CharacterVelocities(ch); ok {
		vel = v
	}
	f := func(x float64) string { return strconv.FormatFloat(x, 'g', 5, 64) }
	bodies, constants := WriteBodies(ch)
	sb.WriteString(strings.NewReplacer(
		"{bodies}", bodies, "{constants}", constants,
		"{walk.fwd}", f(vel.WalkFwd), "{walk.back}", f(vel.WalkBack),
		"{jump.y}", f(vel.JumpY), "{gravity}", f(vel.Gravity), "{jump.fwd}", f(vel.JumpFwdX), "{jump.back}", f(vel.JumpBackX),
	).Replace(`; Generated by SamuraiTools/samgen. Regenerate rather than edit.
;
; Frame data, boxes, in-move movement and damage come from the game's own
; animation scripts. Gravity, walk and jump speeds are the character's own
; velocity table (8.8 fixed point, per tick). Hitstun and pushback are
; still estimates.

[Data]
life = 1000
power = 3000
attack = 100
defence = 100
fall.defence_up = 0
liedown.time = 60
airjuggle = 15
sparkno = 2
guard.sparkno = 40
KO.echo = 0
volume = 0
IntPersistIndex = 60
FloatPersistIndex = 40

[Size]
xscale = 1
yscale = 1
ground.back = 15
ground.front = 16
air.back = 12
air.front = 12
height = 80
attack.dist = 160
proj.attack.dist = 90
proj.doscale = 0
head.pos = -5, -90
mid.pos = -5, -60
shadowoffset = 0
draw.offset = 0, 0
{bodies}
{constants}[Velocity]
walk.fwd = {walk.fwd}
walk.back = {walk.back}
run.fwd = 4.6, 0
run.back = -4.5, -3.8
jump.neu = 0, {jump.y}
jump.back = {jump.back}
jump.fwd = {jump.fwd}
runjump.back = -2.55, -8.1
runjump.fwd = 4, -8.1
airjump.neu = 0, -8.1
airjump.back = -2.55
airjump.fwd = 2.5

[Movement]
airjump.num = 0
airjump.height = 35
yaccel = {gravity}
stand.friction = .85
crouch.friction = .82

`))
	for _, n := range normals {
		if _, ok := b.raw[n.Near]; !ok {
			continue
		}
		if n.Marker != nil {
			b.writeMarkerDash(&sb, ch, n)
			continue
		}
		slots := []int{n.Near}
		if _, ok := b.raw[n.Far]; ok && n.Far != 0 && len(n.Chain) == 0 {
			slots = append(slots, n.Far)
		}
		var chain []int
		for _, s := range n.Chain {
			if _, ok := b.raw[s]; ok {
				chain = append(chain, s)
			}
		}
		returnState := map[string]string{"S": "0", "C": "11", "A": "50"}[n.Stance]
		physics := map[string]string{"S": "S", "C": "C", "A": "N"}[n.Stance]
		if len(n.Path) > 0 {
			physics = "N" // the path moves it
		}
		fmt.Fprintf(&sb, `; %s (game animations %v)
[Statedef %d]
type = %s
movetype = A
physics = %s
`,
			n.Name, append(append([]int{}, slots...), n.Chain...), n.State, n.Stance, physics)
		fmt.Fprintf(&sb, `juggle = 1
ctrl = 0
anim = %d
sprpriority = 2
`, rawBase+n.Near)
		if n.Stance != "A" {
			sb.WriteString(`velset = 0, 0
`)
		}
		sb.WriteString(`
`)
		if len(slots) == 2 {
			fmt.Fprintf(&sb, `[State %d, Far]
type = ChangeAnim
trigger1 = Time = 0 && P2Dist X >= %d
value = %d

`,
				n.State, farDist(n), rawBase+n.Far)
		}
		writeExposure(&sb, ch, n)
		if n.ActionID > 0 && bodiless(ch, 1, n.ActionID) {
			writeBodiless(&sb, n.State)
		}
		// A traced special follows the game's run tick by tick: animation
		// changes and movement (anim commands, velocities, gravity).
		traced := len(n.Path) > 0
		if _, ok := b.raw[n.Disarmed]; ok && n.Disarmed > 0 {
			// Bare-handed, the game takes the disarmed row of the descriptors.
			fmt.Fprintf(&sb, "[State %d, Bare]\ntype = ChangeAnim\ntrigger1 = Time = 0 && var(%d) = 1\nvalue = %d\n\n", n.State, varDisarmed, rawBase+n.Disarmed)
			slots = append(slots, n.Disarmed)
		}
		if n.Internal && n.StartElem > 1 {
			// Entered mid-animation: carry on from the frame the game was on.
			fmt.Fprintf(&sb, "[State %d, Resume]\ntype = ChangeAnim\ntrigger1 = Time = 0\nvalue = %d\nelem = %d\n\n", n.State, rawBase+n.Near, n.StartElem)
		}
		if traced {
			path := n.Path
			if ok, left := teleportMove(ch, n.ActionID); ok && n.ActionID > 0 {
				var at int
				if path, at = teleportPath(path); at >= 0 {
					b.writeTeleport(&sb, n, at, left)
				}
			}
			writePath(&sb, n.State, path)
		}
		sb.WriteString(b.effects[n.State])
		for _, s := range n.Sounds {
			if b.sounds[s.Code] {
				g, k := sndKey(s.Code)
				fmt.Fprintf(&sb, "[State %d, Sound]\ntype = PlaySnd\ntrigger1 = Time = %d\nvalue = %d, %d\n\n", n.State, s.Tick, g, k)
			}
		}
		if n.OnHit != nil && n.OnHit.Grab > 0 {
			if n.OnHit.State > 0 {
				b.writeGrab(&sb, n)
			} else {
				b.writeGrabBranch(&sb, n, n.OnHit.Release, throwDamage(ch))
			}
		}
		if n.OnHit != nil && n.OnHit.State > 0 {
			// The game's run changes once the move hits.
			fmt.Fprintf(&sb, "[State %d, Hit]\ntype = ChangeState\ntrigger1 = MoveHit && Time >= %d\nvalue = %d\n\n", n.State, max(n.OnHit.Tick-1, 0), n.OnHit.State)
		}
		// Otherwise its script's animations play one after another.
		prev := n.Near
		for _, s := range chain {
			if traced {
				break
			}
			fmt.Fprintf(&sb, `[State %d, Next]
type = ChangeAnim
trigger1 = Anim = %d && AnimTime = 0
value = %d

`, n.State, rawBase+prev, rawBase+s)
			prev = s
		}
		slots = append(slots, chain...)
		if n.Projectile != nil {
			if tele, _ := teleportMove(ch, n.ActionID); !tele && n.ActionID > 0 {
				if _, ok := n.Projectile.Spec(ch); !ok {
					// Nothing of it can hit: shown as an effect only.
					writeEffect(&sb, b, n, slots)
				}
			}
			if ps, ok := n.Projectile.Spec(ch); ok {
				if _, built := b.raw[ps.Anim]; built {
					writeProjectile(&sb, n, ps, slots, ch, b.hitSound(n))
				}
			}
		}
		if n.Rage {
			// A rage special ends the rage (+0xB8 = 1).
			fmt.Fprintf(&sb, `[State %d, Rage]
type = VarSet
trigger1 = Time = 0
var(%d) = 1

`, n.State, varRage)
		}
		if n.Stance == "A" && !traced {
			fmt.Fprintf(&sb, `[State %d, Gravity]
type = VelAdd
trigger1 = 1
y = %s

`, n.State, f(vel.Gravity))
		}
		if !traced {
			writeOwnMotion(&sb, ch, n, slots)
		}
		for _, slot := range slots {
			b.writeHitDef(&sb, ch, n, n.State, slot)
		}
		if n.Stance == "A" {
			fmt.Fprintf(&sb, `[State %d, Land]
type = ChangeState
trigger1 = %s && Pos Y >= 0
value = 52
ctrl = 0

`, n.State, map[bool]string{false: "Vel Y > 0", true: "Time > 0"}[traced])
		}
		endAnim := ""
		if len(chain) > 0 {
			endAnim = fmt.Sprintf(" && Anim = %d", rawBase+chain[len(chain)-1])
		}
		if traced {
			// The run ends where the game ends it, whatever is showing.
			fmt.Fprintf(&sb, "[State %d, Done]\ntype = ChangeState\ntrigger1 = Time >= %d\nvalue = %s\nctrl = 1\n\n", n.State, len(n.Path), returnState)
		} else {
			fmt.Fprintf(&sb, `[State %d, End]
type = ChangeState
trigger1 = AnimTime = 0%s
value = %s
ctrl = 1

`, n.State, endAnim, returnState)
		}
	}
	return sb.String()
}

// writeHitDef writes the HitDef of animation slot (where it has attack
// boxes) for move n into state.
func (b *Built) writeHitDef(sb *strings.Builder, ch *Character, n Normal, state, slot int) {
	act := b.raw[slot]
	guard := map[string]string{"S": "MA", "C": "L", "A": "HA"}[n.Stance]
	last := ""
	for i, f := range act.frames {
		// A later frame only matters when it hits differently, and only
		// while the move has not hit yet.
		hits := frameHits(ch.Exe, f.attack)
		if len(hits) == 0 || fmt.Sprint(hits) == last {
			continue
		}
		fresh := ""
		if last != "" {
			fresh = " && !MoveContact"
		}
		last = fmt.Sprint(hits)
		for _, h := range hits {
			hr, p2 := attackReaction(ch, n, h.Damage, h.BoxHi)
			fmt.Fprintf(sb, `[State %d, HitDef %d]
type = HitDef
trigger1 = Anim = %d && AnimElem = %d%s%s
id = %d
attr = %s, NA
damage = %d, %s
animtype = %s
guardflag = %s
hitflag = MAF
pausetime = %s, %s
sparkno = -1
guard.sparkno = -1
hitsound = %s
guardsound = 6, 0
ground.type = %s
ground.slidetime = %d
ground.hittime = %d
ground.velocity = %g
air.velocity = -2.5, -3.5
%s
`, state, slot, rawBase+slot, i+1, fresh, h.When, h.BoxHi&0x1f, n.Stance, h.Damage, guardDamage(ch.Exe, h.BoxHi), hr.Type, guard, hr.pauseExpr(), hr.pauseExpr(), b.hitSound(n), hr.Height,
				hr.SlideTime, hr.HitTime, -hr.Velocity, p2)
		}
	}
}

func animType(damage int) string {
	switch {
	case damage >= 148:
		return "Heavy"
	case damage >= 85:
		return "Medium"
	}
	return "Light"
}

// afterSpecials is inserted between the specials and the normals (throws).
func WriteCmd(normals []Normal, afterSpecials, cancel string) string {
	var sb strings.Builder
	sb.WriteString(`; Generated by SamuraiTools/samgen.
;
;   x  Quick Slash  A      a  Quick Kick  C
;   y  Power Slash  B      b  Power Kick  D
;   z  Strong Slash A+B    c  Strong Kick C+D

[Remap]
[Defaults]
command.time = 15
command.buffer.time = 1

[Command]
name = "x"
command = x
[Command]
name = "y"
command = y
[Command]
name = "z"
command = z
[Command]
name = "a"
command = a
[Command]
name = "b"
command = b
[Command]
name = "c"
command = c
[Command]
name = "x+y"
command = x+y
time = 1
[Command]
name = "a+b"
command = a+b
time = 1
[Command]
name = "recovery"
command = x+y
time = 1
[Command]
name = "recovery"
command = a+b
time = 1
[Command]
name = "holdfwd"
command = /$F
time = 1
[Command]
name = "holdback"
command = /$B
time = 1
[Command]
name = "holdup"
command = /$U
time = 1
[Command]
name = "holddown"
command = /$D
time = 1
[Command]
name = "FF"
command = F, F
time = 10
[Command]
name = "BB"
command = B, B
time = 10

`)
	// Specials declare their own commands, then are tested before every
	// normal, so the button that ends a motion does not start a normal.
	for _, n := range normals {
		for _, c := range n.Commands {
			// The strong attacks have their own buttons (z, c) as well as
			// the A+B and C+D chords; a motion ending in a chord takes
			// either.
			forms := chordForms(c.Cmd)
			for _, cmd := range forms {
				if r := releaseForm(cmd); r != "" {
					forms = append(forms, r)
				}
			}
			for _, cmd := range forms {
				fmt.Fprintf(&sb, `[Command]
name = "sp%d"
command = %s
time = %d

`, n.State, cmd, c.Time)
			}
		}
	}
	sb.WriteString(`[Statedef -1]

`)
	// Strong attacks next: their two-button chords also contain a light
	// button, which would otherwise win.
	rank := func(n Normal) int {
		switch {
		case strings.HasPrefix(n.Button, "special:"):
			return 0
		case n.Button == "z" || n.Button == "c":
			return 1
		}
		return 2
	}
	ordered := append([]Normal(nil), normals...)
	sort.SliceStable(ordered, func(i, j int) bool { return rank(ordered[i]) < rank(ordered[j]) })
	inserted := false
	for _, n := range ordered {
		if n.Internal {
			continue
		}
		if !inserted && rank(n) > 0 {
			sb.WriteString(afterSpecials)
			inserted = true
		}
		// Standing or crouching goes by the direction held when the button
		// is pressed, as in the game, not by the posture: down and a button
		// together give the crouching attack from a stand.
		cond := map[string]string{
			"S": "statetype = S && ctrl && command != \"holddown\"",
			"C": "statetype != A && ctrl && command = \"holddown\"",
			"A": "statetype = A && ctrl",
		}[n.Stance]
		cmd := fmt.Sprintf("command = \"%s\"", n.Button)
		if strings.HasPrefix(n.Button, "special:") {
			cmd = fmt.Sprintf("command = \"sp%d\"", n.State)
			if n.Stance != "A" {
				cond = "statetype != A && ctrl"
			}
			if cancel != "" {
				cond = strings.Replace(cond, "ctrl", "(ctrl || "+cancel+")", 1)
			}
			if n.Rage {
				cond += fmt.Sprintf(" && var(%d) > 0", varRage) // only while raging
			}
			if n.CloseDist > 0 {
				cond += fmt.Sprintf(" && P2Dist X <= %d", n.CloseDist)
			}
			if n.ArmedOnly {
				cond += fmt.Sprintf(" && var(%d) = 0", varDisarmed)
			}
		}
		switch n.Button {
		case "z":
			cmd = "(command = \"z\" || command = \"x+y\")"
		case "c":
			cmd = "(command = \"c\" || command = \"a+b\")"
		}
		fmt.Fprintf(&sb, "[State -1, %s]\ntype = ChangeState\nvalue = %d\ntrigger1 = %s && %s\n\n", n.Name, n.State, cond, cmd)
	}
	if !inserted {
		sb.WriteString(afterSpecials)
	}
	return sb.String()
}

// WriteCharacter writes the five Ikemen files into dir.
func WriteCharacter(dir, name, base string, b *Built, ch *Character, normals []Normal) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var pals []string
	for i, p := range b.Palettes {
		f := fmt.Sprintf("%s_%d.act", base, i+1)
		if err := WriteACT(filepath.Join(dir, f), p); err != nil {
			return err
		}
		pals = append(pals, f)
	}
	// Sounds first: the states only play what the .snd holds.
	snd := b.collectSounds(ch, normals)
	sndFile := ""
	if len(snd) > 0 {
		sndFile = base + ".snd"
		if err := WriteSnd(filepath.Join(dir, sndFile), snd); err != nil {
			return err
		}
	}
	sprs, err := sparkSprites(ch.Game)
	if err != nil {
		return err
	}
	sparks, err := b.AddSparks(ch, sprs)
	if err != nil {
		return err
	}
	if err := b.AddEffects(ch, normals, sprs); err != nil {
		return err
	}
	if err := WriteSff(filepath.Join(dir, base+".sff"), b.Sprites, b.Palettes); err != nil {
		return err
	}
	disarmCns, disarmCmd := b.WriteDisarm(ch)
	dashCns, dashCmd := b.WriteDash(ch)
	cns := b.WriteCns(normals, ch)
	for _, n := range normals {
		if n.OnHit != nil && n.OnHit.Grab > 0 {
			cns += grabVictimStates()
			break
		}
	}
	cns += dashCns + b.WriteThrows(ch) + b.WriteReactions(ch) + b.WriteRoundEnd(ch) + disarmCns + "[Statedef -2]\n\n" + sparks + b.effects[-2] + b.WriteVoices(ch) + b.WriteRage(ch) + WriteDefence(ch.Exe) + writeAirHit()
	defExtra = ""
	if sndFile != "" {
		defExtra = "sound = " + sndFile + "\n"
	}
	files := map[string]string{
		".def": WriteDef(name, base, pals...),
		".air": b.WriteAir(name),
		".cns": cns,
		".cmd": withAI(WriteCmd(normals, disarmCmd+WriteThrowCmd(ch, CharacterThrows(ch))+dashCmd, b.cancelWindow(ch, normals)), b.WriteAI(ch, normals, disarmCmd != "")),
	}
	for ext, content := range files {
		if err := os.WriteFile(filepath.Join(dir, base+ext), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// writeProjectile emits the Projectile controller for a special: fired on
// the frame the game spawns it (plus the ticks before it can hit), from the
// owner animation of the spawning step when the state shows that animation.
func writeProjectile(sb *strings.Builder, n Normal, ps ProjSpec, slots []int, ch *Character, hitSnd string) {
	hr, p2 := attackReaction(ch, n, ps.Damage, ps.BoxHi)
	p2 = hr.standing(p2) // who it meets is not known when it is fired
	remAnim := ""
	if ps.RemAnim > 0 && ps.RemAnim < len(ch.Ply.Anims) && len(ch.Ply.Anims[ps.RemAnim].Frames) > 0 {
		remAnim = fmt.Sprintf("projremanim = %d\nprojhitanim = %d\n", rawBase+ps.RemAnim, rawBase+ps.RemAnim)
	}
	p := n.Projectile
	trigger := fmt.Sprintf("Time = %d", ps.Delay)
	for _, s := range slots {
		if s == p.OwnerAnim {
			elem := max(p.Frame, 0) + 1
			trigger = fmt.Sprintf("Anim = %d && AnimElemTime(%d) = %d", rawBase+s, elem, ps.Delay)
			break
		}
	}
	fmt.Fprintf(sb, `[State %d, Projectile]
type = Projectile
trigger1 = %s
projid = %d
projanim = %d
offset = %d, %d
velocity = %g, %g
accel = %g, %g
projremovetime = %d
%sprojhits = 1
projpriority = 1
id = %d
attr = S, SP
damage = %d, %s
animtype = %s
guardflag = MA
hitflag = MAF
pausetime = 0, %d
sparkno = -1
guard.sparkno = -1
hitsound = %s
guardsound = 6, 0
ground.type = %s
ground.slidetime = %d
ground.hittime = %d
ground.velocity = %g
air.velocity = -2.5, -3.5
%s
`, n.State, trigger, n.State, rawBase+ps.Anim, ps.OffX, ps.OffY, ps.VX, ps.VY, ps.AX, ps.AY,
		ps.Life, remAnim, ps.BoxHi&0x1f, ps.Damage, guardDamage(ch.Exe, ps.BoxHi), hr.Type, hr.Pause, hitSnd, hr.Height, hr.SlideTime, hr.HitTime, -hr.Velocity, p2)
}

// writePath emits a traced move: ChangeAnim where the animation changes and
// PosAdd for each tick that moves. Time 0 is the first traced tick.
func writePath(sb *strings.Builder, state int, path []PathTick) {
	for t, p := range path {
		if t > 0 && p.Anim != path[t-1].Anim {
			fmt.Fprintf(sb, "[State %d, Anim]\ntype = ChangeAnim\ntrigger1 = Time = %d\nvalue = %d\n\n", state, t, rawBase+p.Anim)
		}
		if p.DX != 0 || p.DY != 0 {
			fmt.Fprintf(sb, "[State %d, Path]\ntype = PosAdd\ntrigger1 = Time = %d\nx = %d\ny = %d\n\n", state, t, p.DX, p.DY)
		}
	}
}

// attackReaction is what a hit by n does to a standing victim, from the
// game: a basic reaction's numbers, or - for a reaction of its own - the
// HitDef lines that send the victim into its state for it.
//
// The basic ones are poses of Ikemen's own get-hit states: 1-3 bend back, 4-6
// double over (light, medium, hard); others reuse one of those animations. A
// crouching victim takes the crouching pose of the same strength by itself. In
// the air the victim flies off instead (airReactions in reactions.go).
func attackReaction(ch *Character, n Normal, damage, boxHi int) (HitReaction, string) {
	if n.ActionID > 0 {
		if id := ReactionID(ch, byte(n.ActionID), boxHi); id > 0 {
			air := reactionOf(ch, byte(n.ActionID), boxHi, victimAir)
			if r, ok := HitReactionFor(ch, id); ok {
				r.Height, r.Type = reactionPose(ch, id)
				r.setAir(ch, air)
				return r, ""
			}
			r := hitReaction(ch, 1)
			r.Pause = exeWord(ch.Exe, hitReactionVA+16*uint32(id))
			r.Height, r.Type = "High", "Hard"
			state := fmt.Sprint(reactionState + id)
			if isAirReaction(air) {
				r.setAir(ch, air)
				state = fmt.Sprintf("ifelse(P2StateType = A, -1, %d)", reactionState+id)
			}
			r.Own = reactionState + id
			return r, fmt.Sprintf("p2stateno = %s\np2getp1state = 0\n", state)
		}
	}
	r := hitReaction(ch, hitLevel(n, damage))
	r.Height, r.Type = n.Height, animType(damage)
	if r.Type == "Heavy" {
		r.Type = "Hard"
	}
	return r, ""
}

// hitReaction gives the game's reaction parameters, or the old estimates.
func hitReaction(ch *Character, level int) HitReaction {
	if r, ok := HitReactionFor(ch, level); ok {
		return r
	}
	return HitReaction{Pause: 10, Velocity: 4, SlideTime: 10, HitTime: 16}
}

// chordForms is a .cmd motion with each strong chord (x+y, a+b) written
// both as the chord and as the strong button alone.
func chordForms(cmd string) []string {
	out := []string{cmd}
	alt := strings.NewReplacer("x+y", "z", "a+b", "c").Replace(cmd)
	if alt != cmd {
		out = append(out, alt)
	}
	return out
}

// releaseForm is a motion finished by letting go of its button. The game's
// command reader looks at the buttons pressed or released this tick
// (0x4A1F52), so a button held from before counts when it comes up. The ">"
// keeps the press that already did the move from doing it twice. Empty when
// the last step is not just buttons.
func releaseForm(cmd string) string {
	i := strings.LastIndex(cmd, ", ")
	if i < 0 || strings.Trim(cmd[i+2:], "abcxyz+") != "" {
		return ""
	}
	return cmd[:i+2] + ">~" + strings.ReplaceAll(cmd[i+2:], "+", "+~")
}

// cancelFlag is the bit of a frame's flags (object +0x74) that lets the
// command reader start a special while the frame shows: 0x4A27FE tests
// +0x75 bit 3 for every special handler.
const cancelFlag = 0x0800

// cancelWindow is the trigger that is true while a normal shows a frame
// the game lets a special cancel, or "" if none does.
func (b *Built) cancelWindow(ch *Character, normals []Normal) string {
	seen := map[int]bool{}
	var parts []string
	for _, n := range normals {
		if strings.HasPrefix(n.Button, "special:") {
			continue
		}
		for _, a := range append([]int{n.Near, n.Far, n.Disarmed}, n.Chain...) {
			if a <= 0 || seen[a] || a >= len(ch.Ply.Anims) {
				continue
			}
			seen[a] = true
			if _, ok := b.raw[a]; !ok {
				continue
			}
			frames := ch.Ply.Anims[a].Frames
			var ranges []string
			for i := 0; i < len(frames); i++ {
				if frames[i].Flags&cancelFlag == 0 {
					continue
				}
				j := i
				for j+1 < len(frames) && frames[j+1].Flags&cancelFlag != 0 {
					j++
				}
				ranges = append(ranges, fmt.Sprintf("AnimElemNo(0) = [%d, %d]", i+1, j+1))
				i = j
			}
			if len(ranges) > 0 {
				parts = append(parts, fmt.Sprintf("(Anim = %d && (%s))", rawBase+a, strings.Join(ranges, " || ")))
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "(movetype = A && stateno < 1000 && (" + strings.Join(parts, " || ") + "))"
}

// writeEffect shows a spawned object that never carries an attack box
// (Nakoruru's hawk, decoys) as an Explod moving the way the game moved it.
func writeEffect(sb *strings.Builder, b *Built, n Normal, slots []int) {
	p := n.Projectile
	if len(p.Ticks) == 0 {
		return
	}
	t0 := p.Ticks[0]
	if _, ok := b.raw[t0.Anim]; !ok {
		return
	}
	trigger := "Time = 0"
	for _, s := range slots {
		if s == p.OwnerAnim {
			trigger = fmt.Sprintf("Anim = %d && AnimElemTime(%d) = 0", rawBase+s, max(p.Frame, 0)+1)
			break
		}
	}
	life := len(p.Ticks)
	fmt.Fprintf(sb, `[State %d, Effect]
type = Explod
trigger1 = %s
anim = %d
postype = p1
pos = %d, %d
vel = %g, %g
accel = %g, %g
removetime = %d
sprpriority = 3
ownpal = 1

`, n.State, trigger, rawBase+t0.Anim, t0.X, t0.Y, float64(t0.VX)/256, float64(t0.VY)/256,
		float64(t0.AccX)/256, float64(t0.AccY)/256, life)
}

// farDist is where the far version of n comes out (P2Dist X), the game's
// own distance when samgen measured it.
func farDist(n Normal) int {
	if n.FarDist > 0 {
		return n.FarDist
	}
	return 70
}
