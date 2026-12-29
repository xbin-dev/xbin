// last_said.go — what a conversation's row says of it (D427): the last thing
// said in it, and what it is at now. Both are kept on the run as its messages
// are stored, so a list of conversations is read from the runs alone:
//
//	last  {role: user | assistant, text, ms, who?}: who said the last thing,
//	      how it starts (plain, one line, lastTextMax characters), when. Not
//	      the engine's own notices to the model, a coding agent's sub-agents'
//	      words, or a tool's result
//	now   one short line of the last call its turn made — its own, or a run's
//	      below it, named ("Globex: Fetch the 2027 prices") — while it works
//
// A conversation from before the columns has neither: its last is read when a
// list first shows it (fillLast), a page's together, and kept then. Nothing
// walks them all.
//
// A run-list event carries both (publishRun), so a row follows without a
// reload; a call of a run below, or of a coding agent, publishes the root's
// row again at most once a second (rowSoon). Who gets one is who may open the
// conversation, as for the rest of the row (events.go acl).
package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	lastTextMax = 200
	nowTextMax  = 120
	// lastNone is last_ms of a conversation where nothing was said (0: not read yet).
	lastNone = -1
)

// lastSchema: additive, on the columns every read of a run names (runCols).
var lastSchema = []string{
	`ALTER TABLE runs ADD COLUMN last_role TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE runs ADD COLUMN last_who TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE runs ADD COLUMN last_text TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE runs ADD COLUMN last_ms INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE runs ADD COLUMN last_msg INTEGER NOT NULL DEFAULT 0`, // the message it is (messages.id)
	`ALTER TABLE runs ADD COLUMN now_text TEXT NOT NULL DEFAULT ''`,
}

// lastSaid is a run's last as its row keeps it.
type lastSaid struct {
	Role string `json:"role"`
	Text string `json:"text"`
	Ms   int64  `json:"ms"`
	Who  string `json:"who,omitempty"` // a person's user id, or the automation that asked, by its name
	msg  int64
}

// engineNotice: a user message the engine wrote for the model (the web's
// model/fold.js NOTICE): nobody said it.
var engineNotice = regexp.MustCompile(`^\[(subagent results|results of the runs|message from your parent|direct message to #)`)

// attachedNote is what attachmentNote adds to a message, and a file in it.
var (
	attachedNote = regexp.MustCompile(`\n*\[attached: ([^\n]*)\]$`)
	attachedFile = regexp.MustCompile(`([^,\s][^,]*?) \([^()]*\)(?: — doc_(?:read reads it|view shows its pages))?(?:, |$)`)
)

// saidOf is m as the last thing said, or false when nobody said it.
func saidOf(m *Message) (lastSaid, bool) {
	if (m.Role != "user" && m.Role != "assistant") || strings.TrimSpace(m.Content) == "" {
		return lastSaid{}, false
	}
	var meta msgMeta
	if len(m.Meta) > 0 {
		_ = json.Unmarshal(m.Meta, &meta)
	}
	text := m.Content
	l := lastSaid{Role: m.Role, Ms: m.Created * 1000, msg: m.ID}
	if m.Role == "user" {
		if engineNotice.MatchString(text) {
			return lastSaid{}, false
		}
		l.Who = meta.Sender
		if meta.Origin != "" && meta.Origin != "human" {
			l.Who = orStr(meta.Label, orStr(meta.Sender, meta.Origin))
		}
		if at := attachedNote.FindStringSubmatchIndex(text); at != nil {
			files := attachedNames(text[at[2]:at[3]])
			if text = strings.TrimSpace(text[:at[0]]); text == "" || text == "(see attached)" {
				text = files
			}
		}
	} else if meta.Harness != nil && meta.Harness.Parent != "" { // a coding agent's own sub-agent
		return lastSaid{}, false
	}
	if l.Text = rowText(text, lastTextMax); l.Text == "" {
		return lastSaid{}, false
	}
	return l, true
}

func attachedNames(list string) string {
	var names []string
	for _, f := range attachedFile.FindAllStringSubmatch(list, -1) {
		names = append(names, f[1])
	}
	if len(names) == 0 {
		return list
	}
	return strings.Join(names, ", ")
}

// rowText is s on one line, its markdown marks and control characters out,
// at most n characters.
func rowText(s string, n int) string {
	if len(s) > 8*n { // (its start is all a row shows)
		s = strings.ToValidUTF8(s[:8*n], "")
	}
	s = plainText(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s))
	if r := []rune(s); len(r) > n {
		return strings.TrimRight(string(r[:n-1]), " ") + "…"
	}
	return s
}

// noteMessage keeps what a message just stored says of its conversation, in
// the same transaction: on its own run the last thing said, on its root what
// it is at.
func (d *DB) noteMessage(m *Message) {
	if l, ok := saidOf(m); ok {
		if l.Ms = time.Now().UnixMilli(); m.Role == "user" { // a new ask: what the turn before was at is over
			_, _ = d.q.Exec(`UPDATE runs SET now_text='' WHERE id=? AND parent_id=0 AND now_text<>''`, m.RunID)
		}
		d.setLast(m.RunID, l)
	}
	if m.Role == "assistant" && m.ToolCalls != "" {
		d.noteNow(m.RunID, m.ToolCalls)
	}
}

func (d *DB) setLast(run int64, l lastSaid) {
	_, _ = d.q.Exec(`UPDATE runs SET last_role=?, last_who=?, last_text=?, last_ms=?, last_msg=? WHERE id=?`,
		l.Role, l.Who, l.Text, l.Ms, l.msg, run)
}

// unnoteLast: the message a run's last is was taken back or rewritten; the
// next list reads it again.
func (d *DB) unnoteLast(run int64, where string, args ...any) {
	_, _ = d.q.Exec(`UPDATE runs SET last_ms=0, last_msg=0 WHERE id=? AND last_ms>0 AND `+where, append([]any{run}, args...)...)
}

// noteNow keeps what a run's calls are at on its root's row.
func (d *DB) noteNow(run int64, callsJSON string) {
	text := callsText(callsJSON)
	if text == "" {
		return
	}
	var parent, root int64
	var title string
	if d.q.QueryRow(`SELECT parent_id, root_id, title FROM runs WHERE id=?`, run).Scan(&parent, &root, &title) != nil {
		return
	}
	if parent == 0 {
		root = run
	} else if title = rowText(title, 40); title != "" {
		text = title + ": " + text
	}
	_, _ = d.q.Exec(`UPDATE runs SET now_text=? WHERE id=?`, rowText(text, nowTextMax), root)
}

// callWords is a call in a few words: the line the model wrote for it (every
// tool's schema asks for a summary), else what it is and what on — the web's
// headline (model/tool-heads.js), shorter.
func callWords(name, args string) string {
	var a map[string]any
	_ = json.Unmarshal([]byte(args), &a)
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := a[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		return ""
	}
	if s := str("summary"); s != "" {
		return s
	}
	with := func(verb, what, none string) string {
		if what == "" {
			return verb + " " + none
		}
		return verb + " " + what
	}
	switch name {
	case "xbin_call":
		return "Calling " + strings.TrimSpace(strings.ToUpper(orStr(str("method"), "GET"))+" "+str("path"))
	case "web_search":
		return with("Searching the web for", str("query"), "something")
	case "web_fetch":
		return with("Reading", str("url"), "a page")
	case "read", "file_read", "file_view", "doc_read":
		return with("Reading", str("path", "name"), "a file")
	case "write", "file_write":
		return with("Writing", str("path", "name"), "a file")
	case "edit", "file_edit":
		return with("Editing", str("path", "name"), "a file")
	case "grep", "glob":
		return with("Searching for", str("pattern"), "something")
	case "bash":
		return with("Running", str("command"), "a command")
	case "js_eval", "js_run":
		return with("Running", str("path"), "JavaScript")
	case "subagent_spawn", "spawn_subagent", "workflow_spawn", "research":
		return with("Starting", str("label", "task", "question"), "a sub-agent")
	case "subagent_wait":
		return "Waiting for its sub-agents"
	case "workflow":
		return with("Running", str("path"), "a workflow")
	}
	if srv, tool, ok := strings.Cut(strings.TrimPrefix(name, "mcp:"), ":"); ok && strings.HasPrefix(name, "mcp:") {
		return "Using " + tool + " (" + srv + ")"
	}
	return "Using " + strings.ReplaceAll(strings.TrimPrefix(name, "acp:"), "_", " ")
}

// fillLast reads the last thing said for the conversations of a page that
// were never asked (from before the columns, or an older process wrote them),
// and keeps it, all in one transaction.
func (d *DB) fillLast(runs []*Run) {
	var todo []*Run
	for _, r := range runs {
		if r.LastMs == 0 && r.ParentID == 0 {
			todo = append(todo, r)
		}
	}
	if len(todo) == 0 {
		return
	}
	for _, r := range todo {
		l := d.readLast(r.ID)
		r.LastRole, r.LastWho, r.LastText, r.LastMs, r.lastMsg = l.Role, l.Who, l.Text, l.Ms, l.msg
	}
	_ = d.Tx(func(t *DB) error {
		for _, r := range todo {
			// (one said something meanwhile: its own word stands)
			_, _ = t.q.Exec(`UPDATE runs SET last_role=?, last_who=?, last_text=?, last_ms=?, last_msg=? WHERE id=? AND last_ms=0`,
				r.LastRole, r.LastWho, r.LastText, r.LastMs, r.lastMsg, r.ID)
		}
		return nil
	})
}

// readLast finds it from the end of the transcript: a turn's calls carry no
// words, so a few rows back is enough, and it gives up after lastLook.
func (d *DB) readLast(run int64) lastSaid {
	const lastLook = 60
	rows, err := d.q.Query(`SELECT `+msgCols+` FROM messages WHERE run_id=? AND role IN ('user','assistant') AND content<>'' ORDER BY seq DESC LIMIT ?`, run, lastLook)
	if err != nil {
		return lastSaid{Ms: lastNone}
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			break
		}
		if l, ok := saidOf(m); ok {
			return l
		}
	}
	return lastSaid{Ms: lastNone}
}

// lastView adds last and now to a conversation's summary: always there on a
// root's (null, ""), so a row that has neither any more stops saying them.
func lastView(r *Run, v map[string]any) {
	if r.ParentID != 0 {
		return
	}
	v["last"], v["now"] = nil, ""
	if r.LastMs > 0 && r.LastText != "" {
		v["last"] = lastSaid{Role: r.LastRole, Text: r.LastText, Ms: r.LastMs, Who: r.LastWho}
	}
	v["now"] = r.nowSaid()
}

// nowSaid is what a root run is at, "" once it rests.
func (r *Run) nowSaid() string {
	if r.Status == statusRunning || r.Status == statusAwait || r.Status == statusBlocked {
		return r.NowText
	}
	return ""
}

// callOf is what the last call of run's own turn is at, in the same words
// ("" where it made none since what it last said): a node of the tree of runs.
func (d *DB) callOf(run int64) string {
	var raw string
	if d.q.QueryRow(`SELECT tool_calls FROM messages WHERE run_id=? AND role='assistant' ORDER BY seq DESC LIMIT 1`, run).Scan(&raw) != nil {
		return ""
	}
	return callsText(raw)
}

// callsText is a message's calls in a few words.
func callsText(callsJSON string) string {
	var calls []toolCall
	if json.Unmarshal([]byte(callsJSON), &calls) != nil || len(calls) == 0 {
		return ""
	}
	text := callWords(calls[0].Function.Name, calls[0].Function.Arguments)
	if n := len(calls) - 1; n > 0 {
		text += " and " + itoa(int64(n)) + " more"
	}
	return rowText(text, nowTextMax)
}

// --- the row on the stream, once a second -------------------------------------

// rowGap is the least time between two events of a root's row that only its
// now asked for (tests shorten it).
var rowGap = time.Second

// rowClock is when each root's row last went out and what now it said.
type rowClock struct {
	mu   sync.Mutex
	at   map[int64]time.Time
	said map[int64]string
	wait map[int64]bool // a timer is set
}

// rowSaid: root's row went out, by whatever sent it.
func (e *Engine) rowSaid(root int64, now string, working bool) {
	c := &e.rowClock
	c.mu.Lock()
	defer c.mu.Unlock()
	if !working { // nothing left to say of it
		delete(c.at, root)
		delete(c.said, root)
		return
	}
	if c.at == nil {
		c.at, c.said, c.wait = map[int64]time.Time{}, map[int64]string{}, map[int64]bool{}
	}
	c.at[root], c.said[root] = time.Now(), now
}

// rowSoon publishes root's row when what it is at has changed, once
// everything stored with it is committed: at once, or rowGap after the last.
func (e *Engine) rowSoon(t *DB, root int64) {
	t.AfterCommit(func() {
		c := &e.rowClock
		c.mu.Lock()
		if c.wait[root] {
			c.mu.Unlock()
			return
		}
		left := time.Until(c.at[root].Add(rowGap))
		if left > 0 {
			c.wait[root] = true
		}
		c.mu.Unlock()
		if left <= 0 {
			e.rowNow(root)
			return
		}
		time.AfterFunc(left, func() {
			c.mu.Lock()
			delete(c.wait, root)
			c.mu.Unlock()
			e.rowNow(root)
		})
	})
}

func (e *Engine) rowNow(root int64) {
	r, err := e.db.getRun(root)
	if err != nil {
		return
	}
	e.rowClock.mu.Lock()
	same := e.rowClock.said[root] == r.NowText
	e.rowClock.mu.Unlock()
	if !same {
		e.publishRun(root)
	}
}
