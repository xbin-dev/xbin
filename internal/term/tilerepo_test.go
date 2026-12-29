package term

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sesslimits"
)

// Each tile of a session is asked to be a repository before the session has
// anything: with it, its changes are read from the first prompt on. No other
// tile is, and none for a session that is refused.
func TestSessionTilesAreRepositories(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/b", "apps/c", "apps/other")
	lim := newFakeLimits()
	r.m.SessionLimits = lim
	var asked []string
	r.m.TileRepo = func(tile string) {
		if r.toks.alive() != 0 {
			t.Errorf("%s: asked with the session's tokens made", tile)
		}
		asked = append(asked, tile)
		_ = os.MkdirAll(filepath.Join(r.root, tile, ".git"), 0o755)
	}
	if err := os.MkdirAll(filepath.Join(r.root, "apps/x/src"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := auth.Principal{Owner: true}
	for _, c := range []struct {
		open AgentOpen
		want []string
	}{
		{AgentOpen{Cwd: "apps/x"}, []string{"apps/x"}},
		{AgentOpen{Cwd: "apps/x/src"}, []string{"apps/x"}},
		{AgentOpen{Tiles: []string{"apps/b", "apps/x", "apps/c"}}, []string{"apps/b", "apps/c", "apps/x"}},
	} {
		asked = nil
		info := r.open(t, root, c.open)
		if !slices.Equal(asked, c.want) {
			t.Errorf("a session on %+v asked for %q, want %q", c.open, asked, c.want)
		}
		if sn := r.session(info.ID).agent.snap; c.open.Cwd != "apps/x/src" && (sn == nil || len(sn.each()) != len(c.want)) {
			t.Errorf("a session on %+v doesn't read the changes of its tiles", c.open)
		}
		r.end(t, info.ID)
	}

	asked = nil
	lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"alice": own(1, 1)} })
	stub(r.m, "held", "alice", "apps/x", time.Unix(1000, 0))
	t.Cleanup(func() { r.m.remove("held") })
	if _, _, _, _, _, err := r.m.prepare(&openOpts{cwd: "apps/x", tile: "apps/x", homeKey: "alice", userID: "alice"}); err == nil || len(asked) != 0 {
		t.Errorf("a refused session: %v, asked for %q", err, asked)
	}
	if _, _, _, _, revoke, err := r.m.prepare(&openOpts{cwd: "apps/x", tile: "apps/x", homeKey: "bob", userID: "bob", traceRead: true}); err != nil || len(asked) != 0 {
		t.Errorf("a past session's reader: %v, asked for %q", err, asked)
	} else {
		revoke()
	}
}
