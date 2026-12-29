package push

// inbox.go — the push plane's side of the notification inbox (D347, D438;
// internal/inbox, docs/protocol/notifications.md). Every sender of the plane
// writes its row first — whether push is on or not, whether the person has a
// device or not — and the row says whether it is pushed (inbox.Result.Push)
// and how: a quiet one after every other, and only from the half of a budget
// nothing else needs (spend). The payload carries the row's id, level, group,
// the person's badge, its picture and its tile's icon. Here too: POST
// /notify/resolve, the mutes kept in step with the inbox's caps, xbind's own
// senders' rows (scheduled jobs, agent sessions; notice.go).

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// rowRef is the inbox row a note is, as the payload carries it.
type rowRef struct {
	id, level string
	group     *inbox.Group
	badge     int
	count     int
	actions   RawJSON // its buttons, as the row shows them
	person    string  // whom its picture shows
	picture   string  // the token its picture is fetched by
}

// quiet reports a row that says something finished: pushed passively.
func (r *rowRef) quiet() bool { return r != nil && r.level == string(inbox.Quiet) }

// addRow stores n's row. ok false: no row (no inbox, the inbox refused,
// or the person turned the source off: res.Off); the caller then pushes as
// it would have without one.
func (s *Service) addRow(n inbox.Note) (res inbox.Result, ref *rowRef, ok bool) {
	if s.o.Inbox == nil {
		return inbox.Result{Push: true}, nil, false
	}
	res, err := s.o.Inbox.Add(n)
	if err != nil {
		if !errors.Is(err, inbox.ErrNoAccount) {
			s.o.Log.Warn("inbox: a notification's row could not be stored; its push goes as before", "user", n.User, "kind", n.Kind, "err", err)
		}
		return inbox.Result{Push: true}, nil, false
	}
	if !res.Stored {
		return res, nil, false
	}
	return res, &rowRef{id: res.ID, level: string(res.Level), group: res.Group, badge: res.Counts.Badge,
		count: res.Count, actions: actionsJSON(res.Actions), person: n.Person, picture: res.PictureLink}, true
}

// muted reports whether user muted tile: capped quiet or off in the inbox
// (whose caps hold today's mutes), else as push.json says.
func (s *Service) muted(user, tile string) bool {
	if s.o.Inbox != nil {
		if pr, err := s.o.Inbox.Prefs(user); err == nil {
			c := pr.Cap(tile)
			return c == inbox.CapQuiet || c == inbox.CapOff
		}
	}
	return s.st.muted(user, tile)
}

// MutedTiles is the inbox's mirror (inbox.MuteMirror): push.json's mutes,
// which an older xbind reads.
func (s *Service) MutedTiles(user string) []string { return s.st.prefs(user).MutedTiles }

// SetMutedTiles writes push.json's mutes (the inbox's mirror).
func (s *Service) SetMutedTiles(user string, tiles []string) error {
	return s.st.setPrefs(user, Prefs{MutedTiles: slices.Clone(tiles)})
}

// features are Features, with the inbox's word when it is up.
func (s *Service) features() []string {
	if s.o.Inbox == nil {
		return Features
	}
	return append(slices.Clone(Features), inbox.Features...)
}

// NoticeGroup is the group of one of xbind's own notices, by where it
// links: the partitions page's notices together.
func NoticeGroup(link string) *inbox.Group {
	if link == "xbin/partitions" {
		return &inbox.Group{Key: "xbin/partitions", Title: "Your partitions"}
	}
	return nil
}

// JobNote is a scheduled tile-agent job's notice (D346, internal/agentjobs):
// a run's end, a run that waits for its person, a job switched off.
type JobNote struct {
	User, Tile, Job, JobName string
	Title, Body, Link        string
	Collapse                 string
	Needs                    bool // the run's agent waits for the person
	Finished                 bool // the run went well: quiet
}

// jobGroup is a job's group in its person's inbox.
func jobGroup(job string) string { return "agent-jobs/" + job }

// JobNotice is n's row (sender xbin, group agent-jobs/<job>) and its push:
// an agent session's notification (kind agent.turn, the agent sessions'
// budget, like a turn's end); the run's session pushes nothing of its own.
// link is workspace-relative: agent/<session> (the session, live or in
// history), agent-jobs/<job> (a run with no session). Nothing is sent to a
// disabled or unknown account; while push is off only the row is kept.
func (s *Service) JobNotice(n JobNote) {
	if s == nil || n.User == "" {
		return
	}
	if _, ok := s.account(n.User); !ok {
		return
	}
	var grp *inbox.Group
	if n.Job != "" {
		grp = &inbox.Group{Key: jobGroup(n.Job), Title: n.JobName}
	}
	level := inbox.Normal // it failed, or it stopped running: something is stuck
	switch {
	case n.Needs:
		level = inbox.Important
	case n.Finished:
		level = inbox.Quiet
	}
	gate := s.gate(n.User, KindAgentTurn)
	res, ref, _ := s.addRow(inbox.Note{User: n.User, Sender: inbox.SenderXbin, Tile: n.Tile, Ref: n.Collapse, Group: grp,
		Kind: KindAgentTurn, Title: n.Title, Body: n.Body, Link: n.Link, Level: level, Needs: n.Needs, SourceTitle: "xbin",
		Push: &gate})
	if res.Off {
		return
	}
	held := ""
	if !res.Push {
		held = inbox.WhyMuted
	}
	t := rowTrail(res, gate, held, s.o.Now().Unix())
	pn := note{user: n.User, about: n.Tile, kind: KindAgentTurn, title: n.Title, body: n.Body, link: n.Link, collapse: n.Collapse, row: ref}
	pn.trail = s.trailStart(n.User, res.ID, KindAgentTurn, inbox.SenderXbin, t, false, false)
	if !res.Push {
		return
	}
	s.agentPush(pn, n.Collapse, t)
}

// JobDone resolves what user was told of job, whose thing is done: ref one
// of its notices (a run's agent was answered); "" everything that is stuck
// (a run went well, the job was run again by hand or switched on); all, the
// quiet ones too (the job is gone).
func (s *Service) JobDone(user, tile, job, ref string, all bool) {
	if s == nil || s.o.Inbox == nil || user == "" {
		return
	}
	var err error
	switch {
	case ref != "":
		_, err = s.o.Inbox.Resolve(user, inbox.SenderXbin, tile, []string{ref}, inbox.Resolved)
	case all:
		_, err = s.o.Inbox.ResolveGroup(user, inbox.SenderXbin, tile, jobGroup(job), nil)
	default:
		_, err = s.o.Inbox.ResolveGroup(user, inbox.SenderXbin, tile, jobGroup(job), inbox.Stuck)
	}
	if err != nil {
		s.o.Log.Warn("inbox: a scheduled job's rows that are done", "user", user, "job", job, "err", err)
	}
}

// JobTold is one thing the runs of a scheduled job told its owner through
// the door (notify_user).
type JobTold struct {
	Key, Title string
	At         time.Time
}

// JobTold is what the runs of job told user on tile: what no run has said is
// done, and what they told quietly in the last week; each the newest first.
// Whether they opened or put away any of it isn't in it: what the first list
// says is only that its end wasn't said.
func (s *Service) JobTold(user, tile, job string) (open, quiet []JobTold) {
	if s == nil || s.o.Inbox == nil || user == "" || job == "" {
		return nil, nil
	}
	scope := doorScope("", job) + ":"
	rows, err := s.o.Inbox.Told(user, inbox.SenderTile, tile, scope)
	if err != nil {
		s.o.Log.Warn("inbox: what a scheduled job's runs told", "user", user, "job", job, "err", err)
	}
	week := s.o.Now().Add(-7 * 24 * time.Hour)
	for _, r := range rows {
		x := JobTold{Key: strings.TrimPrefix(r.Ref, scope), Title: r.Title, At: time.Unix(r.Updated, 0)}
		switch {
		case r.State == inbox.Resolved || r.State == inbox.Expired:
		case r.Level != inbox.Quiet:
			open = append(open, x)
		case x.At.After(week):
			quiet = append(quiet, x)
		}
	}
	return open, quiet
}

// SessionGone resolves what a closed agent session of user's on tile still
// asked of them (its permission requests and questions), and that its last
// turn stopped once they had looked — after the rows queued before it
// (later).
func (s *Service) SessionGone(user, session, tile string) {
	if s == nil || s.o.Inbox == nil || user == "" || session == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ends, session)
	s.later(func() {
		if _, err := s.o.Inbox.ResolveGroup(user, inbox.SenderXbin, tile, "agent/"+session, overWithSession); err != nil {
			s.o.Log.Warn("inbox: a closed session's rows", "session", session, "err", err)
		}
	})
}

// EndedSession is a session that somebody else than its person ended.
type EndedSession struct {
	User, ID, Tile string // Tile: its first
	More           int    // how many it has beside that
	Name           string // the session's own ("" none)
	Why            string // who ended it, in a sentence
	Agent          bool   // an agent session (else a terminal's)
	Watched        bool   // its person has it in front of them
}

// SessionEnded tells a session's person that somebody else ended it: a row,
// and a push unless they watch it end. It stands when the session's others
// go with it (SessionGone): nobody opened it yet.
func (s *Service) SessionEnded(e EndedSession) {
	if s == nil || e.User == "" || e.ID == "" {
		return
	}
	if _, ok := s.account(e.User); !ok {
		return
	}
	on := tileBase(e.Tile)
	if e.More > 0 {
		on += " and " + strconv.Itoa(e.More) + " more"
	}
	n := note{user: e.User, tile: e.Tile, kind: KindAgentTurn, title: "Session ended — " + on, body: e.Why, link: "agent/" + e.ID, collapse: "agent:" + e.ID + ":ended"}
	if e.Name != "" {
		n.body += " “" + e.Name + "”" // (who comes first: a pop-up has room for a few words)
	}
	if !e.Agent { // (a terminal keeps nothing to open)
		n.title, n.link = "Terminal ended — "+on, "c/"+e.Tile+"/"
	}
	watched := e.Watched || e.Agent && s.o.Watching != nil && s.o.Watching(e.User, e.ID)
	if watched { // it says so in front of them
		return
	}
	s.mu.Lock() // its row before what the session's close resolves
	queued := s.later(func() { s.agentNote(n, e.ID, inbox.Normal, false, false) })
	s.mu.Unlock()
	if !queued {
		s.agentNote(n, e.ID, inbox.Normal, false, false)
	}
}

// overWithSession: a row an agent session's close ends. One that says its
// turn stopped on an error, and that nobody opened, stays: the session may
// have gone with xbind, and its person never knew.
func overWithSession(r inbox.Row) bool { return r.Needs || inbox.Stuck(r) && r.Opened != 0 }

// Flush waits until the agent sessions' rows queued so far are written
// (tests; a no-op without an inbox).
func (s *Service) Flush() {
	if s == nil || s.work == nil {
		return
	}
	done := make(chan struct{})
	if s.later(func() { close(done) }) {
		select {
		case <-done:
		case <-s.done:
		}
	}
}

// sessionGroup is an agent session's group: its id, titled by its name
// (the tile's last part when it has none).
func (s *Service) sessionGroup(session, tile string) *inbox.Group {
	title := tileBase(tile)
	if s.o.Session != nil {
		if si, ok := s.o.Session(session); ok && si.Name != "" {
			title = si.Name
		}
	}
	return &inbox.Group{Key: "agent/" + session, Title: title}
}

// ResolveHandler is POST /notify/resolve; h holds what a non-primary
// deployment sends (held.go), as for /notify.
func (s *Service) ResolveHandler(h *Holder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.resolve(w, r, h) }
}

// APIResolve is POST /notify/resolve for a tile's primary deployment.
func (s *Service) APIResolve(w http.ResponseWriter, r *http.Request) { s.resolve(w, r, nil) }

// maxResolve bounds the refs of one resolve.
const maxResolve = 100

// resolve is POST /notify/resolve {ref | refs, user?, state?}: the tile
// says of its notifications of these refs that the thing is done (resolved,
// the default) or that it was seen (read: which ends a quiet one, and marks
// any other opened). A backend names one
// person or none (everyone it notified with the refs); a frontend, a
// terminal or a person's partition resolves its own person's only.
func (s *Service) resolve(w http.ResponseWriter, r *http.Request, h *Holder) {
	p := auth.PrincipalOf(r)
	tile, self, ok := notifier(p)
	if !ok {
		fail(w, http.StatusForbidden, "resolve is called by a tile: it resolves the notifications that tile sent")
		return
	}
	var body struct {
		Ref   string   `json:"ref"`
		Refs  []string `json:"refs"`
		User  string   `json:"user"`
		State string   `json:"state"`
	}
	if decode(r, &body) != nil {
		fail(w, http.StatusBadRequest, "need {ref | refs, user?, state?: read | resolved}")
		return
	}
	refs := slices.Clone(body.Refs)
	if body.Ref != "" {
		refs = append(refs, body.Ref)
	}
	switch {
	case len(refs) == 0 || len(refs) > maxResolve:
		fail(w, http.StatusBadRequest, "ref | refs: 1–100 of the collapseIds the tile notified with")
		return
	case slices.ContainsFunc(refs, func(x string) bool { return !collapseRe.MatchString(x) }):
		fail(w, http.StatusBadRequest, "refs: each 1–64 of A–Z a–z 0–9 . _ : -")
		return
	}
	state := inbox.Resolved
	switch body.State {
	case "", "resolved":
	case "read":
		state = inbox.Read
	default:
		fail(w, http.StatusBadRequest, "state: resolved (it is done) | read (it was seen: ends a quiet one)")
		return
	}
	user := strings.TrimPrefix(strings.TrimSpace(body.User), "user:")
	switch {
	case len(user) > 64:
		fail(w, http.StatusBadRequest, "user: the id of a person the tile notified")
		return
	case self != "" && user != "" && user != self && p.Partition.IsUser() && p.Via == "instance":
		fail(w, http.StatusForbidden, "a person's partition resolves only its person's ("+self+")")
		return
	case self != "" && user != "" && user != self:
		fail(w, http.StatusForbidden, "a tile's frontend resolves only the notifications of the person using it")
		return
	case self != "":
		user = self
	}
	// a deployment that isn't the tile's primary made no rows (D127h)
	if dep, err := h.held(p, tile); err != nil {
		writeResolveErr(w, err)
		return
	} else if dep != "" {
		server.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "suppressed": true})
		return
	}
	budget := tile
	if self != "" {
		budget = tile + "\x00" + self
	}
	if ok, wait := s.resolveLim.allow(budget); !ok {
		tooMany(w, wait, "this tile is resolving too often; try later")
		return
	}
	sender, rowTile := inbox.SenderTile, tile
	if auth.HoldsDelegation(tile) { // the person's own workspace agent: its rows are the agent's (agent.go)
		sender, rowTile = inbox.SenderWSAgent, ""
		refs = holderRefs(refs)
	}
	if s.o.Inbox != nil {
		var err error
		if user == "" {
			_, err = s.o.Inbox.ResolveAll(sender, rowTile, refs, state)
		} else {
			_, err = s.o.Inbox.Resolve(user, sender, rowTile, refs, state)
		}
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// writeResolveErr is writeHeldErr, but never 404: that says "no such route"
// (an older xbind) to the SDK.
func writeResolveErr(w http.ResponseWriter, err error) {
	if errors.Is(err, util.ErrNoDeployment) {
		fail(w, http.StatusGone, err.Error())
		return
	}
	writeHeldErr(w, err)
}

// notifyFields are POST /notify's inbox fields (D347).
type notifyFields struct {
	Level   string          `json:"level"`
	Group   *inbox.Group    `json:"group"`
	Expires json.RawMessage `json:"expires"`
	Needs   bool            `json:"needs"`
	// A picture of the tile's own, and whom it shows (picture.go).
	Picture string `json:"picture"`
	Person  *struct {
		Name string `json:"name"`
	} `json:"person"`
}

// parse checks the fields; msg names what is wrong.
func (f notifyFields) parse(now time.Time) (lvl inbox.Level, grp *inbox.Group, exp time.Time, msg string) {
	lvl, ok := inbox.ParseLevel(f.Level)
	if !ok {
		return "", nil, exp, "level: quiet | normal | important"
	}
	if f.Group != nil && (f.Group.Key != "" || f.Group.Title != "") {
		if !groupRe.MatchString(f.Group.Key) {
			return "", nil, exp, "group: {key: 1–64 of A–Z a–z 0–9 . _ : = / -, title?}"
		}
		grp = &inbox.Group{Key: f.Group.Key, Title: strings.TrimSpace(f.Group.Title)}
	}
	if len(f.Expires) > 0 && string(f.Expires) != "null" {
		var secs float64
		var at string
		switch {
		case json.Unmarshal(f.Expires, &secs) == nil:
			exp = time.Unix(int64(secs), 0)
		case json.Unmarshal(f.Expires, &at) == nil:
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return "", nil, exp, "expires: unix seconds or an RFC 3339 time"
			}
			exp = t
		default:
			return "", nil, exp, "expires: unix seconds or an RFC 3339 time"
		}
		if !exp.After(now) || exp.After(now.Add(366*24*time.Hour)) {
			return "", nil, exp, "expires: a time in the coming year"
		}
	}
	return lvl, grp, exp, ""
}
