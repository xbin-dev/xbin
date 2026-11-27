//go:build linux && integration

// Run with: go test -tags=integration -run 'TestConfinedRoot' ./internal/confine/
// Needs user namespaces and an unpacked rootfs with git (XBIN_TEST_ROOTFS, or
// the repo's .rootfs from `make rootfs`); skips otherwise.
package confine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// rootWorkspace is a workspace with xbind's own trees and a tile, apps/p,
// whose writers replace what lies in it.
func rootWorkspace(t *testing.T) (ws string) {
	t.Helper()
	ws = t.TempDir()
	for f, body := range map[string]string{
		".xbin/token": "OWNER-TOKEN", "data/users.json": "USERS-FILE", "homes/victim/key": "VICTIM-KEY",
		"apps/p/real/data/own.txt": "MINE", "apps/p/real/homes/own.txt": "MINE",
	} {
		p := filepath.Join(ws, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ws
}

// A confined run's working directory and binds that lie in a tile never
// reach what a link on their path leads to (D257): the tile's own session
// turned apps/p/x into a link to the workspace root, so apps/p/x/data is
// xbind's data/ and apps/p/x/homes everyone's homes. Named with their root
// — Cmd.Root, ROIn, RWIn, AtIn, GitIn, GitReadIn — each is refused, naming
// the path, and nothing of the link's target is read or written. (The
// audit's proof of 2026-11-27: the same run with the paths as plain binds
// printed the owner token.)
func TestConfinedRootNeverFollowsALink(t *testing.T) {
	fs := testRootfs(t)
	ws := rootWorkspace(t)
	own := t.TempDir() // a directory of xbind's own the run works in
	if err := os.Symlink(ws, filepath.Join(ws, "apps", "p", "x")); err != nil {
		t.Fatal(err)
	}
	swapped := filepath.Join(ws, "apps", "p", "x", "data")
	Configure(fs)
	defer Configure("")
	ctx := context.Background()
	leak := "cat " + swapped + "/users.json " + swapped + "/own.txt " + filepath.Join(ws, "apps/p/x/.xbin/token") + " 2>&1; echo planted > " + swapped + "/planted; true"
	want := "bind sub " + filepath.Join(ws, "apps", "p", "x") + ": a symlink is in the way"
	for name, run := range map[string]func() (string, error){
		"Root+Dir": func() (string, error) {
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", leak}, Root: ws, Dir: swapped})
			return string(res.Stdout) + string(res.Stderr), err
		},
		"Root+Dir read-only": func() (string, error) {
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", leak}, Root: ws, Dir: swapped, ReadOnlyDir: true})
			return string(res.Stdout) + string(res.Stderr), err
		},
		"Root+DirFrom": func() (string, error) {
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", leak}, Root: ws, Dir: filepath.Join(ws, "apps", "q"), DirFrom: swapped})
			return string(res.Stdout) + string(res.Stderr), err
		},
		"ROIn": func() (string, error) {
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", leak}, Dir: own, Binds: []sandbox.Bind{ROIn(ws, swapped)}}) // bind-ok: the test's own directory
			return string(res.Stdout) + string(res.Stderr), err
		},
		"RWIn": func() (string, error) {
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", leak}, Dir: own, Binds: []sandbox.Bind{RWIn(ws, swapped)}}) // bind-ok: the test's own directory
			return string(res.Stdout) + string(res.Stderr), err
		},
		"AtIn": func() (string, error) {
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", "cat /shown/users.json; echo planted > /shown/planted; true"}, Dir: own, // bind-ok: the test's own directory
				Binds: []sandbox.Bind{AtIn(ws, swapped, "/shown", false)}})
			return string(res.Stdout) + string(res.Stderr), err
		},
		"ROIn nested in the workspace": func() (string, error) {
			// a build's shape: the workspace read-only with its secrets masked, the tile bound inside it
			res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", leak}, Root: ws, Dir: swapped, ReadOnlyDir: true, Binds: []sandbox.Bind{
				RO(ws), MaskOpen(filepath.Join(ws, ".xbin")), Mask(filepath.Join(ws, "data")), Mask(filepath.Join(ws, "homes")), // bind-ok: the workspace root
			}})
			return string(res.Stdout) + string(res.Stderr), err
		},
		"GitIn": func() (string, error) { return GitIn(ctx, ws, swapped, nil, "init", "-q") },
		"GitReadIn": func() (string, error) {
			return GitReadIn(ctx, ws, swapped, "status")
		},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := run()
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("not refused with %q: %v\n%s", want, err, out)
			}
			for _, secret := range []string{"OWNER-TOKEN", "USERS-FILE", "VICTIM-KEY"} {
				if strings.Contains(out, secret) || err != nil && strings.Contains(err.Error(), secret) {
					t.Errorf("the run read %s through the link: %s %v", secret, out, err)
				}
			}
			for _, p := range []string{"data/planted", "data/.git", "data/HEAD", "planted", ".git"} {
				if _, err := os.Lstat(filepath.Join(ws, p)); err == nil {
					t.Errorf("the run wrote %s through the link", p)
					_ = os.RemoveAll(filepath.Join(ws, p)) // (the next form starts clean)
				}
			}
		})
	}
}

// The same forms on a path with no link work as the plain ones do, the
// directory itself at its own path: Root for the working directory, ROIn
// read-only, RWIn read-write, AtIn at another path, alone and nested in a
// read-only bind of the workspace with its secrets masked (a build's shape).
func TestConfinedRootBinds(t *testing.T) {
	fs := testRootfs(t)
	ws := rootWorkspace(t)
	tile := filepath.Join(ws, "apps", "p", "real")
	Configure(fs)
	defer Configure("")
	script := `
echo "pwd=$(pwd)"
echo "own=$(cat data/own.txt 2>/dev/null)"
if (echo x > data/w) 2>/dev/null; then echo write=ok; else echo write=refused; fi
echo "homes=$(cat "$H/own.txt" 2>/dev/null)"
if (echo x > "$H/w") 2>/dev/null; then echo hwrite=ok; else echo hwrite=refused; fi
echo "at=$(cat /shown/own.txt 2>/dev/null)"
echo "token=$(cat "$WS/.xbin/token" 2>/dev/null)"
echo "users=$(cat "$WS/data/users.json" 2>/dev/null)"
`
	for _, c := range []struct {
		name string
		cmd  Cmd
		want map[string]string
	}{
		{"read-write dir", Cmd{Root: ws, Dir: tile, Binds: []sandbox.Bind{AtIn(ws, filepath.Join(tile, "data"), "/shown", true)}},
			map[string]string{"pwd": tile, "own": "MINE", "write": "ok", "at": "MINE", "token": "", "users": ""}},
		{"read-only dir, a read-write bind in it", Cmd{Root: ws, Dir: tile, ReadOnlyDir: true, Binds: []sandbox.Bind{RWIn(ws, filepath.Join(tile, "homes"))}},
			map[string]string{"pwd": tile, "own": "MINE", "write": "refused", "homes": "MINE", "hwrite": "ok", "token": ""}},
		{"a build's shape", Cmd{Root: ws, Dir: tile, ReadOnlyDir: true, Binds: []sandbox.Bind{
			RO(ws), MaskOpen(filepath.Join(ws, ".xbin")), Mask(filepath.Join(ws, "data")), Mask(filepath.Join(ws, "homes")), // bind-ok: the workspace root
			ROIn(ws, filepath.Join(tile, "homes")),
		}}, map[string]string{"pwd": tile, "own": "MINE", "write": "refused", "homes": "MINE", "hwrite": "refused", "token": "", "users": ""}},
		{"the root itself", Cmd{Root: ws, Dir: ws, ReadOnlyDir: true},
			map[string]string{"pwd": ws, "token": "OWNER-TOKEN", "users": "USERS-FILE"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := c.cmd
			cmd.Argv, cmd.Env = []string{"sh", "-c", script}, []string{"WS=" + ws, "H=" + filepath.Join(tile, "homes")}
			res, err := Run(context.Background(), cmd)
			if err != nil {
				t.Fatalf("%v\n%s%s", err, res.Stdout, res.Stderr)
			}
			got := map[string]string{}
			for _, l := range strings.Split(strings.TrimSpace(string(res.Stdout)), "\n") {
				k, v, _ := strings.Cut(l, "=")
				got[k] = v
			}
			for k, w := range c.want {
				if got[k] != w {
					t.Errorf("%s = %q, want %q", k, got[k], w)
				}
			}
			_ = os.Remove(filepath.Join(tile, "data", "w"))
			_ = os.Remove(filepath.Join(tile, "homes", "w"))
		})
	}
	// a path outside the root is refused, never bound by its own path
	outside := t.TempDir()
	if _, err := Run(context.Background(), Cmd{Argv: []string{"true"}, Root: ws, Dir: outside}); err == nil || !strings.Contains(err.Error(), "not a clean relative path inside it") {
		t.Errorf("a Dir outside its Root: %v", err)
	}
}

// The race the fix closes, as a second line: while a directory on the path
// is exchanged with a link to the workspace root as fast as the kernel
// allows, every confined run names the tile's own directory or does not
// start. None can win: the walk from the root opens each component without
// following a link, so the file it ends on — the one mounted — is a
// directory that was linked into the tile's own tree, or the walk failed.
func TestConfinedRootSwapRace(t *testing.T) {
	fs := testRootfs(t)
	ws := rootWorkspace(t)
	real, link := filepath.Join(ws, "apps", "p", "real"), filepath.Join(ws, "apps", "p", "l")
	if err := os.Symlink(ws, link); err != nil {
		t.Fatal(err)
	}
	Configure(fs)
	defer Configure("")
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, real, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	dir := filepath.Join(real, "data")
	seen := map[string]int{}
	for i := 0; i < 150; i++ {
		res, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c", "cat users.json own.txt 2>/dev/null; true"}, Root: ws, Dir: dir, ReadOnlyDir: true})
		out := strings.TrimSpace(string(res.Stdout))
		switch {
		case err != nil && strings.Contains(err.Error(), "a symlink is in the way"):
			out = "refused"
		case err != nil:
			t.Fatalf("run %d: %v", i, err)
		}
		seen[out]++
		if strings.Contains(out, "USERS-FILE") {
			t.Fatalf("run %d read xbind's data/ through the swapped link", i)
		}
	}
	t.Logf("150 runs under the swap: %v", seen)
	if seen["MINE"] == 0 || seen["refused"] == 0 {
		t.Errorf("the swap never showed both states to a run (%v): the test proves nothing", seen)
	}
}

// A run with a network whose sandbox the init refuses to build says why, at
// once: the init ends before it makes the network, and the run once waited
// fifteen seconds for a TUN that never came and answered "egress: i/o
// timeout" — a tile's Go build (NetInternet) whose directory had become a
// link never learned which path.
func TestConfinedRootRefusalWithANetwork(t *testing.T) {
	fs := testRootfs(t)
	ws := rootWorkspace(t)
	if err := os.Symlink(ws, filepath.Join(ws, "apps", "p", "x")); err != nil {
		t.Fatal(err)
	}
	Configure(fs)
	defer Configure("")
	start := time.Now()
	res, err := Run(context.Background(), Cmd{Argv: []string{"true"}, Root: ws, Dir: filepath.Join(ws, "apps", "p", "x", "data"), Net: NetInternet})
	want := "bind sub " + filepath.Join(ws, "apps", "p", "x") + ": a symlink is in the way"
	if _, exit := ExitCode(err); !exit || !strings.Contains(err.Error(), want) {
		t.Errorf("want the init's refusal %q as the run's failure, got %v (%s)", want, err, res.Stderr)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the refusal took %s", d)
	}
	// and a run with a network that starts still gets it
	if res, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c", "ip -o link 2>/dev/null | wc -l; echo up"}, Root: ws, Dir: filepath.Join(ws, "apps", "p", "real"), Net: NetInternet}); err != nil || !strings.Contains(string(res.Stdout), "up") {
		t.Errorf("a run with a network: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
}
