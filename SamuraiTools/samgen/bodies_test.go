package main

import (
	"path/filepath"
	"testing"
)

func TestBodies(t *testing.T) {
	game, _ := gameDirs(t)
	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := bodyBox(ch, 0); !ok || b != [4]int{-26, -80, 20, 0} {
		t.Errorf("Ukyo stands in %v", b)
	}
	if _, c := WriteBodies(ch); c != "[Constants]\npush.step = 4\n\n" {
		t.Errorf("push constants %q", c)
	}
	for id, want := range map[int]bool{0x0b: false, 0x2f: true, 0x30: true, 0x31: true} {
		if bodiless(ch, 1, id) != want {
			t.Errorf("action %02X without a body: want %v", id, want)
		}
	}
	for _, c := range []struct {
		damage  int
		special bool
		want    int
	}{{0, false, 0}, {4, false, 3}, {34, false, 70}, {63, false, 104}, {64, false, 109}, {10, true, 67}} {
		if got := hitSlowTicks(ch.Exe, c.damage, c.special); got != c.want {
			t.Errorf("damage %d (special %v) slows %d ticks, want %d", c.damage, c.special, got, c.want)
		}
	}
}

// The game's own push routine, run in the emulator, against the rule the
// engine follows: overlap of the two boxes, at most push.step, opponent only.
func TestBodyPushAgainstTheGame(t *testing.T) {
	game, _ := gameDirs(t)
	e, err := LoadExe(filepath.Join(game, "SAMURAI2.EXE"))
	if err != nil {
		t.Fatal(err)
	}
	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := bodyBox(ch, 0)
	const p1, p2, x1 = 0x800000, 0x801000, 300
	for _, gap := range []int{10, 30, 38, 39, 40, 41, 60} {
		m := NewEmu(e)
		for i, p := range []uint32{p1, p2} {
			m.Write(p+0x64, 2, 5)
			m.Write(p+0x50, 2, recGround)
			m.Write(p+0x4e, 2, uint32(x1+i*gap))
			m.Write(p+0x7f, 1, uint32(i))
		}
		m.Write(0x614dd8, 4, p1)
		m.Write(0x770a5e, 4, p2)
		if err := m.Call(0x473ba9); err != nil {
			t.Fatal(err)
		}
		// Facing each other, the fronts meet.
		want := min(max(2*box[2]-gap, 0), 4)
		if got := int(int16(m.Read(p2+0x4e, 2))) - x1 - gap; got != want {
			t.Errorf("%d px apart the game pushes %d, the rule says %d", gap, got, want)
		}
		if got := int(m.Read(p1+0x4e, 2)); got != x1 {
			t.Errorf("%d px apart the pusher moved to %d", gap, got)
		}
	}
}
