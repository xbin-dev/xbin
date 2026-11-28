//go:build linux && integration

// Run with: go test -tags=integration -run 'TestBindSource|TestSubBind' ./internal/sandbox/
// Needs unprivileged user namespaces (skips if unavailable).
package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// bindWorkspace is a workspace-shaped tree for the bind source tests: xbind's
// data/ and .xbin/ with a secret each, and a tile apps/parent whose writers
// replace what lies in it.
func bindWorkspace(t *testing.T) (lower, ws string) {
	t.Helper()
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	dir := t.TempDir()
	lower = filepath.Join(dir, "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "probe"), bindProbeSrc)
	ws = filepath.Join(dir, "ws")
	for _, d := range []string{"data", ".xbin", "homes/victim", "apps/parent/real/data"} {
		mkdir(t, filepath.Join(ws, d))
	}
	for f, body := range map[string]string{"data/users.json": "SECRET", ".xbin/token": "OWNER-TOKEN",
		"homes/victim/key": "SECRET", "apps/parent/real/data/users.json": "MINE"} {
		if err := os.WriteFile(filepath.Join(ws, f), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return lower, ws
}

// A bind with Sub never follows a link beneath its root (D257): a tile's
// writers replace a component of a nested tile's path, or of a session's
// directory, with a link to the workspace root, to xbind's data/ or to the
// owner token — the start is refused naming the path, in a root whose mount
// points are followed and in one where they aren't, standing alone and
// nested in another bind, and nothing of the link's target is shown or
// written. (The audit's proofs of 2026-11-27, F4: an intermediate link, and
// a last component that is a link to a file.)
func TestSubBindNeverFollowsALink(t *testing.T) {
	lower, ws := bindWorkspace(t)
	parent := filepath.Join(ws, "apps", "parent")
	other := filepath.Join(filepath.Dir(ws), "other") // an enclosing bind's source
	mkdir(t, other)
	for link, target := range map[string]string{
		"x":      ws,                               // apps/parent/x/data is then <ws>/data
		"homes":  filepath.Join(ws, "homes"),       // apps/parent/homes/victim another person's home
		"rel":    "../..",                          // a relative link climbs the same way
		"mgr":    filepath.Join(ws, ".xbin/token"), // the last component, a link to a file
		"inside": "real",                           // a link that stays in the tile is a link all the same
	} {
		if err := os.Symlink(target, filepath.Join(parent, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ sub, read, at string }{
		{"apps/parent/x/data", "users.json", "apps/parent/x"},
		{"apps/parent/homes/victim", "key", "apps/parent/homes"},
		{"apps/parent/rel/data", "users.json", "apps/parent/rel"},
		{"apps/parent/mgr", "", "apps/parent/mgr"},
		{"apps/parent/inside/data", "users.json", "apps/parent/inside"},
	} {
		for _, shape := range []string{"alone", "nested", "nofollow", "nofollow-nested"} {
			t.Run(c.sub+"/"+shape, func(t *testing.T) {
				dst := "/app"
				var binds []Bind
				if strings.HasSuffix(shape, "nested") {
					dst = "/outer/in"
					binds = append(binds, Bind{Src: other, Dst: "/outer"})
				}
				binds = append(binds, Bind{Src: ws, Sub: c.sub, Dst: dst})
				read := "read:" + filepath.Join(dst, c.read)
				ops := []string{read, "read:" + dst + "/data/users.json", "read:" + dst + "/.xbin/token", "write:" + filepath.Join(dst, "planted")}
				out, err := runBindSpec(t, lower, binds, strings.HasPrefix(shape, "nofollow"), ops...)
				want := "bind sub " + filepath.Join(ws, c.at) + ": a symlink is in the way"
				if err == nil || !strings.Contains(out["_output"], want) {
					t.Errorf("the start was not refused with %q: err %v\n%s", want, err, out["_output"])
				}
				for _, op := range ops {
					if got := out[op]; got == "SECRET" || got == "OWNER-TOKEN" || got == "ok" {
						t.Errorf("%s = %q: the bind followed the link", op, got)
					}
				}
				for _, p := range []string{"planted", "data/planted", "homes/victim/planted", "homes/planted", ".xbin/planted"} {
					if err := os.Remove(filepath.Join(ws, p)); err == nil { // (removed: the next shape starts clean)
						t.Errorf("the sandbox wrote %s through the link", p)
					}
				}
			})
		}
	}
}

// A Sub bind nested in another bind shows what Sub names, in a root whose
// mount points are followed too (a confined run's): the nested path once
// bound the root itself there, whatever Sub said.
func TestNestedSubBind(t *testing.T) {
	lower, ws := bindWorkspace(t)
	for _, noFollow := range []bool{false, true} {
		other := t.TempDir() // the enclosing bind's source: the mount points are made in it
		out, err := runBindSpec(t, lower, []Bind{
			{Src: other, Dst: "/outer", RO: true},
			{Src: ws, Sub: "apps/parent/real/data", Dst: "/outer/in"},
			{Src: ws, Sub: "apps/parent/real/data/users.json", Dst: "/outer/file", RO: true},
		}, noFollow, "read:/outer/in/users.json", "read:/outer/in/data/users.json", "read:/outer/file", "write:/outer/in/w", "write:/outer/file")
		if err != nil {
			t.Fatalf("noFollow %v: %v\n%s", noFollow, err, out["_output"])
		}
		for op, want := range map[string]string{"read:/outer/in/users.json": "MINE", "read:/outer/in/data/users.json": "ERR",
			"read:/outer/file": "MINE", "write:/outer/in/w": "ok", "write:/outer/file": "ERR"} {
			if got := out[op]; got != want {
				t.Errorf("noFollow %v: %s = %q, want %q", noFollow, op, got, want)
			}
		}
		if b, err := os.ReadFile(filepath.Join(ws, "apps/parent/real/data/w")); err != nil || string(b) != "w" {
			t.Errorf("noFollow %v: the write did not reach the Sub directory: %q %v", noFollow, b, err)
		}
		_ = os.Remove(filepath.Join(ws, "apps/parent/real/data/w"))
	}
}

// A bind without Sub is opened once and mounted from what was opened
// (D257): while its last component is swapped between a directory and a
// link to another directory, a sandbox sees the directory or does not
// start — never the link's target. (It was looked at, then mounted by its
// path: the look saw the directory and the mount followed the link.) No
// start can win this: a directory is bound only from the file the init
// opened without following the name, and a name that is a link is bound
// only when it leads to a file.
func TestBindSourceIsOpenedOnce(t *testing.T) {
	lower, ws := bindWorkspace(t)
	parent := filepath.Join(ws, "apps", "parent")
	mine, link := filepath.Join(parent, "real", "data"), filepath.Join(parent, "l")
	if err := os.Symlink(filepath.Join(ws, "data"), link); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, mine, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	seen := map[string]int{}
	for i := 0; i < 300; i++ {
		for _, noFollow := range []bool{false, true} {
			out, err := runBindSpec(t, lower, []Bind{{Src: mine, Dst: "/w"}}, noFollow, "read:/w/users.json")
			got := out["read:/w/users.json"]
			if err != nil {
				got = "refused"
			}
			seen[got]++
			if got == "SECRET" {
				t.Fatalf("start %d (noFollow %v): the bind of a directory landed on the link's target", i, noFollow)
			}
		}
	}
	t.Logf("600 starts under the swap: %v", seen)
	if seen["MINE"] == 0 || seen["refused"] == 0 {
		t.Errorf("the swap never showed both states to a start (%v): the test proves nothing", seen)
	}
}

// What a bind without Sub does with a last component that is a link, as
// before: one to a file is bound (the host's own: a driver library's SONAME
// link, an installed tool's), one to a directory fails the start — now
// saying so.
func TestBindSourceFinalLink(t *testing.T) {
	lower, ws := bindWorkspace(t)
	host := filepath.Join(filepath.Dir(ws), "host")
	mkdir(t, filepath.Join(host, "dir"))
	if err := os.WriteFile(filepath.Join(host, "lib.so.550"), []byte("LIB"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"lib.so.1": "lib.so.550", "dirlink": "dir", "gone": "nowhere"} {
		if err := os.Symlink(target, filepath.Join(host, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, noFollow := range []bool{false, true} {
		out, err := runBindSpec(t, lower, []Bind{{Src: filepath.Join(host, "lib.so.1"), Dst: "/usr/lib/lib.so.1", RO: true}}, noFollow, "read:/usr/lib/lib.so.1")
		if err != nil || out["read:/usr/lib/lib.so.1"] != "LIB" {
			t.Errorf("noFollow %v: a link to a file: %q %v\n%s", noFollow, out["read:/usr/lib/lib.so.1"], err, out["_output"])
		}
		out, err = runBindSpec(t, lower, []Bind{{Src: filepath.Join(host, "dirlink"), Dst: "/d"}}, noFollow, "write:/d/w")
		if want := "bind src " + filepath.Join(host, "dirlink") + ": a symlink to a directory"; err == nil || !strings.Contains(out["_output"], want) {
			t.Errorf("noFollow %v: a link to a directory: want %q, got %v\n%s", noFollow, want, err, out["_output"])
		}
		if out, err = runBindSpec(t, lower, []Bind{{Src: filepath.Join(host, "gone"), Dst: "/g"}}, noFollow); err == nil {
			t.Errorf("noFollow %v: a dangling link was bound\n%s", noFollow, out["_output"])
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(host, "dir")); len(ents) != 0 {
		t.Errorf("a refused start wrote %v", ents)
	}
}

// runBindSpec is runBindProbe with the root's kind: noFollow is a terminal's
// or a backend's (every mount point walked), else a confined run's.
func runBindSpec(t *testing.T, lower string, binds []Bind, noFollow bool, ops ...string) (map[string]string, error) {
	t.Helper()
	if !noFollow {
		return runBindProbe(t, lower, binds, ops...)
	}
	return runBindProbeSpec(t, &Spec{Lower: []string{lower}, Binds: binds, NoFollow: true, FollowBase: true}, ops...)
}

// vmSpecProbeSrc stands in for the VM shim: it reads the spec the init left
// it and, for each export, what the descriptor it was handed leads to.
const vmSpecProbeSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"syscall"
)

func main() {
	b, err := os.ReadFile("/.xbin-vm/run/spec.json")
	if err != nil {
		fmt.Println("no spec:", err)
		os.Exit(1)
	}
	var hs struct {
		Mounts []struct {
			Path string
			FD   int
		}
	}
	if err := json.Unmarshal(b, &hs); err != nil {
		fmt.Println("bad spec:", err)
		os.Exit(1)
	}
	out := map[string]string{}
	for _, m := range hs.Mounts {
		var st, at syscall.Stat_t
		if m.FD <= 0 || syscall.Fstat(m.FD, &st) != nil {
			out[m.Path] = fmt.Sprintf("no descriptor (%d)", m.FD)
			continue
		}
		p := fmt.Sprintf("/proc/self/fd/%d", m.FD)
		if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
			p += "/marker"
		}
		c, err := os.ReadFile(p)
		same := syscall.Stat(m.Path, &at) == nil && at.Dev == st.Dev && at.Ino == st.Ino
		out[m.Path] = fmt.Sprintf("%s %v same-as-path=%v", c, err, same)
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
`

// covers D257 — a VM sandbox's exports reach its shim as descriptors the
// jail's init opened: the mount it made at each export's path, found by the
// walk that made the mount point, right after the binds. The shim's file
// server then never resolves an export's path, which holds the session's
// tile: a directory there may be a link to anything in the jail by the time
// a guest asks for a mount. Here the init of a VM-shaped sandbox runs a
// stand-in for the shim, which finds each export — a directory from the
// tile, a single file, a directory nested in another export — open, and the
// very file mounted at its path.
func TestVMExportsAreOpenedByTheInit(t *testing.T) {
	lower, ws := bindWorkspace(t)
	probe := filepath.Join(filepath.Dir(lower), "vmprobe")
	buildBin(t, probe, vmSpecProbeSrc)
	tile := filepath.Join(ws, "apps", "parent", "real")
	for f, body := range map[string]string{"marker": "THE-TILE", "data/marker": "ITS-DATA", "file.txt": "A-FILE"} {
		if err := os.WriteFile(filepath.Join(tile, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	spec := &Spec{
		Binds: []Bind{
			{Src: probe, Dst: "/probe", RO: true},
			{Src: ws, Sub: "apps/parent/real", Dst: "/w/tile", RO: true},
			{Src: ws, Sub: "apps/parent/real/data", Dst: "/w/tile/data"},
			{Src: ws, Sub: "apps/parent/real/file.txt", Dst: "/w/file.txt", RO: true},
		},
		NoFollow: true,
		VM: &proto.HostSpec{QEMU: "/none", // (an emulated VM's jail binds no /dev/kvm)
			Mounts: []proto.Mount{{Path: "/w/tile", RO: true}, {Path: "/w/tile/data"}, {Path: "/w/file.txt", RO: true, File: true}}},
	}
	out, err := runBindProbeSpec(t, spec)
	if err != nil {
		t.Fatalf("the VM-shaped sandbox: %v\n%s", err, out["_output"])
	}
	for p, want := range map[string]string{
		"/w/tile":      "THE-TILE <nil> same-as-path=true",
		"/w/tile/data": "ITS-DATA <nil> same-as-path=true",
		"/w/file.txt":  "A-FILE <nil> same-as-path=true",
	} {
		if out[p] != want {
			t.Errorf("the export %s reached the shim as %q, want %q", p, out[p], want)
		}
	}
	for i, m := range spec.VM.Mounts {
		if m.FD != 0 {
			t.Errorf("Launch's caller sees a descriptor number in its own spec (mount %d: %d)", i, m.FD)
		}
	}

	// A jail whose mount points are not walked has no descriptors to pass:
	// its start is refused, never served by path — unless the spec says so
	// itself (ExportsByPath: tests of the VM path that have no such root).
	spec.NoFollow = false
	if out, err := runBindProbeSpec(t, spec); err == nil || !strings.Contains(out["_output"], "are passed open") {
		t.Errorf("a VM sandbox without walked mount points started (%v): %v", err, out)
	}
	spec.VM.ExportsByPath = true
	out, err = runBindProbeSpec(t, spec)
	if err != nil {
		t.Fatalf("a VM sandbox whose spec asks for exports by path: %v\n%s", err, out["_output"])
	}
	for _, m := range spec.VM.Mounts {
		if out[m.Path] != "no descriptor (0)" {
			t.Errorf("the export %s by path reached the shim as %q", m.Path, out[m.Path])
		}
	}
}
