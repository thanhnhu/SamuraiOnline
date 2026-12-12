// Pre-analysis options for SAMURAI2.EXE: let Ghidra look for code in
// undefined regions of .text, where most of the translated 68000 code lives.
//@category Samurai

import ghidra.app.script.GhidraScript;

public class EnableAggressiveFinder extends GhidraScript {
	@Override
	public void run() throws Exception {
		setAnalysisOption(currentProgram, "Aggressive Instruction Finder", "true");
		// The translated routines share no calling convention; parameter
		// recovery only slows analysis down.
		setAnalysisOption(currentProgram, "Decompiler Parameter ID", "false");
	}
}
