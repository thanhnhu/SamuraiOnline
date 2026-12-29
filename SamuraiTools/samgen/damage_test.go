package main

import (
	"os"
	"strings"
	"testing"
)

// gameDamage is the rule of damage.go in the game's own integers.
func gameDamage(e *Exe, attr, attackerLife, victimLife, exposed int) int {
	mult := exeWord(e, lifeBonusVA+2*uint32(max(attackerLife>>4-1, 0)&7))
	d := exposed - exeWord(e, defenceLifeVA+2*uint32(max(victimLife>>2-1, 0)&31))
	return (mult * (attr & 0x7f >> 1) >> 7) * min(max(d, 0), 254) >> 7
}

// Life lost in fights recorded from the original.
func TestDamageMatchesRecordings(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	firstBox := func(anim int) Box {
		for _, f := range ch.Ply.Anims[anim].Frames {
			for _, b := range f.Boxes {
				if b.Hits() {
					return b
				}
			}
		}
		t.Fatalf("animation %d has no attack box", anim)
		return Box{}
	}
	for _, c := range []struct {
		name                             string
		anim, attacker, victim, id, want int
	}{
		{"strong slash into Ukyo's kick", 282, 128, 128, 0x30, 38},
		{"power slash into a crouching slash", 252, 74, 109, 0x07, 21},
	} {
		b := firstBox(c.anim)
		if got := gameDamage(ch.Exe, int(b.Attr&0x7f), c.attacker, c.victim, exposure(ch, c.id)); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
		if got, want := b.IkemenDamage(), int(b.Attr&0x7f)/2*1000/128; got != want {
			t.Errorf("%s: Ikemen damage %d, want %d", c.name, got, want)
		}
	}
	// Slashes cost an armed guard nothing.
	if g := guardDamage(ch.Exe, int(firstBox(252).Attr>>8)); !strings.HasPrefix(g, "ifelse(") {
		t.Errorf("guarded slash: %q, want damage to a bare-handed guard only", g)
	}
	// Only the poses that walk off the screen move.
	if p := leavingRun(ch, []int{1}); len(p) == 0 || p[len(p)-1].Anim != 309 {
		t.Errorf("Ukyo's second win pose does not leave the screen: %d ticks", len(p))
	}
	if p := leavingRun(ch, []int{0}); p != nil {
		t.Errorf("Ukyo's first win pose moves")
	}
}
