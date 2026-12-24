package main

// ws_real_fold_test.go — the summarizer against a real model, on a saved
// conversation (D329, round three): does a summary still call open what the
// turns kept after it answered? The conversation is a transcript as
// hack/ui-harness/passes/journeyrealmore-lib.js writes one ("[N] PERSON: …",
// "[N] ASSISTANT: …" with "  → tool {args}" lines, "[N]   ← tool: …",
// "[N] XBIN: …"), rebuilt as a workspace conversation in the fake xbind's
// fixture and folded up to a message, as the real run's idle compaction did
// — the summarizer's input made by the backend's own code (taskBlock,
// foldText, foldStatus), its call the real model's.
//
// Skipped unless XBIN_REAL_LLM_BASE and XBIN_REAL_FOLD_FIXTURE are set:
//
//	XBIN_REAL_LLM_BASE / _MODEL / _KEYFILE   the endpoint, the model, the key's file
//	XBIN_REAL_FOLD_FIXTURE   the transcript
//	XBIN_REAL_FOLD_KEEP      the first message kept (default 56: round two's)
//	XBIN_REAL_FOLD_OPEN      a request the kept part answered (default 42)
//	XBIN_REAL_FOLD_REQUESTS  "<id>=<outcome>|…": the requests to the person the
//	                         conversation filed, with what came of each (default:
//	                         read from its workspace updates, "request N (…): …")
//	XBIN_REAL_FOLD_IDLE      "1": instead, one idle compaction of the whole
//	                         conversation (compactRun as after a rest: the newest
//	                         8000 tokens kept), its step and summary written out
//	XBIN_REAL_FOLD_RUNS      summaries with xbin's lines (default 5)
//	XBIN_REAL_FOLD_BASELINE  summaries without them, as before (default 0)
//	XBIN_REAL_OUT            where fold-summaries.md goes

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestWsRealSummaryKeptTail(t *testing.T) {
	base, model, keyFile, fixture := os.Getenv("XBIN_REAL_LLM_BASE"), os.Getenv("XBIN_REAL_LLM_MODEL"), os.Getenv("XBIN_REAL_LLM_KEYFILE"), os.Getenv("XBIN_REAL_FOLD_FIXTURE")
	if base == "" || fixture == "" {
		t.Skip("no XBIN_REAL_LLM_BASE / XBIN_REAL_FOLD_FIXTURE: the real summarizer loop is manual")
	}
	num := func(k string, def int) int {
		if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
			return n
		}
		return def
	}
	keep, open, runs, baseline := num("XBIN_REAL_FOLD_KEEP", 56), num("XBIN_REAL_FOLD_OPEN", 42), num("XBIN_REAL_FOLD_RUNS", 5), num("XBIN_REAL_FOLD_BASELINE", 0)
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("the key file: %v", err)
	}
	key := strings.TrimSpace(string(kb))
	real := &gatewayLLM{client: &http.Client{Transport: realKeyed{key}}, base: strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")}
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}

	fx := newWsFix(t)
	s := fx.main(t)
	db := fx.ag.db
	head := regexp.MustCompile(`^\[(\d+)\] (PERSON|ASSISTANT|XBIN): ?(.*)$`)
	toolHead := regexp.MustCompile(`^\[(\d+)\]   ← ([a-z_]+): ?(.*)$`)
	callLine := regexp.MustCompile(`^  → ([a-z_]+) (.*)$`)
	type msg struct {
		seq        int
		role, name string
		text       []string
		calls      []toolCall
	}
	var msgs []*msg
	for _, line := range strings.Split(string(raw), "\n") {
		if m := head.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			role := map[string]string{"PERSON": "person", "ASSISTANT": "assistant", "XBIN": "xbin"}[m[2]]
			msgs = append(msgs, &msg{seq: n, role: role, text: []string{m[3]}})
			continue
		}
		if m := toolHead.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			msgs = append(msgs, &msg{seq: n, role: "tool", name: m[2], text: []string{m[3]}})
			continue
		}
		if len(msgs) == 0 {
			continue
		}
		cur := msgs[len(msgs)-1]
		if m := callLine.FindStringSubmatch(line); m != nil && cur.role == "assistant" {
			cur.calls = append(cur.calls, tc(fmt.Sprintf("c%d-%d", cur.seq, len(cur.calls)), m[1], m[2]))
			continue
		}
		cur.text = append(cur.text, line)
	}
	var pending []toolCall // the calls of the assistant message before, in order
	for _, m := range msgs {
		text := strings.TrimSpace(strings.Join(m.text, "\n"))
		row := &Message{RunID: s.Run, Content: text}
		switch m.role {
		case "person", "xbin":
			row.Role = "user"
		case "assistant":
			row.Role = "assistant"
			if len(m.calls) > 0 {
				row.ToolCalls = mustJSON(m.calls)
			}
			pending = m.calls
		case "tool":
			row.Role, row.Name = "tool", m.name
			for i, c := range pending {
				if c.Function.Name == m.name {
					row.ToolCallID = c.ID
					pending = append(pending[:i:i], pending[i+1:]...)
					break
				}
			}
		}
		if _, err := db.addMessage(row); err != nil {
			t.Fatal(err)
		}
		if row.Seq != m.seq {
			t.Fatalf("message [%d] landed at #%d: the fixture's numbering must hold", m.seq, row.Seq)
		}
		if m.role == "person" {
			if err := db.recordAsk(row, "human", "ada"); err != nil {
				t.Fatal(err)
			}
		}
	}
	reqs, titles := strings.Split(os.Getenv("XBIN_REAL_FOLD_REQUESTS"), "|"), map[string]string{}
	if os.Getenv("XBIN_REAL_FOLD_REQUESTS") == "" { // what the workspace updates said of each, the newest last
		upd := regexp.MustCompile(`^request (\d+) \((.+?)\): ((?:your person|approved|denied|Line|xbin|lapsed|withdrawn).*)$`)
		seen := map[string]string{}
		var order []string
		for _, m := range msgs {
			if m.role != "xbin" {
				continue
			}
			for _, l := range m.text {
				if u := upd.FindStringSubmatch(strings.TrimSpace(l)); u != nil {
					if _, ok := seen[u[1]]; !ok {
						order = append(order, u[1])
					}
					seen[u[1]], titles[u[1]] = u[3], u[2]
				}
			}
		}
		reqs = nil
		for _, id := range order {
			reqs = append(reqs, id+"="+seen[id])
		}
	}
	for _, r := range reqs {
		id, outcome, ok := strings.Cut(r, "=")
		if !ok {
			continue
		}
		if _, err := db.q.Exec(`INSERT INTO ws_requests (id, run_id, kind, ref, title, state, outcome, created_ms) VALUES (?, ?, 'session', ?, ?, 'used', ?, 0)`,
			id, s.Run, "ref-"+id, orStr(titles[id], "start a tile agent in apps/dice"), outcome); err != nil {
			t.Fatal(err)
		}
	}

	run, _ := db.getRun(s.Run)
	cfg, _ := db.runConfig(s.Run)
	f := fakeOf(fx.ag)
	var tokIn, tokOut int
	f.on(nil, func(req LLMRequest) (LLMReply, error) {
		req.Model, req.Wire, req.Stream = model, "chat", false
		rep, err := real.Chat(t.Context(), req, nil)
		tokIn += rep.Usage.PromptTokens
		tokOut += rep.Usage.CompletionTokens
		return rep, err
	})
	if os.Getenv("XBIN_REAL_FOLD_IDLE") == "1" {
		done := fx.ag.eng.compactRun(t.Context(), &turnState{run: run, cfg: cfg, root: run.ID}, compactHow{idleMs: 4 * 3600 * 1000})
		var detail string
		_ = db.q.QueryRow(`SELECT detail FROM steps WHERE run_id=? AND kind='compaction' ORDER BY id DESC LIMIT 1`, s.Run).Scan(&detail)
		run, _ = db.getRun(s.Run)
		var out strings.Builder
		fmt.Fprintf(&out, "# An idle compaction of the whole conversation (real model %s)\n\nskip: %q, folded %d tokens, error: %v\n\nstep: %s\n\ntokens in %d, out %d\n\n## The summary as stored\n\n%s\n", model, done.skip, done.folded, done.err, detail, tokIn, tokOut, run.Summary)
		kept := strings.ReplaceAll(out.String(), key, "[redacted-key]")
		if o := os.Getenv("XBIN_REAL_OUT"); o != "" {
			if err := os.WriteFile(filepath.Join(o, "fold-idle-main.md"), []byte(kept), 0o644); err != nil {
				t.Error(err)
			}
		}
		t.Logf("idle compaction: skip %q, folded %d, step %s; tokens in %d out %d", done.skip, done.folded, detail, tokIn, tokOut)
		return
	}
	live, _ := db.messages(s.Run, true)
	cut := -1
	for i, m := range live {
		if m.Seq == keep {
			cut = i
		}
	}
	if cut <= 0 {
		t.Fatalf("no message #%d to keep from", keep)
	}
	asks, _ := db.asks(s.Run)
	jobs := db.jobsByCall(s.Run, live)
	fold := foldText(live[:cut], asks, jobs, nil)
	status := fx.ag.eng.foldStatus(run, live, cut, asks)
	t.Logf("xbin's lines:\n%s", strings.Join(status, "\n"))

	// "#42 — in progress", "#42's survey is still underway": the request named, then words that leave it open
	openRE := regexp.MustCompile(`(?i)#` + strconv.Itoa(open) + `\b[^\n]{0,160}?(in progress|underway|ongoing|still (being|surveying|working|open|pending|running|to )|not (yet )?(answered|replied|done|finished|complete)|unanswered|awaiting|open thread|remains open|pending)`)
	var out strings.Builder
	fmt.Fprintf(&out, "# The summarizer on round two's second session, folded before #%d (real model %s)\n\n", keep, model)
	fmt.Fprintf(&out, "xbin's lines given to it (and written under each summary):\n\n%s\n\n", strings.Join(status, "\n"))
	calledOpen := map[bool]int{}
	for i := 0; i < runs+baseline; i++ {
		with := i < runs
		var st []string
		if with {
			st = status
		}
		summary, err := fx.ag.eng.summarizeErr(t.Context(), run, cfg, taskBlock(asks), "", fold, st)
		if err != nil {
			t.Fatalf("summary %d: %v", i+1, err)
		}
		hit := openRE.FindString(summary)
		if hit != "" {
			calledOpen[with]++
		}
		label := map[bool]string{true: "with xbin's lines", false: "without them (as before)"}[with]
		fmt.Fprintf(&out, "## Summary %d — %s — calls #%d open: %v\n\n", i+1, label, open, hit != "")
		if hit != "" {
			fmt.Fprintf(&out, "(matched: %q)\n\n", hit)
		}
		out.WriteString(summary + "\n\n")
	}
	fmt.Fprintf(&out, "With xbin's lines: %d of %d call #%d open. Without: %d of %d. Tokens in %d, out %d.\n", calledOpen[true], runs, open, calledOpen[false], baseline, tokIn, tokOut)
	kept := strings.ReplaceAll(out.String(), key, "[redacted-key]")
	if o := os.Getenv("XBIN_REAL_OUT"); o != "" {
		if err := os.WriteFile(filepath.Join(o, "fold-summaries.md"), []byte(kept), 0o644); err != nil {
			t.Error(err)
		}
	}
	t.Logf("with xbin's lines: %d of %d call #%d open; without: %d of %d; tokens in %d out %d", calledOpen[true], runs, open, calledOpen[false], baseline, tokIn, tokOut)
}
