package main

import (
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/arch/x86/x86asm"
)

// Special moves, read from the game's own tables.
//
// Input. Every tick the player object holds the joystick as a Neo Geo byte
// (+0xE9 held, +0xEB pressed, +0xED released; bit 0 up, 1 down, 2 back,
// 3 forward once mirrored for facing, 4-7 A B C D). The command reader at
// 0x4A1F52 matches it against a per-character table: the pointer for
// character n is at 0x4D5482 + 4n, and the table is up to 32 eight-byte
// entries ended by a zero pointer:
//
//	u32 steps   list of {u8 mask, u8 value, u16 frames}, ended by mask 0
//	u8  flags   bit 0: the first step is held for its frame count (charge)
//	u8  id      action id the move starts (0x778003, then +0xF7 or +0xE6)
//	u8  mode    0xFF any, otherwise must equal +0xF4 (0 armed, 1 disarmed)
//	u8  handler index into the handler table at 0x4A2354
//
// A step matches when (input & mask) == value, with input the held
// directions plus the buttons pressed or released this tick; each later step
// must come within its frame count of the one before. Later entries are
// processed after earlier ones and overwrite them, so they win.
//
// Action. An action id becomes a script through the descriptor table at
// 0x46C392: the pointer at 4*((n*2+mode)*8+kind) leads to 8-byte
// descriptors, one per id, whose low 24 bits point at the script. A script is
// a run of {u32 handler, u16 argument} steps run one per tick from +0xF9; an
// argument below 0x8000 is the animation to show (0x4000 set: low 10 bits),
// and handlers move on to the next step or end the action.

const (
	commandTableVA    = 0x4d5482
	actionDescVA      = 0x46c392
	commandInputBits  = 8
	maxCommandEntries = 32
)

type CommandStep struct {
	Mask, Value byte
	Frames      int
}

type GameCommand struct {
	Flags, ID, Mode, Handler byte
	Steps                    []CommandStep
}

// Handlers (by index) and what they start. Kind 1 is an attack or special
// (+0xF7), kind 0 a system action written straight into +0xE6.
var commandHandlers = map[byte]struct {
	kind  int
	air   bool
	rage  bool
	skip  bool
	label string
}{
	0x01: {kind: 1}, 0x02: {kind: 1, air: true}, 0x05: {kind: 1}, 0x06: {kind: 1},
	0x08: {kind: 1}, 0x09: {kind: 1}, 0x0a: {kind: 1}, 0x0b: {kind: 1}, 0x0c: {kind: 1},
	0x0d: {kind: 1, rage: true}, 0x0e: {kind: 1, rage: true}, 0x0f: {kind: 1, rage: true},
	0x07: {kind: 0, label: "taunt"},
	// 0x10 is a 300-tick stance (animation 82; afterwards forward guards for
	// 15 ticks, +0x113, which samgen does not model) and 0x11 is
	// a proximity check that starts no animation itself.
	0x10: {kind: 0, label: "stance"}, 0x11: {skip: true},
}

func (e *Exe) u32(va uint32) (uint32, bool) {
	b := e.Bytes(va, 4)
	if b == nil {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b), true
}

// ReadCommands returns a character's command table in game order.
func ReadCommands(e *Exe, ch int) []GameCommand {
	table, ok := e.u32(commandTableVA + 4*uint32(ch))
	if !ok || table == 0 {
		return nil
	}
	var out []GameCommand
	for i := uint32(0); i < maxCommandEntries; i++ {
		ent := e.Bytes(table+8*i, 8)
		if ent == nil {
			break
		}
		steps := binary.LittleEndian.Uint32(ent)
		if steps == 0 {
			break
		}
		c := GameCommand{Flags: ent[4], ID: ent[5], Mode: ent[6], Handler: ent[7]}
		for p := steps; len(c.Steps) < 16; p += 4 {
			s := e.Bytes(p, 4)
			if s == nil || s[0] == 0 {
				break
			}
			c.Steps = append(c.Steps, CommandStep{s[0], s[1], int(binary.LittleEndian.Uint16(s[2:]))})
		}
		out = append(out, c)
	}
	return out
}

// actionScript finds the script that action id starts for a character.
func actionScript(e *Exe, ch, disarmed, kind int, id byte) uint32 {
	base, ok := e.u32(actionDescVA + 4*uint32((ch*2+disarmed)*8+kind))
	if !ok || base == 0 {
		return 0
	}
	p, ok := e.u32(base + 8*uint32(id))
	if !ok {
		return 0
	}
	return p & 0xffffff
}

// Helpers that end the current action, directly or once its animation is
// over (0x48D252), on landing (0x48D2E8, 0x48D307) or at once (0x48D277).
var actionEnders = map[uint32]bool{0x48d252: true, 0x48d277: true, 0x48d2e8: true, 0x48d307: true}

// stepInfo is what a script step's handler does, as far as samgen cares.
type stepInfo struct {
	ends   bool // leaves the script on every path that does anything
	mayEnd bool // leaves it on some path
	anim   int  // animation the handler sets itself, or -1
}

// analyzeStep reads a step handler's straight-line code up to the first RET.
// It ends the script when it ends the action (actionEnders), chains to
// another action (+0xE6) or jumps to a step (+0xF9), unless it also has a
// path that moves on to the next step (ADD +0xF9) - then the end is only
// conditional, such as "once landed". A handler may also set the animation
// directly, either as an immediate or from a word table indexed by the
// action id minus a base (anim = table[id-base]).
func analyzeStep(e *Exe, h uint32, id byte) stepInfo {
	code := e.Bytes(h, 0x400)
	pc := h
	end, advance := false, false
	info := stepInfo{anim: -1}
	var table uint32
	var base int64 = -1
	branched := false // past a conditional jump: later writes may not happen
	for n := 0; n < 120 && len(code) > 0; n++ {
		inst, err := x86asm.Decode(code, 32)
		if err != nil || inst.Op == x86asm.RET {
			break
		}
		next := pc + uint32(inst.Len)
		if inst.Op >= x86asm.JA && inst.Op <= x86asm.JS && inst.Op != x86asm.JMP {
			branched = true
		}
		switch inst.Op {
		case x86asm.CALL, x86asm.JMP:
			if rel, ok := inst.Args[0].(x86asm.Rel); ok && actionEnders[uint32(int64(next)+int64(rel))] {
				end = true
			}
		case x86asm.ADD:
			if m, ok := inst.Args[0].(x86asm.Mem); ok && m.Base == x86asm.EDI && m.Disp == 0xf9 {
				advance = true
			}
		case x86asm.SUB:
			// SUB byte ptr [D0], base: the id-relative index.
			if m, ok := inst.Args[0].(x86asm.Mem); ok && m.Base == 0 && m.Disp == 0x614da0 {
				if imm, ok := inst.Args[1].(x86asm.Imm); ok {
					base = int64(imm)
				}
			}
		case x86asm.MOV:
			m, ok := inst.Args[0].(x86asm.Mem)
			if !ok {
				break
			}
			switch {
			case m.Base == 0 && m.Disp == 0x614dc0: // A0 = table
				if imm, ok := inst.Args[1].(x86asm.Imm); ok {
					table = uint32(imm)
				}
			case m.Base == x86asm.EDI && (m.Disp == 0xe6 || m.Disp == 0xf9):
				end = true
			case m.Base == x86asm.EDI && m.Disp == 0x66 && info.anim < 0 && !branched:
				if imm, ok := inst.Args[1].(x86asm.Imm); ok {
					info.anim = int(imm)
				} else if table != 0 && base >= 0 && int64(id) >= base {
					if w := e.Bytes(table+2*uint32(int64(id)-base), 2); w != nil {
						info.anim = int(binary.LittleEndian.Uint16(w))
					}
				}
			}
		}
		code, pc = code[inst.Len:], next
	}
	info.ends = end && !advance
	info.mayEnd = end
	return info
}

// ScriptAnims lists the animations a script shows, in order, up to the step
// that ends it. starts holds the first step of every other script of the
// character; reaching one means this script has run into its neighbour.
func ScriptAnims(e *Exe, p uint32, id byte, starts map[uint32]bool) []int {
	var out []int
	seen := map[int]bool{}
	add := func(a int) {
		if a >= 0 && a < 0x400 && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	for k := uint32(0); k < 24; k++ {
		if k > 0 && starts[p+6*k] {
			break
		}
		r := e.Bytes(p+6*k, 6)
		if r == nil {
			break
		}
		h := binary.LittleEndian.Uint32(r) & 0xffffff
		arg := binary.LittleEndian.Uint16(r[4:])
		if h < 0x401000 || e.Bytes(h, 1) == nil {
			break
		}
		if arg < 0x8000 {
			a := int(arg)
			if arg&0x4000 != 0 {
				a = int(arg & 0x3ff)
			}
			add(a)
		}
		info := analyzeStep(e, h, id)
		add(info.anim)
		// A conditional end ("once landed") still ends the script for
		// samgen, but only once it has something to show.
		if info.ends || info.mayEnd && len(out) > 0 {
			break
		}
	}
	return out
}

// scriptStarts collects where every script of a character begins.
func scriptStarts(e *Exe, ch int) map[uint32]bool {
	out := map[uint32]bool{}
	for kind := 0; kind < 8; kind++ {
		for id := 0; id < 0x60; id++ {
			if p := actionScript(e, ch, 0, kind, byte(id)); p != 0 {
				out[p] = true
			}
		}
	}
	return out
}

// Ikemen renders the motion in .cmd syntax and gives the time it allows.
func (c GameCommand) Ikemen() (string, int, bool) {
	var parts []string
	total := 0
	for i, s := range c.Steps {
		var p string
		if dm := s.Mask & 0x0f; dm != 0 {
			d := direction(s.Value & 0x0f)
			if d == "" {
				return "", 0, false // neutral: not expressible as a step
			}
			if dm != 0x0f {
				d = "$" + d
			}
			p = d
		}
		if bm := s.Mask & 0xf0; bm != 0 {
			b := buttons(s.Value & 0xf0)
			if b == "" {
				continue // "no button" gaps of a mash pattern
			}
			if p != "" {
				p += "+"
			}
			p += b
		}
		if p == "" {
			continue
		}
		// A held first direction is a charge; .cmd writes it as releasing
		// the direction after holding it ("~30$B"). Held buttons have no
		// .cmd form and are left as presses.
		if i == 0 && c.Flags&1 != 0 && s.Frames > 1 && s.Mask&0x0f != 0 && s.Mask&0xf0 == 0 {
			p = fmt.Sprintf("~%d%s", s.Frames, p)
		} else if i > 0 {
			total += s.Frames
		}
		parts = append(parts, p)
	}
	if len(parts) < 2 && !strings.Contains(strings.Join(parts, ""), "+") {
		return "", 0, false
	}
	return strings.Join(parts, ", "), max(total+1, 15), true
}

func direction(v byte) string {
	switch v {
	case 1:
		return "U"
	case 2:
		return "D"
	case 4:
		return "B"
	case 8:
		return "F"
	case 2 | 4:
		return "DB"
	case 2 | 8:
		return "DF"
	case 1 | 4:
		return "UB"
	case 1 | 8:
		return "UF"
	}
	return ""
}

// buttons maps A B C D onto the .cmd buttons samgen uses (x y a b; the
// strong attacks z and c are the A+B and C+D chords).
func buttons(v byte) string {
	var out []string
	for bit, name := range map[byte]string{0x10: "x", 0x20: "y", 0x40: "a", 0x80: "b"} {
		if v&bit != 0 {
			out = append(out, name)
		}
	}
	order := map[string]int{"x": 0, "y": 1, "a": 2, "b": 3}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && order[out[j]] < order[out[j-1]]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return strings.Join(out, "+")
}

// GameSpecials builds the character's special moves from its command table.
// Moves the armed character cannot do are left out (samgen has no disarm),
// and entries sharing an action id become one state with several commands.
// Warnings name the entries that could not be turned into a move.
func GameSpecials(ch *Character) (out []Normal, warnings []string) {
	cmds := ReadCommands(ch.Exe, ch.No)
	starts := scriptStarts(ch.Exe, ch.No)
	byID := map[byte]int{}
	state := 1000
	// Later entries win in the game, so walk them last-first: Ikemen takes
	// the first state -1 trigger that is true.
	for i := len(cmds) - 1; i >= 0; i-- {
		c := cmds[i]
		h, ok := commandHandlers[c.Handler]
		if !ok || h.skip || c.Mode == 1 {
			continue
		}
		cmd, time, ok := c.Ikemen()
		if !ok {
			warnings = append(warnings, fmt.Sprintf("command %d (id %02X): motion not expressible", i, c.ID))
			continue
		}
		key := c.ID | byte(h.kind)<<7
		if j, seen := byID[key]; seen {
			out[j].Commands = append(out[j].Commands, CommandSpec{cmd, time})
			continue
		}
		script := actionScript(ch.Exe, ch.No, 0, h.kind, c.ID)
		anims := ScriptAnims(ch.Exe, script, c.ID, starts)
		var usable []int
		for _, a := range anims {
			if a > 0 && a < len(ch.Ply.Anims) && len(ch.Ply.Anims[a].Frames) > 0 {
				usable = append(usable, a)
			}
		}
		// Prefer the game's own run of the action: its animations in order,
		// with the timing and the movement (velocities, gravity) included.
		var path []PathTick
		startY := 0
		if h.air {
			startY = -80
		}
		tr, err := TraceAction(ch, h.kind, int(c.ID), 400, h.rage, h.air)
		// TraceAction runs the action alone; a script that waits on a task
		// it spawned (Ukyo's dash slash follows the marker it throws) only
		// runs right with the game's player and spawned tasks, so when the action
		// alone ends at once, the run of those (the opponent far away) wins.
		if h.kind == 1 && !h.air && !h.rage {
			if own, oerr := OwnMotion(ch, int(c.ID), 400, 400); oerr == nil && validRun(ch, own) && len(tr) < len(own)/2 {
				tr, err = own, nil
			}
		}
		if err == nil && len(tr) > 1 && len(tr) < 400 {
			ok := true
			var seen []int
			for _, t := range tr {
				if t.Anim <= 0 || t.Anim >= len(ch.Ply.Anims) || len(ch.Ply.Anims[t.Anim].Frames) == 0 {
					ok = false
					break
				}
				if !containsInt(seen, t.Anim) {
					seen = append(seen, t.Anim)
				}
			}
			if ok {
				path = tracePath(tr, startY)
				usable = seen
			}
		}
		if len(usable) == 0 {
			warnings = append(warnings, fmt.Sprintf("command %d (id %02X): script shows no animation", i, c.ID))
			continue
		}
		stance := "S"
		if h.air {
			stance = "A"
		}
		name := fmt.Sprintf("special %02X", c.ID)
		if h.label != "" {
			name = h.label
		} else if h.rage {
			name = fmt.Sprintf("rage special %02X", c.ID)
		}
		actionID := 0
		if h.kind == 1 {
			actionID = int(c.ID)
		}
		byID[key] = len(out)
		out = append(out, Normal{State: state, Near: usable[0], Chain: usable[1:], Path: path, Stance: stance,
			Button: "special:", Name: name, Height: "High", Rage: h.rage,
			Commands: []CommandSpec{{cmd, time}}, Projectile: SpecialProjectile(ch, script, c.ID, starts, h.air), ActionID: actionID, ArmedOnly: c.Mode == 0, Marker: markerDash(ch, script, c.ID)})
		state += 10
	}
	return withHitBranches(ch, withCloseVariants(ch, out)), warnings
}

// HitBranch is where a special goes once it hits: from tick Tick of its
// run it continues as the Internal state State.
type HitBranch struct {
	Tick, State int
	// A command grab (grab.go): the farthest catch in game pixels and, on
	// the branch itself (State 0), the tick its run lets the victim go.
	Grab, Release int
}

// hitDistances are tried in turn until the move hits a standing opponent.
var hitDistances = []int{20, 30, 45, 60, 80, 110, 150}

// withHitBranches runs every ground special against an opponent
// (TraceDuel) and, where the attacker's run changes once it hits, adds the
// rest of the hit run as an Internal state the special switches to on
// MoveHit. Specials whose own run could not be traced take the duel's miss
// (opponent out of reach) as their path.
func withHitBranches(ch *Character, moves []Normal) []Normal {
	var out []Normal
	for _, m := range moves {
		if m.ActionID == 0 || m.Stance == "A" || m.CloseDist > 0 || m.Marker != nil {
			out = append(out, m)
			continue
		}
		if len(m.Path) == 0 {
			if d, err := cachedDuel(ch, m.ActionID, 400, 400, m.Rage); err == nil && validRun(ch, d.Run) {
				tr := d.Run
				m.Path = tracePath(tr, 0)
				m.Near, m.Chain = runAnims(tr)
			}
		}
		var branch *Normal
		for _, dist := range hitDistances {
			d, err := cachedDuel(ch, m.ActionID, dist, 400, m.Rage)
			tr, hit := d.Run, d.Hit
			if err != nil {
				break
			}
			if hit < 0 {
				continue
			}
			if !validRun(ch, tr) || sameFrom(tr, m.Path, hit) {
				break
			}
			path := tracePath(tr, 0)[hit:]
			b := m
			b.State = m.State + 7
			b.Name = m.Name + " (hit)"
			b.Path = path
			b.Near, b.Chain = runAnims(tr[hit:])
			b.Internal, b.StartElem = true, tr[hit].Elem+1
			b.Commands, b.Projectile, b.OnHit = nil, nil, nil
			m.OnHit = &HitBranch{Tick: hit, State: b.State}
			if isGrab(ch, tr, hit) {
				if reach := grabReach(ch, m.ActionID, m.Rage); reach > 0 {
					m.OnHit.Grab = reach
					b.OnHit = &HitBranch{Grab: reach, Release: releaseTick(path)}
				}
			}
			branch = &b
			break
		}
		out = append(out, m)
		if branch != nil {
			out = append(out, *branch)
		}
	}
	return out
}

func validRun(ch *Character, tr []ActionTick) bool {
	if len(tr) < 2 || len(tr) >= 400 {
		return false
	}
	for _, t := range tr {
		if t.Anim <= 0 || t.Anim >= len(ch.Ply.Anims) || len(ch.Ply.Anims[t.Anim].Frames) == 0 {
			return false
		}
	}
	return true
}

func runAnims(tr []ActionTick) (int, []int) {
	var seen []int
	for _, t := range tr {
		if !containsInt(seen, t.Anim) {
			seen = append(seen, t.Anim)
		}
	}
	return seen[0], seen[1:]
}

// sameFrom reports whether the hit run shows the same animations as the
// miss from tick from on (a hit that changes nothing needs no branch).
func sameFrom(tr []ActionTick, p []PathTick, from int) bool {
	seq := func(n int, at func(int) int) []int {
		var s []int
		for i := from; i < n; i++ {
			if a := at(i); len(s) == 0 || s[len(s)-1] != a {
				s = append(s, a)
			}
		}
		return s
	}
	a := seq(len(tr), func(i int) int { return tr[i].Anim })
	b := seq(len(p), func(i int) int { return p[i].Anim })
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// closeDistance is where samgen looks for moves that change when the
// opponent is close (axis distance, game pixels).
const closeDistance = 40

// withCloseVariants adds, before each traced special whose run differs
// with the opponent at closeDistance (rushes that stop at the opponent,
// grabs), a variant traced that close; it is tried first when that close.
func withCloseVariants(ch *Character, moves []Normal) []Normal {
	var out []Normal
	for _, m := range moves {
		if len(m.Path) > 0 && m.ActionID > 0 && m.Marker == nil {
			traceOpponentDistance = closeDistance
			tr, err := TraceAction(ch, 1, m.ActionID, 400, m.Rage, m.Stance == "A")
			traceOpponentDistance = defaultOpponentDistance
			if err == nil && len(tr) > 1 && len(tr) < 400 && !samePath(tr, m.Path) {
				ok := true
				var seen []int
				for _, t := range tr {
					if t.Anim <= 0 || t.Anim >= len(ch.Ply.Anims) || len(ch.Ply.Anims[t.Anim].Frames) == 0 {
						ok = false
						break
					}
					if !containsInt(seen, t.Anim) {
						seen = append(seen, t.Anim)
					}
				}
				if ok {
					startY := 0
					if m.Stance == "A" {
						startY = -80
					}
					c := m
					c.State = m.State + 5
					c.Name = m.Name + " (close)"
					c.Near, c.Chain = seen[0], seen[1:]
					c.Path = tracePath(tr, startY)
					c.CloseDist = closeDistance
					c.Projectile = nil
					out = append(out, c)
				}
			}
		}
		out = append(out, m)
	}
	return out
}

func samePath(tr []ActionTick, p []PathTick) bool {
	if len(tr) != len(p) {
		return false
	}
	for i := range tr {
		if tr[i].Anim != p[i].Anim {
			return false
		}
	}
	return true
}

// walkCode calls fn with the target of every direct CALL or JMP in the
// straight-line code at h, up to the first RET.
func walkCode(e *Exe, h uint32, fn func(target uint32)) {
	code := e.Bytes(h, 0x400)
	pc := h
	for n := 0; n < 120 && len(code) > 0; n++ {
		inst, err := x86asm.Decode(code, 32)
		if err != nil || inst.Op == x86asm.RET {
			return
		}
		next := pc + uint32(inst.Len)
		if inst.Op == x86asm.CALL || inst.Op == x86asm.JMP {
			if rel, ok := inst.Args[0].(x86asm.Rel); ok {
				fn(uint32(int64(next) + int64(rel)))
			}
		}
		code, pc = code[inst.Len:], next
	}
}

// callsIndirect reports whether the straight-line code at h calls through
// memory (CALL dword ptr [...]).
func callsIndirect(e *Exe, h uint32) bool {
	code := e.Bytes(h, 0x400)
	for n := 0; n < 120 && len(code) > 0; n++ {
		inst, err := x86asm.Decode(code, 32)
		if err != nil || inst.Op == x86asm.RET {
			return false
		}
		if inst.Op == x86asm.CALL {
			if _, ok := inst.Args[0].(x86asm.Mem); ok {
				return true
			}
		}
		code = code[inst.Len:]
	}
	return false
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
