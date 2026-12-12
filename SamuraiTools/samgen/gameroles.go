package main

// GameRoles reads the role slots from the game instead of defaultRoles:
// movement is the kind-0 action the direction table at 0x46BFA2 picks from
// standing (0 stand, 1 walk forward, 2 walk back, 6/8/9 jump up/forward/
// back, 0x0B stand to crouch, 3 crouch; from crouching 0x0A back up), the
// dash is action 0x1E, guards 0x0C (standing) and 0x28 (crouching), and hits
// are kind-3 reactions: 1-3 standing high light/medium/heavy, 4-6 standing
// low, 7-9 crouching, 0x13 knocked away, 0x16 knocked down (fall, ground,
// lying, getting up). Each run is traced (TraceAction) or, for reactions
// that wait on their attacker, read from the script. Roles that cannot be
// read keep the default.
func GameRoles(ch *Character) []Role {
	traced := func(kind, id int) []int {
		tr, _ := TraceAction(ch, kind, id, 300, false, false)
		var out []int
		for _, t := range tr {
			if t.Anim > 0 || len(out) == 0 {
				if len(out) == 0 || out[len(out)-1] != t.Anim {
					out = append(out, t.Anim)
				}
			}
		}
		return out
	}
	script := func(kind, id int) []int {
		return ScriptAnims(ch.Exe, actionScript(ch.Exe, ch.No, 0, kind, byte(id)), byte(id), nil)
	}
	valid := func(a int) bool {
		return a >= 0 && a < len(ch.Ply.Anims) && len(ch.Ply.Anims[a].Frames) > 0
	}
	at := func(seq []int, i int) int {
		if i < len(seq) && valid(seq[i]) {
			return seq[i]
		}
		return -1
	}
	jumpUp, jumpFwd, jumpBack := traced(0, 6), traced(0, 8), traced(0, 9)
	down, knock := traced(3, 0x16), traced(3, 0x13)
	game := map[int]int{
		0:  at(traced(0, 0), 0),
		10: at(traced(0, 0x0b), 0),
		11: at(traced(0, 3), 0),
		12: at(traced(0, 0x0a), 0),
		20: at(traced(0, 1), 0),
		21: at(traced(0, 2), 0),
		40: at(jumpUp, 0), 41: at(jumpUp, 1), 44: at(jumpUp, 1),
		42: at(jumpFwd, 1), 45: at(jumpFwd, 1),
		43: at(jumpBack, 1), 46: at(jumpBack, 1),
		100: at(traced(0, 0x1e), 1),
		130: at(traced(0, 0x0c), 0), 120: at(traced(0, 0x0c), 0), 140: at(traced(0, 0x0c), 0), 150: at(traced(0, 0x0c), 0),
		131: at(traced(0, 0x28), 0), 121: at(traced(0, 0x28), 0), 141: at(traced(0, 0x28), 0), 151: at(traced(0, 0x28), 0),
		5000: at(script(3, 1), 0), 5001: at(script(3, 2), 0), 5002: at(script(3, 3), 0), 5005: at(script(3, 1), 0),
		5010: at(script(3, 4), 0), 5011: at(script(3, 5), 0), 5012: at(script(3, 6), 0), 5015: at(script(3, 4), 0),
		5020: at(script(3, 7), 0), 5021: at(script(3, 8), 0), 5022: at(script(3, 9), 0), 5025: at(script(3, 7), 0),
		5030: at(knock, 0), 5035: at(knock, 0), 5040: at(knock, 0), 5050: at(knock, 0),
		5070: at(down, 0), 5080: at(down, 0), 5100: at(down, 1), 5110: at(down, 2), 5120: at(down, 3),
	}
	out := append([]Role(nil), defaultRoles...)
	for i := range out {
		if a, ok := game[out[i].Action]; ok && a >= 0 {
			out[i].Anim = a
		}
	}
	return out
}
