package main

// Rect returns the box corners relative to the character's axis, y down,
// for a character facing right (object +0x7F == 0).
//
// From the collision routine FUN_004712b0 and its helpers 0x471434 /
// 0x4714D5 / 0x471062: each of the four bytes is sign-extended and shifted
// left by two, giving left = 4a, width = 4b, top = 4c, height = 4d. The
// object's x (+0x4E) and y (+0x50) are added, and a box overlaps another when
// the gap between the two left edges is smaller than the width of the
// leftmost box (likewise for y). Facing left mirrors x to -(4a + 4b).
func (b Box) Rect() (x1, y1, x2, y2 int) {
	a, w, c, h := 4*int(b.A), 4*int(b.B), 4*int(b.C), 4*int(b.D)
	return a, c, a + w, c + h
}

// Damage is the low seven bits of the attribute's first byte - 22 for a quick
// slash, 42-44 for a strong slash, 12 for a quick kick. A box with damage 0
// (attribute 0x4080 throughout) is the proximity box that makes the opponent
// start guarding; it never hits.
func (b Box) Damage() int { return int(b.Attr & 0x7f) }

func (b Box) Hits() bool { return b.Attack && b.Damage() > 0 }

// IkemenDamage scales the game's damage to Ikemen's 1000-point life bar.
// Samurai Shodown II's bar holds 128 units, and a hit takes half the box's
// number (0x471F5E); damage.go has the rest of the rule.
func (b Box) IkemenDamage() int { return b.Damage() / 2 * 1000 / lifeFull }
