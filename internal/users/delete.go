package users

// delete.go — removing an account: what goes with it, what changes hands,
// and the tombstone its id leaves (retired.go).

import "sort"

// Delete removes a user: strips them from every org's member list, and their
// OWNED tiles fall to workspace-owned (the entries are dropped, rather than
// silently keeping a dangling owner ref — plans/ownership.md lifecycle
// edges). The returned list names those orphans so the caller can SHOW what
// just changed hands (silent orphaning was a review finding; the API
// surfaces this, `bx doctor` re-lists it). The id leaves its tombstone.
func (s *Store) Delete(id string) (orphaned []string, err error) {
	id = normalizeID(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.byID[id]; u != nil {
		s.retireLocked(u) // the id's tombstone, in the write that deletes the account (retired.go)
	}
	delete(s.byID, id)
	for oid, o := range s.orgs {
		if _, ok := o.Member(id); !ok {
			continue
		}
		no := *o
		no.Members = make([]Member, 0, len(o.Members))
		for _, m := range o.Members {
			if m.ID != id {
				no.Members = append(no.Members, m)
			}
		}
		s.orgs[oid] = &no
	}
	reqs := s.requests[:0]
	for _, r := range s.requests {
		if r.User != id {
			reqs = append(reqs, r)
		}
	}
	s.requests = reqs
	ref := OwnerKindUser + ":" + id
	for p, v := range s.owners {
		if v == ref {
			orphaned = append(orphaned, p)
		}
	}
	if len(orphaned) > 0 {
		sort.Strings(orphaned)
		no := make(map[string]string, len(s.owners))
		for k, v := range s.owners {
			if v != ref {
				no[k] = v
			}
		}
		s.owners = no
	}
	return orphaned, s.persistLocked()
}
