//go:build unix

package sandbox

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

// useBaseDir sets the base directory for one test and puts back what was
// set before.
func useBaseDir(t *testing.T, dir string) {
	t.Helper()
	baseDir.RLock()
	old := baseDir.dir
	baseDir.RUnlock()
	t.Cleanup(func() { leaveBaseDir(old) })
	if err := SetBaseDir(dir); err != nil {
		t.Fatalf("SetBaseDir(%s): %v", dir, err)
	}
}

// leaveBaseDir lets go of the base directory — its lock too, as a process
// that exits does — and names old (a test's earlier one, never locked).
func leaveBaseDir(old string) {
	baseDir.Lock()
	defer baseDir.Unlock()
	if baseDir.lock != nil {
		baseDir.lock.Close()
		baseDir.lock = nil
	}
	baseDir.dir = old
}

func names(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// The base directory is one only this user can write: made 0700, never a
// link, never somebody else's, never in a directory others can write.
func TestSetBaseDir(t *testing.T) {
	baseDir.RLock()
	old := baseDir.dir
	baseDir.RUnlock()
	defer leaveBaseDir(old)
	top := t.TempDir()
	dir := filepath.Join(top, "xbin-ab12cd34", "sbx")
	if err := SetBaseDir(dir); err != nil {
		t.Fatalf("a new directory: %v", err)
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the base directory: %v %v", fi, err)
	}
	if launchBaseDir() != dir {
		t.Fatalf("launches use %q", launchBaseDir())
	}
	// one that is there with a wider mode is narrowed
	wide := filepath.Join(top, "xbin-ab12cd34", "wide")
	if err := os.Mkdir(wide, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(wide, 0o777)
	if err := SetBaseDir(wide); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(wide); fi.Mode().Perm() != 0o700 {
		t.Fatalf("a wide directory stayed mode %o", fi.Mode().Perm())
	}

	refused := func(what, dir, says string) {
		t.Helper()
		before := launchBaseDir()
		err := SetBaseDir(dir)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", what, err, says)
		}
		if launchBaseDir() != before {
			t.Errorf("%s: the refused directory was taken", what)
		}
	}
	// a link where the directory should be — to a directory of ours, even
	real := filepath.Join(top, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(top, "xbin-ab12cd34", "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	refused("a link", link, "is not a directory")
	file := filepath.Join(top, "xbin-ab12cd34", "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	refused("a file", file, "")
	// a parent other users write: they could move the directory away
	shared := filepath.Join(top, "shared")
	if err := os.Mkdir(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(shared, 0o1777)
	refused("a parent others can write", filepath.Join(shared, "sbx"), "can be written by other users")
	// a link planted where the PARENT goes (the name under the temp
	// directory is one anybody can work out): refused before anything is
	// made, so nothing appears behind the link
	behind := filepath.Join(top, "behind")
	if err := os.Mkdir(behind, 0o700); err != nil {
		t.Fatal(err)
	}
	planted := filepath.Join(top, "xbin-planted")
	if err := os.Symlink(behind, planted); err != nil {
		t.Fatal(err)
	}
	refused("a link for a parent", filepath.Join(planted, "sbx"), "is not a directory")
	if ents, _ := os.ReadDir(behind); len(ents) != 0 {
		t.Errorf("a planted link: %d entries were made behind it", len(ents))
	}
	// somebody else's: the system's temp directory is root's (and the name
	// under it is one anybody could have taken first) — or, where this
	// user has a /tmp of its own (a sandbox's private tmpfs), the root
	// directory; as root, or where both are this user's, there is none
	t.Run("another user's parent", func(t *testing.T) {
		parent := ""
		for _, d := range []string{"/tmp", "/"} {
			if fi, err := os.Lstat(d); err == nil && fi.IsDir() && int(fi.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
				parent = d
				break
			}
		}
		if parent == "" {
			t.Skip("no directory here is another user's: /tmp and / are this user's")
		}
		never := filepath.Join(parent, "xbin-test-never-made-"+filepath.Base(top))
		before := launchBaseDir()
		if err := SetBaseDir(never); err == nil || !strings.Contains(err.Error(), "belongs to another user") {
			t.Errorf("under %s: %v, want %q", parent, err, "belongs to another user")
		}
		if launchBaseDir() != before {
			t.Error("the refused directory was taken")
		}
		if _, err := os.Lstat(never); err == nil {
			t.Errorf("a directory was made under another user's parent before it was refused")
			_ = os.Remove(never) // (the test's own, empty)
		}
	})
}

// The sweep takes what a launch leaves — a spec file, an empty mount
// point — by its exact name and kind, and nothing else.
func TestSweepBaseDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sbx")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(dir, 0o700))
	file := func(name string) { must(os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)) }
	mkd := func(name string) { must(os.MkdirAll(filepath.Join(dir, name), 0o700)) }
	// a launch's leftovers
	file("bx-spec-123456789.json")
	file("bx-spec-7.json")
	mkd("bxroot.4242")
	mkd("bxhold.99")
	// not a launch's: other names, the right name on the wrong kind of
	// thing, and a mount point that is not empty
	file("bx-spec-.json")
	file("bx-spec-12.json.bak")
	file("xbx-spec-12.json")
	file("notes.txt")
	file("bxroot.77")      // a file under a mount point's name
	mkd("bx-spec-55.json") // a directory under a spec's name
	mkd("bxroot.abc")
	mkd("bxroot.5/kept") // not empty: rmdir leaves it
	mkd("bxhold.")
	mkd("other")
	outside := filepath.Join(filepath.Dir(dir), "outside")
	must(os.Mkdir(outside, 0o700))
	must(os.WriteFile(filepath.Join(outside, "precious"), []byte("x"), 0o600))
	must(os.Symlink(outside, filepath.Join(dir, "bxroot.31337")))                                  // a link under a mount point's name
	must(os.Symlink(filepath.Join(outside, "precious"), filepath.Join(dir, "bx-spec-31337.json"))) // … and a spec's

	sweepBaseDir(dir)
	want := "bx-spec-.json bx-spec-12.json.bak bx-spec-31337.json bx-spec-55.json bxhold. bxroot.31337 bxroot.5 bxroot.77 bxroot.abc notes.txt other xbx-spec-12.json"
	if got := names(t, dir); got != want {
		t.Fatalf("after the sweep:\n got %s\nwant %s", got, want)
	}
	if got := names(t, outside); got != "precious" {
		t.Fatalf("the sweep reached outside: %s", got)
	}
	if got := names(t, filepath.Join(dir, "bxroot.5")); got != "kept" {
		t.Fatalf("a mount point that is not empty was emptied: %s", got)
	}
	// SetBaseDir sweeps
	file("bx-spec-1.json")
	mkd("bxhold.1")
	useBaseDir(t, dir)
	if got := names(t, dir); got != want {
		t.Fatalf("after SetBaseDir:\n got %s\nwant %s", got, want)
	}
}

// baseHolderEnv makes the test binary play ANOTHER process that uses a
// base directory (TestBaseDirHolder): it names the directory.
const baseHolderEnv = "XBIN_TEST_BASEDIR_HOLDER"

// TestBaseDirHolder is that other process, not a test of its own: it
// takes the directory as xbind does, says what it found once it has it,
// and holds it until its stdin closes.
func TestBaseDirHolder(t *testing.T) {
	dir := os.Getenv(baseHolderEnv)
	if dir == "" {
		t.Skip("a helper process of TestBaseDirSweepLeavesAnotherProcessAlone")
	}
	if err := SetBaseDir(dir); err != nil {
		fmt.Printf("HOLDER-FAILED %v\n", err)
		return
	}
	fmt.Printf("HOLDER-HAS [%s]\n", names(t, dir))
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// A sweep never takes what ANOTHER process's live launch has in the base
// directory (the review's L-1: rmdir of a mount point that is mounted in
// another process's namespace succeeds, and detaches the tmpfs under its
// init). Every process using the directory holds a shared lock on it; a
// sweep needs the exclusive one, so it runs only for a process that is
// alone there. One that is not takes the directory, does not sweep — and
// what was left is swept by the next process that starts alone.
func TestBaseDirSweepLeavesAnotherProcessAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "xbin-0a1b2c3d", "sbx")
	baseDir.RLock()
	old := baseDir.dir
	baseDir.RUnlock()
	defer leaveBaseDir(old)
	type holder struct {
		cmd   *exec.Cmd
		stdin io.WriteCloser
		says  string
	}
	start := func() *holder {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestBaseDirHolder$", "-test.v")
		cmd.Env = append(os.Environ(), baseHolderEnv+"="+dir)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		h := &holder{cmd: cmd, stdin: in}
		t.Cleanup(func() { in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() })
		got := make(chan string, 1)
		go func() {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "HOLDER-") {
					got <- sc.Text()
					break
				}
			}
			_, _ = io.Copy(io.Discard, out)
			close(got)
		}()
		select {
		case h.says = <-got:
		case <-time.After(60 * time.Second):
			t.Fatal("the other process never took the directory")
		}
		return h
	}
	stop := func(h *holder) {
		t.Helper()
		h.stdin.Close()
		done := make(chan struct{})
		go func() { _ = h.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("the other process did not exit")
		}
	}
	// what a launch of THIS process has there while it is under way: a
	// mount point, a spec file
	const live = "bx-spec-4242.json bxroot.4242"
	plant := func() {
		t.Helper()
		if err := os.Mkdir(filepath.Join(dir, "bxroot.4242"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bx-spec-4242.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// this process has the directory, and a launch under way in it
	if err := SetBaseDir(dir); err != nil {
		t.Fatal(err)
	}
	plant()
	// another process starts on the same directory: it uses it, and
	// sweeps nothing
	b := start()
	if b.says != "HOLDER-HAS ["+live+"]" {
		t.Fatalf("a second process on a directory in use: %q — it swept this process's live launch, or could not take the directory", b.says)
	}
	if got := names(t, dir); got != live {
		t.Fatalf("after a second process started: %q", got)
	}
	// this process goes; the second is still there. A third does not sweep
	// either: the launch could as well be the second's
	leaveBaseDir(old)
	c := start()
	if c.says != "HOLDER-HAS ["+live+"]" {
		t.Fatalf("a third process, with the second still running: %q", c.says)
	}
	// calling again in a process that holds the directory does not make it
	// "alone": others are still there
	stop(c)
	if err := SetBaseDir(dir); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); got != live {
		t.Fatalf("a process that came back while another still runs swept: %q", got)
	}
	leaveBaseDir(old)
	// everybody gone: what is left IS a leftover, and the next start,
	// alone, sweeps it
	stop(b)
	d := start()
	if d.says != "HOLDER-HAS []" {
		t.Fatalf("a process that starts alone: %q — the leftovers were not swept", d.says)
	}
	stop(d)
	if got := names(t, dir); got != "" {
		t.Fatalf("after a start alone: %q", got)
	}
}
