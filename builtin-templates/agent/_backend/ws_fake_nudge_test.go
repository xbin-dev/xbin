package main

// The faked xbind's presets (D334; server/delegatenudge.go): a tile agent
// this agent started, at rest, its person's switch, the two resumes in a
// row — xbind's words, none of the agent's.

import (
	"context"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type fakeNudge struct {
	off     bool           // the person turned presets off
	resumes map[string]int // resumes in a row per session, since a turn that ended well (endTurn)
	sent    []string       // "<session> <preset>", in order
}

// fakeNudgeWords are xbind's presets, word for word.
func fakeNudgeWords(preset, errLine string) string {
	if preset == "resume" {
		_ = errLine // (xbind quotes no error in a preset: its words are fixed)
		return "Your last turn stopped with an error. Its cause may be gone now. Continue the task from where you stopped. If the same error comes back, stop and say so."
	}
	return "In a few lines, say what is done, what is left, and what stopped you, if anything. Change nothing for this."
}

func (f *fakeXbin) AgentNudge(_ context.Context, sid, id, preset string, dry bool) (wsNudged, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.handle(sid); err != nil {
		return wsNudged{}, err
	}
	refuse := func(status int, code, msg string) (wsNudged, error) {
		f.note("AgentNudge refused %s %s", id, code)
		return wsNudged{}, &xbin.DelegateError{Status: status, Refusal: code, Message: "nothing was sent: " + msg}
	}
	a := f.agents[id]
	switch {
	case a == nil || a.Status == "ended":
		return refuse(404, "session", "no open tile agent "+id+" among alice's this conversation can see")
	case !a.Mine:
		return refuse(403, "not-own", id+" was opened by alice or another agent — a preset goes only to a tile agent your agent started")
	case f.nudge.off:
		return refuse(403, "nudge-off", "alice turned this off in their agent's Preferences (\"Let my agent send its tile agents on after a failure\") — tell them what stopped it, with the error")
	case a.waits():
		return refuse(409, "waits", "it waits for alice's answer to a permission request — only alice can answer it, and a preset never goes instead of them: tell them it waits for them")
	case a.Status == "running" || a.Status == "starting":
		return refuse(409, "working", "a turn is running — a preset goes only to a tile agent at rest; you are told when its turn ends")
	case preset == "resume" && a.Status != "failed":
		return refuse(409, "not-failed", "its last turn didn't stop with an error (it is "+a.Status+")")
	case preset == "resume" && f.nudge.resumes[id] >= 2:
		return refuse(409, "resumed-twice", "it stopped with an error again after being sent on twice with xbin's resume words — don't send it on again: tell alice, with the error: «"+a.Last+"»")
	}
	text := fakeNudgeWords(preset, a.Last)
	if dry {
		return wsNudged{DryRun: true, Allowed: true, Preset: preset, Session: id, Tile: a.Tile, Text: text}, nil
	}
	if f.nudge.resumes == nil {
		f.nudge.resumes = map[string]int{}
	}
	if preset == "resume" {
		f.nudge.resumes[id]++
	}
	f.nudge.sent = append(f.nudge.sent, id+" "+preset)
	f.note("AgentNudge %s %s", id, preset)
	f.said[id] = append(f.said[id], text)
	a.Status, a.Turn, a.Last = "running", a.Turn+1, ""
	return wsNudged{Sent: true, Preset: preset, Session: id, Tile: a.Tile, Turn: a.Turn, Text: text}, nil
}

// endTurn is tile agent id's turn ending as xbind reads it: idle (it ended
// well — the resumes in a row start again) or failed with last, its error.
func (f *fakeXbin) endTurn(id, status, last string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.agents[id]
	a.Status, a.Last = status, last
	if status == "idle" && f.nudge.resumes != nil {
		f.nudge.resumes[id] = 0
	}
}
