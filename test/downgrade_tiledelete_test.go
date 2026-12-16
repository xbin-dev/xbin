//go:build integration

package test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
