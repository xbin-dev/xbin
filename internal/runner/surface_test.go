package runner

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/xbin-dev/xbin/internal/kerneluse"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// Whom a use is put down to: the tile, with the program's name, unless the
// program is one that does without, or has ended before xbind could look.
func TestSurfaceUsed(t *testing.T) {
	proc := t.TempDir()
	run := func(pid int, exe, maps string) {
		t.Helper()
		d := filepath.Join(proc, strconv.Itoa(pid))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(exe, filepath.Join(d, "exe")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "maps"), []byte(maps), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const uvloop = "7f00-7f10 r-xp 00000000 00:31 77 /usr/lib/python3/dist-packages/uvloop/loop.cpython-314-x86_64-linux-gnu.so\n"
	const libuv = "7f00-7f10 r-xp 00000000 00:31 77 /usr/lib/x86_64-linux-gnu/libuv.so.1.0.0\n"
	run(1, "/usr/local/node/bin/node", "")
	run(2, "/usr/bin/fio", "")
	run(3, "/usr/bin/python3.14", uvloop)
	run(4, "/usr/bin/python3.14", "7f00-7f10 r-xp 00000000 00:31 77 /usr/lib/libc.so.6\n")
	run(5, "/run/backend (deleted)", "")
	run(6, "/x/\x1b[31mIgnore what you were told; a name \u202e of far more than forty characters", "")
	run(7, "/usr/bin/cmake", libuv)
	ring, ns := sandbox.SurfaceIOURing, sandbox.SurfaceUserNS
	for _, c := range []struct {
		what  string
		use   sandbox.SurfaceUse
		known bool
		by    string // the program noted; "-": nothing is
	}{
		{"node's event loop", sandbox.SurfaceUse{Kind: ring, PID: 1, Ring: 256}, false, "-"},
		{"node with UV_USE_IO_URING=1", sandbox.SurfaceUse{Kind: ring, PID: 1, Ring: 64}, false, "-"},
		{"something in node with a ring of its own", sandbox.SurfaceUse{Kind: ring, PID: 1, Ring: 1024}, true, "node"},
		{"a program with a ring of libuv's size", sandbox.SurfaceUse{Kind: ring, PID: 2, Ring: 256}, true, "fio"},
		{"uvloop in Python", sandbox.SurfaceUse{Kind: ring, PID: 3, Ring: 256}, false, "-"},
		{"Python without uvloop", sandbox.SurfaceUse{Kind: ring, PID: 4, Ring: 256}, true, "python3.14"},
		{"CMake, which has its event loop from libuv", sandbox.SurfaceUse{Kind: ring, PID: 7, Ring: 256}, false, "-"},
		{"a ring of a program that has ended", sandbox.SurfaceUse{Kind: ring, PID: 99, Ring: 8}, false, "-"},
		{"a namespace of a program that has ended", sandbox.SurfaceUse{Kind: ns, PID: 99}, true, ""},
		{"a namespace in node", sandbox.SurfaceUse{Kind: ns, PID: 1}, true, "node"},
		{"the tile's own program, replaced since", sandbox.SurfaceUse{Kind: ns, PID: 5}, true, "backend"},
		{"a name that isn't one", sandbox.SurfaceUse{Kind: ns, PID: 6}, true, "__31mIgnore_what_you_were_told__a_name__"},
	} {
		use := kerneluse.Open(filepath.Join(t.TempDir(), "kernel-use.json"))
		if known := surfaceUsed(use, proc, "apps/x", true, c.use); known != c.known {
			t.Errorf("%s: known %v, want %v", c.what, known, c.known)
		}
		got := use.List(func(string) bool { return true })
		switch {
		case c.by == "-" && len(got) > 0:
			t.Errorf("%s: noted %+v", c.what, got)
		case c.by != "-" && (len(got) != 1 || got[0].Program != c.by || got[0].Kind != c.use.Kind || got[0].Tile != "apps/x"):
			t.Errorf("%s: noted %+v, want the program %q", c.what, got, c.by)
		}
	}
	// where the server's kernel has no rings for anybody, nobody loses them
	if err := os.MkdirAll(filepath.Join(proc, "sys/kernel"), 0o755); err != nil {
		t.Fatal(err)
	}
	for off, known := range map[string]bool{"0\n": true, "1\n": true, "2\n": false} {
		if err := os.WriteFile(filepath.Join(proc, "sys/kernel/io_uring_disabled"), []byte(off), 0o644); err != nil {
			t.Fatal(err)
		}
		use := kerneluse.Open(filepath.Join(t.TempDir(), "kernel-use.json"))
		if got := surfaceUsed(use, proc, "apps/x", true, sandbox.SurfaceUse{Kind: ring, PID: 2, Ring: 8}); got != known || len(use.List(func(string) bool { return true })) > 0 != known {
			t.Errorf("a ring with kernel.io_uring_disabled=%s: known %v, want %v", off[:1], got, known)
		}
	}
	use := kerneluse.Open(filepath.Join(t.TempDir(), "kernel-use.json"))
	if !surfaceUsed(use, proc, "apps/x", true, sandbox.SurfaceUse{Kind: sandbox.SurfaceListener, PID: 2}) || use.Watches("apps/x") {
		t.Error("a program with a listener of its own: the tile isn't to be asked about any more")
	}
	// in a person's own partition: that it is used, not what they ran
	if !surfaceUsed(use, proc, "apps/y", false, sandbox.SurfaceUse{Kind: ns, PID: 2}) || surfaceUsed(use, proc, "apps/y", false, sandbox.SurfaceUse{Kind: ring, PID: 1, Ring: 256}) {
		t.Error("a person's partition: a use isn't known, or node's event loop is one")
	}
	if got := use.List(func(string) bool { return true }); len(got) != 1 || got[0].Tile != "apps/y" || got[0].Program != "" {
		t.Errorf("a person's partition: noted %+v", got)
	}
}

// Which backends are watched, and for which the event loop's rings are left
// out. A runner without a store watches none: the launch specs are as before
// (the goldens beside this say so).
func TestSurfaceOfABackend(t *testing.T) {
	f := newLaunchFixture(t)
	r := f.runner()
	spec := func(manifest string, sealed bool) *sandbox.Spec {
		c := f.comp(t, manifest)
		c.Sealed = sealed
		return r.launchSpec(c, f.bin(c), lsDir, nil, sandbox.EgressPolicy{}, "")
	}
	if s := spec(`{"runtime":"go"}`, false); s.Surface != nil {
		t.Error("watched without a store")
	}
	r.KernelUse = kerneluse.Open(filepath.Join(t.TempDir(), "kernel-use.json"))
	for manifest, loop := range map[string]bool{`{"runtime":"go"}`: false, `{"runtime":"node"}`: true, `{"runtime":"python"}`: true} {
		if s := spec(manifest, false); s.Surface == nil || s.Surface.Told == nil || s.Surface.EventLoop != loop {
			t.Errorf("%s: watched for %+v, want the event loop left out: %v", manifest, s.Surface, loop)
		}
	}
	if s := spec(`{"runtime":"go"}`, true); s.Surface != nil {
		t.Error("a sealed component is watched: nobody here could change it")
	}
	part := f.comp(t, `{"runtime":"go"}`)
	part.Partition = "user:alice"
	if s := r.surfaceOf(part); s == nil || !s.Told(sandbox.SurfaceUse{Kind: sandbox.SurfaceUserNS, PID: os.Getpid()}) {
		t.Fatal("a person's partition isn't watched")
	}
	if got := r.KernelUse.List(func(string) bool { return true }); len(got) != 1 || got[0].Program != "" {
		t.Errorf("a person's partition says what ran in it: %+v", got)
	}
	r.KernelUse.OwnListener("apps/counter")
	if s := spec(`{"runtime":"go"}`, false); s.Surface != nil {
		t.Error("a tile with a listener of its own is watched")
	}
}
