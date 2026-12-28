package agentjobs

// ops.go — what the routes and the door's tools do to jobs: list, read,
// create (a person's, on or off; a proposal of an agent's or a terminal's),
// edit, switch on and off, run now, remove. Who may call which is the
// callers' (api.go, tools.go); these take the owner they act for and touch
// only that owner's jobs.

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Errors the routes map to statuses.
var (
	ErrNotFound = errors.New("no such scheduled job of yours")
	ErrOff      = errors.New("scheduled jobs are switched off for this workspace (workspace setting agentJobs): nothing runs, and nothing can be created or switched on")
)

// errConflict is a refusal of the job's state (409), in a sentence.
type errConflict struct{ msg string }

func (e *errConflict) Error() string { return e.msg }

// IsConflict reports a refusal of the job's state (the routes' 409).
func IsConflict(err error) bool {
	var c *errConflict
	return errors.As(err, &c) || errors.Is(err, ErrOff)
}

// View is a job as the routes and tools answer it: the job, its cadence in
// words, its next due time, and whether it waits for its person.
type View struct {
	Job
	Every string `json:"every"`          // the cadence in words: "every day at 09:00"
	Next  string `json:"next,omitempty"` // RFC 3339: the next due time (absent: not on, or none comes)
	// Queued: a due run waits for a slot (the workspace's cap on runs at
	// once).
	Queued bool `json:"queued,omitempty"`
	// NeedsYou: it waits for its person — a proposal to enable, or a run
	// whose agent asked something.
	NeedsYou bool `json:"needsYou,omitempty"`
}

// view is j as answered, under s.mu.
func (s *Service) view(j *Job) View {
	v := View{Job: *j.clone()}
	v.SkipKey = ""
	v.Notify = j.notifyMode() // a job from before D347 says always, as it does
	if c, err := ParseCadence(j.Cadence, j.Timezone, s.loc, s.min); err == nil {
		v.Every = c.Words()
	} else {
		v.Every = "cron " + j.Cadence
	}
	if n := s.nextDue(j); !n.IsZero() {
		v.Next = n.Format(time.RFC3339)
	}
	v.Queued = s.isQueued(j.ID)
	v.NeedsYou = j.State == StateProposed || (j.Running != nil && j.Running.Outcome == OutcomeNeedsYou)
	return v
}

// List is owner's jobs — on tile, or all ("") — by tile, then name.
func (s *Service) List(owner, tile string) []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []View{}
	for _, j := range s.jobs {
		if j.Owner == owner && (tile == "" || j.Tile == tile) {
			out = append(out, s.view(j))
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Tile != out[b].Tile {
			return out[a].Tile < out[b].Tile
		}
		if out[a].Name != out[b].Name {
			return out[a].Name < out[b].Name
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// Get is one of owner's jobs.
func (s *Service) Get(owner, id string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, err := s.ownLocked(owner, id)
	if err != nil {
		return View{}, err
	}
	return s.view(j), nil
}

func (s *Service) ownLocked(owner, id string) (*Job, error) {
	j := s.jobs[id]
	if j == nil || j.Owner != owner || owner == "" {
		return nil, ErrNotFound
	}
	return j, nil
}

// Create makes a job of owner's on tile: state on or off (a person's own),
// or proposed (an agent's, a terminal's). by says who; in, the session an
// agent proposed it in. The workspace's switch off refuses it; so do the
// limits (MaxPerTile, the cadence's gap).
func (s *Service) Create(owner, tile string, spec Spec, state, by, in string) (View, error) {
	if owner == "" || tile == "" {
		return View{}, bad("a job needs its person and its tile")
	}
	switch state {
	case StateOn, StateOff, StateProposed:
	default:
		return View{}, bad("state is on, off or proposed")
	}
	if s.env.On != nil && !s.env.On() {
		return View{}, ErrOff
	}
	if err := spec.check(s.min, s.loc); err != nil {
		return View{}, err
	}
	if spec.Notify == "" {
		spec.Notify = NotifyFailures // a new job tells its person of failures, and when its agent asks (D347)
	}
	s.mu.Lock()
	n := 0
	for _, j := range s.jobs {
		if j.Owner == owner && j.Tile == tile {
			n++
		}
	}
	if n >= MaxPerTile {
		s.mu.Unlock()
		return View{}, &errConflict{fmt.Sprintf("you have %d scheduled jobs on %s, as many as a person may have on one tile: remove one first", n, tile)}
	}
	now := s.clock.Now().UTC()
	j := &Job{ID: newID(), Tile: tile, Owner: owner, State: state, By: by, ProposedIn: in, Created: now, Updated: now, Runs: []Run{}}
	setSpec(j, spec)
	if state == StateOn {
		j.Enabled = now
	}
	if err := s.st.write(j); err != nil {
		s.mu.Unlock()
		return View{}, fmt.Errorf("the job couldn't be saved: %w", err)
	}
	s.jobs[j.ID] = j
	v := s.view(j)
	s.mu.Unlock()
	s.log.Info("agent job created", "job", j.ID, "tile", tile, "owner", owner, "state", state, "by", by)
	s.emit(changedOf(j.clone()))
	s.Kick()
	return v, nil
}

// Update changes owner's job id. An edit of a job that is on keeps it on:
// the person made the change themselves.
func (s *Service) Update(owner, id string, e Edit) (View, error) {
	s.mu.Lock()
	j, err := s.ownLocked(owner, id)
	if err != nil {
		s.mu.Unlock()
		return View{}, err
	}
	spec := specOf(j)
	e.apply(&spec)
	if err := spec.check(s.min, s.loc); err != nil {
		s.mu.Unlock()
		return View{}, err
	}
	cadence := spec.Cadence != j.Cadence || spec.Timezone != j.Timezone
	setSpec(j, spec)
	now := s.clock.Now().UTC()
	if cadence && j.State == StateOn {
		j.Enabled = now // a new cadence counts from now: no due time of the old one is run
	}
	j.Updated = now
	if err := s.st.write(j); err != nil {
		s.mu.Unlock()
		return View{}, fmt.Errorf("the job couldn't be saved: %w", err)
	}
	v := s.view(j)
	snap := j.clone()
	s.mu.Unlock()
	s.emit(changedOf(snap))
	s.Kick()
	return v, nil
}

// SetState switches owner's job on or off. On counts its due times from
// now (nothing it missed while off or proposed is run); it is refused
// while the workspace's switch is off.
func (s *Service) SetState(owner, id, state string) (View, error) {
	if state != StateOn && state != StateOff {
		return View{}, bad("state is on or off")
	}
	if state == StateOn && s.env.On != nil && !s.env.On() {
		return View{}, ErrOff
	}
	s.mu.Lock()
	j, err := s.ownLocked(owner, id)
	if err != nil {
		s.mu.Unlock()
		return View{}, err
	}
	if state == StateOn {
		if _, err := ParseCadence(j.Cadence, j.Timezone, s.loc, s.min); err != nil {
			s.mu.Unlock()
			return View{}, &errConflict{"this job's cadence no longer reads (" + err.Error() + "): change it first"}
		}
	}
	now := s.clock.Now().UTC()
	on := state == StateOn && j.State != state
	if j.State != state {
		if state == StateOn {
			j.Enabled, j.OffWhy, j.Skips, j.SkipKey = now, "", 0, ""
		}
		j.State, j.Updated = state, now
		if err := s.st.write(j); err != nil {
			s.mu.Unlock()
			return View{}, fmt.Errorf("the job couldn't be saved: %w", err)
		}
	}
	v := s.view(j)
	snap := j.clone()
	s.mu.Unlock()
	s.log.Info("agent job switched", "job", id, "owner", owner, "state", state)
	if on {
		s.told(snap, "", false) // "switched off", and the failures before it
	}
	s.emit(changedOf(snap))
	s.Kick()
	return v, nil
}

// RunNow runs owner's job now, outside its schedule: judged now as every
// run is — a check that fails refuses it with the reason (nothing is
// recorded) — then queued like any due run. Its schedule is unchanged.
func (s *Service) RunNow(owner, id string) (View, error) {
	s.mu.Lock()
	j, err := s.ownLocked(owner, id)
	if err != nil {
		s.mu.Unlock()
		return View{}, err
	}
	if s.isQueued(id) || s.starting[id] {
		s.mu.Unlock()
		return View{}, &errConflict{"a run of this job is already waiting for its turn"}
	}
	if _, key, why := s.admit(j); why != "" {
		s.mu.Unlock()
		if key == keySwitch {
			return View{}, ErrOff
		}
		return View{}, &errConflict{"it can't run now: " + why}
	}
	s.queue = append(s.queue, queued{id: id, trigger: TriggerNow})
	starts := s.slotsLocked()
	v := s.view(j)
	snap := j.clone()
	s.mu.Unlock()
	s.told(snap, "", false) // they are at it: a failure is being tried again (before the run can say how it went)
	for _, q := range starts {
		s.launch(q)
	}
	s.emit(changedOf(&v.Job))
	return v, nil
}

// Remove deletes owner's job id; a run under way is ended with it (its
// transcript stays in the tile's history).
func (s *Service) Remove(owner, id string) error {
	s.mu.Lock()
	j, err := s.ownLocked(owner, id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.st.remove(id); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("the job couldn't be removed: %w", err)
	}
	delete(s.jobs, id)
	kept := s.queue[:0]
	for _, q := range s.queue {
		if q.id != id {
			kept = append(kept, q)
		}
	}
	s.queue = kept
	session := ""
	if a := s.active[id]; a != nil {
		session = a.session
	}
	ev := Event{Op: "removed", ID: id, Tile: j.Tile, Owner: j.Owner}
	snap := j.clone()
	s.mu.Unlock()
	s.told(snap, "", true)
	if session != "" {
		s.env.Sessions.Kill(session)
	}
	s.log.Info("agent job removed", "job", id, "owner", owner)
	s.emit(ev)
	s.Kick()
	return nil
}
