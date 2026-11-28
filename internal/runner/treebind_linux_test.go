//go:build linux && integration

// Run with: go test -tags=integration ./internal/runner/ -run 'SwappedForALink'
// Needs user namespaces, an unpacked rootfs (XBIN_TEST_ROOTFS, or the repo's
// .rootfs) and a host go for the probes; skips otherwise. TestMain is
// build_linux_test.go's.
package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// covers D257 (H3) — a nested tile's code is bound from the workspace root
// without following a link, wherever the runner shows it: to its backend,
// to its `setup` script and to its Go build. apps/p's writers own every
// directory entry on the path of the tile nested in it, apps/p/x/data, and
// turn x into a link to the workspace root after the tile was registered:
// the nested tile's path now names xbind's data/. Each start is refused,
// naming the link, and nothing of data/ is read or written. (Bound by its
// path, the backend and the setup script ran with data/ — users.json, the
// vault — as their code directory.)
func TestNestedTilePathSwappedForALink(t *testing.T) {
	fs := ckRootfs(t)
	probe := ckProbe(t)
	ws, r, run := ckBackend(t, fs)
	confine.Configure(fs)
	defer confine.Configure("")
	nested := filepath.Join(ws, "apps/p/x/data")
	ckWrite(t, filepath.Join(ws, "data/marker"), "XBIND-DATA-SECRET")
	ckWrite(t, filepath.Join(ws, "data/users.json"), "USERS-FILE-SECRET")
	ckWrite(t, filepath.Join(nested, "marker"), "nested-code")
	ckWrite(t, filepath.Join(nested, "go.mod"), "module example.com/n"+ckGoMod)
	ckWrite(t, filepath.Join(nested, "backend/main.go"), "package main\n\nfunc main() {}\n")
	c := &registry.Component{Path: "apps/p/x/data", Dir: nested, Manifest: registry.Manifest{
		Runtime: "go", Setup: "cat marker; cat users.json || true; echo x > planted-by-setup || true"}}
	dir := filepath.Join(run, util.CompKey(c.Path))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PROBE_READ=marker,users.json", "XBIN_COMPONENT=" + c.Path}
	start := func(t *testing.T) (string, int) {
		t.Helper()
		cmd, h, err := r.sandboxCmd(c, probe, dir, filepath.Join(dir, "g1.sock"), env, sandbox.EgressPolicy{}, "")
		if err != nil {
			return err.Error(), -1
		}
		return ckRun(t, cmd, h)
	}
	setup := func(t *testing.T) (string, int) {
		t.Helper()
		layer := t.TempDir()
		for _, d := range []string{"upper", "work"} {
			if err := os.Mkdir(filepath.Join(layer, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		spec := r.envSetupSpec(c, filepath.Join(layer, "upper"), filepath.Join(layer, "work"))
		spec.Net = "" // (the script needs no network here: no relay to stand up)
		cmd, h, err := sandbox.Launch(spec)
		if err != nil {
			return err.Error(), -1
		}
		return ckRun(t, cmd, h)
	}

	// as registered, the tile's own code is what each sees
	if out, code := start(t); code != 0 || !strings.Contains(out, "read marker=nested-code <nil>") || !strings.Contains(out, "write=refused") {
		t.Fatalf("the nested tile's backend, exit %d:\n%s", code, out)
	}
	if out, code := setup(t); code != 0 || !strings.Contains(out, "nested-code") {
		t.Fatalf("the nested tile's setup, exit %d:\n%s", code, out)
	}

	// the parent tile's session: mv x x.real; ln -s <ws> x
	x := filepath.Join(ws, "apps/p/x")
	if err := os.Rename(x, x+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ws, x); err != nil {
		t.Fatal(err)
	}
	want := "bind sub " + x + ": a symlink is in the way"
	refused := func(t *testing.T, what, out string, failed bool) {
		t.Helper()
		if !failed || !strings.Contains(out, want) {
			t.Errorf("%s was not refused with %q (failed %v):\n%s", what, want, failed, out)
		}
		for _, secret := range []string{"XBIND-DATA-SECRET", "USERS-FILE-SECRET"} {
			if strings.Contains(out, secret) {
				t.Errorf("%s read xbind's data/ (%s):\n%s", what, secret, out)
			}
		}
	}
	out, code := start(t)
	refused(t, "the backend's start", out, code != 0)
	out, code = setup(t)
	refused(t, "the setup script", out, code != 0)
	_, err := r.build(c)
	var be *BuildError
	msg := ""
	switch {
	case errors.As(err, &be):
		msg = be.Output
	case err != nil:
		msg = err.Error()
	}
	refused(t, "the Go build", msg, err != nil)

	ents, err := os.ReadDir(filepath.Join(ws, "data"))
	if err != nil || len(ents) != 2 {
		t.Errorf("xbind's data/ now holds %v (%v): something was written through the link", ents, err)
	}
	for _, f := range []string{"data/written-by-backend", "data/planted-by-setup", "apps/p/x.real/data/written-by-backend"} {
		if _, err := os.Lstat(filepath.Join(ws, f)); err == nil {
			t.Errorf("%s was written", f)
		}
	}
}

// resProbe builds a static backend that reads $XBIN_RES_DB as a file,
// appends to it and lists it as a directory, printing what came of each.
func resProbe(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go for the probe")
	}
	src := t.TempDir()
	ckWrite(t, filepath.Join(src, "go.mod"), "module probe"+ckGoMod)
	ckWrite(t, filepath.Join(src, "main.go"), `package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	p := os.Getenv("XBIN_RES_DB")
	b, err := os.ReadFile(p)
	fmt.Printf("read db=%s %v\n", strings.TrimSpace(string(b)), err)
	if f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0); err != nil {
		fmt.Println("append db=refused")
	} else {
		_, err = f.WriteString("PLANTED")
		f.Close()
		fmt.Printf("append db=%v\n", err)
	}
	ents, err := os.ReadDir(p)
	names := []string{}
	for _, e := range ents {
		names = append(names, e.Name())
	}
	fmt.Printf("list db=%s %v\n", strings.Join(names, ","), err != nil)
	if err := os.WriteFile(p+"/in-dir", []byte("x"), 0o644); err == nil {
		fmt.Println("write in db=ok")
	}
}
`)
	bin := filepath.Join(src, "probe")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("probe: %v %s", err, out)
	}
	return bin
}

// covers D257 — a resource's path that lies INSIDE the resource is the
// backend's own to replace, and nothing is ever bound at it. A sqlite
// resource hands its backend <view>/<name>.sqlite; the backend made that
// name a directory and, as its next generation starts, turns it into a link
// to the owner token. The view is what is bound, whatever is at the name:
// the link leads nowhere in the sandbox. (The runner asked the disk what
// the path was and bound a directory there by its path: the new generation
// got the token, read-write, at its database's path — any file xbind can
// open, for any tile with a backend and a sqlite resource. The audit of
// 2026-11-27 did not have this one. The first fix bound the directory
// without following it and refused the swapped start; since the fix round
// the path's kind is read from its shape and never from the disk
// (resourceBinds), so there is no look to race.)
func TestResourceFileSwappedForALink(t *testing.T) {
	fs := ckRootfs(t)
	probe := resProbe(t)
	ws, r, run := ckBackend(t, fs)
	x := filepath.Join(ws, "apps/x")
	ckWrite(t, filepath.Join(x, "marker"), "code")
	token := filepath.Join(ws, ".xbin/token")
	ckWrite(t, token, "OWNER-TOKEN-SECRET")
	ckWrite(t, filepath.Join(ws, "data/users.json"), "USERS-FILE-SECRET")
	mount := filepath.Join(ws, ".xbin/resenc/apps~x/db") // the resource's decrypted view
	db := filepath.Join(mount, "db.sqlite")
	setMounted(t, mount, true) // (no FUSE here: main binds a view only when it is mounted)
	c := &registry.Component{Path: "apps/x", Dir: x, Scope: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	dir := filepath.Join(run, util.CompKey(c.Path))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"XBIN_COMPONENT=apps/x", "XBIN_RES_DB=" + db}
	// start builds the generation's sandbox, lets between run (the old
	// generation, still up, at work in the resource), then starts it
	start := func(t *testing.T, between func()) (string, int) {
		t.Helper()
		cmd, h, err := r.sandboxCmd(c, probe, dir, filepath.Join(dir, "g1.sock"), env, sandbox.EgressPolicy{}, "")
		if err != nil {
			return err.Error(), -1
		}
		if between != nil {
			between()
		}
		return ckRun(t, cmd, h)
	}
	intact := func(t *testing.T, out string) {
		t.Helper()
		for _, secret := range []string{"OWNER-TOKEN-SECRET", "USERS-FILE-SECRET"} {
			if strings.Contains(out, secret) {
				t.Errorf("the backend read %s:\n%s", secret, out)
			}
		}
		if b, _ := os.ReadFile(token); string(b) != "OWNER-TOKEN-SECRET" {
			t.Errorf("the owner token was written: %q", b)
		}
		if b, _ := os.ReadFile(filepath.Join(ws, "data/users.json")); string(b) != "USERS-FILE-SECRET" {
			t.Errorf("users.json was written: %q", b)
		}
		if _, err := os.Lstat(filepath.Join(ws, "data/in-dir")); err == nil {
			t.Error("the backend wrote into data/")
		}
	}
	reset := func(t *testing.T) {
		t.Helper()
		ckWrite(t, token, "OWNER-TOKEN-SECRET") // (as it was, whatever a case that failed did to it)
		if err := os.RemoveAll(mount); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(mount, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("a database file", func(t *testing.T) {
		reset(t)
		ckWrite(t, db, "ROWS")
		out, code := start(t, nil)
		if code != 0 || !strings.Contains(out, "read db=ROWS <nil>") || !strings.Contains(out, "append db=<nil>") {
			t.Errorf("exit %d:\n%s", code, out)
		}
		intact(t, out)
	})
	t.Run("a directory at its name", func(t *testing.T) {
		reset(t)
		ckWrite(t, filepath.Join(db, "inside"), "x")
		out, code := start(t, nil)
		if code != 0 || !strings.Contains(out, "list db=inside") || !strings.Contains(out, "write in db=ok") {
			t.Errorf("exit %d:\n%s", code, out)
		}
		if _, err := os.Lstat(filepath.Join(db, "in-dir")); err != nil {
			t.Error("the backend's write did not land in its resource")
		}
		intact(t, out)
	})
	t.Run("a directory swapped for a link to the owner token", func(t *testing.T) {
		reset(t)
		ckWrite(t, filepath.Join(db, "inside"), "x")
		out, code := start(t, func() {
			if err := os.Rename(db, db+".was"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(token, db); err != nil {
				t.Fatal(err)
			}
		})
		if code != 0 || !strings.Contains(out, "read db= ") || !strings.Contains(out, "append db=refused") {
			t.Errorf("exit %d, want a start whose database path leads nowhere:\n%s", code, out)
		}
		intact(t, out)
	})
	t.Run("a directory swapped for a link to data", func(t *testing.T) {
		reset(t)
		ckWrite(t, filepath.Join(db, "inside"), "x")
		out, code := start(t, func() {
			if err := os.Rename(db, db+".was"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(ws, "data"), db); err != nil {
				t.Fatal(err)
			}
		})
		if code != 0 || !strings.Contains(out, "read db= ") || strings.Contains(out, "write in db=ok") {
			t.Errorf("exit %d, want a start whose database path leads nowhere:\n%s", code, out)
		}
		intact(t, out)
	})
	for name, target := range map[string]string{"a link to data": filepath.Join(ws, "data"), "a link to the owner token": token} {
		t.Run(name+" from the start", func(t *testing.T) {
			reset(t)
			if err := os.Symlink(target, db); err != nil {
				t.Fatal(err)
			}
			// the resource's own directory is bound: the link leads nowhere
			// in the sandbox, and a file beside it is the backend's to write
			out, code := start(t, nil)
			if code != 0 || !strings.Contains(out, "read db= ") {
				t.Errorf("exit %d, want a start whose database path leads nowhere:\n%s", code, out)
			}
			intact(t, out)
		})
	}
}
