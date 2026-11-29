//go:build linux && integration

package isolated

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// The end-to-end tests of encrypted homes (D254, release A) on an `xbind
// --isolate` with accounts and a vault (--dev: its built-in key). They need
// xbin's gocryptfs (XBIN_GOCRYPTFS, or the repo's bin/) — without it a new
// home is plaintext and they skip (fail under XBIN_E2E_REQUIRE).

// ehNeed skips where encrypted homes cannot be had here.
func ehNeed(t *testing.T, d *xbindtest.Daemon) {
	t.Helper()
	var v struct {
		NewHomes struct {
			Encrypted bool
			Says      string
		}
	}
	d.Must(t, "GET", "/api/xbin/homes", nil, 200).Decode(t, &v)
	if !v.NewHomes.Encrypted {
		if os.Getenv("XBIN_E2E_REQUIRE") != "" {
			t.Fatalf("XBIN_E2E_REQUIRE: new homes are not created encrypted here: %s", v.NewHomes.Says)
		}
		t.Skipf("new homes are not created encrypted here: %s", v.NewHomes.Says)
	}
}

// ehTiles makes the tiles; ehOwn gives them their owners (accounts that
// exist) once they have registered.
func ehTiles(t *testing.T, d *xbindtest.Daemon, tiles ...string) {
	t.Helper()
	for _, tile := range tiles {
		for rel, body := range map[string]string{"index.html": "<html><body>" + tile + "</body></html>", "xbin.json": `{"title":"` + tile + `"}`} {
			p := filepath.Join(d.WS, filepath.FromSlash(tile), rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func ehOwn(t *testing.T, d *xbindtest.Daemon, owners map[string]string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		ok := true
		for tile, to := range owners {
			if to == "" {
				continue
			}
			if r := d.Call(t, "POST", "/api/xbin/owner", map[string]any{"tile": tile, "to": to}); r.Status != 200 {
				ok = false
			}
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the tiles never registered")
		}
	}
	for tile := range owners {
		d.WaitComponent(t, tile)
	}
}

// ehRefused opens a terminal that must be refused, and answers why.
func ehRefused(t *testing.T, d *xbindtest.Daemon, tile string, cred xbindtest.Header) string {
	t.Helper()
	conn, r, err := d.Dial(t, "/ws/term?cwd="+tile, cred)
	if err == nil {
		conn.Close()
		t.Fatalf("a terminal on %s opened that must be refused", tile)
	}
	return r.String()
}

// ehRow is a session's row, as GET /term/sessions lists it.
type ehRow struct {
	ID   string
	Home *struct {
		Mode, Why, Encryption, EncryptionWhy string
	}
}

func ehRows(t *testing.T, d *xbindtest.Daemon, cred xbindtest.Header) map[string]ehRow {
	t.Helper()
	var list []ehRow
	d.Call(t, "GET", "/api/xbin/term/sessions", nil, cred).Decode(t, &list)
	out := map[string]ehRow{}
	for _, r := range list {
		out[r.ID] = r
	}
	return out
}

// ehGrep reports the files under dir whose name or content holds needle,
// but under a directory whose path ends in one of skip.
func ehGrep(dir, needle string, skip ...string) []string {
	var hits []string
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		for _, s := range skip {
			if fi.IsDir() && strings.HasSuffix(p, string(filepath.Separator)+s) {
				return filepath.SkipDir
			}
		}
		if strings.Contains(fi.Name(), needle) {
			hits = append(hits, p+" (name)")
		}
		if strings.HasPrefix(fi.Name(), "xbindtest-log-") {
			// xbind's own log (the harness's file of it): a session that ends
			// within 10 s of its start has its last output logged — what it
			// showed on its screen, the marker this test cats — xbind's log
			// line since before D254, not a home's storage
			return nil
		}
		if fi.Mode().IsRegular() && fi.Size() < 64<<20 {
			if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), needle) {
				hits = append(hits, p)
			}
		}
		return nil
	})
	return hits
}

// ehMounts are the lines of the host's mount tables (the test's and pid
// 1's) that are this test's own: they name its workspace, a home volume
// (homes/.enc) or a hold's private tmpfs; ehNewMounts what is there now
// that was not in before. Nothing else is looked at — another xbind on the
// machine mounts its tile data's gocryptfs on the host as it runs (that
// made this test fail in a full integration run), and says nothing about
// these homes.
func ehMounts(ws string) []string {
	var out []string
	for _, p := range []string{"/proc/self/mountinfo", "/proc/1/mountinfo"} {
		b, _ := os.ReadFile(p)
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, ws) || strings.Contains(l, "bxhold.") || strings.Contains(l, "homes/.enc") {
				out = append(out, p+": "+l)
			}
		}
	}
	return out
}

func ehNewMounts(ws string, before []string) []string {
	had := map[string]int{}
	for _, l := range before {
		had[l]++
	}
	var out []string
	for _, l := range ehMounts(ws) {
		if had[l] > 0 {
			had[l]--
			continue
		}
		out = append(out, l)
	}
	return out
}

// ehGocryptfs lists the gocryptfs processes descending from pid.
func ehGocryptfs(pid int) []int {
	var out []int
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		p, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if !strings.Contains(string(b), "xbin-fuse-fd") {
			continue
		}
		for q, i := p, 0; q > 1 && i < 64; i++ {
			if q == pid {
				out = append(out, p)
				break
			}
			st, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", q))
			if err != nil {
				break
			}
			f := strings.Fields(string(st[strings.LastIndexByte(string(st), ')')+1:]))
			q, _ = strconv.Atoi(f[1])
		}
	}
	return out
}

// ehSaid waits until the terminal has said want (its last lines, after the
// session was ended), and answers everything it said.
func ehSaid(t *testing.T, s *w2Term, want string) string {
	t.Helper()
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		s.mu.Lock()
		out := string(s.out)
		s.mu.Unlock()
		if strings.Contains(out, want) {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("the session never said %q; it said:\n%s", want, out)
		}
	}
}

// covers D254 release A end to end: a new account's home is born encrypted
// — the host finds only ciphertext, and no mount, with the session open;
// two sessions share it; it persists across sessions, a restart and a kill
// of xbind — an account that existed before gets a NEW, empty encrypted
// home at its first session (D262), told so, its plaintext home kept bit
// for bit and listed to admins; the root token's home is untouched;
// a copy of an encrypted home on an untrusted tile is refused, a plaintext
// home's is made as before; sealing ends the session and refuses the next
// (and a not-yet-created one), unsealing opens it again; gocryptfs killed
// ends the session with the reason; a record that lost its uid is refused
// with the reason.
func TestEncryptedHomes(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	ehNeed(t, d)
	ehTiles(t, d, "apps/hers", "apps/his", "apps/dave", "apps/ws")
	// (terminal level is "can change it": each tile is only its owner's but
	// bob's, which alice and dave may also open — on a copy of their home)
	d.AddUser(t, "alice", "pw-alice-7d1f02", "user", map[string]string{"apps/hers": "terminal", "apps/his": "terminal"})
	d.AddUser(t, "bob", "pw-bob-2a9c44", "user", map[string]string{"apps/his": "terminal"})
	d.AddUser(t, "dave", "pw-dave-91c3aa", "user", map[string]string{"apps/dave": "terminal", "apps/his": "terminal"})
	d.AddUser(t, "carol", "pw-carol-5c2e81", "admin", nil)
	ehOwn(t, d, map[string]string{"apps/hers": "user:alice", "apps/his": "user:bob", "apps/dave": "user:dave", "apps/ws": ""})
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-7d1f02"))
	dave := xbindtest.H("Authorization", "Bearer "+d.Login(t, "dave", "pw-dave-91c3aa"))
	carol := xbindtest.H("Authorization", "Bearer "+d.Login(t, "carol", "pw-carol-5c2e81"))

	// dave's home is one an earlier xbind made: plaintext, his files in it
	daveHome := filepath.Join(d.WS, "homes", "dave")
	for rel, body := range map[string]string{".bashrc": "# dave's own\n", ".zshrc": "# z\n", ".bash_profile": "# p\n", ".ssh/id": "KEY-OF-dave\n", "notes/a.txt": "a note\n"} {
		p := filepath.Join(daveHome, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	daveBefore := hcTree(t, daveHome)

	mounts := ehMounts(d.WS)
	marker := fmt.Sprintf("EH%dMARK", time.Now().UnixNano())
	s1 := w2OpenTerm(t, d, "apps/hers", alice)
	out, rc := s1.run(t, "echo "+marker+" > ~/"+marker+".txt && mkdir -p ~/.claude && echo '{\"x\":\""+marker+"\"}' > ~/.claude/settings.json && ln -s "+marker+" ~/link && echo HOME=$HOME", time.Minute)
	if rc != 0 || !strings.Contains(out, "HOME="+filepath.Join(d.WS, "homes", "alice")) {
		t.Fatalf("alice's first session: %d %s", rc, out)
	}
	ehSaid(t, s1, "stored encrypted on this host")
	if _, err := os.Lstat(filepath.Join(d.WS, "homes", "alice")); err == nil {
		t.Fatal("a plaintext homes/alice exists")
	}
	vols, _ := filepath.Glob(filepath.Join(d.WS, "homes", ".enc", "alice.*", "vol", "gocryptfs.conf"))
	if len(vols) != 1 {
		t.Fatalf("alice's volume: %v", vols)
	}
	// with the session open: no plaintext on the host, no mount
	for _, dir := range []string{d.WS, os.TempDir()} {
		if hits := ehGrep(dir, marker); len(hits) > 0 {
			t.Fatalf("the plaintext is on the host under %s: %v", dir, hits)
		}
	}
	if m := ehNewMounts(d.WS, mounts); len(m) > 0 {
		t.Fatalf("a mount of the home is in a host mount table: %v", m)
	}
	if r := ehRows(t, d, alice)[s1.id]; r.Home == nil || r.Home.Encryption != "encrypted" {
		t.Fatalf("alice's row: %+v", r.Home)
	}
	s2 := w2OpenTerm(t, d, "apps/hers", alice)
	if out, _ := s2.run(t, "cat ~/"+marker+".txt; readlink ~/link", time.Minute); strings.Count(out, marker) != 2 {
		t.Fatalf("the second session's view of the home:\n%s", out)
	}

	// the root token's home: plaintext, as it always was
	tok := w2OpenTerm(t, d, "apps/ws", xbindtest.H("X-None", ""))
	if out, rc := tok.run(t, "echo OWNER-FILE > ~/owner-file && echo ok", time.Minute); rc != 0 {
		t.Fatalf("the root token's session: %s", out)
	}
	if b, err := os.ReadFile(filepath.Join(d.WS, "homes", "owner", "owner-file")); err != nil || string(b) != "OWNER-FILE\n" {
		t.Fatalf("the root token's home on the host: %q %v", b, err)
	}
	if r := ehRows(t, d, xbindtest.H("X-None", ""))[tok.id]; r.Home == nil || r.Home.Encryption != "not encrypted" || !strings.Contains(r.Home.EncryptionWhy, "owner key has no account") {
		t.Fatalf("the root token's row: %+v", r.Home)
	}

	// dave: his first session starts a NEW, empty encrypted home in place
	// of his plaintext one (D262), and says so; nothing of the old one is
	// in it, and the old one stays as it was
	ds := w2OpenTerm(t, d, "apps/dave", dave)
	if out, _ := ds.run(t, "cat ~/.ssh/id ~/notes/a.txt 2>&1; echo DAVE-"+marker+" > ~/new-file", time.Minute); strings.Contains(out, "KEY-OF-dave") || strings.Contains(out, "a note") {
		t.Fatalf("dave's new home holds his old one's files:\n%s", out)
	}
	ehSaid(t, ds, "Your home is new, and encrypted")
	if r := ehRows(t, d, dave)[ds.id]; r.Home == nil || r.Home.Encryption != "encrypted" {
		t.Fatalf("dave's row: %+v", r.Home)
	}
	// on bob's tile (not his, not trusted): the tile's fresh home, in his
	// volume — no plaintext one under data/home-copies
	dc := w2OpenTerm(t, d, "apps/his", dave)
	if out, _ := dc.run(t, "cat ~/.ssh/id 2>&1; echo PLANTED >> ~/.bashrc", time.Minute); strings.Contains(out, "KEY-OF-dave") {
		t.Fatalf("dave on bob's tile reads his old home:\n%s", out)
	}
	if r := ehRows(t, d, dave)[dc.id]; r.Home == nil || r.Home.Mode != "fresh" || r.Home.Encryption != "encrypted" {
		t.Fatalf("dave's row on bob's tile: %+v", r.Home)
	}
	if layers, _ := filepath.Glob(filepath.Join(d.WS, "data", "home-copies", "dave", "hc_*", "home")); len(layers) != 0 {
		t.Fatalf("a plaintext fresh home was made for dave: %v", layers)
	}
	for _, s := range []*w2Term{ds, dc} {
		s.conn.Close()
		d.Call(t, "DELETE", "/ws/term?session="+s.id, nil, dave)
	}
	if after := hcTree(t, daveHome); after != daveBefore {
		t.Fatalf("dave's previous home changed:\n--- before\n%s\n--- after\n%s", daveBefore, after)
	}
	if hits := ehGrep(d.WS, "DAVE-"+marker); len(hits) > 0 {
		t.Fatalf("dave's new home is on the host in plaintext: %v", hits)
	}

	// alice on bob's tile (not hers, not trusted): the tile's fresh home,
	// kept inside her volume (D258) — nothing of her home, nothing of it in
	// plaintext on the host, no plaintext fresh home under data/home-copies
	var sv struct {
		Home *struct{ Mode, Why, Encryption string }
	}
	d.Must(t, "GET", "/api/xbin/agent/signins?tile=apps/his", nil, 200, alice).Decode(t, &sv)
	if sv.Home == nil || sv.Home.Mode != "fresh" || sv.Home.Encryption != "encrypted" {
		t.Fatalf("the trust dialog's view of bob's tile: %+v", sv.Home)
	}
	ac := w2OpenTerm(t, d, "apps/his", alice)
	if out, rc := ac.run(t, "test -e ~/"+marker+".txt && echo REAL-HOME-''VISIBLE; echo TILE-"+marker+" > ~/on-his-tile; cat ~/on-his-tile", time.Minute); rc != 0 || strings.Contains(out, "REAL-HOME-VISIBLE") || !strings.Contains(out, "TILE-"+marker) {
		t.Fatalf("alice on bob's tile:\n%s", out)
	}
	if r := ehRows(t, d, alice)[ac.id]; r.Home == nil || r.Home.Mode != "fresh" || r.Home.Encryption != "encrypted" {
		t.Fatalf("alice's row on bob's tile: %+v", r.Home)
	}
	if hits := ehGrep(d.WS, "TILE-"+marker); len(hits) > 0 {
		t.Fatalf("alice's tile home is on the host in plaintext: %v", hits)
	}
	if layers, _ := filepath.Glob(filepath.Join(d.WS, "data", "home-copies", "alice", "hc_*", "home")); len(layers) != 0 {
		t.Fatalf("a plaintext fresh home was made for an encrypted home: %v", layers)
	}
	ac.conn.Close()
	d.Call(t, "DELETE", "/ws/term?session="+ac.id, nil, alice)
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, open := ehRows(t, d, alice)[ac.id]; !open {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("alice's session on bob's tile never ended")
		}
	}

	// the admin's list
	var hl struct {
		Homes []struct{ User, Encryption, Why string }
		Kept  []struct{ User, Path, What string }
	}
	d.Must(t, "GET", "/api/xbin/homes", nil, 200, carol).Decode(t, &hl)
	got := map[string]string{}
	for _, h := range hl.Homes {
		got[h.User] = h.Encryption + "/" + h.Why
	}
	if got["alice"] != "encrypted/" || got["dave"] != "encrypted/" || got["owner"] != "not encrypted/no-account" || got["carol"] != "encrypted/" {
		t.Fatalf("GET /homes: %v", got)
	}
	if len(hl.Kept) != 1 || hl.Kept[0].User != "dave" || hl.Kept[0].What != "previous" || hl.Kept[0].Path != daveHome {
		t.Fatalf("GET /homes kept: %+v", hl.Kept)
	}
	if b := string(d.Must(t, "GET", "/api/xbin/alerts", nil, 200, carol).Body); !strings.Contains(b, `"homes-kept"`) || !strings.Contains(b, "1 unencrypted home is kept") {
		t.Fatalf("the admins' alerts: %s", b)
	}
	if r := d.Call(t, "GET", "/api/xbin/homes", nil, dave); r.Status != 403 {
		t.Fatalf("GET /homes as a member: %d", r.Status)
	}

	// the seal: alice's sessions end, saying why; the next is refused, and a
	// home not yet created that would be encrypted (carol's) too, and dave's
	var sealed struct {
		Sealed        bool
		EndedSessions int
		HomesError    string
	}
	d.Must(t, "POST", "/api/xbin/vault-seal", map[string]any{}, 200, carol).Decode(t, &sealed)
	if !sealed.Sealed || sealed.EndedSessions != 2 || sealed.HomesError != "" {
		t.Fatalf("the seal's answer: %+v", sealed)
	}
	for _, s := range []*w2Term{s1, s2} {
		ehSaid(t, s, "The vault was sealed")
	}
	if len(ehGocryptfs(d.PID())) != 0 {
		t.Fatalf("a gocryptfs is left after the seal: %v", ehGocryptfs(d.PID()))
	}
	if why := ehRefused(t, d, "apps/hers", alice); !strings.Contains(why, "the vault is sealed") {
		t.Fatalf("alice's session while sealed: %s", why)
	}
	if why := ehRefused(t, d, "apps/ws", carol); !strings.Contains(why, "the vault is sealed") || !strings.Contains(why, "to be created encrypted") {
		t.Fatalf("carol's first session while sealed: %s", why)
	}
	if _, err := os.Lstat(filepath.Join(d.WS, "homes", "carol")); err == nil {
		t.Fatal("a plaintext home was made for carol")
	}
	if why := ehRefused(t, d, "apps/dave", dave); !strings.Contains(why, "the vault is sealed") {
		t.Fatalf("dave's session while sealed: %s", why)
	}
	d.Must(t, "POST", "/api/xbin/vault-unseal", map[string]string{"passphrase": "xbin-dev-insecure-vault"}, 200, carol)
	s3 := w2OpenTerm(t, d, "apps/hers", alice)
	if out, _ := s3.run(t, "cat ~/"+marker+".txt", time.Minute); !strings.Contains(out, marker) {
		t.Fatalf("after the unseal:\n%s", out)
	}

	// gocryptfs killed -9: the session ends with the reason, nothing is left
	gc := ehGocryptfs(d.PID())
	if len(gc) != 1 {
		t.Fatalf("gocryptfs processes: %v", gc)
	}
	if err := syscall.Kill(gc[0], syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	ehSaid(t, s3, "Your home stopped being served")
	for deadline := time.Now().Add(20 * time.Second); len(ehGocryptfs(d.PID())) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("a gocryptfs is left after the kill: %v", ehGocryptfs(d.PID()))
		}
	}
	s4 := w2OpenTerm(t, d, "apps/hers", alice)
	if out, _ := s4.run(t, "cat ~/"+marker+".txt", time.Minute); !strings.Contains(out, marker) {
		t.Fatalf("after gocryptfs was killed:\n%s", out)
	}

	// a restart, and a kill -9 of xbind: the home is there, no lock is stale
	d.Restart(t)
	alice = xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-7d1f02"))
	if out, _ := w2OpenTerm(t, d, "apps/hers", alice).run(t, "cat ~/"+marker+".txt", time.Minute); !strings.Contains(out, marker) {
		t.Fatalf("after a restart:\n%s", out)
	}
	d.Kill(t)
	d.Restart(t)
	alice = xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-7d1f02"))
	if out, _ := w2OpenTerm(t, d, "apps/hers", alice).run(t, "cat ~/"+marker+".txt", time.Minute); !strings.Contains(out, marker) {
		t.Fatalf("after xbind was killed:\n%s", out)
	}
	for _, dir := range []string{d.WS, os.TempDir()} {
		if hits := ehGrep(dir, marker); len(hits) > 0 {
			t.Fatalf("the plaintext is on the host under %s: %v", dir, hits)
		}
	}

	// the record loses alice's uid (an older users.json): refused, saying why
	d.Stop(t)
	usersFile := filepath.Join(d.WS, "data", "users.json")
	b, err := os.ReadFile(usersFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	lost := false
	for _, u := range doc["users"].([]any) {
		if m := u.(map[string]any); m["id"] == "alice" {
			_, lost = m["uid"]
			delete(m, "uid")
		}
	}
	if !lost {
		t.Fatalf("alice has no uid in users.json:\n%s", b)
	}
	b, _ = json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(usersFile, b, 0o600); err != nil {
		t.Fatal(err)
	}
	d.Restart(t)
	alice = xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-7d1f02"))
	if why := ehRefused(t, d, "apps/hers", alice); !strings.Contains(why, "re-attaches") {
		t.Fatalf("alice with her uid lost: %s", why)
	}
	if b, _ := os.ReadFile(usersFile); strings.Contains(string(b), `"uid"`) && strings.Contains(string(b), `"alice"`) {
		var again map[string]any
		_ = json.Unmarshal(b, &again)
		for _, u := range again["users"].([]any) {
			if m := u.(map[string]any); m["id"] == "alice" && m["uid"] != nil {
				t.Fatalf("alice was given a new uid beside her home: %v", m["uid"])
			}
		}
	}
	if _, err := os.Lstat(filepath.Join(d.WS, "homes", "alice")); err == nil {
		t.Fatal("a plaintext homes/alice was made")
	}
}

// covers D254 release A where a new home cannot be born encrypted: the
// operator's switch off — new homes plaintext, an encrypted one still
// opens; a stock gocryptfs — new homes plaintext with the reason, an
// encrypted one refused, never opened another way; no vault passphrase
// (--insecure-vault) — plaintext, with the standing notice.
func TestEncryptedHomesWhereTheyCannotBe(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	ehNeed(t, d)
	// each person on a tile of their own (their own home there, no copy)
	owners := map[string]string{}
	for _, id := range []string{"alice", "bob", "carol", "dave"} {
		ehTiles(t, d, "apps/"+id)
		d.AddUser(t, id, "pw-"+id+"-5f1e92", "user", map[string]string{"apps/" + id: "terminal"})
		owners["apps/"+id] = "user:" + id
	}
	ehOwn(t, d, owners)
	login := func(d *xbindtest.Daemon, id string) xbindtest.Header {
		return xbindtest.H("Authorization", "Bearer "+d.Login(t, id, "pw-"+id+"-5f1e92"))
	}
	// (each daemon's sessions in a subtest of their own: their cleanup — an
	// end of the session — runs while that daemon still answers)
	t.Run("born encrypted", func(t *testing.T) {
		if out, _ := w2OpenTerm(t, d, "apps/alice", login(d, "alice")).run(t, "echo hers > ~/hers", time.Minute); out != "" {
			t.Fatalf("alice: %s", out)
		}
	})
	ws := d.WS
	reboot := func(env []string, args ...string) *xbindtest.Daemon {
		d.Stop(t)
		d = xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: env, Args: args})
		return d
	}
	type step struct {
		name    string
		env     []string
		args    []string
		who     string
		why     string // the new home's reason (its row's)
		hersErr string // "": alice's encrypted home opens; else her refusal says it
	}
	stock := os.Getenv("XBIN_GOCRYPTFS_STOCK")
	steps := []step{
		{name: "switched off", env: []string{"XBIN_HOMES_ENCRYPT=off"}, who: "bob", why: "switched off encrypting new homes"},
		{name: "no vault passphrase", args: []string{"--insecure-vault"}, who: "dave", why: "no vault passphrase", hersErr: "no vault passphrase"},
	}
	if stock != "" {
		steps = append(steps, step{name: "a stock gocryptfs", env: []string{"XBIN_GOCRYPTFS=" + stock}, who: "carol", why: "cannot mount an encrypted home", hersErr: "lacks -xbin-fuse-fd"})
	} else if os.Getenv("XBIN_E2E_REQUIRE") != "" {
		t.Fatal("XBIN_E2E_REQUIRE: XBIN_GOCRYPTFS_STOCK names no stock gocryptfs: the \"unavailable on this host\" case cannot run")
	}
	for _, st := range steps {
		d = reboot(st.env, st.args...)
		t.Run(st.name, func(t *testing.T) { ehCannotBe(t, d, ws, st.who, st.why, st.hersErr, login) })
	}
}

// ehCannotBe is one boot of TestEncryptedHomesWhereTheyCannotBe: who's new
// home is plaintext, saying why; alice's encrypted one opens, or is refused
// saying hersErr.
func ehCannotBe(t *testing.T, d *xbindtest.Daemon, ws, who, why, hersErr string, login func(*xbindtest.Daemon, string) xbindtest.Header) {
	st := struct{ name, who, why, hersErr string }{t.Name(), who, why, hersErr}
	alerts := func(d *xbindtest.Daemon) string { return d.Must(t, "GET", "/api/xbin/alerts", nil, 200).String() }
	{
		s := w2OpenTerm(t, d, "apps/"+st.who, login(d, st.who))
		if out, rc := s.run(t, "echo mine > ~/mine", time.Minute); rc != 0 {
			t.Fatalf("%s: %s's session: %s", st.name, st.who, out)
		}
		if b, err := os.ReadFile(filepath.Join(ws, "homes", st.who, "mine")); err != nil || string(b) != "mine\n" {
			t.Fatalf("%s: %s's new home is not the plaintext one: %v", st.name, st.who, err)
		}
		r := ehRows(t, d, login(d, st.who))[s.id]
		if r.Home == nil || r.Home.Encryption != "not encrypted yet" || !strings.Contains(r.Home.EncryptionWhy, st.why) {
			t.Fatalf("%s: %s's row: %+v", st.name, st.who, r.Home)
		}
		ehSaid(t, s, "not encrypted yet")
		if al := alerts(d); !strings.Contains(al, "homes-not-encrypted") || !strings.Contains(al, st.why) {
			t.Fatalf("%s: GET /alerts: %s", st.name, al)
		}
		hers := login(d, "alice")
		if st.hersErr == "" {
			if out, _ := w2OpenTerm(t, d, "apps/alice", hers).run(t, "cat ~/hers", time.Minute); !strings.Contains(out, "hers") {
				t.Fatalf("%s: alice's encrypted home: %s", st.name, out)
			}
		} else if why := ehRefused(t, d, "apps/alice", hers); !strings.Contains(why, st.hersErr) {
			t.Fatalf("%s: alice's encrypted home, refused: %s", st.name, why)
		}
		if _, err := os.Lstat(filepath.Join(ws, "homes", "alice")); err == nil {
			t.Fatalf("%s: a plaintext homes/alice was made", st.name)
		}
	}
}

// covers D254 release A for a VM session: the namespace jail the guest
// runs in attaches the clone of the encrypted home, the guest sees it at
// the same $HOME through the jail's export — read-write, the same home a
// namespace session has — and the host still finds only ciphertext.
// Skips where VMs can't run.
func TestEncryptedHomeVM(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	ehNeed(t, d)
	var st struct{ Status xbindtest.VMStatus }
	d.Must(t, "GET", "/api/xbin/vm", nil, 200).Decode(t, &st)
	if !st.Status.Available {
		t.Skipf("VM sandboxes unavailable here: %s", st.Status.Reason)
	}
	d.Must(t, "PUT", "/api/xbin/vm/policy", map[string]any{"terminals": true, "budgetMiB": 8192}, 200)
	ehTiles(t, d, "apps/hers")
	d.AddUser(t, "alice", "pw-alice-7d1f02", "user", map[string]string{"apps/hers": "terminal"})
	ehOwn(t, d, map[string]string{"apps/hers": "user:alice"})
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-7d1f02"))
	marker := fmt.Sprintf("EHVM%dMARK", time.Now().UnixNano())
	ns := w2OpenTerm(t, d, "apps/hers", alice)
	if _, rc := ns.run(t, "echo FROM-NS-"+marker+" > ~/from-ns", time.Minute); rc != 0 {
		t.Fatal("the namespace session's write")
	}
	vmS := w2OpenTerm(t, d, "apps/hers&vm=1", alice)
	out, rc := vmS.run(t, "uname -r; cat ~/from-ns && echo FROM-VM-"+marker+" > ~/from-vm && echo HOME=$HOME", 3*time.Minute)
	if rc != 0 || !strings.Contains(out, "FROM-NS-"+marker) || !strings.Contains(out, "HOME="+filepath.Join(d.WS, "homes", "alice")) {
		t.Fatalf("alice's VM terminal:\n%s", out)
	}
	if r := ehRows(t, d, alice)[vmS.id]; r.Home == nil || r.Home.Encryption != "encrypted" {
		t.Fatalf("the VM session's row: %+v", r.Home)
	}
	if out, _ := ns.run(t, "cat ~/from-vm", time.Minute); !strings.Contains(out, "FROM-VM-"+marker) {
		t.Fatalf("the namespace session does not see the VM's write:\n%s", out)
	}
	for _, dir := range []string{d.WS, os.TempDir()} {
		if hits := ehGrep(dir, marker); len(hits) > 0 {
			t.Fatalf("the plaintext is on the host under %s: %v", dir, hits)
		}
	}
	if _, err := os.Lstat(filepath.Join(d.WS, "homes", "alice")); err == nil {
		t.Fatal("a plaintext homes/alice exists")
	}
}

// covers D254 with the operator's switch off from the first boot (the
// review's F7): no probe runs — nothing is made under homes/, no gocryptfs
// is started — and the log says what is true; a new account's home is the
// plaintext one, labelled so.
func TestEncryptedHomesSwitchedOffAtBoot(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Env: []string{"XBIN_HOMES_ENCRYPT=off"}})
	if _, err := os.Lstat(filepath.Join(d.WS, "homes", ".enc")); err == nil {
		t.Fatal("the switch is off and homes/.enc was made at boot (the probe ran)")
	}
	if log := d.LogTail(400); !strings.Contains(log, "switched off") || !strings.Contains(log, "nothing was probed") || strings.Contains(log, "new homes are created encrypted") {
		t.Fatalf("what boot said of encrypted homes:\n%s", log)
	}
	ehTiles(t, d, "apps/bob")
	d.AddUser(t, "bob", "pw-bob-2a9c44", "user", map[string]string{"apps/bob": "terminal"})
	ehOwn(t, d, map[string]string{"apps/bob": "user:bob"})
	bob := xbindtest.H("Authorization", "Bearer "+d.Login(t, "bob", "pw-bob-2a9c44"))
	if out, code := d.RunInSession(t, "apps/bob", "echo mine > ~/mine", bob); code != 0 {
		t.Fatalf("bob's session: %s", out)
	}
	if b, err := os.ReadFile(filepath.Join(d.WS, "homes", "bob", "mine")); err != nil || string(b) != "mine\n" {
		t.Fatalf("bob's new home is not the plaintext one: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(d.WS, "homes", ".enc")); err == nil {
		t.Fatal("a session with the switch off made homes/.enc")
	}
}
