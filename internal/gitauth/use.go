package gitauth

// use.go — the one way a secret leaves the store (Use, which gitsrc asks at
// the start of every run that talks to a repository), the rule that picks
// the sign-in, and what the daily check learns of a host's keys.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/vault"
)

// pick is the sign-in a run for scope that dials d gets (s.mu held; f
// loaded): the draft or tile sign-in the run is for when its host and kind
// fit the address; else the workspace sign-in whose host is the address's
// and whose path prefix holds the repository's path, the longest; else
// none. A kind fits the scheme: a token https, a key ssh; http and git
// addresses get none.
func pick(f file, scope gitsrc.Scope, d gitsrc.Dial) *entry {
	kind := gitsrc.KindFor(d.Scheme)
	if kind == "" {
		return nil
	}
	fits := func(e *entry) bool { return e.Kind == kind && e.Host == d.Host }
	if scope.SignIn != "" {
		for i := range f.SignIns {
			e := &f.SignIns[i]
			if e.ID != scope.SignIn || !fits(e) {
				continue
			}
			// a draft, or the very tile's own: never another tile's, never a
			// workspace one by its id (that one is picked by its prefix)
			if e.Scope == ScopeDraft || e.Scope == ScopeTile && e.Tile == scope.Tile {
				return e
			}
		}
	}
	if scope.Tile != "" {
		for i := range f.SignIns {
			if e := &f.SignIns[i]; e.Scope == ScopeTile && e.Tile == scope.Tile && fits(e) {
				return e
			}
		}
	}
	var best *entry
	for i := range f.SignIns {
		e := &f.SignIns[i]
		if e.Scope != ScopeWorkspace || !fits(e) || !underPrefix(d.Path, e.Prefix) {
			continue
		}
		if best == nil || len(e.Prefix) > len(best.Prefix) || len(e.Prefix) == len(best.Prefix) && e.CreatedAt > best.CreatedAt {
			best = e
		}
	}
	return best
}

// underPrefix: path is prefix or below it, by whole segments.
func underPrefix(path, prefix string) bool {
	return prefix == "" || path == prefix || strings.HasPrefix(path, prefix+"/")
}

// Use hands out the sign-in a run for scope that dials url gets — nil when
// none fits — and writes the use down: the run's credential, which gitsrc
// puts into that run alone and zeroes after it. An error: one fits and
// can't be had now (the vault sealed or not set up, its secret gone).
func (s *Store) Use(scope gitsrc.Scope, url string) (*gitsrc.Auth, string, error) {
	d, ok := gitsrc.Dialed(url)
	if !ok || gitsrc.KindFor(d.Scheme) == "" {
		return nil, "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, "", fmt.Errorf("the workspace's sign-ins for imports can't be read (%s): an admin looks at the server's log", err.Error())
	}
	e := pick(f, scope, d)
	if e == nil {
		return nil, "", nil
	}
	sg := e.SignIn
	if why := e.broken(); why != "" { // checked again before any use (check.go)
		return nil, sg.ID, fmt.Errorf("the sign-in this import uses for %s (%s) is broken: %s", clip(sg.Host, 80), sg.ID, why)
	}
	secret, err := s.sealed().Get(sg.ID)
	if err != nil && !errors.Is(err, vault.ErrMapUnreadable) {
		err = words(err)
		switch {
		case errors.Is(err, ErrSealed):
			return nil, sg.ID, fmt.Errorf("the sign-in this import uses for %s (%s) is kept in the workspace vault, which is sealed: an admin unseals it (bx vault unseal, or the admin console), and the import is fetched again then", sg.Host, sg.ID)
		case errors.Is(err, ErrLocked):
			return nil, sg.ID, fmt.Errorf("the sign-in this import uses for %s (%s) can't be read: the workspace vault isn't set up (an admin sets it up with bx vault unseal)", sg.Host, sg.ID)
		}
		return nil, sg.ID, fmt.Errorf("the sign-in this import uses for %s (%s) can't be read: %s", sg.Host, sg.ID, err.Error())
	}
	if err != nil || secret == "" { // the secrets can't be opened with this vault, or hold none for it
		return nil, sg.ID, fmt.Errorf("the sign-in this import uses for %s (%s) was lost when the workspace vault was set up again: make it again", sg.Host, sg.ID)
	}
	if !secretOK(sg.Kind, secret) {
		return nil, sg.ID, fmt.Errorf("the sign-in this import uses for %s (%s) is broken: its secret isn't one xbind keeps (it was changed outside xbind, or is damaged). Remove it and make it again", sg.Host, sg.ID)
	}
	now := s.o.Now()
	if now.UnixMilli()-e.LastUsedAt > useNoteEvery.Milliseconds() {
		e.LastUsedAt = now.UnixMilli()
		sg.LastUsedAt = e.LastUsedAt
		if err := s.write(f); err != nil {
			return nil, sg.ID, fmt.Errorf("a use of the sign-in %s couldn't be written down (%s), so it isn't used", sg.ID, err.Error())
		}
	}
	audit("use", sg, "xbind", "for", scope.Tile, "named", scope.SignIn, "dial", d.Host+"/"+d.Path)
	if sg.Kind == gitsrc.KindToken {
		return gitsrc.TokenAuth(sg.Ref(), []byte(secret)), sg.ID, nil
	}
	return gitsrc.KeyAuth(sg.Ref(), []byte(secret), []byte(e.KnownHosts)), sg.ID, nil
}

// For is the sign-in a run for scope that dials url would get, metadata
// only, without a use: what GET /imports' item names.
func (s *Store) For(scope gitsrc.Scope, url string) (SignIn, bool) {
	d, ok := gitsrc.Dialed(url)
	if !ok {
		return SignIn{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return SignIn{}, false
	}
	if e := pick(f, scope, d); e != nil {
		return e.SignIn, true
	}
	return SignIn{}, false
}

// KnownHosts is the known_hosts lines an ssh sign-in trusts (public).
func (s *Store) KnownHosts(id string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil
	}
	if i := slices.IndexFunc(f.SignIns, func(e entry) bool { return e.ID == id }); i >= 0 {
		return []byte(f.SignIns[i].KnownHosts)
	}
	return nil
}

// RecheckPostQuantum is the daily check's word on an RSA key that was made
// because its host didn't accept post-quantum keys: when the sign-in a run
// for scope that dials url would use is one, and nobody asked its host in
// the last day, accepts asks (this server's ssh and the host), and every
// such sign-in of that host notes the answer. Never on a timer of its own:
// the tile's daily check calls it.
func (s *Store) RecheckPostQuantum(ctx context.Context, scope gitsrc.Scope, url string, accepts func(ctx context.Context, url string, knownHosts []byte) (bool, error)) {
	d, ok := gitsrc.Dialed(url)
	if !ok || d.Scheme != "ssh" {
		return
	}
	s.mu.Lock()
	f, err := s.load()
	if err != nil {
		s.mu.Unlock()
		return
	}
	e := pick(f, scope, d)
	now := s.o.Now()
	due := e != nil && e.Kind == gitsrc.KindSSH && e.KeyType == gitsrc.KeyRSA && !e.CanBePostQuantum
	for _, o := range f.SignIns {
		if due && o.Kind == gitsrc.KindSSH && o.Host == d.Host && now.UnixMilli()-o.CheckedAt < pqCheckEvery.Milliseconds() {
			due = false // the host was asked within the day (for this sign-in or another)
		}
	}
	var known []byte
	if due {
		known = []byte(e.KnownHosts)
	}
	s.mu.Unlock()
	if !due {
		return
	}
	ok, err = accepts(ctx, url, known)
	if err != nil && ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, err = s.load(); err != nil {
		return
	}
	at := s.o.Now().UnixMilli()
	for i := range f.SignIns {
		if o := &f.SignIns[i]; o.Kind == gitsrc.KindSSH && o.Host == d.Host {
			o.CheckedAt = at
			if o.KeyType == gitsrc.KeyRSA {
				o.CanBePostQuantum = ok
			}
		}
	}
	if err := s.write(f); err == nil && ok {
		audit("post-quantum", e.SignIn, "xbind", "note", "the host accepts post-quantum keys now")
	}
}
