package term

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tracewire"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// readerCapture is the fake capture admitting as the connector's store
// does (agenttrace.MayRead, which a term test can't import: agenttrace
// reaches term through llm and server): the session's person, signed in
// as themselves — no tile's, terminal's or agent session's credentials,
// no view-as, no admin's pass.
type readerCapture struct {
	*fakeCapture
	user string
}

func (c readerCapture) Admit(p auth.Principal, id, path string) error {
	switch {
	case p.ReadOnly(), p.ViewAs(), p.Component != "", p.Agent != "", p.Partition != "":
		return errors.New("not its person signed in as themselves")
	case (p.Via == "session" || p.Via == "device" || p.Via == "app") && p.UserID == c.user && !p.Owner:
		return c.fakeCapture.Admit(p, id, path)
	}
	return errors.New("only its person, signed in")
}

// covers D354 — a coding agent's session the connector captured: the trace
// routes admit who may drive it, but its captured requests are read only
// after the connector's own gate (ConnectorTraceAdmit), whose source is no
// gate: its person gets the capture, live and from history; an admin with
// a pass into the session, an admin viewing as its person, and its
// person's own terminal or agent-session token get nothing of it — the
// route answers unsupported (the debugger then draws the event log, which
// follows the session's rule) — and another person never learns of it.
func TestTraceConnectorAdmission(t *testing.T) {
	r, _, c := traceRig(t)
	carol := member("carol", "apps/x")
	r.m.LLMCapture = readerCapture{c, "carol"}
	captured := tracewire.SourceFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, *tracewire.Error) {
		return json.RawMessage(`{"captured":true}`), nil
	})
	r.m.ConnectorTrace = func(string) (tracewire.Source, bool) { return captured, true }
	info := r.openLLM(t, carol, AgentOpen{LLM: sdkacp.UseConnector})
	ctx := context.Background()
	token := auth.Principal{UserID: "carol", Via: "terminal", User: carol.User} // a terminal's or an agent session's token of hers
	viewAs := auth.Principal{UserID: "carol", Via: "session", User: carol.User, Impersonator: "root"}
	gets := func(name string, src tracewire.Source, terr *tracewire.Error, want string) {
		t.Helper()
		switch {
		case want == "capture" && terr != nil:
			t.Errorf("%s: %v, want the capture", name, terr)
		case want == "capture":
			if raw, _ := src.Read(ctx, "head", nil); string(raw) != `{"captured":true}` {
				t.Errorf("%s: %s", name, raw)
			}
		case terr == nil:
			t.Errorf("%s: served the capture, want %s", name, want)
		case terr.Code != want:
			t.Errorf("%s: %s (%s), want %s", name, terr.Code, terr.Message, want)
		}
	}
	for _, c := range []struct {
		name string
		p    auth.Principal
		want string
	}{
		{"its person", carol, "capture"},
		{"an admin with a pass", adminPerson("root"), tracewire.Unsupported},
		{"the owner token", auth.Principal{Owner: true}, tracewire.Unsupported},
		{"view-as", viewAs, tracewire.Unsupported},
		{"her own token", token, tracewire.Unsupported},
		{"another person", member("dave", "apps/x"), tracewire.NotFound},
	} {
		src, terr := r.m.SessionTrace(ctx, info.ID, c.p)
		gets("live, "+c.name, src, terr, c.want)
	}
	if _, err := r.m.AgentPrompt(ctx, info.ID, "hello"); err != nil { // kept in history once it took a prompt
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info.ID && e.Type == agent.EvTurnEnd })
	r.endSession(t, info.ID)
	hist := r.m.ListHistory(HistoryOf(carol), "apps/x", nil)
	if len(hist) != 1 {
		t.Fatalf("history: %+v", hist)
	}
	hid := hist[0].ID
	for _, c := range []struct {
		name string
		p    auth.Principal
		want string
	}{
		{"its person", carol, "capture"},
		{"her own token", token, tracewire.Unsupported},
		{"view-as", viewAs, tracewire.Forbidden},
		{"an admin", adminPerson("root"), tracewire.NotFound}, // not in their history
	} {
		src, terr := r.m.HistoryTrace(c.p, HistoryOf(c.p), hid)
		gets("ended, "+c.name, src, terr, c.want)
	}
}
