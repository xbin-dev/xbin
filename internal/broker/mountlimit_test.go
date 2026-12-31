package broker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
)

// A tile whose volume the server has no room for, because it has as many
// FUSE mounts as it allows, says that and where the number is, not only that
// the volume isn't mounted: whoever opened the tile can't read xbind's log. It
// says so at the start that needs the volume, and may try again.
func TestHoldSaysTheMountLimit(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gocryptfs")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncase \" $* \" in *\" -init \"*) exit 0 ;; esac\n"+
		"echo 'fusermount3: too many FUSE filesystems mounted; mount_max=N can be set in /etc/fuse.conf' >&2\nexit 19\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XBIN_GOCRYPTFS", bin)
	root := t.TempDir()
	for rel, content := range map[string]string{
		"xbin.json":           `{"schema":1}`,
		"apps/mgr/scope.json": `{"resources":{"db":{"type":"sqlite"}}}`,
		"apps/mgr/xbin.json":  `{"runtime":"go","uses":[{"target":"res:apps/mgr/db","role":"writer"}]}`,
	} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(reg, events.NewHub(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	if err := b.barrier.Init("a passphrase"); err != nil {
		t.Fatal(err)
	}
	c, _ := b.Reg.Component("apps/mgr")
	hold, err := b.HoldVolumes(c, "", "", "apps/mgr", 0)
	if err == nil {
		hold.Release()
		t.Fatal("the volume was mounted")
	}
	want := "component apps/mgr is held: it uses the encrypted resource res:apps/mgr/db, and " + resenc.ErrMountLimit.Error()
	if err.Error() != want || !errors.Is(err, resenc.ErrMountLimit) {
		t.Errorf("the start says %q, want %q", err, want)
	}
	if why := b.EncryptionHoldReason("apps/mgr"); why != "" {
		t.Errorf("a mount that failed keeps the tile from trying again: %q", why)
	}
}
