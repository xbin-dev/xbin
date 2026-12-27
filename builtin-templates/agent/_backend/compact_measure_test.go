package main

// covers compact_measure.go — what a compaction's line promises is what the
// provider then counts: afterTokens against the next call, less its new
// message, for a provider that leaves earlier turns' reasoning out of its
// count and for one that counts it, with opaque and plain reasoning, tool
// calls, a second compaction and masked outputs; and that the step says the
// provider's own figure once that call is answered.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
)

// countingProvider counts a request as a provider does: its own tokens (3.4
// characters each, not the estimate's four), 9 000 of instructions and tools
// the agent's estimate doesn't know of, and the reasoning sent back — all of
// it, or (drops) only what came after the last message of a person's.
func countingProvider(r LLMRequest, drops bool) int {
	chars, lastUser := 0, 0
	for i, m := range r.Msgs {
		if m.Role == "user" {
			lastUser = i
		}
	}
	for i, m := range r.Msgs {
		chars += len(asText(m.Content))
		for _, c := range m.ToolCalls {
			chars += len(c.Function.Name) + len(c.Function.Arguments)
		}
		if m.Replay != nil && (!drops || i > lastUser) {
			chars += len(m.Replay.Reasoning) // the thought itself: opaque blocks are JSON around it
		}
	}
	return 9000 + int(float64(chars)/3.4)
}

func measuredRun(t *testing.T, drops, opaque bool) (*Agent, *fakeLLM, int64) {
	t.Helper()
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	thought := strings.Repeat("Let me think about what the ledger says and which of the lines disagree. ", 60) // ~4 400 characters
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY: "+strings.Repeat("the ledger was read and the totals agree. ", 25)))
	f.on(func(r LLMRequest) bool { return r.Purpose == "turn" }, func(r LLMRequest) (LLMReply, error) {
		rep := LLMReply{Wire: "chat", Model: r.Model, Reasoning: thought, ReplayField: "reasoning_content", Via: "p", Usage: usageBlock{PromptTokens: countingProvider(r, drops), CompletionTokens: 900}}
		if opaque {
			rep.ReplayField, rep.ReasoningRaw = "", json.RawMessage(mustJSON([]map[string]string{{"type": "reasoning.text", "format": "unknown", "text": thought, "signature": strings.Repeat("c2lnbmF0dXJl", 150)}}))
		}
		last := r.Msgs[len(r.Msgs)-1]
		if last.Role == "user" && strings.Contains(asText(last.Content), "look") { // two calls, then the answer
			rep.Msg = wireMsg{Role: "assistant", ToolCalls: []toolCall{tc(fmt.Sprintf("k%d", len(r.Msgs)), "memory_set", mustJSON(map[string]string{"key": "ref", "value": strings.Repeat("row 17 of the export. ", 60)})),
				tc(fmt.Sprintf("g%d", len(r.Msgs)), "memory_get", `{"key":"ref"}`)}}
			return rep, nil
		}
		rep.Msg = wireMsg{Role: "assistant", Content: "Answer. " + strings.Repeat("The totals of March agree with the bank's export. ", 24)}
		return rep, nil
	})
	// (its instructions are the transcript's first row, folded with the rest and sent on all the same: a real run's
	// line promised 4 700 tokens that were never freed)
	id := newRun(t, ag, Config{TokenBudget: 400000, System: strings.Repeat("You keep the books of a small shop, and say where a figure is from. ", 280)}, "look at the ledger")
	waitStatus(t, db, id, statusIdle)
	return ag, f, id
}

func (d *DB) lastCount(t *testing.T, run int64) int {
	t.Helper()
	r, err := d.getRun(run)
	if err != nil {
		t.Fatal(err)
	}
	return r.LastPromptTokens
}

func TestCompactionSaysWhatTheProviderCounts(t *testing.T) {
	for _, drops := range []bool{true, false} {
		for _, opaque := range []bool{true, false} {
			t.Run(fmt.Sprintf("drops=%v,opaque=%v", drops, opaque), func(t *testing.T) {
				ag, f, id := measuredRun(t, drops, opaque)
				db := ag.db
				turn := func(text string) {
					t.Helper()
					n := purposeCalls(f, id, "turn")
					send(t, ag, id, text)
					waitFor(t, "an answer", func() bool { return purposeCalls(f, id, "turn") > n && restingNow(db, id) })
					waitQuiet(t, ag)
				}
				for i := range 8 {
					turn(fmt.Sprintf("look at page %d", i))
				}
				for round := range 3 { // the second and third over an earlier summary
					before := db.lastCount(t, id)
					if w := serve(handleCompact, "POST", fmt.Sprintf("/runs/%d/compact", id), id, nil, ""); w.Code != 200 {
						t.Fatal(w.Code, w.Body)
					}
					waitQuiet(t, ag)
					steps := stepsOf(t, db, id, "compaction")
					said := int(steps[len(steps)-1]["afterTokens"].(float64))
					msg := "and the next one, in a word?"
					turn(msg)
					next := db.lastCount(t, id) - int(float64(len(msg))/3.4)
					// once that call is answered the step has the provider's own figure
					steps = stepsOf(t, db, id, "compaction")
					if now := int(steps[len(steps)-1]["afterTokens"].(float64)); math.Abs(float64(now-next)) > 20 {
						t.Errorf("round %d: the step still says %d, the provider counted %d", round, now, next)
					}
					off := math.Abs(float64(said-next)) / float64(next)
					t.Logf("round %d: %d → said %d, the provider counted %d (%.1f%% off)", round, before, said, next, off*100)
					if off > 0.10 {
						t.Errorf("round %d: the line said %d, the provider counted %d", round, said, next)
					}
					for i := range 7 { // more than keepObsSteps: old outputs are masked
						turn(fmt.Sprintf("look at page %d again", i))
					}
				}
				var masked int
				if _ = db.q.QueryRow(`SELECT count(*) FROM messages WHERE run_id=? AND masked=1`, id).Scan(&masked); masked == 0 {
					t.Fatal("no output was masked: the measure was not tried with one")
				}
				// undone: what it says the whole comes to is what the next call is counted at
				v := viewUndo(t, id)
				if code, out := undoCall(t, id, v.Step); code != 200 {
					t.Fatal(code, out)
				}
				waitQuiet(t, ag)
				turn("and now, in a word?")
				if next := db.lastCount(t, id); math.Abs(float64(v.Tokens-next))/float64(next) > 0.10 {
					t.Errorf("the undo said %d, the provider counted %d", v.Tokens, next)
				} else {
					t.Logf("undone: said %d, the provider counted %d", v.Tokens, next)
				}
			})
		}
	}
}

// In the middle of a long turn, compacted for its budget: the reasoning of
// the turn that goes on is counted by both kinds of provider. What is said at
// the compaction, and then what the call right after it is counted at, are
// the step's two events.
func TestCompactionMidTurnSaysWhatTheProviderCounts(t *testing.T) {
	for _, drops := range []bool{true, false} {
		t.Run(fmt.Sprintf("drops=%v", drops), func(t *testing.T) {
			ag, f, id := measuredRun(t, drops, false)
			db := ag.db
			sub, _, _ := ag.eng.hub.subscribe(id, ag.eng.hub.now(), who{kind: whoUser, user: "alice"})
			defer ag.eng.hub.unsubscribe(sub)
			var n atomic.Int32 // (its calls: the compaction folds the message that asked for them)
			f.mu.Lock()
			f.rules = append([]*fakeRule{{match: func(r LLMRequest) bool { return r.Purpose == "turn" && n.Load() < 24 }, reply: func(r LLMRequest) (LLMReply, error) {
				k := n.Add(1)
				return LLMReply{Wire: "chat", Model: r.Model, Reasoning: strings.Repeat("Next page, then compare it with the one before. ", 40), ReplayField: "reasoning_content", Via: "p", Usage: usageBlock{PromptTokens: countingProvider(r, drops), CompletionTokens: 500},
					Msg: wireMsg{Role: "assistant", ToolCalls: []toolCall{tc(fmt.Sprintf("long%d", k), "memory_get", `{"key":"ref"}`), tc(fmt.Sprintf("more%d", k), "memory_get", `{"key":"ref"}`)}}}, nil
			}}}, f.rules...)
			f.mu.Unlock()
			if _, err := db.q.Exec(`UPDATE runs SET config=json_set(config, '$.tokenBudget', 29000) WHERE id=?`, id); err != nil {
				t.Fatal(err)
			}
			send(t, ag, id, "the long job")
			waitForOr(t, "the long turn", func() bool { return n.Load() >= 24 && restingNow(db, id) }, func() string {
				return fmt.Sprintf("%d calls, %s, errors %v, notes %v", n.Load(), statusOf(db, id), stepsOf(t, db, id, "error"), stepsOf(t, db, id, "note"))
			})
			waitQuiet(t, ag)
			said := map[int64][]int{}
			for _, ev := range sub.drain() {
				if st, _ := ev.Data.(*Step); ev.Type == evStep && st != nil && st.Kind == "compaction" {
					var c contextCut
					_ = json.Unmarshal([]byte(st.Detail), &c)
					said[st.ID] = append(said[st.ID], c.After)
				}
			}
			if len(said) == 0 {
				t.Fatal("no compaction in the turn")
			}
			corrected := 0
			for id, x := range said {
				if len(x) == 1 {
					continue // said exactly: nothing to correct, so not sent again
				}
				corrected++
				if len(x) != 2 {
					t.Fatalf("step %d was sent %d time(s): %v", id, len(x), x)
				}
				off := math.Abs(float64(x[0]-x[1])) / float64(x[1])
				t.Logf("said %d, the provider counted %d (%.1f%% off)", x[0], x[1], off*100)
				if off > 0.10 {
					t.Errorf("step %d said %d, the provider counted %d", id, x[0], x[1])
				}
			}
			if corrected == 0 {
				t.Fatalf("no figure was corrected by the call after it: %v", said)
			}
		})
	}
}
