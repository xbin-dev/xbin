package sandbox

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
)

// TestReadGuardKernelInstall applies the real Landlock read guard in a child
// process and checks the kernel denies reading a "secret" file while
// everything legitimate stays readable — no sandbox or privileges needed
// (Landlock is unprivileged with no_new_privs), so it runs in normal CI.
//
// The layout mirrors the production install (`/opt/xbin/workspace`): the
// workspace root is NESTED, with an sdk/ sibling next to it — the shape that
// regressed on 2026-07-12, when the guard skipped the workspace's whole
// top-level component and thereby read-blocked /opt/xbin/sdk (cat/go build
// failed on world-readable files while ls worked).
func TestReadGuardKernelInstall(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("kernel has no Landlock")
	}
	base := filepath.Join(t.TempDir(), "opt", "xbin") // ← ws root is 4+ levels deep
	root := filepath.Join(base, "workspace")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "allowed", "sub"), 0o755))
	must(os.MkdirAll(filepath.Join(root, ".xbin"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "homes", "alice"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "homes", "bob"), 0o755))
	must(os.MkdirAll(filepath.Join(base, "sdk"), 0o755))
	must(os.WriteFile(filepath.Join(root, "allowed", "f"), []byte("OK"), 0o644))
	must(os.WriteFile(filepath.Join(root, "allowed", "sub", "moveme"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".xbin", "token"), []byte("SECRET"), 0o600))
	must(os.WriteFile(filepath.Join(root, "homes", "alice", "cred"), []byte("mine"), 0o644))
	must(os.WriteFile(filepath.Join(root, "homes", "bob", "cred"), []byte("theirs"), 0o644))
	must(os.WriteFile(filepath.Join(base, "sdk", "xbin.go"), []byte("package xbin"), 0o644))
	// A FILE directly at the workspace root — granted individually, not via a
	// parent dir. REFER is directory-only, so a naive READ_FILE|REFER grant
	// EINVALs here and read-blocks it (AGENTS.md/go.work/CLAUDE.md).
	must(os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("guide"), 0o644))

	cmd := exec.Command(os.Args[0], "-test.run=TestReadGuardChild", "-test.v")
	cmd.Env = append(os.Environ(), "XBIN_READGUARD_CHILD=1", "XBIN_READGUARD_ROOT="+root)
	out, _ := cmd.CombinedOutput()
	switch {
	case bytes.Contains(out, []byte("READGUARD-SKIP")):
		t.Skipf("child couldn't apply Landlock:\n%s", out)
	case bytes.Contains(out, []byte("REFER-DENIED")):
		// The guard broke cross-directory rename — the apt regression. Distinct
		// message so a future breakage points straight at the REFER handling.
		t.Fatalf("read guard denied a cross-directory rename in a granted dir "+
			"(missing LANDLOCK_ACCESS_FS_REFER → apt's partial/->parent rename EXDEVs):\n%s", out)
	case bytes.Contains(out, []byte("SIBLING-DENIED")):
		// The 2026-07-12 regression: a workspace-ADJACENT path (the SDK bind)
		// must stay readable when the workspace root is nested.
		t.Fatalf("read guard denied a workspace-sibling read (the /opt/xbin/sdk "+
			"regression — grant siblings level by level, never skip a whole top component):\n%s", out)
	case bytes.Contains(out, []byte("ROOTFILE-DENIED")):
		// A file granted directly at the workspace root read-blocked because
		// READ_FILE|REFER EINVALs on a non-directory (AGENTS.md/go.work).
		t.Fatalf("read guard denied a workspace-root FILE (REFER is directory-only — "+
			"grant a file READ_FILE without REFER):\n%s", out)
	case bytes.Contains(out, []byte("READGUARD-OK")):
		// secrets denied, everything legitimate allowed — the assertion.
	default:
		t.Fatalf("read guard did not behave (secret readable, or a grant missing):\n%s", out)
	}
}

// TestReadGuardChild is the child half: apply the guard for $XBIN_READGUARD_ROOT
// (secret dirs .xbin/data/homes, own $HOME under AllowUnder — the production
// spec shape), then probe reads. Uses raw opens and exits immediately so
// nothing else touches the filesystem post-restrict.
func TestReadGuardChild(t *testing.T) {
	if os.Getenv("XBIN_READGUARD_CHILD") == "" {
		t.Skip("child-only helper (spawned by TestReadGuardKernelInstall)")
	}
	root := os.Getenv("XBIN_READGUARD_ROOT")
	runtime.LockOSThread() // Landlock binds the calling thread (and its execve heirs)
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		fmt.Println("READGUARD-SKIP no_new_privs:", err)
		os.Exit(0)
	}
	if err := installReadGuard(&ReadGuardSpec{
		Root:       root,
		SecretDirs: []string{".xbin", "data", "homes"},
		AllowUnder: []string{filepath.Join(root, "homes", "alice")},
	}); err != nil {
		fmt.Println("READGUARD-SKIP install:", err)
		os.Exit(0)
	}
	readable := func(p string) bool {
		fd, err := unix.Open(p, unix.O_RDONLY, 0)
		if err == nil {
			unix.Close(fd)
			return true
		}
		return false
	}
	okAllowed := readable(filepath.Join(root, "allowed", "f"))
	okSecret := readable(filepath.Join(root, ".xbin", "token"))
	okSibling := readable(filepath.Join(filepath.Dir(root), "sdk", "xbin.go")) // the SDK bind shape
	okOwnHome := readable(filepath.Join(root, "homes", "alice", "cred"))       // AllowUnder inside a secret dir
	okOtherHome := readable(filepath.Join(root, "homes", "bob", "cred"))       // still masked
	okRootFile := readable(filepath.Join(root, "AGENTS.md"))                   // file granted directly at root
	// Cross-directory rename WITHIN a granted hierarchy (allowed/sub → allowed):
	// must succeed. Landlock (ABI≥2) denies reparenting with EXDEV unless the
	// guard handles+grants REFER — the exact failure that broke `apt`. os.Rename
	// surfaces that EXDEV (it doesn't fall back to copy the way `mv` does).
	referErr := os.Rename(filepath.Join(root, "allowed", "sub", "moveme"), filepath.Join(root, "allowed", "moved"))
	switch {
	case referErr != nil:
		fmt.Printf("REFER-DENIED %v\n", referErr)
	case !okSibling:
		fmt.Println("SIBLING-DENIED")
	case !okRootFile:
		fmt.Println("ROOTFILE-DENIED")
	case okAllowed && okOwnHome && !okSecret && !okOtherHome:
		fmt.Println("READGUARD-OK")
	default:
		fmt.Printf("READGUARD-FAIL allowed=%v secret=%v ownHome=%v otherHome=%v rootFile=%v\n",
			okAllowed, okSecret, okOwnHome, okOtherHome, okRootFile)
	}
	os.Exit(0)
}

// TestReadGuardRootFileRewrite pins what the guard means for the files xbind
// writes at the workspace root while sessions are open. The guard grants
// READ_FILE on each child of the root separately, at session start (a rule
// on the root directory itself would cover .xbin/data/homes), and a Landlock
// rule on a file is bound to its inode. So a root file REPLACED during the
// session — a temporary file renamed over it, fsutil.WriteFileAtomic — is a
// new inode with no rule: every read of it in that session is EACCES until
// the next one (an agent found the workspace go.work unreadable right after
// adding a Go tile regenerated it). One rewritten IN PLACE keeps its inode,
// and with it the rule: readable, with the new content — how xbind writes the
// root go.work (fsutil.WriteFileInPlace), and the workspace manifest, which
// a change through the registry's own writer (journal, then in place; D308)
// leaves readable with the change in it. Nor is anything readable that
// appears at the root only after the session started: a new root file, or a
// file in a new top-level directory.
func TestReadGuardRootFileRewrite(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("kernel has no Landlock")
	}
	root := filepath.Join(t.TempDir(), "workspace")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, ".xbin"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "homes", "alice"), 0o755))
	must(os.WriteFile(filepath.Join(root, ".xbin", "token"), []byte("SECRET"), 0o600))
	must(os.WriteFile(filepath.Join(root, "replaced"), []byte("v1"), 0o644))
	must(os.WriteFile(filepath.Join(root, "inplace"), []byte("v1"), 0o644))
	must(os.WriteFile(filepath.Join(root, "xbin.json"), []byte(`{"schema":1}`), 0o644))
	reg, err := registry.Open(root)
	must(err)

	cmd := exec.Command(os.Args[0], "-test.run=^TestReadGuardRewriteChild$", "-test.v")
	cmd.Env = append(os.Environ(), "XBIN_READGUARD_REWRITE_CHILD=1", "XBIN_READGUARD_ROOT="+root)
	stdin, err := cmd.StdinPipe()
	must(err)
	stdout, err := cmd.StdoutPipe()
	must(err)
	// out is what the child printed, read here line by line; its stderr goes
	// to a buffer of its own, which os/exec fills from another goroutine
	// until Wait — one buffer for both was written from two goroutines at
	// once, and now and then came out empty (seen as every assertion below
	// failing at once, one run in a hundred on two cores).
	var out, errOut bytes.Buffer
	cmd.Stderr = &errOut
	must(cmd.Start())
	waited := false
	wait := func() {
		if !waited {
			waited = true
			_ = cmd.Wait()
		}
	}
	defer func() { _ = cmd.Process.Kill(); wait() }()
	sc := bufio.NewScanner(stdout)
	ready := false
	for !ready && sc.Scan() {
		fmt.Fprintln(&out, sc.Text())
		ready = sc.Text() == "REWRITE-READY"
	}
	if !ready {
		wait()
		if bytes.Contains(out.Bytes(), []byte("READGUARD-SKIP")) {
			t.Skipf("child couldn't apply Landlock:\n%s%s", &out, &errOut)
		}
		t.Fatalf("child never installed the guard:\n%s%s", &out, &errOut)
	}
	// As xbind does, outside the session, while it runs:
	must(fsutil.WriteFileAtomic(filepath.Join(root, "replaced"), []byte("v2"), 0o644))
	must(fsutil.WriteFileInPlace(filepath.Join(root, "inplace"), []byte("v2"), 0o644))
	must(os.WriteFile(filepath.Join(root, "created"), []byte("v2"), 0o644))
	must(os.MkdirAll(filepath.Join(root, "newtile"), 0o755))
	must(os.WriteFile(filepath.Join(root, "newtile", "f"), []byte("v2"), 0o644))
	must(reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.ImportMap = map[string]string{"probe": "/c/apps/a/probe.js"}
	}))
	_, _ = stdin.Write([]byte("go\n"))
	for sc.Scan() {
		fmt.Fprintln(&out, sc.Text())
	}
	wait()
	got := out.String()
	t.Logf("child:\n%s%s", got, &errOut)
	if !strings.Contains(got, "inplace=v2\n") {
		t.Errorf("a root file rewritten in place (same inode) must stay readable, with its new content, in a session started before the write")
	}
	if !strings.Contains(got, "replaced=EACCES\n") {
		t.Errorf("a root file replaced by rename was readable in a session started before it: the guard no longer binds root files by inode — " +
			"docs/isolation.md (read guard, Collateral) and the in-place writers of root files can be revisited")
	}
	if !strings.Contains(got, "created=EACCES\n") || !strings.Contains(got, "newtile=EACCES\n") {
		t.Errorf("what appears at the workspace root after the session started was readable in it: " +
			"docs/isolation.md (read guard, Collateral) says it is not")
	}
	if !strings.Contains(got, "manifest=changed\n") {
		t.Errorf("the workspace manifest, changed through the registry's writer, must stay readable with the change in a session started before it")
	}
	if !strings.Contains(got, "secret=EACCES\n") {
		t.Errorf(".xbin must stay unreadable")
	}
	if j := registry.ManifestJournal(root); filepath.Dir(j) != filepath.Join(root, ".xbin") {
		t.Errorf("the manifest's journal %s is not under .xbin, which no terminal reads", j)
	}
}

// TestReadGuardRewriteChild is TestReadGuardRootFileRewrite's child: it
// installs the guard, says REWRITE-READY, waits for a line on stdin (the
// parent rewrote the files meanwhile), then reads them. Raw syscalls on the
// locked thread, as TestReadGuardChild.
func TestReadGuardRewriteChild(t *testing.T) {
	if os.Getenv("XBIN_READGUARD_REWRITE_CHILD") == "" {
		t.Skip("child-only helper (spawned by TestReadGuardRootFileRewrite)")
	}
	root := os.Getenv("XBIN_READGUARD_ROOT")
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		fmt.Println("READGUARD-SKIP no_new_privs:", err)
		os.Exit(0)
	}
	if err := installReadGuard(&ReadGuardSpec{
		Root:       root,
		SecretDirs: []string{".xbin", "data", "homes"},
		AllowUnder: []string{filepath.Join(root, "homes", "alice")},
	}); err != nil {
		fmt.Println("READGUARD-SKIP install:", err)
		os.Exit(0)
	}
	read := func(name string) string {
		fd, err := unix.Open(filepath.Join(root, name), unix.O_RDONLY, 0)
		if errors.Is(err, unix.EACCES) {
			return "EACCES"
		} else if err != nil {
			return err.Error()
		}
		defer unix.Close(fd)
		var b [4096]byte
		n, _ := unix.Read(fd, b[:])
		return string(b[:max(n, 0)])
	}
	manifest := func() string {
		switch m := read("xbin.json"); {
		case strings.Contains(m, `"probe"`):
			return "changed"
		case m == "EACCES":
			return m
		default:
			return "unchanged " + strings.Join(strings.Fields(m), "")
		}
	}
	fmt.Printf("before: replaced=%s inplace=%s\n", read("replaced"), read("inplace"))
	fmt.Println("REWRITE-READY")
	var b [1]byte
	_, _ = unix.Read(0, b[:])
	fmt.Printf("replaced=%s\ninplace=%s\ncreated=%s\nnewtile=%s\nmanifest=%s\nsecret=%s\n", read("replaced"), read("inplace"),
		read("created"), read(filepath.Join("newtile", "f")), manifest(), read(filepath.Join(".xbin", "token")))
	os.Exit(0)
}
