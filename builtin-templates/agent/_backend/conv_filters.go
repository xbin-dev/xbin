// conv_filters.go — parts of a person's conversation list (GET
// /conversations; conversations.go): the filters a phone's list has as chips
// (?filter=unread|working) with what each holds over all of theirs
// (?counts=1), what narrows a search beside its words (?from=, ?has=files,
// ?kind=), and what they asked last to start one (GET /asks/recent), which
// the new chat offers again.
package main

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// workingStatus are the statuses of a conversation at work, as the row's mark
// says it (model/rules.js rowGlyph) — while nothing in it waits for a person.
const workingStatus = `('running', 'awaiting', 'sleeping', 'queued', 'blocked')`

// workingCond, unreadCond: a root r at work; one with news since the person
// last looked (us their run_user_state row; its one argument the epoch).
const (
	workingCond = `(r.status IN ` + workingStatus + ` AND NOT EXISTS (SELECT 1 FROM runs x WHERE x.root_id=r.id AND x.status='waiting_input'))`
	unreadCond  = `r.activity_ms > max(COALESCE(us.read_ms,0), ?)`
)

// convFilter is ?filter= as a condition on the list (c a person, us joined).
func convFilter(name string, epoch int64) (string, []any, bool) {
	switch name {
	case "":
		return "", nil, true
	case "unread":
		return unreadCond, []any{epoch}, true
	case "working":
		return workingCond, nil, true
	}
	return "", nil, false
}

// convCounts is what each filter holds, over all of the caller's: unread and
// at work among their own list, what they archived of it, and the shared view.
func (ag *Agent) convCounts(c who) map[string]int64 {
	where, args := aclWhere(c)
	own := `(r.owner=? OR r.owner='' OR EXISTS (SELECT 1 FROM run_members m WHERE m.run_id=r.id AND m.user=?) OR us.run_id IS NOT NULL)`
	origins := `(` + chatOrigins + ` OR (r.origin='channel' AND r.owner=?))`
	var unread, working, archived, shared int64
	q := `SELECT
		COALESCE(SUM(mine AND NOT arch AND unread), 0), COALESCE(SUM(mine AND NOT arch AND CASE WHEN busy THEN NOT EXISTS (SELECT 1 FROM runs x WHERE x.root_id=rid AND x.status='waiting_input') ELSE 0 END), 0),
		COALESCE(SUM(mine AND arch), 0), COALESCE(SUM(shared AND NOT arch), 0)
		FROM (SELECT r.id AS rid, ` + own + ` AS mine, COALESCE(us.archived_at,0)<>0 AS arch, ` + unreadCond + ` AS unread, r.status IN ` + workingStatus + ` AS busy,
			(r.visibility='team' AND r.owner<>'') OR EXISTS (SELECT 1 FROM run_members m WHERE m.run_id=r.id) AS shared
			FROM runs r LEFT JOIN run_user_state us ON us.run_id=r.id AND us.user=? WHERE r.parent_id=0 AND ` + origins + ` AND ` + where + `)`
	all := append([]any{c.user, c.user, ag.convEpoch(), c.user, c.user}, args...)
	if err := ag.db.q.QueryRow(q, all...).Scan(&unread, &working, &archived, &shared); err != nil {
		logf("the list's counts: %v", err)
		return nil
	}
	return map[string]int64{"unread": unread, "working": working, "archived": archived, "shared": shared}
}

// narrow is what a search asks beside its words.
type narrow struct{ from, has, kind string }

func narrowOf(q url.Values) narrow {
	return narrow{from: strings.ToLower(strings.TrimSpace(q.Get("from"))), has: q.Get("has"), kind: q.Get("kind")}
}

func (n narrow) any() bool { return n.from != "" || n.has != "" || n.kind != "" }

// cond is n as conditions on a root r; false: a word it doesn't know.
func (n narrow) cond() (string, []any, bool) {
	cond := []string{"1=1"}
	var args []any
	if n.from != "" { // theirs, or they wrote in it
		cond = append(cond, `(lower(r.owner)=? OR EXISTS (SELECT 1 FROM asks a WHERE a.run_id=r.id AND lower(a.who)=? AND a.source IN ('', 'human')))`)
		args = append(args, n.from, n.from)
	}
	switch n.has {
	case "":
	case "files":
		cond = append(cond, `EXISTS (SELECT 1 FROM repl_files f WHERE f.run_id=r.id)`)
	default:
		return "", nil, false
	}
	switch n.kind {
	case "":
	case "agents":
		cond = append(cond, `r.engine='harness'`)
	case "automations":
		cond = append(cond, `r.origin IN ('schedule', 'watcher', 'channel', 'trigger')`)
	case "projects":
		cond = append(cond, `r.origin='project'`)
	default:
		return "", nil, false
	}
	return strings.Join(cond, " AND "), args, true
}

// narrowed is the conversations the caller may see that match n, newest
// activity first (a search with tokens and no words), at most 50.
func (d *DB) narrowed(c who, n narrow) []int64 {
	where, args := aclWhere(c)
	cond, more, ok := n.cond()
	if !ok {
		return nil
	}
	return d.ids(`SELECT r.id FROM runs r WHERE r.parent_id=0 AND r.origin NOT IN ('held', 'analysis') AND `+where+` AND `+cond+
		` ORDER BY r.activity_ms DESC LIMIT 50`, append(args, more...)...)
}

// matches: does conversation root match n?
func (d *DB) matches(root int64, n narrow) bool {
	if !n.any() {
		return true
	}
	cond, args, ok := n.cond()
	var one int
	return ok && d.q.QueryRow(`SELECT 1 FROM runs r WHERE r.id=? AND `+cond, append([]any{root}, args...)...).Scan(&one) == nil
}

func (d *DB) ids(q string, args ...any) []int64 {
	rows, err := d.q.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// recentAsk is what a person started a conversation with.
type recentAsk struct {
	Text string `json:"text"`
	Run  int64  `json:"run"`
	Ms   int64  `json:"ms"`
}

// recentAskMax: a longer ask was about something at hand (a paste, a file's
// text): not one to ask again.
const recentAskMax = 200

// handleRecentAsks is GET /asks/recent: what the caller last started
// conversations of their own with, newest first, each once, at most five.
func handleRecentAsks(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	out := []recentAsk{}
	if c.kind == whoUser {
		rows, err := agent.db.q.Query(`SELECT a.text, a.run_id, a.at FROM runs r JOIN asks a ON a.id=(SELECT MIN(id) FROM asks WHERE run_id=r.id)
			WHERE r.parent_id=0 AND r.owner=? AND `+chatOrigins+` AND a.source IN ('', 'human') ORDER BY r.id DESC LIMIT 40`, c.user)
		if err != nil {
			xbin.WriteError(w, 500, err.Error())
			return
		}
		defer rows.Close()
		seen := map[string]bool{}
		for rows.Next() && len(out) < 5 {
			var a recentAsk
			if rows.Scan(&a.Text, &a.Run, &a.Ms) != nil {
				continue
			}
			a.Ms *= 1000
			a.Text = strings.TrimSpace(attachedNote.ReplaceAllString(a.Text, ""))
			if key := strings.ToLower(a.Text); a.Text != "" && !strings.Contains(a.Text, "\n") && utf8.RuneCountInString(a.Text) <= recentAskMax && !seen[key] {
				seen[key] = true
				out = append(out, a)
			}
		}
	}
	xbin.WriteJSON(w, 200, map[string]any{"asks": out})
}
