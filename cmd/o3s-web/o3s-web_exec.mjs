// o3s-web_exec.mjs runs a js/wasm build under Node on a Node-style fs mounted through o3s-web.js, as a page mounts its
// fs, so the build's tests read and write files the way the page's build does. Run on its own, it mounts Node's own
// fs, and go test takes it through -exec, as in go test -exec "node cmd/o3s-web/o3s-web_exec.mjs". execute runs the
// build on another fs, such as the IndexedDB-backed one under testdata.

import { execFileSync } from "node:child_process";
import * as nodeFs from "node:fs";
import { join } from "node:path";

import { mount } from "./o3s-web.js";

const node = process;

// execute mounts the fs given in the working folder, and runs the build Node names with the arguments it names.
export async function execute(fs) {
	const goroot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
	const { flush } = mount(fs, node.cwd());
	await import(join(goroot, "lib", "wasm", "wasm_exec.js"));

	const go = new globalThis.Go();
	go.argv = node.argv.slice(2);
	go.env = { ...node.env };
	go.exit = (code) => {
		flush();
		node.exit(code);
	};
	const { instance } = await WebAssembly.instantiate(nodeFs.readFileSync(node.argv[2]), go.importObject);
	// Have Go name a build that waits on nothing, as Node ends once no event is pending
	node.on("exit", (code) => {
		// Wake a build that has yet to exit after a clean end
		if (code === 0 && !go.exited) {
			go._pendingEvent = { id: 0 };
			go._resume();
		}
		flush();
	});
	await go.run(instance);
}

// Run the build on Node's own fs when Node runs this file itself
if (import.meta.main) {
	await execute(nodeFs);
}
