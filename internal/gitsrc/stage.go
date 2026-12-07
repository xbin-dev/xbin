package gitsrc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// A stage is a bare repository under Root/.xbin/imports: <TileKey>.git for
// an imported tile (kept between updates, so each fetch is incremental),
// tmp-<time>-<random>.git for one look at a source. Its config is xbind's
// (stageConfig), written again before every operation; nothing the
// fetched repository holds ever becomes configuration.
const (
	lockName = "xbin-stage.flock" // the stage's lock (flock), never a name git writes
	busyName = "xbin-stage.busy"  // present while an operation runs: one that died leaves it
)

// stageConfig is a stage's whole config: a partial clone of "origin" (whose
// address each fetch gives with -c, so the file never changes), no hooks,
// no reflogs, no automatic gc.
const stageConfig = `[core]
	repositoryformatversion = 1
	filemode = true
	bare = true
	logAllRefUpdates = false
	excludesFile = /dev/null
	attributesFile = /dev/null
[extensions]
	partialClone = origin
[remote "origin"]
	promisor = true
[gc]
	auto = 0
`

// NewStage is the stage of the imported tile whose key is tileKey
// (util.TileKey): Root/.xbin/imports/<tileKey>.git, made on its first use.
func (r *Remote) NewStage(tileKey string) (Stage, error) {
	if !stageName(tileKey) || strings.HasPrefix(tileKey, "tmp-") {
		return Stage{}, fmt.Errorf("gitsrc: %q is not a tile key", tileKey)
	}
	return Stage{Dir: filepath.Join(r.importsDir(), tileKey+".git")}, nil
}

// TempStage is a stage of its own for one look at a source (Resolve, a
// dry run): the caller removes it with RemoveStage. SweepTemp removes those
// a crash left.
func (r *Remote) TempStage() (Stage, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Stage{}, err
	}
	name := "tmp-" + strconv.FormatInt(time.Now().Unix(), 10) + "-" + hex.EncodeToString(b[:])
	return Stage{Dir: filepath.Join(r.importsDir(), name+".git")}, nil
}

// RemoveStage removes a stage once the operation that holds it is done.
// A stage that isn't there is no error.
func (r *Remote) RemoveStage(ctx context.Context, st Stage) error {
	if err := r.checkStage(st); err != nil {
		return err
	}
	if _, err := os.Lstat(st.Dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	release, err := r.lock(ctx, st)
	if err != nil {
		return err
	}
	// moved aside under the lock, so a waiter that then takes it finds its
	// lock file gone from the stage's path and starts again on a new stage
	var b [6]byte
	_, _ = rand.Read(b[:])
	gone := filepath.Join(r.importsDir(), ".removing-"+hex.EncodeToString(b[:]))
	err = os.Rename(st.Dir, gone)
	release()
	if err != nil {
		return fmt.Errorf("gitsrc: removing the stage: %w", err)
	}
	return os.RemoveAll(gone)
}

// SweepTemp removes temporary stages older than age — every one for an age
// of zero, as at a start, when no look at a source can be under way — and
// what a removal a crash cut short left: one listing of .xbin/imports,
// xbind's own directory (never a walk of the workspace).
func (r *Remote) SweepTemp(ctx context.Context, age time.Duration) error {
	ents, err := os.ReadDir(r.importsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range ents {
		name := e.Name()
		switch {
		case strings.HasPrefix(name, ".removing-"):
			errs = append(errs, os.RemoveAll(filepath.Join(r.importsDir(), name)))
		case strings.HasPrefix(name, "tmp-") && strings.HasSuffix(name, ".git"):
			f := strings.SplitN(strings.TrimPrefix(name, "tmp-"), "-", 2)
			sec, err := strconv.ParseInt(f[0], 10, 64)
			if err != nil || age <= 0 || time.Since(time.Unix(sec, 0)) > age {
				errs = append(errs, r.RemoveStage(ctx, Stage{Dir: filepath.Join(r.importsDir(), name)}))
			}
		}
	}
	return errors.Join(errs...)
}

// stageName: a stage's name without ".git" — a tile key, or tmp-….
func stageName(s string) bool {
	if s == "" || len(s) > 80 || s[0] == '.' || s[0] == '-' {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// checkStage refuses a stage that isn't one of this workspace's: a
// directory <name>.git right in .xbin/imports. A caller's mistake must not
// make git run in another directory.
func (r *Remote) checkStage(st Stage) error {
	if filepath.Dir(st.Dir) != r.importsDir() || !strings.HasSuffix(st.Dir, ".git") ||
		!stageName(strings.TrimSuffix(filepath.Base(st.Dir), ".git")) {
		return fmt.Errorf("gitsrc: %q is not a stage of this workspace (%s)", st.Dir, r.importsDir())
	}
	return nil
}

// lock takes the stage's lock — one operation per stage at a time, across
// goroutines and processes. It is a flock on a file in the stage, so a
// holder that dies (xbind killed mid-fetch) holds it no more; the busy
// mark it left says so, and the git lock files it may have left (a ref's,
// shallow's, config's) are removed before anything runs.
func (r *Remote) lock(ctx context.Context, st Stage) (release func(), err error) {
	if err := r.checkStage(st); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(st.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("gitsrc: %w", err)
	}
	path := filepath.Join(st.Dir, lockName)
	wait := 5 * time.Millisecond
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o644)
		if errors.Is(err, fs.ErrNotExist) { // removed under us: start again
			if err := os.MkdirAll(st.Dir, 0o755); err != nil {
				return nil, fmt.Errorf("gitsrc: %w", err)
			}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("gitsrc: the stage's lock: %w", err)
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			// the file locked must still be the stage's: RemoveStage moves a
			// stage aside under its lock
			held, e1 := f.Stat()
			now, e2 := os.Lstat(path)
			if e1 == nil && e2 == nil && os.SameFile(held, now) {
				return r.held(st, f)
			}
			_ = f.Close()
			continue
		}
		_ = f.Close()
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return nil, fmt.Errorf("gitsrc: the stage's lock: %w", err)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, fmt.Errorf("gitsrc: waiting for the stage another operation holds: %w", ctx.Err())
		case <-t.C:
		}
		wait = min(2*wait, 200*time.Millisecond)
	}
}

// held finishes taking the lock f holds: the mark, a dead holder's
// leftovers, the config.
func (r *Remote) held(st Stage, f *os.File) (func(), error) {
	release := func() {
		_ = os.Remove(filepath.Join(st.Dir, busyName))
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
	busy := filepath.Join(st.Dir, busyName)
	if _, err := os.Lstat(busy); err == nil {
		clearLeftovers(st.Dir) // a holder that died: its lock files, and what it was receiving
	}
	if err := os.WriteFile(busy, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		release()
		return nil, fmt.Errorf("gitsrc: %w", err)
	}
	return release, nil
}

// clearGitLocks removes the lock files a git killed mid-run left in a
// stage: its own top-level ones (config, HEAD, shallow, packed-refs) and
// any under refs/ — a handful of refs xbind made, in xbind's own
// directory.
func clearGitLocks(dir string) {
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".lock") && e.Type().IsRegular() {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	_ = filepath.WalkDir(filepath.Join(dir, "refs"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.HasSuffix(p, ".lock") {
			_ = os.Remove(p)
		}
		return nil
	})
}

// open takes the stage's lock and makes sure it is a stage: a bare
// repository, its config xbind's, nothing in it that runs or redirects
// (hooks, alternates) — and not larger than a cache of one tile's versions
// may be: one that is, is emptied first (budget.go). The operation's budget
// starts here and ends with release.
func (r *Remote) open(ctx context.Context, st Stage) (release func(), err error) {
	unlock, err := r.lock(ctx, st)
	if err != nil {
		return nil, err
	}
	release = func() { r.end(st); unlock() }
	if packBytes(st.Dir) > r.maxBytes() {
		if err := emptyStage(st.Dir); err != nil {
			release()
			return nil, fmt.Errorf("gitsrc: emptying a stage that outgrew what a tile may be: %w", err)
		}
	}
	defer func() {
		if err == nil {
			r.begin(st)
		}
	}()
	if _, err := os.Lstat(filepath.Join(st.Dir, "HEAD")); err != nil {
		if _, err := r.git(ctx, run{stage: st.Dir, timeout: time.Minute}, "init", "-q", "--bare", "--template=", st.Dir); err != nil {
			release()
			return nil, fmt.Errorf("gitsrc: making the stage: %w", err)
		}
	}
	if err := pinStage(st.Dir); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// emptyStage removes everything a stage holds but its lock and its busy
// mark, which the operation emptying it holds: the stage is made again by
// open.
func emptyStage(dir string) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.Name() == lockName || e.Name() == busyName {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// discard removes the stage an operation holds, for one that failed: what a
// failed fetch left is nothing anyone asked for (budget.go). The stage is
// moved aside under the operation's own lock — a waiter then finds the lock
// file gone from the stage's path and starts on a new stage — and removed.
// The operation's release, which follows, finds nothing at the path.
func (r *Remote) discard(st Stage) {
	if r.checkStage(st) != nil {
		return
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	gone := filepath.Join(r.importsDir(), ".removing-"+hex.EncodeToString(b[:]))
	if err := os.Rename(st.Dir, gone); err != nil {
		_ = emptyStage(st.Dir) // can't be moved: at least nothing stays in it
		return
	}
	_ = os.RemoveAll(gone)
}

// pinStage writes the stage's config from stageConfig when it differs (a
// partial fetch adds its filter to it) and removes what a stage must never
// have: hooks, an exclude file, alternates.
func pinStage(dir string) error {
	p := filepath.Join(dir, "config")
	if b, err := os.ReadFile(p); err != nil || string(b) != stageConfig {
		if err := fsutil.WriteFileAtomic(p, []byte(stageConfig), 0o644); err != nil {
			return fmt.Errorf("gitsrc: the stage's config: %w", err)
		}
	}
	for _, rel := range []string{"hooks", "info/exclude", "objects/info/alternates", "objects/info/http-alternates", "description"} {
		q := filepath.Join(dir, filepath.FromSlash(rel))
		if _, err := os.Lstat(q); err == nil {
			if err := os.RemoveAll(q); err != nil {
				return fmt.Errorf("gitsrc: %w", err)
			}
		}
	}
	return nil
}
