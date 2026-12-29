package tiletools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// sevFake is xbind's API for several tiles: it answers each request about
// the tile it names, and keeps which token asked about which tile.
type sevFake struct {
	told  []string
	mu    sync.Mutex
	asked []string // "<method> <route> <tile> as <token's tile>"
	fail  map[string]string
	slow  chan struct{} // apps/x's build waits for it
	ended chan func()   // non-nil: each build's `forget`, once it has ended
}

func (f *sevFake) serve(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	q := r.URL.Query()
	tile := q.Get("tile") + q.Get("component")
	if r.Method == "POST" && tile == "" {
		var b struct{ Tile string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		tile = b.Tile
	}
	route := strings.TrimPrefix(r.URL.Path, "/api/xbin/")
	f.mu.Lock()
	f.asked = append(f.asked, fmt.Sprintf("%s %s %s as %s", r.Method, route, tile, p.Component))
	fail := f.fail[tile]
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if p.Component != tile {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":"not that tile's token"}`)
		return
	}
	switch route {
	case "deployments":
		io.WriteString(w, strings.ReplaceAll(fakeState, "apps/x", tile))
	case "tile-status":
		state := `"state":"healthy","gen":4`
		if fail != "" {
			state = `"state":"failed","gen":3,"error":"` + fail + `"`
		}
		fmt.Fprintf(w, `{"component":%q,"backend":{%s}}`, tile, state)
	case "tile-build":
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(turnhold.Status{Enabled: true, Held: true, Changed: len(tile) - len("apps/x"), Sessions: 1})
			return
		}
		if tile == "apps/x" && f.slow != nil {
			<-f.slow
		}
		fmt.Fprintf(w, `{"tile":%q,"ok":true,"backend":true,"gen":5}`, tile)
	case "logs":
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "--- gen 2 start 2026-12-16T09:00:00Z ---\nlistening at "+tile+"\n")
	case "deployments/restart", "deployments/deploy":
		io.WriteString(w, `{"unchanged":true}`)
	default:
		http.NotFound(w, r)
	}
}

func (f *sevFake) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.asked
	f.asked = nil
	slices.Sort(out)
	return slices.Compact(out)
}

func sevRig(t *testing.T, f *sevFake, build func(context.Context, agenttools.Session) ([]TileBuilt, error)) (*agenttools.Registry, agenttools.Session) {
	t.Helper()
	r := agenttools.New("test")
	r.MustRegister(agenttools.Docs(func() fs.FS { return fstest.MapFS{"index.md": {Data: []byte("# Docs\n")}} }))
	Register(r, Deps{Serve: f.serve, BuildSeveral: build, Builds: func(session string) (func(func(), ...runner.BuildResult), func(...runner.BuildResult)) {
		say := func(what string, built []runner.BuildResult) {
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, b := range built {
				f.told = append(f.told, fmt.Sprintf("%s %s %s %v", session, what, b.Tile, b.OK))
			}
		}
		say("builds", make([]runner.BuildResult, 1))
		return func(forget func(), built ...runner.BuildResult) {
				say("ended", built)
				if f.ended != nil {
					f.ended <- forget
				}
			}, func(built ...runner.BuildResult) {
				say("told", built)
			}
	}})
	as := func(tile string) (auth.Principal, bool) {
		return auth.Principal{Component: tile, Via: "terminal"}, true
	}
	s := agenttools.Session{ID: "s1", Tile: "apps/x", Tiles: []string{"apps/x", "apps/yy", "apps/zzz"}, Person: "ana", API: true,
		Principal: func() (auth.Principal, bool) { return as("apps/x") }, PrincipalOn: as}
	return r, s
}

func listed(t *testing.T, r *agenttools.Registry, s agenttools.Session) (map[string]map[string]any, string) {
	t.Helper()
	raw, rerr := r.Serve(context.Background(), s, "tools/list", nil)
	if rerr != nil {
		t.Fatal(rerr)
	}
	var l struct{ Tools []map[string]any }
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, x := range l.Tools {
		out[x["name"].(string)] = x
	}
	return out, string(raw)
}

// `tile` is offered to a session on several tiles, and to no other: what a
// session on one tile reads doesn't know of it, and a call with it is
// refused as any unknown argument.
func TestTileIsOfferedWithSeveral(t *testing.T) {
	f := &sevFake{}
	r, s := sevRig(t, f, nil)
	many, _ := listed(t, r, s)
	one := s
	one.Tiles, one.PrincipalOn = nil, nil
	alone, raw := listed(t, r, one)
	if strings.Contains(raw, "session's tiles") || strings.Contains(r.Instructions(one), "session's tiles") {
		t.Error("a session on one tile reads of several")
	}
	for _, n := range []string{"tile_status", "tile_build", "tile_logs", "tile_deploy", "tile_deployment"} {
		has := func(x map[string]any) bool {
			_, ok := x["inputSchema"].(map[string]any)["properties"].(map[string]any)["tile"]
			return ok
		}
		if !has(many[n]) || has(alone[n]) {
			t.Errorf("%s: tile offered with several %v, with one %v", n, has(many[n]), has(alone[n]))
		}
		text, isErr, _ := callTool(t, context.Background(), r, one, n, `{"tile":"apps/x"}`)
		if !isErr || !strings.Contains(text, "unknown field") {
			t.Errorf("%s of a session on one tile took tile: %q", n, text)
		}
	}
	if many["docs"]["description"] != alone["docs"]["description"] {
		t.Error("a tool that has no tile reads differently")
	}
	if ins := r.Instructions(s); !strings.Contains(ins, "(on 3 tiles)") || !strings.Contains(ins, "they go live together when your turn ends") {
		t.Errorf("the instructions: %s", ins)
	}
}

// Each tool with `tile` asks about that tile with that tile's own token;
// one that isn't the session's is refused before anything is asked.
func TestToolsOnATile(t *testing.T) {
	f := &sevFake{}
	r, s := sevRig(t, f, nil)
	for _, c := range []struct{ tool, args, want string }{
		{"tile_status", `{"tile":"apps/yy"}`, "apps/yy, main (the primary): backend healthy, gen 4"},
		{"tile_logs", `{"tile":"/apps/yy/"}`, "listening at apps/yy"},
		{"tile_logs", `{"tile":"apps/yy","deployment":"dev"}`, "listening at apps/yy"},
		{"tile_build", `{"tile":"apps/yy"}`, "Built and reloaded apps/yy: generation 5"},
		{"tile_deploy", `{"tile":"apps/yy","to":"dev","action":"restart"}`, "dev was not restarted"},
		{"tile_deployment", `{"tile":"apps/yy","action":"log"}`, ""},
	} {
		text, _, facts := callTool(t, context.Background(), r, s, c.tool, c.args)
		if !strings.Contains(text, c.want) || !strings.HasSuffix(text, "\n(This is about apps/yy: the calls named here take tile=apps/yy too.)") {
			t.Errorf("%s %s: %q", c.tool, c.args, text)
		}
		if facts != nil && !strings.HasSuffix(fmt.Sprint(facts["text"]), "take tile=apps/yy too.)") {
			t.Errorf("%s: its structured text %q", c.tool, facts["text"])
		}
		asked := f.take()
		if len(asked) == 0 {
			t.Errorf("%s asked nothing", c.tool)
		}
		for _, a := range asked {
			if !strings.HasSuffix(a, " apps/yy as apps/yy") {
				t.Errorf("%s asked %q", c.tool, a)
			}
		}
		// without it, the first tile, as ever
		if c.tool != "tile_status" && c.tool != "tile_build" {
			text, _, _ := callTool(t, context.Background(), r, s, c.tool, strings.NewReplacer(`"tile":"apps/yy",`, "", `"tile":"/apps/yy/"`, "").Replace(c.args))
			if strings.Contains(text, "This is about") {
				t.Errorf("%s of the first tile: %q", c.tool, text)
			}
			for _, a := range f.take() {
				if !strings.HasSuffix(a, " apps/x as apps/x") {
					t.Errorf("%s without tile asked %q", c.tool, a)
				}
			}
		}
		text, isErr, _ := callTool(t, context.Background(), r, s, c.tool, strings.Replace(strings.Replace(c.args, "/apps/yy/", "apps/yy", 1), "apps/yy", "apps/other", 1))
		if asked := f.take(); !isErr || !strings.Contains(text, "apps/other isn't one of this session's tiles, which are: apps/x, apps/yy, apps/zzz") || len(asked) != 0 {
			t.Errorf("%s on another's tile: %v %q, asked %q", c.tool, isErr, text, asked)
		}
	}
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_logs", `{"tile":7}`); !isErr || !strings.Contains(text, "tile is the path") {
		t.Errorf("a tile that is no path: %q", text)
	}
}

// The first tile's token, for another tile, is what no tool ever sends: a
// session without a principal for that tile is refused.
func TestToolsOnATileWithoutItsToken(t *testing.T) {
	f := &sevFake{}
	r, s := sevRig(t, f, nil)
	s.PrincipalOn = func(tile string) (auth.Principal, bool) { return auth.Principal{}, false }
	for _, n := range []string{"tile_status", "tile_logs", "tile_build"} {
		if text, isErr, _ := callTool(t, context.Background(), r, s, n, `{"tile":"apps/yy"}`); !isErr || !strings.Contains(text, "can no longer act on xbind") {
			t.Errorf("%s: %q", n, text)
		}
	}
	s.PrincipalOn = nil
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_logs", `{"tile":"apps/yy"}`); !isErr {
		t.Errorf("without PrincipalOn: %q", text)
	}
	if asked := f.take(); len(asked) != 0 {
		t.Errorf("asked %q", asked)
	}
}

func TestStatusHasALineForEach(t *testing.T) {
	f := &sevFake{fail: map[string]string{"apps/zzz": "main.go:3: oops"}}
	r, s := sevRig(t, f, nil)
	text, isErr, facts := callTool(t, context.Background(), r, s, "tile_status", `{}`)
	for _, want := range []string{"This session's 3 tiles:\n", "\n  apps/x    healthy g4  saves reach dev\n", "\n  apps/yy   healthy g4  1 file(s) wait; saves reach dev\n",
		"\n  apps/zzz  failed g3   2 file(s) wait", "What failed:\n  apps/zzz: main.go:3: oops\n", "goes live together when your turn ends"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if isErr || len(facts["tiles"].([]any)) != 3 {
		t.Errorf("%v %v", isErr, facts)
	}
	for _, a := range f.take() {
		fs := strings.Fields(a)
		if fs[2] != fs[4] {
			t.Errorf("asked %q", a)
		}
	}
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_status", `{"deployment":"dev"}`); !isErr || !strings.Contains(text, "give tile too") {
		t.Errorf("a deployment without a tile: %q", text)
	}
}

func TestBuildSeveralAnswers(t *testing.T) {
	f := &sevFake{}
	asked := 0
	r, s := sevRig(t, f, func(_ context.Context, s agenttools.Session) ([]TileBuilt, error) {
		asked++
		return []TileBuilt{
			{Tile: "apps/x", BuildResult: runner.BuildResult{OK: true, Backend: true, Gen: 5, DurationMs: 3000}, Sessions: 2},
			{Tile: "apps/yy", BuildResult: runner.BuildResult{Backend: true, Phase: runner.PhaseBuild, Error: "main.go:3:1: syntax error", Gen: 2}, ChangedSince: 1},
			{Tile: "apps/zzz", Refused: "live reload of apps/zzz is paused: saves reach nothing"},
			{Tile: "apps/page", BuildResult: runner.BuildResult{OK: true}},
			{Tile: "apps/native", BuildResult: runner.BuildResult{OK: true, Backend: true}},
			{Tile: "apps/same", Unchanged: true},
		}, nil
	})
	text, isErr, facts := callTool(t, context.Background(), r, s, "tile_build", `{}`)
	for _, want := range []string{"Built and reloaded together (3s):\n  apps/x: generation 5 serves now\n  apps/page: no backend; its pages reloaded\n  apps/native: its pages reloaded\n",
		"apps/yy: the build failed (phase build); generation 2 keeps serving.\nmain.go:3:1: syntax error\n", "apps/zzz: not built. live reload of apps/zzz is paused", "Instead: tile_deploy",
		"Nothing saved since their last build: apps/same.\n", "2 agent sessions work on apps/x", "1 file(s) were saved in apps/yy since", "Fix what failed and call tile_build again"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if !isErr || asked != 1 || len(f.take()) != 0 || len(facts["tiles"].([]any)) != 6 {
		t.Errorf("isError %v, built %d times: %v", isErr, asked, facts)
	}
	if b, _ := json.Marshal(facts["tiles"].([]any)[1]); !strings.Contains(string(b), `"tile":"apps/yy"`) || !strings.Contains(string(b), `"phase":"build"`) {
		t.Errorf("a tile's facts: %s", b)
	}
}

// xbind hears that the session builds, how that went, also when no call is
// there for it, and when one has been answered. Once somebody else tells the
// session, that answer is no call's any more: the next one builds. A session
// on one tile has no such news.
func TestToldOfItsBuilds(t *testing.T) {
	started, release, builds := make(chan struct{}, 1), make(chan struct{}, 1), 0
	f := &sevFake{ended: make(chan func(), 1)}
	r, s := sevRig(t, f, func(ctx context.Context, _ agenttools.Session) ([]TileBuilt, error) {
		builds++
		started <- struct{}{}
		<-release
		return []TileBuilt{{Tile: "apps/x", BuildResult: runner.BuildResult{OK: true}}, {Tile: "apps/yy"}, {Tile: "apps/zzz", Refused: "paused"}, {Tile: "apps/same", Unchanged: true}}, nil
	})
	is := func(when string, want ...string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		slices.Sort(f.told) // whether a call has the answer or xbind hears of it first is open
		if !slices.Equal(f.told, want) {
			t.Errorf("%s: %q, want %q", when, f.told, want)
		}
		f.told = nil
	}
	unanswered := func() (forget func()) {
		t.Helper()
		callTool(t, context.Background(), r, s, "tile_build", `{"wait_seconds":0}`) // its turn may end now
		<-started
		is("it still builds", "s1 builds  false")
		release <- struct{}{}
		forget = <-f.ended
		is("it has ended, and nobody is there", "s1 ended apps/x true", "s1 ended apps/yy false")
		return forget
	}
	unanswered()
	callTool(t, context.Background(), r, s, "tile_build", `{}`)
	is("the same call has the answer", "s1 told apps/x true", "s1 told apps/yy false")
	unanswered()()
	release <- struct{}{}
	if text, _, _ := callTool(t, context.Background(), r, s, "tile_build", `{}`); strings.Contains(text, "Joined") || builds != 3 {
		t.Errorf("after somebody else told it, the same call says %q (%d builds)", text, builds)
	}
	<-started
	<-f.ended
	is("a build of its own", "s1 builds  false", "s1 ended apps/x true", "s1 ended apps/yy false", "s1 told apps/x true", "s1 told apps/yy false")
	callTool(t, context.Background(), r, s, "tile_build", `{"tile":"apps/yy"}`)
	<-f.ended
	is("one of them", "s1 builds  false", "s1 ended apps/yy true", "s1 told apps/yy true")
	s.Tiles = nil
	callTool(t, context.Background(), r, s, "tile_build", `{}`)
	is("a session on one tile")
}

// One tile's build under way isn't what a call for all, or for another tile,
// joins; the same call is.
func TestBuildFlightsNameTheirTiles(t *testing.T) {
	release := make(chan struct{})
	f := &sevFake{slow: release}
	r, s := sevRig(t, f, func(context.Context, agenttools.Session) ([]TileBuilt, error) {
		<-release
		return []TileBuilt{{Tile: "apps/x", Unchanged: true}}, nil
	})
	if text, _, _ := callTool(t, context.Background(), r, s, "tile_build", `{"wait_seconds":0}`); !strings.Contains(text, "A build of this session's 3 tiles is still building") {
		t.Fatalf("%q", text)
	}
	if text, _, _ := callTool(t, context.Background(), r, s, "tile_build", `{"tile":"apps/x","wait_seconds":0}`); !strings.Contains(text, "A build of apps/x is still building") || !strings.Contains(text, "Call tile_build tile=apps/x again") {
		t.Fatalf("%q", text)
	}
	if text, _, _ := callTool(t, context.Background(), r, s, "tile_build", `{"tile":"apps/yy"}`); strings.Contains(text, "Joined") || !strings.Contains(text, "reloaded apps/yy") {
		t.Fatalf("%q", text)
	}
	other := s
	other.Tiles = []string{"apps/x", "apps/yy"} // the same session, opened again with other tiles
	if text, _, _ := callTool(t, context.Background(), r, other, "tile_build", `{"wait_seconds":0}`); strings.Contains(text, "Joined") {
		t.Fatalf("another set: %q", text)
	}
	close(release)
	if text, _, _ := callTool(t, context.Background(), r, s, "tile_build", `{}`); !strings.Contains(text, "Joined a build of this session's 3 tiles") {
		t.Fatalf("%q", text)
	}
}

func TestBuildSeveralRefusals(t *testing.T) {
	f := &sevFake{}
	r, s := sevRig(t, f, func(context.Context, agenttools.Session) ([]TileBuilt, error) { return nil, errors.New("deadline") })
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_build", `{}`); !isErr || !strings.Contains(text, "it goes on") {
		t.Errorf("%q", text)
	}
	s.Principal = func() (auth.Principal, bool) { return auth.Principal{}, false }
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_build", `{}`); !isErr || !strings.Contains(text, "can no longer act on xbind") {
		t.Errorf("a session whose person is gone: %q", text)
	}
}
