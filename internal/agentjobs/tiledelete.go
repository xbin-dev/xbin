package agentjobs

// tiledelete.go — the jobs' part of deleting a tile (D351): the jobs of a
// tile being deleted leave the service in memory (a run under way ends),
// and their files are moved into the holding area by the delete, never
// written again by this service; a rollback or a restore moves the files
// back and the service adopts them again, as they were — a job that was on
// is on again.

import (
	"fmt"
	"slices"
	"strings"
)

// FileOf is a job's file, workspace-relative (data/agent-jobs/<id>.json).
func FileOf(id string) string { return "data/agent-jobs/" + id + ".json" }

// JobsOf lists the ids of tile's jobs (every owner's), sorted.
func (s *Service) JobsOf(tile string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for id, j := range s.jobs {
		if j.Tile == tile {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Forget takes jobs ids out of the service: out of memory and the queue, a
// run under way ended (its transcript stays in its tile's history). Their
// files stay where they are, never written by the service again: the
// caller moves them. An id the service doesn't hold is skipped.
func (s *Service) Forget(ids []string) {
	var sessions []string
	var evs []Event
	var gone []*Job
	s.mu.Lock()
	for _, id := range ids {
		j := s.jobs[id]
		if j == nil {
			continue
		}
		delete(s.jobs, id)
		if a := s.active[id]; a != nil && a.session != "" {
			sessions = append(sessions, a.session)
		}
		evs = append(evs, Event{Op: "removed", ID: id, Tile: j.Tile, Owner: j.Owner})
		gone = append(gone, j.clone())
	}
	s.queue = slices.DeleteFunc(s.queue, func(q queued) bool { return slices.Contains(ids, q.id) })
	s.mu.Unlock()
	for _, j := range gone {
		s.told(j, "", true)
	}
	for _, ses := range sessions {
		s.env.Sessions.Kill(ses)
	}
	for _, ev := range evs {
		s.emit(ev)
	}
	s.Kick()
}

// Adopt reads jobs ids from their files again (moved back by the caller)
// and holds them as they are: a job that was on is on again. An id the
// service holds already, or whose file can't be read, is said.
func (s *Service) Adopt(ids []string) error {
	var errs []string
	var evs []Event
	s.mu.Lock()
	for _, id := range ids {
		if !idRE.MatchString(id) {
			errs = append(errs, id+": no job id")
			continue
		}
		if s.jobs[id] != nil {
			continue
		}
		j, err := s.st.read(id)
		if err != nil {
			errs = append(errs, id+": "+err.Error())
			continue
		}
		j.Running = nil // whatever ran was ended at the delete
		s.jobs[id] = j
		evs = append(evs, changedOf(j))
	}
	s.mu.Unlock()
	for _, ev := range evs {
		s.emit(ev)
	}
	s.Kick()
	if len(errs) > 0 {
		return fmt.Errorf("agent jobs not taken back: %s", strings.Join(errs, "; "))
	}
	return nil
}
