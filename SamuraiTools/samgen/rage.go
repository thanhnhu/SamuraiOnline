package main

import (
	"encoding/binary"
	"fmt"
)

// POW gauge and rage, as the game keeps them (0x45DE9B and the hit code):
// each hit taken adds 0x4A5788[character] (a word; plus a round factor at
// 0x770ADA >> 2, zero here; at least 1) to the gauge +0xF0, which fills one
// unit a tick up to 0x20. Full, the character rages for 0x4A57AC[character]
// ticks (+0xB8); a rage special ends it (+0xB8 = 1) and the gauge empties
// when it ends. Damage dealt is scaled (0x46A8C4) by 0x4A58B0[life/16 - 1]
// (0x80 at high life up to 0x99 near death) plus, while raging,
// 0x4A58C0[character], in 128ths.
const (
	powGainVA   = 0x4a5788
	rageTimeVA  = 0x4a57ac
	lifeBonusVA = 0x4a58b0
	rageBonusVA = 0x4a58c0
	powFull     = 0x20
	varPOW      = 50 // gauge, 0..32
	varRage     = 51 // rage ticks left
)

func exeWord(e *Exe, va uint32) int {
	b := e.Bytes(va, 2)
	if b == nil {
		return 0
	}
	return int(int16(binary.LittleEndian.Uint16(b)))
}

// WriteRage writes the gauge, rage and damage scaling (state -2).
func (b *Built) WriteRage(ch *Character) string {
	gain := max(exeWord(ch.Exe, powGainVA+2*uint32(ch.No)), 1)
	ticks := exeWord(ch.Exe, rageTimeVA+2*uint32(ch.No))
	bonus := exeWord(ch.Exe, rageBonusVA+2*uint32(ch.No))
	life := [4]int{}
	for i := range life {
		life[i] = exeWord(ch.Exe, lifeBonusVA+2*uint32(i))
	}
	if ticks <= 0 {
		return ""
	}
	// The first frame of each hit: the shake states of the common hits, the
	// reactions of their own, and being thrown.
	firstHit := fmt.Sprintf("(StateNo = 5000 || StateNo = 5010 || StateNo = 5020 || StateNo = 5030 || StateNo = 5070 || StateNo = [6000, 6255] || StateNo = [%d, %d])", thrownState, thrownState+19)
	l := "(Life * 128 / LifeMax)"
	return WriteHitSlow(ch.Exe, firstHit) + fmt.Sprintf(`; POW gauge and rage (game tables: gain %d per hit, rage %d ticks,
; rage damage +%d/128)
; (state -2 controllers)

[State -2, POW]
type = VarSet
trigger1 = MoveType = H && Time = 0 && var(%[4]d) = 0 && %[6]s
var(%[7]d) = ifelse(var(%[7]d) + %[1]d > %[8]d, %[8]d, var(%[7]d) + %[1]d)

[State -2, Rage]
type = VarSet
trigger1 = var(%[7]d) >= %[8]d && var(%[4]d) = 0
var(%[4]d) = %[2]d

[State -2, RageOver]
type = VarSet
trigger1 = var(%[4]d) = 1
var(%[7]d) = 0

[State -2, RageTick]
type = VarAdd
trigger1 = var(%[4]d) > 0
var(%[4]d) = -1

[State -2, Gauge]
type = PowerSet
trigger1 = 1
value = ifelse(var(%[4]d) > 0, PowerMax, var(%[7]d) * PowerMax / %[8]d)

[State -2, Damage]
type = AttackMulSet
trigger1 = 1
value = (ifelse(%[5]s < 32, %[9]d, ifelse(%[5]s < 48, %[10]d, ifelse(%[5]s < 64, %[11]d, %[12]d))) + ifelse(var(%[4]d) > 0, %[3]d, 0)) / 128.0

`, gain, ticks, bonus, varRage, l, firstHit, varPOW, powFull, life[0], life[1], life[2], life[3])
}
