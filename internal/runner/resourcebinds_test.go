package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// A sqlite resource's file need not exist: its view is what is bound, so a
// fresh database, and the -wal/-shm files sqlite writes beside it, land in
// the resource. A filesystem resource's view is bound itself. Each is named
// from .xbin/resenc by its relative path, never followed (D257); what the
// rules refuse is TestMainResourceBinds'.
func TestResourceBinds(t *testing.T) {
	r := &Runner{Root: t.TempDir(), states: map[string]*state{}}
	vs := giveVolumes(t, r)
	resenc := filepath.Join(r.Root, ".xbin", "resenc")
	dbDir, fsDir := vs.view("apps~sql-ui", "db"), vs.view("apps~sql-ui", "store")
	dbPath := filepath.Join(dbDir, "db.sqlite") // fresh sqlite: the file does NOT exist yet

	env := []string{
		"XBIN_RES_DB=" + dbPath,            // sqlite (file) → its view
		"XBIN_RES_STORE=" + fsDir,          // filesystem → the view itself
		"XBIN_RES_AGAIN=" + fsDir,          // the same view → once
		"XBIN_RES_KVX=res:apps/sql-ui/kvx", // kv → not a path, skip
		"XBIN_SOCKET=/tmp/x/g0.sock",       // outside root → skip
		"PATH=/usr/bin",                    // not a resource
	}

	c := &registry.Component{Path: "apps/sql-ui", Scope: "apps/sql-ui"}
	binds, err := r.dataBinds(c, env, had(r, c, env))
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
