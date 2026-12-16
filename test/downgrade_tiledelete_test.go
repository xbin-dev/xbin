//go:build integration

package test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A deleted tile across a downgrade (D351; docs/compat.md §Deleting a
// tile): this xbind deletes a tile with a vault secret; the previous
// release (XBIN_DOWNGRADE_BIN) boots the workspace, lists no such tile,
// reads none of its secrets, changes nothing in the holding area (it never
// reads data/deleted/) — and a tile it makes at the path is refused by its
// name only if something of the old one were left, which nothing is; this
// xbind afterwards still restores the held one, once the path is free.

// heldTree is every file under data/deleted/ with its bytes.
func heldTree(t *testing.T, ws string) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join(ws, "data", "deleted")
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		out[rel] = string(b)
		return nil
	})
	return out
}

// covers D351 12-compat — a held tile across a real downgrade and back.
func TestDowngradeHeldTile(t *testing.T) {
	old := downgradeBinOrSkip(t)
	h := startDowngradePlain(t)
	const tile = "apps/dgdel"
	if code, body := h.a.do("POST", "/api/xbin/create", `{"path":"`+tile+`","runtime":"static"}`); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	if code, body := h.a.do("PUT", "/api/xbin/vault/"+tile+"/token", `{"value":"s3cret-of-the-old-tile"}`); code != 200 {
		t.Fatalf("vault: %d %s", code, body)
	}
	code, body := h.a.do("POST", "/api/xbin/tiles/delete", `{"tile":"`+tile+`","confirm":"`+tile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	var del struct{ ID string }
	_ = json.Unmarshal([]byte(body), &del)
	held := heldTree(t, h.ws)
	if len(held) < 3 || !strings.Contains(strings.Join(keys(held), " "), "record.json") {
		t.Fatalf("the holding area: %v", keys(held))
	}

	// the previous release: no such tile, no secret, nothing in the area touched
	h.stop(t)
	h.start(t, old)
	if code, body := h.a.do("GET", "/api/xbin/components", ""); code != 200 || strings.Contains(body, `"`+tile+`"`) {
		t.Fatalf("the previous release lists it: %d %s", code, body)
	}
	if code, body := h.a.do("GET", "/api/xbin/vault/"+tile, ""); strings.Contains(body, "token") {
		t.Fatalf("the previous release reads its secret's name: %d %s", code, body)
	}
	h.stop(t)
	if now := heldTree(t, h.ws); !sameTree(now, held) {
		t.Fatalf("the previous release changed the holding area:\nbefore %v\nafter  %v", keys(held), keys(now))
	}

	// this xbind again: the record is there, and the tile comes back
	h.start(t, xbindBin)
	if code, body := h.a.do("GET", "/api/xbin/tiles/deleted", ""); code != 200 || !strings.Contains(body, del.ID) {
		t.Fatalf("after the upgrade the record isn't listed: %d %s", code, body)
	}
	if code, body := h.a.do("POST", "/api/xbin/tiles/deleted/"+del.ID+"/restore", ""); code != 200 {
		t.Fatalf("restore after the downgrade: %d %s", code, body)
	}
	if code, body := h.a.do("GET", "/api/xbin/components", ""); code != 200 || !strings.Contains(body, `"`+tile+`"`) {
		t.Fatalf("not back: %d %s", code, body)
	}
	if code, body := h.a.do("GET", "/api/xbin/vault/"+tile, ""); code != 200 || !strings.Contains(body, "token") {
		t.Fatalf("its secret isn't back: %d %s", code, body)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sameTree(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// covers D352 12-compat — a wipe a crash left under way, across a real
// downgrade: the previous release leaves the wiping record and everything
// it holds alone (it never reads data/deleted/), and this xbind afterwards
// goes on with the wipe to its end — nothing held, the log's line written.
func TestDowngradeWipingTile(t *testing.T) {
	old := downgradeBinOrSkip(t)
	h := startDowngradePlain(t)
	const tile = "apps/dgwipe"
	if code, body := h.a.do("POST", "/api/xbin/create", `{"path":"`+tile+`","runtime":"static"}`); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	code, body := h.a.do("POST", "/api/xbin/tiles/delete", `{"tile":"`+tile+`","confirm":"`+tile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	var del struct{ ID string }
	_ = json.Unmarshal([]byte(body), &del)
	h.stop(t)
	// as a crash mid-wipe leaves it: begun, its first step done
	recPath := filepath.Join(h.ws, "data", "deleted", del.ID, "record.json")
	raw, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	rec["state"] = "wiping"
	rec["wipe"] = map[string]any{"by": map[string]any{"via": "schedule"}, "began": "2026-12-16T12:00:00Z",
		"steps": []map[string]any{{"n": 0, "op": "prepare", "done": true}, {"n": 1, "op": "backup-keys", "done": false}},
		"shred": []map[string]any{{"hold": "data/deleted/" + del.ID, "viable": false, "why": "a test's disk"}}}
	raw, _ = json.MarshalIndent(rec, "", " ")
	if err := os.WriteFile(recPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	held := heldTree(t, h.ws)

	// the previous release: no such tile, nothing in the area touched
	h.start(t, old)
	if code, body := h.a.do("GET", "/api/xbin/components", ""); code != 200 || strings.Contains(body, `"`+tile+`"`) {
		t.Fatalf("the previous release lists it: %d %s", code, body)
	}
	h.stop(t)
	if now := heldTree(t, h.ws); !sameTree(now, held) {
		t.Fatalf("the previous release changed the holding area:\nbefore %v\nafter  %v", keys(held), keys(now))
	}

	// this xbind: the wipe goes on to its end
	h.start(t, xbindBin)
	deadline := time.Now().Add(2 * time.Minute)
	for {
		code, body := h.a.do("GET", "/api/xbin/tiles/deleted", "")
		if code == 200 && !strings.Contains(body, del.ID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the wipe didn't go on: %d %s", code, body)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if left := heldTree(t, h.ws); len(left) != 1 { // the log alone
		t.Errorf("the holding area after the wipe: %v", keys(left))
	}
	log, _ := os.ReadFile(filepath.Join(h.ws, "data", "deleted", "log.jsonl"))
	if !strings.Contains(string(log), `"op":"wiped","id":"`+del.ID+`"`) {
		t.Errorf("no wiped line: %s", log)
	}
}
