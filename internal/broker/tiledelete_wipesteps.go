package broker

// tiledelete_wipesteps.go — a wipe's steps (D352), in order, each written
// into the record before it runs and again once it is done, each safe to
// run again: a crash or a restart mid-wipe goes on forward from the first
// step not done — never back, once the keys are gone.
//
//  1. prepare      no download of its archive runs, nothing of its holding
//                  roots is mounted (an archive's view a crash left)
//  2. backup-keys  its backup keys tombstoned (data/vault/.backup-keys/
//                  erased.json: the erase's commit point), their held files
//                  destroyed, the archiver bound at the delete asked to drop
//                  every version sealed under them
//  3. volume-keys  every held encrypted volume's gocryptfs.conf destroyed:
//                  its ciphertext is unreadable from here on
//  4. sealed       what the vault's own key seals — its vault files, its kv
//                  copy, its namespaces' kv files — removed; KeysGone
//  5. overwrite    per holding root: where its filesystem makes it mean
//                  something, every file with one link overwritten (confined)
//  6. unlink       per holding root: everything unlinked (confined), the
//                  second holding root removed
//  7. log          one line in data/deleted/log.jsonl
//  8. tell         its admins and managers told
//
// then the record goes, and with it the last of the tile.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	wipePrepare    = "prepare"
	wipeBackupKeys = "backup-keys"
	wipeVolumeKeys = "volume-keys"
	wipeSealed     = "sealed"
	wipeOverwrite  = "overwrite"
	wipeUnlink     = "unlink"
	wipeLog        = "log"
	wipeTell       = "tell"
)

// testWipeCrash, in tests: true kills the wipe after step n's journal write
// ("begun") or after the step ("done"), as a killed xbind would.
var testWipeCrash func(n int, phase string) bool

type wipeStepSpec struct{ op, target string }

// wipePlan is r's steps, in order.
func wipePlan(r *tiledelete.Record) []wipeStepSpec {
	plan := []wipeStepSpec{{wipePrepare, ""}, {wipeBackupKeys, ""}, {wipeVolumeKeys, ""}, {wipeSealed, ""}}
	for _, h := range r.Holds {
		plan = append(plan, wipeStepSpec{wipeOverwrite, h})
	}
	for _, h := range r.Holds {
		plan = append(plan, wipeStepSpec{wipeUnlink, h})
	}
	return append(plan, wipeStepSpec{wipeLog, ""}, wipeStepSpec{wipeTell, ""})
}

// wipeSteps runs rec's wipe on from its first step not done, then removes
// the record. The caller loaded rec wiping; only this runs on a wiping
// record, and every act that could race it refuses one (each takes the
// record deleted).
func (b *Broker) wipeSteps(ctx context.Context, rec *tiledelete.Record) error {
	area := b.tdel().area
	save := func() error {
		unlock := area.Lock(rec.ID)
		defer unlock()
		return area.Save(rec)
	}
	if err := rec.CheckWipeTargets(); err != nil {
		return err
	}
	if rec.Wipe.Error != "" { // a try again: it is wiping, no more failed, until a step fails again
		rec.Wipe.Error, rec.Wipe.NextTry = "", time.Time{}
		if err := save(); err != nil {
			return err
		}
	}
	for _, sp := range wipePlan(rec) {
		if err := ctx.Err(); err != nil {
			return err
		}
		i := slices.IndexFunc(rec.Wipe.Steps, func(s tiledelete.WipeStep) bool { return s.Op == sp.op && s.Target == sp.target })
		if i >= 0 && rec.Wipe.Steps[i].Done {
			continue
		}
		if i < 0 {
			i = len(rec.Wipe.Steps)
			rec.Wipe.Steps = append(rec.Wipe.Steps, tiledelete.WipeStep{N: i, Op: sp.op, Target: sp.target})
			if err := save(); err != nil {
				return err
			}
		}
		if testWipeCrash != nil && testWipeCrash(i, "begun") {
			return errTestCrash
		}
		note, err := b.wipeStep(ctx, rec, sp)
		if err != nil {
			return fmt.Errorf("%s: %w", strings.TrimSpace(sp.op+" "+sp.target), err)
		}
		s := &rec.Wipe.Steps[i]
		s.Done, s.Note, s.At = true, note, b.wipeNow()
		if sp.op == wipeSealed {
			rec.Wipe.KeysGone = true
		}
		if err := save(); err != nil {
			return err
		}
		if testWipeCrash != nil && testWipeCrash(i, "done") {
			return errTestCrash
		}
	}
	// the end: the record, the last of it
	if err := tiledelete.RemoveHold(b.Reg.Root, rec.Holds[0], true); err != nil {
		return err
	}
	slog.Warn("tile wiped", "tile", rec.Tile, "id", rec.ID, "by", rec.Wipe.By.Name(), "via", rec.Wipe.By.Via)
	b.publishDeleted("wiped", rec)
	return nil
}

// overwrites reports whether hold's files are overwritten (the decision the
// wipe's beginning wrote).
func overwrites(rec *tiledelete.Record, hold string) bool {
	for _, s := range rec.Wipe.Shred {
		if s.Hold == hold {
			return s.Viable
		}
	}
	return false
}

// wipeStep does one step, answering what it did in words.
func (b *Broker) wipeStep(ctx context.Context, rec *tiledelete.Record, sp wipeStepSpec) (string, error) {
	root := b.Reg.Root
	ow := overwrites(rec, rec.Holds[0])
	switch sp.op {
	case wipePrepare:
		b.cutArchives(rec.ID)
		for _, h := range rec.Holds {
			if err := resenc.UnmountUnder(filepath.Join(root, filepath.FromSlash(h))); err != nil {
				return "", err
			}
		}
		words := "no download of its archive runs, nothing of it is mounted"
		if left := b.removeMountDirs(rec); len(left) > 0 {
			words += "; its views' directories that aren't empty stay: " + strings.Join(left, ", ")
		}
		return words, nil
	case wipeBackupKeys:
		return b.wipeBackupKeys(rec, ow)
	case wipeVolumeKeys:
		n, overwritten, err := tiledelete.DestroyVolumeKeys(root, rec, ow)
		if err != nil {
			return "", err
		}
		if left, err := tiledelete.VolumeKeysLeft(root, rec); err != nil || len(left) > 0 {
			return "", fmt.Errorf("volume keys still there after their destruction: %v %v", left, err)
		}
		if n == 0 {
			return "it held no encrypted volume", nil
		}
		how := "unlinked"
		if overwritten > 0 {
			how = "overwritten, then unlinked"
		}
		return fmt.Sprintf("%d encrypted volume key(s) destroyed (each volume's gocryptfs.conf, %s): its volumes' data — main's, its deployments', people's partitions' — is unreadable from now on", n, how), nil
	case wipeSealed:
		n, err := tiledelete.RemoveSealed(root, rec, ow)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "it held nothing sealed under the vault's key", nil
		}
		how := "unlinked: the vault's key is the workspace's and stays, so what their freed blocks keep opens with the vault passphrase"
		if ow {
			how = "overwritten, then unlinked"
		}
		return fmt.Sprintf("%d file(s) sealed under the vault's key — its vault values, its kv copy, its namespaces' kv files — %s", n, how), nil
	case wipeOverwrite:
		sh := tiledelete.Shred{Hold: sp.target}
		for _, s := range rec.Wipe.Shred {
			if s.Hold == sp.target {
				sh = s
			}
		}
		if !sh.Viable {
			return "not overwritten, only unlinked: " + sh.Why, nil
		}
		n, skipped, err := tiledelete.Overwrite(ctx, root, sp.target)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d file(s) overwritten once with zeros (%s); %d with another link only unlinked", n, sh.Why, skipped), nil
	case wipeUnlink:
		if err := tiledelete.Unlink(ctx, root, sp.target); err != nil {
			return "", err
		}
		if left, err := tiledelete.HoldLeft(root, sp.target); err != nil || len(left) > 0 {
			return "", fmt.Errorf("%s still holds %v after the unlink (%v)", sp.target, left, err)
		}
		if sp.target != rec.Holds[0] {
			if err := tiledelete.RemoveHold(root, sp.target, false); err != nil {
				return "", err
			}
		}
		return "everything held unlinked", nil
	case wipeLog:
		return "its line written", b.logWiped(rec)
	case wipeTell:
		b.tellWiped(rec)
		return "its admins and managers told", nil
	}
	return "", fmt.Errorf("no wipe step %q", sp.op)
}

// wipeBackupKeys erases the record's backup keys: tombstones first (the
// commit point: from then on each key is refused wherever it is met), then
// the held key files destroyed, then the archiver bound at the delete asked
// to drop every version sealed under them. Run again it writes no second
// tombstone and asks the archiver again.
func (b *Broker) wipeBackupKeys(rec *tiledelete.Record, overwrite bool) (string, error) {
	if len(rec.BackupKeys) == 0 {
		return "it held no backup key: no archive of it was sealed in this workspace", nil
	}
	ks := b.backupKeys()
	held := rec.Holds[0] + "/" + tiledelete.TreeDir + "/data/vault/" + backupKeysDir
	reason := fmt.Sprintf("the tile %s was deleted (record %s) and wiped", rec.Tile, rec.ID)
	if err := ks.tombstoneHeld(rec, held, reason, rec.Wipe.By.Name()); err != nil {
		return "", err
	}
	for _, id := range rec.BackupKeys {
		if _, err := tiledelete.DestroyFile(b.Reg.Root, held, id+".json", overwrite); err != nil {
			return "", err
		}
	}
	words := fmt.Sprintf("%d backup key(s) erased (tombstoned in data/vault/%s/%s, their files destroyed): every archive of it sealed under them is unreadable from now on, wherever a copy is", len(rec.BackupKeys), backupKeysDir, backupErasedFile)
	words += "; " + b.archiverEraseHeld(rec)
	ex := ks.exports()
	n := 0
	for _, id := range rec.BackupKeys {
		if slices.Contains(ex.IDs, id) {
			n++
		}
	}
	if n > 0 {
		words += fmt.Sprintf("; %d of them are in a key bundle exported on %s (bx backup keys export): whoever holds that file and the vault passphrase can still open those archives", n, dateOf(ex.Last))
	}
	return words, nil
}

// archiverEraseHeld asks the archiver bound when the tile was deleted to
// drop every version sealed under its keys (POST /archive/erase — by key,
// no listing), and says where what it couldn't drop still is.
func (b *Broker) archiverEraseHeld(rec *tiledelete.Record) string {
	prov := rec.Archiver
	where := fmt.Sprintf("its archives were kept under %s, %s and %s at %s", util.CompKey(rec.Tile), dataArchiveKey(rec.Tile), ".deployments."+util.TileKey(rec.Tile)+".*", prov)
	switch {
	case prov == "":
		return "no archiver was bound when it was deleted"
	case prov == rec.Tile:
		return "it was its own archiver: what it kept went with it"
	}
	if _, ok := b.Reg.Component(prov); !ok {
		return "the archiver it had, " + prov + ", is gone: " + where + ", unreadable"
	}
	body, _ := json.Marshal(map[string]any{"subkeys": rec.BackupKeys})
	ctx, end := context.WithTimeout(context.Background(), archiverPatience)
	defer end()
	code, resp, err := b.archiveCall(ctx, "POST", prov, "/archive/erase", bytes.NewReader(body), "")
	switch {
	case err != nil:
		return "the archiver couldn't be asked (" + err.Error() + "): " + where + ", unreadable, until its retention prunes them"
	case code == 404 || code == 405:
		return "the archiver " + prov + " can't delete by key (update it): " + where + ", unreadable, until its retention prunes them"
	case code >= 400:
		return "the archiver " + prov + " refused (" + firstLine(string(resp)) + "): " + where + ", unreadable, until its retention prunes them"
	}
	var out struct {
		Deleted int `json:"deleted"`
	}
	_ = json.Unmarshal(resp, &out)
	return fmt.Sprintf("the archiver %s deleted %d version(s) sealed under them; archives made there before backups were sealed (plain tars, under %s) no key erases — delete them at the archiver", prov, out.Deleted, util.CompKey(rec.Tile))
}

// tombstoneHeld writes a tombstone for each of rec's backup keys not
// tombstoned yet (subject and generation from its held file, when it is
// still there to read): the erase's commit point. The keys' files are in
// the holding area (held), not in the store's directory.
func (s *backupKeyStore) tombstoneHeld(rec *tiledelete.Record, held, reason, by string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tombs, err := s.tombstones()
	if err != nil {
		return err
	}
	now := nowStamp(time.Now())
	var add []backupTombstone
	for _, id := range rec.BackupKeys {
		if tombstoned(tombs, id) {
			continue
		}
		t := backupTombstone{ID: id, Tile: rec.Tile, ErasedAt: now, Reason: reason, By: by}
		if data, err := readHeldFile(s.b.Reg.Root, held, id+".json"); err == nil {
			var k backupSubkey
			if json.Unmarshal(data, &k) == nil && k.ID == id {
				t.Subject, t.Gen = k.Subject, k.Gen
			}
		}
		add = append(add, t)
	}
	if len(add) == 0 {
		return nil
	}
	if err := s.writeTombstones(append(tombs, add...)); err != nil {
		return err
	}
	for _, t := range add {
		slog.Info("backup key erased", "id", t.ID, "subject", t.Subject, "tile", t.Tile, "gen", t.Gen, "reason", reason, "by", by)
	}
	return nil
}

// readHeldFile reads a small file of xbind's own in the holding area,
// reached from the workspace root with no link on the way.
func readHeldFile(root, dir, name string) ([]byte, error) {
	f, err := openHeld(root, dir+"/"+name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil, err
	}
	return buf[:n], nil
}

// logWiped appends the wipe's line to the area's log, once (a line already
// there for it from a run a crash cut short is enough): who deleted it,
// who wiped it, when, and what each step destroyed and how.
func (b *Broker) logWiped(rec *tiledelete.Record) error {
	area := b.tdel().area
	if area.Logged("wiped", rec.ID) {
		return nil
	}
	var did []string
	for _, s := range rec.Wipe.Steps {
		if s.Done && s.Op != wipeLog && s.Op != wipeTell && s.Note != "" {
			did = append(did, strings.TrimSpace(s.Op+" "+s.Target)+": "+s.Note)
		}
	}
	deleted := rec.By
	if deleted.At.IsZero() {
		deleted.At = rec.Committed
	}
	return area.Log(tiledelete.LogLine{Op: "wiped", ID: rec.ID, Tile: rec.Tile, By: rec.Wipe.By, At: b.wipeNow(),
		Deleted: &deleted, Began: rec.Wipe.Began, Destroyed: did, Shred: rec.Wipe.Shred,
		Note: "nothing of it is left in xbind's state but this line (and the backup keys' tombstones)"})
}

// errHeld is a held file that couldn't be opened.
var errHeld = errors.New("not a file of the holding area")

// openHeld opens the workspace-relative file rel of the holding area with
// no link on the way.
func openHeld(root, rel string) (*os.File, error) {
	if !strings.HasPrefix(rel, tiledelete.Dir+"/") {
		return nil, errHeld
	}
	return fsutil.OpenNoSymlinks(root, rel)
}

// removeMountDirs removes the empty directories its volumes' views were
// mounted on (.xbin/resenc/<ScopeKey>, …/.deployments/<escS>,
// …/.partitions/<escS>): nothing a delete moves — they held only mounts —
// and nothing of it may be left. Only while no tile stands at its path
// (a new tile's mountpoints are its own), under its scope's hold (nothing
// mounts there meanwhile); a directory that isn't empty stays, said.
func (b *Broker) removeMountDirs(rec *tiledelete.Record) []string {
	if !rec.RootsScope {
		return nil
	}
	if _, there := b.Reg.Component(rec.Tile); there {
		return nil
	}
	release := b.holdScopeForDelete(rec.Tile, rec.Tile)
	defer release()
	es := escS(rec.Tile)
	var left []string
	for _, d := range []struct {
		rel   string
		depth int
	}{{".xbin/resenc/" + scopeDataKey(rec.Tile), 1}, {".xbin/resenc/" + deploymentsLevel + "/" + es, 3}, {".xbin/resenc/" + scopePartitionsKey(rec.Tile), 4}} {
		l, err := tiledelete.RemoveEmptyDirs(b.Reg.Root, d.rel, d.depth)
		if err != nil {
			slog.Warn("tile wipe: its views' directories couldn't be removed", "tile", rec.Tile, "dir", d.rel, "err", err)
			left = append(left, d.rel)
		}
		left = append(left, l...)
	}
	return left
}
