package boot

import (
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/server"
)

// covers D441 — turnsettle.go on a real daemon: from the moment a turn is
// over until what it saved is built and started, its session settles and its
// tiles say that they are built; then each says how it stands, and the
// session's agent is told once more that it changed.
func TestWhatATurnSavedSettles(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)
	var mu sync.Mutex
	heard := map[string][]string{} // by session: how its tiles stood as its agent was told
	watch := map[string][]string{}
	x.st.settling.starter = func(string) (string, string) { return "xbin/wsagent", "owner" }
	x.st.settling.told = func(_, _, _, id string) {
		mu.Lock()
		defer mu.Unlock()
		for _, tile := range watch[id] {
			heard[id] = append(heard[id], x.st.tileSaved(tile).State)
		}
	}
	follow := func(id string, tiles ...string) { mu.Lock(); watch[id] = tiles; mu.Unlock() }
	told := func(id string) string { mu.Lock(); defer mu.Unlock(); return strings.Join(heard[id], " ") }

	t.Run("one tile", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/st-one"
		x.pyTile(t, tile, "v0")
		g := x.gate(t)
		id := x.open(t, tile, "yolo")
		follow(id, tile)
		x.prompt(t, id, "fakeacp-steps: "+printed(startsAt(g.path, pyServer), "backend/server.py"))
		x.turnEnds(t, id, 1)
		x.waitFor(t, "its new version to start", func() bool { return x.st.Run.PrimaryState(tile) == "starting" })
		if s := x.st.tileSaved(tile); s.State != server.SavedBuilding || !x.st.settling.of(id) || told(id) != "" {
			t.Fatalf("while it starts: %+v, settles %v, told %q", s, x.st.settling.of(id), told(id))
		}
		g.open(t)
		x.waitFor(t, "its agent to be told", func() bool { return told(id) != "" })
		if told(id) != server.SavedLive || x.st.settling.of(id) {
			t.Fatalf("told %q, settles %v", told(id), x.st.settling.of(id))
		}
	})

	t.Run("several, one that doesn't start", func(t *testing.T) {
		t.Parallel()
		const a, b, c = "apps/st-a", "apps/st-b", "apps/st-c"
		x.pyTile(t, a, "v0")
		x.pyTile(t, b, "v0")
		x.staticTile(t, c, "v0")
		g := x.gate(t)
		id := x.openSeveral(t, a, b, c)
		follow(id, a, b, c)
		x.prompt(t, id, "fakeacp-steps: "+printed("raise SystemExit('no table')", "$XBIN_WORKSPACE/"+b+"/backend/server.py")+"; "+
			printed(startsAt(g.path, pyServer), "$XBIN_WORKSPACE/"+a+"/backend/server.py")+`; printf v1 > "$XBIN_WORKSPACE/`+c+`/index.html"`)
		x.turnEnds(t, id, 1)
		x.waitFor(t, "a to start", func() bool { return x.st.Run.PrimaryState(a) == "starting" })
		if s := x.st.tileSaved(a); s.State != server.SavedBuilding || !x.st.settling.of(id) {
			t.Fatalf("while a starts: %+v, settles %v", s, x.st.settling.of(id))
		}
		g.open(t)
		x.waitFor(t, "b's failure to stand", func() bool { return x.st.tileSaved(b).State == server.SavedFailed })
		// xbind tells the tile agent of it, which goes on by itself: its agent hears of it once that is over
		x.turnEnds(t, id, 2)
		x.waitFor(t, "its agent to be told", func() bool { return told(id) != "" })
		if told(id) != "live failed live" {
			t.Errorf("told while they stood %q", told(id))
		}
		if s := x.st.tileSaved(b); !strings.Contains(s.Why, "exited before it listened") || !s.Serves {
			t.Errorf("b: %+v", s)
		}
	})

	t.Run("saved while another session works on it, and while it is paused", func(t *testing.T) {
		t.Parallel()
		const tile, p = "apps/st-held", "apps/st-paused"
		x.pyTile(t, tile, "v0")
		x.staticTile(t, p, "v0")
		x.hold("other", true, true, tile)
		x.write(t, tile, "marker.txt", "v1")
		x.waitHold(t, tile, 1)
		if s := x.st.tileSaved(tile); s.State != server.SavedHeld {
			t.Errorf("held: %+v", s)
		}
		x.hold("other", true, false, tile)
		x.waitFor(t, "it to go live", func() bool { return x.st.tileSaved(tile).State == server.SavedLive })
		if code, body := x.post(t, "/api/xbin/deployments/live-reload/pause", map[string]any{"tile": p}); code != 200 {
			t.Fatalf("pause: %d %s", code, body)
		}
		if s := x.st.tileSaved(p); s.State != server.SavedPaused {
			t.Errorf("paused: %+v", s)
		}
	})
}

// printed is the step that writes src into file.
func printed(src, file string) string {
	return `printf "` + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(src, `"`, `\"`), "%", "%%"), "\n", `\n`) + `" > "` + file + `"`
}
