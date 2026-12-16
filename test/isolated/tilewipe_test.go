//go:build linux && integration

package isolated

// tilewipe_test.go — a deleted tile's recovery archive and its wipe on a
// real `xbind --isolate` with the vault and gocryptfs (D352): a live tile
// with a kv value, a file in its encrypted volume, a terminal layer and a
// sealed backup at an archiver is deleted; its archive is downloaded and
// opened — plain and encrypted to a password — holding its own data
// decrypted; then it is wiped at once: nothing of it is left on disk under
// the workspace (a walk of the test's), its backup doesn't open and is gone
// at the archiver, and a new tile at the path inherits nothing. The same
// with the seven days driven by the wipe service's clock knob
// (XBIN_TEST_WIPE_CLOCK), and a wipe that was due when xbind started
// waiting its 24 hours.

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agefile"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// twArchiver writes the in-memory archiver (the backups smoke's) at tile,
// waits for it to serve and binds it as the workspace's.
func twArchiver(t *testing.T, d *xbindtest.Daemon, tile string) {
	t.Helper()
	if err := d.WriteFiles(tile, map[string]string{
		"go.mod":          "module ps/tw_arch\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"backend/main.go": pbArchSource,
	}); err != nil {
		t.Fatal(err)
	}
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime":"go","provides":{"store":{"kind":"archive"}}}` + "\n"})
	xbindtest.Eventually(t, 3*time.Minute, "the archiver serves", func() (bool, string) {
		r := d.Call(t, "GET", "/api/"+tile+"/archive/none/versions", nil)
		return r.Status == 200, r.String()
	})
	d.Bind(t, "*", "@archive", tile)
}

func twVersions(t *testing.T, d *xbindtest.Daemon, arch, key string) int {
	t.Helper()
	var out struct{ Versions []json.RawMessage }
	r := d.Call(t, "GET", "/api/"+arch+"/archive/"+key+"/versions", nil)
	if r.Status != 200 {
		return 0
	}
	r.Decode(t, &out)
	return len(out.Versions)
}

// twTraces walks the workspace (the test's walk) for anything of tile:
// a path segment that is its CompKey, TileKey, ScopeKey or scope encoding
// (or begins with one), the tile's directory, a record of the holding
// area. The area's log and the backup keys' tombstones are what stays.
func twTraces(t *testing.T, ws, tile string) []string {
	t.Helper()
	keys := []string{util.CompKey(tile), util.TileKey(tile), util.ScopeKey(tile), strings.ReplaceAll(tile, "/", "~")}
	var out []string
	_ = filepath.WalkDir(ws, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(ws, p)
		rel = filepath.ToSlash(rel)
		if rel == "data/deleted/log.jsonl" || rel == "data/vault/.backup-keys/erased.json" {
			return nil
		}
		if rel == tile || strings.HasPrefix(rel, tile+"/") || strings.HasPrefix(rel, "data/deleted/d") || strings.HasPrefix(rel, ".xbin/deleted/d") {
			out = append(out, rel)
			return nil
		}
		for _, seg := range strings.Split(rel, "/") {
			for _, k := range keys {
				if seg == k || strings.HasPrefix(seg, k+".") || strings.HasPrefix(seg, k+"+") {
					out = append(out, rel)
					return nil
				}
			}
		}
		return nil
	})
	return out
}

// twUntar reads a tar: its members in order and each file's content.
func twUntar(t *testing.T, r io.Reader) ([]string, map[string]string) {
	t.Helper()
	tr := tar.NewReader(r)
	var names []string
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names, files
		}
		if err != nil {
			t.Fatalf("the archive: %v", err)
		}
		names = append(names, h.Name)
		if h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			files[h.Name] = string(b)
		}
	}
}

// twArchive asks for and downloads id's archive as hdr's session.
func twArchive(t *testing.T, d *xbindtest.Daemon, id string, body map[string]any, hdr xbindtest.Header) []byte {
	t.Helper()
	var link struct{ URL, File, Open string }
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+id+"/archive", body, 200, hdr).Decode(t, &link)
	r := d.Call(t, "GET", link.URL, nil, hdr)
	if r.Status != 200 {
		t.Fatalf("the download: %d %.300s", r.Status, r)
	}
	if again := d.Call(t, "GET", link.URL, nil, hdr); again.Status != 404 {
		t.Errorf("the link served twice: %d", again.Status)
	}
	return r.Body
}

// covers D352 — a live tile deleted, its archive downloaded and opened
// (plain and with a password: its source, its file and kv value decrypted,
// its terminal layer), then wiped at once: nothing of it on disk under the
// workspace, its sealed backup unreadable and dropped at the archiver, a
// new tile at the path inheriting nothing.
func TestWipeLiveTile(t *testing.T) {
	e := psSetup(t)
	d := e.d
	ws := d.Workspace()
	const tile, arch = "apps/dw", "apps/wipe-arch"
	twArchiver(t, d, arch)
	psWrite(t, d, tile, "")
	carol := e.as("carol")        // an admin, in her own session
	e.who(t, "/api/"+tile+"/who") // built, started, its volume mounted
	e.put(t, "/api/"+tile+"/kv/kv/k1", "the old tile's value")
	e.put(t, "/api/"+tile+"/fs/files/f1", "the old tile's file")
	if out, code := d.RunInSession(t, tile, "echo held > /etc/held-marker && cat /etc/held-marker", carol...); code != 0 || !strings.Contains(out, "held") {
		t.Fatalf("the terminal layer: %d %s", code, out)
	}
	var bk struct{ Version string }
	d.Must(t, "POST", "/api/xbin/backup", map[string]string{"component": tile}, 200).Decode(t, &bk)
	ck := util.CompKey(tile)
	if twVersions(t, d, arch, ck) == 0 {
		t.Fatalf("no backup at the archiver (%+v)", bk)
	}
	id := tdDelete(t, e, tile, carol[0])

	// the archive, plain
	names, files := twUntar(t, bytes.NewReader(twArchive(t, d, id, map[string]any{}, carol[0])))
	if len(names) == 0 || names[0] != "README.txt" {
		t.Fatalf("its first member: %v", names)
	}
	if !strings.Contains(files["data/files/files/f1"], "the old tile's file") {
		t.Errorf("its volume's file, decrypted: %q (members %v)", files["data/files/files/f1"], names)
	}
	if !strings.Contains(files["data/kv/kv/k1"], "the old tile's value") {
		t.Errorf("its kv value, decrypted: %q", files["data/kv/kv/k1"])
	}
	if files["term/"+ck+"/upper/etc/held-marker"] != "held\n" {
		t.Errorf("its terminal layer: %q", files["term/"+ck+"/upper/etc/held-marker"])
	}
	if files["source/backend/main.go"] == "" || files["deleted.json"] == "" {
		t.Errorf("its source or record: %v", names)
	}
	for _, n := range names {
		if strings.Contains(n, "gocryptfs") || strings.Contains(n, "vault") {
			t.Errorf("the archive holds %s", n)
		}
	}
	// encrypted to a password: the same members, opened with it
	enc := twArchive(t, d, id, map[string]any{"password": "rig-generated-7f3a"}, carol[0])
	r, err := agefile.NewReader(bytes.NewReader(enc), []byte("rig-generated-7f3a"))
	if err != nil {
		t.Fatal(err)
	}
	enames, efiles := twUntar(t, r)
	if fmt.Sprint(enames) != fmt.Sprint(names) || efiles["data/files/files/f1"] != files["data/files/files/f1"] {
		t.Errorf("the encrypted archive differs: %v", enames)
	}
	// no view of its volume is left mounted
	if b, _ := os.ReadFile("/proc/self/mountinfo"); strings.Contains(string(b), filepath.Join(ws, "data", "deleted")) {
		t.Error("a view of a held volume is still mounted")
	}

	// wipe now
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+id+"/wipe", map[string]any{"confirm": tile}, 202, carol...)
	xbindtest.Eventually(t, 3*time.Minute, "the wipe to end", func() (bool, string) {
		r := d.Call(t, "GET", "/api/xbin/tiles/deleted/"+id, nil, carol...)
		return r.Status == 404, r.String()
	})
	if left := twTraces(t, ws, tile); len(left) > 0 {
		t.Errorf("left on disk of the wiped tile:\n  %s", strings.Join(left, "\n  "))
	}
	log, _ := os.ReadFile(filepath.Join(ws, "data", "deleted", "log.jsonl"))
	if !strings.Contains(string(log), `"op":"wiped","id":"`+id+`"`) || !strings.Contains(string(log), "encrypted volume key") {
		t.Errorf("the log's line: %s", log)
	}
	// its backup: unreadable, and gone at the archiver
	if n := twVersions(t, d, arch, ck); n != 0 {
		t.Errorf("the archiver keeps %d of its versions", n)
	}
	// a new tile at the path inherits nothing
	psWrite(t, d, tile, "")
	xbindtest.Eventually(t, 3*time.Minute, "the new tile's backend", func() (bool, string) {
		r := d.Call(t, "GET", "/api/"+tile+"/who", nil)
		return r.Status == 200, r.String()
	})
	if v, code, _ := e.value(t, "/api/"+tile+"/kv/kv/k1"); code == 200 && v != "" {
		t.Errorf("the new tile reads the old one's value: %q", v)
	}
	if v, code, _ := e.value(t, "/api/"+tile+"/fs/files/f1"); code == 200 {
		t.Errorf("the new tile reads the old one's file: %q", v)
	}
	if out, _ := d.RunInSession(t, tile, "cat /etc/held-marker 2>&1 || true", carol...); strings.TrimSpace(out) == "held" {
		t.Error("the new tile's terminal has the old one's layer")
	}
	if r := d.Call(t, "POST", "/api/xbin/restore", map[string]any{"component": tile, "version": bk.Version}, carol...); r.Status == 200 {
		t.Errorf("the wiped tile's backup restored: %s", r)
	}
}

// twRecord reads id's wipe as listed.
func twRecord(t *testing.T, d *xbindtest.Daemon, id string, hdr ...xbindtest.Header) (int, struct {
	WipesAt time.Time
	Wipe    struct {
		State        string
		At           time.Time
		OverdueSince time.Time
	}
}) {
	t.Helper()
	var rec struct {
		WipesAt time.Time
		Wipe    struct {
			State        string
			At           time.Time
			OverdueSince time.Time
		}
	}
	r := d.Call(t, "GET", "/api/xbin/tiles/deleted/"+id, nil, hdr...)
	if r.Status == 200 {
		r.Decode(t, &rec)
	}
	return r.Status, rec
}

// twKinds are the kinds of person's notifications.
func twKinds(t *testing.T, d *xbindtest.Daemon, hdr ...xbindtest.Header) []string {
	t.Helper()
	var out struct {
		Items []struct{ Kind string }
	}
	r := d.Call(t, "GET", "/api/xbin/notifications?view=all", nil, hdr...)
	if r.Status != 200 {
		return nil
	}
	r.Decode(t, &out)
	var k []string
	for _, row := range out.Items {
		k = append(k, row.Kind)
	}
	return k
}

// covers D352 — the schedule on a real xbind, its clock moved by the test
// knob: a wipe due when xbind starts waits 24 hours from that start (grace,
// told at once); one that falls due while xbind runs is wiped on its time,
// nothing of the tile left.
func TestWipeOnItsSchedule(t *testing.T) {
	e := psSetup(t)
	d := e.d
	ws := d.Workspace()
	const tile = "apps/dws"
	psWrite(t, d, tile, "")
	carol := e.as("carol")
	e.who(t, "/api/"+tile+"/who")
	e.put(t, "/api/"+tile+"/kv/kv/k1", "a value")
	id := tdDelete(t, e, tile, carol[0])
	_, rec := twRecord(t, d, id, carol...)
	if rec.Wipe.State != "scheduled" || rec.WipesAt.Sub(time.Now()) < 6*24*time.Hour {
		t.Fatalf("after the delete: %+v", rec)
	}

	// xbind down when it fell due: the start gives it 24 hours, told at once
	d.SetEnv(fmt.Sprintf("XBIN_TEST_WIPE_CLOCK=%s", time.Until(rec.WipesAt)+2*time.Hour))
	d.Restart(t)
	e.sess["carol"] = d.Login(t, "carol", psPassword("carol"))
	carol = e.as("carol")
	xbindtest.Eventually(t, time.Minute, "the grace", func() (bool, string) {
		_, r := twRecord(t, d, id, carol...)
		return r.Wipe.State == "grace", r.Wipe.State
	})
	if k := strings.Join(twKinds(t, d, carol...), " "); !strings.Contains(k, "tile.wipe-grace") || !strings.Contains(k, "tile.deleted") {
		t.Errorf("carol's notifications: %s", k)
	}
	if left := twTraces(t, ws, tile); len(left) == 0 {
		t.Fatal("wiped in its grace")
	}

	// an admin postpones it a day (the grace ends), and a clock that
	// reaches its new time while xbind runs: wiped then
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+id+"/postpone", map[string]any{"days": 1}, 200, carol...)
	_, rec = twRecord(t, d, id, carol...)
	d.SetEnv(fmt.Sprintf("XBIN_TEST_WIPE_CLOCK=%s", time.Until(rec.Wipe.At)-90*time.Second))
	d.Restart(t)
	e.sess["carol"] = d.Login(t, "carol", psPassword("carol"))
	carol = e.as("carol")
	if _, r := twRecord(t, d, id, carol...); r.Wipe.State != "scheduled" {
		t.Fatalf("after the restart before its time: %+v", r.Wipe)
	}
	xbindtest.Eventually(t, 5*time.Minute, "the wipe on its time", func() (bool, string) {
		code, r := twRecord(t, d, id, carol...)
		return code == 404, r.Wipe.State
	})
	if left := twTraces(t, ws, tile); len(left) > 0 {
		t.Errorf("left on disk:\n  %s", strings.Join(left, "\n  "))
	}
	if k := strings.Join(twKinds(t, d, carol...), " "); !strings.Contains(k, "tile.wiped") {
		t.Errorf("carol wasn't told: %s", k)
	}
}
