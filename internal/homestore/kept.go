package homestore

// kept.go — the unencrypted homes kept on this host (D262): a person's
// previous home, which their encrypted one replaced, stays exactly where
// it was — never bound again (but while the operator's switch is off),
// never written, moved or removed by xbind. Admins are shown each one,
// read from the disk every time: when the directory is gone, so is its
// row.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// What a kept home is (KeptHome.What).
const (
	// KeptPrevious: the person's previous home, which their encrypted
	// home replaced.
	KeptPrevious = "previous"
	// KeptEarlierAccount: the previous home of an earlier account with the
	// id, deleted since: nobody's now.
	KeptEarlierAccount = "earlier-account"
	// KeptUnrecognised: an unencrypted homes/<id> beside a person's
	// encrypted home that is not the one it replaced — made since (an
	// older xbind after a downgrade, by hand) or restored from a backup
	// (a new identity). Never used.
	KeptUnrecognised = "unrecognised"
)

// KeptHome is an unencrypted home kept on this host that no session uses.
type KeptHome struct {
	User string `json:"user"`
	Path string `json:"path"` // absolute
	What string `json:"what"`
	// Since: when an encrypted home replaced it (Unix milliseconds; 0:
	// not known)
	Since int64 `json:"since,omitempty"`
	// Bytes: its size on disk as last measured (-1: not measured yet), at
	// MeasuredAt
	Bytes      int64 `json:"bytes"`
	MeasuredAt int64 `json:"measuredAt,omitempty"`
}

// KeptHomes lists the unencrypted homes kept on this host, from the disk:
// each homes/<id> that is the previous home of an encrypted one (the
// person's, or an earlier account's of the id), or an unrecognised one
// beside an encrypted home. The person's home in use — plaintext, or
// their previous one while the operator's switch is off — is not one.
// Sizes are the last measure's; a measure is started when they are older
// than keptMeasureEvery.
func (p *Policy) KeptHomes() []KeptHome {
	s := p.Store
	ents, err := os.ReadDir(s.homesRoot())
	if err != nil {
		return nil
	}
	var out []KeptHome
	for _, e := range ents {
		id := e.Name()
		if id == "owner" || !accountRe.MatchString(id) {
			continue
		}
		k := KeptHome{User: id, Path: filepath.Join(s.homesRoot(), id), Bytes: -1}
		uid, exists := "", false
		if p.UID != nil {
			uid, exists = p.UID(id)
		}
		if !e.IsDir() {
			// a link (an operator's home on another disk) or another kind of
			// file: the person's home in use while they have no volume; beside
			// an encrypted home, an unencrypted one that is not its previous
			// home (never measured: du is not led through a link)
			if !exists || !instanceRe.MatchString(uid) {
				continue
			}
			a := Account{ID: id, Instance: uid}
			if st, err := s.stateOf(a); err != nil || st.State != StateEncrypted {
				continue
			}
			k.What = KeptUnrecognised
		} else if _, prev := s.keptByPrev(id, uid); prev != nil {
			k.What, k.Since = KeptEarlierAccount, prev.Since
		} else {
			if !exists || !instanceRe.MatchString(uid) {
				continue // the account's own plaintext home (or no account's: not this list's)
			}
			a := Account{ID: id, Instance: uid}
			st, err := s.stateOf(a)
			switch {
			case err != nil, st.State != StateEncrypted, p.reverted(a, st):
				continue // the home in use (or one that cannot be judged: Problems, the refusal)
			case s.isPrevious(a, st):
				k.What, k.Since = KeptPrevious, st.Previous.Since
			default:
				k.What = KeptUnrecognised
			}
		}
		out = append(out, k)
	}
	s.keptSizes(out)
	return out
}

// keptMeasureEvery is how old a kept home's size may be before a measure
// is started again.
const keptMeasureEvery = time.Hour

// keptSize is a kept home's size as last measured.
type keptSize struct {
	bytes int64
	at    time.Time
}

// keptMeasures are the kept homes' last sizes, by path, and whether a
// measure runs now.
type keptMeasures struct {
	mu      sync.Mutex
	sizes   map[string]keptSize
	running bool
}

// keptSizes fills in ks's sizes as last measured, and starts one measure
// of them all — in the background, at most one at a time — when any is
// older than keptMeasureEvery.
func (s *Store) keptSizes(ks []KeptHome) {
	m := &s.kept
	m.mu.Lock()
	defer m.mu.Unlock()
	stale := false
	var paths []string // (directories only: du is never led through a link)
	for i := range ks {
		if sz, ok := m.sizes[ks[i].Path]; ok {
			ks[i].Bytes, ks[i].MeasuredAt = sz.bytes, sz.at.UnixMilli()
		}
		if fi, err := os.Lstat(ks[i].Path); err != nil || !fi.IsDir() {
			continue
		}
		paths = append(paths, ks[i].Path)
		if sz, ok := m.sizes[ks[i].Path]; !ok || s.clock().Sub(sz.at) > keptMeasureEvery {
			stale = true
		}
	}
	if !stale || m.running || len(paths) == 0 {
		return
	}
	m.running = true
	go func() {
		got, err := s.measureKept(context.Background(), paths)
		if err != nil {
			slog.Warn("homestore: the kept homes could not be measured", "err", err)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.running = false
		if m.sizes == nil {
			m.sizes = map[string]keptSize{}
		}
		now := s.clock()
		for p, n := range got {
			m.sizes[p] = keptSize{bytes: n, at: now}
		}
	}()
}

// measureKept measures the directories at paths (under homes/) by one
// confined run of du over read-only binds of each — never xbind walking
// what a sandbox wrote (D78).
func (s *Store) measureKept(ctx context.Context, paths []string) (map[string]int64, error) {
	args := []string{"du", "-skx", "--"}
	var binds []sandbox.Bind
	for i, p := range paths {
		dst := "/mnt/kept/" + strconv.Itoa(i)
		binds = append(binds, confine.AtIn(s.homesRoot(), p, dst, true))
		args = append(args, dst)
	}
	res, runErr := s.runConfined(ctx, confine.Cmd{Argv: args, Binds: binds, Env: []string{"LC_ALL=C"}, FSCaps: true, Timeout: 10 * time.Minute, MaxOutput: 1 << 20})
	got := map[string]int64{}
	sc := bufio.NewScanner(bytes.NewReader(res.Stdout))
	for sc.Scan() {
		kib, path, ok := strings.Cut(sc.Text(), "\t")
		i, err := strconv.Atoi(strings.TrimPrefix(path, "/mnt/kept/"))
		n, err2 := strconv.ParseInt(kib, 10, 64)
		if !ok || err != nil || err2 != nil || i < 0 || i >= len(paths) || n < 0 || !strings.HasPrefix(path, "/mnt/kept/") {
			continue
		}
		got[paths[i]] = n << 10
	}
	if len(got) == 0 && runErr != nil {
		return got, fmt.Errorf("du: %w", runErr)
	}
	return got, nil
}
