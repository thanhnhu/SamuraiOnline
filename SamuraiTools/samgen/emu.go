package main

import (
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/arch/x86/x86asm"
)

// A small interpreter for the translated 68000 code in SAMURAI2.EXE, enough
// to run an object's handlers for a few ticks and watch what they write. The
// translation keeps the 68000 registers in memory (D0-D7 at 0x614DA0, A0-A7
// at 0x614DC0, A6 = current object) and only uses a narrow set of x86
// instructions on them, so the interpreter covers that set and stops on
// anything else.
//
// Memory reads fall back to GAME1.PRG at its load address and then to the
// executable image; other RAM reads as zero. Calls can
// be replaced by Go functions (stubs) - the animation interpreter, collision,
// sound and task management are, as samgen has its own model of those.

const (
	game1VA = 0x500d60 // where GAME1.PRG is loaded; many "empty" tables are in it
	regD0   = 0x614da0
	regA0   = 0x614dc0
	regA1   = 0x614dc4
	regA6   = 0x614dd8
	emuStop = 0xfffffff0 // return address that ends a run
)

var errEmuStop = errors.New("stopped")

type emuStub func(m *Emu) error

type Emu struct {
	exe   *Exe
	game1 []byte // GAME1.PRG, which the game loads at game1VA
	mem   map[uint32]byte
	reg   [8]uint32 // EAX ECX EDX EBX ESP EBP ESI EDI
	cf    bool
	zf    bool
	sf    bool
	of    bool
	eip   uint32
	stubs map[uint32]emuStub
	steps int
	depth int
	// Budget is the number of instructions a Run may execute.
	Budget int
	// OnWrite, when set, is told about every memory write.
	OnWrite func(addr uint32, size int, val uint32)
}

func NewEmu(e *Exe) *Emu {
	m := &Emu{exe: e, mem: map[uint32]byte{}, stubs: map[uint32]emuStub{}, Budget: 200000}
	m.reg[4] = 0x7f0000
	return m
}

func (m *Emu) Stub(addr uint32, f emuStub) { m.stubs[addr] = f }

func (m *Emu) Read(a uint32, n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		b, ok := m.mem[a+uint32(i)]
		if !ok {
			at := a + uint32(i)
			if at >= game1VA && at-game1VA < uint32(len(m.game1)) {
				b = m.game1[at-game1VA]
			} else if img := m.exe.Bytes(at, 1); img != nil {
				b = img[0]
			}
		}
		v |= uint32(b) << (8 * i)
	}
	return v
}

func (m *Emu) Write(a uint32, n int, v uint32) {
	for i := 0; i < n; i++ {
		m.mem[a+uint32(i)] = byte(v >> (8 * i))
	}
	if m.OnWrite != nil {
		m.OnWrite(a, n, v)
	}
}

func (m *Emu) R8(a uint32) uint32  { return m.Read(a, 1) }
func (m *Emu) R16(a uint32) uint32 { return m.Read(a, 2) }
func (m *Emu) R32(a uint32) uint32 { return m.Read(a, 4) }

func (m *Emu) push(v uint32) { m.reg[4] -= 4; m.Write(m.reg[4], 4, v) }
func (m *Emu) pop() uint32   { v := m.R32(m.reg[4]); m.reg[4] += 4; return v }

// Call runs the code at addr until it returns. Stubs at addr itself apply.
// Call runs the code at addr until it returns. Stubs at addr itself apply.
// The instruction budget counts from the outermost Call.
func (m *Emu) Call(addr uint32) error {
	if m.depth == 0 {
		m.steps = 0
	}
	m.depth++
	defer func() { m.depth-- }()
	if s, ok := m.stubs[addr]; ok {
		return s(m)
	}
	m.push(emuStop)
	m.eip = addr
	for m.eip != emuStop {
		if m.steps++; m.steps > m.Budget {
			return fmt.Errorf("instruction budget exhausted at 0x%X", m.eip)
		}
		if err := m.step(); err != nil {
			return err
		}
	}
	return nil
}

func regIndex(r x86asm.Reg) (idx int, size int, shift uint) {
	switch {
	case r >= x86asm.EAX && r <= x86asm.EDI:
		return int(r - x86asm.EAX), 4, 0
	case r >= x86asm.AX && r <= x86asm.DI:
		return int(r - x86asm.AX), 2, 0
	case r >= x86asm.AL && r <= x86asm.BL:
		return int(r - x86asm.AL), 1, 0
	case r >= x86asm.AH && r <= x86asm.BH:
		return int(r - x86asm.AH), 1, 8
	}
	return -1, 0, 0
}

func (m *Emu) getReg(r x86asm.Reg) uint32 {
	i, n, sh := regIndex(r)
	if i < 0 {
		return 0
	}
	return (m.reg[i] >> sh) & mask(n)
}

func (m *Emu) setReg(r x86asm.Reg, v uint32) {
	i, n, sh := regIndex(r)
	if i < 0 {
		return
	}
	mk := mask(n) << sh
	m.reg[i] = m.reg[i]&^mk | (v<<sh)&mk
}

func mask(n int) uint32 {
	if n >= 4 {
		return 0xffffffff
	}
	return 1<<(8*uint(n)) - 1
}

func (m *Emu) addr(a x86asm.Mem) uint32 {
	v := uint32(a.Disp)
	if a.Base != 0 {
		v += m.getReg(a.Base)
	}
	if a.Index != 0 {
		v += m.getReg(a.Index) * uint32(a.Scale)
	}
	return v
}

// operand size in bytes for argument i.
func argSize(inst *x86asm.Inst, i int) int {
	switch a := inst.Args[i].(type) {
	case x86asm.Reg:
		_, n, _ := regIndex(a)
		return n
	case x86asm.Mem:
		if inst.MemBytes > 0 {
			return inst.MemBytes
		}
	}
	if inst.DataSize > 0 {
		return inst.DataSize / 8
	}
	return 4
}

func (m *Emu) get(inst *x86asm.Inst, i int) uint32 {
	switch a := inst.Args[i].(type) {
	case x86asm.Reg:
		return m.getReg(a)
	case x86asm.Mem:
		return m.Read(m.addr(a), argSize(inst, i))
	case x86asm.Imm:
		return uint32(int32(a))
	}
	return 0
}

func (m *Emu) set(inst *x86asm.Inst, i int, v uint32) {
	switch a := inst.Args[i].(type) {
	case x86asm.Reg:
		m.setReg(a, v)
	case x86asm.Mem:
		m.Write(m.addr(a), argSize(inst, i), v)
	}
}

func (m *Emu) flagsLogic(v uint32, n int) {
	v &= mask(n)
	m.cf, m.of = false, false
	m.zf = v == 0
	m.sf = v>>(8*uint(n)-1)&1 != 0
}

func (m *Emu) add(a, b uint32, carry bool, n int) uint32 {
	mk := mask(n)
	c := uint64(0)
	if carry {
		c = 1
	}
	full := uint64(a&mk) + uint64(b&mk) + c
	r := uint32(full) & mk
	top := uint(8*n - 1)
	m.cf = full>>uint(8*n) != 0
	m.of = (^(a^b)&(a^r))>>top&1 != 0
	m.zf = r == 0
	m.sf = r>>top&1 != 0
	return r
}

func (m *Emu) sub(a, b uint32, borrow bool, n int) uint32 {
	mk := mask(n)
	c := uint64(0)
	if borrow {
		c = 1
	}
	r := uint32(uint64(a&mk)-uint64(b&mk)-c) & mk
	top := uint(8*n - 1)
	m.cf = uint64(a&mk) < uint64(b&mk)+c
	m.of = ((a^b)&(a^r))>>top&1 != 0
	m.zf = r == 0
	m.sf = r>>top&1 != 0
	return r
}

func signExt(v uint32, n int) int32 {
	switch n {
	case 1:
		return int32(int8(v))
	case 2:
		return int32(int16(v))
	}
	return int32(v)
}

func (m *Emu) cond(op x86asm.Op) (bool, bool) {
	switch op {
	case x86asm.JE:
		return m.zf, true
	case x86asm.JNE:
		return !m.zf, true
	case x86asm.JB:
		return m.cf, true
	case x86asm.JAE:
		return !m.cf, true
	case x86asm.JBE:
		return m.cf || m.zf, true
	case x86asm.JA:
		return !m.cf && !m.zf, true
	case x86asm.JS:
		return m.sf, true
	case x86asm.JNS:
		return !m.sf, true
	case x86asm.JO:
		return m.of, true
	case x86asm.JNO:
		return !m.of, true
	case x86asm.JL:
		return m.sf != m.of, true
	case x86asm.JGE:
		return m.sf == m.of, true
	case x86asm.JLE:
		return m.zf || m.sf != m.of, true
	case x86asm.JG:
		return !m.zf && m.sf == m.of, true
	}
	return false, false
}

func (m *Emu) flagsWord() uint32 {
	var f uint32
	if m.cf {
		f |= 1
	}
	if m.zf {
		f |= 0x40
	}
	if m.sf {
		f |= 0x80
	}
	if m.of {
		f |= 0x800
	}
	return f
}

func (m *Emu) setFlagsWord(f uint32) {
	m.cf, m.zf, m.sf, m.of = f&1 != 0, f&0x40 != 0, f&0x80 != 0, f&0x800 != 0
}

func (m *Emu) step() error {
	code := m.exe.Bytes(m.eip, 16)
	if code == nil {
		return fmt.Errorf("execution left the image at 0x%X", m.eip)
	}
	inst, err := x86asm.Decode(code, 32)
	if err != nil {
		return fmt.Errorf("0x%X: %v", m.eip, err)
	}
	next := m.eip + uint32(inst.Len)
	at := m.eip
	m.eip = next
	n := argSize(&inst, 0)
	switch inst.Op {
	case x86asm.NOP:
	case x86asm.MOV:
		m.set(&inst, 0, m.get(&inst, 1))
	case x86asm.MOVSX:
		m.set(&inst, 0, uint32(signExt(m.get(&inst, 1), argSize(&inst, 1))))
	case x86asm.MOVZX:
		m.set(&inst, 0, m.get(&inst, 1))
	case x86asm.LEA:
		m.set(&inst, 0, m.addr(inst.Args[1].(x86asm.Mem)))
	case x86asm.ADD, x86asm.ADC:
		m.set(&inst, 0, m.add(m.get(&inst, 0), m.get(&inst, 1), inst.Op == x86asm.ADC && m.cf, n))
	case x86asm.SUB, x86asm.SBB:
		m.set(&inst, 0, m.sub(m.get(&inst, 0), m.get(&inst, 1), inst.Op == x86asm.SBB && m.cf, n))
	case x86asm.CMP:
		m.sub(m.get(&inst, 0), m.get(&inst, 1), false, n)
	case x86asm.INC, x86asm.DEC:
		c := m.cf
		if inst.Op == x86asm.INC {
			m.set(&inst, 0, m.add(m.get(&inst, 0), 1, false, n))
		} else {
			m.set(&inst, 0, m.sub(m.get(&inst, 0), 1, false, n))
		}
		m.cf = c
	case x86asm.NEG:
		m.set(&inst, 0, m.sub(0, m.get(&inst, 0), false, n))
		m.cf = m.get(&inst, 0) != 0
	case x86asm.NOT:
		m.set(&inst, 0, ^m.get(&inst, 0))
	case x86asm.AND, x86asm.OR, x86asm.XOR, x86asm.TEST:
		a, b := m.get(&inst, 0), m.get(&inst, 1)
		var r uint32
		switch inst.Op {
		case x86asm.AND, x86asm.TEST:
			r = a & b
		case x86asm.OR:
			r = a | b
		case x86asm.XOR:
			r = a ^ b
		}
		m.flagsLogic(r, n)
		if inst.Op != x86asm.TEST {
			m.set(&inst, 0, r)
		}
	case x86asm.SHL, x86asm.SHR, x86asm.SAR, x86asm.ROL, x86asm.ROR, x86asm.RCL, x86asm.RCR:
		cnt := m.get(&inst, 1) & 31
		v := m.get(&inst, 0) & mask(n)
		bits := uint32(8 * n)
		for i := uint32(0); i < cnt; i++ {
			top := v>>(bits-1)&1 != 0
			low := v&1 != 0
			switch inst.Op {
			case x86asm.SHL:
				v, m.cf = v<<1, top
			case x86asm.SHR:
				v, m.cf = v>>1, low
			case x86asm.SAR:
				v = v >> 1
				if top {
					v |= 1 << (bits - 1)
				}
				m.cf = low
			case x86asm.ROL:
				v = v << 1
				if top {
					v |= 1
				}
				m.cf = top
			case x86asm.ROR:
				v = v >> 1
				if low {
					v |= 1 << (bits - 1)
				}
				m.cf = low
			case x86asm.RCL:
				v = v << 1
				if m.cf {
					v |= 1
				}
				m.cf = top
			case x86asm.RCR:
				v = v >> 1
				if m.cf {
					v |= 1 << (bits - 1)
				}
				m.cf = low
			}
			v &= mask(n)
		}
		if cnt > 0 {
			m.set(&inst, 0, v)
			if inst.Op == x86asm.SHL || inst.Op == x86asm.SHR || inst.Op == x86asm.SAR {
				m.zf = v == 0
				m.sf = v>>(bits-1)&1 != 0
			}
		}
	case x86asm.BT, x86asm.BTS, x86asm.BTR, x86asm.BTC:
		bit := m.get(&inst, 1)
		var a uint32
		var size int
		mem, isMem := inst.Args[0].(x86asm.Mem)
		if isMem {
			a = m.addr(mem) + uint32(int32(bit)>>3)
			bit &= 7
			size = 1
		} else {
			bit &= uint32(8*n - 1)
		}
		var v uint32
		if isMem {
			v = m.Read(a, size)
		} else {
			v = m.get(&inst, 0)
		}
		m.cf = v>>bit&1 != 0
		switch inst.Op {
		case x86asm.BTS:
			v |= 1 << bit
		case x86asm.BTR:
			v &^= 1 << bit
		case x86asm.BTC:
			v ^= 1 << bit
		}
		if inst.Op != x86asm.BT {
			if isMem {
				m.Write(a, size, v)
			} else {
				m.set(&inst, 0, v)
			}
		}
	case x86asm.PUSH:
		m.push(m.get(&inst, 0))
	case x86asm.POP:
		m.set(&inst, 0, m.pop())
	case x86asm.PUSHFD:
		m.push(m.flagsWord())
	case x86asm.POPFD:
		m.setFlagsWord(m.pop())
	case x86asm.IMUL, x86asm.MUL:
		signed := inst.Op == x86asm.IMUL
		if len(inst.Args) < 2 || inst.Args[1] == nil { // one operand: accumulator form
			src := m.get(&inst, 0)
			switch n {
			case 1:
				a, b := m.getReg(x86asm.AL), src&0xff
				r := a * b
				if signed {
					r = uint32(int32(int8(a)) * int32(int8(b)))
				}
				m.setReg(x86asm.AX, r)
			case 2:
				a, b := m.getReg(x86asm.AX), src&0xffff
				r := a * b
				if signed {
					r = uint32(int32(int16(a)) * int32(int16(b)))
				}
				m.setReg(x86asm.AX, r)
				m.setReg(x86asm.DX, r>>16)
			default:
				a, b := uint64(m.getReg(x86asm.EAX)), uint64(src)
				r := a * b
				if signed {
					r = uint64(int64(int32(a)) * int64(int32(b)))
				}
				m.setReg(x86asm.EAX, uint32(r))
				m.setReg(x86asm.EDX, uint32(r>>32))
			}
			break
		}
		a, b := m.get(&inst, 0), m.get(&inst, 1)
		if len(inst.Args) > 2 && inst.Args[2] != nil {
			a, b = m.get(&inst, 1), m.get(&inst, 2)
		}
		m.set(&inst, 0, uint32(signExt(a, n)*signExt(b, n)))
	case x86asm.STOSB, x86asm.STOSW, x86asm.STOSD, x86asm.MOVSB, x86asm.MOVSW, x86asm.MOVSD:
		size := map[x86asm.Op]int{x86asm.STOSB: 1, x86asm.STOSW: 2, x86asm.STOSD: 4, x86asm.MOVSB: 1, x86asm.MOVSW: 2, x86asm.MOVSD: 4}[inst.Op]
		rep := false
		for _, p := range inst.Prefix {
			if p&0xff == x86asm.PrefixREP&0xff || p&0xff == x86asm.PrefixREPN&0xff {
				rep = true
			}
		}
		count := uint32(1)
		if rep {
			count = m.reg[1]
		}
		for ; count > 0; count-- {
			if inst.Op == x86asm.STOSB || inst.Op == x86asm.STOSW || inst.Op == x86asm.STOSD {
				m.Write(m.reg[7], size, m.reg[0]&mask(size))
			} else {
				m.Write(m.reg[7], size, m.Read(m.reg[6], size))
				m.reg[6] += uint32(size)
			}
			m.reg[7] += uint32(size)
			if rep {
				m.reg[1]--
			}
		}
	case x86asm.LOOP:
		m.reg[1]--
		if m.reg[1] != 0 {
			m.eip = uint32(int64(next) + int64(inst.Args[0].(x86asm.Rel)))
		}
	case x86asm.LODSB, x86asm.LODSW, x86asm.LODSD:
		size := map[x86asm.Op]int{x86asm.LODSB: 1, x86asm.LODSW: 2, x86asm.LODSD: 4}[inst.Op]
		m.setReg(map[int]x86asm.Reg{1: x86asm.AL, 2: x86asm.AX, 4: x86asm.EAX}[size], m.Read(m.reg[6], size))
		m.reg[6] += uint32(size)
	case x86asm.XCHG:
		a, b := m.get(&inst, 0), m.get(&inst, 1)
		m.set(&inst, 0, b)
		m.set(&inst, 1, a)
	case x86asm.CBW:
		m.setReg(x86asm.AX, uint32(int32(int8(m.getReg(x86asm.AL)))))
	case x86asm.CWDE:
		m.setReg(x86asm.EAX, uint32(int32(int16(m.getReg(x86asm.AX)))))
	case x86asm.CALL, x86asm.JMP:
		var target uint32
		switch a := inst.Args[0].(type) {
		case x86asm.Rel:
			target = uint32(int64(next) + int64(a))
		default:
			target = m.get(&inst, 0)
		}
		if s, ok := m.stubs[target]; ok {
			if err := s(m); err != nil {
				return err
			}
			// A stub may run code itself (Call), which moves eip.
			m.eip = next
			if inst.Op == x86asm.JMP {
				m.eip = m.pop()
			}
			return nil
		}
		if inst.Op == x86asm.CALL {
			m.push(next)
		}
		m.eip = target
	case x86asm.RET:
		m.eip = m.pop()
		if len(inst.Args) > 0 && inst.Args[0] != nil {
			m.reg[4] += m.get(&inst, 0)
		}
	default:
		if ok, isJcc := m.cond(inst.Op); isJcc {
			if ok {
				m.eip = uint32(int64(next) + int64(inst.Args[0].(x86asm.Rel)))
			}
			return nil
		}
		return fmt.Errorf("0x%X: unsupported %v", at, inst)
	}
	return nil
}

// u16le reads a little-endian word from b.
func u16le(b []byte) uint16 { return binary.LittleEndian.Uint16(b) }
