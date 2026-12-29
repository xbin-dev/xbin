package server

// delegatenudge.go — a preset of xbind's own words a person's workspace
// agent may send a tile agent it started, with no approval (D334;
// docs/protocol/delegation.md §Sending a tile agent on with xbin's words).
//
// A message from the agent to a tile agent that acts without asking goes
// only with its person's approval of that text (delegatemessage.go, D251):
// the approval guards the agent's own words reaching a coding agent that
// acts on them. A preset carries none of the agent's words — the body names
// a preset and nothing else, and the words are xbind's table's, with, for
// "resume", xbind's own record of the error the session stopped with — so
// that approval has nothing to guard. What stays:
//
//   - whose: only a session xbind's own record says this person's agent
//     opened (Session.origin, the rule session_end ends by without asking,
//     D321: endTargetOf), on a tile the conversation may name (the gate's
//     bySession: readable, in scope, let in by its orgs' rules);
//   - never instead of the person: refused while the session waits for its
//     person (a permission request, a question, a sign-in), while a turn
//     runs or it starts, once it ended, while any of the person's or the
//     workspace's switches is off (the gate, and decideRefusal again), and
//     while the person turned presets off (agentprefs.Nudge);
//   - what a message is held to beyond the approval: the session's model
//     against the conversation's taint (sendRefusal) — kept, though nothing
//     of the conversation goes;
//   - it can't loop: at most two resumes in a row without a turn of the
//     session's that ended well in between (term.AgentTurnsOK), at most
//     three presets a session in any 30 minutes — kept here, by xbind,
//     never by the caller;
//   - it is on the record: the audit row names the preset (Call.Preset) and
//     the session, and the session's transcript echoes the prompt as the
//     agent's, with the preset's name (acp.Prompt.From, Preset).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
)

const (
	nudgePattern = "POST /delegate/term-sessions/{id}/nudge"
	// nudgeWindow, nudgeMax: at most nudgeMax presets go to one session in
	// any nudgeWindow
	nudgeWindow = 30 * time.Minute
	nudgeMax    = 3
	// nudgeResumes: at most this many resumes in a row, without a turn that
	// ended well in between
	nudgeResumes = 2
	// nudgeErrMax bounds the error a refusal quotes to the calling agent (runes); a preset quotes none
	nudgeErrMax = 300
)

func (s *Server) registerDelegateNudgeAPI() {
	s.RegisterAPI(nudgePattern, s.apiDelegateNudge)
}

// nudgePreset is one preset: whether it is only for a session whose last
// turn stopped with an error, and its words — fixed: no part of them comes
// from the caller, the session or its error.
type nudgePreset struct {
	afterError bool
	words      string
}

// nudgePresets is xbind's table of presets — the only words a preset sends.
// A new one is a new row here, with its docs.
var nudgePresets = map[string]nudgePreset{
	// a turn that stopped with an error, at rest now: on from where it stopped. The error is NOT quoted: an
	// error's text can echo what somebody chose (a model's name, a path, a page a tool read), and a preset goes
	// unasked only because nobody's words but xbin's are in it. The coding agent sees the error again if it comes
	// back; its person and the workspace agent read it on the card.
	"resume": {afterError: true, words: "Your last turn stopped with an error. Its cause may be gone now. Continue the task from where you stopped. If the same error comes back, stop and say so."},
	// at rest (idle, or after an error): where it stands, changing nothing
	"report": {words: "In a few lines, say what is done, what is left, and what stopped you, if anything. Change nothing for this."},
}

// nudgePresetNames are the presets, in the order the docs name them.
var nudgePresetNames = []string{"resume", "report"}

// nudgeBody is a preset's body: the preset, and whether only to say what
// would be sent. Nothing else — no text, no field that reaches the prompt:
// StrictDecode refuses any other key (D252).
type nudgeBody struct {
	Preset string `json:"preset"`
	DryRun bool   `json:"dryRun,omitempty"`
}

func readNudgeBody(raw []byte) (nudgeBody, string) {
	var b nudgeBody
	if err := StrictDecode(raw, &b); err != nil {
		return b, `a preset is {"preset": "resume" | "report", "dryRun"?: true} and nothing else — xbin's own words are sent, never yours (` + err.Error() + ")"
	}
	if _, ok := nudgePresets[b.Preset]; !ok {
		return b, "preset: " + strconv.Quote(b.Preset) + ` is none of xbin's — "resume" (after a turn that stopped with an error) or "report" (where it stands, changing nothing)`
	}
	return b, ""
}

// nudgeLog is what was sent to one session: when each preset went, the
// resumes in a row, and how many of its turns had ended well at the last
// resume.
type nudgeLog struct {
	at      []time.Time
	resumes int
	okAt    uint64
}

// nudgeRefusal is why a preset can't go now: an HTTP status, xbind's code,
// its words.
type nudgeRefusal struct {
	status        int
	code, msg     string
	retryAfterSec int
}

func (r *nudgeRefusal) Error() string { return r.msg }

// nudgeTarget is the session a preset would go to, as judged.
type nudgeTarget struct {
	endTarget
	preset  string
	text    string
	okTurns uint64
}

// nudgeJudge judges a preset for session id without sending it: the
// target and the words, or why not.
func (s *Server) nudgeJudge(p auth.Principal, id string, b nudgeBody) (nudgeTarget, *nudgeRefusal) {
	refuse := func(status int, code, msg string) (nudgeTarget, *nudgeRefusal) {
		return nudgeTarget{}, &nudgeRefusal{status: status, code: code, msg: msg}
	}
	if s.Term == nil {
		return refuse(http.StatusNotImplemented, "session", "terminals are not enabled")
	}
	if code, msg := s.decideRefusal(p.UserID, p.Agent); msg != "" { // (the gate refuses these first: judged again, as every allow is)
		return refuse(http.StatusForbidden, code, "nothing was sent: your agent can't act now ("+code+")")
	}
	if !s.AgentPrefs.NudgeAllowed(p.UserID) {
		return refuse(http.StatusForbidden, "nudge-off", "nothing was sent: "+p.UserID+" turned this off in their agent's Preferences (\"Let my agent send its tile agents on after a failure\") — "+
			"tell them what stopped it, with the error; they can send it on from the tile's Agent tab, or turn that back on")
	}
	t, ok := s.endTargetOf(p, id)
	if ok && s.Term.MayDrive(id, p) != nil { // (the person's own drive of it, as a message's: the session's routes' rule)
		ok = false
	}
	if !ok || t.info.Kind != term.KindAgent {
		return refuse(http.StatusNotFound, "session", "no open tile agent "+id+" among "+p.UserID+"'s this conversation can see — a preset goes only to an open session; "+
			"one that ended is continued with a resume start (POST /api/xbin/term/sessions {resume}), which "+p.UserID+" approves")
	}
	if !t.own {
		return refuse(http.StatusForbidden, "not-own", "nothing was sent: "+id+" was opened by "+p.UserID+" or another agent — a preset goes only to a tile agent your agent started; that session is theirs to drive")
	}
	if t.waits {
		return refuse(http.StatusConflict, "waits", "nothing was sent: "+interruptedWords(t, p.UserID)+" — only "+p.UserID+" can answer it, and a preset never goes instead of them: tell them it waits for them")
	}
	if t.working {
		return refuse(http.StatusConflict, "working", "nothing was sent: "+orWords(interruptedWords(t, p.UserID), "a turn is running")+" — a preset goes only to a tile agent at rest; you are told when its turn ends")
	}
	preset := nudgePresets[b.Preset]
	status := t.info.Status
	switch {
	case preset.afterError && status != "error":
		return refuse(http.StatusConflict, "not-failed", "nothing was sent: its last turn didn't stop with an error (it is "+orWords(status, "at rest")+") — "+
			"resume is for one that did; report asks it where it stands, and anything else you would tell it is a message "+p.UserID+" sees (POST /api/xbin/delegate/requests)")
	case status != "idle" && status != "error":
		return refuse(http.StatusConflict, "working", "nothing was sent: it is "+orWords(status, "not at rest")+" — a preset goes only to a tile agent at rest")
	}
	if why := s.levelOffAt(id); why != "" {
		return refuse(http.StatusForbidden, "level", "nothing was sent: "+why)
	}
	if why := s.liveRefusal(p, id, t.info); why != "" { // what a message is held to beyond its approval (delegatesend.go)
		return refuse(http.StatusForbidden, "taint", "nothing was sent: "+why)
	}
	ok2, _ := s.Term.AgentTurnsOK(id)
	return nudgeTarget{endTarget: t, preset: b.Preset, text: preset.words, okTurns: ok2}, nil
}

func orWords(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// nudgeLimit is why the limits refuse a preset to session id now (nil: it
// may go), judged at now; take records it when it may.
func (d *delegateRuntime) nudgeLimit(id, preset, user string, okTurns uint64, failure string, take bool, live func(string) bool) *nudgeRefusal {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.clock()
	if d.nudges == nil {
		d.nudges = map[string]*nudgeLog{}
	}
	for sid := range d.nudges { // the record goes with its session
		if sid != id && live != nil && !live(sid) {
			delete(d.nudges, sid)
		}
	}
	lg := d.nudges[id]
	if lg == nil {
		lg = &nudgeLog{}
	}
	lg.at = slices.DeleteFunc(lg.at, func(t time.Time) bool { return now.Sub(t) >= nudgeWindow })
	if preset == "resume" && okTurns > lg.okAt {
		lg.resumes = 0 // a turn ended well since the last resume: the count starts again
	}
	switch {
	case preset == "resume" && lg.resumes >= nudgeResumes:
		quoted := ""
		if failure != "" {
			quoted = ": «" + failure + "»"
		}
		return &nudgeRefusal{status: http.StatusConflict, code: "resumed-twice",
			msg: "nothing was sent: it stopped with an error again after being sent on twice with xbin's resume words — don't send it on again: tell " + user + ", with the error" + quoted}
	case len(lg.at) >= nudgeMax:
		next := lg.at[0].Add(nudgeWindow)
		secs := int(next.Sub(now)/time.Second) + 1
		return &nudgeRefusal{status: http.StatusTooManyRequests, code: "nudge-limit", retryAfterSec: secs,
			msg: fmt.Sprintf("nothing was sent: %d presets went to this tile agent in the last 30 minutes, the most xbin sends — tell %s where it stands, with its last error; another can go at %s UTC (in %d min)",
				nudgeMax, user, next.UTC().Format("15:04"), (secs+59)/60)}
	}
	if take {
		lg.at = append(lg.at, now)
		if preset == "resume" {
			lg.resumes++
			lg.okAt = okTurns
		}
		d.nudges[id] = lg
	}
	return nil
}

// nudgeUntake takes back the preset just recorded for session id: its
// prompt didn't go.
func (d *delegateRuntime) nudgeUntake(id, preset string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	lg := d.nudges[id]
	if lg == nil || len(lg.at) == 0 {
		return
	}
	lg.at = lg.at[:len(lg.at)-1]
	if preset == "resume" && lg.resumes > 0 {
		lg.resumes--
	}
}

// nudgeFailure is the error a refusal of the limits quotes: xbind's record.
func (s *Server) nudgeFailure(id string) string {
	line, _ := s.Term.AgentFailure(id, nudgeErrMax)
	return line
}

func (s *Server) sessionLive(id string) bool {
	_, live := s.Term.Info(id)
	return live
}

// dryNudge: what a dry run of a preset answers — the handler's own judge
// and the limits, without sending or recording anything.
func dryNudge(s *Server, p auth.Principal, r *http.Request, body []byte, row *delegation.Call, preview map[string]any) (string, string) {
	b, why := readNudgeBody(body)
	if why != "" {
		return "nudge-body", why
	}
	id := r.PathValue("id")
	if id == "" {
		id = sessionOfNudgePath(r.URL.Path)
	}
	row.Preset = b.Preset
	t, ref := s.nudgeJudge(p, id, b)
	if ref == nil {
		ref = s.delegateRT.nudgeLimit(id, b.Preset, p.UserID, t.okTurns, s.nudgeFailure(id), false, s.sessionLive)
	}
	if ref != nil {
		return ref.code, ref.msg
	}
	preview["nudge"] = withTilesOf(map[string]any{"session": id, "tile": t.tile, "preset": b.Preset, "text": t.text}, t.tiles)
	return "", ""
}

// sessionOfNudgePath is the session id of /api/xbin/delegate/term-sessions/<id>/nudge.
func sessionOfNudgePath(path string) string {
	rest, ok := strings.CutPrefix(path, "/api/xbin/delegate/term-sessions/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

// apiDelegateNudge — POST /delegate/term-sessions/{id}/nudge {preset,
// dryRun?}: the person's agent only (the file comment) → {sent, preset,
// session, tile, turn, text} — or, dryRun, {dryRun, allowed, …, text}
// without sending. Refusals: {error, refusal, class}.
func (s *Server) apiDelegateNudge(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, false, false, true)
	if !ok {
		return
	}
	p := a.p
	id := r.PathValue("id")
	row := delegateRowOf(r)
	if row != nil {
		row.Sessions = []string{id}
	}
	refuse := func(ref *nudgeRefusal) {
		if row != nil {
			row.Refused = ref.msg
		}
		if ref.retryAfterSec > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(ref.retryAfterSec))
		}
		WriteJSON(w, ref.status, map[string]any{"error": ref.msg, "refusal": ref.code, "class": "act", "docs": delegationDocs})
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil {
		refuse(&nudgeRefusal{status: http.StatusRequestEntityTooLarge, code: "nudge-body", msg: "a preset's body is at most 4 KiB"})
		return
	}
	b, why := readNudgeBody(raw)
	if why != "" {
		refuse(&nudgeRefusal{status: http.StatusBadRequest, code: "nudge-body", msg: why})
		return
	}
	if row != nil {
		row.Preset, row.DryRun = b.Preset, b.DryRun
	}
	t, ref := s.nudgeJudge(p, id, b)
	if ref != nil {
		refuse(ref)
		return
	}
	if row != nil {
		row.Tile, row.Tiles = t.tile, severalOnly(t.tiles)
	}
	if b.DryRun {
		if ref := s.delegateRT.nudgeLimit(id, b.Preset, p.UserID, t.okTurns, s.nudgeFailure(id), false, s.sessionLive); ref != nil {
			refuse(ref)
			return
		}
		WriteJSON(w, http.StatusOK, withTilesOf(map[string]any{"dryRun": true, "allowed": true, "preset": b.Preset, "session": id, "tile": t.tile, "text": t.text}, t.tiles))
		return
	}
	// one prompt at a time: a prompt taken meanwhile (its person's, a held message going in) wins, and this says so
	release, err := s.Term.ReservePrompt(id)
	if err != nil {
		refuse(&nudgeRefusal{status: http.StatusConflict, code: "working", msg: "nothing was sent: a prompt is going in now — a preset goes only to a tile agent at rest; you are told when its turn ends"})
		return
	}
	defer release()
	if ref := s.delegateRT.nudgeLimit(id, b.Preset, p.UserID, t.okTurns, s.nudgeFailure(id), true, s.sessionLive); ref != nil {
		refuse(ref)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	turn, err := s.Term.AgentPromptWith(ctx, id, agent.Prompt{Text: t.text, From: term.FromAgent, Preset: b.Preset})
	if err != nil {
		s.delegateRT.nudgeUntake(id, b.Preset)
		code := "session"
		if errors.Is(err, agent.ErrBusy) {
			code = "working"
		}
		refuse(&nudgeRefusal{status: agentStatus(err), code: code, msg: "nothing was sent: " + err.Error()})
		return
	}
	WriteJSON(w, http.StatusOK, withTilesOf(map[string]any{"sent": true, "preset": b.Preset, "session": id, "tile": t.tile, "turn": turn, "text": t.text}, t.tiles))
}
