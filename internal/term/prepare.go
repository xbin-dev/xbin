package term

// prepare.go — what opening a session does before its sandbox: the cwd,
// the limits, the person's home (where it is kept, enchome.go) and the
// terminal token. Shared by both kinds of session (term.go create,
// agent.go createAgent).

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/xbin-dev/xbin/internal/util"
)

// prepare is the part of opening a session that both kinds share: the cwd,
// the limits, the user's home and the terminal token. Returns the token's
// revoke.
func (m *Manager) prepare(o *openOpts) (dir, rel, homeDir, token string, revokeTok func(), err error) {
	if o.home.refuse != "" { // the home the rule gives it can't be had: never another in its place (home.go)
		return "", "", "", "", nil, errors.New(o.home.refuse)
	}
	dir = m.Root
	if o.cwd != "" {
		dir, rel, err = util.SafeJoin(m.Root, o.cwd)
		if err != nil {
			return
		}
		if !dirWithoutLink(m.Root, rel) {
			return "", "", "", "", nil, fmt.Errorf("cwd %q is not a directory reached without a link", o.cwd)
		}
		for _, t := range o.others { // (looked at when they were named: again, as late as its own directory is)
			if !dirWithoutLink(m.Root, t.tile) {
				return "", "", "", "", nil, &TileRefusal{Tile: t.tile, Err: errTileLink}
			}
		}
	}

	// the limits on open sessions: the person's, their org's on this tile,
	// the workspace's (sesslimit.go, D320)
	if err = m.admitSession(o, o.onTile(rel)); err != nil {
		return "", "", "", "", nil, err
	}

	// A tile is a repository of its own from its making on, or from xbind's
	// start; one written into the workspace by hand since is made one here.
	if m.TileRepo != nil && !o.traceRead {
		for _, t := range o.set(rel).all() {
			m.TileRepo(t)
		}
	}

	// Where this user's $HOME is kept (D254, enchome.go): decided before
	// anything is made for it. An encrypted home — or one about to be born
	// so — is never made on the host: the session gets it through a lease
	// where its sandbox is built (homeBind).
	homeDir = HomeDir(m.Root, o.homeKey)
	if err = m.decideHomeStore(o); err != nil {
		return "", "", "", "", nil, err
	}
	// A plaintext home is held for the session from here until its sandbox
	// is gone (released with the token, which the session's end and every
	// failed start revoke): a migration's flip never happens under it, and
	// a home that became encrypted since the look is refused here — never
	// the kept original (D256, homestore/plain.go).
	plainUse, err := m.usePlainHome(o)
	if err != nil {
		return "", "", "", "", nil, err
	}
	if !o.home.enc.encrypted {
		if o.home.enc.isNew && m.Homes != nil && o.userID != "" {
			// a NEW account's plaintext home is born under the account's
			// lock, and not at all when a volume of it appeared since the
			// look (the review's F4: another session's start, whose probe
			// answered otherwise, could have made one in between)
			if err = m.Homes.BirthPlain(o.userID, o.home.enc.why, o.home.enc.says); err != nil {
				plainUse()
				return "", "", "", "", nil, homeRefusal(err)
			}
		}
		// The plaintext home, created + skeleton-seeded on first use (lazy:
		// the user set is dynamic, so homes materialize per user, not at
		// scaffold time) — as it always was.
		if err = os.MkdirAll(homeDir, 0o700); err != nil {
			plainUse()
			return "", "", "", "", nil, fmt.Errorf("create home %s: %w", homeDir, err)
		}
		if m.SeedHome != nil {
			if err := m.SeedHome(homeDir); err != nil {
				slog.Warn("seeding terminal home", "dir", homeDir, "err", err)
			}
		}
	}

	// Per-session terminal token: the shell's XBIN_TOKEN resolves to THIS
	// tile's element principal (plans/terminal-tokens.md), not the owner.
	// Withheld entirely for a code-only terminal (api=0) — no token, no API.
	// A session on several tiles has one for each, or doesn't start.
	token, revokeAll, err := m.mintAll(o, rel) // the tile's, bound to the session's target (target.go)
	if err != nil {
		plainUse()
		return "", "", "", "", nil, err
	}
	revokeTok = func() {
		revokeAll()
		plainUse()
	}
	return dir, rel, homeDir, token, revokeTok, nil
}
