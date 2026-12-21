// o3s-web.test.mjs checks o3s-web.js under Node's test runner, on ZenFS's IndexedDB backend over fake-indexeddb, the
// fs a page keeps its home in. node --test takes it after npm ci in this folder.

import "fake-indexeddb/auto";

import assert from "node:assert/strict";
import * as nodeFs from "node:fs";
import { test } from "node:test";

import { configure, fs, umount } from "@zenfs/core";
import { IndexedDB } from "@zenfs/dom";

import { mount } from "../o3s-web.js";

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
