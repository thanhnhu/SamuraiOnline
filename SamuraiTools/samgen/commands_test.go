package main

import (
	"os"
	"strings"
	"testing"
)

func TestCommandIkemen(t *testing.T) {
	cases := []struct {
		c    GameCommand
		want string
	}{
		// quarter circle forward + A
		{GameCommand{Steps: []CommandStep{{0x0f, 2, 0}, {0x0f, 0x0a, 8}, {0x0f, 8, 8}, {0x30, 0x10, 10}}}, "D, DF, F, x"},
		// charge down-back, forward + A; down with the back bit ignored
		{GameCommand{Flags: 1, Steps: []CommandStep{{0x0f, 6, 15}, {0x0b, 2, 17}, {0x30, 0x10, 17}}}, "~15DB, $D, x"},
		// mash with release gaps; B+C chord
		{GameCommand{Steps: []CommandStep{{0x30, 0x20, 0}, {0x30, 0, 3}, {0x30, 0x20, 3}}}, "y, y"},
		{GameCommand{Flags: 1, Steps: []CommandStep{{0xf0, 0x60, 1}}}, "y+a"},
	}
	for _, tc := range cases {
		got, _, ok := tc.c.Ikemen()
		if !ok || got != tc.want {
			t.Errorf("%+v: got %q (%v), want %q", tc.c.Steps, got, ok, tc.want)
		}
	}
}

// Real data: the tables in the user's SAMURAI2.EXE.
func TestGameSpecialsReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	has := func(ms []Normal, cmd string, stance string) bool {
		for _, m := range ms {
			for _, c := range m.Commands {
				if c.Cmd == cmd && m.Stance == stance {
					return true
				}
			}
		}
		return false
	}
	for _, tc := range []struct {
		ply    int
		cmd    string
		stance string
	}{
		{0x00, "D, DF, F, x", "S"},     // Haohmaru whirlwind
		{0x00, "F, D, DF, x", "S"},     // Haohmaru rising slash
		{0x05, "DB, D, DF, F, x", "A"}, // Ukyo, in the air
		{0x08, "D, a", "A"},            // Earthquake, in the air
		{0x11, "~15DB, F, x", "S"},     // Kuroko, charge
	} {
		ch, err := LoadCharacter(game, tc.ply)
		if err != nil {
			t.Fatal(err)
		}
		ms, _ := GameSpecials(ch)
		if !has(ms, tc.cmd, tc.stance) {
			var got []string
			for _, m := range ms {
				for _, c := range m.Commands {
					got = append(got, m.Stance+":"+c.Cmd)
				}
			}
			t.Errorf("PLY_%02X: no %s %q in %s", tc.ply, tc.stance, tc.cmd, strings.Join(got, " | "))
		}
		for _, m := range ms {
			if m.Near <= 0 || m.Near >= len(ch.Ply.Anims) {
				t.Errorf("PLY_%02X %s: slot %d out of range", tc.ply, m.Name, m.Near)
			}
		}
	}
	// The descriptors give Hanzo (not Haohmaru) the near/far A pair 230/232.
	ch, err := LoadCharacter(game, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n := CharacterNormals(ch)[0]; n.Near != 230 || n.Far != 232 {
		t.Errorf("Hanzo standing A = %d/%d, want 230/232", n.Near, n.Far)
	}
}

func TestProjectilesAndVelocitiesReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	find := func(ply int, cmd string) (*Character, *Normal) {
		ch, err := LoadCharacter(game, ply)
		if err != nil {
			t.Fatal(err)
		}
		ms, _ := GameSpecials(ch)
		for i := range ms {
			for _, c := range ms[i].Commands {
				if c.Cmd == cmd {
					return ch, &ms[i]
				}
			}
		}
		t.Fatalf("PLY_%02X: no %q", ply, cmd)
		return nil, nil
	}
	// Haohmaru's whirlwind: spawned on frame 6, flies at the strength's
	// speed from his velocity table (index 0x28 + strength).
	for cmd, want := range map[string]float64{"D, DF, F, x": 928.0 / 256, "D, DF, F, x+y": 1536.0 / 256} {
		ch, m := find(0, cmd)
		p := m.Projectile
		if p == nil || p.Type != 2 || p.Frame != 6 {
			t.Fatalf("Haohmaru %s: projectile %+v", cmd, p)
		}
		s, ok := p.Spec(ch)
		if !ok || s.VX != want || s.Damage == 0 {
			t.Errorf("Haohmaru %s: spec %+v, want vx %g", cmd, s, want)
		}
	}
	// Galford: a projectile type of his own.
	if _, m := find(3, "D, DF, F, x"); m.Projectile == nil || m.Projectile.Type != 0x1f {
		t.Errorf("Galford: projectile %+v", m.Projectile)
	}
	ch, _ := LoadCharacter(game, 0)
	v, ok := CharacterVelocities(ch)
	if !ok || v.WalkFwd != 631.0/256 || v.JumpY != -2943.0/256 || v.Gravity != 131.0/256 {
		t.Errorf("Haohmaru velocities %+v", v)
	}
}

func TestThrowsReactionsRolesReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	ch, err := LoadCharacter(game, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r := ThrowRange(ch); r != 59 {
		t.Errorf("Haohmaru throw range %d, want 59", r)
	}
	ids := map[int]bool{}
	for _, th := range CharacterThrows(ch) {
		ids[th.ID] = true
	}
	for _, id := range []int{0, 1, 2, 3} {
		if !ids[id] {
			t.Errorf("Haohmaru: no throw %d", id)
		}
	}
	// Throw 4 is what anyone uses on Earthquake or Kuroko; Nakoruru also
	// throws in the air (7 with B, 8 with A+B).
	kinds := func(no int) map[[3]int]bool {
		c, err := LoadCharacter(game, no)
		if err != nil {
			t.Fatal(err)
		}
		out := map[[3]int]bool{}
		for _, th := range CharacterThrows(c) {
			b2i := map[bool]int{false: 0, true: 1}
			out[[3]int{th.ID, b2i[th.Air], b2i[th.VsBig]}] = true
		}
		return out
	}
	if k := kinds(8); !k[[3]int{0, 0, 0}] || !k[[3]int{4, 0, 1}] {
		t.Errorf("Earthquake throws %v", k)
	}
	if k := kinds(1); !k[[3]int{7, 1, 0}] || !k[[3]int{8, 1, 0}] {
		t.Errorf("Nakoruru throws %v", k)
	}
	if k := kinds(0); k[[3]int{7, 1, 0}] {
		t.Errorf("Haohmaru has no air throw: %v", k)
	}
	// Reactions per attack: standing A is the basic 1, the whirlwind throws
	// the victim high (0x82), the rising slash knocks it down (0x47).
	// Standing A's box has high byte 0x87: the duel shows reaction 4.
	if got := ReactionID(ch, 0x01, 0x87); got != 4 {
		t.Errorf("reaction of standing A = %02X, want 04", got)
	}
	for id, want := range map[byte]int{0x29: 0x82, 0x26: 0x47} {
		if got := ReactionID(ch, id, 0); got != want {
			t.Errorf("reaction of action %02X = %02X, want %02X", id, got, want)
		}
	}
	// Hits are emulated: the whirlwind hits from 110 px (as a projectile),
	// and Jubei's 0x29 does something else once it hits.
	if tr, hit, err := TraceDuel(ch, 0x29, 110, 400, false); err != nil || hit < 0 || len(tr) == 0 {
		t.Errorf("whirlwind duel: hit %d, %d ticks, %v", hit, len(tr), err)
	}
	jubei, _ := LoadCharacter(game, 9)
	js, _ := GameSpecials(jubei)
	branched := false
	for _, m := range js {
		if m.ActionID == 0x29 && m.OnHit != nil {
			branched = true
		}
	}
	if !branched {
		t.Errorf("Jubei 0x29 has no hit branch")
	}
	if r, ok := HitReactionFor(ch, 1); !ok || r.Pause != 7 || r.SlideTime != 9 {
		t.Errorf("light hit reaction %+v", r)
	}
	roles := map[int]int{}
	for _, r := range GameRoles(ch) {
		roles[r.Action] = r.Anim
	}
	for action, want := range map[int]int{20: 4, 21: 6, 41: 26, 42: 32, 43: 38, 5000: 104, 5120: 138} {
		if roles[action] != want {
			t.Errorf("role %d = %d, want %d", action, roles[action], want)
		}
	}
	// Kogetsu Zan rises and lands: the traced path climbs and comes back.
	ms, _ := GameSpecials(ch)
	for _, m := range ms {
		if m.Name != "special 26" {
			continue
		}
		y, top := 0, 0
		for _, p := range m.Path {
			y += p.DY
			top = min(top, y)
		}
		if len(m.Path) == 0 || top > -60 || y != 0 {
			t.Errorf("special 26 path: %d ticks, top %d, end %d", len(m.Path), top, y)
		}
	}
}

func TestSoundsDisarmRageReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	ch, err := LoadCharacter(game, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A swing request found in a duel resolves to a sample in the banks.
	banks := LoadSoundBanks(game, ch.Exe, 0)
	if s, ok := banks.Sample(SoundCode(ch.Exe, 0x23)); !ok || len(s.PCM) == 0 || s.Rate != 11025 {
		t.Errorf("swing sound: %v %d bytes", ok, len(s.PCM))
	}
	// Haohmaru's rage special (0x25) knocks the weapon away.
	if d, ok := firstHit(ch, 0x25, true); !ok || !d.Disarmed {
		t.Errorf("rage special does not disarm: %+v", d.Reaction)
	}
	if g := exeWord(ch.Exe, powGainVA); g != 4 {
		t.Errorf("Haohmaru POW gain %d, want 4", g)
	}
	if r := exeWord(ch.Exe, rageTimeVA); r != 532 {
		t.Errorf("Haohmaru rage %d ticks, want 532", r)
	}
	set, _ := ch.PlayerPalette(0)
	b, err := BuildCharacter(ch, set)
	if err != nil {
		t.Fatal(err)
	}
	if a := roundEndAnims(ch, b, []int{0}); len(a) == 0 || a[0] != 198 {
		t.Errorf("win pose %v, want 198 first", a)
	}
}
