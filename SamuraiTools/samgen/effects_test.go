package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Ukyo's apple: he throws it, cuts it, and three pieces fly from where it was.
// It stands for all that an action starts and the port must show as an effect.
func TestAppleIsCut(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{0x26, 0x27, 0x28} {
		fx, err := traceEffects(ch, &effectLog{kind: 1, id: id}, 400, false, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(fx) != 4 {
			t.Errorf("special %02X: %d effects, want the apple and three pieces", id, len(fx))
			continue
		}
		apple := fx[0]
		end := apple.Ticks[len(apple.Ticks)-1]
		for _, p := range fx[1:] {
			if p.Start != apple.Start+len(apple.Ticks) {
				t.Errorf("special %02X: a piece appears at tick %d, the apple goes at %d", id, p.Start, apple.Start+len(apple.Ticks))
			}
			if dx := p.X - apple.X - end.X; dx < -8 || dx > 8 {
				t.Errorf("special %02X: a piece appears %d px from the apple", id, dx)
			}
		}
	}
}

func TestTickMap(t *testing.T) {
	path := []PathTick{{Anim: 1}, {Anim: 1}, {Anim: 1}, {Anim: 2}, {Anim: 2}, {Anim: 3}}
	at := tickMap([]int{1, 1, 2, 2, 2, 3, 3}, path)
	for _, c := range []struct {
		t    int
		end  bool
		want int
	}{{0, false, 0}, {2, false, 3}, {4, false, 4}, {5, false, 5}, {1, true, 2}, {99, false, 5}} {
		if got := at(c.t, c.end); got != c.want {
			t.Errorf("tick %d (end %v) goes to %d, want %d", c.t, c.end, got, c.want)
		}
	}
}

// Dust rises where somebody hits the ground: the pictures of the game taken
// just after a fall must hold samgen's dust, others must not.
func TestRecordedGroundDust(t *testing.T) {
	game, rec := gameDirs(t)
	_, frames := loadRecording(t, rec)
	ch, err := LoadCharacter(game, 5)
	if err != nil {
		t.Fatal(err)
	}
	sprs, err := sparkSprites(game)
	if err != nil {
		t.Fatal(err)
	}
	const reaction = 0x47
	fx, err := traceEffects(ch, &effectLog{kind: 3, id: reaction}, 400, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var art []*CompositeRAM
	fell, fallAnim := map[int]bool{}, 220
	for _, e := range fx {
		if e.Task != groundDustVA || fell[e.Ticks[0].Anim] {
			continue
		}
		fell[e.Ticks[0].Anim] = true
		an, err := ch.Game1.MenuAnim(e.Ticks[0].Anim)
		if err != nil {
			t.Fatal(err)
		}
		for _, fr := range an.Frames {
			c, err := ComposeRAM(fr, ch.Tables, ch.Game1, sprs)
			if err != nil {
				t.Fatal(err)
			}
			if len(c.Missing) < len(fr.Sprites) {
				c.AxisX, c.AxisY = c.AxisX-fr.DX, c.AxisY-fr.DY
				art = append(art, c)
			}
		}
	}
	if len(fell) != 3 {
		t.Fatalf("a fall raises %d kinds of dust, want 3", len(fell))
	}
	// shows: some frame of the dust, whole, near where the player lies.
	shows := func(name string, x int) bool {
		cam := words(t, filepath.Join(rec, name+".cam"))
		fb := words(t, filepath.Join(rec, name+".fb"))
		for _, c := range art {
			// The fall slides on past its dust, and shakes the camera.
			for d := 0; d < 2*181*17; d++ {
				X, Y := x-int(int16(cam[3]))+d/2%181-90, recGround+0x120-int(int16(cam[4]))+d/2/181-14
				all, hit := 0, 0
				for i, v := range c.Idx {
					sx, sy := X+i%c.W-c.AxisX, Y-16+i/c.W-c.AxisY
					if d&1 > 0 { // facing the other way
						sx = X + c.AxisX - 1 - i%c.W
					}
					if v < 0 || sx < 0 || sx >= 320 || sy < 0 || sy >= 224 {
						continue
					}
					if sy >= 204 && sy < 218 && (sx >= 28 && sx < 116 || sx >= 204 && sx < 292) { // the POW gauges
						continue
					}
					if all++; int(fb[sy*320+sx]) == v {
						hit++
					} else if all-hit > 40 {
						break
					}
				}
				if all >= 90 && hit*100 >= all*85 {
					return true
				}
			}
		}
		return false
	}
	with, falls, without, others := 0, 0, 0, 0
	for _, f := range frames {
		cam := words(t, filepath.Join(rec, f.name+".cam"))
		if len(cam) < 7 || cam[6] != 0 {
			continue
		}
		for _, s := range f.p {
			switch {
			case s.kind == 3 && s.id == reaction && s.anim == fallAnim && f.ms-s.ms < 200:
				falls++
				if shows(f.name, s.x) {
					with++
				} else {
					t.Logf("%s: no dust", f.name)
				}
			case s.kind == 0 && s.id == 0 && others < 40:
				others++
				if shows(f.name, s.x) {
					without++
				}
			}
		}
	}
	t.Logf("dust in %d of %d falls, %d of %d others", with, falls, without, others)
	if falls < 5 || with*2 < falls || without*10 > others {
		t.Errorf("dust in %d of %d falls, %d of %d others", with, falls, without, others)
	}
}
