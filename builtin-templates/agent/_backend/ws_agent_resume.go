// ws_agent_resume.go — what the workspace agent is told when a tile
// agent's report can't be read, and whether an ended tile agent can be
// continued where it stopped (docs/workspace-agent.md §Tile agents): only
// where xbind's record of its session says a resume can find it.
package main

import (
	"errors"
	"fmt"
	"net/http"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsReportUnread says why a tile agent's report couldn't be read, naming
// the cause in words the model can act on: a session xbind keeps no
// transcript of (the answer, not an error: there is nothing to read), a log
// that couldn't be read whole (said with where it broke), and for anything
// xbind refused, its status, refusal code and words verbatim — bounded and
// quoted — beside what to do, so the next retro can quote them.
func wsReportUnread(row *wsAgentRow, err error) (string, error) {
	var de *xbin.DelegateError
	switch {
	case errors.Is(err, errWsNoTranscript):
		return fmt.Sprintf("There is no report to read: xbin keeps no transcript of its session — it ended before it took a prompt (it never began its brief), or xbin stopped without saving it. So it can't be continued either: tile_agent_start with resume would find nothing. What it changed in %s stays: look there (tile_status, preview), or brief a new tile agent with what matters.", row.its()), nil
	case errors.Is(err, errWsLogCut):
		return fmt.Sprintf("Its report couldn't be read: %s. Its state above is xbin's, the report isn't: call tile_agent_result once more; if it fails the same way, tell your person (they see the session in %s's Agent tab), and check the work another way.", err.Error(), row.Tile), nil
	case errors.As(err, &de):
		code := ""
		if de.Refusal != "" {
			code = " " + de.Refusal
		}
		detail := fmt.Sprintf("xbin's answer to reading tile agent #%d's log: %d%s %s", row.ID, de.Status, code, wsQuote(orStr(de.Message, http.StatusText(de.Status))))
		if words := wsRefusal(err); words != de.Message {
			return "", &wsWords{msg: words + " (" + detail + ")", err: err}
		}
		return "", &wsWords{msg: "Its report couldn't be read — " + detail + ". Tell your person if it keeps failing: it is not something to work around.", err: err}
	}
	return "", &wsWords{msg: fmt.Sprintf("tile agent #%d's report couldn't be read: %s", row.ID, clip(err.Error(), 300)), err: err}
}

// wsResumeWords is what continuing an ended tile agent amounts to, by
// xbind's record of its session (rep was read from it): tile_agent_start
// with resume is offered only where it can work — the coding agent can
// reopen the session, and, by an xbind that can tell (D271), its own copy
// of the conversation is where a resume would run. Where it can't, the
// way on is a new session briefed with what matters: xbind keeps its
// transcript, which this report reads.
func wsResumeWords(row *wsAgentRow, rep wsAgentReport) string {
	brief := "To go on, brief a new tile agent with what matters from this report (tile_agent_brief, then tile_agent_start) — don't offer your person to continue this one."
	switch r := rep.Resume; {
	case row.Status == "stopped": // (xbind said a restart ended it: it keeps no record a resume reopens — tile_agent_start refuses it)
		return "It can't be continued where it stopped: xbin has no record of its session to reopen. " + brief
	case !rep.Ended && row.Status == "failed":
		// still in xbind's directory (a turn that failed leaves its session open): a resume reopens only a
		// session that ended — xbind answers one that is open "no such past session"
		return fmt.Sprintf("Its session is still open in xbin (its last turn failed): a resume reopens only an ended session. %s Your person can also send it on from %s's Agent tab; or brief a new tile agent with what matters from this report.", wsFailedNext(row), row.Tile)
	case r != nil && !r.Loadable:
		return "It can't be continued where it stopped: its coding agent can't reopen a session. xbin keeps its transcript (this report). " + brief
	case r != nil && r.Gone != "":
		return "It can't be continued where it stopped — xbin says: «" + clip(wsPlain(r.Gone), 600) + "». xbin keeps its transcript (this report). " + brief
	}
	return fmt.Sprintf("tile_agent_start {\"resume\": \"#%d\"} continues it where it stopped (your person is asked).", row.ID)
}
