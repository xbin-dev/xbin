package homestore

// tiles.go — a person's homes on tiles they have not trusted, kept inside
// their encrypted volume (D255's fresh home, for a person whose home is
// encrypted: plans/homes/encrypted-homes.md §3.16).
//
//	vol/tiles/<id>/home   the tile's fresh home: the upper of an overlay
//	                      with an empty lower, as the person's own is
//	vol/tiles/<id>/work   that overlay's work directory
//
// <id> is the id D255 gives a person's home for a tile (term.homeCopyID:
// "hc_" and a hash of the tile's identity) — the same id in both stores,
// so the person's answer, their list and "forget" carry over.
//
// A session on such a tile holds a lease on the person's ONE hold, like a
// session on their real home, and is given a clone of the tile's overlay
// (Lease.MountTile), mounted in that hold the first time a session needs
// it and unmounted when the last one is gone. A tile's overlay is a
// mount of its own over tiles/<id>: a session given its clone has no path
// to the volume's home/, to the raw volume or to another tile's home (no
// lower, no `..` above its root). What it shares with the real home is
// the volume's one gocryptfs server and the disk (the residual of §9 item
// 7).
//
// xbind never reads or writes a tile's home itself (D78): it is seeded,
// measured and removed by confined runs, each while the vault is unsealed
// (a sealed vault has no key: what was last measured is said, with when).
// xbind's record of the volume (record.go) keeps what it knows of each —
// when it was made, seeded, its size as last measured — and that it was
// moved in by a migration (Step 3, migrate.go). NOTHING HERE REMOVES ONE
// BUT ForgetTile, the person's own click (term.ForgetHomeCopy).

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/vault"
)

// volTiles is the volume's directory of tile homes.
const volTiles = "tiles"

// tileRe is a tile home's id: D255's layer id (term.homeCopyID).
var tileRe = regexp.MustCompile(`^hc_[0-9a-f]{24}$`)

// TileID reports whether id names a home on a tile (D255's layer id).
func TileID(id string) bool { return tileRe.MatchString(id) }

// tileOverlay is the name of a tile home's overlay in the person's hold.
func tileOverlay(id string) string { return "t." + id }

// tileOverlaySpec is the overlay of the tile home id: an empty lower, its
// home as the upper, mode 0700 as the person's own home has.
func tileOverlaySpec(id string) sandbox.HoldOverlay {
	return sandbox.HoldOverlay{Name: tileOverlay(id), Upper: volTiles + "/" + id + "/" + volHome, Work: volTiles + "/" + id + "/" + volWork, Mode: 0o700}
}

// TileHome is one of a volume's homes on tiles, as xbind's record has it.
type TileHome struct {
	ID string `json:"id"`
	// Since is when it was made in the volume (Unix ms).
	Since int64 `json:"since"`
	// Seeded: the skeleton dotfiles were put into it.
	Seeded bool `json:"seeded,omitempty"`
	// Bytes is its size as last measured (-1: never), Measured when (Unix
	// ms; 0: never).
	Bytes    int64 `json:"bytes"`
	Measured int64 `json:"measured,omitempty"`
	// Migrated: moved in from data/home-copies by the home's migration
	// (its plaintext original is kept there, untouched).
	Migrated bool `json:"migrated,omitempty"`
}

// tileEntry is a tile home in xbind's record (recordEntry.Tiles).
type tileEntry struct {
	Since    int64 `json:"since"`
	Seeded   bool  `json:"seeded,omitempty"`
	Bytes    int64 `json:"bytes"`
	Measured int64 `json:"measured,omitempty"`
	Migrated bool  `json:"migrated,omitempty"`
}

// ErrNoTileHome: the volume has no such home on a tile.
var ErrNoTileHome = errors.New("there is no such home of yours on a tile")

// ErrTileInUse: a session is on that tile home now.
var ErrTileInUse = errors.New("a session is on this tile's home: nothing was removed")

// MountTile is one clone of the tile home id — the tile's overlay in the
// person's hold, mounted there now when no session has it — for one
// sandbox. The lease is that tile's from then on: one lease, one home
// (Mount refuses on it, as MountTile does on a lease of the real home's).
// The caller closes the clone once that sandbox has started.
func (l *Lease) MountTile(id string) (*os.File, error) {
	if !TileID(id) {
		return nil, fmt.Errorf("%q is not a tile home's id", id)
	}
	s, hd := l.s, l.hd
	unlock := s.lock(hd.a.volume())
	defer unlock()
	s.mu.Lock()
	switch {
	case l.released || hd.dropped:
		s.mu.Unlock()
		return nil, errors.New("this home's hold is gone")
	case l.own:
		s.mu.Unlock()
		return nil, errors.New("this lease is the real home's: a tile's home is another session's")
	case l.tile != "" && l.tile != id:
		s.mu.Unlock()
		return nil, errors.New("this lease is another tile's home's")
	case hd.forgetting[id]:
		s.mu.Unlock()
		return nil, errors.New("this tile's home is being forgotten — try again in a moment")
	}
	up := hd.tileUp[id]
	s.mu.Unlock()
	if !up {
		if err := hd.h.AddOverlay(tileOverlaySpec(id)); err != nil {
			if errors.Is(err, syscall.EBUSY) || strings.Contains(err.Error(), sandbox.HoldUpperInUse) {
				// the tile's last overlay is still alive: a process outside
				// the person's sessions holds a file of it open (an fd handed
				// out of a session)
				return nil, errors.New("a process outside your sessions still holds this tile's home open, so it cannot be mounted again now: end your sessions (and what they started outside), or forget this tile's home")
			}
			return nil, fmt.Errorf("this tile's home could not be mounted: %w", err)
		}
		s.mu.Lock()
		hd.tileUp[id] = true
		s.mu.Unlock()
		s.noteTile(hd.a, id)
	}
	s.mu.Lock()
	if l.tile == "" {
		l.tile = id
		hd.tiles[id]++
	}
	s.mu.Unlock()
	return hd.h.MountOf(tileOverlay(id))
}

// releaseTile is a tile lease's share of its release (Release, the volume's
// lock held): the tile's count, and its overlay unmounted in the hold when
// it was the last — not when the hold itself is about to end (last).
func (s *Store) releaseTile(l *Lease, last bool) {
	hd, id := l.hd, l.tile
	s.mu.Lock()
	if hd.tiles[id]--; hd.tiles[id] > 0 || last || hd.dropped || !hd.tileUp[id] {
		if hd.tiles[id] <= 0 {
			delete(hd.tiles, id)
		}
		s.mu.Unlock()
		return
	}
	delete(hd.tiles, id)
	s.mu.Unlock()
	if err := hd.h.DropOverlay(tileOverlay(id)); err != nil {
		// still mounted in the hold, and used again by the next session
		// there; a forget unmounts it first (and refuses when it cannot)
		slog.Warn("homestore: a tile home's overlay could not be unmounted in its hold", "account", hd.a.ID, "tile", id, "err", err)
		return
	}
	s.mu.Lock()
	delete(hd.tileUp, id)
	s.mu.Unlock()
}

// noteTile writes the tile home id into a's record, when it is not there
// (its first session's mount made it in the volume) — as moved in and
// seeded when the volume's state says its migration brought it (the
// record lost it: an older xbind's rewrite, a crash after the flip's
// write): never seeded again (the review's F4). A failure is logged: the
// home works without its entry, which the next mount writes.
func (s *Store) noteTile(a Account, id string) {
	migrated := s.migratedTile(a, id)
	err := s.updateRecord(func(rec *recordFile) bool {
		e, ok := rec.Homes[a.volume()]
		if !ok {
			return false
		}
		if _, ok := e.Tiles[id]; ok {
			return false
		}
		if e.Tiles == nil {
			e.Tiles = map[string]tileEntry{}
		}
		e.Tiles[id] = tileEntry{Since: s.clock().UnixMilli(), Bytes: -1, Seeded: migrated, Migrated: migrated}
		rec.Homes[a.volume()] = e
		return true
	})
	if err != nil {
		slog.Error("homestore: a tile's home could not be written into xbind's record", "account", a.ID, "tile", id, "err", err)
	}
}

// TileHomes lists a's homes on tiles, as xbind's record has them — and
// those its migration's state names (moved in with the home, in the one
// write that made it encrypted), should the record have missed them.
func (s *Store) TileHomes(a Account) ([]TileHome, error) {
	e, _, err := s.recorded(a)
	if err != nil {
		return nil, err
	}
	// the volume's state: the tiles its migration moved in (seeded,
	// migrated, whatever the record says) and the ones forgotten since
	moved, forgotten := map[string]bool{}, map[string]bool{}
	if st, err := s.stateOf(a); err == nil && st.State == StateEncrypted && st.Migration != nil {
		for _, t := range st.Migration.Tiles {
			switch {
			case t.Forgotten:
				forgotten[t.ID] = true
			case t.Left == "" && TileID(t.ID):
				moved[t.ID] = true
			}
		}
	}
	seen := map[string]bool{}
	var out []TileHome
	for id, t := range e.Tiles {
		seen[id] = true
		th := TileHome{ID: id, Since: t.Since, Seeded: t.Seeded, Bytes: t.Bytes, Measured: t.Measured, Migrated: t.Migrated}
		if moved[id] && !forgotten[id] {
			th.Seeded, th.Migrated = true, true
		}
		out = append(out, th)
	}
	for id := range moved {
		if !seen[id] && !forgotten[id] {
			out = append(out, TileHome{ID: id, Seeded: true, Bytes: -1, Migrated: true})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// TileSeeded reports whether xbind's record says the tile home id of a's
// has its skeleton (one moved in by a migration has its own).
func (s *Store) TileSeeded(a Account, id string) bool {
	homes, err := s.TileHomes(a)
	if err != nil {
		return false
	}
	for _, t := range homes {
		if t.ID == id {
			return t.Seeded
		}
	}
	return false
}

// MarkTileSeeded records that a's tile home id has its skeleton.
func (s *Store) MarkTileSeeded(a Account, id string) error {
	return s.updateTile(a, id, func(t *tileEntry) bool {
		if t.Seeded {
			return false
		}
		t.Seeded = true
		return true
	})
}

// updateTile changes a's record of the tile home id by fn (true: write),
// making the entry when it is missing.
func (s *Store) updateTile(a Account, id string, fn func(*tileEntry) bool) error {
	return s.updateRecord(func(rec *recordFile) bool {
		e, ok := rec.Homes[a.volume()]
		if !ok {
			return false
		}
		if e.Tiles == nil {
			e.Tiles = map[string]tileEntry{}
		}
		t, ok := e.Tiles[id]
		if !ok {
			t = tileEntry{Since: s.clock().UnixMilli(), Bytes: -1}
		}
		if !fn(&t) && ok {
			return false
		}
		e.Tiles[id] = t
		rec.Homes[a.volume()] = e
		return true
	})
}

// tileTimeout bounds one confined run over a person's tile homes.
const tileTimeout = 10 * time.Minute

// toolLease is a lease of xbind's own for a confined run on a's volume —
// the hold started for it when no session has the home open (which needs
// the vault's key: refused while it is sealed).
func (s *Store) toolLease(a Account) (*Lease, error) {
	l, err := s.Acquire(a)
	if err != nil {
		return nil, err
	}
	return l, nil
}

// MeasureTiles measures a's tile homes named by ids (all of them: none
// named) — their size on disk, in one confined run over the raw volume —
// and writes it into xbind's record. It answers what it measured; a tile
// it could not measure keeps what the record had.
func (s *Store) MeasureTiles(ctx context.Context, a Account, ids ...string) (map[string]int64, error) {
	if len(ids) == 0 {
		homes, err := s.TileHomes(a)
		if err != nil {
			return nil, err
		}
		for _, t := range homes {
			ids = append(ids, t.ID)
		}
	}
	args := []string{"du", "-skx", "--"}
	for _, id := range ids {
		if !TileID(id) {
			return nil, fmt.Errorf("%q is not a tile home's id", id)
		}
		args = append(args, volMount+"/"+volTiles+"/"+id+"/"+volHome)
	}
	if len(ids) == 0 {
		return map[string]int64{}, nil
	}
	l, err := s.toolLease(a)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := l.Release(); err != nil {
			slog.Error("homestore: a home's hold could not be ended after a measure", "account", a.ID, "err", err)
		}
	}()
	vb, done, err := confine.MountedVolume(l, volMount, true)
	if err != nil {
		return nil, err
	}
	defer done()
	// du answers what it could measure and fails for what is missing (a
	// tile home made in the record whose first mount never came): read
	// what it printed either way
	res, runErr := s.runConfined(ctx, confine.Cmd{Argv: args, Binds: []sandbox.Bind{vb}, Env: []string{"LC_ALL=C"}, FSCaps: true, Timeout: tileTimeout, MaxOutput: 1 << 20})
	got := map[string]int64{}
	sc := bufio.NewScanner(bytes.NewReader(res.Stdout))
	for sc.Scan() {
		kib, path, ok := strings.Cut(sc.Text(), "\t")
		if !ok {
			continue
		}
		id, ok := strings.CutPrefix(path, volMount+"/"+volTiles+"/")
		id, ok2 := strings.CutSuffix(id, "/"+volHome)
		n, err := strconv.ParseInt(kib, 10, 64)
		if !ok || !ok2 || !TileID(id) || err != nil || n < 0 {
			continue
		}
		got[id] = n << 10
	}
	now := s.clock().UnixMilli()
	for id, n := range got {
		_ = s.updateTile(a, id, func(t *tileEntry) bool { t.Bytes, t.Measured = n, now; return true })
	}
	if len(got) == 0 && runErr != nil {
		return got, fmt.Errorf("the tile homes could not be measured: %w", runErr)
	}
	return got, nil
}

// ForgetTile removes a's tile home id from the volume — the person's own
// "forget this tile's home" — by a confined run over the raw volume,
// while no session is on it (ErrTileInUse: the caller ends them first).
// The tile's overlay is unmounted in the hold first; no session can mount
// it again until the removal is done. Refused while the vault is sealed
// (there is no key to open the volume with): the home stays as it is.
func (s *Store) ForgetTile(ctx context.Context, a Account, id string) error {
	if !TileID(id) {
		return ErrNoTileHome
	}
	l, err := s.toolLease(a)
	if err != nil {
		return err
	}
	defer func() {
		if err := l.Release(); err != nil {
			slog.Error("homestore: a home's hold could not be ended after a forget", "account", a.ID, "err", err)
		}
	}()
	hd := l.hd
	unlock := s.lock(a.volume())
	s.mu.Lock()
	switch {
	case hd.tiles[id] > 0:
		s.mu.Unlock()
		unlock()
		return ErrTileInUse
	case hd.forgetting[id]:
		s.mu.Unlock()
		unlock()
		return errors.New("this tile's home is being forgotten already")
	}
	hd.forgetting[id] = true
	up := hd.tileUp[id]
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(hd.forgetting, id)
		s.mu.Unlock()
	}()
	if up {
		if err := hd.h.DropOverlay(tileOverlay(id)); err != nil {
			unlock()
			return fmt.Errorf("its overlay could not be unmounted, so nothing was removed: %w", err)
		}
		s.mu.Lock()
		delete(hd.tileUp, id)
		s.mu.Unlock()
	}
	unlock()
	vb, done, err := confine.MountedVolume(l, volMount, false)
	if err != nil {
		return err
	}
	defer done()
	dir := volMount + "/" + volTiles + "/" + id
	// removes-ok: the tile home its person asked to forget, inside their volume, by a confined run that sees the volume alone (no link is followed: find -delete, -xdev)
	script := `set -e; d="$1"; if [ -e "$d" ] || [ -L "$d" ]; then find "$d" -xdev -mindepth 1 -delete; rmdir "$d"; fi`
	if _, err := s.runConfined(ctx, confine.Cmd{Argv: []string{"sh", "-c", script, "sh", dir}, Binds: []sandbox.Bind{vb}, Env: []string{"LC_ALL=C"}, FSCaps: true, Timeout: tileTimeout, MaxOutput: 1 << 16}); err != nil {
		return fmt.Errorf("it could not be removed: %w", err)
	}
	// a tile its migration moved in is marked forgotten in the volume's
	// state — under the volume's lock — so that a record that lost it, or
	// an older one, never lists it again (the review's F5)
	if err := s.forgetMigratedTile(a, id); err != nil {
		return fmt.Errorf("it was removed, and could not be marked forgotten: %w", err)
	}
	err = s.updateRecord(func(rec *recordFile) bool {
		e, ok := rec.Homes[a.volume()]
		if !ok {
			return false
		}
		if _, ok := e.Tiles[id]; !ok {
			return false
		}
		delete(e.Tiles, id)
		rec.Homes[a.volume()] = e
		return true
	})
	slog.Info("audit", "event", "home.tile.forget", "account", a.ID, "tile", id)
	return err
}

// migratedTile reports whether a's volume state says its migration moved
// the tile home id in, and it was not forgotten since.
func (s *Store) migratedTile(a Account, id string) bool {
	st, err := s.stateOf(a)
	if err != nil || st.State != StateEncrypted || st.Migration == nil {
		return false
	}
	for _, t := range st.Migration.Tiles {
		if t.ID == id {
			return t.Left == "" && !t.Forgotten
		}
	}
	return false
}

// forgetMigratedTile marks the tile home id forgotten in a's volume state,
// when its migration moved it in (the volume's lock taken).
func (s *Store) forgetMigratedTile(a Account, id string) error {
	unlock := s.lock(a.volume())
	defer unlock()
	st, err := readState(s.dir(a), a)
	if err != nil || st.Migration == nil {
		return err
	}
	changed := false
	for i, t := range st.Migration.Tiles {
		if t.ID == id && t.Left == "" && !t.Forgotten {
			st.Migration.Tiles[i].Forgotten = true
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return writeState(s.dir(a), st)
}

// runConfined runs c (runTool: a test's stand-in for confine.Run).
func (s *Store) runConfined(ctx context.Context, c confine.Cmd) (confine.Result, error) {
	if s.runTool != nil {
		return s.runTool(ctx, c)
	}
	return confine.Run(ctx, c)
}

// encryptedAccount is id's account when its home is encrypted now — the
// account its store keeps it under — or ok false when it is not (no
// account, plaintext, being migrated). An error: the home cannot be judged.
func (p *Policy) encryptedAccount(id string, pin Pin) (a Account, ok bool, err error) {
	if err := p.pinned(id, pin); err != nil {
		return Account{}, false, err
	}
	if p.UID == nil || id == "owner" || !accountRe.MatchString(id) {
		return Account{}, false, nil
	}
	uid, exists := p.UID(id)
	if !exists || uid == "" {
		return Account{}, false, nil
	}
	a = Account{ID: id, Instance: uid}
	st, err := p.Store.stateOf(a)
	switch {
	case errors.Is(err, ErrNotAnAccount):
		return Account{}, false, nil
	case err != nil:
		return Account{}, false, err
	}
	return a, st.State == StateEncrypted, nil
}

// TileHomes lists id's homes on tiles kept in their encrypted volume, and
// the account they are in (ok false: the home is not encrypted — its
// tile homes are D255's, under data/home-copies).
func (p *Policy) TileHomes(id string) (a Account, homes []TileHome, ok bool, err error) {
	a, ok, err = p.encryptedAccount(id, Pin{})
	if err != nil || !ok {
		return a, nil, ok, err
	}
	homes, err = p.Store.TileHomes(a)
	return a, homes, true, err
}

// MeasureTiles measures id's tile homes now (Store.MeasureTiles) — not
// while the vault is sealed, which leaves the record's sizes as they were.
func (p *Policy) MeasureTiles(ctx context.Context, id string, tiles ...string) (map[string]int64, error) {
	if p.Sealed != nil && p.Sealed() {
		return nil, sealedError{err: vault.ErrSealed}
	}
	a, ok, err := p.encryptedAccount(id, Pin{})
	if err != nil || !ok {
		return nil, err
	}
	return p.Store.MeasureTiles(ctx, a, tiles...)
}

// ForgetTile removes id's tile home tile from their volume, at their own
// ask (Store.ForgetTile), pinned to the account the request was made as.
// Refused while the vault is sealed: the home stays, encrypted.
func (p *Policy) ForgetTile(ctx context.Context, id string, pin Pin, tile string) error {
	if p.Sealed != nil && p.Sealed() {
		return sealedError{err: vault.ErrSealed}
	}
	a, ok, err := p.encryptedAccount(id, pin)
	switch {
	case err != nil:
		return err
	case !ok:
		return ErrNoTileHome
	}
	return p.Store.ForgetTile(ctx, a, tile)
}

// TileSeeded and MarkTileSeeded are the record's mark that a tile home has
// its skeleton (Store's).
func (p *Policy) TileSeeded(a Account, tile string) bool { return p.Store.TileSeeded(a, tile) }

func (p *Policy) MarkTileSeeded(a Account, tile string) error {
	return p.Store.MarkTileSeeded(a, tile)
}

// How fresh a tile home's measured size is kept (Policy.MeasureTiles): one
// whose hold is open is measured again after tileMeasureOpen — no server
// is started for it — and one whose home is not open after tileMeasureIdle
// (a hold started for the measure alone).
const (
	tileMeasureOpen = 30 * time.Second
	tileMeasureIdle = time.Hour
)

// MeasureDue measures id's tile homes when their sizes are due (above) and
// the vault is unsealed; otherwise it does nothing — the record's sizes,
// with when each was measured, are what there is. An error: the vault is
// sealed (IsSealed: nothing can be measured), or the measure that was due
// failed (the record is as it was).
func (p *Policy) MeasureDue(ctx context.Context, id string) error {
	if p.Sealed != nil && p.Sealed() {
		return sealedError{err: vault.ErrSealed}
	}
	a, ok, err := p.encryptedAccount(id, Pin{})
	if err != nil || !ok {
		return err
	}
	homes, err := p.Store.TileHomes(a)
	if err != nil || len(homes) == 0 {
		return err
	}
	now, open := p.Store.clock(), p.Store.Open(a) > 0
	due := false
	for _, t := range homes {
		age := now.Sub(time.UnixMilli(t.Measured))
		if t.Measured == 0 || age > tileMeasureIdle || (open && age > tileMeasureOpen) {
			due = true
			break
		}
	}
	if !due {
		return nil
	}
	_, err = p.Store.MeasureTiles(ctx, a)
	return err
}

// LeftTiles are the tile homes id's migration left out, and why (none: an
// empty map) — the volume's state's.
func (p *Policy) LeftTiles(id string) map[string]string {
	out := map[string]string{}
	a, ok, err := p.encryptedAccount(id, Pin{})
	if err != nil || !ok {
		return out
	}
	st, err := p.Store.stateOf(a)
	if err != nil || st.Migration == nil {
		return out
	}
	for _, t := range st.Migration.Tiles {
		if t.Left != "" {
			out[t.ID] = t.Left
		}
	}
	return out
}
