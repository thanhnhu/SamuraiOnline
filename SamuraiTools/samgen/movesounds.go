package main

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Sounds of moves, read off duels (DuelRun): what the attacker requests on
// each tick of its run, what it requests on the tick it hits (the hit
// sound), and what the opponent says once hit (its voice for that reaction).

type TickSound struct {
	Tick, Code int
}

var duelCache sync.Map // duelKey -> Duel

type duelKey struct {
	ch          *Character
	id, dist, n int
	rage        bool
}

// cachedDuel is DuelRun, remembered: the hit branches and the sounds both
// need the same runs.
func cachedDuel(ch *Character, id, dist, n int, rage bool) (Duel, error) {
	k := duelKey{ch, id, dist, n, rage}
	if v, ok := duelCache.Load(k); ok {
		return v.(Duel), nil
	}
	d, err := DuelRun(ch, id, dist, n, rage)
	if err == nil {
		duelCache.Store(k, d)
	}
	return d, err
}

// firstHit is the nearest hitDistances run that hits, if any.
func firstHit(ch *Character, id int, rage bool) (Duel, bool) {
	for _, dist := range hitDistances {
		d, err := cachedDuel(ch, id, dist, 400, rage)
		if err != nil {
			return Duel{}, false
		}
		if d.Hit >= 0 {
			return d, true
		}
	}
	return Duel{}, false
}

func runSounds(e *Exe, run []ActionTick, from, to int) []TickSound {
	var out []TickSound
	for t := from; t < to && t < len(run); t++ {
		for _, r := range run[t].Sounds {
			if c := SoundCode(e, r); c != 0 {
				out = append(out, TickSound{t - from, c})
			}
		}
	}
	return out
}

// Voices maps a reaction id to what the character says when it gets it.
type Voices map[int][]int

// AddSounds fills in the sounds of the ground moves that start from an
// action id, and returns the voices the character was heard to use.
func AddSounds(ch *Character, moves []Normal) Voices {
	voices := Voices{}
	byState := map[int]int{}
	for i, n := range moves {
		byState[n.State] = i
	}
	for i := range moves {
		n := &moves[i]
		if n.Stance == "A" && !n.Internal {
			// No duel in the air: the sounds are the animation frames' own
			// requests (opcodes 0x08/0x0C), along the move's run.
			n.Sounds = animSounds(ch, n)
			continue
		}
		if n.ActionID == 0 || n.Internal {
			continue
		}
		hit, ok := firstHit(ch, n.ActionID, n.Rage)
		if miss, err := cachedDuel(ch, n.ActionID, 400, 400, n.Rage); err == nil {
			n.Sounds = runSounds(ch.Exe, miss.Run, 0, len(miss.Run))
		}
		if !ok {
			continue
		}
		// The hit sound is requested on the hit tick or the one after.
		for t := hit.Hit; t <= hit.Hit+1 && t < len(hit.Run) && n.HitSound == 0; t++ {
			for _, r := range hit.Run[t].Sounds {
				if c := SoundCode(ch.Exe, r); c != 0 {
					n.HitSound = c
					break
				}
			}
		}
		if len(hit.VictimSounds) > 0 && voices[hit.Reaction] == nil {
			for _, r := range hit.VictimSounds {
				if c := SoundCode(ch.Exe, r); c != 0 {
					voices[hit.Reaction] = append(voices[hit.Reaction], c)
				}
			}
		}
		if n.OnHit != nil {
			if j, ok := byState[n.OnHit.State]; ok {
				moves[j].Sounds = runSounds(ch.Exe, hit.Run, hit.Hit+1, len(hit.Run))
				for k := range moves[j].Sounds {
					moves[j].Sounds[k].Tick++ // the branch starts the tick after the hit
				}
			}
		}
	}
	return voices
}

// collectSounds gathers the samples every move and voice uses and records
// which codes the .snd will hold.
func (b *Built) collectSounds(ch *Character, moves []Normal) []Sample {
	b.sounds = map[int]bool{}
	want := map[int]bool{}
	for _, n := range moves {
		for _, s := range n.Sounds {
			want[s.Code] = true
		}
		if n.HitSound != 0 {
			want[n.HitSound] = true
		}
	}
	for _, v := range ch.Voices {
		for _, c := range v {
			want[c] = true
		}
	}
	if len(want) == 0 || ch.Game == "" {
		return nil
	}
	banks := LoadSoundBanks(ch.Game, ch.Exe, ch.No)
	var out []Sample
	for c := range want {
		if s, ok := banks.Sample(c); ok {
			out = append(out, s)
			b.sounds[c] = true
		}
	}
	return out
}

// hitSound is the HitDef hitsound value for n: the game's own when known.
func (b *Built) hitSound(n Normal) string {
	if n.HitSound != 0 && b.sounds[n.HitSound] {
		g, k := sndKey(n.HitSound)
		return fmt.Sprintf("%d, %d", g, k)
	}
	return "5, 0"
}

// WriteVoices makes the character speak when hit: in the reaction states
// of its own (WriteReactions adds those), and for the basic reactions
// through Ikemen's common hit states, from state -2.
func (b *Built) WriteVoices(ch *Character) string {
	var sb strings.Builder
	var basic []int
	for id := range ch.Voices {
		if _, ok := HitReactionFor(ch, id); ok {
			basic = append(basic, id)
		}
	}
	sort.Ints(basic)
	for _, id := range basic {
		c := ch.Voices[id][0]
		if !b.sounds[c] {
			continue
		}
		g, k := sndKey(c)
		fmt.Fprintf(&sb, `; voice on the common hits (state -2)

[State -2, Voice]
type = PlaySnd
trigger1 = MoveType = H && Time = 0 && StateNo = [5000, 5029]
value = %d, %d
channel = 1

`, g, k)
		break // one voice for the common hits
	}
	return sb.String()
}

// animSounds plays n's animations through, as its run shows them (or one
// after another without a run), and collects the sound requests their
// frames make on their first tick (opcodes 0x08 and 0x0C, 0x419EEC and
// 0x419EC7).
func animSounds(ch *Character, n *Normal) []TickSound {
	var anims []int
	if len(n.Path) > 0 {
		for _, p := range n.Path {
			anims = append(anims, p.Anim)
		}
	} else {
		for _, a := range append([]int{n.Near}, n.Chain...) {
			if a <= 0 || a >= len(ch.Ply.Anims) {
				continue
			}
			for _, f := range ch.Ply.Anims[a].Frames {
				for k := 0; k <= f.Time; k++ {
					anims = append(anims, a)
				}
			}
		}
	}
	var out []TickSound
	cur, frame, timer := -1, 0, 0
	for t, a := range anims {
		if a <= 0 || a >= len(ch.Ply.Anims) || len(ch.Ply.Anims[a].Frames) == 0 {
			cur = -1
			continue
		}
		frames := ch.Ply.Anims[a].Frames
		if a != cur {
			cur, frame, timer = a, 0, 0
		} else if timer++; timer > frames[frame].Time {
			timer = 0
			switch {
			case frame+1 < len(frames):
				frame++
			case frames[frame].Loop:
				frame = 0
			default:
				timer = frames[frame].Time + 1 // held: no new frame
				continue
			}
		}
		if timer != 0 {
			continue
		}
		for _, c := range frames[frame].Calls {
			if code := SoundCode(ch.Exe, c.Arg); code != 0 {
				out = append(out, TickSound{t, code})
			}
		}
	}
	return out
}
