// conversations.go — the conversation list (D83): a person's chats, newest
// activity first, with their own pins, archive and read state; search across
// everything they may see; and what is waiting for them.
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// chatOrigins are the runs that are conversations; automations' runs live
// on the Automations page.
const chatOrigins = `r.origin IN ('', 'chat', 'api')`

// userState is one person's view of one conversation.
type userState struct {
	PinnedAt   int64 `json:"pinnedAt"`
	ArchivedAt int64 `json:"archivedAt"`
	ReadMs     int64 `json:"readMs"`
}

func (d *DB) userStates(user string, roots []int64) map[int64]userState {
	out := map[int64]userState{}
	if user == "" || len(roots) == 0 {
		return out
	}
	q := `SELECT run_id, pinned_at, archived_at, read_ms FROM run_user_state WHERE user=? AND run_id IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(roots)), ",") + `)`
	args := []any{user}
	for _, id := range roots {
		args = append(args, id)
	}
	rows, err := d.q.Query(q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var s userState
		if rows.Scan(&id, &s.PinnedAt, &s.ArchivedAt, &s.ReadMs) == nil {
			out[id] = s
		}
	}
	return out
}

// setUserState applies a change to one person's state of a conversation.
func (d *DB) setUserState(root int64, user string, f func(s *userState)) userState {
	var s userState
	_ = d.q.QueryRow(`SELECT pinned_at, archived_at, read_ms FROM run_user_state WHERE run_id=? AND user=?`, root, user).
		Scan(&s.PinnedAt, &s.ArchivedAt, &s.ReadMs)
	f(&s)
	_, _ = d.q.Exec(`INSERT INTO run_user_state (run_id, user, pinned_at, archived_at, read_ms) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(run_id, user) DO UPDATE SET pinned_at=excluded.pinned_at, archived_at=excluded.archived_at, read_ms=excluded.read_ms`,
		root, user, s.PinnedAt, s.ArchivedAt, s.ReadMs)
	return s
}

// markRead: the person has seen everything up to now — and with it what
// this agent notified them of about the conversation, which is then read
// in their inbox on every device (notify_log.go).
func (ag *Agent) markRead(root int64, user string) {
	ag.markReadState(root, user)
	ag.notifyRead(root, user)
}

// markReadState is markRead without the notifications: an admin viewing as
// the person (D64) marks the conversation as before, never their inbox.
func (ag *Agent) markReadState(root int64, user string) {
	if user == "" {
		return
	}
	s := ag.db.setUserState(root, user, func(s *userState) {
		if ms := time.Now().UnixMilli(); ms > s.ReadMs {
			s.ReadMs = ms
		}
	})
	ag.emitUserState(root, user, s)
}

func (ag *Agent) emitUserState(root int64, user string, s userState) {
	if ag.eng == nil {
		return
	}
	ag.eng.hub.publishTo(func(sub *subscriber) bool { return sub.w.kind == whoUser && sub.w.user == user },
		&Event{Type: evUState, Run: root, Root: root, Data: map[string]any{"id": root, "pinnedAt": s.PinnedAt,
			"archivedAt": s.ArchivedAt, "readMs": s.ReadMs}})
}

func (ag *Agent) convEpoch() int64 {
	n, _ := strconv.ParseInt(ag.db.getSetting("conv_epoch_ms"), 10, 64)
	return n
}

// convItem is a list row: the run's summary plus what it is to this caller.
func (ag *Agent) convItem(r *Run, w who, st userState) map[string]any {
	it := runSummary(r)
	lv := lvNone
	if a, err := ag.aclOf(r.ID); err == nil {
		lv = a.level(w)
		it["mine"] = a.mine(w)
		it["members"] = len(a.members)
	}
	it["access"] = lv.String()
	it["pinnedAt"], it["archivedAt"], it["readMs"] = st.PinnedAt, st.ArchivedAt, st.ReadMs
	it["unread"] = w.kind == whoUser && r.ActivityMs > max(st.ReadMs, ag.convEpoch())
	if r.ParentID == 0 {
		withVerdict(ag.db, r.ID, it) // the judge's "not finished" (judge.go, D198)
	}
	return it
}

// handleConversations lists the caller's conversations, newest activity
// first, paged by a (activity, id) cursor so rows inserted meanwhile never
// shift a page. The first page also returns the pinned ones separately.
//
//	GET /conversations?limit=30&cursor=&q=&archived=0|1&scope=mine|shared|team&filter=unread|working&counts=1
//
// filter is a part of it, and counts=1 adds what each part holds (counts) to
// the first page; q, from, has and kind search instead (conv_filters.go).
//
// scope=shared is sharing both ways: what the caller shared (with the team or
// with people) and what reaches them from others (team-visible, or they were
// added). scope=team, the older view, is only others' team conversations.
func handleConversations(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	qs := r.URL.Query()
	if q, n := strings.TrimSpace(qs.Get("q")), narrowOf(qs); q != "" || n.any() {
		if _, _, ok := n.cond(); !ok {
			xbin.WriteError(w, 400, "has: files; kind: agents, automations or projects")
			return
		}
		searchConversations(w, c, q, n)
		return
	}
	limit, _ := strconv.Atoi(qs.Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	where, args := aclWhere(c)
	origins := chatOrigins
	if c.kind == whoUser {
		// a chat channel's conversation of a linked person is theirs (D86)
		origins = "(" + chatOrigins + " OR (r.origin='channel' AND r.owner=?))"
		args = append([]any{c.user}, args...)
	}
	cond := []string{"r.parent_id=0", origins, where}
	// my own list: what I own or joined, and the legacy runs everyone always
	// had — others' team conversations and everything shared are the shared view
	stJoin := ""
	if c.kind == whoUser {
		stJoin = ` LEFT JOIN run_user_state us ON us.run_id=r.id AND us.user=?`
		args = append([]any{c.user}, args...)
		switch qs.Get("scope") {
		case "team":
			cond = append(cond, "r.owner<>'' AND r.owner<>? AND r.visibility='team'")
			args = append(args, c.user)
		case "shared":
			cond = append(cond, `((r.owner=? AND (r.visibility='team' OR EXISTS (SELECT 1 FROM run_members m WHERE m.run_id=r.id)))
				OR (r.owner<>'' AND r.owner<>? AND (r.visibility='team' OR EXISTS (SELECT 1 FROM run_members m WHERE m.run_id=r.id AND m.user=?))))`)
			args = append(args, c.user, c.user, c.user)
		default:
			cond = append(cond, "(r.owner=? OR r.owner='' OR EXISTS (SELECT 1 FROM run_members m WHERE m.run_id=r.id AND m.user=?) OR us.run_id IS NOT NULL)")
			args = append(args, c.user, c.user)
		}
		if qs.Get("archived") == "1" {
			cond = append(cond, "COALESCE(us.archived_at,0)<>0")
		} else {
			cond = append(cond, "COALESCE(us.archived_at,0)=0")
		}
		part, more, ok := convFilter(qs.Get("filter"), agent.convEpoch())
		if !ok {
			xbin.WriteError(w, 400, "filter: unread or working")
			return
		}
		if part != "" {
			cond = append(cond, part)
			args = append(args, more...)
		}
	}
	first := qs.Get("cursor") == ""
	var pinned []*Run
	if first && c.kind == whoUser && qs.Get("archived") != "1" {
		pinned, _ = agent.db.queryRuns(`r`+stJoin+` WHERE `+strings.Join(cond, " AND ")+` AND COALESCE(us.pinned_at,0)<>0
			ORDER BY us.pinned_at DESC`, args...)
		cond = append(cond, "COALESCE(us.pinned_at,0)=0")
	} else if c.kind == whoUser {
		cond = append(cond, "COALESCE(us.pinned_at,0)=0")
	}
	if cur := qs.Get("cursor"); cur != "" {
		ms, id, ok := parseConvCursor(cur)
		if !ok {
			xbin.WriteError(w, 400, "bad cursor")
			return
		}
		cond = append(cond, "(r.activity_ms<? OR (r.activity_ms=? AND r.id<?))")
		args = append(args, ms, ms, id)
	}
	runs, err := agent.db.queryRuns(`r`+stJoin+` WHERE `+strings.Join(cond, " AND ")+
		` ORDER BY r.activity_ms DESC, r.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	next := ""
	if len(runs) > limit {
		runs = runs[:limit]
		last := runs[len(runs)-1]
		next = fmt.Sprintf("%d.%d", last.ActivityMs, last.ID)
	}
	var ids []int64
	for _, x := range append(append([]*Run{}, pinned...), runs...) {
		ids = append(ids, x.ID)
	}
	states := agent.db.userStates(c.user, ids)
	trees := agent.db.treeWaits(ids)
	agent.db.fillLast(append(append([]*Run{}, pinned...), runs...)) // a page of what was never read before (last_said.go)
	conv := func(list []*Run) []map[string]any {
		out := []map[string]any{}
		for _, x := range list {
			out = append(out, withTreeWait(agent.convItem(x, c, states[x.ID]), trees[x.ID]))
		}
		return out
	}
	out := map[string]any{"pinned": conv(pinned), "items": conv(runs), "next": next}
	if first && c.kind == whoUser && qs.Get("counts") == "1" {
		out["counts"] = agent.convCounts(c)
	}
	xbin.WriteJSON(w, 200, out)
}

func parseConvCursor(c string) (ms, id int64, ok bool) {
	a, b, found := strings.Cut(c, ".")
	if !found {
		return 0, 0, false
	}
	ms, e1 := strconv.ParseInt(a, 10, 64)
	id, e2 := strconv.ParseInt(b, 10, 64)
	return ms, id, e1 == nil && e2 == nil
}

// searchConversations finds conversations by title or by anything said in
// them (every origin, archived included), among those the caller may see;
// by narrows them, and alone lists them by their last activity.
func searchConversations(w http.ResponseWriter, c who, q string, by narrow) {
	// a message found: whose (root's, or a subagent's of it), its place there, and whether a summary took it out of the view
	type found struct {
		root, run, msg, seq int64
		compacted           bool
		snippet             string
	}
	var hits []found
	seen := map[int64]bool{}
	add := func(f found) {
		root := f.root
		if seen[root] || len(hits) >= 50 {
			return
		}
		a, err := agent.aclOf(root)
		if err != nil || a.level(c) < lvViewer || !agent.db.matches(root, by) {
			return
		}
		seen[root] = true
		hits = append(hits, f)
	}
	if q == "" {
		for _, id := range agent.db.narrowed(c, by) {
			add(found{root: id})
		}
	} else {
		for _, id := range agent.db.ids(`SELECT id FROM runs WHERE parent_id=0 AND origin NOT IN ('held', 'analysis') AND title LIKE ? ORDER BY activity_ms DESC LIMIT 200`,
			"%"+strings.ReplaceAll(q, "%", "")+"%") {
			add(found{root: id})
		}
	}
	if q == "" {
		// (tokens alone: nothing to look for in what was said)
	} else if rows, err := agent.db.q.Query(`SELECT CASE WHEN r.root_id<>0 THEN r.root_id ELSE r.id END, r.id, f.msg_id, m.seq, m.compacted<>0,
			snippet(messages_fts, 0, '«', '»', '…', 12)
		FROM messages_fts f JOIN runs r ON r.id=f.run_id JOIN messages m ON m.id=f.msg_id
		WHERE messages_fts MATCH ? AND m.role IN ('user','assistant') AND r.origin<>'analysis' ORDER BY f.msg_id DESC LIMIT 500`, ftsQuery(q)); err == nil {
		var got []found
		for rows.Next() {
			var x found
			if rows.Scan(&x.root, &x.run, &x.msg, &x.seq, &x.compacted, &x.snippet) == nil {
				got = append(got, x)
			}
		}
		rows.Close()
		for _, x := range got {
			add(x)
		}
	}
	var ids []int64
	for _, h := range hits {
		ids = append(ids, h.root)
	}
	states := agent.db.userStates(c.user, ids)
	trees := agent.db.treeWaits(ids)
	items := []map[string]any{}
	runs := map[int64]*Run{}
	var listed []*Run
	for _, h := range hits {
		if run, err := agent.db.getRun(h.root); err == nil {
			runs[h.root], listed = run, append(listed, run)
		}
	}
	agent.db.fillLast(listed)
	for _, h := range hits {
		run := runs[h.root]
		if run == nil {
			continue
		}
		it := withTreeWait(agent.convItem(run, c, states[h.root]), trees[h.root])
		if h.snippet != "" {
			m := map[string]any{"msgId": h.msg, "seq": h.seq, "snippet": h.snippet}
			if h.run != h.root {
				m["run"] = h.run
			}
			if h.compacted {
				m["compacted"] = true
			}
			it["match"] = m
		}
		items = append(items, it)
	}
	xbin.WriteJSON(w, 200, map[string]any{"pinned": []any{}, "items": items, "next": ""})
}

// handlePatchRun changes a conversation: your own pin and archive (any
// viewer), or its title and who may see it (its owner).
//
//	PATCH /runs/{id} {title?, pinned?, archived?, unread?, visibility?, teamRole?, model?, effort?, sandbox?, detach?}
//
// model is the conversation's pick (Config.Pick, "" = the agent's default):
// anyone who may talk in it may switch it; its next turn uses it. So is its
// reasoning effort (Config.Effort, D249: a ladder word, "default" for the
// model's own, "" for the class's or the tile's) and its sandbox
// (sandbox_bind.go). Its class (D116) is fixed: a class other than its own
// is refused.
func handlePatchRun(w http.ResponseWriter, r *http.Request) {
	c, lv := callerOf(r), levelOf(r)
	run, err := agent.db.getRun(pathID(r))
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	root := rootOf(run)
	var body struct {
		Title      *string `json:"title"`
		Pinned     *bool   `json:"pinned"`
		Archived   *bool   `json:"archived"`
		Unread     *bool   `json:"unread"`
		Visibility *string `json:"visibility"`
		TeamRole   *string `json:"teamRole"`
		Model      *string `json:"model"`
		Effort     *string `json:"effort"`
		Class      *string `json:"class"`
		// the conversation's sandbox (sandbox_bind.go): {ref, cwd?} | null; detach: a ref
		Sandbox json.RawMessage `json:"sandbox"`
		Detach  *string         `json:"detach"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		xbin.WriteError(w, 400, "bad body")
		return
	}
	if run.Engine == engineHarness || isHarnessRun(root) { // D147 §4.2.11
		switch {
		case body.Model != nil:
			xbin.WriteError(w, 400, `a coding agent's model is an option: PATCH /runs/{id}/harness {option: {id: "model", …}}`)
			return
		case body.Effort != nil:
			xbin.WriteError(w, 400, `a coding agent's reasoning effort is its own option: PATCH /runs/{id}/harness {option: {id: …}}`)
			return
		case len(body.Sandbox) > 0 || body.Detach != nil:
			xbin.WriteError(w, 400, "a coding agent's sandbox is fixed for the conversation")
			return
		}
	}
	if body.Class != nil {
		if cfg, err := agent.db.runConfig(root); err == nil && *body.Class != classOf(cfg).ID {
			xbin.WriteError(w, 400, "a conversation's class is fixed — its context was gathered under that class's reach; start a new conversation in the other class")
			return
		}
	}
	if (body.Title != nil || body.Visibility != nil || body.TeamRole != nil) && lv < lvOwner {
		xbin.WriteError(w, 403, "only the conversation's owner can rename or share it")
		return
	}
	if sharesInPartition(body.Visibility, body.TeamRole) { // partition_routes.go
		xbin.WriteError(w, http.StatusConflict, noShareWords)
		return
	}
	if (body.Visibility != nil || body.TeamRole != nil) && projectRunBarred(w, root) { // a project's sharing is its tasks' (project_tasks.go)
		return
	}
	if body.Effort != nil {
		cfg, err := agent.db.runConfig(root)
		switch {
		case lv < lvParticipant:
			xbin.WriteError(w, 403, "only someone who may talk in it can pick its reasoning effort")
			return
		case !validEffort(*body.Effort):
			xbin.WriteError(w, 400, effortWords)
			return
		case err == nil && cfg.Class == classWorkspace:
			xbin.WriteError(w, 400, "a workspace agent's reasoning effort is not set per conversation")
			return
		}
	}
	if body.Model != nil && (lv < lvParticipant || !validPick(*body.Model)) {
		if lv < lvParticipant {
			xbin.WriteError(w, 403, "only someone who may talk in it can pick its model")
		} else {
			xbin.WriteError(w, 400, "model: a model id from GET /models (up to 200 characters)")
		}
		return
	}
	sbx, ok := patchSandbox(w, r, lv, root, body.Sandbox, body.Detach)
	if !ok {
		return
	}
	if body.Pinned != nil || body.Archived != nil || body.Unread != nil {
		if c.kind != whoUser {
			xbin.WriteError(w, 400, "pin, archive and unread are a person's own")
			return
		}
		now := time.Now().UnixMilli()
		s := agent.db.setUserState(root, c.user, func(s *userState) {
			if body.Unread != nil {
				s.ReadMs = readUpTo(*body.Unread, run.ActivityMs, now, agent.convEpoch())
			}
			if body.Pinned != nil {
				s.PinnedAt = map[bool]int64{true: now, false: 0}[*body.Pinned]
			}
			if body.Archived != nil {
				s.ArchivedAt = map[bool]int64{true: now, false: 0}[*body.Archived]
			}
		})
		agent.emitUserState(root, c.user, s)
		if body.Archived != nil && *body.Archived && c.viewedBy == "" {
			agent.notifyArchived(root, c.user) // what it told them goes with it (notify_ends.go)
		}
	}
	changedACL := false
	err = agent.db.Tx(func(t *DB) error {
		if body.Title != nil {
			title := strings.TrimSpace(*body.Title)
			if title == "" {
				return errBadRequest("the title can't be empty")
			}
			if _, err := t.q.Exec(`UPDATE runs SET title=?, title_src='user' WHERE id=?`, clip(title, 120), root); err != nil {
				return err
			}
		}
		if body.Visibility != nil || body.TeamRole != nil {
			vis, role := run.Visibility, run.TeamRole
			if cur, err := t.getRun(root); err == nil {
				vis, role = cur.Visibility, cur.TeamRole
			}
			if body.Visibility != nil {
				vis = *body.Visibility
			}
			if body.TeamRole != nil {
				role = *body.TeamRole
			}
			if (vis != visPrivate && vis != visTeam) || (role != roleViewer && role != roleParticipant) {
				return errBadRequest("visibility is private|team, teamRole viewer|participant")
			}
			was := t.sharedAtGlobal(root) // homes_move.go
			// An unowned (legacy) run made private becomes the claimer's.
			if _, err := t.q.Exec(`UPDATE runs SET owner=CASE WHEN owner='' AND ?<>'' THEN ? ELSE owner END,
				visibility=?, team_role=? WHERE root_id=? OR id=?`, c.tag(), c.tag(), vis, role, root, root); err != nil {
				return err
			}
			changedACL = true
			if err := t.moveIfUnshared(root, was); err != nil { // homes_move.go: a partitioned agent's global instance keeps shared ones only
				return err
			}
		}
		if body.Model != nil || body.Effort != nil {
			cfg, err := t.runConfig(root)
			if err != nil {
				return err
			}
			if body.Model != nil {
				cfg.Pick = *body.Model
			}
			if body.Effort != nil {
				cfg.Effort = *body.Effort
			}
			raw, _ := json.Marshal(cfg)
			if _, err := t.q.Exec(`UPDATE runs SET config=? WHERE id=?`, string(raw), root); err != nil {
				return err
			}
		}
		if sbx != nil {
			if err := sbx.apply(t, root); err != nil {
				return err
			}
		}
		if agent.eng != nil {
			agent.eng.emitRun(t, root)
		}
		return nil
	})
	if err != nil {
		writeTxErr(w, err)
		return
	}
	if changedACL {
		agent.aclChanged(root)
	}
	run, _ = agent.db.getRun(root)
	st := agent.db.userStates(c.user, []int64{root})[root]
	xbin.WriteJSON(w, 200, withTreeWait(agent.convItem(run, c, st), agent.db.treeWaits([]int64{root})[root]))
}

// readUpTo is what a person has read of a conversation once they say it is
// read (up to now), or unread again: up to just before its last activity —
// which, before the read state began (epoch), is not news again.
func readUpTo(unread bool, activity, now, epoch int64) int64 {
	if unread {
		return max(activity-1, epoch)
	}
	return now
}

// aclChanged re-reads a conversation's ACL and applies it to live streams.
func (ag *Agent) aclChanged(root int64) {
	ag.acl.flush(root)
	if a, err := ag.aclOf(root); err == nil && ag.eng != nil {
		ag.eng.hub.revalidate(root, a)
	}
}

// handleRead marks a conversation read up to now for the caller.
func handleRead(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	run, err := agent.db.getRun(pathID(r))
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	if c.kind == whoUser && c.viewedBy == "" {
		agent.markRead(rootOf(run), c.user) // and its notifications, read in their inbox (notify_log.go)
	} else {
		agent.markReadState(rootOf(run), c.user)
	}
	xbin.WriteJSON(w, 200, map[string]any{"readMs": time.Now().UnixMilli()})
}

// handleNeeds lists what is waiting for the caller: conversations they may
// talk to where the agent (or a subagent) asks a question or an approval, or
// whose coding agent or project stopped part-way (judge.go, D198), project
// tasks handed to them or blocked on them (D272), and automations they own
// whose last run failed and that they haven't looked at. A question, an
// approval or a failure carries its words (text) and since when (since,
// unix ms).
func handleNeeds(w http.ResponseWriter, r *http.Request) {
	items, err := needsItems(callerOf(r), "")
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	xbin.WriteJSON(w, 200, map[string]any{"items": items})
}

// needsItems is GET /needs's items for c, among the conversations scope (a
// condition on r, with its args; "" none) lets through — a project's
// (GET /projects/{pid}/needs, projects_coord_push.go).
func needsItems(c who, scope string, scopeArgs ...any) ([]map[string]any, error) {
	where, args := aclWhere(c)
	if scope != "" {
		where += " AND " + scope
		args = append(args, scopeArgs...)
	}
	runs, err := agent.db.queryRuns(`r WHERE r.parent_id=0 AND r.origin<>'analysis' AND `+where+` AND (
		EXISTS (SELECT 1 FROM runs x WHERE x.root_id=r.id AND x.status='waiting_input')
		OR (r.origin NOT IN ('', 'chat', 'api') AND r.status='error')
		OR (r.status='idle' AND EXISTS (SELECT 1 FROM run_verdicts v WHERE v.run_id=r.id AND v.delivered=0 AND v.dismissed_ms=0)))
		ORDER BY r.activity_ms DESC LIMIT 50`, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, x := range runs {
		ids = append(ids, x.ID)
	}
	states := agent.db.userStates(c.user, ids)
	trees := agent.db.treeWaits(ids)
	agent.db.fillLast(runs)
	items := []map[string]any{}
	listed := map[int64]bool{} // in for a reason of its own: not again as a review (ciPassedNeeds)
	for _, x := range runs {
		before := len(items)
		it := withTreeWait(agent.convItem(x, c, states[x.ID]), trees[x.ID])
		lv := lvNone
		if a, err := agent.aclOf(x.ID); err == nil {
			lv = a.level(c)
		}
		var subID int64
		var pend string
		waiting := agent.db.q.QueryRow(`SELECT id, pending FROM runs WHERE root_id=? AND status='waiting_input' ORDER BY id LIMIT 1`, x.ID).
			Scan(&subID, &pend) == nil
		ps := parsePending(pend)
		switch {
		case waiting && ps.Grant != "" && !grantOwner(c, x):
			// a grant is the owner's to answer (grants.go)
		case waiting && lv >= lvParticipant: // only those who may answer are needed
			reason := "question"
			switch ps.Kind {
			case "approval":
				reason = "approval"
				if agent.db.isProjectTask(x) { // no one watches a task's turn: it stopped on this (harness_unattended.go)
					reason = needAction
				}
			case "login": // a coding agent waits for a sign-in (D147 §4.3.9)
				reason = "login"
			case pendKindProject: // a task's workspace needs a person: a sign-in, a failure (project_gate.go)
				reason = needsReason(ps)
			}
			item := map[string]any{"run": it, "reason": reason, "subRun": subID}
			if ps.Project != nil { // which workspace state: a sign-in, a failure, a refused cleanup
				item["ws"] = ps.Project.WS
			}
			if sub, err := agent.db.getRun(subID); err == nil {
				if h := harnessSummaryOf(sub); h != nil { // which coding agent waits
					item["harness"] = harnessNodeView(h)
				}
				pk := agent.db.parkOf(sub) // what it asks, and since when (needs_text.go)
				item["text"], item["since"] = pk.Text, pk.Since
				if sub.ID != x.ID { // a run below the conversation: what it is parked on (its own row says the conversation's)
					item["pendingState"] = parsePending(sub.Pending)
				}
				if reason == "approval" || reason == needAction { // may it be approved where it is read (needs_acts.go)? null: open it
					item["approve"] = nil
					if ap := approveOf(subID, ps); ap != nil {
						item["approve"] = ap
					}
				}
			}
			items = append(items, withNeedsProject(agent.db, item, x)) // a project's run: project {id, name, n} (projects_coord_push.go)
		case !waiting && lv >= lvParticipant && x.Status == statusIdle && it["unfinished"] != nil:
			// a coding agent's or project's turn that stopped part-way (judge.go, D198)
			items = append(items, withNeedsProject(agent.db, map[string]any{"run": it, "reason": needUnfinished, "subRun": 0}, x))
		case !waiting && lv >= lvOwner && it["unread"] == true:
			items = append(items, withNeedsProject(agent.db, map[string]any{"run": it, "reason": "failed", "subRun": 0,
				"text": clip(plainText(x.Result), needTextMax), "since": x.Updated * 1000}, x))
		}
		listed[x.ID] = len(items) > before
	}
	items = append(items, ciPassedNeeds(c, where, args, listed)...)
	return append(items, settleAskNeeds(c, where, args, listed)...), nil // handed to them, blocked on them (D272)
}

// ciPassedNeeds is Needs you's project tasks whose pull request passed CI
// (taskCIPassed): a person reviews and merges it — reason "review", for
// those who may act in the task (a participant), each once (listed: those
// already in for another reason).
func ciPassedNeeds(c who, where string, args []any, listed map[int64]bool) []map[string]any {
	if !agent.db.features {
		return nil
	}
	runs, err := agent.db.queryRuns(`r WHERE r.parent_id=0 AND `+where+` AND r.origin=?
		AND r.id IN (SELECT run_id FROM project_tasks WHERE phase=? AND run_id<>0)
		ORDER BY r.activity_ms DESC LIMIT 50`, append(append([]any{}, args...), originProject, phasePR)...)
	if err != nil {
		return nil
	}
	var ids []int64
	for _, x := range runs {
		ids = append(ids, x.ID)
	}
	states := agent.db.userStates(c.user, ids)
	var out []map[string]any
	for _, x := range runs {
		if listed[x.ID] {
			continue
		}
		k := agent.db.taskByRun(x.ID)
		if k == nil {
			continue
		}
		if _, state, _ := taskDerived(k, x.Status, taskCISummary(k.RunID), false); state != taskCIPassed {
			continue
		}
		if a, err := agent.aclOf(x.ID); err != nil || a.level(c) < lvParticipant {
			continue
		}
		out = append(out, withNeedsProject(agent.db, map[string]any{"run": agent.convItem(x, c, states[x.ID]), "reason": needReview, "subRun": 0}, x))
	}
	return out
}

// needReview: a task's pull request passed CI (ciPassedNeeds).
const needReview = "review"

// needAction: a project task's turn parked on an approval — its coding
// agent asked for a permission its mode doesn't give, and nothing goes on
// until a person answers (harness_unattended.go).
const needAction = "action"

// treeWait is §4.3.8 for one conversation: whether it or a run below it
// waits for a person, and — below the root — its live coding agents and
// its runs that wait.
type treeWait struct {
	waiting              bool
	harness, kidsWaiting int
}

// treeWaits is treeWait for a page of conversations, in one query.
func (d *DB) treeWaits(roots []int64) map[int64]treeWait {
	out := map[int64]treeWait{}
	if len(roots) == 0 {
		return out
	}
	args := make([]any, 0, len(roots))
	for _, id := range roots {
		args = append(args, id)
	}
	rows, err := d.q.Query(`SELECT root_id,
		  SUM(CASE WHEN status='waiting_input' THEN 1 ELSE 0 END),
		  SUM(CASE WHEN parent_id<>0 AND status='waiting_input' THEN 1 ELSE 0 END),
		  SUM(CASE WHEN parent_id<>0 AND engine='harness' AND status IN ('running','queued','blocked','awaiting','sleeping','waiting_input') THEN 1 ELSE 0 END)
		FROM runs WHERE root_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(roots)), ",")+`) GROUP BY root_id`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var root int64
		var all, kids, harness int
		if rows.Scan(&root, &all, &kids, &harness) == nil {
			out[root] = treeWait{waiting: all > 0, harness: harness, kidsWaiting: kids}
		}
	}
	return out
}

// withTreeWait adds a conversation row's `waiting` and `kids` (present only
// when they say something).
func withTreeWait(it map[string]any, tw treeWait) map[string]any {
	if tw.waiting {
		it["waiting"] = true
	}
	if tw.harness > 0 || tw.kidsWaiting > 0 {
		it["kids"] = map[string]int{"harness": tw.harness, "waiting": tw.kidsWaiting}
	}
	return it
}

type badRequest string

func (b badRequest) Error() string { return string(b) }

func errBadRequest(msg string) error { return badRequest(msg) }

func writeTxErr(w http.ResponseWriter, err error) {
	if b, ok := err.(badRequest); ok {
		xbin.WriteError(w, 400, string(b))
		return
	}
	if writeHarnessMoveErr(w, err) { // un-sharing a coding agent's conversation (harness_partition.go)
		return
	}
	if err == sql.ErrNoRows {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	xbin.WriteError(w, 500, err.Error())
}
