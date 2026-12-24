package term

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
)

// A past session whose home was kept encrypted for its person is theirs
// alone, as the live session was (viewAsBarred): someone viewing as them
// reads neither its transcript, its kept log, its meta nor its first
// prompt, and removes nothing of it. The person reads it as before, and an
// entry whose home was plain stays readable through view-as (D234).
func TestEncHomeHistoryIsThePersonsAlone(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	dir := m.historyDir("carol", "apps/x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(id, kept string) {
		f := historyFile{Meta: HistoryMeta{ID: id, Cwd: "apps/x", Provider: "fake", Created: "2026-12-18T10:00:00Z", Ended: "2026-12-18T10:05:00Z",
			Turns: 1, Preview: "the first prompt of " + id, HomeKept: kept},
			Events: []agent.Event{{Seq: 1, Type: agent.EvMessageDelta, Data: json.RawMessage(`{"role":"user","text":"secret"}`)}}}
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("aaaa1111", homeKeptEnc+"inst-1")
	put("bbbb2222", homeKeptPlain)
	own, viewAs := OwnHistory("carol"), HistoryScope{Home: "carol", ViewAs: true}

	if _, evs, err := m.ReadHistory(own, "aaaa1111"); err != nil || len(evs) != 1 {
		t.Fatalf("her own read: %d events, %v", len(evs), err)
	}
	if _, evs, err := m.ReadHistory(viewAs, "aaaa1111"); !errors.Is(err, ErrEncHomeHistory) || len(evs) != 0 {
		t.Fatalf("view-as read the transcript of a session whose home was kept encrypted: %d events, %v", len(evs), err)
	}
	if _, pg, err := m.HistoryPage(viewAs, "aaaa1111", agent.PageAsk{Limit: 10}); !errors.Is(err, ErrEncHomeHistory) || len(pg.Events) != 0 {
		t.Fatalf("view-as read a page of it: %d events, %v", len(pg.Events), err)
	}
	if _, err := m.HistoryMeta(viewAs, "aaaa1111"); !errors.Is(err, ErrEncHomeHistory) || !ViewAsBarsHistory(err) {
		t.Fatalf("view-as read its meta: %v", err)
	}
	if err := m.DeleteHistory(viewAs, "aaaa1111"); !errors.Is(err, ErrEncHomeHistory) {
		t.Fatalf("view-as deleted it: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "aaaa1111.json")); err != nil {
		t.Fatalf("the entry is gone: %v", err)
	}
	for _, meta := range m.ListHistory(viewAs, "", nil) {
		if meta.ID == "aaaa1111" && meta.Preview != "" {
			t.Fatalf("view-as was shown its first prompt: %q", meta.Preview)
		}
		if meta.ID == "bbbb2222" && meta.Preview == "" {
			t.Fatal("a plain-home session's first prompt was hidden from view-as")
		}
	}
	if _, evs, err := m.ReadHistory(viewAs, "bbbb2222"); err != nil || len(evs) != 1 {
		t.Fatalf("view-as on a session whose home was plain, as before: %d events, %v", len(evs), err)
	}
}
