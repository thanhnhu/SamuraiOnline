package main

import (
	"os"
	"testing"
)

// Hanzo's F,D,DF + kick catch without an attack box (grab.go), and his
// F,B,DB,D,DF,F + slash puts him on a side of the screen (teleport.go).
func TestTricksReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	hanzo, err := LoadCharacter(game, 0x02)
	if err != nil {
		t.Fatal(err)
	}
	if ok, left := teleportMove(hanzo, 0x29); !ok || !left {
		t.Errorf("Hanzo 0x29: teleport %v, left %v", ok, left)
	}
	if ok, left := teleportMove(hanzo, 0x2a); !ok || left {
		t.Errorf("Hanzo 0x2A: teleport %v, left %v", ok, left)
	}
	moves, _ := GameSpecials(hanzo)
	grabs := 0
	for _, m := range moves {
		if m.OnHit != nil && m.OnHit.State > 0 && m.OnHit.Grab > 0 {
			grabs++
			if m.OnHit.Grab < 50 || m.OnHit.Grab > 90 {
				t.Errorf("%s: grab reach %d, the game's table says 69", m.Name, m.OnHit.Grab)
			}
		}
	}
	if grabs != 3 {
		t.Errorf("Hanzo has %d command grabs, want 3", grabs)
	}
}
