package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
)

// A tile whose volume the server has no room for, because it has as many
// FUSE mounts as it allows, says that and where the number is, not only that
// the volume isn't mounted: whoever opened the tile can't read xbind's log.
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
	b.mountMain(resTarget{Scope: "apps/mgr", Name: "db"}, "sqlite") // refused
	why := b.EncryptionHoldReason("apps/mgr")
	if want := "the server's limit of FUSE mounts is reached: mount_max in /etc/fuse.conf"; !strings.Contains(why, want) || !strings.Contains(why, "res:apps/mgr/db") {
		t.Errorf("the hold says %q, want the resource and %q", why, want)
	}
}
