package broker

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/server"

	"github.com/xbin-dev/xbin/internal/util"
)

// Cross-tile change proposals ("code PRs", plans/code-prs.md): an agent or
// human who can READ a component may propose changes to it as a git
// format-patch series. Proposals are inert broker state under data/prs/ —
// xbind never applies one; the patch lands only when the target's own plane
// (its terminal, its agent, its human) runs `git am` inside the target's
// writable mount. Opening a PR therefore needs no owner approval: the
// capability to suggest is exactly the capability to read (D48), and the
// mount model keeps applying consensual.

const (
	maxPRSeriesBytes = 4 << 20  // a proposal is a reviewable diff, not a file transfer
	maxPRTextBytes   = 64 << 10 // title/message/comment cap
)

// prStates a PR can be moved to from "open". There is no reopen: a refused
// proposal is refiled (the store is cheap, history stays honest).
var prStates = map[string]bool{"merged": true, "rejected": true, "withdrawn": true}

type prFrom struct {
	Component string `json:"component,omitempty"` // filing element ("" = owner/user plane)
	User      string `json:"user,omitempty"`      // driving user, when attributed
	Via       string `json:"via,omitempty"`       // "terminal" | "instance" | "frame" | ""
}

type prEvent struct {
	TS    time.Time `json:"ts"`
	Who   string    `json:"who"`
	Type  string    `json:"type"` // "comment" | "state"
	Body  string    `json:"body,omitempty"`
	State string    `json:"state,omitempty"` // for type "state"
}

type prMeta struct {
	Number  int       `json:"number"`
	Target  string    `json:"target"`
	From    prFrom    `json:"from"`
	Title   string    `json:"title"`
	Message string    `json:"message,omitempty"`
	Base    string    `json:"base,omitempty"` // rev the series was formatted against
	State   string    `json:"state"`          // open | merged | rejected | withdrawn
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Events  []prEvent `json:"events,omitempty"`

	// Builtin-update proposals (update mode "pr") carry provenance so the
	// merged-close refreshes update tracking and newer embeds supersede
	// stale open proposals. Empty on ordinary PRs.
	Kind      string `json:"kind,omitempty"`    // "" | "builtin-update"
	Builtin   string `json:"builtin,omitempty"` // unit id ("scaffold:shell", "tile:llm-gw")
	ToVersion int    `json:"toVersion,omitempty"`
	ToHash    string `json:"toHash,omitempty"` // embed rollup the series was rendered from
	// Pending: a builtin-update proposal closed merged — the files that
	// still differ from the update then (RecordApplied): the unit is still
	// offered for them.
	Pending []string `json:"pending,omitempty"`
}

func (b *Broker) registerPRs(srv *server.Server) {
	srv.RegisterAPI("POST /code/prs", b.apiPROpen)
	srv.RegisterAPI("GET /code/prs", b.apiPRList)
	srv.RegisterAPI("GET /code/prs/summary", b.apiPRSummary)
	srv.RegisterAPI("GET /code/pr", b.apiPRGet)
	srv.RegisterAPI("GET /code/pr/series", b.apiPRSeries)
	srv.RegisterAPI("POST /code/pr/comment", b.apiPRComment)
	srv.RegisterAPI("POST /code/pr/state", b.apiPRState)
}

func (b *Broker) prsRoot() string            { return filepath.Join(b.Reg.Root, "data", "prs") }
func (b *Broker) prDir(target string) string { return filepath.Join(b.prsRoot(), util.CompKey(target)) }

// prWriteFile writes durably (fsutil) so a crash never leaves a torn
// meta/series behind.
func prWriteFile(path string, data []byte) error {
	return fsutil.WriteFileAtomic(path, data, 0o644)
}

// canReadPRs is the whole PR visibility/suggestion gate (read = suggest):
// admins; the target itself; a terminal/frame whose driving user can read the
// tile (the same D40 rule that decides what their shell mounts show); or an
// element holding a code[:target] grant (the runtime-plane equivalent).
func (b *Broker) canReadPRs(p auth.Principal, target string) bool {
	if p.CanReadTile(target) {
		return true
	}
	return b.codeReadAllowed(p, target) // a non-primary principal's code edges through its edge policy
}

// canDecidePR gates merged/rejected: the target side — its own element
// principal (terminal/backend/frame), an admin, or a principal whose driving
// user holds write on the tile.
func (b *Broker) canDecidePR(p auth.Principal, target string) bool {
	return p.IsAdmin() || p.Component == target || p.CanWriteTile(target)
}

// canMergeBuiltinUpdate gates closing a builtin-update proposal merged — a
// security update the tile's own code must not be able to bury: a person
// (an admin, or one who may write the tile) in their own session, or a
// terminal session in the tile — a person's (its coding agent's), or, with
// no user, the owner's: only a human-plane caller is ever given a terminal
// (CanTerminalTile refuses every element), so a root-token workspace's
// `bx code pr close --merged` works as it did. Never the tile's backend
// (a partition's too), a frame of it, a cron job, another tile, a
// deployment's terminal, a person's agent, or someone looking through a
// person's eyes (view-as).
func canMergeBuiltinUpdate(p auth.Principal, target string) bool {
	switch {
	case p.ViewAs(), p.Preview(), p.Agent != "":
		return false
	case p.Component == "":
		return p.IsAdmin() || p.CanWriteTile(target)
	}
	return p.Component == target && p.Via == "terminal" && p.Deployment == ""
}

// prIsAuthor gates withdrawn: element-filed PRs belong to that element
// (any of its principals); owner/user-filed ones to that human.
func prIsAuthor(p auth.Principal, m *prMeta) bool {
	if m.From.Component != "" {
		return p.Component == m.From.Component
	}
	if m.From.User != "" {
		return p.Component == "" && p.UserID == m.From.User
	}
	return p.Owner
}

func prWho(p auth.Principal) string {
	if p.Component != "" {
		if p.UserID != "" {
			return p.Component + " (" + p.UserID + ")"
		}
		return p.Component
	}
	if p.UserID != "" {
		return "user:" + p.UserID
	}
	if p.Owner {
		return "owner"
	}
	return "?"
}

func (b *Broker) prPublish(action, target string, n int, state string) {
	if b.Hub == nil {
		return
	}
	data := map[string]any{"n": n, "action": action}
	if state != "" {
		data["state"] = state
	}
	b.Hub.Publish(events.Event{Type: "pr", Component: target, Data: data})
}

// prTarget validates ?component-style target input and requires it to be a
// live component; PRs against paths that aren't components are refused (the
// store would otherwise leak arbitrary names into summaries).
func (b *Broker) prTarget(w http.ResponseWriter, target string) (string, bool) {
	target = strings.Trim(target, "/")
	if sealedRefused(w, sealedNone(target, sealedNoPRs)) {
		return "", false
	}
	if !util.ComponentPathOK(target) {
		server.WriteError(w, http.StatusBadRequest, "bad component path")
		return "", false
	}
	if _, ok := b.Reg.Component(target); !ok {
		server.WriteError(w, http.StatusNotFound, "no such component")
		return "", false
	}
	return target, true
}

func (b *Broker) prLoad(target string, n int) (*prMeta, error) {
	data, err := os.ReadFile(filepath.Join(b.prDir(target), strconv.Itoa(n), "meta.json"))
	if err != nil {
		return nil, err
	}
	var m prMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Target != target {
		// the store is keyed by CompKey, which two paths can share: a PR
		// is its own target's only (registry tilenames.go)
		return nil, fs.ErrNotExist
	}
	return &m, nil
}

func (b *Broker) prSave(m *prMeta) error {
	dir := filepath.Join(b.prDir(m.Target), strconv.Itoa(m.Number))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	defer b.prOpen.forget(m.Target) // its count of open PRs (OpenPRs)
	return prWriteFile(filepath.Join(dir, "meta.json"), data)
}

// prCounts keeps how many PRs are open per tile (OpenPRs).
type prCounts struct {
	mu   sync.Mutex
	open map[string]int
	gen  uint64 // moves with every write: a count read while one was made isn't kept
}

func (c *prCounts) get(tile string) (n int, known bool, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, known = c.open[tile]
	return n, known, c.gen
}

func (c *prCounts) put(tile string, n int, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if c.open == nil {
		c.open = map[string]int{}
	}
	c.open[tile] = n
}

func (c *prCounts) forget(tile string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	delete(c.open, tile)
}

// prList reads every PR meta under one target dir, newest first.
func (b *Broker) prList(target string) []*prMeta {
	ents, err := os.ReadDir(b.prDir(target))
	if err != nil {
		return nil
	}
	var out []*prMeta
	for _, e := range ents {
		n, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}
		if m, err := b.prLoad(target, n); err == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number > out[j].Number })
	return out
}

// prTargets maps the store back to target paths by reading one meta per
// target dir (CompKey is one-way, so the path lives in the metas).
func (b *Broker) prTargets() []string {
	ents, err := os.ReadDir(b.prsRoot())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		sub, err := os.ReadDir(filepath.Join(b.prsRoot(), e.Name()))
		if err != nil {
			continue
		}
		for _, s := range sub {
			data, err := os.ReadFile(filepath.Join(b.prsRoot(), e.Name(), s.Name(), "meta.json"))
			if err != nil {
				continue
			}
			var m prMeta
			if json.Unmarshal(data, &m) == nil && m.Target != "" {
				out = append(out, m.Target)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// POST /code/prs {target, title, message?, base?, series} — open a proposal.
// Gate: canReadPRs (read = suggest, D48). The series must be a git patch
// (format-patch mbox or raw diff) and is stored verbatim.
func (b *Broker) apiPROpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target  string `json:"target"`
		Title   string `json:"title"`
		Message string `json:"message"`
		Base    string `json:"base"`
		Series  string `json:"series"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPRSeriesBytes+256<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "bad request: "+err.Error())
		return
	}
	target, ok := b.prTarget(w, body.Target)
	if !ok {
		return
	}
	p := auth.PrincipalOf(r)
	if !b.canReadPRs(p, target) {
		server.WriteError(w, http.StatusForbidden, "proposing changes to "+target+" needs read access to it (or a code:"+target+" grant)", "/docs/protocol.md")
		return
	}
	title := strings.TrimSpace(body.Title)
	switch {
	case title == "" || len(title) > 200:
		server.WriteError(w, http.StatusBadRequest, "title required (≤200 chars)")
		return
	case len(body.Message) > maxPRTextBytes:
		server.WriteError(w, http.StatusBadRequest, "message too large")
		return
	case len(body.Series) > maxPRSeriesBytes:
		server.WriteError(w, http.StatusRequestEntityTooLarge, "series exceeds 4 MiB — split the proposal")
		return
	case !strings.Contains(body.Series, "diff --git "):
		server.WriteError(w, http.StatusBadRequest, "series is not a git patch (expected format-patch/mbox output containing \"diff --git\")")
		return
	}
	now := time.Now().UTC()
	m := &prMeta{
		Target:  target,
		From:    prFrom{Component: p.Component, User: p.UserID, Via: p.Via},
		Title:   title,
		Message: strings.TrimSpace(body.Message),
		Base:    strings.TrimSpace(body.Base),
		State:   "open",
		Created: now,
		Updated: now,
	}

	b.prsMu.Lock()
	err := b.prCreateLocked(m, body.Series)
	b.prsMu.Unlock()
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	b.prPublish("open", target, m.Number, "")
	server.WriteJSON(w, http.StatusOK, m)
}

// prCreateLocked assigns the next per-target number and stores series + meta.
// Callers hold prsMu and publish the open event after unlocking.
func (b *Broker) prCreateLocked(m *prMeta, series string) error {
	n := 1
	if ents, err := os.ReadDir(b.prDir(m.Target)); err == nil {
		for _, e := range ents {
			if v, err := strconv.Atoi(e.Name()); err == nil && v >= n {
				n = v + 1
			}
		}
	}
	m.Number = n
	dir := filepath.Join(b.prDir(m.Target), strconv.Itoa(n))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := prWriteFile(filepath.Join(dir, "series.mbox"), []byte(series)); err != nil {
		return err
	}
	return b.prSave(m)
}

// ProposeBuiltinPR files a pending builtin update as a PR against its install
// path (update mode "pr" — manual propose, D49). Idempotent per (unit, embed
// hash): an open proposal with the same content is returned as-is; open
// proposals for an older embed are auto-withdrawn as superseded first. The
// filing principal is recorded as From (who clicked propose); Kind marks the
// proposal so the merged-close refreshes update tracking (apiPRState). When
// upstream changed nothing but a manifest's partition, which an update never
// changes (PD-52), there is nothing to propose: the version is recorded at
// once (the tile's files are what a merge would leave) and notes say so.
func (b *Broker) ProposeBuiltinPR(id string, p auth.Principal) (*prMeta, []string, error) {
	prop, err := b.updater.Propose(id)
	if err != nil {
		return nil, nil, err
	}
	if prop.Series == "" { // nothing to propose: what the tile holds is recorded; anything else stays offered, said
		pending, err := b.updater.RecordApplied(id, prop.ToHash)
		notes := prop.Notes
		if len(pending) > 0 {
			notes = append(notes, "nothing could be proposed for "+strings.Join(pending, ", ")+
				": each stays offered as an update (its note in the updates list says why)")
		}
		return nil, notes, err
	}
	m, err := b.fileBuiltinPR(id, p, prop)
	return m, nil, err
}

// fileBuiltinPR files prop (ProposeBuiltinPR).
func (b *Broker) fileBuiltinPR(id string, p auth.Principal, prop *builtins.Proposal) (*prMeta, error) {
	target := prop.InstallPath
	if _, ok := b.Reg.Component(target); !ok {
		return nil, fmt.Errorf("update target %s is not a component", target)
	}
	now := time.Now().UTC()
	var superseded []int

	b.prsMu.Lock()
	for _, m := range b.prList(target) {
		if m.State != "open" || m.Kind != "builtin-update" || m.Builtin != id {
			continue
		}
		if m.ToHash == prop.ToHash {
			b.prsMu.Unlock()
			return m, nil
		}
		m.State = "withdrawn"
		m.Updated = now
		m.Events = append(m.Events, prEvent{TS: now, Who: "xbin", Type: "state",
			State: "withdrawn", Body: "superseded by a newer builtin update"})
		if err := b.prSave(m); err != nil {
			b.prsMu.Unlock()
			return nil, err
		}
		superseded = append(superseded, m.Number)
	}
	m := &prMeta{
		Target:  target,
		From:    prFrom{Component: p.Component, User: p.UserID, Via: p.Via},
		Title:   prop.Title,
		Message: prop.Message,
		State:   "open",
		Created: now, Updated: now,
		Kind: "builtin-update", Builtin: id,
		ToVersion: prop.ToVersion, ToHash: prop.ToHash,
	}
	err := b.prCreateLocked(m, prop.Series)
	b.prsMu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, n := range superseded {
		b.prPublish("state", target, n, "withdrawn")
	}
	b.prPublish("open", target, m.Number, "")
	return m, nil
}

// GET /code/prs?target=<path>[&state=open|merged|rejected|withdrawn][&brief=1]
// — a target's PRs (brief: without their text and thread, a count of its
// comments instead); or ?from=1 — the caller's own outgoing PRs across targets;
// admins with neither param get everything.
func (b *Broker) apiPRList(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	state := r.URL.Query().Get("state")
	filter := func(list []*prMeta) []*prMeta {
		if state == "" {
			return list
		}
		out := []*prMeta{}
		for _, m := range list {
			if m.State == state {
				out = append(out, m)
			}
		}
		return out
	}

	if target := r.URL.Query().Get("target"); target != "" {
		target, ok := b.prTarget(w, target)
		if !ok {
			return
		}
		if !b.canReadPRs(p, target) {
			server.WriteError(w, http.StatusForbidden, "no read access to "+target)
			return
		}
		list := filter(b.prList(target))
		for i, m := range list {
			list[i] = b.prForAgent(p, m)
		}
		if r.URL.Query().Get("brief") != "" {
			rows := make([]prBriefRow, len(list))
			for i, m := range list {
				rows[i] = prBrief(m)
			}
			server.WriteJSON(w, http.StatusOK, map[string]any{"target": target, "prs": rows})
			return
		}
		server.WriteJSON(w, http.StatusOK, map[string]any{"target": target, "prs": list})
		return
	}
	if p.Agent != "" { // a person's agent reads one tile's at a time: the gate judged that tile
		server.WriteError(w, http.StatusBadRequest, "need ?target=<component>")
		return
	}

	mine := r.URL.Query().Get("from") != ""
	if !mine && !p.IsAdmin() {
		server.WriteError(w, http.StatusBadRequest, "need ?target=<component> or ?from=1")
		return
	}
	all := []*prMeta{}
	for _, target := range b.prTargets() {
		for _, m := range filter(b.prList(target)) {
			if mine && !prIsAuthor(p, m) {
				continue
			}
			all = append(all, m)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Updated.After(all[j].Updated) })
	server.WriteJSON(w, http.StatusOK, map[string]any{"prs": all})
}

// GET /code/prs/summary — open-PR counts per component the caller can see;
// feeds the shell's sidebar badges.
func (b *Broker) apiPRSummary(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	counts := map[string]int{}
	for _, target := range b.prTargets() {
		if !b.canReadPRs(p, target) {
			continue
		}
		n := 0
		for _, m := range b.prList(target) {
			if m.State == "open" {
				n++
			}
		}
		if n > 0 {
			counts[target] = n
		}
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"counts": counts})
}

// prByQuery resolves ?target=&n= and gates on canReadPRs.
func (b *Broker) prByQuery(w http.ResponseWriter, r *http.Request) (*prMeta, bool) {
	target, ok := b.prTarget(w, r.URL.Query().Get("target"))
	if !ok {
		return nil, false
	}
	if !b.canReadPRs(auth.PrincipalOf(r), target) {
		server.WriteError(w, http.StatusForbidden, "no read access to "+target)
		return nil, false
	}
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if err != nil || n < 1 {
		server.WriteError(w, http.StatusBadRequest, "bad pr number")
		return nil, false
	}
	m, err := b.prLoad(target, n)
	if err != nil {
		server.WriteError(w, http.StatusNotFound, "no such pr")
		return nil, false
	}
	return m, true
}

// GET /code/pr?target=<path>&n=<n> — full meta + review thread.
func (b *Broker) apiPRGet(w http.ResponseWriter, r *http.Request) {
	if m, ok := b.prByQuery(w, r); ok {
		server.WriteJSON(w, http.StatusOK, b.prForAgent(auth.PrincipalOf(r), m))
	}
}

// GET /code/pr/series?target=<path>&n=<n> — the raw patch series, verbatim
// (pipe into `git am --3way` after review).
func (b *Broker) apiPRSeries(w http.ResponseWriter, r *http.Request) {
	m, ok := b.prByQuery(w, r)
	if !ok {
		return
	}
	data, err := os.ReadFile(filepath.Join(b.prDir(m.Target), strconv.Itoa(m.Number), "series.mbox"))
	if err != nil {
		server.WriteError(w, http.StatusNotFound, "series missing")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(data)
}

// POST /code/pr/comment {target, n, body} — review feedback, either
// direction. Anyone who can see the PR can comment; the thread is the
// author↔maintainer channel ("needs X before this can land").
func (b *Broker) apiPRComment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target string `json:"target"`
		N      int    `json:"n"`
		Body   string `json:"body"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPRTextBytes+4<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "bad request: "+err.Error())
		return
	}
	text := strings.TrimSpace(body.Body)
	if text == "" || len(text) > maxPRTextBytes {
		server.WriteError(w, http.StatusBadRequest, "comment required (≤64 KiB)")
		return
	}
	target, ok := b.prTarget(w, body.Target)
	if !ok {
		return
	}
	p := auth.PrincipalOf(r)
	if !b.canReadPRs(p, target) {
		server.WriteError(w, http.StatusForbidden, "no read access to "+target)
		return
	}

	b.prsMu.Lock()
	m, err := b.prLoad(target, body.N)
	if err == nil {
		m.Events = append(m.Events, prEvent{TS: time.Now().UTC(), Who: prWho(p), Type: "comment", Body: text})
		m.Updated = time.Now().UTC()
		err = b.prSave(m)
	}
	b.prsMu.Unlock()
	if err != nil {
		server.WriteError(w, http.StatusNotFound, "no such pr")
		return
	}
	b.prPublish("comment", target, body.N, "")
	server.WriteJSON(w, http.StatusOK, m)
}

// POST /code/pr/state {target, n, state, comment?} — close an open PR.
// merged/rejected are the target side's call (its own principals, write-level
// users, admins); withdrawn is the author's. No reopen — refile instead.
func (b *Broker) apiPRState(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target  string `json:"target"`
		N       int    `json:"n"`
		State   string `json:"state"`
		Comment string `json:"comment"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPRTextBytes+4<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "bad request: "+err.Error())
		return
	}
	if !prStates[body.State] {
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "state must be merged, rejected, or withdrawn"})
		return
	}
	if len(body.Comment) > maxPRTextBytes {
		server.WriteError(w, http.StatusBadRequest, "comment too large")
		return
	}
	target, ok := b.prTarget(w, body.Target)
	if !ok {
		return
	}
	p := auth.PrincipalOf(r)

	b.prsMu.Lock()
	m, err := b.prLoad(target, body.N)
	if err != nil {
		b.prsMu.Unlock()
		server.WriteError(w, http.StatusNotFound, "no such pr")
		return
	}
	allowed := false
	who := "the target side (its terminal, a write-level user, or an admin)"
	switch {
	case body.State == "withdrawn":
		allowed, who = prIsAuthor(p, m) || p.IsAdmin(), "the PR's author"
	case body.State == "merged" && m.Kind == "builtin-update":
		allowed, who = canMergeBuiltinUpdate(p, target), "a person's (an admin, someone who may write the tile, or their terminal session in it) — never the tile's own code"
	default:
		allowed = b.canDecidePR(p, target)
	}
	if !allowed {
		b.prsMu.Unlock()
		server.WriteError(w, http.StatusForbidden, body.State+" is "+who+"'s call")
		return
	}
	if m.State != "open" {
		b.prsMu.Unlock()
		server.WriteError(w, http.StatusConflict, "pr is already "+m.State)
		return
	}
	now := time.Now().UTC()
	m.State = body.State
	m.Updated = now
	m.Events = append(m.Events, prEvent{TS: now, Who: prWho(p), Type: "state", State: body.State, Body: strings.TrimSpace(body.Comment)})
	err = b.prSave(m)
	b.prsMu.Unlock()
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// A builtin-update proposal closing merged means the tile's plane applied
	// and committed the new version — NOW refresh update tracking (base
	// snapshot + marker), after resolution rather than before (the old
	// ApplyMerge recorded eagerly, leaving markers behind a "current" base).
	// Failure (e.g. the embed moved on) keeps the update offered — log only.
	if body.State == "merged" && m.Kind == "builtin-update" && b.updater != nil {
		pending, rerr := b.updater.RecordApplied(m.Builtin, m.ToHash)
		if rerr != nil {
			slog.Warn("builtin-update PR merged, provenance not refreshed",
				"builtin", m.Builtin, "pr", m.Number, "err", rerr)
		}
		if len(pending) > 0 { // what the tile doesn't hold stays offered (RecordApplied)
			b.prsMu.Lock()
			if cur, err := b.prLoad(target, body.N); err == nil {
				cur.Pending = pending
				if err := b.prSave(cur); err == nil {
					m = cur
				}
			}
			b.prsMu.Unlock()
		}
	}
	b.prPublish("state", target, body.N, body.State)
	server.WriteJSON(w, http.StatusOK, m)
}
