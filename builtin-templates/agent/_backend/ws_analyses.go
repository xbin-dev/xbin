// ws_analyses.go — an analysis of a workspace conversation (D365; the
// coordinator's rule, not yet confirmed by the owner). It is that
// conversation's text going to a model, so it goes the way the
// conversation's own calls go: under its agent session (wsSessionOfCall
// resolves every run of the analysis to it, and the hooks then apply as to
// the conversation's own calls), on its model alone (analysisModels), with a
// live handle that holds what the conversation holds before it starts
// (wsAnalysisReady), and failure words for an analysis rather than a chat's
// (analysisStopWords).
package main

import (
	"context"
	"errors"
	"net/http"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/llm"
)

// wsAnalysisReady readies, before an analysis of root starts, the session
// its calls will run under — as the conversation's next turn would: a
// handle xbind no longer knows (or none) is opened again by wsWith, holding
// what the conversation holds before anything uses it (wsReopen), and
// xbind's record of a live one gets what it lacks (wsTopUp). nil: it may
// start. A held conversation is refused in its held words, an agent whose
// switch is off in the switch's: nothing of it may go to its model now.
func wsAnalysisReady(ctx context.Context, root int64) *traceErr {
	run, err := agent.db.getRun(root)
	if err != nil {
		return traceRefuse("not_found", "no such conversation")
	}
	s := agent.wsSessionOfText(run)
	if s == nil {
		return traceRefuse("forbidden", "this conversation is no workspace-agent session of yours: an analysis of it has no session to run under")
	}
	var h wsHandle
	err = agent.wsWith(ctx, s, func(sid string) (err error) { h, err = wsX.Session(ctx, sid); return })
	if err == nil {
		err = agent.wsTopUp(ctx, s, h.ID, h.Tainted)
	}
	var he *wsHeldError
	var de *xbin.DelegateError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &he):
		return traceRefuse("forbidden", "%s", he.Error())
	case errors.As(err, &de) && wsOffCodes[de.Refusal]:
		return traceRefuse("forbidden", "%s", wsOff{Code: de.Refusal, Says: de.Message}.turnWords())
	}
	return traceRefuse("unavailable", "the conversation's session at xbin could not be made ready, so the analysis did not start: %v", err)
}

// analysisStopWords is what an analysis's run says when it stops on err,
// in place of words (llmStopWords: a chat's, which tell its person to write
// again, and an admin to change the connector) when xbind's model connector
// refused the call by its rule (403 xbin_llm_policy): the connector's
// reason once, and what to do. Any other failure: words as they are.
//
// A call refused with "no such agent session" — the handle went while the
// analysis ran — is not made again: a conversation's turn has nothing for
// it either (it stops; its next turn's prompt reads the handle again,
// wsRefresh), and the analysis says to start it again, which opens a new
// one first (wsAnalysisReady).
func analysisStopWords(err error, words string) string {
	var f *llmFailed
	if !errors.As(err, &f) || f.Status != http.StatusForbidden {
		return words
	}
	_, body, _ := strings.Cut(err.Error(), ": ")
	e, ok := llm.ParseError([]byte(body))
	if !ok || e.Code != "xbin_llm_policy" {
		return words
	}
	todo := "An analysis runs under its conversation's session, on its model: start it again once the conversation's own calls are allowed."
	switch why := e.Message; {
	case strings.HasPrefix(why, "this person's workspace agent is off"):
		todo = "Start the analysis again once your agent is on."
	case strings.HasPrefix(why, "no such agent session"):
		todo = "The conversation's session at xbin ended while the analysis ran: start the analysis again, which opens a new one first."
	}
	return "xbin's model connector refused the analysis's call: " + strings.TrimSuffix(strings.TrimSpace(e.Message), ".") + ". " + todo
}
