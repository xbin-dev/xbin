package agent

import (
	"path/filepath"
	"testing"
)

// covers D371 — a page asked before the first event the kept log still
// holds (its older segments gone past the cap since the reader's last page,
// or never kept: the journal began after the ring had trimmed) ends where
// the log was cut, and says why: truncated by "cap" (or "ring"), with
// nothing older to ask for. Before, it answered an empty page, not
// truncated, and the Agent tab's top line said nothing.
func TestJournalPageAtTheCapsEdge(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(40, 0)
	j, err := StartJournal(dir, l, JournalOptions{Segment: 2 << 10, Cap: 8 << 10})
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range longLog(60) {
		l.Append(e)
		if i%16 == 15 {
			j.Sync()
		}
	}
	segs := listSegments(dir)
	if len(segs) == 0 || segs[0].first <= 2 {
		t.Fatalf("premise: the cap removed the oldest segments (%+v)", segs)
	}
	first := segs[0].first
	check := func(what string, p Page) {
		t.Helper()
		if len(p.Events) != 0 || p.HasOlder || !p.Truncated || p.TruncatedBy != CutCap {
			t.Errorf("%s: %d events, hasOlder %v, truncated %v by %q — want none, truncated by the cap", what, len(p.Events), p.HasOlder, p.Truncated, p.TruncatedBy)
		}
	}
	for _, before := range []uint64{first, first - 1, 2} {
		check("a live page before "+itoa(before), l.PageKept(j, PageAsk{Before: before, Limit: 50}, Open{}))
	}
	j.Close()
	for _, before := range []uint64{first, first - 1, 2} {
		p, ok := KeptPage(dir, PageAsk{Before: before, Limit: 50})
		if !ok {
			t.Fatal("no kept log")
		}
		check("a kept page before "+itoa(before), p)
	}
	// the page that reaches the first kept event says it too, as before
	if p, _ := KeptPage(dir, PageAsk{Before: first + 1, Limit: 50}); p.HasOlder || !p.Truncated || p.TruncatedBy != CutCap || len(p.Events) == 0 {
		t.Errorf("the page reaching the first kept event: %+v", p)
	}

	// a journal begun after the ring had trimmed: "ring"
	late := NewLog(10, 0)
	for _, e := range longLog(30) {
		late.Append(e)
	}
	dir2 := filepath.Join(t.TempDir(), "late.events")
	j2, err := StartJournal(dir2, late, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	j2.Close()
	segs2 := listSegments(dir2)
	if len(segs2) == 0 || segs2[0].first <= 1 {
		t.Fatalf("premise: the late journal starts past seq 1 (%+v)", segs2)
	}
	if p, _ := KeptPage(dir2, PageAsk{Before: segs2[0].first, Limit: 50}); len(p.Events) != 0 || p.HasOlder || !p.Truncated || p.TruncatedBy != CutRing {
		t.Errorf("a page before a late journal's first event: %d events, hasOlder %v, truncated %v by %q", len(p.Events), p.HasOlder, p.Truncated, p.TruncatedBy)
	}
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
