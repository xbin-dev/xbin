package homestore

// migrate.go — moving a person's PLAINTEXT home into their encrypted
// volume (D256; plans/homes/encrypted-homes.md §5, as built: §3.14).
//
// One run, for one account with no live session: preflight → copy →
// verify → flip. Every look at the home's contents and every write into
// the volume is a confined run of the daemon's own bx (internal/hometree,
// D78) — xbind's process reads no byte of the home and writes none into
// the volume. The plaintext home is bound into those runs READ-ONLY and is
// never written, renamed or removed: after a migration homes/<id> is byte
// for byte what it was (the owner's rule). Nothing here deletes anything
// of a person's; what this file removes is its own throwaway probe volume.
//
// The states, and the order on disk that makes a crash at any instant
// safe:
//
//	plain ──(volume made, state "migrating")──> migrating ──(flip)──> encrypted
//
//   - "migrating" is written with the volume's birth (the volume gets its
//     name with its state in it, by one rename): from then until the flip
//     the plaintext home is the home in use (Policy), and the partial
//     volume is opened by nothing but this file;
//   - the flip is ONE atomic write of state.json — encrypted, with the
//     digest that source and volume both had and when — made after the
//     copy, after both digests were taken and compared, after the
//     volume's server was ended and its ciphertext synced to disk, under
//     the per-id lock no session starts without (plain.go) and the
//     volume's own. There is no instant at which the state says
//     "encrypted" of a volume that was not verified: before the rename it
//     says "migrating", after it the verified digest is in it;
//   - a crash before the flip leaves "migrating" and the plaintext home in
//     use; a run again resumes (the copier skips what is done). A crash
//     after it has nothing left to do (xbind's record of encrypted homes,
//     written last, is repaired by StateOf).
//
// For the next work package (the background worker, ending sessions to
// migrate, the kept list, export, attach/keep): Migrate is the library it
// calls; the source is one tree into one named directory of the volume
// (volHome), so further trees (a person's home copies) are further
// (source, directory) pairs through the same three tools.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The results of a run (Outcome.Result).
const (
	// ResultEncrypted: the volume is the home now (or was already).
	ResultEncrypted = "encrypted"
	// ResultNotMigrated: the home was judged not to be migrated, and why
	// (a refused entry with its path, the space, a live session): the
	// plaintext home is in use as before.
	ResultNotMigrated = "not-migrated"
	// ResultMigrating: the move is under way and not done — a copy that did
	// not finish, a verify that did not match, a flip that was refused:
	// the plaintext home is in use, the partial volume is kept and a run
	// again resumes it.
	ResultMigrating = "migrating"
)

// MigrateOptions are what a run is given.
type MigrateOptions struct {
	// Tool is the daemon's bx, bound read-only into each confined run at
	// toolPath: its __homecheck, __homecopy and __treesum do the work.
	Tool string
	// Busy, when set, counts live sessions of the account this Store does
	// not see (the terminal manager's): the run is refused while it answers
	// more than none — at its start and at the flip.
	Busy func() int
	// MarginPercent and MarginMin are the space rule (§5.4): after the
	// copy, the filesystem holding homes/.enc keeps the larger of
	// MarginPercent % of its size and MarginMin bytes free. Zero: 10 % and
	// 5 GiB.
	MarginPercent float64
	MarginMin     int64
	// Timeout bounds each confined run (0: 24 hours).
	Timeout time.Duration
}

// Outcome is what one run did.
type Outcome struct {
	Account Account `json:"-"`
	Result  string  `json:"result"`
	// State is the home's state when the run ended.
	State State `json:"state"`
	// Why is the reason when the home is not encrypted at the end, Path the
	// entry it concerns (relative to the home) when there is one.
	Why  string `json:"why,omitempty"`
	Path string `json:"path,omitempty"`
	// Digest and Verified: the verified digest and when (encrypted).
	Digest   string `json:"digest,omitempty"`
	Verified int64  `json:"verified,omitempty"`
	Kept     *Kept  `json:"kept,omitempty"`
	// What the copy did (its last run).
	Copied  int64 `json:"copied,omitempty"`
	Skipped int64 `json:"skipped,omitempty"`
	Written int64 `json:"written,omitempty"`
	Steps   int64 `json:"-"` // (the changes the copy made: a test's kill points)
	// Partial is where an unfinished copy is kept when the run ends with
	// one (its volume's directory, in state migrating): a run again resumes
	// it, and an admin's drop (DropMigration) removes it.
	Partial string `json:"partial,omitempty"`
	// Notes are things the person who asked should know (the operator's
	// switch, a home that was already encrypted).
	Notes []string `json:"notes,omitempty"`
}

// ErrMigrationRunning: a run is under way already — this account's, or
// another's (one home is moved at a time).
var ErrMigrationRunning = errors.New("a migration of a home is under way already")

// The paths inside a confined run.
const (
	toolPath   = "/opt/xbin/bin/bx" // the daemon's bx (term's agentHostPath)
	srcMount   = "/mnt/home"        // the plaintext home, read-only
	volMount   = "/mnt/volume"      // the volume's raw clone
	probeEntry = "probe"            // the probe's directory in its throwaway volume
)

// default space rule
const (
	defaultMarginPercent = 10
	defaultMarginMin     = 5 << 30
)

// hook is a test's stop at a named point of a run ("created", "copied",
// "summed", "verified", "synced", "flip"): an error ends the run there, as
// a crash would — with what is on disk as it is at that point.
func (s *Store) hook(point string) error {
	if s.migrateHook != nil {
		return s.migrateHook(point)
	}
	return nil
}

// Migrate moves a's plaintext home, homes/<id>, into its volume: preflight,
// copy, verify, flip (the file's comment). It is for an account with NO
// live session — none is ended here — and refuses when one is there, or
// opens meanwhile. The error is for a run that cannot be made here at all
// (no sandboxes, no vault, a sealed vault, a host that cannot mount a
// volume, a home that cannot be judged, a run under way); everything that
// is about this home is the Outcome: encrypted, not migrated and why, or
// still migrating and why.
func (s *Store) Migrate(ctx context.Context, a Account, o MigrateOptions) (out Outcome, err error) {
	if err := s.checkAccount(a); err != nil {
		return Outcome{}, err
	}
	switch {
	case !s.o.Isolated:
		return Outcome{}, fmt.Errorf("%w: this workspace runs without sandboxes (--isolate): a home is copied into its volume only by confined runs, and the volume is mounted only inside a sandbox", ErrUnavailable)
	case s.runTool == nil && !confine.Isolated():
		return Outcome{}, fmt.Errorf("%w: confined runs are off here, and a home is read and written only by them", ErrUnavailable)
	case o.Tool == "":
		return Outcome{}, fmt.Errorf("%w: xbind's own bx was not found, and the copy is made by it", ErrUnavailable)
	}
	// one home at a time (§5.2): two copies at once would each pass the
	// space rule against the same free space
	s.mu.Lock()
	for other := range s.migrations {
		s.mu.Unlock()
		if other == a.ID {
			return Outcome{}, ErrMigrationRunning
		}
		return Outcome{}, fmt.Errorf("%w: %s's home is being moved now, and one home is moved at a time", ErrMigrationRunning, other)
	}
	s.migrations[a.ID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.migrations, a.ID)
		s.mu.Unlock()
	}()
	out = Outcome{Account: a}
	defer func() {
		if err == nil {
			s.noteMigration(a, out)
		}
	}()
	st, err := s.stateOf(a)
	if err != nil {
		return Outcome{}, err
	}
	if st.State == StateEncrypted {
		out.Result, out.State = ResultEncrypted, StateEncrypted
		out.Notes = append(out.Notes, "the home was encrypted already: nothing was done")
		if m := st.Migration; m != nil {
			out.Digest, out.Verified, out.Kept = m.Digest, m.Verified, m.Kept
		}
		return out, nil
	}
	out.State = st.State
	if st.State == StateMigrating {
		out.Partial = s.dir(a)
	}
	if err := s.checkStuck(a); err != nil {
		return Outcome{}, err
	}
	if err := s.Available(); err != nil {
		return Outcome{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	// the key: derived now only to learn that it can be (a sealed vault is
	// a refusal, before anything is read or made)
	if pw, err := s.password(a); err != nil {
		return Outcome{}, err
	} else {
		wipe(pw)
	}
	not := func(why, path string) (Outcome, error) {
		out.Result, out.Why, out.Path = ResultNotMigrated, why, path
		if out.State == StateMigrating {
			out.Result = ResultMigrating // (the partial volume is there, and kept)
		}
		return out, nil
	}
	still := func(why, path string) (Outcome, error) {
		out.Result, out.State, out.Why, out.Path = ResultMigrating, StateMigrating, why, path
		return out, nil
	}
	src := s.plainHome(a)
	fi, err := os.Lstat(src)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return not("there is no unencrypted home to move ("+src+" is not there)", "")
	case err != nil:
		return not(err.Error(), "")
	case !fi.IsDir():
		return not(src+" is not a directory of its own (a link, or a file): it is not moved", "")
	}
	if kept := s.keptBy(a.ID, a.Instance); kept != "" {
		return Outcome{}, s.keptRefusal(a.ID, kept)
	}
	if st.State == StateMigrating {
		// a run again resumes only into a copy of the SAME directory: one
		// made again since (deleted by hand, born anew by a session) is not
		// the home this copy is of, and the copy's removals would take what
		// the old home had (the review's F5)
		if why := s.notTheSource(st, src); why != "" {
			out.Partial = s.dir(a)
			return not(why+" — nothing was changed; the unfinished copy stays at "+s.dir(a)+" until an admin drops it (bx homes migrate --drop "+a.ID+")", "")
		}
	}
	if n := s.busy(a, o); n > 0 {
		return not(fmt.Sprintf("%d session(s) are open on this home: a home is moved only while none is (end them first)", n), "")
	}

	// 1. the preflight: the home, measured and judged, as a confined run sees it
	chk, err := s.preflight(ctx, a, o, src, fi)
	if err != nil {
		return not("the preflight could not read the home: "+err.Error(), "")
	}
	if chk.RefusedCount > 0 {
		r := chk.Refused[0]
		why := r.Why
		if chk.RefusedCount > 1 {
			why += fmt.Sprintf(" (and %d more)", chk.RefusedCount-1)
		}
		return not("it holds what the encrypted volume cannot be given: "+why, r.Path)
	}
	if err := s.checkSpace(ctx, a, o, chk, st.State == StateMigrating); err != nil {
		return not(err.Error(), "")
	}
	// what the volume is asked to keep — each xattr at its largest value,
	// the earliest and the latest mtime — tried on a throwaway volume
	if path, why, err := s.probeVolume(ctx, o, src, chk); err != nil {
		return not("the volume could not be tried with what the home holds: "+err.Error(), "")
	} else if why != "" {
		return not(why, path)
	}

	// 2. the volume, "migrating"
	if st.State == StatePlain {
		if err := s.createMigrating(a, src); err != nil {
			if IsSealed(err) || errors.Is(err, ErrHoldStuck) || errors.Is(err, ErrStopping) {
				return Outcome{}, err
			}
			return not("its volume could not be made: "+err.Error(), "")
		}
		out.State = StateMigrating
	}
	out.Partial = s.dir(a) // (from here a run that ends unfinished leaves it)
	if err := s.hook("created"); err != nil {
		return out, err
	}
	if st, err = s.stateOf(a); err != nil {
		return Outcome{}, err
	} else if st.State != StateMigrating || st.Migration == nil {
		return still("its state changed while it was being moved (it is "+string(st.State)+")", "")
	}
	// the cipher directory, opened BEFORE anything is written into the
	// volume: its syncfs reports a writeback error of any write since —
	// one opened later would not (the review's F6)
	sync, err := os.Open(filepath.Join(s.dir(a), volumeDir))
	if err != nil {
		return still("the volume's cipher directory: "+err.Error(), "")
	}
	defer sync.Close()

	// 3. the copy, into the volume's raw clone
	l, err := s.openMigration(a)
	if err != nil {
		if IsSealed(err) || errors.Is(err, ErrHoldStuck) || errors.Is(err, ErrStopping) {
			return Outcome{}, err
		}
		return still("its volume could not be mounted for the copy: "+err.Error(), "")
	}
	released := false
	release := func() error {
		if released {
			return nil
		}
		released = true
		return l.Release()
	}
	defer release()
	cr, cpath, cwhy, err := s.copyInto(ctx, o, l, src, st.Migration.Full)
	out.Copied, out.Skipped, out.Written, out.Steps = cr.Copied, cr.Skipped, cr.Written, cr.Steps
	switch {
	case err != nil:
		return still("the copy did not finish: "+err.Error(), "")
	case cwhy != "":
		return still("it holds what the encrypted volume cannot be given: "+cwhy, cpath)
	case cr.RootDev != chk.RootDev || cr.RootIno != chk.RootIno:
		return still("the copy read another directory than the preflight did: "+src+" was replaced meanwhile", "")
	}
	if err := s.hook("copied"); err != nil {
		return out, err
	}

	// 4. the copy's digest — then the volume's server ends and its
	// ciphertext goes to disk — and the HOME's digest LAST, so that what it
	// says of the home is as late as can be before the flip (the review's
	// F1: taken first, a host edit while the copy was summed and synced
	// went unseen)
	vb, done, err := confine.MountedVolume(l, volMount, true)
	if err != nil {
		return still("the copy's digest could not be taken: "+err.Error(), "")
	}
	dstSum, err := s.treesum(ctx, o, []sandbox.Bind{vb}, volMount+"/"+volHome)
	done()
	if err != nil {
		return still("the copy's digest could not be taken: "+err.Error(), "")
	}
	if err := s.hook("dest-summed"); err != nil {
		return out, err
	}
	if err := release(); err != nil {
		return still("the volume's server could not be ended after the copy: "+err.Error(), "")
	}
	syncDir := syncfs
	if s.syncHook != nil {
		syncDir = s.syncHook
	}
	if err := syncDir(sync); err != nil {
		return still("the volume's ciphertext could not be written to disk: "+err.Error()+" — the copy may be damaged; a run again copies every file", "")
	}
	if err := s.hook("synced"); err != nil {
		return out, err
	}
	// no session may start from here to the flip (the generation)
	gen0, quiet := s.plainQuiet(a.ID)
	if !quiet || s.busy(a, o) > 0 {
		return still("a session opened on the home while it was copied: it is moved once none is", "")
	}
	srcSum, err := s.treesum(ctx, o, []sandbox.Bind{confine.At(src, srcMount, true)}, srcMount)
	if err != nil {
		return still("the home's digest could not be taken: "+err.Error(), "")
	}
	if srcSum.RootDev != chk.RootDev || srcSum.RootIno != chk.RootIno {
		return still("the digest read another directory than the preflight did: "+src+" was replaced meanwhile", "")
	}
	if err := s.hook("source-summed"); err != nil {
		return out, err
	}
	if srcSum.Digest != dstSum.Digest {
		// a file changed in place with its mtime set back would be skipped
		// again: the next copy writes everything. And WHERE they differ is
		// said, so that nobody meets "does not match" again and again
		if err := s.markFull(a); err != nil {
			slog.Warn("homestore: a migration's next copy could not be marked full", "account", a.ID, "err", err)
		}
		where := s.whereTheyDiffer(ctx, o, a, src)
		return still(fmt.Sprintf("the copy does not match the home (its digest %s, the home's %s)%s: it is not used; a run again copies every file", short(dstSum.Digest), short(srcSum.Digest), where), "")
	}
	if err := s.hook("verified"); err != nil {
		return out, err
	}

	// 5. the flip — after a last stat-only look that the home is as its
	// digest found it
	kept := &Kept{Path: filepath.ToSlash(filepath.Join("homes", a.ID)), Bytes: srcSum.Bytes, Allocated: chk.Allocated, Entries: srcSum.Entries}
	nst, err := s.flip(ctx, a, o, gen0, srcSum, kept)
	if err != nil {
		if errors.Is(err, errFlipRefused) {
			return still(err.Error(), "")
		}
		return out, err
	}
	out.Result, out.State, out.Why, out.Path, out.Partial = ResultEncrypted, StateEncrypted, "", "", ""
	out.Digest, out.Verified, out.Kept = nst.Migration.Digest, nst.Migration.Verified, nst.Migration.Kept
	return out, nil
}

// notTheSource says why src is not the directory st's unfinished copy is
// of ("" — it is).
func (s *Store) notTheSource(st stateFile, src string) string {
	m := st.Migration
	if m == nil || m.From == nil {
		return "this unfinished copy does not say which directory it is of (an earlier build made it), so it is not resumed"
	}
	now, err := dirIDOf(src)
	if err != nil {
		return src + ": " + err.Error()
	}
	if !m.From.same(now) {
		return src + " is not the directory this unfinished copy was made from (it was replaced, or made again, since " + time.UnixMilli(m.Started).UTC().Format("2006-01-02 15:04 UTC") + ")"
	}
	return ""
}

// whereTheyDiffer is bx __treediff of the home and the copy — in a run of
// its own, the volume opened again for it — as a clause for a sentence
// ("": it could not be told).
func (s *Store) whereTheyDiffer(ctx context.Context, o MigrateOptions, a Account, src string) string {
	l, err := s.openMigration(a)
	if err != nil {
		return ""
	}
	defer l.Release()
	vb, done, err := confine.MountedVolume(l, volMount, true)
	if err != nil {
		return ""
	}
	defer done()
	out, code, err := s.run(ctx, o, []sandbox.Bind{confine.At(src, srcMount, true), vb}, nil, "__treediff", srcMount, volMount+"/"+volHome)
	var d hometree.Difference
	switch {
	case err != nil:
		return " (where they differ could not be told: " + err.Error() + ")"
	case code != hometree.ExitOK || json.Unmarshal(out, &d) != nil:
		return " (where they differ could not be told: " + failure(out, code).Error() + ")"
	case d.Field == "":
		return " (no entry differs now: the home changed while it was summed)"
	}
	return " — first at " + hometree.DifferenceWords(d)
}

// short is a digest's first 16 digits, for a sentence.
func short(d string) string {
	if len(d) > 16 {
		return d[:16]
	}
	return d
}

// busy counts the account's live sessions: those on its plaintext home
// (plain.go) and those the caller knows of (Busy).
func (s *Store) busy(a Account, o MigrateOptions) int {
	n := s.PlainUses(a.ID)
	if o.Busy != nil {
		n += o.Busy()
	}
	return n
}

func (o MigrateOptions) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return 24 * time.Hour
}

// run runs one of bx's tools in a confined run with the file capabilities
// and binds, the tool itself bound read-only at toolPath. It answers what
// the tool printed and its exit code; an error is a run that could not be
// made or did not end (a timeout).
func (s *Store) run(ctx context.Context, o MigrateOptions, binds []sandbox.Bind, stdin []byte, args ...string) ([]byte, int, error) {
	c := confine.Cmd{
		Argv:      append([]string{toolPath}, args...),
		Binds:     append([]sandbox.Bind{confine.At(o.Tool, toolPath, true)}, binds...),
		Env:       append([]string{"LC_ALL=C"}, s.toolEnv...),
		FSCaps:    true,
		Timeout:   o.timeout(),
		MaxOutput: 1 << 20,
	}
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	var gone func() bool
	if s.o.ToolLeaf != nil {
		leaf, done, err := s.o.ToolLeaf("homes-migration")
		if err != nil {
			return nil, -1, fmt.Errorf("the run's cgroup leaf: %w", err)
		}
		gone = done
		if leaf != nil {
			c.Cgroup = leaf
			defer leaf.Close()
		}
	}
	runTool := s.runTool
	if runTool == nil {
		runTool = confine.Run
	}
	res, err := runTool(ctx, c)
	if gone != nil && gone() {
		return res.Stdout, -1, fmt.Errorf("the run was stopped at its memory ceiling (%d MiB) — the home holds more than the tools keep track of within it", ToolMemMax>>20)
	}
	if err != nil {
		if code, ok := confine.ExitCode(err); ok {
			return res.Stdout, code, nil
		}
		return res.Stdout, -1, err
	}
	return res.Stdout, 0, nil
}

// failure is a tool's answer when it did not succeed.
func failure(out []byte, code int) error {
	var f hometree.Failure
	if json.Unmarshal(out, &f) == nil && (f.Error != "" || f.Refused != "") {
		if f.Refused != "" {
			return fmt.Errorf("%s: %s", f.Path, f.Refused)
		}
		return errors.New(f.Error)
	}
	return fmt.Errorf("exit %d: %s", code, strings.TrimSpace(string(out)))
}

// preflight is bx __homecheck over the home, bound read-only — and the
// check that the run walked the directory xbind looked at (fi).
func (s *Store) preflight(ctx context.Context, a Account, o MigrateOptions, src string, fi os.FileInfo) (hometree.Check, error) {
	out, code, err := s.run(ctx, o, []sandbox.Bind{confine.At(src, srcMount, true)}, nil, "__homecheck", srcMount)
	if err != nil {
		return hometree.Check{}, err
	}
	var chk hometree.Check
	if (code != hometree.ExitOK && code != hometree.ExitRefused) || json.Unmarshal(out, &chk) != nil {
		return hometree.Check{}, failure(out, code)
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); !ok || uint64(sys.Dev) != chk.RootDev || sys.Ino != chk.RootIno {
		return hometree.Check{}, errors.New(src + " was replaced while it was looked at")
	}
	return chk, nil
}

// treesum is bx __treesum of dir in a run with binds.
func (s *Store) treesum(ctx context.Context, o MigrateOptions, binds []sandbox.Bind, dir string) (hometree.Sum, error) {
	out, code, err := s.run(ctx, o, binds, nil, "__treesum", dir)
	if err != nil {
		return hometree.Sum{}, err
	}
	var sum hometree.Sum
	if code != hometree.ExitOK || json.Unmarshal(out, &sum) != nil || sum.Format != hometree.Format || len(sum.Digest) != 64 {
		return hometree.Sum{}, failure(out, code)
	}
	return sum, nil
}

// copyInto is bx __homecopy of the home into the volume's home directory:
// the result, or a refusal (path, why), or an error.
func (s *Store) copyInto(ctx context.Context, o MigrateOptions, l *Lease, src string, full bool) (r hometree.CopyResult, path, why string, err error) {
	vb, done, err := confine.MountedVolume(l, volMount, false)
	if err != nil {
		return r, "", "", err
	}
	defer done()
	spec, _ := json.Marshal(hometree.CopySpec{Src: srcMount, Dst: volMount, Name: volHome, Full: full})
	out, code, err := s.run(ctx, o, []sandbox.Bind{confine.At(src, srcMount, true), vb}, spec, "__homecopy")
	if err != nil {
		return r, "", "", err
	}
	switch code {
	case hometree.ExitOK:
		if err := json.Unmarshal(out, &r); err != nil {
			return r, "", "", fmt.Errorf("its answer: %w", err)
		}
		return r, "", "", nil
	case hometree.ExitRefused:
		var f hometree.Failure
		if json.Unmarshal(out, &f) == nil && f.Refused != "" {
			return r, f.Path, f.Refused, nil
		}
	}
	return r, "", "", failure(out, code)
}

// checkSpace is the space rule: after the copy the filesystem that holds
// homes/.enc keeps the larger of the margin's share of its size and its
// minimum free. What a partial volume already holds is counted as copied.
func (s *Store) checkSpace(ctx context.Context, a Account, o MigrateOptions, chk hometree.Check, partial bool) error {
	at := s.encRoot()
	if _, err := os.Lstat(at); err != nil {
		at = s.homesRoot()
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs(at, &fs); err != nil {
		return fmt.Errorf("the free space of %s could not be read: %v", at, err)
	}
	total := int64(fs.Blocks) * int64(fs.Bsize)
	avail := int64(fs.Bavail) * int64(fs.Bsize)
	pct, min := o.MarginPercent, o.MarginMin
	if pct <= 0 {
		pct = defaultMarginPercent
	}
	if min <= 0 {
		min = defaultMarginMin
	}
	margin := max(int64(math.Ceil(float64(total)*pct/100)), min)
	need := chk.Cipher
	if partial {
		if used, err := confine.DiskUsage(ctx, filepath.Join(s.dir(a), volumeDir)); err == nil {
			need = max(need-used, 0)
		}
	}
	if avail-need < margin {
		return fmt.Errorf("not enough free space: the copy needs about %s, %s is free on the filesystem of %s, and %s must stay free after it (the larger of %g %% of its %s and %s) — needs %s free, %s available",
			gib(need), gib(avail), at, gib(margin), pct, gib(total), gib(min), gib(need+margin), gib(avail))
	}
	return nil
}

// gib is a size in GiB, for a sentence.
func gib(n int64) string { return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30)) }

// createMigrating makes a's volume with the state "migrating" (makeVolume),
// under a's volume lock — for an account whose state is plain: the
// plaintext home stays the home in use until the flip.
func (s *Store) createMigrating(a Account, src string) error {
	// the id's lock first, then the volume's: the order of Create and of
	// the flip (a plaintext birth takes the id's too)
	unlockID := s.lock(idLock(a.ID))
	defer unlockID()
	unlock := s.lock(a.volume())
	defer unlock()
	if err := s.checkStuck(a); err != nil {
		return err
	}
	st, err := s.stateOf(a)
	switch {
	case err != nil:
		return err
	case st.State != StatePlain:
		return nil // (made meanwhile: the run goes on with it)
	}
	from, err := dirIDOf(src)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	now := s.clock().UnixMilli()
	return s.makeVolume(a, stateFile{State: StateMigrating, Account: a.ID, Instance: a.Instance, Since: now,
		Migration: &Migration{Source: filepath.ToSlash(filepath.Join("homes", a.ID)), Started: now, From: &from}})
}

// openMigration starts a's volume in a hold of its own — the volume and
// no overlay: nothing a session could be given — and answers a lease for
// its raw clone (confine.MountedVolume). Only while the state is
// "migrating"; a session's open (Acquire) never leases this hold.
func (s *Store) openMigration(a Account) (*Lease, error) {
	unlock := s.lock(a.volume())
	defer unlock()
	if err := s.checkStuck(a); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if err := s.refusalLocked(s.epoch); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	epoch, hd := s.epoch, s.holds[a.volume()]
	s.mu.Unlock()
	if hd != nil {
		return nil, errors.New("its volume is open already")
	}
	st, err := s.stateOf(a)
	if err != nil {
		return nil, err
	}
	if st.State != StateMigrating {
		return nil, fmt.Errorf("its state is %s, not migrating", st.State)
	}
	if err := s.join(epoch); err != nil {
		return nil, err
	}
	h, gone, err := s.startVolumeHold(a, nil)
	if err != nil {
		s.starting.Done()
		return nil, err
	}
	hd = &held{a: a, h: h, gone: gone, epoch: epoch, migration: true}
	s.mu.Lock()
	refused := s.refusalLocked(epoch)
	if refused == nil {
		s.holds[a.volume()] = hd
		hd.refs = 1
	}
	s.mu.Unlock()
	if refused != nil {
		_ = s.end(hd)
		s.starting.Done()
		return nil, refused
	}
	s.starting.Done()
	go s.watch(hd)
	return &Lease{s: s, hd: hd}, nil
}

// markFull writes into a migrating state that the next copy is a full one.
func (s *Store) markFull(a Account) error {
	unlock := s.lock(a.volume())
	defer unlock()
	st, err := readState(s.dir(a), a)
	if err != nil {
		return err
	}
	if st.State != StateMigrating || st.Migration == nil || st.Migration.Full {
		return nil
	}
	st.Migration.Full = true
	return writeState(s.dir(a), st)
}

// errFlipRefused: the flip found what it must not flip under.
var errFlipRefused = errors.New("not moved")

// flip makes the volume the home: one atomic write of its state —
// encrypted, the verified digest and when, the kept original and its
// identity — under the id's lock (no session starts on the plaintext home
// meanwhile, and no plaintext birth: plain.go, BirthPlain) and the
// volume's (no hold of it starts). Refused (errFlipRefused) while a
// session is open or opened since gen0, while a hold of the volume runs,
// when the state is no longer that migration, when homes/<id> is not the
// directory the copy was begun from — and when a last stat-only walk of
// the home (its manifest: every entry's ctime, mtime, size, inode) is not
// what the digest's walk saw: a change made after the digest, by anybody,
// is seen here (the review's F1). What is left unseen is a change made
// after that walk looked at the entry and before the write below.
func (s *Store) flip(ctx context.Context, a Account, o MigrateOptions, gen0 uint64, sum hometree.Sum, kept *Kept) (stateFile, error) {
	unlockID := s.lock(idLock(a.ID))
	defer unlockID()
	unlock := s.lock(a.volume())
	defer unlock()
	refuse := func(why string) (stateFile, error) {
		return stateFile{}, fmt.Errorf("%w: %s", errFlipRefused, why)
	}
	if err := s.checkStuck(a); err != nil {
		return refuse(err.Error())
	}
	s.mu.Lock()
	gen, uses, hd := s.plainGen[a.ID], s.plain[a.ID], s.holds[a.volume()]
	s.mu.Unlock()
	switch {
	case uses > 0:
		return refuse(fmt.Sprintf("%d session(s) opened on the home before it could be switched over: it is moved once none is", uses))
	case gen != gen0:
		return refuse("a session was opened on the home after its digest was taken (and may have changed it): it is moved once none is, and verified again")
	case hd != nil:
		return refuse("its volume is open (a hold of it runs)")
	}
	if o.Busy != nil {
		if n := o.Busy(); n > 0 {
			return refuse(fmt.Sprintf("%d session(s) are open on the home: it is moved once none is", n))
		}
	}
	st, err := readState(s.dir(a), a)
	if err != nil {
		return stateFile{}, err
	}
	if st.State != StateMigrating || st.Migration == nil {
		return refuse("its state changed meanwhile (it is " + string(st.State) + ")")
	}
	src := s.plainHome(a)
	if why := s.notTheSource(st, src); why != "" {
		return refuse(why)
	}
	id, err := dirIDOf(src)
	if err != nil {
		return refuse(src + ": " + err.Error())
	}
	// the last look: the home's manifest as it is now, against the one its
	// digest's walk took
	out, code, err := s.run(ctx, o, []sandbox.Bind{confine.At(src, srcMount, true)}, nil, "__treesum", "--stat", srcMount)
	var now hometree.Sum
	switch {
	case err != nil:
		return refuse("the home's last look could not be taken: " + err.Error())
	case code != hometree.ExitOK || json.Unmarshal(out, &now) != nil || now.Manifest == "":
		return refuse("the home's last look could not be taken: " + failure(out, code).Error())
	case now.RootDev != sum.RootDev || now.RootIno != sum.RootIno:
		return refuse(src + " was replaced after its digest was taken")
	case now.Manifest != sum.Manifest:
		// (a change with its mtime set back would be skipped by the next
		// copy: it writes every file)
		st.Migration.Full = true
		if err := writeState(s.dir(a), st); err != nil {
			slog.Warn("homestore: a migration's next copy could not be marked full", "account", a.ID, "err", err)
		}
		return refuse("the home changed after its digest was taken (an entry's ctime, mtime, size or inode moved): it is not switched over; a run again copies every file, and verifies again")
	}
	if err := s.hook("flip"); err != nil {
		return stateFile{}, err
	}
	stamp := s.clock().UnixMilli()
	kept.Since, kept.ID = stamp, &id
	st.State, st.Since = StateEncrypted, stamp
	st.Migration.Full = false
	st.Migration.Digest, st.Migration.Verified, st.Migration.Kept = sum.Digest, stamp, kept
	write := writeState
	if s.writeStateHook != nil {
		write = s.writeStateHook
	}
	if err := write(s.dir(a), st); err != nil {
		return stateFile{}, fmt.Errorf("the flip's write: %w", err)
	}
	// the home is encrypted from here: xbind's record follows (StateOf
	// repairs it if this is lost)
	_ = s.record(a, st)
	slog.Info("audit", "event", "home.migrate", "account", a.ID, "digest", sum.Digest, "kept", kept.Path, "bytes", kept.Bytes)
	return st, nil
}

// probeVolume learns whether the volume keeps what the home holds: each
// extended attribute — set with the LARGEST value the home has for it —
// and the home's earliest and latest modification times, each set on an
// entry of the same kind in a THROWAWAY volume (its own random password,
// under homes/.enc/.probe-…, removed again as the availability probe's
// is) and read back, by bx __homecopy's probe mode. A refusal is (path,
// why); nothing of the person's volume is made before this is passed.
// (Measured on this programme's rig: a volume keeps every mtime of a
// 64-bit count of nanoseconds — 1677-09-21 to 2262-04-11 — and wraps one
// past it; POSIX ACLs are refused; a file capability is taken and not
// read back.)
func (s *Store) probeVolume(ctx context.Context, o MigrateOptions, src string, chk hometree.Check) (path, why string, err error) {
	var times []hometree.TimeAt
	for _, t := range []*hometree.TimeAt{chk.MtimeMin, chk.MtimeMax} {
		if t != nil {
			times = append(times, *t)
		}
	}
	if len(chk.Xattrs) == 0 && len(times) == 0 {
		return "", "", nil
	}
	h, done, err := s.throwawayVolume()
	if err != nil {
		return "", "", err
	}
	defer done()
	vb, closeClone, err := confine.MountedVolume(rawOf{h}, volMount, false)
	if err != nil {
		return "", "", err
	}
	defer closeClone()
	spec, _ := json.Marshal(hometree.CopySpec{Src: srcMount, Dst: volMount, Name: probeEntry, Probe: chk.Xattrs, Times: times})
	out, code, err := s.run(ctx, o, []sandbox.Bind{confine.At(src, srcMount, true), vb}, spec, "__homecopy")
	if err != nil {
		return "", "", err
	}
	switch code {
	case hometree.ExitOK:
		return "", "", nil
	case hometree.ExitRefused:
		var f hometree.Failure
		if json.Unmarshal(out, &f) == nil && f.Refused != "" {
			return f.Path, f.Refused, nil
		}
	}
	return "", "", failure(out, code)
}

// rawOf hands a throwaway volume's raw clone to confine (the only taker).
type rawOf struct{ h hold }

func (r rawOf) RawVolume(tok confine.RawToken) (*os.File, error) {
	if !tok.Valid() {
		return nil, errors.New("a volume's raw clone is attached in a confined run and nowhere else")
	}
	return r.h.Raw()
}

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
	hd = &held{a: a, h: h, gone: gone, epoch: epoch, migration: true, refs: 1}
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
	vb, closeClone, err := confine.MountedVolume(rawOf{h}, volMount, true)
	var out []byte
	code := -1
	if err == nil {
		spec, _ := json.Marshal(hometree.CopySpec{Src: volMount, Dst: volMount, Name: volHome, Traces: true})
		out, code, err = s.run(ctx, o, []sandbox.Bind{vb}, spec, "__homecopy")
		closeClone()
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
