// Writes one pseudocode file per function, named by entry address, plus an
// index.tsv of entry, size and name. Output directory is the first script
// argument.
//@category Samurai

import ghidra.app.decompiler.*;
import ghidra.app.script.GhidraScript;
import ghidra.program.model.listing.*;
import java.io.*;
import java.nio.charset.StandardCharsets;

public class ExportDecompiled extends GhidraScript {

	@Override
	public void run() throws Exception {
		String[] args = getScriptArgs();
		File out = new File(args.length > 0 ? args[0] : "decompiled");
		File fnDir = new File(out, "functions");
		fnDir.mkdirs();

		DecompInterface di = new DecompInterface();
		DecompileOptions opt = new DecompileOptions();
		di.setOptions(opt);
		di.openProgram(currentProgram);

		try (Writer idx = new OutputStreamWriter(new FileOutputStream(new File(out, "index.tsv")),
			StandardCharsets.UTF_8)) {
			idx.write("entry\tsize\tname\tstatus\n");
			int n = 0;
			for (Function f : currentProgram.getFunctionManager().getFunctions(true)) {
				if (monitor.isCancelled()) {
					break;
				}
				if (f.isExternal() || f.isThunk()) {
					continue;
				}
				String entry = "0x" + Long.toHexString(f.getEntryPoint().getOffset());
				DecompileResults r = di.decompileFunction(f, 60, monitor);
				String status = "ok";
				String code;
				if (r != null && r.getDecompiledFunction() != null) {
					code = r.getDecompiledFunction().getC();
				}
				else {
					status = "failed";
					code = "/* decompile failed: " + (r == null ? "null" : r.getErrorMessage()) + " */\n";
				}
				try (Writer w = new OutputStreamWriter(
					new FileOutputStream(new File(fnDir, entry + ".c")), StandardCharsets.UTF_8)) {
					w.write("// " + f.getName() + " @ " + entry + "\n");
					w.write(code);
				}
				idx.write(entry + "\t" + f.getBody().getNumAddresses() + "\t" + f.getName() + "\t" +
					status + "\n");
				if (++n % 500 == 0) {
					println("decompiled " + n);
				}
			}
			println("decompiled " + n + " functions to " + out);
		}
		di.dispose();
	}
}
