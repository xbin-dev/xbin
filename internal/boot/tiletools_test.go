package boot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D343 — the door's tile tools are judged exactly as the same bx
// command from the session: an xbind in this process (auth on, the zero
// state's static tile apps/zs), sessions whose principal is a real terminal
// token's, and for every tool and action the tool's answer beside what the
// route behind bx answers that token for the same request.
func TestTileToolsJudgedAsBx(t *testing.T) {
	ws := zsWorkspace(t)
	d := zsBoot(t, ws)
	const tile = "apps/zs"
	for _, u := range []users.User{
		{ID: "bob", Role: users.RoleUser, Tiles: map[string]string{tile: users.LevelTerminal, "apps/zsnode": users.LevelTerminal}},
		{ID: "eve", Role: users.RoleUser, Tiles: map[string]string{tile: users.LevelTerminal}},
		{ID: "fay", Role: users.RoleUser, Tiles: map[string]string{tile: users.LevelTerminal}},
	} {
		if _, err := d.st.Users.Upsert(u, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	reg := d.st.Term.AgentTools
	bob := d.st.Auth.MintTerminal(tile, "bob")
	other := d.st.Auth.MintTerminal("apps/zsnode", "bob") // another tile's session
	eve := d.st.Auth.MintTerminal(tile, "eve")
	fay := d.st.Auth.MintTerminal(tile, "fay")
	session := func(id, token, dep string) agenttools.Session {
		return agenttools.Session{ID: id, Tile: tile, Person: "bob", Provider: "fake", Net: "none", API: true, Deployment: dep,
			Principal: func() (auth.Principal, bool) { return d.st.Auth.TerminalPrincipal(token) }}
	}
	own := session("own", bob, "")
	call := func(s agenttools.Session, tool, args string) (string, bool) {
		t.Helper()
		params, _ := json.Marshal(map[string]any{"name": tool, "arguments": json.RawMessage(args)})
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		raw, rerr := reg.Serve(ctx, s, "tools/call", params)
		if rerr != nil {
			t.Fatalf("%s %s: %v", tool, args, rerr)
		}
		var res struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		}
		_ = json.Unmarshal(raw, &res)
		if len(res.Content) == 0 {
			t.Fatalf("%s %s: no content: %s", tool, args, raw)
		}
		return res.Content[0].Text, res.IsError
	}
	// bx is the route as bx asks it with token: the status and the error's text
	bx := func(token, method, path string, body any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, d.url+path, rd)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return resp.StatusCode, e.Error
		}
		return resp.StatusCode, string(b)
	}
	// same: the tool was refused, and its text carries the route's refusal for that token
	same := func(what, text string, isErr bool, code int, msg string) {
		t.Helper()
		if code < 400 {
			t.Fatalf("%s: bx's route accepted it (%d %s) — the case is wrong", what, code, msg)
		}
		if !isErr || !strings.Contains(text, msg) {
			t.Fatalf("%s: the tool answered %v %q; bx's route %d %q", what, isErr, text, code, msg)
		}
	}
	ok := func(what, text string, isErr bool, want ...string) {
		t.Helper()
		if isErr {
			t.Fatalf("%s: %q", what, text)
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Fatalf("%s: %q lacks %q", what, text, w)
			}
		}
	}

	// the zero state: status says no deployments, and how to try a change
	text, isErr := call(own, "tile_status", `{}`)
	ok("status, zero state", text, isErr, "a static tile", "Saves reach everyone: apps/zs has no deployments",
		"This session's calls, and tile_logs by default, reach main (the primary)", "tile_deployment action=add name=dev attach=true")
	text, isErr = call(own, "tile_deployment", `{"action":"log"}`)
	ok("log, zero state", text, isErr, "apps/zs has no deploy log: it has no deployments")
	text, isErr = call(own, "tile_deploy", `{"to":"dev"}`)
	if !isErr || !strings.Contains(text, "apps/zs has no deployment named dev (it has: main). Create it with tile_deployment action=add name=dev") {
		t.Fatalf("a deploy onto a deployment the tile lacks: %q", text)
	}

	// another tile's session, and a session whose person lost access, are
	// refused what bx's route refuses their tokens
	addBody := map[string]any{"tile": tile, "deployment": "dev", "dryRun": true}
	text, isErr = call(session("other", other, ""), "tile_deployment", `{"action":"add","name":"dev"}`)
	code, msg := bx(other, "POST", "/api/xbin/deployments/add", addBody)
	same("another tile's session adding", text, isErr, code, msg)
	text, isErr = call(session("other", other, ""), "tile_status", `{}`)
	code, msg = bx(other, "GET", "/api/xbin/tile-status?component="+tile, nil)
	same("another tile's session's status", text, isErr, code, strings.TrimSpace(msg))

	// add dev (a fresh checkpoint of the work tree, live reload follows it)
	text, isErr = call(own, "tile_deployment", `{"action":"add","name":"dev","attach":true}`)
	ok("add dev", text, isErr, "Added dev at /c/apps/zs+dev/", "with empty data", "Live reload moved from main to dev: later saves reach dev only")
	text, isErr = call(own, "tile_status", `{}`)
	ok("status with dev", text, isErr, "Saves reach dev only (live reload follows it); main, the primary, runs c:", "<- saves go here", "<- this session")

	// a code move onto dev; onto main only with the person's word
	writeTileFile(t, ws, tile, "index.html", "<!doctype html><html><head></head><body>v2</body></html>\n")
	text, isErr = call(own, "tile_deploy", `{"to":"dev"}`)
	ok("deploy onto dev", text, isErr, "dev now runs c:")
	text, isErr = call(own, "tile_deploy", `{"to":"main","action":"promote","from":"dev"}`)
	if !isErr || !strings.Contains(text, "Not done: this moves code onto main, the primary of apps/zs") {
		t.Fatalf("a promote onto main without the word: %q", text)
	}
	text, isErr = call(own, "tile_deploy", `{"to":"main","action":"promote","from":"dev","person_asked":true}`)
	ok("promote onto main with the word", text, isErr, "main now runs c:", "(promoted from dev")
	text, isErr = call(own, "tile_deploy", `{"to":"dev","action":"rollback"}`)
	ok("roll back dev", text, isErr, "dev now runs c:", "again (rolled back from c:")
	text, isErr = call(own, "tile_deployment", `{"action":"log","name":"dev"}`)
	ok("dev's deploy log", text, isErr, "apps/zs+dev deploy log, newest first:", "rollback", "deploy")
	text, isErr = call(own, "tile_deployment", `{"action":"diff","from":"main","to":"dev"}`)
	ok("a diff", text, isErr, "Diff main (c:", "index.html")
	text, isErr = call(own, "tile_deployment", `{"action":"diff","from":"main","to":"dev","patch":true,"path":"index.html"}`)
	ok("a patch", text, isErr, "-<!doctype html><html><head></head><body>v2</body></html>")
	text, isErr = call(own, "tile_deployment", `{"action":"branch","name":"dev","branch":"main"}`)
	ok("assign dev a branch", text, isErr, "dev requires branch main now")
	text, isErr = call(own, "tile_deployment", `{"action":"branch","name":"main","branch":"main"}`)
	code, msg = bx(bob, "POST", "/api/xbin/deployments/branch", map[string]any{"tile": tile, "deployment": "main", "branch": "main", "dryRun": true})
	same("a branch for main", text, isErr, code, msg)
	text, isErr = call(own, "tile_deployment", `{"action":"branch","name":"dev","clear":true}`)
	ok("clear dev's branch", text, isErr, "dev requires no branch now")

	// a session bound to dev reads dev by default and moves code as bx there would
	devTok := d.st.Auth.MintTerminalTarget(tile, "bob", "dev")
	bound := session("bound", devTok, "dev")
	text, isErr = call(bound, "tile_status", `{}`)
	ok("a dev-bound session's status", text, isErr, "apps/zs, dev: a static tile", "This session's calls, and tile_logs by default, reach dev")
	text, isErr = call(bound, "tile_deploy", `{"to":"main","person_asked":true,"dry_run":true}`)
	ok("a dev-bound session's dry run onto main", text, isErr, "Dry run, nothing changed. Deploy the work tree to main (the primary of apps/zs)")

	// lost access: eve is read-only on the tile now; fay's account is disabled
	if _, err := d.st.Users.Upsert(users.User{ID: "eve", Role: users.RoleUser, Tiles: map[string]string{tile: users.LevelRead}}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.st.Users.Upsert(users.User{ID: "fay", Role: users.RoleUser, Tiles: map[string]string{tile: users.LevelTerminal}, Disabled: true}, ""); err != nil {
		t.Fatal(err)
	}
	deployBody := map[string]any{"tile": tile, "deployment": "dev", "dryRun": true}
	text, isErr = call(session("eve", eve, ""), "tile_deploy", `{"to":"dev"}`)
	code, msg = bx(eve, "POST", "/api/xbin/deployments/deploy", deployBody)
	same("a session whose person lost write", text, isErr, code, msg)
	text, isErr = call(session("eve", eve, ""), "tile_deployment", `{"action":"remove","name":"dev","person_asked":true}`)
	code, msg = bx(eve, "POST", "/api/xbin/deployments/remove", map[string]any{"tile": tile, "deployment": "dev", "confirm": "erase", "dryRun": true})
	same("a session whose person lost write, removing", text, isErr, code, msg)
	text, isErr = call(session("fay", fay, ""), "tile_deploy", `{"to":"dev"}`)
	if !isErr || !strings.Contains(text, "can no longer act on xbind") {
		t.Fatalf("a session whose person was disabled: %q", text)
	}
	if code, _ := bx(fay, "GET", "/api/xbin/deployments?tile="+tile, nil); code != http.StatusUnauthorized {
		t.Fatalf("bx with a disabled person's token: %d", code)
	}

	// a protected primary: refused with the flag and without, as bx is; dev still moves
	if code, msg := bx(d.owner, "POST", "/api/xbin/deployments/protect", map[string]any{"tile": tile, "on": true}); code != 200 {
		t.Fatalf("protecting main: %d %s", code, msg)
	}
	code, msg = bx(bob, "POST", "/api/xbin/deployments/deploy", map[string]any{"tile": tile, "deployment": "main", "dryRun": true})
	for _, args := range []string{`{"to":"main"}`, `{"to":"main","person_asked":true}`, `{"to":"main","action":"rollback","person_asked":true}`} {
		text, isErr = call(own, "tile_deploy", args)
		same("onto a protected primary "+args, text, isErr, code, msg)
		if !strings.Contains(text, "not yours to work around") {
			t.Fatalf("the refusal says what to do: %q", text)
		}
	}
	text, isErr = call(own, "tile_deploy", `{"to":"dev"}`)
	ok("onto dev while main is protected", text, isErr, "dev ")

	// data: reset and remove need the person's word; a job dev lacks is refused as by bx
	text, isErr = call(own, "tile_deployment", `{"action":"reset","name":"dev"}`)
	if !isErr || !strings.Contains(text, "Not done: resetting dev deletes everything in its data") {
		t.Fatalf("a reset without the word: %q", text)
	}
	text, isErr = call(own, "tile_deployment", `{"action":"reset","name":"dev","person_asked":true}`)
	ok("a reset with the word", text, isErr, "dev's data")
	text, isErr = call(own, "tile_deployment", `{"action":"run_now","name":"dev","job":"nightly"}`)
	code, msg = bx(bob, "POST", "/api/xbin/deployments/run-now", map[string]any{"tile": tile, "deployment": "dev", "job": "nightly"})
	same("run now of a job dev lacks", text, isErr, code, msg)
	text, isErr = call(own, "tile_deployment", `{"action":"remove","name":"dev"}`)
	if !isErr || !strings.Contains(text, "Not done: removing dev deletes its data, secrets and logs") {
		t.Fatalf("a remove without the word: %q", text)
	}
	text, isErr = call(own, "tile_deployment", `{"action":"remove","name":"dev","person_asked":true}`)
	ok("a remove with the word", text, isErr, "Removed dev")

	// a code-only session: tile_status (reduced) and tile_build, nothing else
	codeOnly := agenttools.Session{ID: "code", Tile: tile, Person: "bob", Provider: "fake", API: false}
	raw, _ := reg.Serve(context.Background(), codeOnly, "tools/list", nil)
	var l struct{ Tools []struct{ Name string } }
	_ = json.Unmarshal(raw, &l)
	var names []string
	for _, tl := range l.Tools {
		names = append(names, tl.Name)
	}
	if got := strings.Join(names, ","); got != "xbin_docs,tile_status,tile_build" {
		t.Fatalf("a code-only session is offered %s", got)
	}
	text, isErr = call(codeOnly, "tile_status", `{}`)
	ok("a code-only session's status", text, isErr, "apps/zs: a static tile", "This session has no tile API")
	// removing dev, which live reload followed, paused it: a build has nowhere to go
	text, isErr = call(codeOnly, "tile_build", `{}`)
	if !isErr || !strings.Contains(text, "live reload of apps/zs is paused") || !strings.Contains(text, "Instead: tile_deploy") {
		t.Fatalf("a code-only session's build of a paused tile: %q", text)
	}
	text, isErr = call(own, "tile_build", `{}`) // bx build judges the primary then: protected
	code, msg = bx(bob, "POST", "/api/xbin/tile-build?tile="+tile, nil)
	same("a build of a paused tile whose primary is protected", text, isErr, code, msg)
	codeNode := codeOnly
	codeNode.Tile = "apps/zsnode"
	text, isErr = call(codeNode, "tile_build", `{}`)
	ok("a code-only session's build", text, isErr, "Built and reloaded apps/zsnode: generation")
	text, isErr = call(codeOnly, "tile_deploy", `{"to":"main"}`)
	if !isErr || !strings.Contains(text, "not offered") {
		t.Fatalf("a code-only session deploying: %q", text)
	}
	gone := codeOnly
	gone.Person = "eve" // read-only on the tile now
	text, isErr = call(gone, "tile_build", `{}`)
	if !isErr || !strings.Contains(text, "may no longer open a terminal on apps/zs") {
		t.Fatalf("a code-only session whose person lost terminal access: %q", text)
	}

	// tile_build as bx build: a node tile builds, a broken one fails at build, a paused tile is refused
	nodeS := session("node", other, "")
	nodeS.Tile = "apps/zsnode"
	text, isErr = call(nodeS, "tile_build", `{}`)
	ok("a node tile's build", text, isErr, "Built and reloaded apps/zsnode: generation")
	text, isErr = call(nodeS, "tile_status", `{}`)
	ok("a node tile's status", text, isErr, "apps/zsnode, main (the primary): backend healthy")
	text, isErr = call(nodeS, "tile_logs", `{}`)
	ok("a node tile's log", text, isErr, "apps/zsnode log:", "--- gen ")
	if code, msg := bx(other, "POST", "/api/xbin/deployments/live-reload/pause", map[string]any{"tile": "apps/zsnode"}); code != 200 && !strings.Contains(msg, "isolation") {
		t.Fatalf("pausing: %d %s", code, msg)
	} else if code == 200 {
		text, isErr = call(nodeS, "tile_build", `{}`)
		code, msg = bx(other, "POST", "/api/xbin/tile-build?tile=apps/zsnode", nil)
		same("a build of a paused tile", text, isErr, code, msg)
	}
}

// writeTileFile writes one file of a tile (the watcher sees it as a save).
func writeTileFile(t *testing.T, ws, tile, rel, body string) {
	t.Helper()
	p := filepath.Join(ws, filepath.FromSlash(tile), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
