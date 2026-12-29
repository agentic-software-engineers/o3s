// o3s-web.js runs o3s-web.wasm.gz in a page on the files the page keeps, such as a ZenFS fs over IndexedDB.
//
// Go's js build reads and writes files through a Node-style fs, process and path on globalThis, which it reads once as
// it starts. mount puts them in place on the fs the page hands over, and run mounts them, starts the build and hands
// back the API it offers on globalThis.o3s. The page loads wasm_exec.js before it calls run.
//
// Go's build changes its working folder through a call that answers at once, so the fs answers statSync for every
// folder it holds from the moment the page hands it over. An fs over an async store, such as ZenFS's IndexedDB, does
// so once its configure step resolves, as that step reads the store's folders into memory.

// firstFile is the first descriptor of a file the page's fs opens, as the build keeps 0, 1 and 2 for its streams.
const firstFile = 3;

// firstFolder is the first descriptor of a folder the build opens to read, well apart from those of files.
const firstFolder = 1 << 24;

// The build's standard output and error, which go to the page's console.
const stdout = 1;
const stderr = 2;

// fileCalls are the calls of the fs the build hands a descriptor as their first argument.
const fileCalls = ["close", "fchmod", "fchown", "fstat", "fsync", "ftruncate", "read", "write"];

// folderCalls answer the calls on an open folder through the folder's path, as the page's fs opens files alone.
const folderCalls = {
	close: (fs, path, callback) => callback(null),
	fchmod: (fs, path, mode, callback) => fs.chmod(path, mode, callback),
	fchown: (fs, path, uid, gid, callback) => fs.chown(path, uid, gid, callback),
	fstat: (fs, path, callback) => fs.stat(path, callback),
	fsync: (fs, path, callback) => callback(null),
};

// pathCalls are the calls of the fs the build hands a path, by the places of the arguments that name a path, which
// go to the page's fs resolved against the build's working folder, as Node resolves them. A link's target stays as
// the build names it.
const pathCalls = {
	chmod: [0],
	chown: [0],
	lchown: [0],
	link: [0, 1],
	lstat: [0],
	mkdir: [0],
	readdir: [0],
	readlink: [0],
	rename: [0, 1],
	rmdir: [0],
	stat: [0],
	symlink: [1],
	truncate: [0],
	unlink: [0],
	utimes: [0],
};

// errno builds the error a Node-style fs fails with, which the build reads by its code.
function errno(code, message) {
	const err = new Error(`${code}: ${message}`);
	err.code = code;
	return err;
}

// resolve joins path segments onto the folder given, the way Node's path.resolve does for POSIX paths.
function resolve(cwd, ...segments) {
	const parts = [];
	// Read the folder and then every segment, starting over at an absolute one
	for (const segment of [cwd, ...segments]) {
		// Start over at an absolute segment
		if (segment.startsWith("/")) {
			parts.length = 0;
		}
		// Walk each name of the segment
		for (const name of segment.split("/")) {
			// Step up a folder for "..", and skip the names that stay in place
			if (name === "..") {
				parts.pop();
			} else if (name !== "" && name !== ".") {
				parts.push(name);
			}
		}
	}
	return "/" + parts.join("/");
}

// consoleStream writes what the build prints on a stream to the page's console, one whole line at a time, and flush
// prints the last line once the build is done, whole or not.
function consoleStream(print) {
	const decoder = new TextDecoder("utf-8");
	let pending = "";
	return {
		write(bytes) {
			pending += decoder.decode(bytes, { stream: true });
			const end = pending.lastIndexOf("\n");
			// Print every line that is whole, and keep the rest until it ends
			if (end !== -1) {
				print(pending.substring(0, end));
				pending = pending.substring(end + 1);
			}
			return bytes.length;
		},
		flush() {
			pending += decoder.decode();
			// Print the line the build left open
			if (pending !== "") {
				print(pending);
				pending = "";
			}
		},
	};
}

// mount puts the page's fs in place for the build, with the process and the path the build reads beside it, and the
// folder given as the build's working folder. It hands back flush, which prints the last line of each of the build's
// streams once the build is done.
export function mount(fs, cwd = "/") {
	let workingFolder = cwd;
	const streams = { [stdout]: consoleStream(console.log), [stderr]: consoleStream(console.error) };
	const adapted = {
		constants: fs.constants,
		// writeSync prints what the build's runtime writes on its streams, as a panic does
		writeSync(fd, bytes) {
			// Refuse a descriptor other than the streams, which the runtime alone writes this way
			if (!(fd in streams)) {
				throw errno("EBADF", "bad file descriptor");
			}
			return streams[fd].write(bytes);
		},
	};
	// Pass each call on a path to the page's fs, its paths resolved against the working folder
	for (const [name, places] of Object.entries(pathCalls)) {
		adapted[name] = (...args) => {
			// Resolve the arguments that name a path, and pass the others on as they are
			const resolved = args.map((arg, i) => (places.includes(i) ? resolve(workingFolder, arg) : arg));
			fs[name](...resolved);
		};
	}
	const folders = new Map();
	let nextFolder = firstFolder;
	// Pass each call on a file to the page's fs, under the descriptor the page's fs gave it
	for (const name of fileCalls) {
		adapted[name] = (fd, ...args) => {
			const callback = args.at(-1);
			// Print a write to a stream on the console
			if (name === "write" && fd in streams) {
				const [bytes, offset, length] = args;
				callback(null, streams[fd].write(bytes.subarray(offset, offset + length)));
				return;
			}
			// Answer a call on an open folder through its path, and let go of the folder once it closes
			if (folders.has(fd)) {
				const path = folders.get(fd);
				// Forget a folder the build closes
				if (name === "close") {
					folders.delete(fd);
				}
				// Refuse to read, write or truncate a folder, as Node does
				if (!(name in folderCalls)) {
					callback(errno("EISDIR", `illegal operation on a directory, ${name}`));
					return;
				}
				folderCalls[name](fs, path, ...args);
				return;
			}
			// Refuse any other call on a stream, which the page's fs knows nothing of
			if (fd < firstFile) {
				callback(errno("EBADF", "bad file descriptor"));
				return;
			}
			fs[name](fd - firstFile, ...args);
		};
	}
	const writes = fs.constants.O_WRONLY | fs.constants.O_RDWR | fs.constants.O_CREAT | fs.constants.O_TRUNC;
	adapted.open = (name, flags, mode, callback) => {
		const path = resolve(workingFolder, name);
		fs.stat(path, (err, stats) => {
			// Open a folder to read it, as Node does and the page's fs leaves to the build
			if (!err && stats.isDirectory() && (flags & writes) === 0) {
				const fd = nextFolder++;
				folders.set(fd, path);
				callback(null, fd);
				return;
			}
			// Hand back the failure alone, or the file under a descriptor apart from the streams
			fs.open(path, flags, mode, (err, fd) => callback(err, err ? undefined : fd + firstFile));
		});
	};

	globalThis.fs = adapted;
	globalThis.path = { resolve: (...segments) => resolve(workingFolder, ...segments) };
	globalThis.process = {
		pid: -1,
		ppid: -1,
		getuid: () => -1,
		getgid: () => -1,
		geteuid: () => -1,
		getegid: () => -1,
		getgroups: () => [],
		umask: () => 0o022,
		cwd: () => workingFolder,
		chdir(path) {
			const folder = resolve(workingFolder, path);
			// Refuse a folder the page's fs lacks, as a change to a missing folder fails
			if (!fs.statSync(folder).isDirectory()) {
				throw errno("ENOTDIR", `not a directory, chdir '${folder}'`);
			}
			workingFolder = folder;
		},
	};
	return {
		flush() {
			// Print the last line of every stream
			for (const stream of Object.values(streams)) {
				stream.flush();
			}
		},
	};
}

// pageStores is the address of the snapshot of the feature stores the page's site serves, below /stores/ on its own
// origin, and empty outside a page.
function pageStores() {
	return globalThis.location ? new URL("/stores/", globalThis.location.href).href : "";
}

// tempFolder is the folder on the page's fs the build keeps its temp files in, the one Go names on Unix.
const tempFolder = "/tmp";

// gzipMagic are the first bytes of every gzip stream, which tell a gzipped build from a plain one.
const gzipMagic = [0x1f, 0x8b];

// loadable hands back the build at the URL, or in the response given, as WebAssembly.instantiateStreaming takes it,
// unpacking a gzipped build on its way in. It tells a gzipped build by its own first bytes, so a host that serves the
// gzipped file with Content-Encoding: gzip, which fetch already unpacks, hands over a plain build that starts as it is.
export async function loadable(wasm) {
	// Fetch a build the page names by its URL, and take a response the page fetched itself as it is
	const response = await (typeof wasm === "string" || wasm instanceof URL ? fetch(wasm) : wasm);
	// Stop on a build the server refuses, naming its status
	if (!response.ok) {
		throw new Error(`${response.url || "the build"} failed to load with status ${response.status}`);
	}
	const reader = response.body.getReader();
	let head = new Uint8Array(0);
	// Read until the head holds the bytes that tell a gzipped build, or the body ends
	while (head.length < gzipMagic.length) {
		const { done, value } = await reader.read();
		// Keep a body shorter than the bytes that tell a gzipped build as it is
		if (done) {
			break;
		}
		const joined = new Uint8Array(head.length + value.length);
		joined.set(head);
		joined.set(value, head.length);
		head = joined;
	}
	const body = new ReadableStream({
		start(controller) {
			controller.enqueue(head);
		},
		async pull(controller) {
			const { done, value } = await reader.read();
			// Close the body once the response ends, and pass each chunk on until then
			if (done) {
				controller.close();
			} else {
				controller.enqueue(value);
			}
		},
		cancel(reason) {
			return reader.cancel(reason);
		},
	});
	const gzipped = gzipMagic.every((byte, i) => head[i] === byte);
	// Unpack a gzipped build, and pass a plain one on as it is
	const build = gzipped ? body.pipeThrough(new DecompressionStream("gzip")) : body;
	return new Response(build, { headers: { "Content-Type": "application/wasm" } });
}

// run mounts the page's fs, starts the build from the response or the URL given with the home folder given, the menu
// reading the feature stores from the snapshot at the address given, and hands back the API it offers once it is
// ready.
export async function run(fs, wasm, home = "/home/o3s", stores = pageStores()) {
	// Make the home folder and the temp folder, and stop on a failure to make either
	for (const folder of [home, tempFolder]) {
		await new Promise((made, failed) => fs.mkdir(folder, { recursive: true }, (err) => (err ? failed(err) : made())));
	}
	const { flush } = mount(fs, home);
	const go = new globalThis.Go();
	go.env = { HOME: home, TMPDIR: tempFolder };
	// Point the menu at the snapshot of the feature stores, where there is one
	if (stores) {
		go.env.O3S_STORE_SNAPSHOT = String(stores);
	}
	const { instance } = await WebAssembly.instantiateStreaming(loadable(wasm), go.importObject);
	const exited = go.run(instance).finally(flush);
	// Wait until the build offers its API, or ends without one
	while (!globalThis.o3s) {
		const ended = await Promise.race([exited.then(() => true), new Promise((done) => setTimeout(done, 0, false))]);
		// Name a build that ended before it offered the API
		if (ended) {
			throw new Error("o3s-web.wasm ended before it offered its API");
		}
	}
	return globalThis.o3s;
}
