// Package importstest is fakes of what internal/imports needs, enough to
// drive the whole Service in a test: a clock whose timers fire when it is
// moved, a remote of scripted repositories, a plane that installs what it
// is given, a notifier and settings that record. Every call is recorded
// with the clock's time.
package importstest

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// ID is a stable 40-hex commit id named by s.
func ID(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// --- the clock ---------------------------------------------------------------

// Clock is a clock that moves only when told; a timer fires when the
// clock reaches its instant.
type Clock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*timer
}

// NewClock is a clock at t.
func NewClock(t time.Time) *Clock { return &Clock{now: t} }

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// NewTimer fires at now+d (at once when d ≤ 0).
func (c *Clock) NewTimer(d time.Duration) imports.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &timer{c: c, at: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		t.done = true
		t.ch <- c.now
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

// Set moves the clock to t, forward or back; timers due by t fire.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
	var keep []*timer
	for _, tm := range c.timers {
		if tm.done {
			continue
		}
		if !tm.at.After(t) {
			tm.done = true
			tm.ch <- t
			continue
		}
		keep = append(keep, tm)
	}
	c.timers = keep
}

// Advance moves the clock d forward.
func (c *Clock) Advance(d time.Duration) { c.Set(c.Now().Add(d)) }

// Next is the instant of the earliest timer not fired or stopped.
func (c *Clock) Next() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var at time.Time
	for _, tm := range c.timers {
		if !tm.done && (at.IsZero() || tm.at.Before(at)) {
			at = tm.at
		}
	}
	return at, !at.IsZero()
}

type timer struct {
	c    *Clock
	at   time.Time
	ch   chan time.Time
	done bool
}

func (t *timer) C() <-chan time.Time { return t.ch }

func (t *timer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.done
	t.done = true
	return was
}

// --- the remote ----------------------------------------------------------------

// Remote is repositories by URL, each with branches (histories, oldest
// first) and tags.
type Remote struct {
	mu     sync.Mutex
	clock  *Clock
	repos  map[string]*repo
	fails  map[string]error  // by URL: every call fails
	opFail map[string]error  // by URL and op: that call fails (FailOp)
	moved  map[string]string // by URL: where a check says it answers now (Move)
	calls  []Call
	stages map[string]bool
	// Gate, when set, is called at the start of every remote call (Heads,
	// Publishes, Fetch) without the fake's lock: a test holds calls there.
	Gate func(op string, src gitsrc.Source)
}

type repo struct {
	branches map[string][]gitsrc.Version
	tags     map[string]string // tag → commit
	versions map[string]gitsrc.Version
}

// Call is one remote call.
type Call struct {
	Op     string // heads, publishes, fetch
	URL    string
	Folder string
	Follow gitsrc.Follow
	Commit string
	At     time.Time
	Scope  gitsrc.Scope // who the call was for (gitsrc.WithScope)
}

// NewRemote is a remote with no repositories.
func NewRemote(c *Clock) *Remote {
	return &Remote{clock: c, repos: map[string]*repo{}, fails: map[string]error{}, stages: map[string]bool{}}
}

func (r *Remote) repoLocked(url string) *repo {
	rp := r.repos[url]
	if rp == nil {
		rp = &repo{branches: map[string][]gitsrc.Version{}, tags: map[string]string{}, versions: map[string]gitsrc.Version{}}
		r.repos[url] = rp
	}
	return rp
}

// Commit adds a commit named name (its id ID(url+name)) on top of branch.
func (r *Remote) Commit(url, branch, name string) gitsrc.Version {
	r.mu.Lock()
	defer r.mu.Unlock()
	rp := r.repoLocked(url)
	v := gitsrc.Version{Commit: ID(url + "\x00" + name), Subject: name, Committed: r.clock.Now().UTC().Format(time.RFC3339)}
	rp.versions[v.Commit] = v
	rp.branches[branch] = append(rp.branches[branch], v)
	return v
}

// Reset moves branch back so that its first keep commits remain (a force
// push).
func (r *Remote) Reset(url, branch string, keep int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rp := r.repoLocked(url)
	rp.branches[branch] = rp.branches[branch][:keep]
}

// Tag points tag at commit.
func (r *Remote) Tag(url, tag, commit string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.repoLocked(url).tags[tag] = commit
}

// Untag deletes tag.
func (r *Remote) Untag(url, tag string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.repoLocked(url).tags, tag)
}

// Move makes url redirect to to ("" undoes it): every call on url ends as
// gitsrc's does on an import's address that redirects — ErrMoved naming
// to, nothing asked there (the review of 2026-12-07).
func (r *Remote) Move(url, to string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.moved == nil {
		r.moved = map[string]string{}
	}
	r.moved[url] = to
}

// Rename moves the repository at url to to, its history with it, and url
// redirects there (Move): a repository renamed on its host.
func (r *Remote) Rename(url, to string) {
	r.mu.Lock()
	r.repos[to] = r.repoLocked(url)
	delete(r.repos, url)
	r.mu.Unlock()
	r.Move(url, to)
}

// Take makes url a repository of its own again, empty, redirecting
// nowhere: someone took a name a renamed repository left behind.
func (r *Remote) Take(url string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.moved, url)
	delete(r.repos, url)
	r.repoLocked(url)
}

// Fail makes every call to url fail with err (nil: answer again).
func (r *Remote) Fail(url string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		delete(r.fails, url)
		return
	}
	r.fails[url] = err
}

// FailOp makes url's calls of one kind ("heads", "publishes", "fetch") fail
// with err (nil: answer again): a repository that lists what it publishes
// and can't be fetched from.
func (r *Remote) FailOp(url, op string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.opFail == nil {
		r.opFail = map[string]error{}
	}
	if err == nil {
		delete(r.opFail, url+"\x00"+op)
		return
	}
	r.opFail[url+"\x00"+op] = err
}

// Calls is every call made (op "" for all), in order.
func (r *Remote) Calls(op string) []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Call
	for _, c := range r.calls {
		if op == "" || c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

// Stages is the stages made and not removed.
func (r *Remote) Stages() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(maps.Keys(r.stages))
}

func (r *Remote) begin(ctx context.Context, op string, src gitsrc.Source, commit string) (*repo, error) {
	if g := r.Gate; g != nil {
		g(op, src)
	}
	r.mu.Lock()
	r.calls = append(r.calls, Call{Op: op, URL: src.URL, Folder: src.Folder, Follow: src.Follow, Commit: commit, At: r.clock.Now(), Scope: gitsrc.ScopeOf(ctx)})
	err := r.fails[src.URL]
	if err == nil {
		err = r.opFail[src.URL+"\x00"+op]
	}
	if to := r.moved[src.URL]; err == nil && to != "" {
		err = &gitsrc.Error{Kind: gitsrc.ErrMoved, MovedTo: to, Msg: src.URL + " answers at " + to + " now: the repository moved."}
	}
	rp := r.repos[src.URL]
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if rp == nil {
		return nil, fmt.Errorf("fatal: repository '%s' not found: %w", src.URL, gitsrc.ErrUnreachable)
	}
	return rp, nil
}

// versionTags is rp's version tags as versions, newest first.
func (r *Remote) versionTagsLocked(rp *repo) []gitsrc.Version {
	var out []gitsrc.Version
	for tag, commit := range rp.tags {
		v := rp.versions[commit]
		v.Tag = tag
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b gitsrc.Version) int {
		switch {
		case util.VersionLess(a.Tag, b.Tag):
			return 1
		case util.VersionLess(b.Tag, a.Tag):
			return -1
		}
		return strings.Compare(a.Tag, b.Tag)
	})
	return out
}

func (r *Remote) Heads(ctx context.Context, src gitsrc.Source) (h gitsrc.Heads, err error) {
	rp, err := r.begin(ctx, "heads", src, "")
	if err != nil {
		return gitsrc.Heads{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch src.Follow.Kind {
	case gitsrc.FollowBranch:
		h := rp.branches[src.Follow.Name]
		if len(h) == 0 {
			return gitsrc.Heads{}, fmt.Errorf("no branch %s: %w", src.Follow.Name, gitsrc.ErrNoRef)
		}
		return gitsrc.Heads{Versions: []gitsrc.Version{h[len(h)-1]}}, nil
	case gitsrc.FollowTags:
		return gitsrc.Heads{Versions: r.versionTagsLocked(rp)}, nil
	case gitsrc.FollowPin:
		if commit, ok := rp.tags[src.Follow.Name]; ok {
			v := rp.versions[commit]
			v.Tag = src.Follow.Name
			var newer []string
			for _, t := range r.versionTagsLocked(rp) {
				if util.VersionLess(src.Follow.Name, t.Tag) {
					newer = append(newer, t.Tag)
				}
			}
			return gitsrc.Heads{Versions: []gitsrc.Version{v}, NewerTags: newer}, nil
		}
		if v, ok := rp.versions[src.Follow.Name]; ok {
			return gitsrc.Heads{Versions: []gitsrc.Version{v}}, nil
		}
		return gitsrc.Heads{}, fmt.Errorf("no tag or commit %s: %w", src.Follow.Name, gitsrc.ErrNoRef)
	}
	return gitsrc.Heads{}, fmt.Errorf("follows %q", src.Follow.Kind)
}

func (r *Remote) Publishes(ctx context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (bool, error) {
	rp, err := r.begin(ctx, "publishes", src, commit)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch src.Follow.Kind {
	case gitsrc.FollowBranch:
		h := rp.branches[src.Follow.Name]
		for i := len(h) - 1; i >= 0 && i >= len(h)-1000; i-- {
			if h[i].Commit == commit {
				return true, nil
			}
		}
		return false, nil
	case gitsrc.FollowTags:
		for _, c := range rp.tags {
			if c == commit {
				return true, nil
			}
		}
		return false, nil
	}
	return rp.tags[src.Follow.Name] == commit || src.Follow.Name == commit, nil
}

func (r *Remote) Fetch(ctx context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (gitsrc.Fetched, error) {
	rp, err := r.begin(ctx, "fetch", src, commit)
	if err != nil {
		return gitsrc.Fetched{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := rp.versions[commit]
	if !ok {
		return gitsrc.Fetched{}, fmt.Errorf("no commit %s: %w", commit, gitsrc.ErrNoRef)
	}
	return gitsrc.Fetched{Version: v, Tree: ID("tree" + commit), Ref: gitsrc.RefNext}, nil
}

func (r *Remote) NewStage(tileKey string) (gitsrc.Stage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stages[tileKey] = true
	return gitsrc.Stage{Dir: "stages/" + tileKey + ".git"}, nil
}

func (r *Remote) RemoveStage(tileKey string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.stages, tileKey)
	return nil
}

// --- the plane ------------------------------------------------------------------

// Plane holds import records and installs what it is given: a deploy
// ends, at WaitImport, ok (current moves, the install's hold applies) or
// with the text Fail gives.
type Plane struct {
	mu      sync.Mutex
	clock   *Clock
	recs    map[string]*deployments.ImportedTile
	deploys map[int64]Install
	next    int64
	// Fail, when it returns a text, fails the deploy of v with it.
	Fail func(tile string, v gitsrc.Version) string
	// Review, when it returns a reason, makes v a version only a person
	// may install.
	Review func(tile string, v gitsrc.Version) string
	// Hold, when set, is called at WaitImport's start without the fake's
	// lock (a test holds a build there).
	Hold func(tile string, deploy int64)
	// refuse is, by tile, the error InstallImport answers before anything is
	// deployed (RefuseInstall): what the checkpoint store's admission says.
	refuse map[string]error

	installs []Install
	events   []Event
	recorded []string
	lists    int
	ran      map[string][]gitsrc.Version // newest first: what ImportRan answers
}

// Install is one InstallImport.
type Install struct {
	Tile    string
	Version gitsrc.Version
	Opts    deployments.ImportInstall
	Deploy  int64
	At      time.Time
	Ended   bool
	OK      bool
}

// Event is one PublishImport.
type Event struct {
	Tile, Op string
	Data     map[string]any
	At       time.Time
}

// NewPlane is a plane with no imports.
func NewPlane(c *Clock) *Plane {
	return &Plane{clock: c, recs: map[string]*deployments.ImportedTile{}, deploys: map[int64]Install{}, ran: map[string][]gitsrc.Version{}}
}

// Add makes tile an imported tile with rec.
func (p *Plane) Add(tile string, rec deployments.ImportRecord) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.recs[tile] = &deployments.ImportedTile{Tile: tile, Seq: 1, Import: rec}
	p.ran[tile] = []gitsrc.Version{rec.Current.Version}
}

// Record is tile's import record.
func (p *Plane) Record(tile string) (deployments.ImportRecord, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it, ok := p.recs[tile]
	if !ok {
		return deployments.ImportRecord{}, false
	}
	return it.Import, true
}

// Installs is every InstallImport (tile "" for all), in order.
func (p *Plane) Installs(tile string) []Install {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Install
	for _, in := range p.installs {
		if tile == "" || in.Tile == tile {
			out = append(out, in)
		}
	}
	return out
}

// Events is every event (tile "" for all), in order.
func (p *Plane) Events(tile string) []Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Event
	for _, e := range p.events {
		if tile == "" || e.Tile == tile {
			out = append(out, e)
		}
	}
	return out
}

// Recorded is the checkpoints RecordImportVersion made.
func (p *Plane) Recorded() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.recorded)
}

// Lists is how many times Imports was called: the service's loop calls
// it at the start of each pass.
func (p *Plane) Lists() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lists
}

func (p *Plane) Imports() []deployments.ImportedTile {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lists++
	var out []deployments.ImportedTile
	for _, it := range p.recs {
		out = append(out, *it)
	}
	slices.SortFunc(out, func(a, b deployments.ImportedTile) int { return strings.Compare(a.Tile, b.Tile) })
	return out
}

func (p *Plane) ImportOf(tile string) (deployments.ImportedTile, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it, ok := p.recs[tile]
	if !ok {
		return deployments.ImportedTile{}, false
	}
	return *it, true
}

// RefuseInstall makes every InstallImport of tile answer err, having
// deployed nothing (nil: install again).
func (p *Plane) RefuseInstall(tile string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refuse == nil {
		p.refuse = map[string]error{}
	}
	if err == nil {
		delete(p.refuse, tile)
		return
	}
	p.refuse[tile] = err
}

func (p *Plane) InstallImport(ctx context.Context, tile string, f gitsrc.Fetched, st gitsrc.Stage, o deployments.ImportInstall) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.recs[tile]; !ok {
		return 0, fmt.Errorf("%s isn't an imported tile", tile)
	}
	if err := p.refuse[tile]; err != nil {
		return 0, err
	}
	if p.Review != nil && !o.Reviewed {
		if why := p.Review(tile, f.Version); why != "" {
			return 0, &deployments.ImportReview{Why: why}
		}
	}
	p.next++
	in := Install{Tile: tile, Version: f.Version, Opts: o, Deploy: p.next, At: p.clock.Now()}
	p.deploys[p.next] = in
	p.installs = append(p.installs, in)
	return p.next, nil
}

func (p *Plane) WaitImport(ctx context.Context, tile string, deploy int64) (bool, string, error) {
	if h := p.Hold; h != nil {
		h(tile, deploy)
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	in, ok := p.deploys[deploy]
	if !ok {
		return false, "", fmt.Errorf("no deploy %d", deploy)
	}
	text := ""
	if p.Fail != nil {
		text = p.Fail(tile, in.Version)
	}
	for i := range p.installs {
		if p.installs[i].Deploy == deploy {
			p.installs[i].Ended, p.installs[i].OK = true, text == ""
		}
	}
	if text != "" {
		return false, text, nil
	}
	it := p.recs[tile]
	if it == nil {
		return false, "the tile is gone", nil
	}
	it.Import.Current = deployments.ImportVersion{Version: in.Version, At: p.clock.Now().UTC().Format(time.RFC3339), By: in.Opts.By}
	p.ran[tile] = append([]gitsrc.Version{in.Version}, p.ran[tile]...)
	if in.Opts.Hold != nil {
		h := *in.Opts.Hold
		it.Import.Hold = &h
	} else if in.Opts.ClearHold {
		it.Import.Hold = nil
	}
	it.Seq++
	return true, "", nil
}

// ImportRan is every version installed on tile, newest first, the one it
// was added with last (a version may be there twice; the real plane's
// deploy log names each once).
func (p *Plane) ImportRan(ctx context.Context, tile string) []gitsrc.Version {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.ran[tile])
}

func (p *Plane) RecordImportVersion(ctx context.Context, tile string, f gitsrc.Fetched, st gitsrc.Stage) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cp := "c:" + f.Tree[:12]
	p.recorded = append(p.recorded, cp)
	return cp, nil
}

func (p *Plane) SetImport(ctx context.Context, tile, by string, change func(*deployments.ImportRecord) error) (deployments.ImportedTile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it, ok := p.recs[tile]
	if !ok {
		return deployments.ImportedTile{}, fmt.Errorf("%s isn't an imported tile", tile)
	}
	rec := it.Import
	if rec.Hold != nil {
		h := *rec.Hold
		rec.Hold = &h
	}
	if err := change(&rec); err != nil {
		return *it, err
	}
	it.Import = rec
	it.Seq++
	return *it, nil
}

// MoveImport points tile's import at to while it is at from, keeping the
// old spec in movedFrom (as the real plane does).
func (p *Plane) MoveImport(ctx context.Context, tile, by, from string, to gitsrc.Source) (deployments.ImportedTile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it, ok := p.recs[tile]
	if !ok {
		return deployments.ImportedTile{}, fmt.Errorf("%s isn't an imported tile", tile)
	}
	if it.Import.URL != from {
		return *it, fmt.Errorf("%s's source changed meanwhile", tile)
	}
	rec := it.Import
	rec.MovedFrom = append(slices.Clone(rec.MovedFrom), rec.Spec)
	rec.Spec, rec.URL = to.Spec, to.URL
	it.Import = rec
	it.Seq++
	p.events = append(p.events, Event{Tile: tile, Op: "record", Data: map[string]any{"by": by, "moved": to.Spec}, At: p.clock.Now()})
	return *it, nil
}

func (p *Plane) DetachImport(ctx context.Context, tile, by string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.recs[tile]; !ok {
		return fmt.Errorf("%s isn't an imported tile", tile)
	}
	delete(p.recs, tile)
	// as the real plane does: it publishes detached itself
	p.events = append(p.events, Event{Tile: tile, Op: "detached", Data: map[string]any{"by": by}, At: p.clock.Now()})
	return nil
}

func (p *Plane) PublishImport(tile, op string, data map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, Event{Tile: tile, Op: op, Data: data, At: p.clock.Now()})
}

// --- the notifier and the settings ----------------------------------------------

// Notifier keeps each tile's alert and every push.
type Notifier struct {
	mu     sync.Mutex
	alerts map[string]imports.Alert
	pushes []Push
}

// Push is one push notice.
type Push struct {
	Tile, Kind, Title, Body string
}

// NewNotifier is a notifier that told nothing yet.
func NewNotifier() *Notifier { return &Notifier{alerts: map[string]imports.Alert{}} }

func (n *Notifier) Alert(tile string, a *imports.Alert) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if a == nil {
		delete(n.alerts, tile)
		return
	}
	n.alerts[tile] = *a
}

func (n *Notifier) Push(tile, kind, title, body string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pushes = append(n.pushes, Push{Tile: tile, Kind: kind, Title: title, Body: body})
}

// AlertOf is tile's alert, false when none.
func (n *Notifier) AlertOf(tile string) (imports.Alert, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	a, ok := n.alerts[tile]
	return a, ok
}

// Pushes is every push (tile "" for all), in order.
func (n *Notifier) Pushes(tile string) []Push {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []Push
	for _, p := range n.pushes {
		if tile == "" || p.Tile == tile {
			out = append(out, p)
		}
	}
	return out
}

// Settings is the workspace's imports defaults, set by the test.
type Settings struct {
	mu sync.Mutex
	d  wssettings.ImportDefaults
}

// NewSettings is the defaults d.
func NewSettings(d wssettings.ImportDefaults) *Settings { return &Settings{d: d} }

func (s *Settings) ImportDefaults() wssettings.ImportDefaults {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d
}

// Set changes the defaults.
func (s *Settings) Set(d wssettings.ImportDefaults) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d = d
}
