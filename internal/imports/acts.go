package imports

// acts.go — what people do to an import (spec §4.5), and what they read of
// it (GET /imports's items). Who may is the caller's to decide; each act
// takes the actor's ref ("user:ana") as by.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

// UpdateRequest is a person's "Update now" or "Roll back".
type UpdateRequest struct {
	// To is the version: a tag, a commit or its first 7+ hex digits; ""
	// the newest version seen. One newer than the tile runs is an update;
	// any other (a version it ran before, named by its full commit id or a
	// version tag) is a roll back, and updates are held there.
	To string
	// Expect is the commit the tile must run now ("": any) — a person
	// answering what they saw.
	Expect   string
	By       string
	Reviewed bool // a person reviewed it: installed even where a person must decide
	// Principal is the person who decided, when one did (deployments.
	// ImportInstall.Principal): their right to manage the import is judged
	// again where the swap commits. nil: xbind's own.
	Principal *auth.Principal
}

// Update installs a version now, whatever the wait, the mode, a failure
// or a review (spec §4.5): an update clears failed and a hold; a roll back
// holds at the version it installs. → the deploy (the build goes on after
// it returns; the item's state records its end).
func (s *Service) Update(ctx context.Context, tile string, r UpdateRequest) (int64, Item, error) {
	ctx, stop := s.bound(ctx)
	defer stop()
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return 0, Item{}, notImported(tile)
	}
	cur := it.Import.Current
	if r.Expect != "" && !names(cur.Commit, cur.Tag, r.Expect) {
		return 0, s.item(tile), refuse("moved", "%s now runs %s: look at it again before updating.", tile, Version(cur.Commit, cur.Tag))
	}
	if m := s.snapshot(it).Moved; m != nil { // nothing installs from an address that redirects, a roll back neither
		return 0, s.item(tile), movedRefusal(it.Import, m)
	}
	target, rollback, err := s.resolve(ctx, it, r.To)
	if err != nil {
		return 0, s.item(tile), err
	}
	now := s.clock.Now()
	o := deployments.ImportInstall{By: r.By, Reviewed: r.Reviewed, Principal: r.Principal}
	if rollback {
		o.Hold = &deployments.ImportHold{Commit: target.Commit, At: stamp(now).Format(time.RFC3339), By: r.By, Why: "rolled back"}
	} else if it.Import.Hold != nil {
		o.ClearHold = true
	}
	// The slot first: once failed or review is cleared nothing blocks the
	// version, and a loop pass in between would start an install of its own
	// (unreviewed, by xbind) and leave the person refused as busy.
	run, joined, err := s.claim(ctx, tile, target, r.By)
	if err != nil {
		return 0, s.item(tile), err
	}
	if run == nil { // that version's install was under way: this is it
		return joined, s.item(tile), nil
	}
	if cur, ok := s.cfg.Plane.ImportOf(tile); !ok || cur.Import.Current.Commit == target.Commit {
		s.release(tile, run) // installed while we waited for the slot
		if !ok {
			return 0, Item{}, notImported(tile)
		}
		return 0, s.item(tile), refuse("up-to-date", "%s already runs %s.", tile, Version(target.Commit, target.Tag))
	}
	_, _, _ = s.mutate(tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		changed := st.Failed != nil || st.Review != nil && (r.Reviewed || st.Review.Commit != target.Commit)
		st.Failed = nil
		if st.Review != nil && (r.Reviewed || st.Review.Commit != target.Commit) {
			st.Review = nil
		}
		return changed
	})
	if h := s.hooks.afterClear; h != nil {
		h(tile)
	}
	s.retell(tile) // what was told is over: this install's own end is told afresh
	s.acted(tile)
	deploy, err := s.installClaimed(ctx, it, target, o, run)
	s.retell(tile)
	return deploy, s.item(tile), err
}

// resolve is the version r.To names for an update of it, and whether
// installing it is a roll back.
func (s *Service) resolve(ctx context.Context, it deployments.ImportedTile, to string) (Seen, bool, error) {
	rec := it.Import
	cur := rec.Current
	if rec.Follow.Kind == gitsrc.FollowPin {
		h, err := s.heads(ctx, it.Tile, rec.Source)
		if gitsrc.MovedTo(err) != "" {
			return Seen{}, false, movedRefusal(rec, s.movedFound(it, err, false))
		}
		if err != nil {
			return Seen{}, false, refuseUnreachable(err, "%s", sentence(remoteSentence(rec.Source, err)))
		}
		if len(h.Versions) == 0 {
			return Seen{}, false, refuse("unknown-version", "%s doesn't publish %s.", rec.Spec, followWords(rec.Follow))
		}
		v := h.Versions[0]
		switch {
		case to != "" && !names(v.Commit, v.Tag, to):
			return Seen{}, false, refuse("pinned", "%s is pinned to %s: it doesn't update. Change what it follows to run another version.", it.Tile, Version(v.Commit, v.Tag))
		case v.Commit == cur.Commit:
			return Seen{}, false, refuse("up-to-date", "%s already runs %s.", it.Tile, Version(v.Commit, v.Tag))
		}
		return Seen{Commit: v.Commit, Tag: v.Tag, Subject: v.Subject}, false, nil
	}
	st := s.snapshot(it)
	if err := oneVersion(rec.Spec, to, st.Seen, s.ran(ctx, it.Tile, to)); err != nil {
		return Seen{}, false, err
	}
	if e := find(st, to); e != nil {
		return *e, false, nil
	}
	if to != "" && names(cur.Commit, cur.Tag, to) {
		return Seen{}, false, refuse("up-to-date", "%s already runs %s.", it.Tile, Version(cur.Commit, cur.Tag))
	}
	// not among what was seen: look now
	h, herr := s.heads(ctx, it.Tile, rec.Source)
	if gitsrc.MovedTo(herr) != "" {
		return Seen{}, false, movedRefusal(rec, s.movedFound(it, herr, false))
	}
	if herr == nil {
		now := s.clock.Now()
		var ob Observation
		_, st, _ = s.mutate(it.Tile, &rec, func(cur deployments.ImportedTile, st *State) bool {
			*st, ob = Observe(cur.Import, *st, h, now)
			return len(ob.Added) > 0 || len(ob.Dropped) > 0
		})
		for _, e := range ob.Added {
			s.publish(it.Tile, OpAvailable, versionData(e.Commit, e.Tag, nil))
		}
		if e := find(st, to); e != nil {
			return *e, false, nil
		}
	}
	unreachable := func() error {
		return refuseUnreachable(herr, "%s", sentence(remoteSentence(rec.Source, herr)))
	}
	if to == "" {
		if herr != nil {
			return Seen{}, false, unreachable()
		}
		return Seen{}, false, refuse("up-to-date", "%s already runs the newest version %s publishes (%s).", it.Tile, rec.Spec, Version(cur.Commit, cur.Tag))
	}
	// A roll back names a version the tile ran before, and only one: the
	// deploy log's. A commit the host would hand out by its id is no
	// version — on some hosts a fork's commits are fetchable through the
	// parent repository — and a version tag the tile never ran is installed
	// by pinning it, which the repository is asked about first.
	for _, v := range s.cfg.Plane.ImportRan(ctx, it.Tile) {
		if v.Commit != cur.Commit && names(v.Commit, v.Tag, to) {
			return Seen{Commit: v.Commit, Tag: v.Tag, Subject: v.Subject}, true, nil
		}
	}
	if herr != nil {
		return Seen{}, false, unreachable()
	}
	return Seen{}, false, refuse("unknown-version", "%s publishes no version %q that %s has seen or ran before. An update installs a version xbind saw it publish, a roll back one the tile ran (its deploy log lists them); to run another version, pin the tile to it.", rec.Spec, cut(to, 60), it.Tile)
}

// ran is the versions tile ran, when to could be one of several: the
// first digits of a commit id. (A whole id, or a tag, needs no second look:
// the roll back reads them when it comes to it.)
func (s *Service) ran(ctx context.Context, tile, to string) []gitsrc.Version {
	if len(to) < 7 || len(to) >= 40 || !isHex(to) {
		return nil
	}
	return s.cfg.Plane.ImportRan(ctx, tile)
}

// oneVersion refuses a name that means more than one of the versions an
// act could install: the first digits of a commit id that two of them share.
// Seven digits are 28 bits — whoever can push to a repository can make a
// commit whose id starts like another's — so an abbreviation is a
// convenience while it names one version, and no more: read as "the newest
// one that matches", it would install a version other than the one a person
// looked at. A whole commit id always names one.
func oneVersion(spec, to string, seen []Seen, ran []gitsrc.Version) error {
	if to == "" {
		return nil
	}
	var first string
	two := func(commit, tag string) bool {
		if !names(commit, tag, to) || commit == first {
			return false
		}
		if first == "" {
			first = commit
			return false
		}
		return true
	}
	for _, e := range seen {
		if two(e.Commit, e.Tag) {
			return refuse("unknown-version", "%q names more than one version of %s (%s and %s): name the one you mean by its whole commit id.", cut(to, 60), spec, first, e.Commit)
		}
	}
	for _, v := range ran {
		if two(v.Commit, v.Tag) {
			return refuse("unknown-version", "%q names more than one version of %s (%s and %s): name the one you mean by its whole commit id.", cut(to, 60), spec, first, v.Commit)
		}
	}
	return nil
}

// find is the entry of seen to names ("": the newest), or nil.
func find(st State, to string) *Seen {
	if to == "" {
		return newest(st)
	}
	for i := len(st.Seen) - 1; i >= 0; i-- {
		if e := st.Seen[i]; names(e.Commit, e.Tag, to) {
			return &e
		}
	}
	return nil
}

// names: to is tag, or commit or its first 7+ hex digits.
func names(commit, tag, to string) bool {
	if to == "" {
		return false
	}
	if tag != "" && to == tag {
		return true
	}
	return len(to) >= 7 && isHex(to) && strings.HasPrefix(commit, strings.ToLower(to))
}

func isHex(s string) bool {
	for _, r := range strings.ToLower(s) {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return s != ""
}

// Hold stops updates at the version the tile runs until someone resumes
// them; why is the person's words ("" none).
func (s *Service) Hold(ctx context.Context, tile, by, why string) (Item, error) {
	at := stamp(s.clock.Now()).Format(time.RFC3339)
	it, err := s.cfg.Plane.SetImport(ctx, tile, by, func(r *deployments.ImportRecord) error {
		if r.Hold == nil {
			r.Hold = &deployments.ImportHold{Commit: r.Current.Commit, At: at, By: by, Why: why}
		}
		return nil
	})
	if err != nil {
		return s.item(tile), err
	}
	h := it.Import.Hold
	s.acted(tile)
	s.publish(tile, OpHeld, map[string]any{"commit": h.Commit, "by": h.By, "why": h.Why})
	s.retell(tile)
	s.Kick()
	return s.item(tile), nil
}

// Resume lets updates install again, and xbind looks at the source at
// once (the import's check is due now) instead of at its daily instant:
// what waited may install at once, and a version published while updates
// were held — or the one a roll back a moment ago left — is found without
// anyone checking by hand. A pinned import is never checked by the timer,
// so not here either.
func (s *Service) Resume(ctx context.Context, tile, by string) (Item, error) {
	if _, err := s.cfg.Plane.SetImport(ctx, tile, by, func(r *deployments.ImportRecord) error {
		r.Hold = nil
		return nil
	}); err != nil {
		return s.item(tile), err
	}
	s.acted(tile)
	now := s.clock.Now()
	_, _, _ = s.mutate(tile, nil, func(cur deployments.ImportedTile, st *State) bool {
		if cur.Import.Follow.Kind == gitsrc.FollowPin {
			return false
		}
		st.Check.Next = stamp(now)
		return true
	})
	s.publish(tile, OpResumed, map[string]any{"by": by})
	s.retell(tile)
	s.Kick()
	return s.item(tile), nil
}

// Settings changes an import's own policy (nil: as it is; empty fields
// take the workspace's) and what it follows (nil: as it is). A changed
// follow is checked first — a name the source doesn't publish changes
// nothing — then what was seen of the old one is forgotten and the new
// head installs at once, unless updates are held (spec §4.5). → the item,
// and that install's deploy.
func (s *Service) Settings(ctx context.Context, tile, by string, policy *deployments.ImportPolicy, follow *gitsrc.Follow) (Item, int64, error) {
	return s.SettingsAs(ctx, tile, by, nil, policy, follow)
}

// SettingsAs is Settings by the person p (nil: xbind's own): the install a
// changed follow starts is theirs, judged again where its swap commits.
func (s *Service) SettingsAs(ctx context.Context, tile, by string, who *auth.Principal, policy *deployments.ImportPolicy, follow *gitsrc.Follow) (Item, int64, error) {
	var pol deployments.ImportPolicy
	if policy != nil {
		var err error
		if pol, err = CheckPolicy(*policy); err != nil {
			return s.item(tile), 0, refuse("invalid", "%s", sentence(err.Error()))
		}
	}
	if follow != nil {
		if err := CheckFollow(*follow); err != nil {
			return s.item(tile), 0, refuse("invalid", "%s", sentence(err.Error()))
		}
	}
	ctx, stop := s.bound(ctx)
	defer stop()
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return Item{}, 0, notImported(tile)
	}
	changed := follow != nil && *follow != it.Import.Follow
	var h gitsrc.Heads
	if m := s.snapshot(it).Moved; changed && m != nil { // a new follow installs at once: not from an address that redirects
		return s.item(tile), 0, movedRefusal(it.Import, m)
	}
	if changed {
		src := it.Import.Source
		src.Follow = *follow
		var err error
		if h, err = s.heads(ctx, tile, src); gitsrc.MovedTo(err) != "" {
			return s.item(tile), 0, movedRefusal(it.Import, s.movedFound(it, err, false))
		} else if err != nil {
			if errors.Is(err, gitsrc.ErrUnpublished) { // a commit the host hands out and the repository doesn't publish: what to pin instead
				return s.item(tile), 0, refuse("unknown-version", "%s", sentence(firstLine(err.Error())))
			}
			if errors.Is(err, gitsrc.ErrNoRef) {
				return s.item(tile), 0, refuse("unknown-version", "%s publishes no %s.", it.Import.Spec, followWords(*follow))
			}
			return s.item(tile), 0, refuseUnreachable(err, "%s can't follow %s: %s.", tile, followWords(*follow), trimStop(remoteSentence(src, err)))
		}
		if len(h.Versions) == 0 {
			return s.item(tile), 0, refuse("unknown-version", "%s publishes no %s.", it.Import.Spec, followWords(*follow))
		}
	}
	it, err := s.cfg.Plane.SetImport(ctx, tile, by, func(r *deployments.ImportRecord) error {
		if policy != nil {
			r.Policy = pol
		}
		if follow != nil {
			r.Follow = *follow
		}
		return nil
	})
	if err != nil {
		return s.item(tile), 0, err
	}
	s.acted(tile)
	s.publish(tile, OpSettings, map[string]any{"policy": it.Import.Policy, "follow": it.Import.Follow, "by": by})
	if !changed {
		s.retell(tile)
		s.Kick() // a shorter wait or mode auto may make a version installable now
		return s.item(tile), 0, nil
	}
	now := s.clock.Now()
	p := s.policy(it)
	v := h.Versions[0]
	head := Seen{Commit: v.Commit, Tag: v.Tag, Subject: v.Subject}
	var run *installRun
	var deploy int64
	if v.Commit != it.Import.Current.Commit && it.Import.Hold == nil {
		// the slot before the new head enters seen, so the loop can't start
		// its own install of it in between (as in Update)
		if run, deploy, err = s.claim(ctx, tile, head, by); err != nil {
			return s.item(tile), 0, err
		}
	}
	var ob Observation
	it, _, _ = s.mutate(tile, &it.Import, func(cur deployments.ImportedTile, st *State) bool {
		*st, ob = Observe(cur.Import, *st, h, now) // Fit forgot the old follow's
		st.Check.Last, st.Check.Error, st.Check.Marker, st.Check.Host, st.Check.Failures, st.Check.SignIn = stamp(now), "", "", "", 0, nil
		st.Check.Next = time.Time{}
		if cur.Import.Follow.Kind != gitsrc.FollowPin {
			st.Check.Next = NextCheck(now, p.Every, s.WorkspaceID(), tile)
		}
		return true
	})
	s.publishChecked(it, ob)
	if run != nil {
		deploy, err = s.installClaimed(ctx, it, head, deployments.ImportInstall{By: by, Principal: who}, run)
	}
	s.retell(tile)
	s.Kick()
	return s.item(tile), deploy, err
}

// Fetch brings a version seen into the tile's stage and records its
// checkpoint without deploying it — for the diff of what an update
// changes. → the checkpoint ("c:…").
func (s *Service) Fetch(ctx context.Context, tile, version string) (string, error) {
	ctx, stop := s.bound(ctx)
	defer stop()
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return "", notImported(tile)
	}
	st := s.snapshot(it)
	if st.Moved != nil {
		return "", movedRefusal(it.Import, st.Moved)
	}
	if err := oneVersion(it.Import.Spec, version, st.Seen, nil); err != nil {
		return "", err
	}
	e := find(st, version)
	if e == nil || version == "" {
		return "", refuse("unknown-version", "%s hasn't seen a version %q: check for updates first.", tile, cut(version, 60))
	}
	stage, f, err := s.fetch(ctx, tile, it.Import.Source, e.Commit)
	if gitsrc.MovedTo(err) != "" {
		return "", movedRefusal(it.Import, s.movedFound(it, err, false))
	}
	if err != nil {
		return "", refuseUnreachable(err, "%s couldn't be fetched: %s.", Version(e.Commit, e.Tag), trimStop(remoteSentence(it.Import.Source, err)))
	}
	if f.Tag == "" {
		f.Tag = e.Tag
	}
	s.noteSubject(it, f.Version)
	cp, err := s.cfg.Plane.RecordImportVersion(ctx, tile, f, stage)
	if err != nil {
		if ctx.Err() == nil {
			s.dropStage(tile) // fetched, and no checkpoint: nothing will read it from the stage
		}
		return "", err
	}
	return cp, nil
}

// Detach stops following the source (spec §1): the plane makes the tile
// an ordinary one; its state, its stage and its alert go.
func (s *Service) Detach(ctx context.Context, tile, by string) error {
	s.mu.Lock()
	in := s.runLocked(tile).installing
	s.mu.Unlock()
	if in != nil {
		return refuse("busy", "An update of %s to %s is being installed; stop following it once that is done.", tile, Version(in.Commit, in.Tag))
	}
	if err := s.cfg.Plane.DetachImport(ctx, tile, by); err != nil {
		return err
	}
	s.Reset(tile) // the plane told us too (ImportGone), and published detached itself
	return nil
}

// Reset forgets everything of tile's import here: the state file, the
// stage, the alert, the cache. For detach, and the per-tile hooks (a tile
// created at the path, a tile gone).
func (s *Service) Reset(tile string) {
	tr := s.run(tile)
	tr.stMu.Lock()
	if err := s.store.Remove(tile); err != nil {
		s.log.Warn("imports: can't remove a state file", "tile", tile, "err", err)
	}
	if err := s.cfg.Remote.RemoveStage(util.TileKey(tile)); err != nil {
		s.log.Warn("imports: can't remove a stage", "tile", tile, "err", err)
	}
	s.mu.Lock()
	tr.st, tr.last, tr.alert, tr.synced = nil, nil, "", true
	s.mu.Unlock()
	s.cfg.Notifier.Alert(tile, nil)
	tr.stMu.Unlock()
	s.Kick()
}

// Item is one import as GET /imports lists it (spec §5; `can` is the
// route's).
type Item struct {
	Tile       string                   `json:"tile"`
	Import     deployments.ImportRecord `json:"import"`
	State      State                    `json:"state"`
	Effective  PolicyWire               `json:"effective"`
	Next       *Next                    `json:"next,omitempty"`
	Installing *Installing              `json:"installing,omitempty"`
}

// Next is the newest version seen: what an update would install.
type Next struct {
	Commit  string    `json:"commit"`
	Tag     string    `json:"tag,omitempty"`
	Subject string    `json:"subject,omitempty"`
	Seen    time.Time `json:"seen"`
	// InstallsAt is when it installs by itself (mode auto, not held, not
	// failed or waiting for a review); in the past: as soon as it can.
	InstallsAt time.Time `json:"installsAt,omitzero"`
}

// Item is tile's import, false when it has none.
func (s *Service) Item(tile string) (Item, bool) {
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return Item{}, false
	}
	return s.itemOf(it, s.snapshot(it), s.clock.Now()), true
}

// Items is every import, by tile.
func (s *Service) Items() []Item {
	recs := s.cfg.Plane.Imports()
	now := s.clock.Now()
	out := make([]Item, 0, len(recs))
	for _, it := range recs {
		out = append(out, s.itemOf(it, s.snapshot(it), now))
	}
	slices.SortFunc(out, func(a, b Item) int { return cmp.Compare(a.Tile, b.Tile) })
	return out
}

// Defaults is the workspace's defaults as they apply (GET /imports's
// defaults).
func (s *Service) Defaults() PolicyWire {
	p, err := Effective(s.cfg.Settings.ImportDefaults(), deployments.ImportPolicy{})
	w := p.Wire()
	if err != nil {
		w.Error = err.Error()
	}
	return w
}

func (s *Service) item(tile string) Item {
	it, _ := s.Item(tile)
	return it
}

func (s *Service) itemOf(it deployments.ImportedTile, st State, now time.Time) Item {
	p, perr := Effective(s.cfg.Settings.ImportDefaults(), it.Import.Policy)
	out := Item{Tile: it.Tile, Import: it.Import, State: st, Effective: p.Wire()}
	if perr != nil {
		out.Effective.Error = perr.Error()
	}
	if n := newest(st); n != nil {
		out.Next = &Next{Commit: n.Commit, Tag: n.Tag, Subject: n.Subject, Seen: n.Seen}
		if p.Mode == deployments.ImportAuto && it.Import.Hold == nil && st.Moved == nil && it.Import.Follow.Kind != gitsrc.FollowPin && !blocked(st, n.Commit) {
			out.Next.InstallsAt = n.Seen.Add(p.Wait)
		}
	}
	s.mu.Lock()
	if in := s.runLocked(it.Tile).installing; in != nil {
		c := in.Installing
		out.Installing = &c
	}
	s.mu.Unlock()
	return out
}

// sentence is s as a sentence of its own: a capital, one full stop.
func sentence(s string) string {
	s = trimStop(s)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}
