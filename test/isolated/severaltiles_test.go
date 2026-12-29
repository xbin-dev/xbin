//go:build linux && integration

package isolated

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// A session on six real tiles under --isolate, in both layouts: an admin's
// sandbox and a member's. It writes, commits and builds in each and can
// write nowhere else; each tile's token acts as that tile; git fetches a
// tile's checkpoints with that tile's token, into that tile's repository
// alone. Then the endings, each through the route it comes by, with a tile
// that isn't the first.
func TestSessionOnSixTiles(t *testing.T) {
	a := xbindtest.Require(t)
	dir, err := os.MkdirTemp("", "xbindtest-several-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	ws := filepath.Join(dir, "ws")
	six := []string{"shop/orders", "shop/stock", "shop/mail", "crm/leads", "crm/[odd] name", "crm/leads/notes"}
	agentBin := filepath.Join(ws, "shop/orders", ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	for _, tl := range append(slices.Clone(six), "shop/seventh", "shop/secret") {
		name := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r
			}
			return -1
		}, tl)
		d.WriteTile(t, tl, map[string]string{"xbin.json": `{}`, "index.html": "<!doctype html><title>" + name + "</title>",
			"tool/go.mod": "module " + name + "\n\ngo 1.24\n", "tool/main.go": "package main\n\nfunc main() { println(\"" + name + "\") }\n"})
		d.WaitComponent(t, tl)
	}
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	levels := map[string]string{"shop/seventh": "read"}
	for _, tl := range six {
		levels[tl] = "terminal"
	}
	// two of them have deployments, so checkpoints to fetch
	for _, tl := range []string{six[1], six[4]} {
		d.Must(t, "POST", "/api/xbin/deployments/add", map[string]any{"tile": tl, "deployment": "dev"}, 200)
	}
	d.AddUser(t, "carol", "pw-carol-5c2e81", "admin", nil)
	carol := xbindtest.H("Authorization", "Bearer "+d.Login(t, "carol", "pw-carol-5c2e81"))
	query := func(tiles ...string) string {
		q := strings.NewReplacer(" ", "%20", "[", "%5B", "]", "%5D")
		out := q.Replace(tiles[0])
		for _, tl := range tiles[1:] {
			out += "&tiles=" + q.Replace(tl)
		}
		return out
	}

	works := func(t *testing.T, who string, s *w2Term, member bool) {
		t.Helper()
		sh := func(script string) string {
			out, _ := s.run(t, script, 4*time.Minute)
			return out
		}
		for i, tl := range six {
			out := sh(fmt.Sprintf(`cd '%s/%s' && echo %s-%d > made && git log --format=first:%%s | tail -1 && git add -A && git commit -q -m "by %s" && git log -1 --format=%%s && (cd tool && GOWORK=off go build -o /tmp/t%d . && /tmp/t%d)`, ws, tl, who, i, who, i, i))
			if !strings.Contains(out, "by "+who) || !strings.Contains(out, "first:initial commit") || !strings.Contains(out, strings.ReplaceAll(filepath.Base(tl), "[odd] name", "crmoddname")[:4]) {
				t.Errorf("%s: writing, committing and building in %s:\n%s", who, tl, out)
			}
			if b, _ := os.ReadFile(filepath.Join(ws, tl, "made")); string(b) != fmt.Sprintf("%s-%d\n", who, i) {
				t.Errorf("%s: what it wrote in %s didn't reach the workspace: %q", who, tl, b)
			}
		}
		for what, script := range map[string]string{
			"a tile beside them":           `echo x > '%s/shop/seventh/made'`,
			"a tile's own directory moved": `mv '%s/shop/stock' '%[1]s/shop/moved'`,
			"a new tile beside them":       `mkdir '%s/shop/new'`,
			"the folder they lie in":       `echo x > '%s/shop/file'`,
			"the workspace's root":         `echo x > '%s/xbin.json'`,
			"xbind's data":                 `echo x > '%s/data/x'`,
			"xbind's own tree":             `echo x > '%s/.xbin/x'`,
			"its git settings":             `echo x > /opt/xbin/git/0.gitconfig`,
		} {
			if strings.Contains(script, "%") {
				script = fmt.Sprintf(script, ws)
			}
			if out := sh("(" + script + ") 2>&1 && echo WROTE-''IT"); strings.Contains(out, "WROTE-IT") {
				t.Errorf("%s: it wrote %s: %s", who, what, out)
			}
		}
		if b, _ := os.ReadFile(filepath.Join(ws, "shop/seventh/made")); len(b) != 0 {
			t.Errorf("%s: the seventh tile was written", who)
		}
		if out := sh(`ls '` + ws + `/shop'`); strings.Contains(out, "secret") == member || !strings.Contains(out, "seventh") {
			t.Errorf("%s: what it sees beside its tiles: %s", who, out)
		}

		var by map[string]string
		if err := json.Unmarshal([]byte(sh(`printf %s "$XBIN_TILES"`)), &by); err != nil || len(by) != len(six) {
			t.Fatalf("%s: XBIN_TILES: %v %v", who, by, err)
		}
		for _, tl := range six {
			out := sh(`curl -s -H 'Authorization: Bearer ` + by[tl] + `' "$XBIN_URL/api/xbin/whoami"`)
			if by[tl] == "" || !strings.Contains(out, `"`+tl+`"`) {
				t.Errorf("%s: %s's token is somebody else's: %s", who, tl, out)
			}
		}
		if out := sh(`echo "$XBIN_COMPONENT"; [ "$XBIN_TOKEN" = '` + by[six[0]] + `' ] && echo SAME`); !strings.Contains(out, six[0]) || !strings.Contains(out, "SAME") {
			t.Errorf("%s: the first tile's variables: %s", who, out)
		}
		for i, tl := range six {
			out := sh(`cd '` + ws + `/` + tl + `' && git fetch -q xbin-deploy 2>&1; git for-each-ref refs/deploy --format='REF-%(refname)'; git show refs/deploy/dev:index.html 2>/dev/null`)
			has := strings.Contains(out, "REF-refs/deploy/dev")
			if want := i == 1 || i == 4; has != want || has && !strings.Contains(out, map[int]string{1: "shopstock", 4: "crmoddname"}[i]) {
				t.Errorf("%s: git fetch xbin-deploy in %s: %s", who, tl, out)
			}
		}
		if out := sh(`git -C '` + ws + `/shop/stock' -c http.extraHeader= ls-remote "$XBIN_URL/api/xbin/checkpoints/crm/leads.git" 2>&1; echo`); strings.Contains(out, "refs/heads") {
			t.Errorf("%s: a tile without deployments serves checkpoints: %s", who, out)
		}
	}

	// tiles written by hand, as these: opening a session made each of its own
	// a repository (works), and nobody else's
	if out, code := d.RunInSession(t, "shop/seventh", "git --no-pager log --format=%s && git status --short", carol); code != 0 || strings.TrimSpace(strings.ReplaceAll(out, "\r", "")) != "initial commit" {
		t.Errorf("a shell on one tile written by hand: its history is %q (exit %d)", out, code)
	}
	for _, tl := range append(slices.Clone(six), "shop/secret") {
		if _, err := os.Stat(filepath.Join(ws, tl, ".git")); err == nil {
			t.Errorf("%s was made a repository by a session on another tile", tl)
		}
	}
	admin := w2OpenTerm(t, d, query(six...), carol)
	works(t, "admin", admin, false)

	d.AddUser(t, "alice", "pw-alice-7d1f00", "user", levels, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-7d1f00"))
	member := w2OpenTerm(t, d, query(six...), alice)
	works(t, "member", member, true)
	t.Run("a member asks for one that isn't hers", func(t *testing.T) {
		for _, tl := range []string{"shop/seventh", "shop/secret"} {
			if _, r, err := d.Dial(t, "/ws/term?cwd="+query(six[0], tl), alice); err == nil || r.Status != 403 || !strings.Contains(r.String(), `"tile":"`+tl+`"`) {
				t.Errorf("%s: %d %s (%v)", tl, r.Status, r, err)
			}
		}
	})

	// the endings, by a tile that isn't the first
	live := func(id string) bool {
		var rows []struct{ ID string }
		d.Must(t, "GET", "/api/xbin/term/sessions", nil, 200, alice).Decode(t, &rows)
		return slices.ContainsFunc(rows, func(r struct{ ID string }) bool { return r.ID == id })
	}
	gone := func(what, id string) {
		t.Helper()
		xbindtest.Eventually(t, time.Minute, what+" ends the session", func() (bool, string) { return !live(id), "it still runs" })
	}
	agentOn := func(tiles ...string) string {
		t.Helper()
		var info struct{ ID string }
		d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tiles[0], "kind": "agent", "provider": "fake", "tiles": tiles}, 200, alice).Decode(t, &info)
		return info.ID
	}
	// an agent's turn: what changed in each tile, from snapshots of its own
	id := agentOn(six...)
	d.FollowSession(t, id, alice)
	type ev struct {
		Type string
		Data struct {
			Status  string
			PID     string
			Turn    int
			Changes []struct{ Tile, Path string }
		}
	}
	events := func(typ string) (out []ev) {
		var got struct{ Events []ev }
		d.Must(t, "GET", "/api/xbin/term/sessions/"+id+"/events", nil, 200, alice).Decode(t, &got)
		for _, e := range got.Events {
			if e.Type == typ {
				out = append(out, e)
			}
		}
		return out
	}
	d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": "perm"}, 200, alice)
	var ask []ev
	xbindtest.Eventually(t, time.Minute, "its question", func() (bool, string) { ask = events("permission.request"); return len(ask) > 0, "none" })
	for _, tl := range []string{six[2], six[4]} {
		if err := os.WriteFile(filepath.Join(ws, tl, "during.txt"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/permissions/"+ask[0].Data.PID, map[string]any{"decision": "allow_once"}, 200, alice)
	xbindtest.Eventually(t, time.Minute, "what the turn changed", func() (bool, string) {
		for _, e := range events("files.changed") {
			if e.Data.Turn == 1 {
				if fmt.Sprint(e.Data.Changes) != fmt.Sprintf("[{%s during.txt} {%s during.txt}]", six[4], six[2]) {
					t.Errorf("the turn changed %v", e.Data.Changes)
				}
				return true, ""
			}
		}
		return false, "no files.changed of the turn"
	})
	if r := d.Call(t, "GET", "/api/xbin/term/sessions/"+id+"/diff?turn=1&tile="+query(six[4]), nil, alice); r.Status != 200 || !strings.Contains(string(r.Body), "+++ b/during.txt") {
		t.Errorf("one tile's patch: %d %s", r.Status, r)
	}
	d.Must(t, "DELETE", "/api/xbin/term/sessions/"+id, nil, 204, alice)

	member.conn.Close()
	if !live(member.id) {
		t.Fatal("her terminal ended with its socket")
	}
	id = agentOn(six[0], six[3])
	d.Must(t, "POST", "/api/xbin/deployments/protect", map[string]any{"tile": six[1], "on": true}, 200)
	gone("a protected primary on another tile", member.id)
	if !live(id) {
		t.Error("a session that isn't on the protected tile ended")
	}
	d.Must(t, "POST", "/api/xbin/tiles/delete", map[string]any{"tile": six[5], "confirm": six[5]}, 200)
	if !live(id) {
		t.Error("a session that isn't on the deleted tile ended")
	}
	d.Must(t, "POST", "/api/xbin/tiles/delete", map[string]any{"tile": six[3], "confirm": six[3]}, 200)
	if live(id) {
		t.Error("deleting another of its tiles left the session running")
	}
	if _, err := os.Stat(filepath.Join(ws, six[3])); err == nil {
		t.Error("the deleted tile is still there")
	}
}

// The same in a VM: its guest is given each tile, and nothing else to write.
func TestSessionOnSeveralTilesInAVM(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	d.RequireVM(t)
	d.Must(t, "PUT", "/api/xbin/vm/policy", map[string]any{"terminals": true}, 200)
	for _, tl := range []string{"shop/orders", "shop/stock", "crm/leads", "crm/other"} {
		d.WriteTile(t, tl, map[string]string{"xbin.json": `{}`, "index.html": tl})
		d.WaitComponent(t, tl)
	}
	d.AddUser(t, "carol", "pw-carol-5c2e81", "admin", nil)
	carol := xbindtest.H("Authorization", "Bearer "+d.Login(t, "carol", "pw-carol-5c2e81"))
	s := w2OpenTerm(t, d, "shop/orders&tiles=shop/stock&tiles=crm/leads&vm=1", carol)
	for _, tl := range []string{"shop/orders", "shop/stock", "crm/leads"} {
		if out, rc := s.run(t, "echo from-the-guest > '"+d.WS+"/"+tl+"/made'", time.Minute); rc != 0 {
			t.Errorf("writing in %s: %s", tl, out)
		}
		if b, _ := os.ReadFile(filepath.Join(d.WS, tl, "made")); string(b) != "from-the-guest\n" {
			t.Errorf("%s on the host: %q", tl, b)
		}
	}
	if out, rc := s.run(t, "echo x > '"+d.WS+"/crm/other/made' 2>&1", time.Minute); rc == 0 {
		t.Errorf("it wrote in a tile that isn't its own: %s", out)
	}
	if out, _ := s.run(t, `echo "$XBIN_TILES"; git config --get remote.xbin-deploy.url; uname -r`, time.Minute); strings.Count(out, `":"`) != 3 {
		t.Errorf("its tokens: %s", out)
	}
	// in the VM budget it is no tile's
	var list struct {
		Health struct {
			VM struct {
				Used, UsedSeveral struct{ VMs, MemMiB int }
				UsedBy            map[string]any
			}
		}
	}
	raw := d.Must(t, "GET", "/api/xbin/sandboxes", nil, 200)
	raw.Decode(t, &list)
	if v := list.Health.VM; v.UsedSeveral.VMs != 1 || v.UsedSeveral.MemMiB == 0 || v.Used != v.UsedSeveral || len(v.UsedBy) != 0 {
		t.Errorf("its VM is booked to %+v, by tile %v", v.UsedSeveral, v.UsedBy)
	}
}
