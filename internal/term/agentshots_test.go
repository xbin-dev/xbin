package term

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// What a session's log keeps of the pictures its coding agent looked at
// (the restyle run, 2026-11-30: two tile agents that took screenshots of
// their tiles and read them had reports a workspace agent couldn't open).
// A tool's result is logged as the agent sent it: a Read of a PNG is an
// image content block, its bytes in base64, on the call's tool.update —
// in the live log, on its pages and in the history saved of it. A page is
// bounded by its count of events alone, unless it is asked for by weight
// (D416): six screenshots make a page of megabytes, past what a reader that
// takes 1 MiB of an answer decodes.
func TestAgentLogKeepsPicturesAsSent(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	owner := auth.Principal{Owner: true}
	info, code, err := m.OpenAgent(owner, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	if _, err := m.AgentPrompt(context.Background(), info.ID, "shots 6"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info.ID && e.Type == agent.EvTurnEnd })
	page, err := m.AgentPage(info.ID, 0, 400)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page)
	pictures := 0
	for _, e := range page.Events {
		if e.Type == agent.EvToolUpdate && strings.Contains(string(e.Data), `"type":"image"`) && len(e.Data) > 300<<10 {
			pictures++
		}
	}
	if pictures != 6 || len(raw) < 2<<20 {
		t.Fatalf("the tail page: %d events, %d bytes, %d carrying a picture's base64 — want the six, as sent", len(page.Events), len(raw), pictures)
	}
	if page.HasOlder {
		t.Fatalf("a page of %d events was cut by its bytes (hasOlder)", len(page.Events))
	}
	m.FlushAgents()
	_, evs, err := m.ReadHistory(OwnHistory("owner"), info.ID)
	if err != nil {
		t.Fatal(err)
	}
	kept := 0
	for _, e := range evs {
		if strings.Contains(string(e.Data), `"type":"image"`) {
			kept++
		}
	}
	if kept != 6 {
		t.Fatalf("the history saved of it keeps %d of the six pictures", kept)
	}
}
