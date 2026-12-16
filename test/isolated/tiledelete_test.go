//go:build linux && integration

package isolated

// tiledelete_test.go — deleting a tile on a real `xbind --isolate` (D351):
// a probe tile with a running backend, a kv value, a file in its encrypted
// volume, a terminal layer, a scheduled job and grants both ways is
// deleted; the tile granted to it loses the grant; the path answers 404 and
// nothing of the tile is at any path xbind reads for it; a new tile made
// there inherits nothing; a restore is refused while that one stands; once
// it is deleted too, the first comes back in place — its backend runs on
// its own data, its grants are offered back, its job is there again. The
// same for a partitioned tile: a person's data in their partition goes and
// comes back with it.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// tdDelete deletes tile as hdr's person, answering the record's id.
func tdDelete(t *testing.T, e *psEnv, tile string, hdr xbindtest.Header) string {
	t.Helper()
	var out struct {
		ID      string `json:"id"`
		Unbound struct {
			Grants []struct{ From, Target string }
		} `json:"unbound"`
	}
	e.d.Must(t, "POST", "/api/xbin/tiles/delete", map[string]any{"tile": tile, "confirm": tile}, 200, hdr).Decode(t, &out)
	if out.ID == "" {
		t.Fatal("no record id")
	}
	return out.ID
}

// tdStores are the paths xbind reads for tile that a delete must have
// emptied (the registry's name stores, its scope's data, its terminal
// layer, its deployment record).
func tdStores(ws, tile string) []string {
	ck, sk, tk := util.CompKey(tile), util.ScopeKey(tile), util.TileKey(tile)
	rels := []string{tile, "data/vault/" + ck + ".json", ".xbin/term/" + ck, ".xbin/env/" + ck, ".xbin/build/" + ck,
		".xbin/cache/tile/" + ck, ".xbin/log/" + ck + ".log", "data/resources-enc/" + sk, "data/resources/" + sk,
		"data/deployments/" + tk + ".json", "data/partitions/" + tk, ".xbin/term-part/" + tk}
	var out []string
	for _, rel := range rels {
		if _, err := os.Lstat(filepath.Join(ws, filepath.FromSlash(rel))); err == nil {
			out = append(out, rel)
		}
	}
	return out
}

// covers D351 — a live tile's delete and restore, end to end.
func TestDeleteLiveTileAndRestore(t *testing.T) {
	e := psSetup(t)
	d := e.d
	ws := d.Workspace()
	const tile, cons = "apps/dl", "apps/dlc"
	psWrite(t, d, tile, "")
	psWrite(t, d, cons, "")
	d.Grant(t, cons, tile, "writer")
	d.Grant(t, tile, "res:"+cons+"/kv", "reader")
	carol := e.as("carol") // an admin, in her own session
	e.put(t, "/api/"+tile+"/kv/kv/k1", "the old tile's value")
	e.put(t, "/api/"+tile+"/fs/files/f1", "the old tile's file")
	if out, code := d.RunInSession(t, tile, "echo held > /etc/held-marker && cat /etc/held-marker", carol...); code != 0 || !strings.Contains(out, "held") {
		t.Fatalf("the terminal layer: %d %s", code, out)
	}
	var job struct{ ID, State string }
	jr := d.Call(t, "POST", "/api/xbin/agent/jobs", map[string]any{"tile": tile, "name": "Nightly", "cadence": "@daily", "prompt": "p"}, carol...)
	if jr.Status == 200 {
		jr.Decode(t, &job)
	} else {
		t.Logf("no scheduled job on this daemon (%d %s): that part is checked by the unit tests", jr.Status, jr)
	}
	// a delete by the tile's backend, a tile's frame or the workspace agent is refused (the unit table has every principal)
	d.Must(t, "POST", "/api/xbin/tiles/delete", map[string]any{"tile": tile, "confirm": tile}, 403, e.fr(t, tile, "carol"))

	id := tdDelete(t, e, tile, carol[0])
	if r := d.Call(t, "GET", "/api/"+tile+"/kv/kv/k1", nil); r.Status != 404 {
		t.Errorf("its API after the delete: %d %s", r.Status, r)
	}
	if r := d.Call(t, "GET", "/c/"+tile+"/", nil); r.Status != 404 {
		t.Errorf("its page after the delete: %d", r.Status)
	}
	if left := tdStores(ws, tile); len(left) > 0 {
		t.Errorf("left at their places: %v", left)
	}
	var grants struct {
		Grants []struct{ From, Target string }
	}
	d.Must(t, "GET", "/api/xbin/grants", nil, 200).Decode(t, &grants)
	for _, g := range grants.Grants {
		if g.From == tile || g.Target == tile {
			t.Errorf("a grant naming it is left: %+v", g)
		}
	}
	// the consumer is told: calling the deleted tile is refused
	if r := d.Call(t, "GET", "/api/"+cons+"/call?path=/api/"+tile+"/who", nil); r.Status == 200 && strings.Contains(r.String(), `"status":200`) {
		t.Errorf("the consumer still reaches it: %s", r)
	}

	// a new tile at the path inherits nothing: its backend runs on nothing
	// of the old one's
	psWrite(t, d, tile, "")
	xbindtest.Eventually(t, 3*time.Minute, "the new tile's backend", func() (bool, string) {
		r := d.Call(t, "GET", "/api/"+tile+"/who", nil)
		return r.Status == 200, r.String()
	})
	if names := e.names(t, "/api/"+tile+"/ls?res=files"); len(names) > 0 {
		t.Errorf("the new tile's volume holds the old one's files: %v", names)
	}
	if v, code, _ := e.value(t, "/api/"+tile+"/kv/kv/k1"); code == 200 && v != "" {
		t.Errorf("the new tile reads the old one's kv value: %q", v)
	}
	if v, code, _ := e.value(t, "/api/"+tile+"/fs/files/f1"); code == 200 {
		t.Errorf("the new tile reads the old one's file: %q", v)
	}
	if out, _ := d.RunInSession(t, tile, "cat /etc/held-marker 2>&1 || true", carol...); strings.Contains(out, "held\n") || strings.TrimSpace(out) == "held" {
		t.Errorf("the new tile's terminal has the old one's layer: %q", out)
	}
	if job.ID != "" {
		if r := d.Call(t, "GET", "/api/xbin/agent/jobs/"+job.ID, nil, carol...); r.Status == 200 {
			t.Errorf("the old tile's job is there for the new one: %s", r)
		}
	}
	r := d.Call(t, "POST", "/api/xbin/tiles/deleted/"+id+"/restore", nil, carol...)
	if r.Status != 409 || !strings.Contains(r.String(), "taken") {
		t.Fatalf("restore over the new tile: %d %s", r.Status, r)
	}
	tdDelete(t, e, tile, carol[0])

	// the first comes back, on its own data
	var restored struct {
		Restored bool
		Offer    struct {
			Grants []struct{ From, Target, Role string }
		}
	}
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+id+"/restore", nil, 200, carol...).Decode(t, &restored)
	if !restored.Restored || len(restored.Offer.Grants) != 2 {
		t.Errorf("restore: %+v", restored)
	}
	xbindtest.Eventually(t, 3*time.Minute, "the restored backend to answer with its value", func() (bool, string) {
		v, code, body := e.value(t, "/api/"+tile+"/kv/kv/k1")
		return code == 200 && v == "the old tile's value", body
	})
	if v, code, body := e.value(t, "/api/"+tile+"/fs/files/f1"); code != 200 || v != "the old tile's file" {
		t.Errorf("its file: %d %s", code, body)
	}
	if out, _ := d.RunInSession(t, tile, "cat /etc/held-marker", carol...); !strings.Contains(out, "held") {
		t.Errorf("its terminal layer: %q", out)
	}
	if job.ID != "" {
		var back struct{ ID, State string }
		d.Must(t, "GET", "/api/xbin/agent/jobs/"+job.ID, nil, 200, carol...).Decode(t, &back)
		if back.State != job.State {
			t.Errorf("its job came back %s, was %s", back.State, job.State)
		}
	}
	// the offered grants go back through the normal route, as the restorer
	for _, g := range restored.Offer.Grants {
		d.Grant(t, g.From, g.Target, g.Role)
	}
	var list struct{ Deleted []json.RawMessage }
	d.Must(t, "GET", "/api/xbin/tiles/deleted", nil, 200, carol...).Decode(t, &list)
	if len(list.Deleted) != 1 { // the second tile's record stays, the restored one went
		t.Errorf("records: %d", len(list.Deleted))
	}
}

// covers D351 PD-44 — a partitioned tile: a person's data in their own
// partition goes with the tile and comes back with it; a new tile at the
// path starts with no partition of anyone.
func TestDeletePartitionedTileAndRestore(t *testing.T) {
	e := psSetup(t)
	d := e.d
	const tile = "apps/dlp"
	psWrite(t, d, tile, `["user"]`)
	alice := e.fr(t, tile, "alice")
	xbindtest.Eventually(t, 3*time.Minute, "alice's partition to store", func() (bool, string) {
		r := d.Call(t, "PUT", "/api/"+tile+"/kv/kv/mine", "alice's own", alice)
		return r.Status == 200, r.String()
	})
	carol := e.as("carol")
	id := tdDelete(t, e, tile, carol[0])
	var rec struct {
		Partitions int
	}
	d.Must(t, "GET", "/api/xbin/tiles/deleted/"+id, nil, 200, carol...).Decode(t, &rec)
	if rec.Partitions != 1 {
		t.Errorf("the record holds %d people's partitions", rec.Partitions)
	}
	if left := tdStores(d.Workspace(), tile); len(left) > 0 {
		t.Errorf("left at their places: %v", left)
	}
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+id+"/restore", nil, 200, carol...)
	e.forget("alice")
	alice = e.fr(t, tile, "alice")
	xbindtest.Eventually(t, 3*time.Minute, "alice's value back in her partition", func() (bool, string) {
		v, code, body := e.value(t, "/api/"+tile+"/kv/kv/mine", alice)
		return code == 200 && v == "alice's own", body
	})
	if v, code, _ := e.value(t, "/api/"+tile+"/kv/kv/mine", e.fr(t, tile, "bob")); code == 200 && v != "" {
		t.Errorf("bob reads alice's partition: %q", v)
	}
}

// covers D351 D120 — a manager tile's sandboxes go with it, definitions and
// state, stopped; a restore brings them back, stopped, by their uid.
func TestDeleteTileWithSandboxes(t *testing.T) {
	owner, _ := setup(t, xbindtest.Options{})
	d := owner.d
	if d.IsRemote() {
		t.Skip("a delete is a person's act on a workspace of the test's own")
	}
	sb := owner.create(t, "held", "namespace", "none")
	ck := util.CompKey(mgrTile)
	ws := d.Workspace()
	mine := func() []xbindtest.TileSandbox {
		var out []xbindtest.TileSandbox
		for _, s := range d.TileSandboxes(t) {
			if s.Tile == mgrTile {
				out = append(out, s)
			}
		}
		return out
	}
	var del struct{ ID string }
	d.Must(t, "POST", "/api/xbin/tiles/delete", map[string]any{"tile": mgrTile, "confirm": mgrTile}, 200).Decode(t, &del)
	if left := mine(); len(left) > 0 {
		t.Errorf("its sandboxes are still listed: %+v", left)
	}
	if _, err := os.Lstat(filepath.Join(ws, ".xbin", "sbx", ck)); err == nil {
		t.Error("its sandboxes' state is still at its place")
	}
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+del.ID+"/restore", nil, 200)
	back := mine()
	if len(back) != 1 || back[0].UID != sb.UID || back[0].State == "running" {
		t.Fatalf("its sandbox after the restore: %+v (was %+v)", back, sb)
	}
	if _, err := os.Lstat(filepath.Join(ws, ".xbin", "sbx", ck)); err != nil {
		t.Errorf("its sandboxes' state isn't back: %v", err)
	}
}
