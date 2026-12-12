// dis disassembles a range of SAMURAI2.EXE (debug helper).
package main

import (
	"debug/pe"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/arch/x86/x86asm"
)

func main() {
	f, err := pe.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	from, _ := strconv.ParseUint(os.Args[2], 16, 32)
	to, _ := strconv.ParseUint(os.Args[3], 16, 32)
	base := uint64(f.OptionalHeader.(*pe.OptionalHeader32).ImageBase)
	for _, s := range f.Sections {
		lo := base + uint64(s.VirtualAddress)
		if from < lo || from >= lo+uint64(s.Size) {
			continue
		}
		data, _ := s.Data()
		pc := from
		for pc < to {
			inst, err := x86asm.Decode(data[pc-lo:], 32)
			if err != nil {
				fmt.Printf("%08x  ??\n", pc)
				pc++
				continue
			}
			fmt.Printf("%08x  %s\n", pc, x86asm.IntelSyntax(inst, pc, nil))
			pc += uint64(inst.Len)
		}
	}
}
