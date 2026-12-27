// trace_recon.go — a call from before capture, best effort (D354): its
// request re-assembled from what the store holds now — the run's prompt
// as snapshotted in its config, the task ledger, the rule, the date the
// call's time gives, the notes as they are, the summary in force then, and
// the messages before the answer it became, on the wire and model its
// journal step names — and said to be reconstructed, with each way it may
// differ from what was sent (Request.drift). Its parts are held in this
// process for a while (reconParts) so parts and body can serve them.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"
)

// reconDrift: how a reconstructed request may differ from what was sent.
var reconDrift = []traceDrift{
	{Code: "prompt.build", Text: "the base prompt as the run's configuration holds it now; a coordinator's is worded by this build"},
	{Code: "live.now", Text: "the sandbox, project and workspace blocks are left out: they were live state then"},
	{Code: "notes.now", Text: "the notes as they are now"},
	{Code: "skills.now", Text: "the skills list is left out"},
	{Code: "task.flags", Text: "the task block as the ledger stands now"},
	{Code: "mask.approx", Text: "tool results as stored: which were masked as stubs then is not known"},
	{Code: "rows.rewritten", Text: "messages a repair moved or rewrote since are as they are now"},
	{Code: "image.gone", Text: "images the messages carried are left out"},
	{Code: "reminder.now", Text: "the reminder closing the last message is left out"},
	{Code: "date.derived", Text: "the date is derived from the call's time"},
	{Code: "tools.now", Text: "the tool list is left out: it was not kept"},
	{Code: "encoding.memo", Text: "the wire and the reasoning sent back as remembered now"},
	{Code: "resend.hidden", Text: "transport retries and resends were not recorded"},
}

// reconParts holds reconstructed parts' bytes by hash (bounded), so the
// parts and body reads can serve what a call read built.
var reconParts struct {
	mu    sync.Mutex
	m     map[[32]byte]reconPart
	bytes int
}

type reconPart struct {
	raw       []byte
	kind, enc string
	src       *traceProv
}

const reconPartsMax = 32 << 20

func holdReconParts(tb *traceBody) {
	reconParts.mu.Lock()
	defer reconParts.mu.Unlock()
	if reconParts.m == nil || reconParts.bytes > reconPartsMax {
		reconParts.m, reconParts.bytes = map[[32]byte]reconPart{}, 0
	}
	for _, e := range tb.ents {
		if !e.isPart {
			continue
		}
		raw := tb.b[e.off : e.off+e.n]
		h := sha256.Sum256(raw)
		if _, ok := reconParts.m[h]; ok {
			continue
		}
		reconParts.m[h] = reconPart{raw: append([]byte(nil), raw...), kind: e.info.kind, enc: e.info.enc, src: e.info.src}
		reconParts.bytes += len(raw)
	}
}

func heldReconPart(h []byte) (reconPart, bool) {
	var k [32]byte
	if len(h) != 32 {
		return reconPart{}, false
	}
	copy(k[:], h)
	reconParts.mu.Lock()
	defer reconParts.mu.Unlock()
	p, ok := reconParts.m[k]
	return p, ok
}

// reconBody re-assembles a call from before capture.
func (s *traceSource) reconBody(t *traceTraj, c *traceCallRec, v callVals) (*traceBody, *traceErr) {
	run := t.byID[c.step.RunID]
	if run == nil {
		return nil, traceRefuse("not_found", "the call's run is gone")
	}
	cfg, _ := s.db.runConfig(run.ID)
	all, err := s.db.messages(run.ID, false)
	if err != nil {
		return nil, traceRefuse("bad_request", "reading the transcript: %v", err)
	}
	// the answer this call became: the run's k-th assistant message for its
	// k-th llm_call step (recordAssistant writes the two together)
	k := 0
	for _, st := range s.llmSteps(t) {
		if st.RunID != run.ID {
			continue
		}
		if st.ID == c.step.ID {
			break
		}
		k++
	}
	answer := -1
	seen := 0
	from := forkTrace{fork: cfg.Fork, rows: s.db.forkOrigins(cfg.Fork)}
	for i, m := range all {
		if m.Role != "assistant" || cfg.Fork != nil && m.Seq <= cfg.Fork.Seq { // (a fork's calls wrote none of its source's)
			continue
		}
		if seen == k {
			answer = i
			break
		}
		seen++
	}
	if answer < 0 {
		answer = len(all)
	}
	callAt := time.Unix(c.step.Created, 0)
	var sys sysSecs
	sys.add("sys.base", &traceProv{Kind: "config", Name: "system"}, cfg.System)
	asks, _ := s.db.asks(run.ID)
	var before []*Ask
	for _, a := range asks {
		if answer >= len(all) || a.MsgID < all[answer].ID {
			before = append(before, a)
		}
	}
	sys.add("sys.task", from.askProv(before), ownTagSafe(taskBlock(before)))
	sys.add("sys.rule", goProv("reminderRule"), "\n\n"+reminderRule)
	sys.add("sys.date", goProv("traceDateLine"), traceDateLine(callAt))
	if mem, err := s.db.memory(run.ID); err == nil {
		sys.add("sys.notes", &traceProv{Kind: "memory", Name: "notes"}, ownTagSafe(notesBlock(mem)))
	}
	sumID, summary := s.db.summaryRow(run.ID, c.step.Created)
	if summary != "" {
		sys.add("sys.summary", &traceProv{Kind: "summary", ID: itoa(sumID)}, traceSummaryHead+ownTagSafe(summary))
	}
	upto, undone := s.summaryUpto(sumID) // (undone since: what it folded is live again)
	msgs := []wireMsg{{Role: "system", Content: sys.b.String(), trace: &msgTrace{kind: "sys.base", src: &traceProv{Kind: "config", Name: "system"}, secs: sys.secs}}}
	for _, m := range all[:answer] {
		if m.Role == "system" || summary != "" && m.Seq <= upto && (m.Compacted || undone) {
			continue
		}
		var content any = m.Content
		if m.Role == "user" {
			content = contentValue(m.Content)
		}
		wm := wireMsg{Role: m.Role, Content: ownTagSafeContent(content), Name: m.Name, ToolCallID: m.ToolCallID, trace: from.msgTrace(m, false)}
		if m.ToolCalls != "" {
			_ = json.Unmarshal([]byte(m.ToolCalls), &wm.ToolCalls)
		}
		msgs = append(msgs, wm)
	}
	req := LLMRequest{Model: v.model, Msgs: msgs, Stream: cfg.feature("streaming"), ReasoningEffort: v.effort}
	var tb *traceBody
	if v.wire == "responses" {
		tb, err = responsesCodec{}.build(req)
	} else {
		tb, err = chatCodec{}.build(req)
	}
	if err != nil {
		return nil, traceRefuse("bad_request", "re-assembling call %d: %v", c.n, err)
	}
	holdReconParts(tb)
	return tb, nil
}

// summaryUpto is the last message seq a summary folded, and whether it was
// undone (undo_compact.go).
func (s *traceSource) summaryUpto(id int64) (upto int, undone bool) {
	_ = s.db.q.QueryRow(`SELECT upto_seq, undone<>0 FROM summaries WHERE id=?`, id).Scan(&upto, &undone)
	return upto, undone
}

// reconRequest is a reconstructed call's Request, its recipe from from.
func (s *traceSource) reconRequest(t *traceTraj, c *traceCallRec, v callVals, from int) (map[string]any, *traceErr) {
	tb, terr := s.reconBody(t, c, v)
	if terr != nil {
		return nil, terr
	}
	ents := bodyEnts(tb)
	if from > len(ents) {
		return nil, traceRefuse("bad_request", "the recipe has %d entries", len(ents))
	}
	page, next, parts, litTok := pageRecipe(ents, from, v.usage.In, len(tb.b))
	sum := sha256.Sum256(tb.b)
	path := "/v1/chat/completions"
	if v.wire == "responses" {
		path = "/v1/responses"
	}
	return map[string]any{"truth": "reconstructed", "wire": v.wire, "path": path, "bodySha256": hexB(sum[:]), "bodyLen": len(tb.b),
		"parts": parts, "litTokens": litTok, "recipe": page, "from": from, "next": next, "total": len(ents), "drift": reconDrift}, nil
}
