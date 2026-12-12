package main

import (
	"os"
	"strings"
	"testing"
)

// Real data: frame move commands shift the sprite only. Genjuro's far quick
// slash (action 0x1F, animation 232) has +46 px of them but does not move
// him; Ukyo's quick kick (0x10) moves him forward by its velocity.
func TestChordForms(t *testing.T) {
	got := chordForms("D, DF, F, x+y")
	if len(got) != 2 || got[1] != "D, DF, F, z" {
		t.Errorf("chordForms: %q", got)
	}
	if got := chordForms("D, DB, B, a"); len(got) != 1 {
		t.Errorf("chordForms without a chord: %q", got)
	}
}

func TestOwnMotionReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	genjuro, err := LoadCharacter(game, 0x0c)
	if err != nil {
		t.Fatal(err)
	}
	if p := ownPath(genjuro, 0x1f, 232, false); p != nil {
		t.Errorf("Genjuro far quick slash moves: %v", p)
	}
	ukyo, err := LoadCharacter(game, 0x05)
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, p := range ownPath(ukyo, 0x10, 302, true) {
		sum += p.DX
	}
	if sum < 20 {
		t.Errorf("Ukyo quick kick moves %d px, want about 31", sum)
	}

	// Ukyo's dash slash (0x31) waits on the marker it throws, which needs
	// the spawned task run in the same tick; it then runs well forward.
	if own, err := OwnMotion(ukyo, 0x31, 400, 400); err != nil || len(own) < 30 || own[len(own)-1].X < 150 {
		t.Errorf("Ukyo dash slash: %d ticks, err %v", len(own), err)
	}
	// It becomes a marker helper with the game's numbers.
	if d := markerDash(ukyo, actionScript(ukyo.Exe, ukyo.No, 0, 1, 0x31), 0x31); d == nil || d.VX != 8 || d.Life != 24 || d.StopAnim != 245 {
		t.Errorf("Ukyo strong dash slash marker: %+v", d)
	}
	if d := markerDash(ukyo, actionScript(ukyo.Exe, ukyo.No, 0, 1, 0x2f), 0x2f); d == nil || d.AX <= 0 || d.StopAnim != 243 {
		t.Errorf("Ukyo quick dash slash marker: %+v", d)
	}
	if d := markerDash(genjuro, actionScript(genjuro.Exe, genjuro.No, 0, 1, 0x2f), 0x2f); d != nil {
		t.Errorf("Genjuro has no marker dash: %+v", d)
	}
	// His swallow (air, 0x2C) flies on instead of leaving the screen at once.
	starts := scriptStarts(ukyo.Exe, ukyo.No)
	if pr := SpecialProjectile(ukyo, actionScript(ukyo.Exe, ukyo.No, 0, 1, 0x2c), 0x2c, starts, true); pr == nil || len(pr.Ticks) < 60 {
		t.Errorf("Ukyo swallow: %+v", pr)
	}

	// Cancel window: his standing strong slash (276) lets a special cut in
	// on frames 8-10, as the frame flags say.
	b := &Built{raw: map[int]airAction{276: {}}}
	if w := b.cancelWindow(ukyo, []Normal{{Near: 276, Button: "z"}}); !strings.Contains(w, "Anim = 1276 && (AnimElemNo(0) = [8, 10])") {
		t.Errorf("Ukyo cancel window: %s", w)
	}

	// Dash: holding forward keeps it going; back hop goes back.
	d, ok := traceDash(genjuro)
	if !ok || d.speed < 5 || d.speed > 8 || d.minRun <= d.startTicks {
		t.Errorf("Genjuro dash: %+v (ok %v)", d, ok)
	}
	hop, err := TraceAction(genjuro, 0, backHopID, 120, false, false)
	if err != nil || len(hop) == 0 || hop[len(hop)-1].X > -100 {
		t.Errorf("Genjuro back hop: %v %v", hop, err)
	}
}
