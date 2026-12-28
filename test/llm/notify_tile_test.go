//go:build linux && integration

package llm

// notify_tile_test.go — runs a tile's backend, one file of Go against this
// tree's SDK, and sees whom it tells what: xbind's side of its two sockets is
// this file's (notifyInbox, by docs/protocol/notifications.md), its clock is
// moved a day at a time (a standard library whose time.Now is shifted: go
// build -overlay), and it is stopped and started between days, as xbind stops
// an idle one. A model's code runs in bubblewrap: its data, its sockets, no
// network, nothing else of this machine.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// notifyDay0 is the tile's first morning.
var notifyDay0 = time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)

// notifyDate is a day of the tile's, as the requests write one.
func notifyDate(day int) string { return notifyDay0.AddDate(0, 0, day).Format("2006-01-02") }

const notifyShift = `package time

import "syscall"

// tileShift moves the wall clock: seconds, from TILE_SHIFT.
var tileShift = func() (s int64) {
	v, _ := syscall.Getenv("TILE_SHIFT")
	for _, c := range []byte(v) {
		s = s*10 + int64(c-'0')
	}
	return s
}()
`

// notifyOverlay writes the shifted clock's go build -overlay into dir.
func notifyOverlay(t *testing.T, dir string) string {
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(strings.TrimSpace(string(root)), "src/time")
	b, err := os.ReadFile(filepath.Join(src, "time.go"))
	if err != nil {
		t.Fatal(err)
	}
	now := regexp.MustCompile(`(?m)^func Now\(\) Time \{\n\tsec, nsec, mono := \w+\(\)\n`)
	at := now.FindIndex(b)
	if at == nil {
		t.Fatalf("time.Now of %s isn't as it was: notifyOverlay has to learn it", runtime.Version())
	}
	b = slices.Concat(b[:at[1]], []byte("\tsec += tileShift\n"), b[at[1]:])
	replace := map[string]string{}
	for name, text := range map[string][]byte{"time.go": b, "tileshift.go": []byte(notifyShift)} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, text, 0o644); err != nil {
			t.Fatal(err)
		}
		replace[filepath.Join(src, name)] = p
	}
	j, _ := json.Marshal(map[string]any{"Replace": replace})
	p := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(p, j, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// notifyBuild compiles code as the backend of a tile into dir; what go build
// says when it doesn't.
func notifyBuild(t *testing.T, dir, code string) (bin, words string) {
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	sdk, _ := filepath.Abs("../../sdk")
	for name, text := range map[string]string{"main.go": code,
		"go.mod": "module tile\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n\nreplace github.com/xbin-dev/xbin/sdk => " + sdk + "\n"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin = filepath.Join(dir, "backend")
	c := exec.Command("go", "build", "-overlay", notifyOverlay(t, dir), "-o", bin, ".")
	c.Dir, c.Env = src, append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOTOOLCHAIN=local")
	b, err := c.CombinedOutput()
	if err != nil {
		return "", clip(strings.TrimSpace(string(b)), 3000)
	}
	return bin, ""
}

// notifyTile is one backend with its data and its xbind.
type notifyTile struct {
	t      *testing.T
	name   string // apps/…
	dir    string
	bin    string
	own    bool // code of this repository: runs as it is
	inbox  *notifyInbox
	cmd    *exec.Cmd
	exited chan struct{}
	out    *bytes.Buffer
	http   *http.Client
	asked  time.Time // its last request
}

// newNotifyTile is a tile with no data yet, not started.
func newNotifyTile(t *testing.T, name, bin string, own bool, people ...string) *notifyTile {
	dir, err := os.MkdirTemp("", "nt-") // (a socket's path has 108 bytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"data", "run"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	n := &notifyTile{t: t, name: name, dir: dir, bin: bin, own: own, inbox: newNotifyInbox(people), out: &bytes.Buffer{}}
	l, err := net.Listen("unix", filepath.Join(dir, "run/xbind.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: n.inbox}
	go func() { _ = srv.Serve(l) }()
	n.http = &http.Client{Timeout: 25 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "run/tile.sock"))
		}}}
	t.Cleanup(func() {
		n.stop()
		_ = srv.Close()
		_ = os.RemoveAll(dir)
	})
	return n
}

// start starts it on that day, stopped before if it runs; an error says why
// it doesn't answer.
func (n *notifyTile) start(day int) error {
	n.stop()
	shift := int64(notifyDay0.AddDate(0, 0, day).Sub(time.Now()) / time.Second)
	run, data := filepath.Join(n.dir, "run"), filepath.Join(n.dir, "data")
	env := []string{"XBIN_SOCKET=" + run + "/tile.sock", "XBIN_GATEWAY=" + run + "/xbind.sock", "XBIN_TOKEN=a-tile", "XBIN_COMPONENT=" + n.name,
		"XBIN_RES_DATA=" + data, "HOME=" + data, "TMPDIR=/tmp", fmt.Sprintf("TILE_SHIFT=%d", shift), "TZ=UTC", "PATH=/usr/bin:/bin"}
	c := exec.Command(n.bin)
	if !n.own {
		bwrap, err := exec.LookPath("bwrap")
		if err != nil {
			n.t.Fatal("a model's code runs in bubblewrap only: ", err)
		}
		c = exec.Command(bwrap, "--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL",
			"--tmpfs", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--ro-bind-try", "/usr/share/zoneinfo", "/usr/share/zoneinfo",
			"--ro-bind", n.bin, "/backend", "--bind", run, run, "--bind", data, data, "--chdir", data, "/backend")
	}
	c.Env, c.Dir, c.Stdout, c.Stderr = env, data, n.out, n.out
	if err := c.Start(); err != nil {
		n.t.Fatal(err)
	}
	n.cmd, n.exited = c, make(chan struct{})
	go func(done chan struct{}) { _ = c.Wait(); close(done) }(n.exited)
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if l, err := net.Dial("unix", run+"/tile.sock"); err == nil {
			l.Close()
			n.rest()
			return nil
		}
		select {
		case <-n.exited:
			return fmt.Errorf("the backend ended at its start: %s", clip(n.out.String(), 1500))
		default:
		}
		if time.Now().After(deadline) {
			return errors.New("the backend doesn't listen on XBIN_SOCKET: " + clip(n.out.String(), 1500))
		}
	}
}

func (n *notifyTile) stop() {
	if n.cmd == nil {
		return
	}
	n.settled()
	_ = n.cmd.Process.Signal(os.Interrupt)
	select {
	case <-n.exited:
	case <-time.After(2 * time.Second):
		_ = n.cmd.Process.Kill()
		<-n.exited
	}
	n.cmd = nil
	_ = os.Remove(filepath.Join(n.dir, "run/tile.sock"))
}

// rest waits until the tile has said nothing to xbind for a moment: what a
// handler tells may go out after its answer.
func (n *notifyTile) rest() {
	for deadline := time.Now().Add(20 * time.Second); !n.inbox.quietFor(300*time.Millisecond) && time.Now().Before(deadline); {
		time.Sleep(30 * time.Millisecond)
	}
}

// settled waits until what the last request changed is said: xbin.Serve looks
// at the lists of what waits at most once a second (sdk/waits.go waitsGap).
func (n *notifyTile) settled() {
	time.Sleep(time.Until(n.asked.Add(1300 * time.Millisecond)))
	n.rest()
}

// Who calls that is no person.
const (
	notifyCron = "xbin/cron"
	notifyHook = "apps/webhooks"
)

// as is a call of who's: a person on the tile's page, cron, the webhooks tile.
func (n *notifyTile) as(who, method, path string, body any) (int, string) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://tile"+path, rd)
	if err != nil {
		n.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-XBin-Role", "writer")
	if who == notifyCron || who == notifyHook {
		req.Header.Set("X-XBin-From", who)
	} else {
		req.Header.Set("X-XBin-From", n.name)
		req.Header.Set("X-XBin-Role", "admin")
		req.Header.Set("X-XBin-User", who)
		req.Header.Set("X-XBin-User-Level", "write")
	}
	resp, err := n.http.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	n.asked = time.Now()
	n.rest()
	return resp.StatusCode, string(b)
}

// --- xbind's side: what people were told ---------------------------------------------

// notifyNote is a row of a person's inbox.
type notifyNote struct {
	user, ref, level  string
	title, body, link string
	needs, live       bool
	list              bool // of a list of what waits
	actions           []notifyButton
	raised            int  // how often it popped up, or was listed quietly
	news              bool // told of something that doesn't wait
}

type notifyButton struct {
	ID, Label string
	Call      *struct {
		Method, Path string
		Body         any
	}
}

func (r *notifyNote) quiet() bool { return r.level == "quiet" }

func (r *notifyNote) String() string {
	state := "ended"
	if r.live && !r.quiet() {
		state = "stands"
	}
	return fmt.Sprintf("%s: %s, %s, told %d: %q %q", r.user, r.level, state, r.raised, r.title, clip(r.body, 120))
}

// notifyInbox answers a tile's calls of xbind and keeps what they told whom.
type notifyInbox struct {
	mu     sync.Mutex
	people []string
	notes  []*notifyNote
	raised []*notifyNote                        // each telling, in order
	lists  map[string]map[[2]string]*notifyNote // list → (user, key)
	calls  []string                             // each notify call, for the record
	wrong  []string                             // what xbind refused
	open   int
	last   time.Time
}

func newNotifyInbox(people []string) *notifyInbox {
	return &notifyInbox{people: people, lists: map[string]map[[2]string]*notifyNote{}}
}

func (x *notifyInbox) quietFor(d time.Duration) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.open == 0 && time.Since(x.last) >= d
}

var (
	notifyRefRE  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	notifyListRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
)

type notifyThing struct {
	User, Key, Title, Body, Link, Level, CollapseID string
	Needs                                           bool
	Actions                                         []notifyButton
}

func (x *notifyInbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	x.open++
	x.last = time.Now()
	x.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	code, answer := x.answer(r.Method+" "+r.URL.Path, body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(answer)
	x.mu.Lock()
	x.open--
	x.last = time.Now()
	x.mu.Unlock()
}

func (x *notifyInbox) answer(route string, body []byte) (int, any) {
	x.mu.Lock()
	defer x.mu.Unlock()
	refuse := func(code int, f string, a ...any) (int, any) {
		x.wrong = append(x.wrong, fmt.Sprintf("%s: %d %s", route, code, fmt.Sprintf(f, a...)))
		return code, map[string]any{"error": fmt.Sprintf(f, a...)}
	}
	if strings.Contains(route, "/notify") {
		x.calls = append(x.calls, route+" "+clip(string(body), 600))
	}
	switch route {
	case "POST /api/xbin/notify":
		var n notifyThing
		if err := json.Unmarshal(body, &n); err != nil {
			return refuse(400, "%v", err)
		}
		n.User = strings.TrimPrefix(n.User, "user:") // (xbind takes both)
		if n.Level == "" {
			n.Level = "normal"
		}
		switch {
		case strings.TrimSpace(n.Title) == "":
			return refuse(400, "title: required")
		case n.CollapseID != "" && !notifyRefRE.MatchString(n.CollapseID):
			return refuse(400, "collapseId: 1–64 of A–Z a–z 0–9 . _ : -")
		case !slices.Contains([]string{"quiet", "normal", "important"}, n.Level):
			return refuse(400, "level: quiet, normal or important")
		case !slices.Contains(x.people, n.User):
			return refuse(403, "that user cannot read this tile")
		}
		var row *notifyNote
		for _, o := range x.notes {
			if n.CollapseID != "" && !o.list && o.user == n.User && o.ref == n.CollapseID {
				row = o
			}
		}
		x.tell(row, n, n.CollapseID, n.Level, n.Needs)
		return 202, map[string]any{"ok": true, "id": "n_1", "level": n.Level}
	case "POST /api/xbin/notify/resolve":
		var b struct {
			Ref, User, State string
			Refs             []string
		}
		if err := json.Unmarshal(body, &b); err != nil || b.Ref == "" && len(b.Refs) == 0 {
			return refuse(400, "need {ref | refs, user?, state?}")
		}
		b.User = strings.TrimPrefix(b.User, "user:")
		for _, o := range x.notes {
			if !o.list && (b.User == "" || b.User == o.user) && o.ref != "" && (o.ref == b.Ref || slices.Contains(b.Refs, o.ref)) && (b.State != "read" || o.quiet()) {
				o.live = false
			}
		}
		return 200, map[string]any{"ok": true}
	case "POST /api/xbin/notify/waiting":
		return x.waiting(body, refuse)
	}
	return 200, map[string]any{"ok": true}
}

// waiting is POST /notify/waiting (docs/protocol/notifications.md §What waits).
func (x *notifyInbox) waiting(body []byte, refuse func(int, string, ...any) (int, any)) (int, any) {
	var b struct {
		List    string
		Waiting []notifyThing
	}
	if err := json.Unmarshal(body, &b); err != nil || b.Waiting == nil {
		return refuse(400, "need {list, waiting: [{user, key, title, …}]}: [] when nothing waits")
	}
	if !notifyListRE.MatchString(b.List) {
		return refuse(400, "list: 1–32 of A–Z a–z 0–9 . _ -")
	}
	was, now, refused := x.lists[b.List], map[[2]string]*notifyNote{}, []map[string]any{}
	for _, n := range b.Waiting {
		n.User = strings.TrimPrefix(n.User, "user:")
		id := [2]string{n.User, n.Key}
		why := ""
		if n.Level == "" {
			n.Level = "important"
		}
		switch {
		case !slices.Contains(x.people, n.User):
			why = "that user cannot read this tile"
		case !notifyRefRE.MatchString(n.Key):
			why = "key: 1–64 of A–Z a–z 0–9 . _ : -"
		case strings.TrimSpace(n.Title) == "":
			why = "title: required"
		case n.Level != "normal" && n.Level != "important":
			why = "level: important or normal; what waits is never quiet"
		}
		row := was[id]
		if why != "" {
			refused = append(refused, map[string]any{"user": n.User, "key": n.Key, "why": why})
			x.wrong = append(x.wrong, fmt.Sprintf("on the list %s, %s for %s: %s", b.List, n.Key, n.User, why))
			if row != nil {
				now[id] = row
			}
			continue
		}
		if now[id] != nil {
			continue
		}
		if row != nil {
			row.title, row.body, row.link = n.Title, n.Body, n.Link
		} else {
			row = x.tell(nil, n, b.List+"/"+n.Key, n.Level, true)
			row.list = true
		}
		now[id] = row
	}
	for id, row := range was {
		if now[id] == nil {
			row.live = false
		}
	}
	x.lists[b.List] = now
	return 200, map[string]any{"ok": true, "refused": refused}
}

// tell is a telling: a row anew, or the one with its ref again.
func (x *notifyInbox) tell(row *notifyNote, n notifyThing, ref, level string, needs bool) *notifyNote {
	if row == nil {
		row = &notifyNote{user: n.User, ref: ref}
		x.notes = append(x.notes, row)
	}
	row.title, row.body, row.link, row.level, row.needs, row.actions, row.live = n.Title, n.Body, n.Link, level, needs, n.Actions, true
	row.raised++
	x.raised = append(x.raised, row)
	return row
}

// since are the tellings after the first n, and how many there are now.
func (x *notifyInbox) since(n int) ([]*notifyNote, int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.Clone(x.raised[n:]), len(x.raised)
}

func (x *notifyInbox) rows() []*notifyNote {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.Clone(x.notes)
}
