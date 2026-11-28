//go:build linux && integration

// Run with: go test -tags=integration -run 'SwappedForALink' ./internal/broker/
// Needs user namespaces and an unpacked rootfs with git (XBIN_TEST_ROOTFS, or
// the repo's .rootfs from `make rootfs`); skips otherwise.
package broker

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/users"
)

// gitSwap is a broker under confinement over apps/calendar and apps/email
// (testBroker): email is a repository whose history and work tree hold what
// a reader of calendar must not see; calendar holds a directory a/email
// with a repository of its own, and a link l to apps/. Whoever writes
// calendar exchanges a and l: the component path apps/calendar/a/email then
// names apps/email.
type gitSwap struct {
	b            *Broker
	root         string
	a, l         string
	emailConfig  string
	reader       auth.Principal
	emailSecrets []string
}

func newGitSwap(t *testing.T) *gitSwap {
	t.Helper()
	rootfs := os.Getenv("XBIN_TEST_ROOTFS")
	if rootfs == "" {
		rootfs, _ = filepath.Abs("../../.rootfs")
	}
	if _, err := os.Stat(filepath.Join(rootfs, "usr", "bin", "git")); err != nil || !sandbox.Available() {
		t.Skip("no rootfs with git, or no user namespaces")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no host git for the fixtures")
	}
	b := testBroker(t) // apps/calendar, apps/email
	g := &gitSwap{b: b, root: b.Reg.Root, emailSecrets: []string{"PRIVATE-HISTORY", "PRIVATE-DIFF", "PRIVATE-AUTHOR"}}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=PRIVATE-AUTHOR@x", "-c", "user.name=PRIVATE-AUTHOR"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v %s", args, dir, err, out)
		}
	}
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	email := filepath.Join(g.root, "apps", "email")
	write(filepath.Join(email, "secret.txt"), "committed\n")
	git(email, "init", "-q", "-b", "main")
	git(email, "add", "-A")
	git(email, "commit", "-q", "-m", "PRIVATE-HISTORY of the email tile")
	write(filepath.Join(email, "secret.txt"), "PRIVATE-DIFF\n") // an uncommitted change
	g.emailConfig = filepath.Join(email, ".git", "config")
	g.a, g.l = filepath.Join(g.root, "apps", "calendar", "a"), filepath.Join(g.root, "apps", "calendar", "l")
	own := filepath.Join(g.a, "email")
	write(filepath.Join(own, "own.txt"), "own\n")
	git(own, "init", "-q", "-b", "main")
	git(own, "add", "-A")
	exec.Command("git", "-C", own, "-c", "user.email=me@x", "-c", "user.name=me", "commit", "-q", "-m", "OWN-HISTORY").Run()
	if err := os.Symlink(filepath.Join(g.root, "apps"), g.l); err != nil {
		t.Fatal(err)
	}
	// may read apps/calendar's code, not apps/email's
	g.reader = auth.Principal{UserID: "rita", Via: "session", User: &users.User{ID: "rita", Role: users.RoleUser,
		Tiles: map[string]string{"apps/calendar": users.LevelRead}}}
	confine.Configure(rootfs)
	t.Cleanup(func() { confine.Configure("") })
	return g
}

func (g *gitSwap) leaks(t *testing.T, what, out string) {
	t.Helper()
	for _, s := range g.emailSecrets {
		if strings.Contains(out, s) {
			t.Errorf("%s answered with apps/email's %s: %s", what, s, firstLine(out))
		}
	}
}

// covers D257 (M3, L3) — the code panel's git and the template merge
// driver's setup run in the directory their component path names, bound
// from the workspace root without following a link. With a directory on
// that path replaced by a link (no race: the path through the link, as a
// swap after the endpoint's own check leaves it), every confined git is
// refused, naming the path: no history, diff, remote or activity of the
// repository the link leads to comes back, and nothing is written into it.
func TestGitRunsSwappedForALink(t *testing.T) {
	g := newGitSwap(t)
	through := filepath.Join(g.l, "email") // apps/calendar/l/email → apps/email
	want := "bind sub " + g.l + ": a symlink is in the way"
	before, _ := os.ReadFile(g.emailConfig)
	for name, run := range map[string]func() (string, error){
		"log":  func() (string, error) { return tileGit(g.root, through, nil, "log", "--format=%an %s") },
		"diff": func() (string, error) { return tileGit(g.root, through, nil, "diff", "HEAD") },
		"config": func() (string, error) {
			return tileGit(g.root, through, nil, "config", "--local", "xbin.planted", "yes")
		},
		"fetch into it": func() (string, error) {
			return tileGit(g.root, through, []sandbox.Bind{confine.ROIn(g.root, filepath.Join(g.a, "email"))}, "fetch", "-q", filepath.Join(g.a, "email"), "main")
		},
		"remote":   func() (string, error) { return componentRemote(g.root, through), nil },
		"activity": func() (string, error) { return firstAuthor(gitActivitySeries(g.root, through, "HEAD", 10)), nil },
		"init": func() (string, error) {
			return "", gitInitComponent(g.root, filepath.Join(g.l, "calendar", "never-made"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := run()
			g.leaks(t, name, out)
			if err != nil {
				g.leaks(t, name+"'s error", err.Error())
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refused, but not with %q: %v", want, err)
				}
			} else if name == "log" || name == "diff" || name == "config" || name == "fetch into it" {
				t.Errorf("not refused: %q", out)
			}
		})
	}
	// The merge driver's setup (L3). Both repositories are a template's
	// instances that want the driver. Through the link, xbind's look at the
	// repository finds none (its directory is reached without a link) and
	// nothing runs …
	for _, repo := range []string{filepath.Join(g.root, "apps", "email"), filepath.Join(g.a, "email")} {
		if out, err := exec.Command("git", "-C", repo, "config", "remote.template.url", templateRemoteURL("agent")).CombinedOutput(); err != nil {
			t.Fatalf("git config in %s: %v %s", repo, err, out)
		}
	}
	before, _ = os.ReadFile(g.emailConfig)
	if cfg := readRepoFile(g.root, "apps/calendar/l/email", ".git/config"); cfg != nil {
		t.Errorf("the repository's config was read through the link:\n%s", cfg)
	}
	if err := g.b.ensureTemplateMergeDriver(through, "apps/calendar/l/email"); err != nil {
		t.Errorf("the merge driver's setup through the link: %v, want nothing done", err)
	}
	// … and with the link put there after the look — a and l change places
	// between the look and the run — the run is refused, naming the path
	mergeDriverHook = func() {
		if err := unix.Renameat2(unix.AT_FDCWD, g.a, unix.AT_FDCWD, g.l, unix.RENAME_EXCHANGE); err != nil {
			t.Error(err)
		}
	}
	err := g.b.ensureTemplateMergeDriver(filepath.Join(g.a, "email"), "apps/calendar/a/email")
	mergeDriverHook = nil
	if wantA := "bind sub " + g.a + ": a symlink is in the way"; err == nil || !strings.Contains(err.Error(), wantA) {
		t.Errorf("the merge driver's run after the swap: %v, want %q", err, wantA)
	}
	if after, _ := os.ReadFile(g.emailConfig); string(after) != string(before) {
		t.Errorf("apps/email's .git/config was written through the link:\n%s", after)
	}
	if err := unix.Renameat2(unix.AT_FDCWD, g.a, unix.AT_FDCWD, g.l, unix.RENAME_EXCHANGE); err != nil { // back
		t.Fatal(err)
	}
	// on an instance itself it works as before
	if err := g.b.ensureTemplateMergeDriver(filepath.Join(g.a, "email"), "apps/calendar/a/email"); err != nil {
		t.Errorf("the merge driver's setup on the instance: %v", err)
	}
	if cfg := readRepoFile(g.root, "apps/calendar/a/email", ".git/config"); !strings.Contains(string(cfg), "xbin-manifest") {
		t.Errorf("the instance's driver was not named:\n%s", cfg)
	}
	if _, err := os.Lstat(filepath.Join(g.root, "apps", "calendar", "never-made")); err == nil {
		t.Error("a repository was made through the link")
	}
	// and with no link, each still works
	if out, err := tileGit(g.root, filepath.Join(g.a, "email"), nil, "log", "--format=%s"); err != nil || !strings.Contains(out, "OWN-HISTORY") {
		t.Errorf("the directory's own history: %q %v", out, err)
	}
}

func firstAuthor(series []map[string]any) string {
	var b strings.Builder
	for _, s := range series {
		if a, ok := s["a"].(string); ok {
			b.WriteString(a + " ")
		}
	}
	return b.String()
}

// The race the endpoints had, as a second line (M3): GET /git/log, /git/diff
// and /git/activity check ?component= is reached without a link, then run
// git there. While apps/calendar/a is exchanged with a link to apps/ as fast
// as the kernel allows, a reader of apps/calendar asks for apps/calendar/a/
// email again and again: every answer is the directory's own, a 404, or an
// empty one with the refusal — never apps/email's history, author or
// uncommitted change. No request can win: the confined git's directory is
// opened from the workspace root one component at a time, no link followed.
func TestGitEndpointsSwapRace(t *testing.T) {
	g := newGitSwap(t)
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, g.a, unix.AT_FDCWD, g.l, unix.RENAME_EXCHANGE)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	seen := map[string]int{}
	for i := 0; i < 60; i++ {
		for _, ep := range []struct {
			name string
			h    func(*httptest.ResponseRecorder)
		}{
			{"log", func(w *httptest.ResponseRecorder) {
				r := httptest.NewRequest("GET", "/git/log?component=apps/calendar/a/email", nil)
				g.b.apiGitLog(w, r.WithContext(auth.WithPrincipal(r.Context(), g.reader)))
			}},
			{"diff", func(w *httptest.ResponseRecorder) {
				r := httptest.NewRequest("GET", "/git/diff?component=apps/calendar/a/email", nil)
				g.b.apiGitDiff(w, r.WithContext(auth.WithPrincipal(r.Context(), g.reader)))
			}},
			{"activity", func(w *httptest.ResponseRecorder) {
				r := httptest.NewRequest("GET", "/git/activity?component=apps/calendar/a/email", nil)
				g.b.apiGitActivity(w, r.WithContext(auth.WithPrincipal(r.Context(), g.reader)))
			}},
		} {
			w := httptest.NewRecorder()
			ep.h(w)
			body := w.Body.String()
			for _, s := range g.emailSecrets {
				if strings.Contains(body, s) {
					t.Fatalf("request %d: /git/%s answered a reader of apps/calendar with apps/email's %s", i, ep.name, s)
				}
			}
			switch {
			case w.Code == 404:
				seen["404: a link at the check"]++
			case strings.Contains(body, "a symlink is in the way"):
				seen["refused by the sandbox"]++
			case strings.Contains(body, "OWN-HISTORY") || strings.Contains(body, `"repo":true`) || strings.Contains(body, `"repo":false`):
				seen["answered"]++
			default:
				seen["other "+firstLine(body)]++
			}
		}
	}
	t.Logf("180 requests under the swap: %v", seen)
}
