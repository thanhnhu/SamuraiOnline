// Prints disassembly for address ranges given as script arguments:
//   <outfile> <start>-<end> [<start>-<end> ...]
// Undisassembled bytes in a range are disassembled first, so this also works
// on code the seeding pass did not reach.
//@category Samurai

import ghidra.app.cmd.disassemble.DisassembleCommand;
import ghidra.app.script.GhidraScript;
import ghidra.program.model.address.*;
import ghidra.program.model.listing.*;
import java.io.*;

public class DumpAsm extends GhidraScript {
	@Override
	public void run() throws Exception {
		String[] args = getScriptArgs();
		AddressSpace sp = currentProgram.getAddressFactory().getDefaultAddressSpace();
		Listing l = currentProgram.getListing();
		try (PrintWriter w = new PrintWriter(new FileWriter(args[0]))) {
			for (int i = 1; i < args.length; i++) {
				String[] se = args[i].split("-");
				Address s = sp.getAddress(Long.decode(se[0]));
				Address e = sp.getAddress(Long.decode(se[1]));
				Address a = s;
				w.println("; ---- " + args[i]);
				while (a.compareTo(e) <= 0) {
					Instruction ins = l.getInstructionAt(a);
					if (ins == null) {
						new DisassembleCommand(a, new AddressSet(a, e), false).applyTo(currentProgram, monitor);
						ins = l.getInstructionAt(a);
					}
					if (ins == null) {
						w.printf("%s  db %02x%n", a, getByte(a) & 0xff);
						a = a.add(1);
						continue;
					}
					Function f = getFunctionAt(a);
					if (f != null) {
						w.println(f.getName() + ":");
					}
					w.printf("%s  %s%n", a, ins);
					a = ins.getMaxAddress().add(1);
				}
			}
		}
	}
}
