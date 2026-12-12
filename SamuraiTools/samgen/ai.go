package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Computer play. The game's own opponent logic (task ENE-SEQ, 0x48FF02)
// runs on round-sequence state samgen does not rebuild, so the AI here is
// written from the character's data instead: each attack's reach from its
// attack boxes (and any distance its run covers), its projectiles, dash
// slashes, throws and rage specials, and the game's distances for guarding.
//
// Ikemen's built-in AI only presses random buttons. The human commands are
// therefore closed to the computer (!AILevel), and the block below, placed
// first in state -1, chooses moves itself; AssertInput gives the walking
// and guarding. Every choice is a per-tick chance that grows with AILevel.

// aiMove is one attack the AI can choose.
type aiMove struct {
	state  int
	reach  int // px from the body front
	cond   string
	weight int // chance per tick, per mille at AILevel 1
	label  string
}

// moveReach is how far in front of the character an animation's attack
// boxes reach, plus how far its run takes it.
func (b *Built) moveReach(slots []int, path []PathTick) int {
	reach := 0
	for _, s := range slots {
		a, ok := b.raw[s]
		if !ok {
			continue
		}
		for _, f := range a.frames {
			for _, bx := range f.attack {
				_, _, x2, _ := bx.Rect()
				reach = max(reach, x2)
			}
		}
	}
	run := 0
	for _, p := range path {
		run += p.DX
	}
	return reach + max(run, 0)
}

// WriteAI writes the AI's state -1 block.
func (b *Built) WriteAI(ch *Character, normals []Normal, canPickUp bool) string {
	const bodyFront = 16 // [Size] ground.front
	var moves []aiMove
	byState := map[int]Normal{}
	for _, n := range normals {
		byState[n.State] = n
	}
	armed := fmt.Sprintf("var(%d) = 0", varDisarmed)
	for _, n := range normals {
		if n.Internal || n.CloseDist > 0 {
			continue
		}
		if _, ok := b.raw[n.Near]; !ok {
			continue
		}
		special := strings.HasPrefix(n.Button, "special:")
		slots := append([]int{n.Near}, n.Chain...)
		m := aiMove{state: n.State, label: n.Name}
		switch {
		case special && n.Stance == "A":
			continue // air specials come from the jump-in below
		case special && n.Rage:
			m.reach = b.moveReach(slots, n.Path) - bodyFront
			m.cond = fmt.Sprintf("var(%d) > 0", varRage)
			m.weight = 60
		case special && n.Marker != nil:
			// Dash slash: its marker flies Life ticks.
			d := n.Marker
			m.reach = int(d.VX*float64(d.Life)+d.AX*float64(d.Life*d.Life)/2) - bodyFront
			m.cond = "P2BodyDist X > 60"
			m.weight = 6
		case special && n.Projectile != nil:
			ps, ok := n.Projectile.Spec(ch)
			if !ok || (ps.VX == 0 && ps.Life >= 0 && ps.Life < 40) {
				// Standing effect (flame pillar and the like): close range.
				m.reach = b.moveReach(slots, n.Path) + 60
				m.weight = 8
				break
			}
			m.reach = 1000
			m.cond = "P2BodyDist X > 110 && NumProj = 0"
			m.weight = 7
		case special:
			m.reach = b.moveReach(slots, n.Path) - bodyFront
			m.weight = 4
		case n.Stance == "A":
			continue
		default:
			m.reach = b.moveReach(slots, nil) - bodyFront
			m.weight = map[string]int{"x": 30, "y": 18, "z": 10, "a": 24, "b": 16, "c": 10}[n.Button]
		}
		if m.reach <= 0 {
			continue
		}
		if n.ArmedOnly {
			m.cond = joinCond(m.cond, armed)
		}
		stance := map[string]string{"S": "statetype = S", "C": "statetype != A", "A": "statetype = A"}[n.Stance]
		if special {
			stance = "statetype != A"
		}
		m.cond = joinCond(stance, m.cond)
		if n.Stance == "C" {
			// Low attacks mostly against a standing opponent.
			m.cond = joinCond(m.cond, "P2StateType != C")
		}
		moves = append(moves, m)
	}
	sort.SliceStable(moves, func(i, j int) bool { return moves[i].reach < moves[j].reach })

	var sb strings.Builder
	sb.WriteString("; --- computer play (samgen ai.go) ---\n\n")
	// Guard: hold back (and down against low attacks) while an attack or
	// projectile is within guard distance.
	fmt.Fprintf(&sb, `[State -1, AI guard]
type = AssertInput
trigger1 = AILevel > 0 && InGuardDist && Random < 450 + 60 * AILevel
flag = B

[State -1, AI guard low]
type = AssertInput
trigger1 = AILevel > 0 && InGuardDist && P2StateType = C && Random < 350 + 60 * AILevel
flag = D

`)
	if canPickUp {
		// Disarmed: walk to the weapon and pick it up.
		w := fmt.Sprintf("(fvar(%d) - Pos X - CameraPos X) * Facing", varDropX)
		fmt.Fprintf(&sb, `[State -1, AI pick up]
type = ChangeState
value = %[1]d
trigger1 = AILevel > 0 && var(%[2]d) = 1 && statetype = S && ctrl
trigger1 = abs(%[3]s) <= %[4]d

[State -1, AI to weapon]
type = AssertInput
trigger1 = AILevel > 0 && var(%[2]d) = 1 && statetype = S && ctrl && %[3]s > %[4]d && !InGuardDist
flag = F

[State -1, AI to weapon]
type = AssertInput
trigger1 = AILevel > 0 && var(%[2]d) = 1 && statetype = S && ctrl && %[3]s < -%[4]d && !InGuardDist
flag = B

`, pickupState, varDisarmed, w, pickupReach)
	}
	// Throw when right up against a standing opponent.
	if throws := CharacterThrows(ch); len(throws) > 0 && ThrowRange(ch) > 0 {
		for _, t := range throws {
			if t.Air || t.VsBig {
				continue
			}
			fmt.Fprintf(&sb, `[State -1, AI throw]
type = ChangeState
value = %d
trigger1 = AILevel > 0 && statetype = S && ctrl && P2BodyDist X < %d
trigger1 = p2statetype != A && p2movetype != H && p2stateno != [%d, %d]
trigger1 = Random < 10 * AILevel

`, throwState+10*t.ID, ThrowRange(ch)-bodyFront, thrownState, thrownState+19)
			break
		}
	}
	// Anti-air: the strongest standing slash against a close jumper.
	if n, ok := byState[220]; ok {
		if _, built := b.raw[n.Near]; built {
			fmt.Fprintf(&sb, `[State -1, AI anti-air]
type = ChangeState
value = 220
trigger1 = AILevel > 0 && statetype = S && ctrl && P2StateType = A && P2BodyDist X < 70 && P2Dist Y < -20
trigger1 = Random < 40 * AILevel

`)
		}
	}
	for _, m := range moves {
		fmt.Fprintf(&sb, `[State -1, AI %s]
type = ChangeState
value = %d
trigger1 = AILevel > 0 && ctrl && %s
trigger1 = P2BodyDist X <= %d && P2StateType != L && P2MoveType != H
trigger1 = Random < %d * (AILevel + 1) / 2

`, m.label, m.state, m.cond, m.reach, m.weight)
	}
	// Getting there: dash in from far, jump in now and then, otherwise walk
	// forward; back off a little when the opponent stays close.
	if _, ok := byState[620]; ok {
		sb.WriteString(`[State -1, AI air attack]
type = ChangeState
value = 620
trigger1 = AILevel > 0 && statetype = A && ctrl && P2BodyDist X < 60 && Vel Y > 0 && Random < 120 * AILevel

`)
	}
	fmt.Fprintf(&sb, `[State -1, AI dash]
type = ChangeState
value = 100
trigger1 = AILevel > 0 && statetype = S && ctrl && P2BodyDist X > 160 && Random < 8 * AILevel

[State -1, AI jump in]
type = AssertInput
trigger1 = AILevel > 0 && statetype = S && ctrl && P2BodyDist X = [70, 150] && Random < 3 * AILevel
flag = U
flag2 = F

[State -1, AI walk]
type = AssertInput
trigger1 = AILevel > 0 && statetype != A && ctrl && P2BodyDist X > 40 && !InGuardDist && Random < 700 && var(%[1]d) = 0
flag = F

[State -1, AI back off]
type = AssertInput
trigger1 = AILevel > 0 && statetype = S && ctrl && P2BodyDist X < 25 && Random < 300
flag = B

`, varDisarmed)
	return sb.String()
}

func joinCond(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " && " + b
}

var humanTrigger = regexp.MustCompile(`(?m)^(trigger\d+) = `)

// withAI closes the human commands of a .cmd to the computer and puts the
// AI block first in its state -1.
func withAI(cmd, ai string) string {
	i := strings.Index(cmd, "[Statedef -1]")
	if i < 0 || ai == "" {
		return cmd
	}
	head, body := cmd[:i], cmd[i:]
	body = humanTrigger.ReplaceAllString(body, "$1 = !AILevel && ")
	nl := strings.Index(body, "\n\n") + 2
	return head + body[:nl] + ai + body[nl:]
}
