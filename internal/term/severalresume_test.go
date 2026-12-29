package term

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A past session on several tiles is resumed only by who may read it: its
// person, while they may open a session on each of its tiles that is still
// there — asked of the tiles it had, whichever the start names. A tile that
// is gone may be left out, and so may one that is still theirs.
func TestSeveralResumeAsksTheTilesItHad(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b")
	m := r.m
	all := []string{"apps/x", "apps/a", "apps/b"}
	ana := terminalOn("ana", all...)
	past := r.open(t, ana, AgentOpen{Tiles: all})
	r.turn(t, past.ID, "hello")
	r.end(t, past.ID)

	less := terminalOn("ana", "apps/x", "apps/a") // apps/b was taken from her
	meta, err := m.HistoryMeta(HistoryOf(less), past.ID)
	if err != nil || m.HistoryMay(meta, less.CanTerminalTile) {
		t.Fatalf("she may still read it: %v", err)
	}
	for _, tiles := range [][]string{nil, {}, {"apps/x"}, {"apps/x", "apps/a"}, all} {
		info, code, err := m.OpenAgentWith(less, AgentOpen{Cwd: "apps/x", Resume: past.ID, Tiles: tiles})
		var named *TileRefusal
		if code != 403 || !errors.As(err, &named) || named.Tile != "apps/b" {
			t.Errorf("resumed on %v without apps/b: %d %v", tiles, code, err)
		}
		if err == nil {
			r.end(t, info.ID)
		}
	}
	admin := adminPerson("ana") // (an admin has every tile, as everywhere)
	if err := m.mayResume(admin, meta, nil); err != nil {
		t.Errorf("an admin's own past session: %v", err)
	}

	// hers again: she may leave out one she has…
	back := r.open(t, ana, AgentOpen{Cwd: "apps/x", Resume: past.ID, Tiles: []string{"apps/x", "apps/a"}})
	if !reflect.DeepEqual(back.Tiles, []string{"apps/x", "apps/a"}) {
		t.Errorf("without one that is hers: on %v", back.Tiles)
	}
	r.turn(t, back.ID, "more")
	r.end(t, back.ID)
	// …and one that is gone, whatever level she had there
	r.unregister("apps/a")
	last := r.open(t, terminalOn("ana", "apps/x"), AgentOpen{Cwd: "apps/x", Resume: back.ID, Tiles: []string{"apps/x"}})
	if last.Tiles != nil {
		t.Errorf("without one that is gone: on %v", last.Tiles)
	}
	r.end(t, last.ID)

	// a session on one tile is asked what it always was
	if err := m.mayResume(terminalOn("ana"), HistoryMeta{Cwd: "apps/x"}, nil); err != nil {
		t.Errorf("one tile: %v", err)
	}
	if _, code, err := m.OpenAgentWith(terminalOn("ana", "apps/x"), AgentOpen{Cwd: "apps/x", Resume: "nope", Tiles: []string{"apps/x"}}); code != 404 || !strings.Contains(err.Error(), "no such past session") {
		t.Errorf("an unknown one: %d %v", code, err)
	}
}
