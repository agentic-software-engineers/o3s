// o3s-web.test.mjs checks o3s-web.js under Node's test runner, on ZenFS's IndexedDB backend over fake-indexeddb, the
// fs a page keeps its home in. node --test takes it after npm ci in this folder.

import "fake-indexeddb/auto";

import assert from "node:assert/strict";
import * as nodeFs from "node:fs";
import { test } from "node:test";

import { configure, fs, InMemory, umount } from "@zenfs/core";
import { IndexedDB } from "@zenfs/dom";

import { mount, run } from "../o3s-web.js";

// emptyBuild is the smallest build WebAssembly compiles, its magic number and its version alone.
const emptyBuild = new Uint8Array([0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00]);

// started runs run on the fs given with a Go that keeps the environment the build starts with and offers its API at
// once, and puts the page's own globals back once the test ends.
async function started(t, files) {
	const page = { fs: globalThis.fs, path: globalThis.path, process: globalThis.process };
	let env;
	globalThis.Go = class {
		importObject = {};
		run() {
			env = this.env;
			globalThis.o3s = {};
			return new Promise(() => {});
		}
	};
	t.after(() => {
		Object.assign(globalThis, page);
		delete globalThis.Go;
		delete globalThis.o3s;
	});
	const build = new Response(emptyBuild, { headers: { "Content-Type": "application/wasm" } });

	await run(files, build, "/home/user", "");

	return env;
}

// mounted puts the fs given in place as mount does, and puts the page's own globals back once the test ends.
function mounted(t, files, cwd) {
	const page = { fs: globalThis.fs, path: globalThis.path, process: globalThis.process };
	t.after(() => Object.assign(globalThis, page));
	return mount(files, cwd);
}

// The build changes into a folder the page wrote before it loaded its IndexedDB store again.
test("the build changes into a folder of a store loaded cold", async (t) => {
	const store = { backend: IndexedDB, storeName: "cold" };
	await configure({ mounts: { "/": store } });
	fs.mkdirSync("/home/user/project", { recursive: true });
	await umount("/");
	await configure({ mounts: { "/": store } });
	mounted(t, fs, "/home/user");

	globalThis.process.chdir("project");

	assert.equal(globalThis.process.cwd(), "/home/user/project");
});

// The build's last line reaches the console once the build is done, though it ends without a newline.
test("the build's last line reaches the console without its newline", (t) => {
	const printed = t.mock.method(console, "log", () => {});
	const { flush } = mounted(t, nodeFs, "/");
	const encoder = new TextEncoder();

	globalThis.fs.writeSync(1, encoder.encode("whole\nopen"));
	const beforeFlush = printed.mock.calls.map((call) => call.arguments[0]);
	flush();

	assert.deepEqual(beforeFlush, ["whole"]);
	assert.deepEqual(
		printed.mock.calls.map((call) => call.arguments[0]),
		["whole", "open"],
	);
});

// The build keeps its temp files in a folder run makes on the page's fs, which holds no /tmp of its own.
test("the build keeps its temp files in a folder on the page's fs", async (t) => {
	await configure({ mounts: { "/": InMemory } });

	const env = await started(t, fs);

	assert.ok(env.TMPDIR, "TMPDIR is unset");
	assert.ok(fs.statSync(env.TMPDIR).isDirectory());
});
