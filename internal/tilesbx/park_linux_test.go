package tilesbx

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Third review B2: a creation route at a removed tile's path puts the tile
// sandboxes its manager defined aside — stopped, their definitions written
// beside what else moved and dropped from data/sandboxes.json, their state
// renamed there — instead of handing them to the new tile. Nothing is
// deleted.
func TestParkTile(t *testing.T) {
	fe := newFakeEnv(t)
	fe.create(ns("a"))
	fe.want(fe.do(mgr, "POST", "/sandboxes/a/start", nil), http.StatusOK, "")
	fe.running(kMgr, "a")
	state := fe.stateDir(kMgr, "a")
	must(t, os.MkdirAll(filepath.Join(state, "cur"), 0o700))
	dir := t.TempDir()
	moved, err := fe.m.ParkTile("apps/mgr", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(moved, " ") != ".xbin/sbx/"+kMgr.CK()+" data/sandboxes.json#apps/mgr" {
		t.Fatalf("moved %v", moved)
	}
	if n, _ := fe.m.Leftovers("apps/mgr"); n != 0 {
		t.Fatalf("%d definitions left", n)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("the state is still in place: %v", err)
	}
	rel, _ := filepath.Rel(filepath.Join(fe.m.root, ".xbin", "sbx", kMgr.CK()), state)
	if _, err := os.Stat(filepath.Join(dir, ".xbin", "sbx", kMgr.CK(), rel, "cur")); err != nil {
		t.Fatalf("the state aside: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ParkedDefsFile))
	if err != nil {
		t.Fatal(err)
	}
	var f defsFile
	if err := json.Unmarshal(b, &f); err != nil || f.Tiles["apps/mgr"] == nil || f.Tiles["apps/mgr"].Sandboxes["a"] == nil {
		t.Fatalf("the parked definitions: %v %s", err, b)
	}
	live, _ := os.ReadFile(filepath.Join(fe.m.root, "data", "sandboxes.json"))
	if strings.Contains(string(live), `"apps/mgr"`) {
		t.Fatalf("data/sandboxes.json still defines them: %s", live)
	}
}
