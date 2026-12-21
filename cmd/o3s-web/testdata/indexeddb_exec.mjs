// indexeddb_exec.mjs runs a js/wasm build under Node on ZenFS's IndexedDB backend over fake-indexeddb, the fs a page
// keeps its home in, loaded cold as a page loads it again: the build's folder for temporary files is written once, and
// the store is opened anew before the build starts. The module's folder stays on Node's fs, where the tests read the
// files the repository carries. go test takes it through -exec, as in
// go test -exec "node cmd/o3s-web/testdata/indexeddb_exec.mjs", after npm ci in this folder.

import "fake-indexeddb/auto";

import { execFileSync } from "node:child_process";
import * as nodeFs from "node:fs";
import { dirname } from "node:path";

import { configure, fs, Passthrough, umount } from "@zenfs/core";
import { IndexedDB } from "@zenfs/dom";

import { execute } from "../o3s-web_exec.mjs";

// store is the IndexedDB database the home lives in.
const store = { backend: IndexedDB, storeName: "o3s" };

// temp is the folder for temporary files, as Go's build names it.
const temp = process.env.TMPDIR || "/tmp";

// module is the folder of the module the tests belong to.
const module = dirname(execFileSync("go", ["env", "GOMOD"], { encoding: "utf8" }).trim());

await configure({ mounts: { "/": store } });
fs.mkdirSync(temp, { recursive: true });
await umount("/");

await configure({ mounts: { "/": store, [module]: { backend: Passthrough, fs: nodeFs, prefix: module } } });
await execute(fs);
