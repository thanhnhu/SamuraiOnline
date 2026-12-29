package main

import "testing"

func TestPushOut(t *testing.T) {
	for _, c := range []struct {
		name                          string
		sx, sl, sr, ox, ol, or, moved float32
	}{
		{"apart", 0, -20, 20, 50, 30, 70, 0},
		{"touching edges", 0, -20, 20, 40, 20, 60, 0},
		{"walking in pushes by the overlap", 2, -18, 22, 40, 20, 60, 2},
		{"deep inside: 4 px a tick, not a snap", 0, -20, 20, 10, -10, 30, 4},
		{"from the right", 50, 30, 70, 40, 20, 60, -4},
	} {
		if got := pushOut(c.sx, c.sl, c.sr, c.ox, c.ol, c.or, 4); got != c.moved {
			t.Errorf("%s: moved %v, want %v", c.name, got, c.moved)
		}
	}
}

func TestHitSlowHoldsEveryOtherTick(t *testing.T) {
	left, held, ticks := int32(70), 0, 0
	for left > 0 {
		var hold bool
		left, hold = hitSlowTick(left)
		ticks++
		if hold {
			held++
		}
	}
	if ticks != 70 || held != 35 {
		t.Errorf("70 ticks of slow motion lasted %d and held %d", ticks, held)
	}
	if left, hold := hitSlowTick(0); left != 0 || hold {
		t.Error("held a tick without slow motion")
	}
}

func TestOverlapCentre(t *testing.T) {
	attack := [][4]float32{boxAt([4]float32{10, -60, 50, -40}, [2]float32{1, 1}, [2]float32{100, 0}, 1)}
	body := [][4]float32{
		boxAt([4]float32{-10, -20, 10, 0}, [2]float32{1, 1}, [2]float32{150, 0}, -1), // too low
		boxAt([4]float32{-20, -80, 10, -50}, [2]float32{1, 1}, [2]float32{150, 0}, -1),
	}
	x, y, ok := overlapCentre(attack, body)
	if !ok || x != 145 || y != -55 { // 140..150 by -60..-50
		t.Errorf("hit point %v,%v %v", x, y, ok)
	}
	if _, _, ok := overlapCentre(attack, body[:1]); ok {
		t.Error("a hit without an overlap")
	}
}
