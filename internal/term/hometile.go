package term

// hometile.go — a tile's fresh home for a person whose home is ENCRYPTED
// (D255 × D254: plans/homes/encrypted-homes.md §3.16): kept inside their
// volume, vol/tiles/<id>/home, never on the host in plaintext.
//
// Everything D255 decides stays as it is: the question and the person's
// answer, the trust and its voiding, the chip, the list and "forget" —
// the layer directory data/home-copies/<key>/<id>/ keeps xbind's record
// of the tile (meta.json: which tile, its identity, the answer; the
// "told" mark), never anything of the home. What changes is where the
// home is: a session gets a lease on the person's one hold — as a session
// on their real home does — and a clone of the tile's own overlay in it
// (homestore.Lease.MountTile: an empty lower, tiles/<id>/home as the
// upper). The session's end gives the lease back; the hold's death or the
// vault's seal ends the session, with the reason (watchEncHome,
// EndEncryptedHomes), as for the real home.
//
// Where a session's tile home is kept is decided at its start, from the
// person's home as it is then (prepare: decideHomeStore): encrypted → the
// volume; plaintext or being moved → data/home-copies (D255). A plaintext
// tile home left under data/home-copies once the home is encrypted — the
// original a migration copied in, or one an older xbind made in between —
// is KEPT as it was, never shown to a session again, and listed as such (Kept, its id
// "<id>.kept"), for its person to forget.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// keptID is a row's id suffix for a plaintext tile home kept once the home
// is encrypted.
const keptID = ".kept"

// encTileBind is the bind of the session's tile home kept in the person's
// volume (homeBind, a fresh home of an encrypted person's): the layer's
// record made or read under its lock, a lease on the person's hold, a
// clone of the tile's overlay at the real home's path, seeded the first
// time. dir is the layer (the session's home.dir: forget and the list
// find its sessions by it). The lease, the clone and the count are given
// back once the sandbox is gone — or at once when it never starts.
func (m *Manager) encTileBind(homeDir string, o openOpts) (b *sandbox.Bind, dir string, release func(), err error) {
	pl := o.home
	if dir, err = m.freshHomeAt(o.homeKey, pl.src); err != nil {
		return nil, "", nil, err
	}
	id := filepath.Base(dir)
	c := &m.copies
	unlock := c.lock(dir)
	defer unlock()
	if c.forgetting(dir) {
		return nil, "", nil, errors.New("it is being forgotten — try again in a moment")
	}
	// xbind's record of the tile, as for a plaintext fresh home: the tile,
	// its identity, the answer — nothing of the home
	if _, err := layerMeta(dir, pl.src); err != nil {
		return nil, "", nil, err
	}
	h, err := m.Homes.OpenAs(o.userID, o.pin)
	if err != nil {
		return nil, "", nil, err
	}
	if !h.Encrypted || h.Lease == nil {
		// judged encrypted as it was prepared (nothing was made on the
		// host), and not now: never a plaintext home in its place
		if h.Lease != nil {
			m.releaseEnc(h.Lease, h.Account)
		}
		return nil, "", nil, errors.New("where your home is kept changed while this session was starting; start it again")
	}
	f, err := h.Lease.MountTile(id)
	if err != nil {
		m.releaseEnc(h.Lease, h.Account)
		return nil, "", nil, err
	}
	if !m.Homes.TileSeeded(h.Account, id) {
		// a new tile home gets the skeleton a new home gets, by a confined
		// run into another clone of it (D78) — again at the next start when
		// that fails (an empty home is a home: the session goes on)
		if err := m.seedClone(func() (*os.File, error) { return h.Lease.MountTile(id) }); err != nil {
			slog.Warn("seeding a tile's home in an encrypted volume", "account", h.Account.ID, "tile", pl.src.Tile, "err", err)
		} else if err := m.Homes.MarkTileSeeded(h.Account, id); err != nil {
			slog.Warn("marking a tile's home seeded", "account", h.Account.ID, "tile", pl.src.Tile, "err", err)
		}
	}
	c.mu.Lock()
	if c.refs == nil {
		c.refs = map[string]int{}
	}
	c.refs[dir]++
	c.mu.Unlock()
	el := &encLease{lease: h.Lease, account: h.Account, created: h.Created, stop: make(chan struct{})}
	if o.launch != nil {
		o.launch.enc = el
	}
	var once sync.Once
	return &sandbox.Bind{Dst: homeDir, Mount: f}, dir, func() {
		once.Do(func() {
			f.Close()
			close(el.stop)
			m.releaseEnc(h.Lease, h.Account)
			c.mu.Lock()
			if c.refs[dir]--; c.refs[dir] <= 0 {
				delete(c.refs, dir)
			}
			c.mu.Unlock()
		})
	}, nil
}

// volumeTiles is homeKey's homes on tiles kept in their encrypted volume,
// by id (ok false: the home is not encrypted, or there is no store). An
// error is a record that cannot be read: nothing is concluded from it.
func (m *Manager) volumeTiles(homeKey string) (map[string]homestore.TileHome, bool, error) {
	if m.Homes == nil || homeKey == "" {
		return nil, false, nil
	}
	_, homes, ok, err := m.Homes.TileHomes(homeKey)
	if err != nil || !ok {
		return nil, ok, err
	}
	out := make(map[string]homestore.TileHome, len(homes))
	for _, t := range homes {
		out[t.ID] = t
	}
	return out, true, nil
}

// volumeRow is a row of a tile home kept in the volume: its size as last
// measured, and when, if that was not just now — the vault is sealed
// (stale), the measure failed, or it was not due.
func volumeRow(row HomeCopyInfo, t homestore.TileHome, stale bool) HomeCopyInfo {
	row.Encrypted, row.Bytes = true, t.Bytes
	if t.Bytes >= 0 && (stale || time.Since(time.UnixMilli(t.Measured)) > copySizeTTL) {
		row.BytesAt = t.Measured
	}
	return row
}

// measureVolume measures homeKey's tile homes in their volume when that is
// due (MeasureDue: a confined run while the vault is unsealed). sealed:
// nothing could be measured — every size is the record's, as of when.
func (m *Manager) measureVolume(homeKey string) (sealed bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := m.Homes.MeasureDue(ctx, homeKey)
	switch {
	case homestore.IsSealed(err):
		return true
	case err != nil:
		slog.Warn("measuring the tile homes in an encrypted volume", "home", homeKey, "err", err)
	}
	return false
}

// forgetVolumeTile is ForgetHomeCopy for a tile home kept in the volume:
// the sessions on it ended (and waited for), then the volume's directory
// removed by a confined run — refused while the vault is sealed, with
// nothing removed — then xbind's record of the tile.
func (m *Manager) forgetVolumeTile(homeKey, layerID string, meta copyMeta, why string) (ended int, err error) {
	dir := filepath.Join(m.homeCopiesRoot(homeKey), layerID)
	c := &m.copies
	unlock := c.lock(dir)
	c.mu.Lock()
	if c.removing == nil {
		c.removing = map[string]bool{}
	}
	if c.removing[dir] {
		c.mu.Unlock()
		unlock()
		return 0, nil // another forget is at it
	}
	c.removing[dir] = true
	c.mu.Unlock()
	unlock()
	defer func() {
		c.mu.Lock()
		delete(c.removing, dir)
		c.mu.Unlock()
	}()
	ended = m.endCopySessions(dir, why)
	deadline := time.Now().Add(forgetWait)
	for c.live(dir) > 0 {
		ended += m.endCopySessions(dir, why)
		if time.Now().After(deadline) {
			return ended, errors.New("a session on this home is still starting or ending — nothing was removed; try again in a moment")
		}
		time.Sleep(20 * time.Millisecond)
	}
	unlock = c.lock(dir)
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := m.Homes.ForgetTile(ctx, homeKey, homestore.Pin{}, filepath.Base(dir)); err != nil {
		if homestore.IsSealed(err) {
			return ended, fmt.Errorf("the vault is sealed, so this tile's home — kept encrypted — cannot be opened to be removed: nothing was removed; forget it once an admin unseals the vault: %w", err)
		}
		return ended, fmt.Errorf("it could not be removed: %w", err)
	}
	if err := m.forgetLayerRecord(homeKey, layerID, meta); err != nil {
		return ended, err
	}
	slog.Info("audit", "event", "home.copy.forget", "home", homeKey, "tile", meta.Tile, "ended", ended, "encrypted", true)
	return ended, nil
}

// forgetLayerRecord is what goes of the layer's record once its home is
// gone: the whole layer when nothing else is in it (no plaintext home kept,
// no copy from before), else the marks of the home and the answer.
func (m *Manager) forgetLayerRecord(homeKey, layerID string, meta copyMeta) error {
	dir := filepath.Join(m.homeCopiesRoot(homeKey), layerID)
	if !keptFromBefore(dir) && !hasHome(dir) {
		if err := m.removeLayer(dir); err != nil { // bind-ok: dir is data/home-copies/<key>/<id> (id checked a single name by ForgetHomeCopy) — data/ is xbind's, masked in every sandbox; it holds xbind's record of the tile alone (the home was in the volume)
			return fmt.Errorf("its record could not be removed: %w", err)
		}
		return nil
	}
	if err := removeMarks(dir, "told"); err != nil {
		return err
	}
	if meta.Chosen != 0 {
		meta.Chosen, meta.Via = 0, ""
		return writeCopyMeta(dir, meta)
	}
	return nil
}

// forgetKept removes a plaintext tile home kept once the home was
// encrypted (its id "<id>.kept"): home/ and its seed mark, by a confined
// run, under the layer's lock — no session is on it (it is never mounted
// once the home is encrypted). The layer goes with it when nothing else is
// in it.
func (m *Manager) forgetKept(homeKey, layerID string, meta copyMeta) error {
	dir := filepath.Join(m.homeCopiesRoot(homeKey), layerID)
	unlock := m.copies.lock(dir)
	defer unlock()
	defer func() {
		m.copies.mu.Lock()
		delete(m.copies.sizes, dir+"\x00"+homePart)
		m.copies.mu.Unlock()
	}()
	if !hasHome(dir) {
		return nil // another forget was at it
	}
	if err := m.removeLayer(filepath.Join(dir, "home")); err != nil { // bind-ok: the layer's home/, an entry xbind made in data/home-copies/<key>/<id> (data/ masked in every sandbox); mounted by nothing once the home is encrypted
		return fmt.Errorf("it could not be removed: %w", err)
	}
	if err := removeMarks(dir, "seeded"); err != nil {
		return fmt.Errorf("it could not be removed: %w", err)
	}
	slog.Info("audit", "event", "home.copy.forget", "home", homeKey, "tile", meta.Tile, "kept", true)
	return nil
}

// KeptTileHomes lists homeKey's PLAINTEXT tile homes kept once their
// home is encrypted — D255's layers with a home/ under data/home-copies,
// relative to the workspace: a migration moves the home alone, and these
// stay where they are (never shown to a session again; their person forgets them).
// None for a person whose home is not encrypted (those are in use).
func (m *Manager) KeptTileHomes(homeKey string) []string {
	if _, encrypted, err := m.volumeTiles(homeKey); err != nil || !encrypted {
		return nil
	}
	var out []string
	ents, _ := os.ReadDir(m.homeCopiesRoot(homeKey))
	for _, e := range ents {
		if e.IsDir() && homestore.TileID(e.Name()) && hasHome(filepath.Join(m.homeCopiesRoot(homeKey), e.Name())) {
			out = append(out, filepath.ToSlash(filepath.Join("data", homeCopiesDir, homeKey, e.Name(), "home")))
		}
	}
	return out
}

// leftNote is what a session says, once, on a tile whose plaintext home
// was not carried over when its person's home was encrypted (a migration
// moves the home alone): it is kept where it was, and this session has a
// new fresh home for the tile inside the volume — "" otherwise.
func (m *Manager) leftNote(o openOpts) string {
	if !o.home.enc.encrypted || o.launch == nil || o.launch.homeDir == "" {
		return ""
	}
	dir := o.launch.homeDir
	if !hasHome(dir) {
		return ""
	}
	unlock := m.copies.lock(dir)
	defer unlock()
	if marked(dir, "told-left") || mark(dir, "told-left") != nil {
		return ""
	}
	return "Your earlier home on " + o.home.src.Tile + " — from before your home was encrypted — was not carried over: it is kept, unencrypted, where it was, never used again, and listed as kept in your sign-in settings, where you can forget it. This session has a new fresh home for the tile, inside your encrypted home."
}
