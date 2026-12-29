package term

// STATUS CHANGES of agent sessions — what an inbox needs (the native app's
// "Needs you", plans/native.md §20 row 8): which of a user's sessions is
// running, waiting for an answer, idle or gone, without following every
// session's log. The pump watches the events that can move the summary
// (status, permission and question requests and resolutions), coalesces a
// burst (a permission's resolution and the status that follows it are one
// change, not two) and hands the summary to Manager.OnStatus only when it
// differs from the last one sent — the server publishes it as a `term`
// event with op "status" beside open/close/rename (D73), so it reaches the
// owner's clients and admins like the rest of the directory's changes.

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// A GLANCE at an agent session — what a status poll shows beside the
// status (GET /term/sessions?compact=1, for the caller's own sessions):
// the prompts it took so far, and the last line it wrote. The line is kept
// as the log is written (noteSaid): the tail of the agent's own text since
// its last prompt — a subagent's text and its thoughts are not its answer —
// or, when the session failed, what the failure said.
const (
	saidKeep    = 1 << 10 // bytes of the agent's text kept for its last line
	lastLineMax = 300     // runes of the last line a glance gives
)

// noteSaid keeps what e adds to the agent's last line.
func (st *agentState) noteSaid(e agent.Event) {
	st.noteTell(e) // agenttell.go
	switch e.Type {
	case agent.EvMessageDelta:
		var d struct{ Role, Text, Parent string }
		if json.Unmarshal(e.Data, &d) != nil || d.Parent != "" {
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		if d.Role == "user" { // a new prompt: what it wrote before is an earlier turn's
			st.said = st.said[:0]
			return
		}
		st.said = append(st.said, d.Text...)
		if len(st.said) > 2*saidKeep {
			st.said = append(st.said[:0], st.said[len(st.said)-saidKeep:]...)
		}
	case agent.EvStatus:
		var d struct{ Status, Detail string }
		if json.Unmarshal(e.Data, &d) != nil || d.Status != agent.StatusError || d.Detail == "" {
			return
		}
		st.mu.Lock()
		st.said = append(st.said[:0], d.Detail...)
		st.mu.Unlock()
	case agent.EvTurnEnd:
		// a turn that ended well — neither in an error nor cancelled: what a
		// workspace agent's preset counts its resumes in a row against (D334)
		var d struct {
			StopReason string `json:"stopReason"`
		}
		err := json.Unmarshal(e.Data, &d)
		st.noteTalk(d.StopReason == "error") // restarttalk.go
		if err != nil || d.StopReason == "error" || d.StopReason == "cancelled" {
			return
		}
		st.mu.Lock()
		st.okTurns++
		st.mu.Unlock()
	}
}

// FromAgent is a prompt's From (the transcript's "from") when the person's
// workspace agent sent it: its brief, a message, a follow-up, a preset of
// xbind's words it asked for (D334).
const FromAgent = "agent"

// AgentTurnsOK is how many of agent session id's turns ended well — neither
// in an error nor cancelled — so far (ok false: no such agent session). A
// workspace agent's preset (D334, server/delegatenudge.go) sends a session
// on after a failure at most twice in a row: a turn that ended well in
// between starts the count again.
func (m *Manager) AgentTurnsOK(id string) (n uint64, ok bool) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return 0, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.okTurns, true
}

// AgentFailure is the error agent session id's last turn stopped with, as
// xbind recorded it — the status's own detail, on one line, nothing a
// reader can't see (plainLine), at most max runes — while the session is
// at rest after it (status "error"); ok false otherwise. What a workspace
// agent's resume preset quotes (D334): xbind's record, never the caller's.
func (m *Manager) AgentFailure(id string, max int) (line string, ok bool) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return "", false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.status != agent.StatusError {
		return "", false
	}
	line = plainLine(string(st.said))
	if r := []rune(line); max > 0 && len(r) > max {
		line = string(r[:max-1]) + "…"
	}
	return line, true
}

// lastLine is the last line of text that isn't blank, at most lastLineMax
// runes of it (its end, when it is longer).
func lastLine(text []byte) string {
	lines := strings.Split(strings.ToValidUTF8(string(text), ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if n := utf8.RuneCountInString(l); n > lastLineMax {
			l = "…" + string([]rune(l)[n-lastLineMax+1:])
		}
		return l
	}
	return ""
}

// AgentGlance is what a status poll shows of agent session id beside its
// status: the prompts it took so far and the last line it wrote ("" when
// it wrote none since its last prompt). ok false: no such agent session.
func (m *Manager) AgentGlance(id string) (turn uint64, last string, ok bool) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return 0, "", false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.turn, lastLine(st.said), true
}

// statusCoalesce folds the events of one change (a resolution, then the
// status it leads to) into one published summary.
const statusCoalesce = 40 * time.Millisecond

// StatusChange is an agent session's summary after a change — sdk/acp's
// Summary (the same numbers the agent template's lists show of a coding
// agent): its status (starting | idle | running | waiting_permission |
// cancelling | error | exited), how many permission requests and questions
// wait for an answer, and how many turns it took — so a turn that ran and
// ended between two summaries still shows (idle → idle with a higher turn).
type StatusChange struct {
	User string `json:"user"`
	ID   string `json:"id"`
	acp.Summary
	// NeedsSignin: it waits for its person's sign-in (signinwait.go)
	NeedsSignin bool `json:"needsSignin,omitempty"`
	// Tiles: every tile of a session on several, the first first
	Tiles []string                  `json:"tiles,omitempty"`
	sees  func(auth.Principal) bool // as SessionEvent's
}

// SeenBy is SessionEvent.SeenBy.
func (c StatusChange) SeenBy(p auth.Principal) (sees, ok bool) {
	return c.sees != nil && c.sees(p), c.sees != nil
}

// movesStatus reports whether a logged event can change the summary.
func movesStatus(typ string) bool {
	switch typ {
	case agent.EvStatus, agent.EvPermissionRequest, agent.EvPermissionResolved, agent.EvElicitRequest, agent.EvElicitResolved:
		return true
	}
	return false
}

// publishStatus hands the session's summary to OnStatus when it changed
// since the last one sent (the pump goroutine only).
func (s *Session) publishStatus(m *Manager) {
	st := s.agent
	k := acp.Summary{Pending: st.perms.Count(), Questions: len(st.drv.PendingElicitations())}
	st.mu.Lock()
	k.Status, k.Turn = st.status, st.turn
	wait := st.waitsSigninLocked(s.origin)
	same := st.published == k && st.pubWait == wait
	st.published, st.pubWait = k, wait
	st.mu.Unlock()
	if same || m.OnStatus == nil {
		return
	}
	m.OnStatus(m.tileOf(s), StatusChange{User: s.homeKey, ID: s.ID, Summary: k, NeedsSignin: wait, Tiles: s.set().named(), sees: m.seenBy(s)})
}
