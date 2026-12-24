package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func flowEv(n int, status string) Event {
	d := map[string]any{"id": "w", "stats": map[string]any{"steps": n}, "workflow": map[string]any{"state": "running", "done": n, "pad": strings.Repeat("x", 20<<10)},
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": fmt.Sprintf("%d done", n)}}}}
	if status != "" {
		d["status"] = status
	}
	return New(EvToolUpdate, d)
}

// covers D411 — an hour of a workflow's views, one a second, among other
// events: the ring keeps every event and only the newest view whole, the
// kept log none until the one that ends the call; a page of the running
// workflow and one of it ended both have its last view; readers of the log
// meanwhile race with nothing.
func TestLogKeepsAWorkflowsNewestView(t *testing.T) {
	const views = 400
	dir := filepath.Join(t.TempDir(), "kept")
	l := NewLog(0, 0)
	j, err := StartJournal(dir, l, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				for _, e := range l.Page(PageAsk{Limit: 50}, Open{}).Events {
					_ = json.Valid(e.Data)
				}
			}
		}
	}()
	l.Append(New(EvToolCall, map[string]any{"id": "w", "title": "Workflow", "status": "pending"}))
	for n := 1; n <= views; n++ {
		l.Append(flowEv(n, ""))
		l.Append(New(EvMessageDelta, map[string]any{"role": "agent", "text": "meanwhile", "messageId": fmt.Sprint(n)}))
	}
	close(stop)
	wg.Wait()
	whole := func(evs []Event) (n int, last string) {
		t.Helper()
		for i, e := range evs {
			if i > 0 && e.Seq != evs[i-1].Seq+1 {
				t.Fatalf("a hole in the log after %d", evs[i-1].Seq)
			}
			var d struct {
				Workflow *struct{ Done int }
				Content  json.RawMessage
				Stats    *struct{ Steps int }
			}
			if json.Unmarshal(e.Data, &d) != nil {
				t.Fatalf("event %d: %s", e.Seq, clipped(e.Data))
			}
			if d.Workflow != nil {
				n, last = n+1, fmt.Sprint(d.Workflow.Done, " ", d.Stats.Steps, " ", len(d.Content) > 0)
			} else if d.Stats != nil && len(d.Content) > 0 {
				t.Fatalf("event %d has the words of a view it lost", e.Seq)
			}
		}
		return n, last
	}
	evs, _ := l.Since(0)
	if n, last := whole(evs); len(evs) != 1+2*views || n != 1 || last != fmt.Sprintf("%d %d true", views, views) {
		t.Fatalf("%d events, %d whole views, the last %q", len(evs), n, last)
	}
	l.mu.Lock()
	held := l.bytes
	l.mu.Unlock()
	if held > (1+2*views)*(eventCost+200)+40<<10 {
		t.Fatalf("the ring counts %d bytes", held)
	}
	if open := l.OpenViews(); len(open) != 1 {
		t.Fatalf("%d open views", len(open))
	}
	j.Sync()
	size := func() (n int64) {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if fi, err := e.Info(); err == nil {
				n += fi.Size()
			}
		}
		return n
	}
	if n := size(); n > 400<<10 {
		t.Fatalf("the kept log is %d bytes while it runs", n)
	}
	l.Append(flowEv(views+1, "completed"))
	j.Close()
	if n, last := whole(eventsOf(l)); n != 1 || last != fmt.Sprintf("%d %d true", views+1, views+1) {
		t.Fatalf("ended: %d whole views, the last %q", n, last)
	}
	if len(l.OpenViews()) != 0 {
		t.Fatal("the ended one is still open")
	}
	p, ok := KeptPage(dir, PageAsk{Limit: 100})
	if !ok {
		t.Fatal("no kept log")
	}
	if n, last := whole(p.Events); n != 1 || last != fmt.Sprintf("%d %d true", views+1, views+1) {
		t.Fatalf("the kept log's page: %d whole views, the last %q", n, last)
	}
}

func eventsOf(l *Log) []Event { evs, _ := l.Since(0); return evs }

func clipped(b []byte) string { return string(b[:min(len(b), 200)]) }
