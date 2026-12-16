package users

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agentpolicy"
)

// rewriteAsV0398 is what an xbind of v0.3.98 or before does to users.json
// when it changes anything in it (here: adds a user, as the verification's
// probe did): it decodes the file into the fields it knows — this batch's
// agentCatalog and the agents key's subagents not among them — and writes
// back only those, every key it doesn't know dropped.
func rewriteAsV0398(t *testing.T, dir, addUser string) {
	t.Helper()
	path := filepath.Join(dir, "users.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, v0398Rewrite(t, b, addUser), 0o600); err != nil {
		t.Fatal(err)
	}
}

// v0398Agents is v0.3.98's WorkspaceAgents: agentpolicy.Rules and the
// credential mode, no subagents.
type v0398Agents struct {
	WorkspaceAgent json.RawMessage `json:"workspaceAgent"`
	Harnesses      json.RawMessage `json:"harnesses"`
	Models         json.RawMessage `json:"models"`
	Web            json.RawMessage `json:"web,omitempty"`
	MCP            json.RawMessage `json:"mcp,omitempty"`
	Credentials    string          `json:"credentials"`
}

func v0398Rewrite(t *testing.T, b []byte, addUser string) []byte {
	t.Helper()
	known := []string{"users", "orgs", "owners", "permissionSets", "netSets", "defaultTiles", "policy", "accessRequests",
		"requestCooldowns", "tokenLoginDisabled", "sso", "newUsers", "tileCreation", "personalDefaults",
		"passwordLoginDisabled", "nativeRuntimeDisabled", "chromeTiles", "deviceLimit", "agents", "retiredIds"}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, k := range known {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	if raw, ok := in["agents"]; ok {
		var a v0398Agents
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		out["agents"] = a
	}
	if addUser != "" {
		var users []json.RawMessage
		if raw, ok := in["users"]; ok {
			if err := json.Unmarshal(raw, &users); err != nil {
				t.Fatal(err)
			}
		}
		users = append(users, json.RawMessage(`{"id":"`+addUser+`","name":"`+addUser+`","role":"user","tiles":{},"passHash":"x","created":1}`))
		out["users"] = users
	}
	nb, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return nb
}

// The simulation against what v0.3.98 really did (the verification's probe,
// ~/buxon-keep/2026-12-16/ta-verify/compat98/: users.json this batch's
// xbind wrote, step 2, and the same after v0.3.98 added a user, step 3; the
// users left out).
func TestV0398RewriteSimulation(t *testing.T) {
	const step2 = `{"agentCatalog":["claude","codex","gemini","opencode","xbin"],
		"agents":{"workspaceAgent":"on","harnesses":["claude","codex","gemini","opencode","xbin"],"models":"any","credentials":"own-first","subagents":"off"},
		"defaultTiles":{"apps/welcome":"read","tiles/apidocs":"read","tiles/organisations":"read"},"tokenLoginDisabled":false}`
	const step3 = `{"agents":{"workspaceAgent":"on","harnesses":["claude","codex","gemini","opencode","xbin"],"models":"any","credentials":"own-first"},
		"defaultTiles":{"apps/welcome":"read","tiles/apidocs":"read","tiles/organisations":"read"},"tokenLoginDisabled":false}`
	var got, want any
	if err := json.Unmarshal(v0398Rewrite(t, []byte(step2), ""), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(step3), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the simulated rewrite isn't v0.3.98's:\n got %v\nwant %v", got, want)
	}
}

func knownHarness(id string) bool { return slices.Contains(agentpolicy.CatalogHarnesses(), id) }

// readKept is data/agents-policy.json as JSON ("" absent).
func readKept(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, KeptAgentsFile))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: %v: %s", KeptAgentsFile, err, b)
	}
	c, _ := json.Marshal(v)
	return string(c)
}

func logTo(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

const allFive = `["claude","codex","gemini","opencode","xbin"]`

// covers D342 D345 — the sub-agents switch and the harness lists' catalog
// are kept in data/agents-policy.json (0600), written only when they
// change; users.json holds neither, and a change of the switch writes
// users.json not at all.
func TestKeptAgentsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(User{ID: "alice", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if got := readKept(t, dir); got != "" {
		t.Fatalf("written with nothing to keep: %s", got)
	}
	if _, err := s.SetSubagents(false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetWorkspaceAgents(agentPatch(t, `{"harnesses":["claude","codex","gemini","opencode"]}`), "", knownHarness); err != nil {
		t.Fatal(err)
	}
	if got := readKept(t, dir); got != `{"agentCatalog":`+allFive+`,"subagents":"off"}` {
		t.Fatalf("kept: %s", got)
	}
	fi, err := os.Stat(filepath.Join(dir, KeptAgentsFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("its mode: %v %v", fi.Mode(), err)
	}
	ub, _ := os.ReadFile(filepath.Join(dir, "users.json"))
	if strings.Contains(string(ub), "subagents") || strings.Contains(string(ub), "agentCatalog") {
		t.Fatalf("users.json holds a kept fact: %s", ub)
	}
	// only when it changes: another write leaves the file as it is
	if _, err := s.Upsert(User{ID: "bob", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if fi2, _ := os.Stat(filepath.Join(dir, KeptAgentsFile)); !os.SameFile(fi, fi2) {
		t.Error("a write that changed neither fact rewrote the file")
	}
	s, _ = Open(dir)
	if ws := s.WorkspaceAgents(); !ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex, gemini, opencode" {
		t.Fatalf("read back: %+v", ws)
	}
	ub, _ = os.ReadFile(filepath.Join(dir, "users.json"))
	if _, err := s.SetSubagents(true); err != nil {
		t.Fatal(err)
	}
	if got := readKept(t, dir); got != `{"agentCatalog":`+allFive+`}` {
		t.Fatalf("switched on: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "users.json")); !bytes.Equal(b, ub) {
		t.Error("a change of the switch rewrote users.json")
	}
	s, _ = Open(dir)
	if s.WorkspaceAgents().Subagents.IsOff() {
		t.Fatal("on didn't hold")
	}
}

// covers D342 D345 — an older xbind's rewrite of users.json (v0.3.98's,
// simulated faithfully: rewriteAsV0398) loses neither fact: an admin's
// "off" stays off, and lists that left xbin Agent out — the workspace's
// bounds, an org's pin and own rules — still leave it out. Without the file
// (the premise) the same users.json reads on and shows xbin Agent again.
func TestKeptAgentsSurviveAnOlderRewrite(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(User{ID: "alice", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertOrg(Org{ID: "acme", Name: "Acme"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetWorkspaceAgents(agentPatch(t, `{"harnesses":["claude","codex","gemini","opencode"]}`), "", knownHarness); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOrgAgentsPin("acme", agentPatch(t, `{"harnesses":["claude","codex"]}`), knownHarness); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOrgAgents("acme", agentPatch(t, `{"harnesses":["codex"]}`), knownHarness); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSubagents(false); err != nil {
		t.Fatal(err)
	}
	check := func(s *Store, when string) {
		t.Helper()
		ws := s.WorkspaceAgents()
		own, pin := s.OrgAgents("acme")
		if !ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex, gemini, opencode" ||
			pin.Harnesses.String() != "claude, codex" || own.Harnesses.String() != "codex" {
			t.Errorf("%s: sub-agents off %v, bounds %q, acme's pin %q, own %q", when, ws.Subagents.IsOff(), ws.Harnesses, pin.Harnesses, own.Harnesses)
		}
		if agentpolicy.Check(s.OrgAgentLayers("acme"), agentpolicy.Ask{Harness: "xbin"}).Allowed ||
			agentpolicy.Check(s.OrgAgentLayers(agentpolicy.WorkspaceID), agentpolicy.Ask{Harness: "xbin"}).Allowed {
			t.Errorf("%s: xbin Agent allowed", when)
		}
	}
	kept := readKept(t, dir)
	rewriteAsV0398(t, dir, "dave")
	ub, _ := os.ReadFile(filepath.Join(dir, "users.json"))
	if strings.Contains(string(ub), "subagents") || strings.Contains(string(ub), "agentCatalog") || !strings.Contains(string(ub), `"dave"`) {
		t.Fatalf("the premise: the older xbind's users.json: %s", ub)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	check(s, "after the older xbind's rewrite")
	if got := readKept(t, dir); got != kept {
		t.Errorf("reading changed the file: %s, was %s", got, kept)
	}
	// and again, after this xbind wrote users.json once more
	if _, err := s.Upsert(User{ID: "erin", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	rewriteAsV0398(t, dir, "frank")
	s, _ = Open(dir)
	check(s, "after a second cycle")

	// the premise: users.json alone (no file) reads sub-agents on and xbin Agent back
	if err := os.Remove(filepath.Join(dir, KeptAgentsFile)); err != nil {
		t.Fatal(err)
	}
	s, _ = Open(dir)
	if s.WorkspaceAgents().Subagents.IsOff() || !strings.Contains(s.WorkspaceAgents().Harnesses.String(), "xbin") {
		t.Fatalf("users.json alone: %+v", s.WorkspaceAgents())
	}
}

// covers D342 D345 — a workspace straight from v0.3.98 or older (no file):
// today's defaults exactly — sub-agents allowed, and stored lists that allow
// anything allow xbin Agent; reading writes nothing.
func TestKeptAgentsStraightFromV0398(t *testing.T) {
	dir := t.TempDir()
	old := `{"users":[{"id":"carol","role":"user"}],
		"agents":{"workspaceAgent":"on","harnesses":["claude","codex","gemini","opencode"],"models":"any","credentials":"own-first"}}`
	if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ws := s.WorkspaceAgents(); ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex, gemini, opencode, xbin" {
		t.Fatalf("the defaults: %+v", ws)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "users.json")); string(b) != old || readKept(t, dir) != "" {
		t.Fatal("reading wrote")
	}
	if _, err := s.Upsert(User{ID: "dave", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if got := readKept(t, dir); got != `{"agentCatalog":`+allFive+`}` {
		t.Fatalf("the first write: %s", got)
	}
}

// covers D342 D345 — a users.json this batch's xbind wrote before the file
// existed (both facts in it): read once and carried over into the file at
// load, so an older xbind's rewrite after it loses neither; users.json's
// own copy goes at its next write, and an admin's "on" then holds.
func TestKeptAgentsCarriedOverFromUsersJSON(t *testing.T) {
	dir := t.TempDir()
	earlier := `{"users":[{"id":"carol","role":"user"}],"agentCatalog":` + allFive + `,
		"agents":{"workspaceAgent":"on","harnesses":["claude","codex","gemini","opencode"],"models":"any","credentials":"own-first","subagents":"off"}}`
	if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(earlier), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ws := s.WorkspaceAgents(); !ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex, gemini, opencode" {
		t.Fatalf("read: %+v", ws)
	}
	if got := readKept(t, dir); got != `{"agentCatalog":`+allFive+`,"subagents":"off"}` {
		t.Fatalf("not carried over: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "users.json")); string(b) != earlier {
		t.Fatal("the load rewrote users.json")
	}
	rewriteAsV0398(t, dir, "dave")
	s, _ = Open(dir)
	if ws := s.WorkspaceAgents(); !ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex, gemini, opencode" {
		t.Fatalf("after the older xbind's rewrite: %+v", ws)
	}

	// the earlier copy once more, then an admin switches sub-agents on: users.json's copy goes
	if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(earlier), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ = Open(dir)
	if _, err := s.SetSubagents(true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "users.json")); strings.Contains(string(b), "subagents") || strings.Contains(string(b), "agentCatalog") {
		t.Fatalf("users.json kept its copy: %s", b)
	}
	s, _ = Open(dir)
	if s.WorkspaceAgents().Subagents.IsOff() {
		t.Fatal("the admin's on didn't hold")
	}
}

// covers D342 D345 — the file unreadable: sub-agents off for the workspace
// and no coding agent added to any stored list, one log line; other writes
// leave the file alone; an admin's own change of the policy writes it anew.
func TestKeptAgentsUnreadableFailsClosed(t *testing.T) {
	const old = `{"users":[{"id":"carol","role":"user"}],
		"agents":{"workspaceAgent":"on","harnesses":["claude","codex"],"models":"any","credentials":"own-first"}}`
	for name, c := range map[string]struct {
		content string
		dir     bool
		mode    os.FileMode
	}{
		"not JSON":               {content: `{"subagents":`},
		"not an object":          {content: `["off"]`},
		"null":                   {content: `null`},
		"a switch it can't read": {content: `{"subagents":"maybe"}`},
		"a catalog not a list":   {content: `{"agentCatalog":"xbin"}`},
		"an empty id":            {content: `{"agentCatalog":["claude",""]}`},
		"too large":              {content: `{"x":"` + strings.Repeat("a", keptAgentsMax) + `"}`},
		"a directory":            {dir: true},
		"no read permission":     {content: `{}`, mode: 0o200},
	} {
		t.Run(name, func(t *testing.T) {
			if c.mode != 0 && os.Geteuid() == 0 {
				t.Skip("root reads a file of any mode")
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
			kp := filepath.Join(dir, KeptAgentsFile)
			if c.dir {
				if err := os.Mkdir(kp, 0o700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(kp, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if c.mode != 0 {
				if err := os.Chmod(kp, c.mode); err != nil {
					t.Fatal(err)
				}
			}
			logs := logTo(t)
			s, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if ws := s.WorkspaceAgents(); !ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex" {
				t.Fatalf("not closed: %+v", ws)
			}
			if n := strings.Count(logs.String(), KeptAgentsFile+" can't be read"); n != 1 {
				t.Fatalf("%d log lines:\n%s", n, logs)
			}
			// another write leaves the file alone (read again at the next start)
			if _, err := s.Upsert(User{ID: "dave", Role: RoleUser}, "password1"); err != nil {
				t.Fatal(err)
			}
			if c.dir {
				if fi, err := os.Stat(kp); err != nil || !fi.IsDir() {
					t.Fatalf("a write replaced it: %v", err)
				}
				return // (an admin's write can't replace a directory: it fails, and says so)
			}
			if c.mode != 0 {
				_ = os.Chmod(kp, 0o600)
			}
			if b, _ := os.ReadFile(kp); string(b) != c.content {
				t.Fatalf("a write replaced it: %.80s", b)
			}
			if c.mode != 0 {
				_ = os.Chmod(kp, c.mode)
			}
			// an admin's own change: both facts as they are now — xbin Agent stays out of the list
			if _, err := s.SetSubagents(true); err != nil {
				t.Fatal(err)
			}
			s, _ = Open(dir)
			if ws := s.WorkspaceAgents(); ws.Subagents.IsOff() || ws.Harnesses.String() != "claude, codex" {
				t.Fatalf("after the admin's change: %+v", ws)
			}
		})
	}
}

// The catalog recorded keeps every coding agent the file named (a newer
// xbind's) and the four every xbind had; keys it doesn't know are kept.
func TestKeptAgentsCatalogNeverShrinks(t *testing.T) {
	dir := t.TempDir()
	old := `{"users":[{"id":"carol","role":"user"}],
		"agents":{"workspaceAgent":"on","harnesses":["claude"],"models":"any","credentials":"own-first"}}`
	if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	// a hand's or a newer xbind's: a catalog without the four, an agent this xbind doesn't know, a key of its own
	if err := os.WriteFile(filepath.Join(dir, KeptAgentsFile), []byte(`{"agentCatalog":["newagent","xbin"],"later":{"a":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.WorkspaceAgents().Harnesses.String(); got != "claude" {
		t.Fatalf("a catalog without the four widened the list: %q", got)
	}
	if _, err := s.SetSubagents(false); err != nil {
		t.Fatal(err)
	}
	if got := readKept(t, dir); got != `{"agentCatalog":["claude","codex","gemini","newagent","opencode","xbin"],"later":{"a":1},"subagents":"off"}` {
		t.Fatalf("written: %s", got)
	}
}

// The store's writers and readers at once (the users routes run
// concurrently): what the file holds at the end is what the store holds,
// and read back it is the same.
func TestKeptAgentsConcurrent(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	two := agentPatch(t, `{"harnesses":["claude","codex"]}`)
	done := make(chan struct{})
	for g := range 4 {
		go func() {
			defer func() { done <- struct{}{} }()
			for i := range 25 {
				switch (g + i) % 4 {
				case 0:
					_, _ = s.SetSubagents(i%2 == 0)
				case 1:
					_, _ = s.Upsert(User{ID: "u" + string(rune('a'+g)), Role: RoleUser}, "password1")
				case 2:
					_, _ = s.SetWorkspaceAgents(two, "", knownHarness)
				default:
					_ = s.WorkspaceAgents().Subagents.IsOff()
				}
			}
		}()
	}
	for range 4 {
		<-done
	}
	off := s.WorkspaceAgents().Subagents.IsOff()
	want := `{"agentCatalog":` + allFive + `}`
	if off {
		want = `{"agentCatalog":` + allFive + `,"subagents":"off"}`
	}
	if got := readKept(t, dir); got != want {
		t.Fatalf("the file %s, the store's sub-agents off %v", got, off)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s2.WorkspaceAgents().Subagents.IsOff() != off || s2.WorkspaceAgents().Harnesses.String() != "claude, codex" {
		t.Fatalf("read back: %+v", s2.WorkspaceAgents())
	}
}
