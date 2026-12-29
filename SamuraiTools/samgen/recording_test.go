package main

import (
	"bufio"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type recState struct {
	ms, ch, kind, id, anim, frame, x, y int
	held                                int
}

type recFrame struct {
	name   string
	ms     int
	p      [2]recState
	before [2]recState
}

func gameDirs(t *testing.T) (game, rec string) {
	game, rec = os.Getenv("SAMSHO2_GAME"), os.Getenv("SAMSHO2_REC")
	if game == "" {
		game = "../../../Game"
	}
	if rec == "" {
		rec = "../../../capture/play1"
	}
	for _, f := range []string{filepath.Join(game, "SAMURAI2.EXE"), filepath.Join(rec, "log.txt")} {
		if _, err := os.Stat(f); err != nil {
			t.Skip("needs the original game and a recording of it: ", err)
		}
	}
	return
}

func loadRecording(t *testing.T, dir string) ([2][]recState, []recFrame) {
	f, err := os.Open(filepath.Join(dir, "log.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out [2][]recState
	var frames []recFrame
	var now, before [2]recState
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		w := strings.Fields(sc.Text())
		if len(w) < 3 {
			continue
		}
		ms, _ := strconv.Atoi(w[0])
		if w[1] == "DUMP" {
			frames = append(frames, recFrame{w[2], ms, now, before})
			continue
		}
		s := recState{ms: ms}
		for _, kv := range w[2:] {
			k, v, _ := strings.Cut(kv, "=")
			base := 10
			if k == "id" || k == "held" {
				base = 16
			}
			n, _ := strconv.ParseInt(v, base, 32)
			switch k {
			case "ch":
				s.ch = int(n)
			case "kind":
				s.kind = int(n)
			case "id":
				s.id = int(n)
			case "anim":
				s.anim = int(n)
			case "fr":
				s.frame = int(n)
			case "x":
				s.x = int(n)
			case "y":
				s.y = int(n)
			case "held":
				s.held = int(n)
			}
		}
		i := int(w[1][1] - '1')
		before[i], now[i] = now[i], s
		out[i] = append(out[i], s)
	}
	return out, frames
}

func words(t *testing.T, path string) []uint16 {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]uint16, len(b)/2)
	for i := range out {
		out[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return out
}

func recordedChars(t *testing.T, game string) map[int]*Character {
	out := map[int]*Character{}
	for _, no := range []int{5, 8, 13} { // who plays in play1
		ch, err := LoadCharacter(game, no)
		if err != nil {
			t.Fatal(err)
		}
		out[no] = ch
	}
	return out
}

const recGround = 224 // Y of a player standing

// ticks turns recorded milliseconds into the game's 60 a second.
func ticks(ms int) int { return (ms*60 + 500) / 1000 }

// matchFrame is how much of frame c, drawn at X,Y, is in the picture fb.
func matchFrame(fb []uint16, c *CompositeRAM, X, Y int, flip bool, bank, rage, step int) float64 {
	all, hit := 0, 0
	for y := 0; y < c.H; y += step {
		sy := Y - 16 + y - c.AxisY
		if sy < 0 || sy >= 224 {
			continue
		}
		for x := (y / step) % step; x < c.W; x += step {
			v := c.Idx[y*c.W+x]
			if v < 0 {
				continue
			}
			if v >= 0x100 && v < 0x180 {
				if v < 0x110 {
					v += rage
				}
				v += bank
			}
			sx := X + x - c.AxisX
			if flip {
				sx = X + c.AxisX - 1 - x
			}
			if sx < 0 || sx >= 320 {
				continue
			}
			all++
			if int(fb[sy*320+sx]) == v {
				hit++
			}
		}
	}
	if all < 640/step/step {
		return 0
	}
	return float64(hit) / float64(all)
}

// The art: whatever the game shows for an animation, samgen's sprite of one of
// its frames must be in the captured picture, where the player stands.
func TestRecordedPoses(t *testing.T) {
	game, rec := gameDirs(t)
	_, frames := loadRecording(t, rec)
	chars := recordedChars(t, game)
	type job struct {
		f recFrame
		i int
	}
	var jobs []job
	for _, f := range frames {
		for i, s := range f.p {
			ch := chars[s.ch]
			if f.ms-s.ms <= 5 && ch != nil && s.kind <= 1 && s.y == recGround && s.anim < len(ch.Ply.Anims) {
				jobs = append(jobs, job{f, i})
			}
		}
	}
	good, bad, wrong := 0, 0, 0 // wrong: a different animation matches too
	seen := map[[2]int]bool{}
	for _, j := range jobs {
		cam := words(t, filepath.Join(rec, j.f.name+".cam"))
		if len(cam) < 7 || cam[6] != 0 {
			continue // zoomed out
		}
		fb := words(t, filepath.Join(rec, j.f.name+".fb"))
		if !slices.ContainsFunc(fb, func(v uint16) bool { return v >= 0x100 && v < 0x200 }) {
			continue // faded out
		}
		s := j.f.p[j.i]
		y := s.y + 0x120 - int(int16(cam[4]))
		ch := chars[s.ch]
		find := func(anim int) float64 {
			best := 0.0
			if anim >= len(ch.Ply.Anims) {
				return 0
			}
			for _, fr := range ch.Ply.Anims[anim].Frames {
				c, _ := ComposeRAM(fr, ch.Tables, ch.Game1, ch.Sprites)
				// The body reddens in three steps as the POW gauge fills (0x45E062).
				for v := 0; v < 6; v++ {
					for dx := -16; dx <= 16 && best < .97; dx++ {
						X, rage := s.x-int(int16(cam[3]))+dx, 0x10*(v/2)
						if matchFrame(fb, c, X, y, v&1 > 0, 0x80*j.i, rage, 7) > .4 {
							best = max(best, matchFrame(fb, c, X, y, v&1 > 0, 0x80*j.i, rage, 2))
						}
					}
				}
			}
			return best
		}
		best := find(s.anim)
		if o := j.f.before[j.i]; best < .75 && o.ch == s.ch { // the picture may lag
			best = max(best, find(o.anim))
		}
		if find(s.anim+40) >= .75 {
			wrong++
		}
		if best >= .75 {
			good++
			seen[[2]int{s.ch, s.anim}] = true
		} else if bad++; bad < 25 {
			t.Logf("%s P%d character %02X kind %d id %02X animation %d: %.2f", j.f.name, j.i+1, s.ch, s.kind, s.id, s.anim, best)
		}
	}
	t.Logf("%d of %d recorded poses match (%d animations), %d against another animation", good, good+bad, len(seen), wrong)
	if wrong*10 > good {
		t.Errorf("the comparison cannot tell poses apart: %d wrong ones match", wrong)
	}
	if good < 60 || good*10 < (good+bad)*7 {
		t.Errorf("only %d of %d recorded poses match", good, good+bad)
	}
}

// Walking: the speed in the .cns against the distance covered.
func TestRecordedWalk(t *testing.T) {
	game, rec := gameDirs(t)
	states, _ := loadRecording(t, rec)
	chars := recordedChars(t, game)
	n := 0
	for _, l := range states {
		for k := 0; k+1 < len(l); k++ {
			a, b := l[k], l[k+1]
			ms := b.ms - a.ms
			if a.y != recGround || b.y != recGround || a.kind != 0 || a.id != 1 && a.id != 2 || ms < 400 || ms > 3000 || b.x == a.x || chars[a.ch] == nil {
				continue
			}
			v, _ := CharacterVelocities(chars[a.ch])
			want := v.WalkFwd
			if a.id == 2 {
				want = -v.WalkBack
			}
			got := math.Abs(float64(b.x-a.x)) / (float64(ms) * 60 / 1000)
			// Running into the opponent or a wall is slower.
			if got > want*1.12 {
				t.Errorf("character %02X at %d ms walks %.2f a tick, samgen says %.2f", a.ch, a.ms, got, want)
			}
			if got > want*.88 {
				n++
			}
		}
	}
	if n < 5 {
		t.Errorf("only %d recorded walks at the expected speed", n)
	}
}

// The camera keeps the middle between the players (stagegen's autocenter).
func TestRecordedCamera(t *testing.T) {
	_, rec := gameDirs(t)
	_, frames := loadRecording(t, rec)
	var off []int
	for _, f := range frames {
		a, b := f.p[0], f.p[1]
		if a.anim == 0 && a.ms == 0 || b.ms == 0 || f.ms-max(a.ms, b.ms) > 5 || a.y != recGround || b.y != recGround {
			continue
		}
		cam := words(t, filepath.Join(rec, f.name+".cam"))
		mid := (a.x+b.x)/2 - 160
		if len(cam) > 6 && cam[6] == 0 && mid > 8 && mid < 312 {
			off = append(off, int(math.Abs(float64(int(int16(cam[3]))-mid))))
		}
	}
	sort.Ints(off)
	if len(off) < 20 {
		t.Skip("too few frames")
	}
	if m := off[len(off)/2]; m > 6 {
		t.Errorf("the camera is %d px off the middle in half of %d frames", m, len(off))
	}
}

// slowRun plays the ticks left of an attack after its hit the way the game
// counts them (0x416450): a freeze of pause, and slow ticks of half speed.
func slowRun(left, pause, slow int) int {
	hold, n := pause, 0
	for left > 0 && n < 900 {
		n++
		if hold > 0 {
			hold--
		}
		if slow > 0 {
			hold += slow & 1
			slow--
		}
		if hold == 0 {
			left--
		}
	}
	return n
}

// Slow motion: how long an attack that hits really lasts. Without the slow
// ticks of bodies.go the same sum comes out a third short.
func TestRecordedHitsSlowTheMatch(t *testing.T) {
	game, rec := gameDirs(t)
	states, _ := loadRecording(t, rec)
	chars := recordedChars(t, game)
	var slow, plain []float64
	for i := range states {
		a, d := states[i], states[1-i]
		for k := 0; k+1 < len(a); k++ {
			s, next := a[k], a[k+1]
			ch := chars[s.ch]
			// Ground attacks that run to their end, not cancelled or thrown.
			if ch == nil || s.kind != 1 || s.id >= 0x25 || s.y != recGround || next.y != recGround || next.kind != 0 {
				continue
			}
			for j := 1; j < len(d); j++ {
				v := d[j]
				if v.ms <= s.ms || v.ms >= next.ms || v.kind != 3 || d[j-1].kind == 3 || v.id < 1 || v.id > 9 {
					continue // only the plain reactions: standing, low, crouching
				}
				at, tick, total, power := ticks(v.ms-s.ms), 0, 0, 0
				for _, fr := range ch.Ply.Anims[s.anim].Frames {
					total += fr.Time + 1
				}
				for _, fr := range ch.Ply.Anims[s.anim].Frames {
					for _, b := range fr.Boxes {
						if b.Hits() && tick <= at+2 {
							power = max(power, int(b.Attr&0x7f)/2)
						}
					}
					tick += fr.Time + 1
				}
				pause := exeWord(ch.Exe, hitReactionVA+16*uint32(v.id))
				got := float64(ticks(next.ms - s.ms))
				slow = append(slow, float64(at+slowRun(total-at, pause, hitSlowTicks(ch.Exe, power, false)))/got)
				plain = append(plain, float64(at+slowRun(total-at, pause, 0))/got)
				break
			}
		}
	}
	if len(slow) < 10 {
		t.Fatalf("only %d recorded hits", len(slow))
	}
	sort.Float64s(slow)
	sort.Float64s(plain)
	t.Logf("%d hits: computed/recorded %.2f with slow motion, %.2f without", len(slow), slow[len(slow)/2], plain[len(plain)/2])
	if m := slow[len(slow)/2]; m < .92 || m > 1.08 {
		t.Errorf("attacks that hit last %.2f of the recorded time", m)
	}
}

// Chains: strong slash straight into the dash slash, as recorded, must be
// inside the frames samgen lets a special start from.
func TestRecordedChain(t *testing.T) {
	game, rec := gameDirs(t)
	states, _ := loadRecording(t, rec)
	ch := recordedChars(t, game)[5]
	found := false
	for k := 1; k < len(states[0]); k++ {
		a, b := states[0][k-1], states[0][k]
		if a.kind != 1 || b.kind != 1 || a.id != 0x0b || b.id < 0x2f || b.id > 0x31 {
			continue
		}
		found = true
		cancel := false
		for _, fr := range ch.Ply.Anims[a.anim].Frames {
			cancel = cancel || fr.Flags&cancelFlag != 0
		}
		if !cancel {
			t.Errorf("animation %d was cancelled at %d ms but has no cancel frame", a.anim, b.ms)
		}
	}
	if !found {
		t.Error("no strong slash into dash slash in the recording")
	}
}
