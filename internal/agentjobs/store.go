package agentjobs

// store.go — the jobs on disk: data/agent-jobs/<id>.json, one small file a
// job (its last runs inside), written beside itself and renamed in, under
// data/ where no sandbox reaches. They are read once, when the service is
// made — one listing of that one directory, never a walk of anything — and
// kept in memory after; every change writes its job's file before it is
// told to anyone.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// maxFile bounds what is read of one job's file.
const maxFile = 1 << 20

var idRE = regexp.MustCompile(`^[a-f0-9]{8,32}$`)

// store is the directory.
type store struct{ dir string }

func (st store) path(id string) string { return filepath.Join(st.dir, id+".json") }

// load reads every job; a file that can't be read is left where it is and
// said in xbind's log (a newer xbind's, a hand's) — it is not this
// xbind's to remove.
func (st store) load(log *slog.Logger) (map[string]*Job, error) {
	out := map[string]*Job{}
	ents, err := os.ReadDir(st.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agent jobs: %w", err)
	}
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !idRE.MatchString(id) || !e.Type().IsRegular() {
			continue
		}
		j, err := st.read(id)
		if err != nil {
			log.Warn("agent jobs: a job's file can't be read; it is left alone", "file", filepath.Join("data", "agent-jobs", e.Name()), "err", err)
			continue
		}
		out[id] = j
	}
	return out, nil
}

func (st store) read(id string) (*Job, error) {
	f, err := os.Open(st.path(id))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var j Job
	dec := json.NewDecoder(&limited{f, maxFile})
	if err := dec.Decode(&j); err != nil {
		return nil, err
	}
	if j.ID != id || j.Tile == "" || j.Owner == "" {
		return nil, errors.New("not a job of this file's id")
	}
	if j.Runs == nil {
		j.Runs = []Run{}
	}
	return &j, nil
}

// write saves j.
func (st store) write(j *Job) error {
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(st.path(j.ID), b, 0o600)
}

// remove deletes j's file.
func (st store) remove(id string) error {
	err := os.Remove(st.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// limited reads at most n bytes, then fails.
type limited struct {
	f interface{ Read([]byte) (int, error) }
	n int64
}

func (l *limited) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errors.New("the file is too large")
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.f.Read(p)
	l.n -= int64(n)
	return n, err
}
