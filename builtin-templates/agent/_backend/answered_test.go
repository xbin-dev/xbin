package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// What sub-agents had answered when a turn stopped before the agent had
// (answered.go): said at its end, a click away, and there for "go on".

func answeredNotes(t *testing.T, db *DB, run int64) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, d := range stepsOf(t, db, run, "note") {
		if strings.HasPrefix(str(d["text"]), "Answered before it stopped: ") {
			out = append(out, d)
		}
	}
	return out
}

// newRunHeld is a conversation at rest, with nothing sent yet: rules for it
// are set before its first message.
func newRunHeld(t *testing.T, ag *Agent, cfg Config) int64 {
	t.Helper()
	cfg.System = "test agent"
	cfg.Features = mergeFeatures(cfg.Features, map[string]bool{"streaming": false})
	r, err := ag.startRunOpts(runOpts{Title: "t", Cfg: cfg, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func linkLabelled(db *DB, parent int64, label string) *Link {
	for _, l := range db.queryLinks(`WHERE parent_id=? AND label=? ORDER BY id DESC`, parent, label) {
		return l
	}
	return nil
}

func callResult(db *DB, run int64, call string) string {
	_, content, _ := db.toolResultRow(run, call)
	return content
}

func refused402() (LLMReply, error) {
	return LLMReply{}, &llmFailed{err: errors.New(`llm-gw 402 Payment Required: {"error":{"code":"insufficient_quota","message":"nothing left"}}`), Status: 402}
}

// The audit's end: one sub-agent has answered and was read, one has answered
// and wasn't, one fails, and the conversation's own call is refused.
func TestCutTurnSaysWhatWasAnswered(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(taskIs("stores"), say("Six findings: the first is boundNotices.")).once()
	f.on(taskIs("helpers"), say("Two findings.")).block("helpers").once()
	f.on(taskIs("charts"), callTools(tc("l", "note", `{"text":"looking"}`))).once()
	f.on(taskIs("charts"), func(LLMRequest) (LLMReply, error) { return refused402() }).block("charts").once()
	id := newRunHeld(t, ag, Config{Subagents: true})
	f.on(forRun(id, lastUser("audit")), callTools(
		tc("s1", "subagent_spawn", `{"task":"stores","label":"stores"}`),
		tc("s2", "subagent_spawn", `{"task":"helpers","label":"helpers","wait":false}`),
		tc("s3", "subagent_spawn", `{"task":"charts","label":"charts","wait":false}`))).once()
	// (reads the first one's answer, and goes on)
	f.on(forRun(id, lastIs("tool", "")), func(LLMRequest) (LLMReply, error) { return refused402() }).block("main").once()
	send(t, ag, id, "audit")
	waitFor(t, "its next call", func() bool { return purposeCalls(f, id, "turn") == 2 })
	f.release("helpers")
	kid := func(label string) *Link { return linkLabelled(db, id, label) }
	waitFor(t, "the second answer", func() bool { l := kid("helpers"); return l != nil && l.State == linkDone })
	f.release("main")
	waitStatus(t, db, id, statusError)

	errs := stepsOf(t, db, id, "error")
	if len(errs) != 1 || strings.Contains(str(errs[0]["error"]), "{") || !strings.Contains(str(errs[0]["error"]), "is used up. The provider says: nothing left") ||
		!strings.Contains(str(errs[0]["more"]), "insufficient_quota") {
		t.Fatalf("the error: %v", errs)
	}
	notes := answeredNotes(t, db, id)
	if len(notes) != 1 || notes[0]["text"] != "Answered before it stopped: stores, helpers" ||
		!strings.Contains(str(notes[0]["more"]), "### stores\n\nSix findings: the first is boundNotices.") || !strings.Contains(str(notes[0]["more"]), "### helpers\n\nTwo findings.") {
		t.Fatalf("the note: %v", notes)
	}
	f.release("charts")
	waitFor(t, "the third to fail", func() bool { return kid("charts").State == linkError })
	waitQuiet(t, ag)
	if n := answeredNotes(t, db, id); len(n) != 1 {
		t.Fatalf("a failure is no answer: %v", n)
	}

	// "go on": the next prompt has all three, once, and how the failed one is set on again
	f.on(forRun(id, lastUser("go on")), say("Here is what they found."))
	f.on(forRun(id, nil), say("Here is what they found."))
	send(t, ag, id, "go on")
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "Here is what they found.") })
	calls := f.callsFor(id)
	all := ""
	for _, m := range calls[len(calls)-1].Msgs {
		all += asText(m.Content) + "\n"
	}
	charts := kid("charts").ChildID
	for want, n := range map[string]int{"Six findings: the first is boundNotices.": 1, "Two findings.": 1, "(failed) ---": 1,
		fmt.Sprintf(`its work so far is kept: subagent_message {"id": %d} sets it on from there`, charts): 1} {
		if got := strings.Count(all, want); got != n {
			t.Errorf("the next prompt has %q %d times, want %d:\n%s", want, got, n, all)
		}
	}
	if kids := children(db, id); len(kids) != 3 {
		t.Errorf("%d sub-agents: work was done again", len(kids))
	}
	// told now: a later failure doesn't list them again
	f.mu.Lock()
	f.rules = nil
	f.mu.Unlock()
	f.on(forRun(id, nil), func(LLMRequest) (LLMReply, error) { return refused402() })
	send(t, ag, id, "and now?")
	waitFor(t, "the second error", func() bool { return len(stepsOf(t, db, id, "error")) == 2 })
	if n := answeredNotes(t, db, id); len(n) != 1 {
		t.Errorf("said again: %v", n)
	}
}

// One that answers after the conversation had stopped is said when it does:
// nothing starts the conversation for it.
func TestAnswerAfterTheTurnStopped(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(taskIs("slow"), say("SLOW ANSWER")).block("slow").once()
	id := newRunHeld(t, ag, Config{Subagents: true})
	f.on(forRun(id, lastUser("go")), callTools(tc("s1", "subagent_spawn", `{"task":"slow","label":"slow one","wait":false}`))).once()
	f.on(forRun(id, nil), func(LLMRequest) (LLMReply, error) { return refused402() })
	send(t, ag, id, "go")
	waitStatus(t, db, id, statusError)
	if n := answeredNotes(t, db, id); len(n) != 0 {
		t.Fatalf("before it answered: %v", n)
	}
	f.release("slow")
	waitFor(t, "the note", func() bool { return len(answeredNotes(t, db, id)) == 1 })
	if n := answeredNotes(t, db, id)[0]; n["text"] != "Answered before it stopped: slow one" || !strings.Contains(str(n["more"]), "SLOW ANSWER") {
		t.Fatalf("the note: %v", n)
	}
	waitQuiet(t, ag)
	if statusOf(db, id) != statusError {
		t.Fatal("the answer started the conversation again")
	}
}

// Stop while two are waited for and one has answered: its answer goes into
// its call, not "(interrupted)", and the person sees it.
func TestStopKeepsAnAnswerWaitedFor(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	f.on(taskIs("quick"), say("QUICK ANSWER")).once()
	f.on(taskIs("slow"), say("never")).block("slow")
	defer f.release("slow")
	id := newRunHeld(t, ag, Config{Subagents: true})
	f.on(forRun(id, lastUser("go")), callTools(
		tc("s1", "subagent_spawn", `{"task":"quick","label":"quick one"}`), tc("s2", "subagent_spawn", `{"task":"slow","label":"slow one"}`))).once()
	send(t, ag, id, "go")
	waitFor(t, "the first answer", func() bool { l := linkLabelled(db, id, "quick one"); return l != nil && l.State == linkDone })
	if w := serve(handleInterrupt, "POST", "/runs/x/interrupt", id, nil, ""); w.Code != 200 {
		t.Fatalf("interrupt: %d %s", w.Code, w.Body)
	}
	waitStatus(t, db, id, statusIdle)
	if got := callResult(db, id, "s1"); !strings.Contains(got, "QUICK ANSWER") {
		t.Errorf("the answered call: %q", got)
	}
	if got := callResult(db, id, "s2"); !strings.Contains(got, "interrupted") {
		t.Errorf("the other: %q", got)
	}
	if n := answeredNotes(t, db, id); len(n) != 1 || n[0]["text"] != "Answered before it stopped: quick one" {
		t.Errorf("the note: %v", n)
	}
}
