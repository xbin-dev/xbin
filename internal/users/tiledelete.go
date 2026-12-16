package users

import (
	"maps"
	"slices"
	"sort"
)

// TileEntries are the identity store's entries keyed by one tile's exact
// path: what deleting the tile takes out of users.json, in one write, and a
// restore puts back (D351). Patterns ("apps/*") are policy, not the tile's,
// and stay.
type TileEntries struct {
	Owner string `json:"owner,omitempty"`
	// Users and Orgs: the tile's ACL entries, user or org id → level.
	Users map[string]string `json:"users,omitempty"`
	Orgs  map[string]string `json:"orgs,omitempty"`
	// Default is the exact default-visibility entry; Chrome a chrome
	// approval (D118): both a workspace admin's alone to set.
	Default string `json:"default,omitempty"`
	Chrome  bool   `json:"chrome,omitempty"`
	// Requests are pending access requests for the tile; Cooldowns its
	// dismissal cooldowns (user → expiry).
	Requests  []AccessRequest  `json:"requests,omitempty"`
	Cooldowns map[string]int64 `json:"cooldowns,omitempty"`
}

// Empty reports whether e holds nothing.
func (e TileEntries) Empty() bool {
	return e.Owner == "" && len(e.Users) == 0 && len(e.Orgs) == 0 && e.Default == "" && !e.Chrome &&
		len(e.Requests) == 0 && len(e.Cooldowns) == 0
}

// TileEntriesOf reads path's entries.
func (s *Store) TileEntriesOf(path string) TileEntries {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tileEntriesLocked(path)
}

func (s *Store) tileEntriesLocked(path string) TileEntries {
	e := TileEntries{Owner: s.owners[path], Default: s.defaultTiles[path], Chrome: s.chrome[path]}
	for id, u := range s.byID {
		if l, ok := u.Tiles[path]; ok {
			if e.Users == nil {
				e.Users = map[string]string{}
			}
			e.Users[id] = l
		}
	}
	for id, o := range s.orgs {
		if l, ok := o.Tiles[path]; ok {
			if e.Orgs == nil {
				e.Orgs = map[string]string{}
			}
			e.Orgs[id] = l
		}
	}
	for _, r := range s.requests {
		if r.Tile == path {
			e.Requests = append(e.Requests, r)
		}
	}
	for k, v := range s.dismissed {
		if u, t, ok := cutCooldown(k); ok && t == path {
			if e.Cooldowns == nil {
				e.Cooldowns = map[string]int64{}
			}
			e.Cooldowns[u] = v
		}
	}
	sort.Slice(e.Requests, func(i, j int) bool { return e.Requests[i].User < e.Requests[j].User })
	return e
}

func cutCooldown(k string) (user, tile string, ok bool) {
	for i := 0; i < len(k); i++ {
		if k[i] == 0 {
			return k[:i], k[i+1:], true
		}
	}
	return "", "", false
}

// TakeTileEntries removes path's entries in one write, when they are still
// expect (the caller read and recorded them first): changed meanwhile, it
// removes nothing and answers false, for the caller to read and record
// again. Removed, a new tile at path inherits none of them.
func (s *Store) TakeTileEntries(path string, expect TileEntries) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sameEntries(s.tileEntriesLocked(path), expect) {
		return false, nil
	}
	if expect.Empty() {
		return true, nil
	}
	delete(s.owners, path)
	for _, u := range s.byID {
		delete(u.Tiles, path)
	}
	for _, o := range s.orgs {
		delete(o.Tiles, path)
	}
	delete(s.defaultTiles, path)
	delete(s.chrome, path)
	s.requests = slices.DeleteFunc(s.requests, func(r AccessRequest) bool { return r.Tile == path })
	for k := range s.dismissed {
		if _, t, ok := cutCooldown(k); ok && t == path {
			delete(s.dismissed, k)
		}
	}
	return true, s.persistLocked()
}

// PutTileEntries puts e back for path, in one write, without overwriting
// an entry that is there now (a person's newer choice stands) or naming an
// account or org that is gone. admin: e's admin-only entries (a default
// visibility, a chrome approval) go back too; otherwise they are answered
// in leftOut for the caller to offer to an admin.
func (s *Store) PutTileEntries(path string, e TileEntries, admin bool) (leftOut []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	if e.Owner != "" && s.owners[path] == "" {
		if s.owners == nil {
			s.owners = map[string]string{}
		}
		s.owners[path] = e.Owner
		changed = true
	}
	for id, l := range e.Users {
		u := s.byID[id]
		if u == nil {
			continue
		}
		if _, there := u.Tiles[path]; there {
			continue
		}
		if u.Tiles == nil {
			u.Tiles = map[string]string{}
		}
		u.Tiles[path] = l
		changed = true
	}
	for id, l := range e.Orgs {
		o := s.orgs[id]
		if o == nil {
			continue
		}
		if _, there := o.Tiles[path]; there {
			continue
		}
		if o.Tiles == nil {
			o.Tiles = map[string]string{}
		}
		o.Tiles[path] = l
		changed = true
	}
	switch {
	case e.Default != "" && !admin:
		leftOut = append(leftOut, "default visibility ("+e.Default+")")
	case e.Default != "" && s.defaultTiles[path] == "":
		if s.defaultTiles == nil {
			s.defaultTiles = map[string]string{}
		}
		s.defaultTiles[path] = e.Default
		changed = true
	}
	switch {
	case e.Chrome && !admin:
		leftOut = append(leftOut, "approved as trusted chrome")
	case e.Chrome && !s.chrome[path]:
		if s.chrome == nil {
			s.chrome = map[string]bool{}
		}
		s.chrome[path] = true
		changed = true
	}
	for _, r := range e.Requests {
		if s.byID[r.User] == nil || slices.ContainsFunc(s.requests, func(o AccessRequest) bool { return o.User == r.User && o.Tile == path }) {
			continue
		}
		s.requests = append(s.requests, r)
		changed = true
	}
	for u, v := range e.Cooldowns {
		k := u + "\x00" + path
		if _, there := s.dismissed[k]; !there {
			if s.dismissed == nil {
				s.dismissed = map[string]int64{}
			}
			s.dismissed[k] = v
			changed = true
		}
	}
	if !changed {
		return leftOut, nil
	}
	return leftOut, s.persistLocked()
}

func sameEntries(a, b TileEntries) bool {
	return a.Owner == b.Owner && a.Default == b.Default && a.Chrome == b.Chrome &&
		maps.Equal(a.Users, b.Users) && maps.Equal(a.Orgs, b.Orgs) && maps.Equal(a.Cooldowns, b.Cooldowns) &&
		slices.Equal(a.Requests, b.Requests)
}
