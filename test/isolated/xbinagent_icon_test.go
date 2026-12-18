//go:build linux && integration

package isolated

// xbinagent_icon_test.go — D369 on a real xbind with the scripted model:
// what xbind tells a tile agent at the start of a session about its tile's
// icon reaches the model in the prompt it is sent. On a tile without an
// icon the session is told (the door's line: the fallback's letter, and the
// rule — a sub-agent of its own draws it); once the tile has one, a new
// session is told nothing. hack/fakeopenai's "icon check" answers with
// what the system prompt said.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

func TestXbinAgentIsToldOfAMissingIcon(t *testing.T) {
	r := newXARig(t, "apps/plain", "pw-alice-x7i1", map[string]string{
		"xbin.json": `{"title": "Plain notes"}`, "index.html": `<!doctype html><title>plain</title>`,
	})
	id := r.open(t, nil)
	said, evs := r.turn(t, id, "icon check", 2*time.Minute)
	if said != "Told: no icon: the shell shows a grey plate with the letter P, which reads as not finished." {
		t.Fatalf("on a tile without an icon the model was told: %q %s", said, dump(evs))
	}

	// the tile gets an icon of its own: the listing shows it, and a new
	// session is told nothing
	svg, err := os.ReadFile(filepath.Join("..", "..", "examples", "calendar", "icon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	r.d.WriteTile(t, r.tile, map[string]string{"icon.svg": string(svg)})
	xbindtest.Eventually(t, time.Minute, "the tile's own icon listed", func() (bool, string) {
		var rows []struct {
			Path    string `json:"path"`
			IconOwn bool   `json:"iconOwn"`
		}
		r.d.Must(t, "GET", "/api/xbin/components", nil, 200, r.alice).Decode(t, &rows)
		for _, row := range rows {
			if row.Path == r.tile {
				return row.IconOwn, "not yet"
			}
		}
		return false, "no row"
	})
	id2 := r.open(t, nil)
	if said, evs := r.turn(t, id2, "icon check", 2*time.Minute); said != "Told nothing of the icon." || id2 == id {
		t.Fatalf("on a tile with an icon the model was told: %q %s", said, dump(evs))
	}
}
