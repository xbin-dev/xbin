package runner

import (
	"os"
	"path/filepath"
	"testing"
)

// A sqlite resource's file need not exist: its view is what is bound, so a
// fresh database, and the -wal/-shm files sqlite writes beside it, land in
// the resource. A filesystem resource's view is bound itself. Each is named
// from .xbin/resenc by its relative path, never followed (D257); what the
// rules refuse is TestMainResourceBinds'.
func TestResourceBinds(t *testing.T) {
	root := t.TempDir()
	resenc := filepath.Join(root, ".xbin", "resenc")
	dbDir := filepath.Join(resenc, "apps~sql-ui", "db")
	fsDir := filepath.Join(resenc, "apps~sql-ui", "store")
	for _, d := range []string{dbDir, fsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		setMounted(t, d, true)
	}
	dbPath := filepath.Join(dbDir, "db.sqlite") // fresh sqlite: the file does NOT exist yet

	env := []string{
		"XBIN_RES_DB=" + dbPath,            // sqlite (file) → its view
		"XBIN_RES_STORE=" + fsDir,          // filesystem → the view itself
		"XBIN_RES_AGAIN=" + fsDir,          // the same view → once
		"XBIN_RES_KVX=res:apps/sql-ui/kvx", // kv → not a path, skip
		"XBIN_SOCKET=/tmp/x/g0.sock",       // outside root → skip
		"PATH=/usr/bin",                    // not a resource
	}

	binds, err := resourceBinds(env, root, "apps/sql-ui", "apps/sql-ui")
	if err != nil || len(binds) != 2 {
		t.Fatalf("%+v %v, want the two views", binds, err)
	}
	bound := map[string]bool{}
	for _, b := range binds {
		if b.RO || b.Source() != b.Dst {
			t.Errorf("resource bind must be rw + same src/dst: %+v", b)
		}
		if b.Src != resenc || b.Sub == "" {
			t.Errorf("the bind of %s is named %+v, want it from %s by its relative path", b.Dst, b, resenc)
		}
		bound[b.Source()] = true
	}
	if !bound[dbDir] || !bound[fsDir] {
		t.Errorf("want the views %q and %q bound; bound=%v", dbDir, fsDir, bound)
	}
	if _, err := os.Stat(dbPath); err == nil {
		t.Errorf("test setup wrong: db should not exist yet")
	}
}
