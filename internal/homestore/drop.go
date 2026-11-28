package homestore

// drop.go — an admin's drop of an UNFINISHED copy (D256, the data-loss
// review): the volume of a migration that did not finish, never a home.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// DropMigration removes a's UNFINISHED copy — the volume of a migration
// that did not finish — when an admin asks (bx homes migrate --drop; the
// next package's worker never does it by itself). It is never a home: it
// is removed only when its state is "migrating" (and xbind's record does
// not list it as encrypted — StateOf refuses a rolled-back state), no hold
// of it runs, no migration of the account runs, and a look inside it finds
// none of what a session's overlay leaves (it was never mounted as a home).
// The volume is first renamed out of the account's name
// (homes/.enc/.drop-…, no home: no account id starts with a dot), then
// removed by a confined run. The plaintext home is not touched. It answers
// what was removed.
func (s *Store) DropMigration(ctx context.Context, a Account, o MigrateOptions) (string, error) {
	if err := s.checkAccount(a); err != nil {
		return "", err
	}
	switch {
	case !s.o.Isolated:
		return "", fmt.Errorf("%w: this workspace runs without sandboxes (--isolate)", ErrUnavailable)
	case s.runTool == nil && !confine.Isolated():
		return "", fmt.Errorf("%w: confined runs are off here", ErrUnavailable)
	case o.Tool == "":
		return "", fmt.Errorf("%w: xbind's own bx was not found", ErrUnavailable)
	}
	s.mu.Lock()
	for other := range s.migrations {
		s.mu.Unlock()
		return "", fmt.Errorf("%w: %s's home is being moved now", ErrMigrationRunning, other)
	}
	s.migrations[a.ID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.migrations, a.ID)
		s.mu.Unlock()
	}()
	unlockID := s.lock(idLock(a.ID))
	defer unlockID()
	unlock := s.lock(a.volume())
	defer unlock()
	if err := s.checkStuck(a); err != nil {
		return "", err
	}
	st, err := s.stateOf(a)
	if err != nil {
		return "", err
	}
	if st.State != StateMigrating {
		return "", fmt.Errorf("%w: %s's home has no unfinished copy to drop (its state is %s) — a home is never dropped", ErrNotMigrating, a.ID, st.State)
	}
	s.mu.Lock()
	hd := s.holds[a.volume()]
	epoch := s.epoch
	s.mu.Unlock()
	if hd != nil {
		return "", fmt.Errorf("%w: its volume is open (a hold of it runs)", ErrNotMigrating)
	}
	// a look inside: never mounted as a home (the copier's own check) —
	// through a hold of the volume alone, registered like every hold (a
	// seal ends it and waits for it), dropped under the volume's lock
	if err := s.join(epoch); err != nil {
		return "", err
	}
	h, gone, err := s.startVolumeHold(a, nil)
	if err != nil {
		s.starting.Done()
		return "", fmt.Errorf("its volume could not be mounted to be looked at: %w", err)
	}
	hd = newHeld(a, h, gone, epoch)
	hd.migration, hd.refs = true, 1
	s.mu.Lock()
	refused := s.refusalLocked(epoch)
	if refused == nil {
		s.holds[a.volume()] = hd
	}
	s.mu.Unlock()
	s.starting.Done()
	if refused != nil {
		_ = s.end(hd)
		return "", refused
	}
	go s.watch(hd)
	var out []byte
	code := -1
	// the home's copy, and each tile home's (migratetiles.go): none of
	// them was ever a session's — a clone per run (a detached mount is
	// attached once)
	specs := []hometree.CopySpec{{Src: volMount, Dst: volMount, Name: volHome, Traces: true}}
	// every tile tree the volume holds — not only the ones the state
	// names: a look inside lists vol/tiles
	names, lerr := s.volumeTileNames(ctx, h)
	if err = lerr; err == nil {
		for _, id := range names {
			if !TileID(id) {
				err = fmt.Errorf("the volume holds %q under %s/, which is no tile home of xbind's", id, volTiles)
				break
			}
			specs = append(specs, hometree.CopySpec{Src: volMount, Dst: volMount, Within: []string{volTiles, id}, Name: volHome, Traces: true})
		}
	}
	for _, sp := range specs {
		if err != nil {
			break
		}
		vb, closeClone, cerr := confine.MountedVolume(rawOf{h}, volMount, true)
		if err = cerr; err != nil {
			break
		}
		spec, _ := json.Marshal(sp)
		out, code, err = s.run(ctx, o, []sandbox.Bind{vb}, spec, "__homecopy")
		closeClone()
		if err != nil || code != hometree.ExitOK {
			break
		}
	}
	endErr := s.drop(hd, true) // (under the volume's lock, which this holds)
	switch {
	case endErr != nil:
		return "", fmt.Errorf("its volume's server could not be ended: %w", endErr)
	case err != nil:
		return "", fmt.Errorf("its volume could not be looked at: %w", err)
	case code == hometree.ExitRefused:
		return "", fmt.Errorf("%w: %v — it is not dropped", ErrNotMigrating, failure(out, code))
	case code != hometree.ExitOK:
		return "", fmt.Errorf("its volume could not be looked at: %w", failure(out, code))
	}
	// out of the account's name first (one rename), then removed
	aside := filepath.Join(s.encRoot(), ".drop-"+a.volume()+"-"+strconv.FormatInt(s.clock().UnixNano(), 36))
	// removes-ok: an UNFINISHED copy's volume (state migrating, no hold, never mounted as a home: checked above, under its locks), renamed out of its account's name at an admin's ask
	if err := os.Rename(s.dir(a), aside); err != nil {
		return "", fmt.Errorf("the unfinished copy could not be moved aside: %w", err)
	}
	// bind-ok: used for aside alone, homes/.enc/.drop-<volume>-<n> — homes/ is given to no sandbox (a session gets homes/<id> alone, D257) and .enc is xbind's own (0700); the rename above made the name
	removeAll := confine.RemoveAll
	if s.removeAll != nil {
		removeAll = s.removeAll
	}
	// removes-ok: that unfinished copy, by a confined run (its ciphertext is owned by the sessions' uids)
	if err := removeAll(ctx, aside); err != nil {
		return aside, fmt.Errorf("the unfinished copy was taken out of %s's name and could not be removed (%v): %s is no home, and can be removed by hand", a.ID, err, aside)
	}
	slog.Info("audit", "event", "home.migrate.drop", "account", a.ID, "volume", a.volume())
	s.noteMigration(a, Outcome{Result: ResultNotMigrated, Why: "its unfinished copy was dropped at an admin's ask"})
	return s.dir(a), nil
}

// ErrNotMigrating: there is no unfinished copy to drop.
var ErrNotMigrating = errors.New("there is no unfinished copy to drop")

// volumeTileNames lists vol/tiles of h's volume, by a confined run with its
// raw clone (none there: none).
func (s *Store) volumeTileNames(ctx context.Context, h hold) ([]string, error) {
	vb, done, err := confine.MountedVolume(rawOf{h}, volMount, true)
	if err != nil {
		return nil, err
	}
	defer done()
	res, err := s.runConfined(ctx, confine.Cmd{Argv: []string{"sh", "-c", `d="$1"; [ -d "$d" ] || exit 0; ls -1A -- "$d"`, "sh", volMount + "/" + volTiles},
		Binds: []sandbox.Bind{vb}, Env: []string{"LC_ALL=C"}, FSCaps: true, Timeout: time.Minute, MaxOutput: 1 << 20})
	if err != nil {
		return nil, fmt.Errorf("its tile homes could not be listed: %w", err)
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(res.Stdout)), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}
