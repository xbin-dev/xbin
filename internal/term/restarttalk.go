package term

// restarttalk.go — what was said, for an agent that lost it. A coding agent
// keeps its own copy of a conversation in the home the session ran on
// (resumehome.go). A session opened again on another home (a tile other
// people can change was added), or whose agent can't reopen one, starts
// without its memory. xbind has a record of its own, and gives the agent what
// was said there with the first message that goes in, in front of it and
// marked as xbin's: the person's messages and the agent's answers, not what
// its tools printed; the newest of it, talkMax characters at most. The
// session says so in one line, which names the earlier one (from).
//
// It stays until a turn that had it didn't fail (a coding agent that was
// signed out never took it), and is kept after that for the next restart:
// the new session's own log doesn't have it. An agent that reopens such a
// session replays it as its person's own words: it is taken out there again
// (heard).

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
)

// talkMax is the most characters (runes) of a conversation an agent is given.
const talkMax = 40_000

// talk is what a session's agent doesn't know from itself (under the
// agentState's mu).
type talk struct {
	from  string // the session it was said in ("": the agent knows its conversation, or there was none)
	parts []string
	cut   bool // its beginning is left out
	sent  bool // it went in with the turn that runs
	knows bool // the agent has it
}

const (
	talkOpen  = "<xbin-earlier-conversation>"
	talkClose = "</xbin-earlier-conversation>"
	talkHead  = "From xbin: you go on with a conversation you don't remember, because your session was opened again without your memory of it. This is what was said, from xbin's own record: the person's messages and your answers, without what your tools printed."
	talkCut   = " Its beginning is left out."
	talkTail  = "The person's next message follows."
)

// before is what goes in front of prompt p for the agent alone ("":
// nothing). A slash command is the CLI's to read: it goes in as it is.
func (st *agentState) before(p agent.Prompt) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	t := &st.move.talk
	if t.knows || len(t.parts) == 0 || strings.HasPrefix(p.Text, "/") {
		return ""
	}
	t.sent = true
	head := talkHead
	if t.cut {
		head += talkCut
	}
	return strings.Join([]string{talkOpen, head, strings.Join(t.parts, "\n\n"), talkTail, talkClose}, "\n\n")
}

// noteTalk: the turn it went in with ended.
func (st *agentState) noteTalk(failed bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	t := &st.move.talk
	t.knows = t.knows || t.sent && !failed
	t.sent = false
}

// heard is an event of a replay without what xbind had put in front of the
// person's words; ok false: nothing is left of it. What was put there is
// kept, for a restart of this session.
func (s *Session) heard(e agent.Event) (_ agent.Event, ok bool) {
	st := s.agent
	if st == nil || e.Type != agent.EvMessageDelta || !strings.Contains(string(e.Data), "xbin-earlier-conversation") {
		return e, true
	}
	var d map[string]any
	if json.Unmarshal(e.Data, &d) != nil || d["role"] != "user" {
		return e, true
	}
	text, _ := d["text"].(string)
	in, rest, whole := strings.Cut(strings.TrimSpace(text), talkClose)
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.replay.on || !whole || !strings.HasPrefix(in, talkOpen) {
		return e, true
	}
	if _, in, whole = strings.Cut(in, "\n\n["); whole {
		in, _, _ = strings.Cut("["+in, "\n\n"+talkTail)
		st.move.talk.parts, st.move.talk.knows = []string{in}, true
	}
	if d["text"] = strings.TrimSpace(rest); d["text"] == "" && d["attachments"] == nil {
		return e, false
	}
	e.Data, _ = json.Marshal(d)
	return e, true
}

// saidIn is what the person and the agent told each other in evs, each message
// under who said it. Not what a tool printed, a sub-agent's words, or what
// xbind told the agent by itself.
func saidIn(evs []agent.Event) []string {
	var out []string
	var who, mid string
	for _, e := range evs {
		var d struct {
			Role, Text, Parent, From, MessageID string
			Attachments                         []agent.AttachmentInfo
		}
		if e.Type != agent.EvMessageDelta || json.Unmarshal(e.Data, &d) != nil || d.Parent != "" || d.From == FromXbin || d.From == FromSubagent {
			if e.Type != agent.EvStatus && e.Type != agent.EvThoughtDelta {
				who = ""
			}
			continue
		}
		is := "[you]"
		if d.Role == "user" {
			if is = "[the person]"; d.From == FromAgent {
				is = "[the person's workspace agent]"
			}
			for _, a := range d.Attachments {
				d.Text += "\n(with the file " + a.Name + ")"
			}
		}
		if n := len(out); n > 0 && is == who && d.MessageID == mid && d.Role != "user" {
			out[n-1] += d.Text // the same message, in pieces
			continue
		}
		if strings.TrimSpace(d.Text) == "" {
			continue
		}
		who, mid = is, d.MessageID
		out = append(out, is+"\n"+strings.TrimLeft(d.Text, "\n "))
	}
	for i := range out {
		out[i] = strings.TrimSpace(strings.ReplaceAll(out[i], talkClose, ""))
	}
	return out
}

// newestTalk is the newest of parts that talkMax lets through; the oldest of
// them may have lost its beginning.
func newestTalk(parts []string) (out []string, cut bool) {
	left := talkMax
	for i := len(parts) - 1; i >= 0; i-- {
		n := utf8.RuneCountInString(parts[i])
		if n > left {
			if left > 200 { // (less than that says nothing)
				r := []rune(parts[i])
				out = append([]string{"…" + string(r[n-left+1:])}, out...)
			}
			return out, true
		}
		out, left = append([]string{parts[i]}, out...), left-n
	}
	return out, false
}

// tellOf has the session that takes the place of pl's told what was said in
// it: from the past session its transcript became, or, when it took no
// prompt, the one it had itself reopened, with what it had been told. Not
// where that conversation stays with a partition the new session isn't in.
func (m *Manager) tellOf(pl *restartPlan, next *goesOnFrom) {
	pl.st.mu.Lock()
	was := pl.st.move.talk
	pl.st.mu.Unlock()
	next.talk = talk{from: was.from, parts: was.parts, cut: was.cut}
	h := OwnHistory(pl.s.homeKey)
	for _, id := range []string{pl.s.ID, pl.reopened} {
		if id == "" {
			continue
		}
		if _, part, err := m.historyMetaFrom(h, id); err != nil {
			continue
		} else if !pl.probe.continues(part) {
			next.talk = talk{from: id}
			return
		}
		next.talk.from = id
		var parts []string
		for at, n := uint64(0), 0; n < talkMax; {
			_, pg, err := m.HistoryPage(h, id, agent.PageAsk{Before: at, Limit: 1000, Refs: true})
			if err != nil {
				break
			}
			got := saidIn(pg.Events)
			for _, p := range got {
				n += utf8.RuneCountInString(p)
			}
			parts = append(got, parts...)
			if at = pg.NextBefore; at == 0 || !pg.HasOlder {
				break
			}
		}
		var cut bool
		next.talk.parts, cut = newestTalk(append(next.talk.parts, parts...))
		next.talk.cut = next.talk.cut || cut
		return
	}
}

// talkNotice is the line a session says about the conversation before it;
// from: the past session a client opens for it.
type talkNotice struct {
	Text string `json:"text"`
	From string `json:"from"`
}

// say puts the line into s's log.
func (t talk) say(s *Session, m *Manager) {
	if t.from == "" || t.knows {
		return
	}
	text := "Goes on from the earlier conversation. The agent starts anew and is told what was said."
	if len(t.parts) == 0 {
		text = "The earlier conversation stays where it was: this session starts without it."
	}
	s.logEvent(m, agent.New(EvNotice, talkNotice{Text: text, From: t.from}))
}
