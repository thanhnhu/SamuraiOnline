// Finds the code Ghidra's default analysis misses in SAMURAI2.EXE.
//
// The game logic is 68000 arcade code translated to x86 by hand. Its routines
// rarely call one another: a routine stores the address of the next one into
// the current object (mov dword [edi], 0x450026) and returns, and a scheduler
// later jumps through that pointer. Default analysis follows calls and jumps
// only, so it reaches about 14% of .text.
//
// This script treats every 32-bit immediate or stored constant that lands in
// .text and decodes as a sane instruction as a function entry, disassembles
// it, and repeats until no new entries appear. Pointers kept in .data tables
// are followed the same way.
//
// Run with analyzeHeadless ... -postScript SeedTranslatedCode.java
//@category Samurai

import ghidra.app.cmd.disassemble.DisassembleCommand;
import ghidra.app.cmd.function.CreateFunctionCmd;
import ghidra.app.script.GhidraScript;
import ghidra.program.model.address.*;
import ghidra.program.model.listing.*;
import ghidra.program.model.mem.*;
import ghidra.program.model.scalar.Scalar;
import java.util.*;

public class SeedTranslatedCode extends GhidraScript {

	private static final long TEXT_LO = 0x410000L;
	private static final long TEXT_HI = 0x4e8582L;

	@Override
	public void run() throws Exception {
		Listing listing = currentProgram.getListing();
		Memory mem = currentProgram.getMemory();
		AddressSpace space = currentProgram.getAddressFactory().getDefaultAddressSpace();

		Set<Long> seen = new HashSet<>();
		for (Function f : currentProgram.getFunctionManager().getFunctions(true)) {
			seen.add(f.getEntryPoint().getOffset());
		}

		// Pointers held in initialised data (.data and wkram) are seeds too.
		Deque<Long> work = new ArrayDeque<>();
		for (MemoryBlock b : mem.getBlocks()) {
			String n = b.getName();
			if (!b.isInitialized() || n.equals(".text") || n.equals(".reloc") || n.equals(".rsrc")) {
				continue;
			}
			long start = b.getStart().getOffset();
			long size = b.getSize();
			byte[] buf = new byte[(int) size];
			b.getBytes(b.getStart(), buf);
			for (int i = 0; i + 4 <= buf.length; i += 4) {
				long v = (buf[i] & 0xffL) | (buf[i + 1] & 0xffL) << 8 | (buf[i + 2] & 0xffL) << 16 |
					(buf[i + 3] & 0xffL) << 24;
				if (v >= TEXT_LO && v < TEXT_HI) {
					work.add(v);
				}
			}
		}
		println("seeds from data: " + work.size());

		int round = 0;
		int created = 0;
		while (true) {
			round++;
			// Immediates in every instruction disassembled so far.
			for (Instruction ins : listing.getInstructions(true)) {
				for (int op = 0; op < ins.getNumOperands(); op++) {
					for (Object o : ins.getOpObjects(op)) {
						long v = -1;
						if (o instanceof Scalar) {
							v = ((Scalar) o).getUnsignedValue();
						}
						else if (o instanceof Address) {
							v = ((Address) o).getOffset();
						}
						if (v >= TEXT_LO && v < TEXT_HI) {
							work.add(v);
						}
					}
				}
			}

			int before = created;
			while (!work.isEmpty()) {
				long v = work.poll();
				if (!seen.add(v)) {
					continue;
				}
				if (monitor.isCancelled()) {
					return;
				}
				Address a = space.getAddress(v);
				if (listing.getInstructionAt(a) == null) {
					if (listing.getDefinedDataContaining(a) != null) {
						continue;
					}
					if (listing.getInstructionContaining(a) != null) {
						continue; // middle of an instruction: not an entry
					}
					if (!plausibleEntry(mem, a)) {
						continue;
					}
					DisassembleCommand dis = new DisassembleCommand(a, null, true);
					if (!dis.applyTo(currentProgram, monitor) || listing.getInstructionAt(a) == null) {
						continue;
					}
				}
				if (getFunctionAt(a) == null && getFunctionContaining(a) == null) {
					CreateFunctionCmd cf = new CreateFunctionCmd(a);
					if (cf.applyTo(currentProgram, monitor)) {
						created++;
					}
				}
			}
			println("round " + round + ": created " + (created - before) + " (total " + created + ")");
			if (created == before || round >= 30) {
				break;
			}
		}

		long covered = 0;
		for (Function f : currentProgram.getFunctionManager().getFunctions(true)) {
			for (AddressRange r : f.getBody()) {
				if (r.getMinAddress().getOffset() >= TEXT_LO && r.getMaxAddress().getOffset() < TEXT_HI) {
					covered += r.getLength();
				}
			}
		}
		println(String.format("functions: %d, .text covered by function bodies: %.1f%%",
			currentProgram.getFunctionManager().getFunctionCount(),
			100.0 * covered / (TEXT_HI - TEXT_LO)));
	}

	// Data tables inside .text decode as garbage; reject the obvious cases.
	private boolean plausibleEntry(Memory mem, Address a) {
		try {
			byte[] b = new byte[4];
			mem.getBytes(a, b);
			if (b[0] == 0 && b[1] == 0) {
				return false; // add [eax], al chains: zero fill
			}
			if ((b[0] & 0xff) == 0xff && (b[1] & 0xff) == 0xff) {
				return false;
			}
			return true;
		}
		catch (MemoryAccessException e) {
			return false;
		}
	}
}
