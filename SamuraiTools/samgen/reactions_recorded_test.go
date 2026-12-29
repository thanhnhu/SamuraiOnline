package main

import "testing"

// Whoever is hit in the recording must take the pose the HitDef of that
// attack asks for.
func TestRecordedHitPoses(t *testing.T) {
	game, rec := gameDirs(t)
	runs, _ := loadRecording(t, rec)
	chars := recordedChars(t, game)
	checked, wrong := 0, 0
	for v := 0; v < 2; v++ {
		var last recState
		for _, s := range runs[v] {
			fresh := s.kind == 3 && (last.kind != 3 || last.id != s.id)
			last = s
			basic := s.id >= 1 && s.id <= 6 || s.id >= 0x2e && s.id <= 0x30
			if !fresh || !basic {
				continue
			}
			var att recState
			for _, a := range runs[1-v] {
				if a.ms > s.ms {
					break
				}
				att = a
			}
			ch, victim := chars[att.ch], chars[s.ch]
			if att.kind != 1 || ch == nil || victim == nil || att.anim >= len(ch.Ply.Anims) {
				continue
			}
			possible := map[int]bool{}
			for _, f := range ch.Ply.Anims[att.anim].Frames {
				for _, h := range frameHits(ch.Exe, f.Boxes) {
					height, strength := reactionPose(ch, ReactionID(ch, byte(att.id), h.BoxHi))
					anim := 104 + 2*map[string]int{"Light": 0, "Medium": 1, "Hard": 2}[strength]
					if height == "Low" {
						anim += 6
					}
					possible[anim] = true
				}
			}
			if len(possible) == 0 {
				continue // a projectile's hit
			}
			checked++
			// The odd ones are the same poses without the weapon.
			if !possible[s.anim&^1] {
				wrong++
				t.Errorf("%d ms: character %d action %02X anim %d put the victim in anim %d (reaction %02X), samgen in %v",
					s.ms, att.ch, att.id, att.anim, s.anim, s.id, possible)
			}
		}
	}
	t.Logf("%d hits checked, %d wrong", checked, wrong)
	if checked < 10 {
		t.Errorf("only %d hits to check", checked)
	}
}
