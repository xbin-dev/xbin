package term

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
)

// lastNotice is the last notice in events ("" none).
func lastNotice(evs []agent.Event) string {
	for _, e := range slices.Backward(evs) {
		if e.Type == EvNotice {
			var d noticeData
			_ = json.Unmarshal(e.Data, &d)
			return d.Text
		}
	}
	return ""
}

// A session on several tiles that is ended for the sake of one of them says
// so before it ends: which one, why, and whether its conversation goes on.
// What it says holds: where it says a resume goes on without the tile, one
// does. A session on one tile, and one whose stop has no reason, says
// nothing, as ever.
func TestSeveralSaysWhyItEnds(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a", "apps/b")
	all := []string{"apps/x", "apps/a", "apps/b"}
	hist := func(id string) string {
		t.Helper()
		_, evs, err := m.ReadHistory(HistoryOf(ana), id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return lastNotice(evs)
	}
	run := func(name string, tiles []string, end func() error) (id, said string) {
		t.Helper()
		info := r.open(t, ana, AgentOpen{Tiles: tiles})
		r.turn(t, info.ID, "hello")
		if err := end(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		waitGone(t, m, info.ID)
		return info.ID, hist(info.ID)
	}
	for _, c := range []struct {
		name  string
		tiles []string
		end   func() error
		want  string
	}{
		{"another of its tiles is deleted", all, func() error { return m.StopTileSessions("apps/a", TileDeleted) },
			"apps/a was deleted, so this session was ended. Resume goes on without it."},
		{"its first is", all, func() error { return m.StopTileSessions("apps/x", TileDeleted) },
			"apps/x was deleted, so this session was ended. It started in that tile, so it can't be resumed."},
		{"one is switched", all, func() error { return m.StopTileSessions("apps/b", TileSwitched) },
			"apps/b changed how it keeps people's data, so this session was ended. Resume opens it again."},
		{"one changes its mode by itself", all, func() error { m.PartitionModeChanged("apps/b", true); return nil },
			"apps/b changed how it keeps people's data, so this session was ended. Resume opens it again."},
		{"one is restored", all, func() error {
			release, err := m.HoldEnv("apps/a")
			if err == nil {
				release()
			}
			return err
		}, "apps/a is being restored from its backup, or put away in one, so this session was ended. Resume it when that is done."},
		{"a stop without a reason", all, func() error { return m.StopTileSessions("apps/a") }, ""},
		{"a session on one tile", []string{"apps/a"}, func() error { return m.StopTileSessions("apps/a", TileDeleted) }, ""},
	} {
		if _, said := run(c.name, c.tiles, c.end); said != c.want {
			t.Errorf("%s: it says %q, want %q", c.name, said, c.want)
		}
	}

	// one that never took a prompt keeps no conversation: none is promised
	evs := func(tiles ...string) []agent.Event {
		info := r.open(t, ana, AgentOpen{Tiles: tiles})
		s := r.session(info.ID)
		if err := m.StopTileSessions("apps/a", TileDeleted); err != nil {
			t.Fatal(err)
		}
		out, _ := s.agent.log.Since(0)
		return out
	}
	if said := lastNotice(evs(all...)); said != "apps/a was deleted, so this session was ended." {
		t.Errorf("without a conversation: %q", said)
	}

	first, _ := run("its first deleted", all, func() error { return m.StopTileSessions("apps/x", TileDeleted) })
	r.unregister("apps/x")
	if _, code, err := m.OpenAgentWith(ana, AgentOpen{Cwd: "apps/x", Resume: first}); err == nil {
		t.Errorf("resumed without the tile it started in: %d", code)
	}
	r.mu.Lock()
	r.reg["apps/x"] = true
	r.mu.Unlock()

	id, _ := run("deleted", all, func() error { return m.StopTileSessions("apps/a", TileDeleted) })
	r.unregister("apps/a")
	back := r.open(t, ana, AgentOpen{Cwd: "apps/x", Resume: id})
	if strings.Join(back.Tiles, " ") != "apps/x apps/b" {
		t.Errorf("resumed on %v", back.Tiles)
	}
}

// A terminal on several tiles prints why, and what it says of a partition's
// conversation is what becomes of it.
func TestSeveralEndWords(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	on := func(kind string, parts map[string]string, tiles ...string) *Session {
		s := fakeSession(t, m, "ana", tiles[0])
		m.mu.Lock()
		defer m.mu.Unlock()
		s.part = sessionPart{tile: tiles[0], key: parts[tiles[0]], on: parts[tiles[0]] != ""}
		for _, o := range tiles[1:] {
			s.others = append(s.others, otherTile{tile: o, part: sessionPart{tile: o, key: parts[o], on: parts[o] != ""}})
		}
		if kind == KindAgent {
			s.agent = &agentState{turn: 1, loadable: true, acpID: "a"}
		}
		return s
	}
	for _, c := range []struct {
		name  string
		s     *Session
		tile  string
		end   TileEnd
		after string
	}{
		{"a shell, another tile deleted", on(KindShell, nil, "apps/x", "apps/a"), "apps/a", TileDeleted, "Start it again without that tile."},
		{"a shell, its first deleted", on(KindShell, nil, "apps/x", "apps/a"), "apps/x", TileDeleted, ""},
		{"a shell, one switched", on(KindShell, nil, "apps/x", "apps/a"), "apps/a", TileSwitched, "Start it again."},
		{"in a partition of the tile that is reset", on(KindAgent, map[string]string{"apps/a": "k"}, "apps/x", "apps/a"), "apps/a", TileDataGone, "Its conversation was deleted with that data."},
		{"the one partitioned tile is deleted", on(KindAgent, map[string]string{"apps/a": "k"}, "apps/x", "apps/a"), "apps/a", TileDeleted, ""},
		{"one of two partitioned tiles is deleted", on(KindAgent, map[string]string{"apps/a": "k", "apps/x": "k"}, "apps/x", "apps/a"), "apps/a", TileDeleted, "Resume goes on without it."},
	} {
		if got := c.s.afterEnd(c.tile, c.end); got != c.after {
			t.Errorf("%s: %q, want %q", c.name, got, c.after)
		}
	}
	m = NewManager(t.TempDir(), nil)
	sh := on(KindShell, nil, "apps/x", "apps/a")
	if err := m.StopTileSessions("apps/a", TileDeleted); err != nil {
		t.Fatal(err)
	}
	if out := string(sh.hub.Tail(4096)); !strings.Contains(out, "[xbin] apps/a was deleted, so this session was ended. Start it again without that tile.") {
		t.Errorf("a terminal printed %q", out)
	}
	one := fakeSession(t, m, "ana", "apps/a")
	if err := m.StopTileSessions("apps/a", TileDeleted); err != nil || !errors.Is(m.MayDrive(one.ID, terminalOn("ana", "apps/a")), ErrNoSession) {
		t.Fatal(err)
	}
	if out := string(one.hub.Tail(4096)); strings.Contains(out, "deleted") {
		t.Errorf("a terminal on one tile printed %q", out)
	}
}
