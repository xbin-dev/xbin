// stream.go — the tile's live view: a snapshot, then events.
//
//	GET /runs/{id}/view            one run as the chat shows it (+ a cursor)
//	  ?before=<seq>&limit=<n>      one page of it, newest first (view_page.go)
//	  &compacted=1                 the compacted messages too, and the summaries (D322)
//	  &bytes=<n>                   …until its messages weigh n
//	  &part=transcript             …the page's own part alone
//	GET /stream?run=<id>&since=c   SSE: run-list changes + that run's tree
//	GET /runs/{id}/stream?since=c  the same, run from the path
//	  …&deltas=1                   draft text as appended pieces (stream_deltas.go)
//
// The client reads /view, then opens /stream with the view's cursor; nothing
// can fall between the two (the cursor is taken before the database is read,
// and events are upserts by id, so seeing one twice is harmless). A `reset`
// means "re-read /view" (the cursor is from another process, or too old); a
// `bye` means this process is going away — reconnect, and the successor
// answers.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strconv"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// messageView is a message as the tile gets it: tool calls parsed, meta
// flattened, and nothing the model needs but the browser does not
// (reasoningRaw can be large encrypted blobs).
func messageView(m *Message) map[string]any {
	v := map[string]any{
		"id": m.ID, "runId": m.RunID, "seq": m.Seq, "role": m.Role, "content": clip(m.Content, 64<<10),
		"name": m.Name, "toolCallId": m.ToolCallID, "compacted": m.Compacted, "created": m.Created,
	}
	if m.Masked {
		v["masked"] = true // the model sees it as a stub (D133)
	}
	if m.ToolCalls != "" {
		var calls []toolCall
		if json.Unmarshal([]byte(m.ToolCalls), &calls) == nil {
			v["toolCalls"] = calls
		}
	}
	if len(m.Meta) > 0 {
		var meta msgMeta
		if json.Unmarshal(m.Meta, &meta) == nil {
			if meta.Reasoning != "" {
				v["reasoning"] = clip(meta.Reasoning, 32<<10)
				v["reasoningMs"] = meta.ReasoningMs
			}
			if meta.Model != "" {
				v["model"] = meta.Model
			}
			if meta.Usage != nil {
				v["usage"] = meta.Usage
			}
			// who wrote a user message, and what delivered it (D83)
			if meta.Sender != "" {
				v["sender"] = meta.Sender
			}
			if meta.Origin != "" {
				v["origin"], v["originId"], v["label"] = meta.Origin, meta.OriginID, meta.Label
			}
			if meta.Context != nil { // what its person attached to it, as stored (a workspace session: ws_context.go)
				v["context"] = meta.Context
			}
			if m.Role == "tool" && len(meta.Images) > 0 { // what the call showed the model (files_shown.go)
				v["images"] = meta.Images
			}
			if a := meta.Harness.acpView(m.Role); a != nil { // a coding agent's call (D147 §4.3.5)
				v["acp"] = a
			}
		}
	}
	return v
}

// legacyMessages strips reasoningRaw from the stored meta for GET /runs/{id}.
func legacyMessages(msgs []*Message) []*Message {
	out := make([]*Message, len(msgs))
	for i, m := range msgs {
		c := *m
		if len(c.Meta) > 0 {
			var meta msgMeta
			if json.Unmarshal(c.Meta, &meta) == nil && len(meta.ReasoningRaw) > 0 {
				meta.ReasoningRaw = nil
				b, _ := json.Marshal(meta)
				c.Meta = b
			}
		}
		out[i] = &c
	}
	return out
}

// runView is the chat's snapshot of one run.
func (e *Engine) runView(id int64) (map[string]any, error) {
	return e.runViewPage(context.Background(), id, nil)
}

// runViewPage is the snapshot with one page of the transcript (pg nil: all
// of it) — view_page.go.
func (e *Engine) runViewPage(ctx context.Context, id int64, pg *viewPage) (map[string]any, error) {
	cursor := e.hub.cursor(e.hub.now()) // BEFORE the reads
	run, err := e.db.getRun(id)
	if err != nil {
		return nil, err
	}
	var tp *transcriptPart
	if pg == nil {
		tp = e.wholeTranscript(ctx, id)
	} else {
		tp = e.pagedTranscript(ctx, id, pg)
	}
	if pg != nil && pg.only {
		v := map[string]any{"messages": tp.messages, "steps": tp.steps, "links": tp.links, "messageFiles": tp.files}
		maps.Copy(v, tp.extra)
		return v, nil
	}
	var chain []map[string]any // root … parent, for the breadcrumb
	for p := run; p.ParentID != 0; {
		pr, err := e.db.getRun(p.ParentID)
		if err != nil {
			break
		}
		chain = append([]map[string]any{{"id": pr.ID, "title": pr.Title}}, chain...)
		p = pr
	}
	if chain == nil {
		chain = []map[string]any{}
	}
	var own *Link
	if run.ParentID != 0 {
		own = e.db.latestLink(id)
	}
	files, _ := e.db.replFiles(id)
	if files == nil {
		files = []*ReplFile{}
	}
	mem, _ := e.db.memory(id)
	cfg, _ := e.db.runConfig(id)
	active, limit, waiting := e.gate.stats()
	sum := runSummary(run)
	sum["sandbox"], sum["attached"] = sandboxSummary(cfg)
	sum["pendingState"] = parsePending(run.Pending)
	sum["summary"] = run.Summary
	sum["task"] = e.db.taskView(id) // the pinned task (D133)
	if run.ParentID == 0 {
		sum["grants"] = e.db.liveGrants(run.ID)
	}
	v := map[string]any{
		"cursor": cursor, "run": sum, "messages": tp.messages, "steps": tp.steps, "links": tp.links,
		"queued": e.db.queuedView(id), "drafts": e.draftsOf(rootOf(run)), "chain": chain,
		"files": files, "messageFiles": tp.files, "memory": mem, "config": cfg.forView(), "class": classView(classOf(cfg)),
		"halted": e.halted(), "slots": map[string]int{"active": active, "limit": limit, "waiting": waiting},
	}
	for k, x := range tp.extra {
		v[k] = x
	}
	if own != nil {
		v["ownLink"] = e.linkView(own)
	}
	if u := e.undoSeen(run); u != nil {
		v["undo"] = u // the compaction that can be undone, and whether now (undo_compact.go)
	}
	if pg != nil && pg.bytes > 0 {
		v["previews"] = "auto" // a page that pages by weight asks for its pictures so (thumb.go fmt=auto); any other's answer is what it was
	}
	return v, nil
}

func handleView(w http.ResponseWriter, r *http.Request) { viewWith(w, r, agent, nil) }

// viewWith is GET /runs/{id}/view against ag's store (the global instance's
// team view for a hosted conversation, hosted_serve.go); more adds to it.
func viewWith(w http.ResponseWriter, r *http.Request, ag *Agent, more func(v map[string]any)) {
	pg, err := parseViewPage(r.URL.Query())
	if err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	v, err := ag.eng.runViewPage(r.Context(), pathID(r), pg)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	if pg != nil && pg.only {
		xbin.WriteJSON(w, 200, v)
		return
	}
	// the whole view holds the compacted messages already; compacted=1 adds what they were folded into (D322)
	if on, _ := parseCompacted(r.URL.Query()); on && pg == nil {
		if st, ok := v["steps"].([]*Step); ok {
			v["summaries"] = ag.db.summariesOf(pathID(r), st)
		}
	}
	if levelOf(r) < lvParticipant {
		delete(v, "undo") // who may only read undoes nothing
	}
	// What the caller may do here, and who else is in it (D83).
	v["access"] = levelOf(r).String()
	if run, err := ag.db.getRun(pathID(r)); err == nil {
		if acl, err := ag.aclOf(rootOf(run)); err == nil {
			members := []map[string]string{}
			for u, role := range acl.members {
				members = append(members, map[string]string{"user": u, "role": role})
			}
			v["acl"] = map[string]any{"owner": acl.owner, "visibility": acl.visibility, "teamRole": acl.teamRole, "members": members}
		}
		// when the caller last read it: a reader that opens it draws "New" where they left off (D425)
		if u := callerOf(r).user; u != "" {
			if st, ok := ag.db.userStates(u, []int64{rootOf(run)})[rootOf(run)]; ok && st.ReadMs > 0 {
				v["readMs"] = st.ReadMs
			}
		}
		runViewExtras(ag.db, callerOf(r), run, v) // runViewHooks (project_events.go): project, projectTask, ci
	}
	if more != nil {
		more(v)
	}
	xbin.WriteJSON(w, 200, v)
}

// handleStream is the SSE feed. It holds the request open (which is also
// what keeps an idle-looking backend from being reaped while a tile is open).
func handleStream(w http.ResponseWriter, r *http.Request) { streamWith(w, r, agent) }

// streamWith is the feed of a run in ag's store (the global instance's team
// view for a hosted conversation, hosted_serve.go — whose engine shares the
// global instance's hub).
func streamWith(w http.ResponseWriter, r *http.Request, ag *Agent) {
	e := ag.eng
	c := callerOf(r)
	id := pathID(r)
	if id == 0 {
		id, _ = strconv.ParseInt(r.URL.Query().Get("run"), 10, 64)
	}
	var root int64
	if id != 0 {
		run, lv, err := ag.runAccess(c, id)
		if err != nil || lv < lvViewer {
			xbin.WriteError(w, 404, "no such run")
			return
		}
		root = rootOf(run)
	}
	since := e.hub.now()
	if c := r.URL.Query().Get("since"); c != "" {
		since = e.hub.parseCursor(c)
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		xbin.WriteError(w, 500, "streaming unsupported")
		return
	}
	// deltas=1: draft text as appended pieces (stream_deltas.go).
	var dl deltaState
	if r.URL.Query().Get("deltas") == "1" {
		dl = deltaState{}
	}
	sub, missed, fresh := e.hub.subscribe(root, since, c)
	defer e.hub.unsubscribe(sub)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	send := func(ev *Event) {
		if ev.acl != nil { // a run-list row: say what this caller may do with it
			if d, ok := ev.Data.(map[string]any); ok {
				cp := make(map[string]any, len(d)+2)
				for k, v := range d {
					cp[k] = v
				}
				cp["access"], cp["mine"] = ev.acl.level(c).String(), ev.acl.mine(c)
				// one they archived says so: their list would take it for a new one
				if at := ag.db.userStates(c.user, []int64{ev.Run})[ev.Run].ArchivedAt; at != 0 && c.kind == whoUser {
					cp["archivedAt"] = at
				}
				dup := *ev
				dup.Data = cp
				ev = &dup
			}
		}
		if dl != nil {
			ev = dl.rewrite(ev)
		}
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "id: %s\ndata: %s\n\n", e.hub.cursor(ev.Seq), b)
	}
	hello := map[string]any{"cursor": e.hub.cursor(e.hub.now()), "gen": e.hub.gen}
	if dl != nil {
		hello["deltas"] = true
	}
	send(&Event{Type: "hello", Seq: e.hub.now(), Data: hello})
	if !fresh {
		send(&Event{Type: evReset, Seq: e.hub.now()})
	}
	for _, ev := range missed {
		send(ev)
	}
	// Calls in flight right now: their drafts, so a tile that connects
	// mid-answer sees the text so far.
	if root != 0 {
		for _, d := range e.draftsOf(root) {
			send(&Event{Type: evText, Run: d.Run, Root: root, Seq: e.hub.now(),
				Data: map[string]any{"text": d.Text, "model": d.Model, "started": d.Started}})
			if d.Thinking != "" {
				send(&Event{Type: evThinking, Run: d.Run, Root: root, Seq: e.hub.now(),
					Data: map[string]any{"text": d.Thinking, "started": d.ThinkStart}})
			}
			for _, t := range d.ToolList {
				send(&Event{Type: evToolArgs, Run: d.Run, Root: root, Seq: e.hub.now(),
					Data: map[string]any{"index": t.Index, "id": t.ID, "name": t.Name, "args": t.Args}})
			}
		}
	}
	for _, ev := range e.workflowsNow(root) { // the workflows at work, as they stand (workflow_view.go)
		send(ev)
	}
	fl.Flush()
	for {
		select {
		case _, open := <-sub.wake:
			for _, ev := range sub.drain() {
				send(ev)
				if ev.Type == evBye {
					fl.Flush()
					return
				}
			}
			fl.Flush()
			if !open {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}
