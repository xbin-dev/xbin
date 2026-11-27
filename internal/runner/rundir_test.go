package runner

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Where the sandbox package keeps what a launch makes on the host: beside
// this workspace's run directory in each runtime location, most private
// first — never inside the run directory (every component sandbox mounts
// it) and never under the workspace (a terminal binds it recursively).
func TestLaunchDirs(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "ws")
	tmp := t.TempDir()
	t.Setenv("RUNTIME_DIRECTORY", "/run/xbin:/run/other")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	t.Setenv("TMPDIR", tmp)
	got := LaunchDirs(ws)
	if len(got) != 3 {
		t.Fatalf("LaunchDirs: %v", got)
	}
	for i, base := range []string{"/run/xbin", "/run/user/1000", tmp} {
		rel, err := filepath.Rel(base, got[i])
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("candidate %d is %s, not under %s", i, got[i], base)
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "xbin-") || parts[1] != "sbx" {
			t.Fatalf("candidate %d is %s: want <base>/xbin-<hash>/sbx", i, got[i])
		}
		if strings.HasPrefix(got[i], ws+string(filepath.Separator)) {
			t.Fatalf("candidate %d is under the workspace: %s", i, got[i])
		}
	}
	// the sibling of the run directory this workspace gets in that location
	t.Setenv("RUNTIME_DIRECTORY", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	run := runDirFor(ws)
	if run == filepath.Join(ws, ".xbin", "run") {
		t.Skip("the temp directory is no tmpfs here: the run directory is in the workspace")
	}
	only := LaunchDirs(ws)
	if len(only) != 1 || filepath.Dir(only[0]) != filepath.Dir(run) || filepath.Base(only[0]) == filepath.Base(run) {
		t.Fatalf("launch directory %v, run directory %s: want siblings", only, run)
	}
	// another workspace, another directory
	if other := LaunchDirs(ws + "2"); other[0] == only[0] {
		t.Fatalf("two workspaces share %s", other[0])
	}
}

// xbind's sockets go only into a directory that is this user's own (the
// hold review's L-3). The run directory's name under the temp directory
// is one anybody can work out; whoever makes <tmp>/xbin-<hash> first owns
// what is in it, and could swap the run directory — the gateway's socket,
// every backend's — for one of their own.
func TestRunDirIsThisUsersOwn(t *testing.T) {
	const name = "xbin-0a1b2c3d"
	base := func(t *testing.T) string {
		t.Helper()
		b := filepath.Join(t.TempDir(), "tmp")
		if err := os.Mkdir(b, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(b, 0o777|os.ModeSticky); err != nil { // as /tmp is
			t.Fatal(err)
		}
		return b
	}
	mode := func(t *testing.T, p string) fs.FileMode {
		t.Helper()
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode()
	}
	// private is: the run directory is a new, empty 0700 directory in a
	// 0700 directory of ours that is NOT the named one
	private := func(t *testing.T, b, dir, made string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("no run directory at all: %v", err)
		}
		if made == "" || made == filepath.Join(b, name) || filepath.Dir(made) != b || !strings.HasPrefix(filepath.Base(made), name+"-") || dir != filepath.Join(made, "run") {
			t.Fatalf("run directory %s (made %q): want one beside %s, under a name of its own", dir, made, filepath.Join(b, name))
		}
		for _, d := range []string{made, dir} {
			if m := mode(t, d); !m.IsDir() || m.Perm() != 0o700 {
				t.Fatalf("%s is mode %v", d, m)
			}
		}
	}

	t.Run("nothing there: the named directory, 0700", func(t *testing.T) {
		b := base(t)
		dir, made, err := privateRunDir(b, name)
		if err != nil || made != "" || dir != filepath.Join(b, name, "run") {
			t.Fatalf("%s %q %v", dir, made, err)
		}
		for _, d := range []string{filepath.Join(b, name), dir} {
			if m := mode(t, d); !m.IsDir() || m.Perm() != 0o700 {
				t.Fatalf("%s is mode %v", d, m)
			}
		}
	})
	t.Run("an earlier xbind's own (an upgrade): used again, its stale sockets gone", func(t *testing.T) {
		b := base(t)
		// as every release so far made it: os.MkdirAll(<base>/xbin-<hash>/run, 0700)
		old := filepath.Join(b, name, "run")
		if err := os.MkdirAll(old, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(old, "gateway.sock"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(b, name, "sbx"), 0o700); err != nil { // (the launch directory beside it)
			t.Fatal(err)
		}
		dir, made, err := privateRunDir(b, name)
		if err != nil || made != "" || dir != old {
			t.Fatalf("an existing directory of this user's: %s %q %v", dir, made, err)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Fatalf("the earlier run's sockets are still there: %v", ents)
		}
		if _, err := os.Lstat(filepath.Join(b, name, "sbx")); err != nil {
			t.Fatalf("the launch directory beside it: %v", err)
		}
	})
	t.Run("somebody else's directory under the name", func(t *testing.T) {
		b := base(t)
		theirs := filepath.Join(b, name)
		if err := os.MkdirAll(filepath.Join(theirs, "run"), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(theirs, "run", "planted.sock"), []byte("theirs"), 0o666); err != nil {
			t.Fatal(err)
		}
		was := ownedByUs
		ownedByUs = func(fi fs.FileInfo) bool { // (this test cannot chown: it says whose the directory is)
			if st, _ := os.Lstat(theirs); st != nil && os.SameFile(st, fi) {
				return false
			}
			return was(fi)
		}
		defer func() { ownedByUs = was }()
		dir, made, err := privateRunDir(b, name)
		private(t, b, dir, made, err)
		// nothing of theirs was removed, made or used
		if b, err := os.ReadFile(filepath.Join(theirs, "run", "planted.sock")); err != nil || string(b) != "theirs" {
			t.Fatalf("their directory was touched: %q %v", b, err)
		}
	})
	t.Run("a link under the name", func(t *testing.T) {
		b := base(t)
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.MkdirAll(filepath.Join(elsewhere, "run", "kept"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(elsewhere, "run", "kept", "precious"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, filepath.Join(b, name)); err != nil {
			t.Fatal(err)
		}
		dir, made, err := privateRunDir(b, name)
		private(t, b, dir, made, err)
		// the link was not followed: xbind removes the run directory it
		// finds, and this one is somebody's data
		if _, err := os.Lstat(filepath.Join(elsewhere, "run", "kept", "precious")); err != nil {
			t.Fatalf("the directory behind the link was emptied: %v", err)
		}
	})
	t.Run("this user's, but others can write it", func(t *testing.T) {
		b := base(t)
		loose := filepath.Join(b, name)
		if err := os.Mkdir(loose, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(loose, 0o777); err != nil {
			t.Fatal(err)
		}
		dir, made, err := privateRunDir(b, name)
		private(t, b, dir, made, err)
		if _, err := os.Lstat(filepath.Join(loose, "run")); err == nil {
			t.Fatal("a run directory was made where others can swap it")
		}
	})
	t.Run("a file under the name", func(t *testing.T) {
		b := base(t)
		if err := os.WriteFile(filepath.Join(b, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		dir, made, err := privateRunDir(b, name)
		private(t, b, dir, made, err)
	})
	t.Run("a base anybody can write, not sticky", func(t *testing.T) {
		b := filepath.Join(t.TempDir(), "open")
		if err := os.Mkdir(b, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(b, 0o777); err != nil {
			t.Fatal(err)
		}
		if dir, _, err := privateRunDir(b, name); err == nil || !strings.Contains(err.Error(), "not sticky") {
			t.Fatalf("a run directory in a base whose entries anybody can swap: %s %v", dir, err)
		}
		if ents, _ := os.ReadDir(b); len(ents) != 0 {
			t.Fatalf("something was made there: %v", ents)
		}
	})
	// through runDirFor: the workspace's link names the directory in use
	t.Run("runDirFor", func(t *testing.T) {
		b := base(t)
		t.Setenv("RUNTIME_DIRECTORY", "")
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("TMPDIR", b)
		ws := filepath.Join(t.TempDir(), "ws")
		named := filepath.Dir(LaunchDirs(ws)[0])
		if err := os.Mkdir(named, 0o777); err != nil { // taken, and loose
			t.Fatal(err)
		}
		_ = os.Chmod(named, 0o777)
		run := runDirFor(ws)
		if run == filepath.Join(ws, ".xbin", "run") {
			t.Skip("the temp directory is no tmpfs here: the run directory is in the workspace")
		}
		if strings.HasPrefix(run, named+string(filepath.Separator)) {
			t.Fatalf("the run directory %s is in the directory others can write", run)
		}
		if to, err := os.Readlink(filepath.Join(ws, ".xbin", "run")); err != nil || to != run {
			t.Fatalf("the workspace's link: %q %v, want %s", to, err, run)
		}
	})
}
