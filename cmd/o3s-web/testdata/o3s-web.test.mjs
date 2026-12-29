// o3s-web.test.mjs checks o3s-web.js under Node's test runner, on ZenFS's IndexedDB backend over fake-indexeddb, the
// fs a page keeps its home in. node --test takes it after npm ci in this folder.

import "fake-indexeddb/auto";

import assert from "node:assert/strict";
import * as nodeFs from "node:fs";
import { createServer } from "node:http";
import { test } from "node:test";
import { gzipSync } from "node:zlib";

import { configure, fs, InMemory, umount } from "@zenfs/core";
import { IndexedDB } from "@zenfs/dom";

import { loadable, mount, run } from "../o3s-web.js";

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

// served serves the build's address with the status, the body and the headers given on a port of the loopback, and
// stops once the test ends.
async function served(t, status, body, headers = {}) {
	const server = createServer((request, response) => {
		response.writeHead(status, headers);
		response.end(body);
	});
	await new Promise((listening) => server.listen(0, "127.0.0.1", listening));
	t.after(() => server.close());
	return `http://127.0.0.1:${server.address().port}/o3s-web.wasm.gz`;
}

// A build the page fetched gzipped starts from its unpacked bytes.
test("a gzipped build starts unpacked", async () => {
	const response = new Response(gzipSync(emptyBuild), { headers: { "Content-Type": "application/gzip" } });

	const { module } = await WebAssembly.instantiateStreaming(loadable(response), {});

	assert.ok(module instanceof WebAssembly.Module);
});

// A build the page fetched as it is starts from its own bytes.
test("a plain build starts as it is", async () => {
	const response = new Response(emptyBuild, { headers: { "Content-Type": "application/wasm" } });

	const { module } = await WebAssembly.instantiateStreaming(loadable(response), {});

	assert.ok(module instanceof WebAssembly.Module);
});

// A gzipped build the server compresses again on its way to the page starts from its unpacked bytes.
test("a gzipped build compressed again in transit starts unpacked", async (t) => {
	const url = await served(t, 200, gzipSync(gzipSync(emptyBuild)), {
		"Content-Encoding": "gzip",
		"Content-Type": "application/gzip",
	});

	const { module } = await WebAssembly.instantiateStreaming(loadable(url), {});

	assert.ok(module instanceof WebAssembly.Module);
});

// A gzipped build its host serves with Content-Encoding: gzip, which fetch unpacks, starts as it arrives.
test("a gzipped build its host serves unpacked starts as it arrives", async (t) => {
	const url = await served(t, 200, gzipSync(emptyBuild), {
		"Content-Encoding": "gzip",
		"Content-Type": "application/wasm",
	});

	const { module } = await WebAssembly.instantiateStreaming(loadable(url), {});

	assert.ok(module instanceof WebAssembly.Module);
});

// A build the server answers with an error status stops the start with that status.
test("a build the server refuses stops the start with its status", async (t) => {
	const url = await served(t, 404, "");

	const loading = loadable(url);

	await assert.rejects(loading, /404/);
});
