package imports

// check.go — a check, the policy's decision after it, and an install: the
// work the loop does for one import, and the person's "Check for updates".

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// Check asks the import's source what it publishes now (spec §4.1) and,
// with install, applies the policy — the import's wait still counts. One
// check per tile runs at a time: a request while one runs, or within 30 s
// of its end, gets its answer (an install request only an install
// check's) — unless an act changed the import since (acted): then the
// request is a check of its own. → the item after it, and the deploy an update started (0:
// none). A check that couldn't reach the source is no error: the item's
// check.error says why. Nor is an answer shared once the hosts imports may
// reach changed (D295): allowing the host a check was refused for is what
// makes the next one different.
func (s *Service) Check(ctx context.Context, tile string, install bool) (Item, int64, error) {
	return s.check(ctx, tile, install, By)
}

func (s *Service) check(ctx context.Context, tile string, install bool, by string) (Item, int64, error) {
	reach := s.reachKey()
	s.mu.Lock()
	tr := s.runLocked(tile)
	for {
		if f := tr.checking; f != nil {
			s.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return Item{}, 0, ctx.Err()
			}
			s.mu.Lock()
			if !f.stale && (f.install || !install) && f.reach == reach {
				s.mu.Unlock()
				return s.shared(tile, f)
			}
			continue
		}
		if f := tr.last; f != nil && (f.install || !install) && f.reach == reach {
			if age := s.clock.Now().Sub(f.ended); age >= 0 && age < shareFor {
				s.mu.Unlock()
				return s.shared(tile, f)
			}
		}
		break
	}
	f := &flight{install: install, reach: reach, done: make(chan struct{})}
	tr.checking = f
	s.jobs++
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.jobDone(tile, func(tr *tileRun) {
		f.ended = s.clock.Now()
		tr.checking = nil
		if !f.stale {
			tr.last = f
		}
		close(f.done)
	})
	ctx, stop := s.bound(ctx)
	defer stop()
	f.item, f.deploy, f.err = s.runCheck(ctx, tile, install, by)
	return f.item, f.deploy, f.err
}

// reachKey is the hosts imports may reach now, as the workspace settings
// say (imports.privateHosts, imports.allowHosts): what a check's answer
// depends on beside the repository.
func (s *Service) reachKey() string {
	d := s.cfg.Settings.ImportDefaults()
	return fmt.Sprint(d.AllowsPrivateHosts(), d.AllowedHosts())
}

// shared is another check's answer for a request that came while it ran or
// soon after: what the repository said is that check's, the item is as the
// import stands now — an act since (a roll back, a hold, the install it
// started ending) shows — and the deploy it started is named while it is
// under way. A look's item is its own: it recorded nothing.
func (s *Service) shared(tile string, f *flight) (Item, int64, error) {
	if f.err == nil && f.install {
		if it, ok := s.Item(tile); ok {
			deploy := f.deploy // the update that check started: while it is under way
			if it.Installing == nil || it.Installing.Deploy != deploy {
				deploy = 0
			}
			return it, deploy, nil
		}
	}
	return f.item, f.deploy, f.err
}

func (s *Service) runCheck(ctx context.Context, tile string, install bool, by string) (Item, int64, error) {
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return Item{}, 0, notImported(tile)
	}
	src := it.Import.Source
	heads, herr := s.heads(ctx, tile, src)
	now := s.clock.Now()
	p := s.policy(it)
	if !install { // a look changes nothing
		st := s.snapshot(it)
		switch {
		case gitsrc.MovedTo(herr) != "":
			st.Moved = movedOf(it.Import, st, herr, now)
		case herr != nil:
			st.Check.Error, st.Check.SignIn = remoteSentence(src, herr), signInSaid(herr)
			st.Check.Marker, st.Check.Host = refusedHost(herr)
		default:
			st, _ = Observe(it.Import, st, heads, now)
		}
		return s.itemOf(it, st, now), 0, nil
	}
	if herr != nil && ctx.Err() != nil {
		return Item{}, 0, ctx.Err() // stopping: not a failure of the source
	}
	if gitsrc.MovedTo(herr) != "" {
		// the address redirects (the review of 2026-12-07): looked at, never
		// installed from — held, its managers told, until one follows it there
		s.movedFound(it, herr, true)
		return s.item(tile), 0, nil
	}
	if herr != nil && signInUnavailable(herr) {
		// the import's sign-in can't be used now (the vault sealed): not a
		// failure of the source — no failure counted, no alert, nothing
		// backs off; state.fetch.error says why, and xbind looks again soon
		why := remoteSentence(src, herr)
		next := s.signInWaits(it, why)
		_, _, _ = s.mutate(tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
			st.Check.Last, st.Check.Next = stamp(now), time.Time{} // a pin is checked only by a person
			if reg := NextCheck(now, p.Every, s.WorkspaceID(), tile); it.Import.Follow.Kind != gitsrc.FollowPin {
				st.Check.Next = reg
				if next.Before(reg) {
					st.Check.Next = next
				}
			}
			return true
		})
		s.publish(tile, OpChecked, map[string]any{"next": next, "error": why})
		s.retell(tile)
		return s.item(tile), 0, nil
	}
	var ob Observation
	it, _, fresh := s.mutate(tile, &it.Import, func(cur deployments.ImportedTile, st *State) bool {
		st.Check.Last = stamp(now)
		if herr != nil {
			st.Check.Failures++
			st.Check.Error, st.Check.SignIn = remoteSentence(src, herr), signInSaid(herr)
			st.Check.Marker, st.Check.Host = refusedHost(herr)
			st.Check.Next = RetryAt(now, st.Check.Failures, p.Every, s.WorkspaceID(), tile)
			return true
		}
		*st, ob = Observe(cur.Import, *st, heads, now)
		st.Check.Failures, st.Check.Error, st.Check.Marker, st.Check.Host, st.Check.SignIn = 0, "", "", "", nil
		if f := st.Fetch; f != nil && f.Failures == 0 {
			// a wait for the tile's sign-in alone (signInWaits counts no
			// failure): this look went through with it, so the wait is over —
			// whether or not a version is fetched now (one that waits out its
			// day fetches nothing yet)
			st.Fetch = nil
		}
		if cur.Import.Follow.Kind == gitsrc.FollowPin {
			st.Check.Next = time.Time{} // a pin is checked only by a person
		} else {
			st.Check.Next = NextCheck(now, p.Every, s.WorkspaceID(), tile)
		}
		return true
	})
	if !fresh { // what it follows changed meanwhile: this answer is of the old one
		return s.item(tile), 0, nil
	}
	s.publishChecked(it, ob)
	if herr == nil && by == By {
		s.recheckSignIn(ctx, tile, src) // xbind's own daily check (D296)
	}
	var deploy int64
	if herr == nil {
		var err error
		// an install that met a review or failed is in the item's state:
		// the check itself answered
		if deploy, err = s.decide(ctx, it, &heads, by); err != nil && ctx.Err() != nil {
			return Item{}, 0, ctx.Err()
		}
	}
	s.retell(tile)
	return s.item(tile), deploy, nil
}

func (s *Service) publishChecked(it deployments.ImportedTile, ob Observation) {
	st := s.snapshot(it)
	data := map[string]any{"next": st.Check.Next}
	if st.Check.Error != "" {
		data["error"] = st.Check.Error
	}
	s.publish(it.Tile, OpChecked, data)
	for _, e := range ob.Added {
		s.publish(it.Tile, OpAvailable, versionData(e.Commit, e.Tag, nil))
	}
}

// decide applies the policy to the import now: fresh is a check's answer
// (nil after a wait's end). → the deploy an update started.
func (s *Service) decide(ctx context.Context, it deployments.ImportedTile, fresh *gitsrc.Heads, by string) (int64, error) {
	now := s.clock.Now()
	p := s.policy(it)
	st := s.snapshot(it)
	if f := st.Fetch; f != nil && now.Before(f.Next) {
		return 0, nil // fetching for this tile failed: nothing more is fetched before its time (State.Fetch)
	}
	cand, after, err := Candidate(it.Import, st, p, now, fresh, func(e Seen) (bool, error) {
		return s.publishes(ctx, it.Tile, it.Import.Source, e.Commit)
	})
	if gone := dropped(st, after); len(gone) > 0 { // retracted: never installed
		_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
			st.Seen = withoutCommits(st.Seen, gone)
			return true
		})
	}
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if gitsrc.MovedTo(err) != "" { // the address redirects now: nothing installs from it
			s.movedFound(it, err, false)
			return 0, nil
		}
		why := "couldn't make sure the newest version is still published: " + remoteSentence(it.Import.Source, err)
		if signInUnavailable(err) {
			s.signInWaits(it, why) // the vault sealed: no failure of the source
		} else {
			s.fetchFailed(it, why, err) // (confirming fetches the branch's history: it backs off as a fetch does)
		}
		_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
			st.Check.Error, st.Check.SignIn = why, signInSaid(err)
			st.Check.Marker, st.Check.Host = refusedHost(err)
			return true
		})
		return 0, nil
	}
	pl := Decide(it.Import, s.snapshot(it), p, now, cand)
	if pl.Install == "" {
		return 0, nil
	}
	return s.install(ctx, it, *cand, deployments.ImportInstall{By: by})
}

// dropped is the commits of before that after doesn't hold.
func dropped(before, after State) map[string]bool {
	out := map[string]bool{}
	for _, e := range before.Seen {
		if indexOf(after.Seen, e.Commit) < 0 {
			out[e.Commit] = true
		}
	}
	return out
}

func withoutCommits(seen []Seen, gone map[string]bool) []Seen {
	var out []Seen
	for _, e := range seen {
		if !gone[e.Commit] {
			out = append(out, e)
		}
	}
	return out
}

// install claims the tile's install slot for e and installs it; an
// install of e already under way is joined (its deploy answered).
func (s *Service) install(ctx context.Context, it deployments.ImportedTile, e Seen, o deployments.ImportInstall) (int64, error) {
	run, joined, err := s.claim(ctx, it.Tile, e, o.By)
	if err != nil || run == nil {
		return joined, err
	}
	return s.installClaimed(ctx, it, e, o, run)
}

// claim takes tile's install slot for e (one install per tile at a time).
// When an install of the same version is under way it waits until that one
// is queued and answers its deploy (joined, run nil) — a person's "Update
// now" pressed while xbind installs that very version gets that install,
// not a refusal — or, when it ended without a deploy (a review, a failure),
// takes the slot itself. Another version under way: refused, busy.
func (s *Service) claim(ctx context.Context, tile string, e Seen, by string) (run *installRun, joined int64, err error) {
	s.mu.Lock()
	for {
		tr := s.runLocked(tile)
		cur := tr.installing
		if cur == nil {
			run = &installRun{Installing: Installing{Commit: e.Commit, Tag: e.Tag, By: by}, queued: make(chan struct{})}
			tr.installing = run
			s.jobs++
			s.wg.Add(1)
			s.mu.Unlock()
			return run, 0, nil
		}
		if cur.Commit != e.Commit {
			s.mu.Unlock()
			return nil, 0, refuse("busy", "An update of %s to %s is being installed; wait for it to finish.", tile, Version(cur.Commit, cur.Tag))
		}
		if cur.Deploy == 0 {
			s.mu.Unlock()
			if h := s.hooks.joining; h != nil {
				h(tile)
			}
			select {
			case <-cur.queued:
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			}
			s.mu.Lock()
		}
		if cur.Deploy != 0 {
			d := cur.Deploy
			s.mu.Unlock()
			return nil, d, nil
		}
	}
}

// release gives back a slot claim took and nothing was queued with.
func (s *Service) release(tile string, run *installRun) {
	s.jobDone(tile, func(tr *tileRun) {
		if tr.installing == run {
			tr.installing = nil
		}
		run.settleLocked()
	})
}

// installClaimed fetches version e into the tile's stage and has the plane
// deploy it to main (spec §4.4), in the slot run. It returns once the plane
// queued the deploy; a goroutine waits for its end and records it: ok, the
// record's current moved and seen loses it and every older version; not,
// failed is set and the managers told. A version only a person may install
// becomes review (the *deployments.ImportReview is returned).
func (s *Service) installClaimed(ctx context.Context, it deployments.ImportedTile, e Seen, o deployments.ImportInstall, run *installRun) (int64, error) {
	tile := it.Tile
	waiting := false
	defer func() {
		if !waiting {
			s.release(tile, run)
		}
	}()
	now := s.clock.Now()
	stage, f, err := s.fetch(ctx, tile, it.Import.Source, e.Commit)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if gitsrc.MovedTo(err) != "" { // the address redirects now: nothing installs from it
			m := s.movedFound(it, err, false)
			return 0, movedRefusal(it.Import, m)
		}
		why := remoteSentence(it.Import.Source, err)
		if signInUnavailable(err) { // the vault sealed: nothing was dialed, and nothing backs off (D296)
			next := s.signInWaits(it, why)
			return 0, refuse("unreachable", "%s couldn't be fetched: %s. It is tried again %s.", Version(e.Commit, e.Tag), trimStop(why), inWords(now, next))
		}
		// A fetch that didn't make it leaves no stage (the source removes its
		// own; whatever a Remote keeps, nothing will read it), and the tile
		// backs off: the remote sizes a fetch, and may fail every one.
		s.dropStage(tile)
		next := s.fetchFailed(it, why, err)
		if errors.Is(err, gitsrc.ErrNoFolder) { // that version isn't this tile any more: a person decides
			s.failed(it, e, why, 0)
			return 0, refuse("failed", "%s couldn't be installed: %s.", Version(e.Commit, e.Tag), trimStop(why))
		}
		_, _, _ = s.mutate(tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
			st.Check.Error, st.Check.SignIn = "couldn't fetch "+Version(e.Commit, e.Tag)+": "+why, signInSaid(err)
			st.Check.Marker, st.Check.Host = refusedHost(err)
			return true
		})
		return 0, refuseUnreachable(err, "%s couldn't be fetched: %s. It is tried again %s.", Version(e.Commit, e.Tag), trimStop(why), inWords(now, next))
	}
	if f.Tag == "" {
		f.Tag = e.Tag
	}
	s.noteSubject(it, f.Version)
	s.publish(tile, OpInstalling, versionData(e.Commit, f.Tag, map[string]any{"by": o.By}))
	deploy, err := s.cfg.Plane.InstallImport(ctx, tile, f, stage, o)
	if err != nil {
		var rv *deployments.ImportReview
		switch {
		case errors.As(err, &rv):
			s.reviewed(it, Seen{Commit: e.Commit, Tag: f.Tag}, rv.Why)
			return 0, err
		case ctx.Err() != nil:
			return 0, ctx.Err()
		}
		// Fetched, and the plane won't have it (the store's caps, a tree it
		// refuses): nothing reads that version from the stage, and a
		// repository that publishes such versions is fetched from no more
		// often than one that can't be fetched from at all.
		why := planeSentence(err)
		s.dropStage(tile)
		s.fetchFailed(it, why, nil)
		s.failed(it, Seen{Commit: e.Commit, Tag: f.Tag}, why, 0)
		return 0, refuse("failed", "%s couldn't be installed: %s.", Version(e.Commit, f.Tag), trimStop(why))
	}
	s.fetchOK(it)
	s.mu.Lock()
	run.Deploy = deploy
	run.settleLocked()
	s.mu.Unlock()
	waiting = true
	go func() {
		defer s.release(tile, run)
		ok, text, err := s.cfg.Plane.WaitImport(s.ctx, tile, deploy)
		switch {
		case err != nil:
			if s.ctx.Err() == nil {
				s.log.Warn("imports: can't learn how a deploy ended; the record says it at the next look", "tile", tile, "deploy", deploy, "err", err)
			}
		case !ok:
			s.failed(it, Seen{Commit: e.Commit, Tag: f.Tag}, deploySentence(text), deploy)
		default:
			s.updated(tile, Seen{Commit: e.Commit, Tag: f.Tag}, o.By, deploy)
		}
	}()
	return deploy, nil
}

// noteSubject keeps a fetched version's subject in seen (a check knows
// commits, not their messages).
func (s *Service) noteSubject(it deployments.ImportedTile, v gitsrc.Version) {
	if v.Subject == "" {
		return
	}
	_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		i := indexOf(st.Seen, v.Commit)
		if i < 0 || st.Seen[i].Subject == v.Subject {
			return false
		}
		st.Seen[i].Subject = v.Subject
		return true
	})
}

func (s *Service) failed(it deployments.ImportedTile, e Seen, why string, deploy int64) {
	now := s.clock.Now()
	_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		st.Failed = &Failed{Commit: e.Commit, Tag: e.Tag, Error: why, At: stamp(now), Deploy: deploy}
		if st.Review != nil && st.Review.Commit == e.Commit {
			st.Review = nil
		}
		return true
	})
	data := map[string]any{"error": why}
	if deploy != 0 {
		data["deploy"] = deploy
	}
	s.publish(it.Tile, OpFailed, versionData(e.Commit, e.Tag, data))
	s.retell(it.Tile)
}

func (s *Service) reviewed(it deployments.ImportedTile, e Seen, why string) {
	now := s.clock.Now()
	_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		st.Review = &Review{Commit: e.Commit, Tag: e.Tag, Why: why, At: stamp(now)}
		if st.Failed != nil && st.Failed.Commit == e.Commit {
			st.Failed = nil
		}
		return true
	})
	s.publish(it.Tile, OpReview, versionData(e.Commit, e.Tag, map[string]any{"why": why}))
	s.retell(it.Tile)
}

// updated records an ok install: the plane moved the record's current, so
// fitting the state to it drops the version and every older one; a failure
// or review of a version no longer ahead is over.
func (s *Service) updated(tile string, e Seen, by string, deploy int64) {
	_, _, _ = s.mutate(tile, nil, func(_ deployments.ImportedTile, st *State) bool {
		if st.Failed != nil && (st.Failed.Commit == e.Commit || indexOf(st.Seen, st.Failed.Commit) < 0) {
			st.Failed = nil
		}
		if st.Review != nil && (st.Review.Commit == e.Commit || indexOf(st.Seen, st.Review.Commit) < 0) {
			st.Review = nil
		}
		return true
	})
	s.publish(tile, OpUpdated, versionData(e.Commit, e.Tag, map[string]any{"by": by, "deploy": deploy}))
	s.retell(tile)
}

func versionData(commit, tag string, more map[string]any) map[string]any {
	d := map[string]any{"commit": commit}
	if tag != "" {
		d["tag"] = tag
	}
	for k, v := range more {
		d[k] = v
	}
	return d
}

func notImported(tile string) error {
	return refuse("not-imported", "%s isn't an imported tile.", tile)
}
