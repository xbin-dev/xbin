package runner

// together_again.go — a start in a group that is tried once more. Tiles that
// go live together can each be right and one of them still not start: its new
// version asks another's new one while it starts (it reads its settings from
// a new address there), and what answers is that tile's old version, which
// serves until all are up. So a version that didn't start is started once
// more after the others have taken over, and nobody is told before: no
// build-error, no failed state, no answer (Together). Only when that start
// fails too it has failed, and its retries begin (retry.go).
//
// The others don't wait for it meanwhile (the stage out), and who asks its
// tile is served by the version before it. Where none serves, a request has
// the start's error at once, as after any failed start: it may be another
// member's start that asks. Nor does such a tile wait longer than any failed
// start does for its first retry: its group can take minutes.
//
// Only a start that began while others of its group may still have had their
// old version is tried once more. A tile that a turn's end builds beside the
// group, since nothing of it runs (later), can meet one as well.

// onceMore is a state's part of it (under the state's mu).
type onceMore struct {
	with   *group        // the group whose change its next start is part of; nil: none's
	early  bool          // as the start under way began, others of it could have their old version
	second bool          // the start under way is the one more
	tight  bool          // …and its group had no room for all of it twice
	backs  []func() bool // what gives the change back that it is of, where s is no member any more (Change.Back)
	failed error         // why it didn't start, while it waits for the one more
}

// errLocked is what a request to s, which nothing serves, is answered without
// a build: its last build's or start's error, until a change; and why the
// start didn't that waits to be tried once more. The caller holds s.mu.
func (s *state) errLocked() error {
	switch {
	case s.tog.failed != nil && s.cur == nil:
		return s.tog.failed
	case !s.dirty:
		return s.lastErr
	}
	return nil
}

// backsLocked is what gives back the changes that s is built for
// (Change.Back), one for each; the caller holds s.mu.
func (r *Runner) backsLocked(s *state) (out []func() bool) {
	r.tog.mu.Lock()
	defer r.tog.mu.Unlock()
	m := r.tog.memberLocked(s)
	if m == nil {
		return s.tog.backs
	}
	for by := range m.backs {
		out = append(out, m.backs[by])
	}
	return out
}

// sayStart publishes that a build of s begins.
func (r *Runner) sayStart(s *state) {
	s.mu.Lock()
	s.tog.said = true
	s.mu.Unlock()
	r.emitState(s, "build-start", "")
}

// startsLocked says that a start of s begins; the caller holds s.mu.
func (t *together) startsLocked(s *state) { s.tog.early = s.tog.with != nil && !t.isOver(s.tog.with) }

// isOver: g has taken over, and the members that did so together are done.
func (t *together) isOver(g *group) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	g = g.root()
	return g.gone && g.left == 0
}

// tookOver: g has taken over, with one new version at least.
func (t *together) tookOver(g *group) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return g.root().took
}

// notStarted is buildAndStart's answer for a new version of s that didn't
// start: why, once that is said, or errBuildAgain when it is started once
// more now, or what ended its wait for that.
func (r *Runner) notStarted(s *state, why error) error {
	if !isNotHad(why) {
		r.doubtBuild(s.comp) // uptodate.go
	}
	s.mu.Lock()
	early, lone := s.tog.early, s.tog.lone
	s.tog.lone = nil
	s.mu.Unlock()
	if lone != nil {
		lone()
	}
	if early {
		r.retryLog(s, "the start failed; it is started once more when the tiles that changed with it have taken over")
		if err := r.awaitOver(s, why); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.tog.onceMore = onceMore{}
	waits := s.waitsLocked(why)
	s.mu.Unlock()
	if !waits { // volumes.go: else it hasn't failed (built says that the build is over)
		r.emitState(s, "build-error", why.Error())
	}
	return why
}

// awaitOver waits until the group that s's failed start was part of has taken
// over. errBuildAgain: s is started once more. nil: it isn't, it has failed.
func (r *Runner) awaitOver(s *state, why error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.tog.with
	if g == nil {
		return nil // a build now took it out of the group (BuildNow)
	}
	m, over, err := r.arrive(s, out)
	if err != nil {
		return err // saved again meanwhile: that is built
	}
	backs := r.backsLocked(s)
	if m == nil { // it is built beside its group, or that has taken over
		over = r.tog.overOf(g)
	}
	var soon chan struct{}
	if s.cur == nil {
		soon = make(chan struct{})
		defer r.afterFunc(startRetryDelays[0], func() { close(soon) })()
	}
	at := &place{}
	s.tog.at, s.tog.failed = at, why
	defer func() { s.tog.at, s.tog.failed = nil, nil }()
	s.servedLocked()
	for {
		switch {
		case r.live.isStopping():
			return errStopping
		case s.tog.at != at:
			return errStoppedWait
		case s.tog.turns > 0:
			return nil // a deploy or a restart is its next start
		case s.dirty: // it is built again, with its one more ahead of it
			s.takeAgainLocked()
			return errBuildAgain
		case closed(over) && !r.tog.tookOver(g):
			return nil // nobody it could have asked is new
		case closed(over), closed(soon), s.cur == nil && soon == nil: // or its old version has ended
			s.tog.with, s.tog.second, s.tog.tight = nil, true, r.tog.isTight(g)
			s.tog.backs = backs
			return errBuildAgain
		}
		woken := s.wokenLocked()
		s.mu.Unlock()
		select {
		case <-over:
		case <-soon:
		case <-woken:
		}
		s.mu.Lock()
	}
}
