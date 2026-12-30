package jsruntime

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

// runScript loads a Node.js script in a directory of its own, runs its verify() and
// returns the console output. verify reports a failure by throwing.
func runScript(t *testing.T, dir, script string) string {
	t.Helper()
	console := &syncBuffer{}
	runtime, err := New(script, Options{NodeJS: true, AllowExec: true, AllowListen: true, BaseDir: dir, Console: console, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if err := runtime.CallVoid("verify"); err != nil {
		t.Fatalf("%v\nconsole: %s", err, console.String())
	}
	return console.String()
}

const assertSource = `
	const assert = (condition, message) => { if (!condition) throw new Error(message); };
	const thrown = (action) => { try { action(); } catch (error) { return error; } throw new Error("nothing was thrown by " + action); };
`

// A missing option is a nil interface in Go. Each of these calls ended the process.
func TestOptionsMayBeLeftOut(t *testing.T) {
	runScript(t, t.TempDir(), assertSource+`
		async function verify() {
			const fs = require("fs"), net = require("net"), http = require("http"), crypto = require("crypto");
			fs.writeFileSync("a.txt", "text", {});
			assert(fs.readFileSync("a.txt", { flag: "r" }).toString() === "text", "readFileSync");
			assert((await fs.promises.readFile("a.txt", {})).toString() === "text", "promises.readFile");
			assert(process.cpuUsage({}).user >= 0, "cpuUsage");
			assert(thrown(() => crypto.randomFill(Buffer.alloc(4))) instanceof TypeError, "randomFill without a callback");
			assert(thrown(() => crypto.randomFillSync(Buffer.alloc(4), 1, Number.MAX_SAFE_INTEGER)).code === "ERR_OUT_OF_RANGE", "randomFillSync range");

			const tcp = net.createServer((socket) => socket.end("hi"));
			await new Promise((resolve) => tcp.listen({ port: 0 }, resolve));
			const greeting = await new Promise((resolve, reject) => {
				const socket = net.connect({ port: tcp.address().port });
				socket.on("data", (chunk) => resolve(chunk.toString()));
				socket.on("error", reject);
			});
			assert(greeting === "hi", "net.connect: " + greeting);
			tcp.close();

			const web = http.createServer((request, response) => {
				if (request.url === "/deleted") delete response.statusCode; else response.statusCode = 42;
				response.end("body");
			});
			await new Promise((resolve) => web.listen({ port: 0 }, resolve));
			for (const path of ["/deleted", "/invalid"]) {
				const answer = await fetch("http://127.0.0.1:" + web.address().port + path);
				assert(answer.status === 500 && await answer.text() === "body", path + " gave " + answer.status);
			}
			web.close();
		}
	`)
}

// A defect in a host function ends the runtime that ran into it, not the process.
func TestHostPanicEndsOnlyTheRuntime(t *testing.T) {
	crashes := make(chan error, 2)
	register := func(_ *Host, registry *require.Registry) {
		registry.RegisterNativeModule("broken", func(vm *goja.Runtime, module *goja.Object) {
			_ = module.Set("exports", func() { var missing *goja.Object; _ = missing.Export() })
		})
	}
	runtime, err := New(`
		const broken = require("broken");
		function crash() { try { broken(); } catch (error) { return "caught"; } }
		function fine() { return true; }
	`, Options{Console: io.Discard, Timeout: 5 * time.Second, ConfigureHost: register, OnCrash: func(err error) { crashes <- err }})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if err := runtime.Call("fine"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"crash", "fine", "crash"} {
		if err := runtime.CallVoid(name); err == nil || !strings.Contains(err.Error(), "crashed") {
			t.Fatalf("%s() = %v, want the crash", name, err)
		}
	}
	select {
	case err := <-crashes:
		if !strings.Contains(err.Error(), "nil pointer") {
			t.Fatalf("OnCrash got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnCrash was not called")
	}
	if len(crashes) != 0 {
		t.Fatal("OnCrash was called again")
	}
}

// The host works with objects and globals that a script can change under its hands.
func TestScriptCannotEndTheProcess(t *testing.T) {
	for name, tt := range map[string]struct {
		script  string
		crashes bool
	}{
		"net server without once()":  {`function verify() { const s = require("net").createServer(); s.once = undefined; s.listen({ port: 0 }, () => {}); }`, true},
		"http server without once()": {`function verify() { const s = require("http").createServer(() => {}); s.once = undefined; s.listen({ port: 0 }, () => {}); }`, true},
		"getter that throws":         {`Object.defineProperty(globalThis, "verify", { get() { throw new Error("no"); } });`, false},
		"getter that never returns":  {`Object.defineProperty(globalThis, "verify", { get() { for (;;) {} } });`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			crashed := make(chan struct{})
			runtime, err := New(tt.script, Options{NodeJS: true, AllowListen: true, BaseDir: t.TempDir(), Console: io.Discard,
				Timeout: 500 * time.Millisecond, OnCrash: func(error) { close(crashed) }})
			if err != nil {
				t.Fatal(err)
			}
			defer runtime.Close()
			if err := runtime.CallVoid("verify"); (err == nil) != tt.crashes {
				t.Errorf("CallVoid = %v", err)
			}
			if tt.crashes {
				select {
				case <-crashed:
				case <-time.After(5 * time.Second):
					t.Error("OnCrash was not called")
				}
			} else if runtime.HasFunction("verify") {
				t.Error("HasFunction = true")
			}
		})
	}
}

// What Go code throws the way a script does is a script error like any other.
func TestHostThrowsOutsideOfAScript(t *testing.T) {
	var host *Host
	console := &syncBuffer{}
	runtime, err := New(`function fine() { return true; }`, Options{Console: console, OnCrash: func(err error) { t.Error(err) },
		ConfigureHost: func(h *Host, _ *require.Registry) { host = h }})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	result := make(chan error, 1)
	host.RunOnLoop(func(vm *goja.Runtime) {
		result <- host.RunJob(vm, "job", func() error { panic(vm.NewTypeError("wrong type")) })
	})
	if err := <-result; err == nil || !strings.Contains(err.Error(), "wrong type") {
		t.Fatalf("RunJob = %v", err)
	}
	if err := runtime.Call("fine"); err != nil {
		t.Fatal(err)
	}
}

// Without the depth limit these take all memory before the time limit ends them.
func TestEndlessRecursionFails(t *testing.T) {
	runtime, err := New(`
		function plain() { return plain(); }
		function nested() { return [1].map(nested); }
		function deep(n) { return n === 0 ? 0 : 1 + deep(n - 1); }
		function fine() { return deep(5000) === 5000; }
	`, Options{Console: io.Discard, Timeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	for _, name := range []string{"plain", "nested"} {
		if err := runtime.CallVoid(name); err == nil || !strings.Contains(err.Error(), "Maximum call stack size exceeded") {
			t.Fatalf("%s() = %v", name, err)
		}
		if err := runtime.Call("fine"); err != nil {
			t.Fatalf("after %s(): %v", name, err)
		}
	}
}

// The text of a rejection is read by the goroutine that called the script, which must not
// run the script's own toString.
func TestRejectionTextIsReadyForOtherGoroutines(t *testing.T) {
	runtime, err := New(`
		let calls = 0;
		async function fails() { throw { toString() { calls++; return "custom " + calls; } }; }
	`, Options{Console: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	err = runtime.CallVoid("fails")
	if err == nil {
		t.Fatal("the rejection was lost")
	}
	if first, second := err.Error(), err.Error(); first != second || !strings.Contains(first, "custom 1") {
		t.Fatalf("text = %q, then %q", first, second)
	}
}

func TestConsoleFormatting(t *testing.T) {
	output := runScript(t, t.TempDir(), `
		function verify() {
			const self = { name: "loop", list: [1, , "two"] };
			self.self = self;
			self.list.push(self);
			console.log(self);
			console.log(new Error("top"));
			console.log({ inner: new TypeError("nested"), run: function named() {}, ratio: NaN });
			console.log("CPU 50% used", { busy: true });
			console.log("%s=%d %j", "count", 3, { a: 1 }, "rest");
			console.log(new Map([["k", 1]]), Symbol("mark"), undefined, 1.5);
			console.log(NaN);
			// Nodes that all refer to each other have endless paths through them.
			const nodes = Array.from({ length: 60 }, (_, id) => ({ id }));
			for (const node of nodes) node.peers = nodes.slice();
			console.log(nodes);
			// So does a getter that returns something new each time.
			console.log({ get next() { return { get next() { return this.constructor === Object ? Object.create(this) : null; } }; } });
			const longList = []; longList.length = 1e9;
			console.log(longList);
			console.log("end");
		}
	`)
	for _, want := range []string{
		`{"list":[1,null,"two","[Circular]"],"name":"loop","self":"[Circular]"}` + "\n",
		"Error: top\n\tat verify",
		`"inner":"TypeError: nested\n\tat verify`,
		`"ratio":"NaN","run":"[Function named]"}`,
		`CPU 50% used {"busy":true}` + "\n",
		`count=3 {"a":1} rest` + "\n",
		`[["k",1]] mark null 1.5` + "\n",
		"\nNaN\n",
		"\nend\n",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("the output lacks %q", want)
		}
	}
	if t.Failed() || len(output) > 4<<20 {
		t.Logf("%d bytes of output, starting with %.3000s", len(output), output)
	}
}

func TestFileReadsAndWritesUseTheirArguments(t *testing.T) {
	dir := t.TempDir()
	runScript(t, dir, assertSource+`
		async function verify() {
			const fs = require("fs");
			const text = (name) => fs.readFileSync(name, "utf8");
			let fd = fs.openSync("sync", "w+");
			assert(fs.writeSync(fd, Buffer.from("__abcdef__"), 2, 6) === 6, "count of a part");
			assert(fs.writeSync(fd, Buffer.from("ghi")) === 3, "count of a whole buffer");
			assert(fs.writeSync(fd, "XY", 1) === 2, "count of text at a position");
			assert(fs.writeSync(fd, "6a6b", null, "hex") === 2, "count of encoded text");
			assert(text("sync") === "aXYdefghijk", "writeSync wrote " + text("sync"));
			const target = Buffer.from("........");
			assert(fs.readSync(fd, target, 1, 3, 0) === 3 && target.toString() === ".aXY....", "readSync gave " + target);
			assert(fs.readSync(fd, target, 0, 4, 100) === 0, "readSync at the end");
			assert(fs.readSync(fd, target, undefined, undefined, 3) === 8 && target.toString() === "defghijk", "readSync defaults gave " + target);
			assert(thrown(() => fs.readSync(fd, target, 1, Number.MAX_SAFE_INTEGER)) instanceof TypeError, "length out of range");
			assert(thrown(() => fs.writeSync(fd, target, 9)) instanceof TypeError, "offset out of range");
			fs.closeSync(fd);

			const handle = await fs.promises.open("async", "w+");
			assert((await handle.write("hello")).bytesWritten === 5, "handle.write of text");
			assert((await handle.write(Buffer.from(" world"))).bytesWritten === 6, "handle.write of a buffer");
			await handle.write("J", 0);
			const part = Buffer.alloc(5);
			assert((await handle.read(part, 0, 5, 0)).bytesRead === 5 && part.toString() === "Jello", "handle.read gave " + part);
			await handle.close();
			assert(text("async") === "Jello world", "promises wrote " + text("async"));

			fs.writeFileSync("binary", "AP+J", "base64");
			fs.appendFileSync("binary", "ff00", { encoding: "hex" });
			await fs.promises.appendFile("binary", "AQ==", "base64");
			assert(fs.readFileSync("binary").toString("hex") === "00ff89ff0001", "encoded text gave " + fs.readFileSync("binary").toString("hex"));
		}
	`)
}

func TestSyncFileErrorsCarryACode(t *testing.T) {
	runScript(t, t.TempDir(), assertSource+`
		function verify() {
			const fs = require("fs");
			fs.mkdirSync("dir");
			const expected = {
				ENOENT: [() => fs.readFileSync("none"), () => fs.statSync("none"), () => fs.lstatSync("none"), () => fs.readdirSync("none"),
					() => fs.unlinkSync("none"), () => fs.renameSync("none", "other"), () => fs.openSync("none", "r"), () => fs.copyFileSync("none", "other"),
					() => fs.realpathSync("none"), () => fs.truncateSync("none", 0), () => fs.writeFileSync("none/file", "")],
				EEXIST: [() => fs.mkdirSync("dir")],
				EBADF: [() => fs.closeSync(99), () => fs.readSync(99, Buffer.alloc(1)), () => fs.writeSync(99, "x"), () => fs.fstatSync(99)],
				EACCES: [() => fs.readFileSync("../outside")],
			};
			for (const code in expected) for (const action of expected[code]) {
				const error = thrown(action);
				assert(error instanceof Error && error.code === code, action + " threw " + error.code + ": " + error);
			}
		}
	`)
}

func TestStreamsDeliverEverythingOnce(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("0123456789abcdef"), 20000) // several chunks
	if err := os.WriteFile(filepath.Join(dir, "source"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	runScript(t, dir, assertSource+`
		async function verify() {
			const fs = require("fs"), { Readable, Writable } = require("stream");
			const expected = fs.readFileSync("source", "utf8");
			for (let round = 0; round < 20; round++) {
				const source = fs.createReadStream("source");
				// A consumer that comes while the first read is under way.
				await new Promise((resolve) => round % 2 ? source.once("open", resolve) : resolve());
				let read = "";
				await new Promise((resolve, reject) => source.on("data", (chunk) => read += chunk).on("end", resolve).on("error", reject));
				assert(read === expected, "round " + round + " read " + read.length + " bytes");
			}
			// The source has pushed everything before the slow target asks for more.
			const source = new Readable({ read() {} });
			for (let i = 0; i < 10; i++) source.push("chunk" + i);
			source.push(null);
			let received = "";
			await new Promise((resolve, reject) => {
				const target = new Writable({ highWaterMark: 1, write(chunk, encoding, done) { received += chunk; setTimeout(done, 1); } });
				source.pipe(target).on("finish", resolve).on("error", reject);
				setTimeout(() => reject(new Error("the pipe stalled after " + received)), 3000);
			});
			assert(received === "chunk0chunk1chunk2chunk3chunk4chunk5chunk6chunk7chunk8chunk9", "piped " + received);
		}
	`)
}

// A shell that is killed alone leaves its command running, and the command keeps open the
// output that the host waits for.
func TestChildProcessLimitsReachDescendants(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	started := time.Now()
	runScript(t, t.TempDir(), assertSource+`
		async function verify() {
			const { exec, execSync, spawn, spawnSync } = require("child_process");
			const run = (command, options) => new Promise((resolve) => exec(command, options, (error, stdout) => resolve({ error, stdout: String(stdout) })));
			assert((await run("sleep 60 | sleep 60; true", { timeout: 200 })).error, "exec with a timeout succeeded");
			assert((await run("yes", { maxBuffer: 1000 })).error.code === "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", "exec with too much output");
			assert(thrown(() => execSync("sleep 60 | sleep 60; true", { timeout: 200 })), "execSync with a timeout succeeded");
			assert(spawnSync("yes", [], { maxBuffer: 1000 }).error.code === "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", "spawnSync with too much output");
			const child = spawn("sh", ["-c", "sleep 60 | sleep 60; true"], { timeout: 200 });
			await new Promise((resolve) => child.on("close", resolve));
			assert(execSync("echo done").toString() === "done\n", "execSync");
			assert((await run("echo done")).stdout === "done\n", "exec");
		}
	`)
	if elapsed := time.Since(started); elapsed > 8*time.Second {
		t.Fatalf("the children took %s", elapsed)
	}
}

func TestSyncChildDoesNotOutliveTheScript(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	start := func(timeout time.Duration) (*Runtime, chan error) {
		runtime, err := New(`function wait() { require("child_process").execSync("sleep 60"); }`,
			Options{NodeJS: true, AllowExec: true, BaseDir: t.TempDir(), Console: io.Discard, Timeout: timeout})
		if err != nil {
			t.Fatal(err)
		}
		return runtime, make(chan error, 1)
	}
	within := func(what string, limit time.Duration, action func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { action(); close(done) }()
		select {
		case <-done:
		case <-time.After(limit):
			t.Fatalf("%s took longer than %s", what, limit)
		}
	}

	runtime, _ := start(300 * time.Millisecond)
	if err := runtime.CallVoid("wait"); err == nil {
		t.Fatal("a child that never ends was reported as finished")
	}
	within("closing after a timeout", 5*time.Second, runtime.Close)

	// The host functions Close waits for the event loop, which waits for the child.
	runtime, result := start(time.Minute)
	host := runtime.host
	host.RunOnLoop(func(vm *goja.Runtime) {
		wait, _ := goja.AssertFunction(vm.Get("wait"))
		result <- host.RunJob(vm, "wait", func() error { _, err := wait(goja.Undefined()); return err })
	})
	time.Sleep(200 * time.Millisecond)
	within("closing during a call", 5*time.Second, runtime.Close)
	if err := <-result; err == nil {
		t.Fatal("the interrupted child was reported as finished")
	}
}

func TestCallHook(t *testing.T) {
	runtime, err := New(`
		const notCallable = 1;
		function returnsFalse() { return false; }
		async function rejects() { throw new Error("no"); }
		function slow() { return new Promise(() => {}); }
	`, Options{Console: io.Discard, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	for _, name := range []string{"missing", "returnsFalse"} {
		if err := runtime.CallHook(name, 0); err != nil {
			t.Errorf("CallHook(%s) = %v", name, err)
		}
	}
	if err := runtime.CallHook("rejects", 0); err == nil || !strings.Contains(err.Error(), "no") {
		t.Errorf("CallHook(rejects) = %v", err)
	}
	started := time.Now()
	if err := runtime.CallHook("slow", 50*time.Millisecond); err == nil || time.Since(started) > 5*time.Second {
		t.Errorf("CallHook(slow) = %v after %s", err, time.Since(started))
	}
	if err := runtime.CallVoid("missing"); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("CallVoid(missing) = %v", err)
	}
}
