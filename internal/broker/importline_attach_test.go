package broker

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/deployments"
)

// covers D291 — what a tile.import line follows, as gitsrc reads the @ref
// without asking the repository: a tags prefix, the repository's own tags,
// a follow named apart; and the call it makes says exactly that — the
// repository's own tags by the text's @v*, every other follow by name, and
// none when nothing was named (the route resolves it).
func TestImportLineFollowWords(t *testing.T) {
	w, _, _ := importWorld(t)
	for _, c := range []struct{ args, line, source, follow string }{
		{`{"source":"gitlab.example.com/acme/mono/tiles/calendar@calendar-v*"}`, "Import the tile apps/calendar from gitlab.example.com/acme/mono/tiles/calendar — it follows version tags like calendar-v1.2.3",
			"gitlab.example.com/acme/mono/tiles/calendar", `{"kind":"tags","name":"calendar-"}`},
		{`{"source":"github.com/acme/calendar@v*","name":"cal2"}`, "Import the tile apps/cal2 from github.com/acme/calendar — it follows version tags like v1.2.3",
			"github.com/acme/calendar@v*", ""},
		{`{"source":"github.com/acme/tiles/calendar","follow":{"kind":"tags","name":"calendar-"}}`, "Import the tile apps/calendar from github.com/acme/tiles/calendar — it follows version tags like calendar-v1.2.3",
			"github.com/acme/tiles/calendar", `{"kind":"tags","name":"calendar-"}`},
		{`{"source":"https://github.com/acme/tiles/tree/v2.0.0/calendar"}`, "Import the tile apps/calendar from github.com/acme/tiles/calendar — it is pinned to v2.0.0 and never updates",
			"github.com/acme/tiles/calendar", `{"kind":"pin","name":"v2.0.0"}`},
		{`{"source":"github.com/acme/tiles/calendar"}`, "Import the tile apps/calendar from github.com/acme/tiles/calendar — it follows the repository's version tags, or its default branch when it has none",
			"github.com/acme/tiles/calendar", ""},
	} {
		pv, err := w.b.PreviewPlanned(principalFor(t, w.b.Users, "alice"), delegation.ChangeOp{Kind: ChangeTileImport, Args: json.RawMessage(c.args)}, nil)
		if err != nil || pv.Line != c.line {
			t.Errorf("%s: %q %v", c.args, pv.Line, err)
			continue
		}
		var body struct {
			Source string          `json:"source"`
			Follow json.RawMessage `json:"follow"`
		}
		_ = json.Unmarshal(pv.Call.Body, &body)
		if body.Source != c.source || string(body.Follow) != c.follow {
			t.Errorf("%s: the call %s", c.args, pv.Call.Body)
		}
	}
}

// covers D291 D294 — the lines that switch a tile that exists (spec §1a):
// an attach says the tile follows the repository from now on, always says
// it runs outside code (CODE:, a note: it starts ticked), says nothing it
// could only know by
// fetching (whether the code is the same), and is a tile manager's; one for
// a tile that follows a repository already is blocked. A detach says what
// the tile keeps running, brings in no code (no warning), says the folder
// is filled first when it never was, and is a manager's too. Nothing is
// dialed by a proposal.
func TestImportAttachDetachWords(t *testing.T) {
	w, f, routes := importWorld(t)
	f.set(func(f *fakeImports) { f.managers["alice users/alice/mcp"] = true })
	cs := w.planOnce(t, "alice", `[{"kind":"import.attach","args":{"tile":"users/alice/mcp","source":"github.com/acme/mono/tiles/crm"},"why":"track the release"},
		{"kind":"import.attach","args":{"tile":"apps/x","source":"github.com/acme/mono/tiles/crm"}},
		{"kind":"import.attach","args":{"tile":"apps/pg","source":"github.com/acme/mono/tiles/crm@v1.2.0"}},
		{"kind":"import.detach","args":{"tile":"apps/x"}},
		{"kind":"import.detach","args":{"tile":"apps/pu"}},
		{"kind":"import.detach","args":{"tile":"users/alice/mcp"}}]`)
	if got := flags(cs); got != "n[] Bn[] AB[] [] AN[] B[]" {
		t.Fatalf("flags: %s %+v", got, cs.Items)
	}
	at := cs.Items[0]
	if at.Line != "users/alice/mcp follows github.com/acme/mono/tiles/crm from now on: main runs that repository's code, and updates with it" ||
		len(at.Warnings) != 0 || len(at.Notes) != 1 || at.Notes[0] != "CODE: it runs that repository's code, and its later versions as they are published" ||
		at.BeforeText != "runs its own code" || !strings.HasPrefix(at.AfterText, "runs the code of github.com/acme/mono/tiles/crm: follows the repository's version tags") {
		t.Errorf("an attach: %+v", at)
	}
	eff := strings.Join(at.Effects, "|")
	for _, want := range []string{"stays exactly as it was", "its files stay too", "live reload leaves it", "waits for an approval of its own", "installs each one by itself"} {
		if !strings.Contains(eff, want) {
			t.Errorf("an attach's effects lack %q: %s", want, eff)
		}
	}
	if strings.Contains(eff+at.Line, "identical") || strings.Contains(eff+at.Line, "shows what changes") {
		t.Errorf("an attach says what only a fetch could tell: %s", eff)
	}
	if cs.Items[1].Blocked != delegation.ImportAlreadyFollows {
		t.Errorf("an attach of an imported tile: %q", cs.Items[1].Blocked)
	}
	if it := cs.Items[2]; it.Blocked == "" || it.Line != "Make apps/pg follow github.com/acme/mono/tiles/crm@v1.2.0" || len(it.Effects)+len(it.Warnings)+len(it.Notes) != 0 {
		t.Errorf("an attach of a tile the conversation can't see: its arguments and the refusal, nothing else: %+v", it)
	}
	// one an admin manages: theirs to ask for
	f.set(func(f *fakeImports) { delete(f.tiles, "apps/pu") })
	if cs := w.planOnce(t, "alice", `[{"kind":"import.attach","args":{"tile":"apps/pu","source":"github.com/acme/pu"}}]`); flags(cs) != "AN[]" || cs.Items[0].Line != "Make apps/pu follow github.com/acme/pu" {
		t.Errorf("an attach by someone who doesn't manage it: %s %+v", flags(cs), cs.Items[0])
	}
	dt := cs.Items[3]
	if dt.Line != "apps/x stops following github.com/acme/tiles/x; it keeps running v1.2.0" || len(dt.Warnings)+len(dt.Notes) != 0 ||
		dt.BeforeText != "follows github.com/acme/tiles/x, runs v1.2.0" || dt.AfterText != "an ordinary tile, runs v1.2.0" ||
		!strings.Contains(strings.Join(dt.Effects, "|"), "first filled with v1.2.0's files") {
		t.Errorf("a detach: %+v", dt)
	}
	if cs.Items[5].Blocked != delegation.ImportNotImported {
		t.Errorf("a detach of a tile that isn't imported: %q", cs.Items[5].Blocked)
	}
	// pinned, and a source the reading refuses
	cs = w.planOnce(t, "alice", `[{"kind":"import.attach","args":{"tile":"users/alice/mcp","source":"github.com/acme/mono/tiles/crm@v1.2.0"}},
		{"kind":"import.attach","args":{"tile":"users/alice/mcp","source":"https://ann:hunter2@github.com/a/b"}}]`)
	if it := cs.Items[0]; it.Line != "users/alice/mcp follows github.com/acme/mono/tiles/crm from now on: main runs that repository's code, pinned to v1.2.0" ||
		len(it.Warnings) != 0 || len(it.Notes) != 1 || it.Notes[0] != "CODE: it runs that repository's code" {
		t.Errorf("a pinned attach: %+v", it)
	}
	if it := cs.Items[1]; it.Line != "Make users/alice/mcp follow a source xbin refuses" || it.Blocked == "" || strings.Contains(it.Blocked, "hunter2") {
		t.Errorf("a refused source: %+v", it)
	}
	for _, args := range []string{`{"kind":"import.attach","args":{"tile":"users/alice/mcp"}}`, `{"kind":"import.attach","args":{"source":"github.com/a/b"}}`,
		`{"kind":"import.attach","args":{"tile":"users/alice/mcp","source":"github.com/a/b","path":"x"}}`,
		`{"kind":"import.attach","args":{"tile":"users/alice/mcp","source":"github.com/a/b@main","follow":{"kind":"tags"}}}`,
		`{"kind":"import.detach","args":{"tile":"apps/x","hold":true}}`, `{"kind":"import.attach","args":{"tile":"apps/q","source":"github.com/a/b"}}`} {
		if code, body := w.do("POST", "/delegate/plans", `{"title":"t","items":[`+args+`]}`, agentOf("alice")); code != 400 {
			t.Errorf("%s: %d %s", args, code, body)
		}
	}
	// a tile.import line's tile can't be attached in the same plan
	if code, body := w.do("POST", "/delegate/plans", `{"title":"t","items":[{"kind":"tile.import","args":{"source":"github.com/acme/tiles/calendar"}},
		{"kind":"import.attach","args":{"tile":"apps/calendar","source":"github.com/acme/tiles/calendar"}}]}`, agentOf("alice")); code != 400 || !strings.Contains(body, delegation.ImportStandsAlone) {
		t.Errorf("an attach of the tile an import makes: %d %s", code, body)
	}
	if n := len(routes.taken()); n != 0 {
		t.Fatalf("describing the lines called the routes %d times", n)
	}
}

// covers D291 — the agent reads of an attach it could not apply only its
// arguments (a blocked one: the import's own refusal; one that needs an
// admin: no line of xbind's); an older client that doesn't name the two
// kinds applies neither (409); a detach is applied through the route as the
// approver, with its out.
func TestImportAttachDetachForAgentAndApply(t *testing.T) {
	w, _, routes := importWorld(t)
	_, alice := w.session("alice")
	cs := w.plan(t, "alice", `[{"kind":"import.attach","args":{"tile":"apps/pg","source":"github.com/acme/mono/tiles/crm"}},
		{"kind":"import.attach","args":{"tile":"apps/x","source":"github.com/acme/mono/tiles/crm"}},{"kind":"import.detach","args":{"tile":"apps/x"}}]`)
	code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("alice"))
	if code != 200 || strings.Contains(body, "CODE") || strings.Contains(body, "from now on") || !strings.Contains(body, "Make apps/pg follow github.com/acme/mono/tiles/crm") ||
		!strings.Contains(body, delegation.ImportAlreadyFollows) || !strings.Contains(body, "apps/x stops following github.com/acme/tiles/x") {
		t.Errorf("the agent's read: %d %s", code, body)
	}
	code, body = w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[3],"knows":["access.set","builtin.update","tile.import","import.update","import.settings"]}`, alice)
	if code != 409 || !strings.Contains(body, `"kinds":["import.detach"]`) {
		t.Errorf("a client that doesn't know import.detach: %d %s", code, body)
	}
	done := w.approve(t, cs.ID, `{"items":[3],`+knowsAll+`}`, alice)
	if done.Items[2].Result != delegation.ItemApplied || done.Items[0].Result == delegation.ItemApplied {
		t.Fatalf("applied: %s %+v", results(done), done.Items)
	}
	calls := routes.taken()
	if len(calls) != 1 || calls[0].Path != "/imports/detach" || calls[0].Body["tile"] != "apps/x" || calls[0].P.UserID != "alice" || calls[0].P.Agent != "" {
		t.Fatalf("the detach's call: %+v", calls)
	}
	if o := importOutOf(t, done.Items[2]); o.Tile != "apps/x" {
		t.Errorf("the detach's out: %+v", o)
	}
}

// covers D291 D294 — a settings line that can install code at once says
// which version (the newest xbind has seen), as an import says it runs
// outside code: a CODE: note, which leaves it ticked — resuming held
// updates, notify becoming auto, a shorter wait. One that can't install
// anything — auto to notify, a hold, a longer wait, a resume where nothing
// waits or updates only tell — carries none.
func TestImportSettingsThatInstallSaySo(t *testing.T) {
	w, f, _ := importWorld(t)
	held := func(on bool, mode, wait string) {
		f.set(func(f *fakeImports) {
			it := f.tiles["apps/x"]
			it.Import.Hold, it.Import.Policy = nil, deployments.ImportPolicy{Mode: mode, Wait: wait}
			if on {
				it.Import.Hold = &deployments.ImportHold{Commit: impC1, By: "user:alice", Why: "rolled back"}
			}
			f.tiles["apps/x"] = it
		})
	}
	const warn = "CODE: v1.3.0, the newest version xbin has seen of it, may install as soon as this is applied"
	for _, c := range []struct {
		hold       bool
		mode, wait string
		args       string
		warned     bool
	}{
		{true, "", "", `{"tile":"apps/x","hold":false}`, true},
		{true, "notify", "", `{"tile":"apps/x","hold":false}`, false},
		{false, "notify", "", `{"tile":"apps/x","mode":"auto"}`, true},
		{false, "notify", "", `{"tile":"apps/x","mode":""}`, true}, // the workspace's default is auto
		{false, "auto", "72h", `{"tile":"apps/x","wait":"0s"}`, true},
		{false, "auto", "0s", `{"tile":"apps/x","wait":"72h"}`, false},
		{false, "auto", "", `{"tile":"apps/x","mode":"notify"}`, false},
		{false, "", "", `{"tile":"apps/x","hold":true}`, false},
		{true, "notify", "", `{"tile":"apps/x","mode":"auto"}`, false}, // still held
	} {
		held(c.hold, c.mode, c.wait)
		cs := w.planOnce(t, "alice", `[{"kind":"import.settings","args":`+c.args+`}]`)
		it := cs.Items[0]
		got := len(it.Notes) == 1 && it.Notes[0] == warn
		if got != c.warned || !c.warned && len(it.Notes) != 0 || len(it.Warnings) != 0 || it.Blocked != "" {
			t.Errorf("held %v, %q/%q, %s: notes %v, warnings %v (blocked %q)", c.hold, c.mode, c.wait, c.args, it.Notes, it.Warnings, it.Blocked)
		}
	}
	// nothing seen: nothing to install
	held(true, "", "")
	f.set(func(f *fakeImports) { f.vers["apps/x"] = ImportVersions{} })
	if cs := w.planOnce(t, "alice", `[{"kind":"import.settings","args":{"tile":"apps/x","hold":false}}]`); len(cs.Items[0].Warnings)+len(cs.Items[0].Notes) != 0 {
		t.Errorf("a resume with nothing seen: %v %v", cs.Items[0].Warnings, cs.Items[0].Notes)
	}
}
