//go:build linux && integration

package confine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// A confined run with a detached mount attached (Mounted): the volume of
// an encrypted home, cloned from its hold (D254), for one of xbind's own
// file tools. It is attached in the run's sandbox and nowhere else; a
// direct run refuses it; a mount that cannot be attached fails the run.
func TestMountedVolume(t *testing.T) {
	fs := testRootfs(t)
	gocryptfs := os.Getenv("XBIN_GOCRYPTFS")
	if gocryptfs == "" {
		gocryptfs, _ = filepath.Abs("../../bin/gocryptfs")
	}
	if out, _ := exec.Command(gocryptfs, "-hh").CombinedOutput(); !strings.Contains(string(out), "xbin-fuse-fd") {
		why := "no gocryptfs with -xbin-fuse-fd at " + gocryptfs + " (make helpers, or GOCRYPTFS_LOCAL=1 make gocryptfs)"
		if os.Getenv("XBIN_E2E_REQUIRE") == "1" {
			t.Fatal(why)
		}
		t.Skip(why)
	}
	key := func() *os.File {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString("a-test-password-not-a-real-one\n")
		w.Close()
		t.Cleanup(func() { r.Close() })
		return r
	}
	cipher := filepath.Join(t.TempDir(), "vol")
	if err := os.Mkdir(cipher, 0o700); err != nil {
		t.Fatal(err)
	}
	// the volume holds directories this user cannot open (the overlay's
	// work directory is mode 000; in sub-uid mode files of other uids): the
	// test's own tree goes the way xbind removes such a tree
	t.Cleanup(func() {
		Configure(fs)
		defer Configure("")
		if err := RemoveAll(context.Background(), cipher); err != nil {
			t.Errorf("remove the test's volume: %v", err)
		}
	})
	opts := sandbox.HoldOptions{HostUID: os.Getuid(), HostGID: os.Getgid()}
	if err := sandbox.InitVolume(sandbox.HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: key()}, opts); err != nil {
		t.Fatalf("create the volume: %v", err)
	}
	hd, err := sandbox.StartHoldWith(sandbox.HoldSpec{
		Volume:   &sandbox.HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: key()},
		Overlays: []sandbox.HoldOverlay{{Name: "own", Upper: "home", Work: "work"}},
	}, opts)
	if err != nil {
		t.Fatalf("start the stack: %v", err)
	}
	defer hd.Close()
	raw := func() *os.File {
		f, err := hd.Raw()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}

	Configure(fs)
	defer Configure("")
	ctx := context.Background()
	const at = "/mnt/home-volume"

	res, err := Run(ctx, Cmd{
		Argv:   []string{"sh", "-c", "echo from-a-confined-run > " + at + "/home/f && ls " + at + " && cat " + at + "/home/f && du -sb " + at + "/home | cut -f1"},
		Binds:  []sandbox.Bind{Mounted(raw(), at, false)},
		FSCaps: true,
	})
	if err != nil {
		t.Fatalf("a run with the volume: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	for _, want := range []string{"home", "work", "from-a-confined-run"} {
		if !strings.Contains(string(res.Stdout), want) {
			t.Fatalf("no %q in:\n%s", want, res.Stdout)
		}
	}
	// read-only
	res, err = Run(ctx, Cmd{
		Argv:  []string{"sh", "-c", "cat " + at + "/home/f; echo no > " + at + "/home/g"},
		Binds: []sandbox.Bind{Mounted(raw(), at, true)},
	})
	if err == nil || !strings.Contains(string(res.Stdout), "from-a-confined-run") || !strings.Contains(string(res.Stderr)+err.Error(), "Read-only file system") {
		t.Fatalf("a read-only mount: err %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	// nothing of it on the host: not at the destination, not in the mount table
	if _, err := os.Lstat(at); err == nil {
		t.Fatalf("%s exists on the host", at)
	}
	if b, _ := os.ReadFile("/proc/self/mountinfo"); strings.Contains(string(b), at) || strings.Contains(string(b), filepath.Dir(cipher)) {
		t.Fatal("the host's mount table names the volume")
	}
	// a mount that cannot be attached fails the run — nothing is bound in its place
	closed := raw()
	closed.Close()
	if res, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", "echo RAN-''IT; ls " + at}, Binds: []sandbox.Bind{Mounted(closed, at, false)}}); err == nil || strings.Contains(string(res.Stdout), "RAN-IT") {
		t.Fatalf("a run started without its mount: %v\n%s", err, res.Stdout)
	}
	// without isolation there is no namespace to attach it in: refused, nothing run
	Configure("")
	marker := filepath.Join(t.TempDir(), "ran")
	_, err = Run(ctx, Cmd{Argv: []string{"sh", "-c", "touch " + marker}, Binds: []sandbox.Bind{Mounted(raw(), at, false)}})
	if !errors.Is(err, ErrNeedsIsolation) {
		t.Fatalf("a direct run with a mount: %v", err)
	}
	if _, err := os.Lstat(marker); err == nil {
		t.Fatal("the direct run ran")
	}
	if _, err := StartTTY(Cmd{Argv: []string{"true"}, Binds: []sandbox.Bind{Mounted(raw(), at, false)}}, 80, 24); !errors.Is(err, ErrNeedsIsolation) {
		t.Fatalf("a direct interactive run with a mount: %v", err)
	}
}
