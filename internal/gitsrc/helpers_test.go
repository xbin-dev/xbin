package gitsrc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/test/gitenv"
)

func init() { gitenv.Isolate() }

// newRemote is a Remote over a fresh workspace, with no ~/.ssh of the
// developer's bound, and a server for it to dial.
func newRemote(t *testing.T, opt gittest.Options) (*Remote, *gittest.Server) {
	t.Helper()
	srv := gittest.NewServer(t, opt)
	if confine.Isolated() && !isolatedTest {
		t.Fatal("confinement is on in a direct-mode test")
	}
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.PrivateHosts = func() bool { return true } // the test's server is on this machine (net.go)
	return r, srv
}

// isolatedTest: the integration file turned confinement on.
var isolatedTest bool

// said is err as a failing test shows it: gitsrc's sentence, then what it
// wraps — a confined run's own error, which says where a run that ran out
// of time had got to (confine's trail).
func said(err error) string {
	var e *Error
	if errors.As(err, &e) && e.err != nil {
		return e.Msg + " [" + e.err.Error() + "]"
	}
	return fmt.Sprint(err)
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

// inStage runs the host's git on a stage, for a test to look at what is
// there: never a lazy fetch.
func inStage(t *testing.T, st Stage, stdin []byte, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(gittest.Env(), "GIT_DIR="+st.Dir, "GIT_NO_LAZY_FETCH=1")
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		return strings.TrimSpace(out.String() + errb.String()), err
	}
	return strings.TrimSpace(out.String()), nil
}

// has reports whether the stage holds an object.
func has(t *testing.T, st Stage, id string) bool {
	t.Helper()
	_, err := inStage(t, st, nil, "cat-file", "-e", id)
	return err == nil
}

// stage is a tile's stage in r's workspace.
func stage(t *testing.T, r *Remote, key string) Stage {
	t.Helper()
	st, err := r.NewStage(key)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// tileRepo is the repository most tests fetch from: a tile in a folder
// beside another folder, three commits on main, tags.
type tileRepo struct {
	*gittest.Repo
	c1, c2, c3 string
}

func newTileRepo(t *testing.T, srv *gittest.Server, name string) tileRepo {
	t.Helper()
	r := srv.Repo(t, name)
	tr := tileRepo{Repo: r}
	tr.c1 = r.Commit(t, map[string]string{
		"README.md":              "the repository\n",
		"tiles/cal/xbin.json":    `{"title": "Calendar"}` + "\n",
		"tiles/cal/index.html":   "<h1>one</h1>\n",
		"tiles/cal/lib/x.js":     "export const x = 1\n",
		"tiles/other/index.html": "other\n",
		"big/blob.bin":           strings.Repeat("0123456789abcdef", 4096),
	}, gittest.Msg("first\n\nbody"))
	r.AnnotatedTag(t, "v1.0.0", tr.c1, "one")
	tr.c2 = r.Commit(t, map[string]string{"tiles/cal/index.html": "<h1>two</h1>\n"}, gittest.Msg("second"))
	r.Tag(t, "v1.1.0", tr.c2)
	tr.c3 = r.Commit(t, map[string]string{"tiles/cal/index.html": "<h1>three</h1>\n", "big/blob.bin": "changed\n"}, gittest.Msg("third"))
	return tr
}

func src(url, folder string, f Follow) Source {
	spec := url
	if folder != "" {
		spec += "//" + folder
	}
	return Source{Spec: spec, URL: url, Folder: folder, Follow: f}
}

func branch(name string) Follow { return Follow{Kind: FollowBranch, Name: name} }
