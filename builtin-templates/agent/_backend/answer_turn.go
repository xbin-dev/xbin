// answer_turn.go — a run whose answer must fit a schema (Config.Answer,
// D411): how it is asked for, taken, and sent back.
//
// An ordinary child is given a finish whose result IS the schema, so the
// provider helps it to the form; a fork's tools are its parent's to the
// byte (D410), so it is asked in its directive for JSON alone and its text
// is read as one. Either way the engine checks: an answer that doesn't fit
// goes back with what is wrong, at most answerFixes times, and then the run
// ends without one ("incomplete"), which its workflow reads as null.
package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// answerFixes is how often an answer is sent back.
const answerFixes = 2

const answerContract = "\n\nYour answer is structured: give it by calling finish, with result filled in as its schema says. " +
	"A plain reply is not taken as your answer, and nothing you write beside it is read."

// answerDirective is what a fork is asked, at the end of its directive.
func answerDirective(schema json.RawMessage) string {
	return "\n\nYour answer is read by a program: end with one reply that is JSON alone, without a sentence or a code fence around it, that fits this JSON Schema:\n" + string(schema)
}

// finishSpecFor is a run's finish: the schema's, for one that has one. (A
// fork's tools are rendered with the config of the run it was forked from:
// its own schema is never in them.)
func finishSpecFor(cfg Config, depth int) toolSpec {
	spec := finishSpec(depth)
	if len(cfg.Answer) == 0 {
		return spec
	}
	var schema map[string]any
	if json.Unmarshal(cfg.Answer, &schema) != nil {
		return spec
	}
	spec.Function.Description = "End your run and deliver its result: result is your whole answer, in the form its schema gives. Nothing else you write is delivered."
	spec.Function.Parameters = obj([]string{"result"}, map[string]any{"result": schema})
	return spec
}

// structuredFinish: this finish's result has a form to check, or is one: a
// fork of a run with a schema finishes as that run would, with JSON.
func structuredFinish(cfg Config, tc toolCall) bool {
	if len(cfg.Answer) > 0 {
		return true
	}
	switch decodeArgs(tc.Function.Arguments)["result"].(type) {
	case nil, string:
		return false
	}
	return true
}

// finishAnswer is finish with a structured result. True: the run ended;
// false: it was sent back and the turn goes on.
func (e *Engine) finishAnswer(ts *turnState, tc toolCall, rest []toolCall) bool {
	args, _ := callArgs(tc, ts.own)
	text, _ := args["result"].(string)
	if v, has := args["result"]; has {
		if _, isText := v.(string); !isText {
			text = jsonText(v)
		}
	}
	answer, faults := text, []string(nil)
	if len(ts.cfg.Answer) > 0 {
		answer, faults = structuredAnswer(ts.cfg.Answer, text)
	}
	if len(faults) > 0 && ts.cfg.Fork != nil { // the parent's finish asks for a status line: its JSON is in the reply beside it
		if said, bad := structuredAnswer(ts.cfg.Answer, e.db.lastAssistant(ts.run.ID)); len(bad) == 0 {
			answer, faults = said, nil
		}
	}
	if s, ok := args["result"].(string); ok && len(faults) > 0 && ts.cfg.Fork == nil {
		if said, bad := structuredAnswer(ts.cfg.Answer, jsonText(s)); len(bad) == 0 { // the schema is a text's
			answer, faults = said, nil
		}
	}
	over := false
	_ = e.fenced(func(t *DB) error {
		if len(faults) == 0 {
			e.settleCall(t, ts, tc, "finished")
			e.notExecuted(t, ts, rest, "the run finished")
			e.demoteStep(t, ts, "the run finished")
			over = true
			return e.endTurnTx(t, ts, endFinished, answer)
		}
		again := t.answerFixesLeft(ts.run.ID)
		e.settleCall(t, ts, tc, "error: "+faultWords(faults))
		e.notExecuted(t, ts, rest, "finish was sent back")
		if again {
			e.noteAnswerFix(t, ts, faults)
			return nil
		}
		over = true
		e.demoteStep(t, ts, "the run ended")
		return e.endTurnTx(t, ts, endCap, noAnswerWords(faults))
	})
	return over
}

// endAnswer is endTurnIfQuiet for a turn that ended in a plain reply: a run
// with an answer to fit is sent back unless the reply is one (false: the
// turn goes on).
func (e *Engine) endAnswer(ts *turnState, text string) bool {
	if len(ts.cfg.Answer) == 0 {
		return e.endTurnIfQuiet(ts, text)
	}
	answer, faults := structuredAnswer(ts.cfg.Answer, text)
	if len(faults) == 0 {
		return e.endTurnIfQuiet(ts, answer)
	}
	how := "Reply with the JSON alone."
	if ts.cfg.Fork == nil {
		how = "Call finish with it in result."
	}
	over := false
	_ = e.fenced(func(t *DB) error {
		if !t.answerFixesLeft(ts.run.ID) {
			over = true
			return e.endTurnTx(t, ts, endCap, noAnswerWords(faults))
		}
		m := &Message{RunID: ts.run.ID, Role: "user", Content: "[your answer was not taken]\n" + faultWords(faults) + "\n" + how}
		if _, err := t.addMessage(m); err != nil {
			return err
		}
		e.emitMessage(t, ts.root, m)
		e.noteAnswerFix(t, ts, faults)
		return nil
	})
	return over
}

// stepAnswerFix is the journal's line for an answer sent back: what counts
// them, across restarts.
const stepAnswerFix = "answer_fix"

func (d *DB) answerFixesLeft(run int64) bool {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM steps WHERE run_id=? AND kind=?`, run, stepAnswerFix).Scan(&n)
	return n < answerFixes
}

func (e *Engine) noteAnswerFix(t *DB, ts *turnState, faults []string) {
	e.emitStep(t, ts.root, t.journal(ts.run.ID, stepAnswerFix, map[string]any{"faults": faults}))
}

func faultWords(faults []string) string {
	return "it does not fit its schema: " + strings.Join(faults, "; ")
}

func noAnswerWords(faults []string) string {
	return fmt.Sprintf("no answer that fits its schema after %d corrections: %s", answerFixes, clip(strings.Join(faults, "; "), 600))
}
