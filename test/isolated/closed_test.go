//go:build linux && integration

package isolated

// closed_test.go: what a tile's backend is told where the kernel's ciphers,
// io_uring and user namespaces are closed to it (docs/isolation.md, "Kernel
// interfaces closed to a backend"), and that what tiles are made with goes on
// without them: Python, Node, Bun, C programs with threads, Chromium.
// internal/sandbox's TestKernelInterfacesClosedInASandbox has who keeps them.

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// closedServer makes the calls through the C library's syscall(2), and runs
// the programs beside it.
const closedServer = `import asyncio, ctypes, errno, http.server, json, os, platform, shutil, signal, socket, socketserver, subprocess

libc = ctypes.CDLL(None, use_errno=True)
arm = platform.machine() == "aarch64"
CLONE, UNSHARE, SETNS = (220, 97, 268) if arm else (56, 272, 308)
NEWUSER, AF_ALG, SOL_ALG = 0x10000000, 38, 279

def call(nr, *args):
    r = libc.syscall(nr, *[ctypes.c_long(a) for a in args])
    return "ok" if r >= 0 else errno.errorcode[ctypes.get_errno()]

def clone(flags):
    pid = libc.syscall(CLONE, *[ctypes.c_long(a) for a in (flags | signal.SIGCHLD, 0, 0, 0, 0)])
    if pid == 0:
        os._exit(0)
    if pid < 0:
        return errno.errorcode[ctypes.get_errno()]
    os.waitpid(pid, 0)
    return "ok"

def calls():
    s, ns = socket.socket(socket.AF_UNIX), os.open("/proc/self/ns/user", os.O_RDONLY)
    buf = ctypes.addressof(params)
    return {
        "socket(AF_ALG)": call(198 if arm else 41, AF_ALG, socket.SOCK_SEQPACKET, 0),
        "setsockopt(SOL_ALG)": call(208 if arm else 54, s.fileno(), SOL_ALG, 1, 0, 0),
        "io_uring_setup": call(425, 8, buf),
        "io_uring_enter": call(426, -1, 0, 0, 0, 0, 0),
        "io_uring_register": call(427, -1, 0, 0, 0),
        "clone(CLONE_NEWUSER)": clone(NEWUSER),
        "clone()": clone(0),
        "unshare(CLONE_NEWUSER)": call(UNSHARE, NEWUSER),
        "clone3": call(435, buf, 88),
        "setns(a user namespace)": call(SETNS, ns, NEWUSER),
        "max_user_namespaces": open("/proc/sys/user/max_user_namespaces").read().strip(),
    }
params = ctypes.create_string_buffer(120)

C = r"""
#include <pthread.h>
#include <spawn.h>
#include <stdio.h>
#include <sys/wait.h>
extern char **environ;
static void *add(void *n) { __atomic_add_fetch((int *)n, 1, __ATOMIC_SEQ_CST); return 0; }
int main(void) {
  pthread_t t[8]; int n = 0, st; pid_t p; char *argv[] = {"true", 0};
  for (int i = 0; i < 8; i++) if (pthread_create(&t[i], 0, add, &n)) return 1;
  for (int i = 0; i < 8; i++) pthread_join(t[i], 0);
  if (posix_spawn(&p, "/bin/true", 0, 0, argv, environ) || waitpid(p, &st, 0) != p || st) return 2;
  FILE *f = popen("echo fine", "r"); char b[16];
  if (!f || !fgets(b, sizeof b, f) || pclose(f)) return 3;
  printf("%d threads, %s", n, b);
}
"""
JS = """
const { Worker } = require('node:worker_threads'), { execFileSync, spawn } = require('node:child_process'), fs = require('node:fs/promises'), http = require('node:http');
(async () => {
  const f = '/tmp/js-' + process.pid;
  await fs.writeFile(f, execFileSync('echo', ['-n', 'spawned']));
  const back = await fs.readFile(f, 'utf8');
  await new Promise((ok, no) => spawn('true').on('exit', (c) => (c ? no(c) : ok())).on('error', no));
  const w = await new Promise((ok, no) => new Worker("require('node:worker_threads').parentPort.postMessage('worked')", { eval: true }).on('message', ok).on('error', no));
  const s = http.createServer((q, r) => r.end('served'));
  await new Promise((ok) => s.listen(0, '127.0.0.1', ok));
  const got = await (await fetch('http://127.0.0.1:' + s.address().port)).text();
  console.log(back, w, got);
  process.exit(0);
})().catch((e) => { console.log(e); process.exit(1); });
"""

def run(*argv, **kw):
    if not shutil.which(argv[0]):
        return "absent"
    p = subprocess.run(argv, capture_output=True, text=True, timeout=120, **kw)
    return p.stdout.strip() if p.returncode == 0 else f"exit {p.returncode}: {p.stdout[-500:]} {p.stderr[-1500:]}"

def compiled():
    if not shutil.which("cc"):
        return "absent"
    return run("cc", "-pthread", "-x", "c", "-", "-o", "/tmp/c", input=C) or run("/tmp/c")

def coroutines():
    async def main():
        p = await asyncio.create_subprocess_exec("cat", stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE)
        out, _ = await p.communicate(b"piped")
        srv = await asyncio.start_server(lambda r, w: (w.write(b"served"), w.close()), "127.0.0.1", 0)
        r, w = await asyncio.open_connection(*srv.sockets[0].getsockname())
        got = await r.read()
        return " ".join([out.decode(), await asyncio.to_thread(lambda: "threaded"), got.decode()])
    return asyncio.run(main())

def chromium():
    import glob
    for c in glob.glob("/usr/local/ms-playwright/chromium_headless_shell-*/*/*headless*shell*"):
        if os.access(c, os.X_OK) and os.path.isfile(c):
            return run(c, "--no-sandbox", "--disable-dev-shm-usage", "--dump-dom", "data:text/html,<p id=p>no</p><script>p.textContent=6*7</script>", env={**os.environ, "HOME": "/tmp"})
    return "absent"

PROGRAMS = {
    "c": compiled, "asyncio": coroutines, "chromium": chromium,
    "node": lambda: run("node", "-e", JS), "bun": lambda: run("bun", "-e", JS, env={**os.environ, "HOME": "/tmp"}),
}

class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        what = self.path.strip("/").split("/")[-1]
        try:
            out = calls() if what == "calls" else {"out": PROGRAMS[what]()}
        except Exception as e:
            out = {"out": repr(e)}
        b = json.dumps(out).encode()
        self.send_response(200); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def address_string(self): return "xbind"

class S(socketserver.ThreadingMixIn, socketserver.UnixStreamServer): daemon_threads = True
S(os.environ["XBIN_SOCKET"], H).serve_forever()
`

func TestKernelInterfacesClosedToABackend(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{})
	const tile = "apps/closed"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime": "python"}`, "backend/server.py": closedServer})
	ask := func(t *testing.T, what string) (out map[string]string) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, "the backend's answer", func() (bool, string) {
			r := d.Call(t, "GET", "/api/"+tile+"/"+what, nil)
			return r.Status == 200 && json.Unmarshal(r.Body, &out) == nil, r.String()
		})
		return out
	}

	told := ask(t, "calls")
	want := map[string]string{
		"socket(AF_ALG)": "EAFNOSUPPORT", "setsockopt(SOL_ALG)": "ENOPROTOOPT",
		"io_uring_setup": "ENOSYS", "io_uring_enter": "ENOSYS", "io_uring_register": "ENOSYS",
		"clone(CLONE_NEWUSER)": "EPERM", "unshare(CLONE_NEWUSER)": "EPERM", "setns(a user namespace)": "EPERM",
		"clone3": "ENOSYS", "clone()": "ok", "max_user_namespaces": "0",
	}
	for _, call := range slices.Sorted(maps.Keys(want)) {
		t.Logf("%s: %s", call, told[call])
		if told[call] != want[call] {
			t.Errorf("%s: a backend is told %q, want %q", call, told[call], want[call])
		}
	}

	for what, want := range map[string]string{
		"c": "8 threads, fine", "asyncio": "piped threaded served",
		"node": "spawned worked served", "bun": "spawned worked served",
		"chromium": `<html><head></head><body><p id="p">42</p><script>p.textContent=6*7</script></body></html>`,
	} {
		t.Run(what, func(t *testing.T) {
			switch out := ask(t, what)["out"]; out {
			case want:
			case "absent":
				t.Skipf("the rootfs has no %s", what)
			default:
				t.Errorf("in a backend it says %q, want %q", out, want)
			}
		})
	}
}
