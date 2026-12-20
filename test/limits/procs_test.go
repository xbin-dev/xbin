//go:build linux && integration

package limits

// procs_test.go — a tile's processes and the end of one (D387), on a real
// sandbox: an isolated xbind in a delegated cgroup (a backend has a cgroup
// leaf only there, and a kill needs one), a Go backend that starts a child
// of itself on request. The admin lists it, ends the child through the
// route and sees it gone with the sandbox alive; a person with terminal
// level lists it and can't end it; naming the backend's first process stops
// the backend the runner's way, and the next request starts it again.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// spawnerSource: GET /spawn starts a child of the backend (itself, with
// "child"), answers its pid; GET /waited blocks until that child ended and
// says how; GET /nonce names the backend's process.
const spawnerSource = `package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

var nonce = strconv.FormatInt(time.Now().UnixNano(), 36)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		time.Sleep(time.Hour)
		return
	}
	var mu sync.Mutex
	ended := map[int]chan string{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /nonce", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, nonce) })
	mux.HandleFunc("GET /spawn", func(w http.ResponseWriter, r *http.Request) {
		cmd := exec.Command(os.Args[0], "child", "--token=procs-secret")
		if err := cmd.Start(); err != nil {
			xbin.WriteError(w, 500, err.Error())
			return
		}
		ch := make(chan string, 1)
		mu.Lock()
		ended[cmd.Process.Pid] = ch
		mu.Unlock()
		go func() { ch <- fmt.Sprint(cmd.Wait()) }()
		fmt.Fprint(w, cmd.Process.Pid)
	})
	mux.HandleFunc("GET /waited", func(w http.ResponseWriter, r *http.Request) {
		pid, _ := strconv.Atoi(r.URL.Query().Get("pid"))
		mu.Lock()
		ch := ended[pid]
		mu.Unlock()
		if ch == nil {
			xbin.WriteError(w, 404, "no such child")
			return
		}
		select {
		case how := <-ch:
			fmt.Fprint(w, how)
		case <-r.Context().Done():
		}
	})
	xbin.Serve(mux)
}
`

type procsAnswer struct {
	CanKill   bool `json:"canKill"`
	Sandboxes []struct {
		ID, Kind, Mode, Deployment string
		Procs                      []struct {
			PID     int     `json:"pid"`
			HostPID int     `json:"hostPid"`
			PPid    int     `json:"ppid"`
			Start   int64   `json:"start"`
			Name    string  `json:"name"`
			Cmd     *string `json:"cmd"`
			FDs     *int    `json:"fds"`
			RSS     int64   `json:"rss"`
		} `json:"procs"`
	} `json:"sandboxes"`
}

func TestTileProcsEndAChild(t *testing.T) {
	a := xbindtest.Require(t)
	base := xbindCgroup(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Cgroup: base, Auth: true})
	const tile = "apps/procs"
	d.WriteTile(t, tile, map[string]string{
		"go.mod":          "module procs\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"backend/main.go": spawnerSource,
		"xbin.json":       `{"runtime":"go"}`,
	})
	first := nonce(t, d, tile)
	d.AddUser(t, "tess", "pw-tess-6a2f01", "user", map[string]string{tile: "terminal"})
	tess := xbindtest.H("Authorization", "Bearer "+d.Login(t, "tess", "pw-tess-6a2f01"))
	r := d.Must(t, http.MethodGet, "/api/"+tile+"/spawn", nil, 200)
	childNS := strings.TrimSpace(string(r.Body))

	list := func(who ...xbindtest.Header) procsAnswer {
		t.Helper()
		var out procsAnswer
		d.Must(t, http.MethodGet, "/api/xbin/tiles/runtime/procs?tile="+tile, nil, 200, who...).Decode(t, &out)
		return out
	}
	ans := list()
	raw := d.Must(t, http.MethodGet, "/api/xbin/tiles/runtime/procs?tile="+tile, nil, 200)
	t.Logf("GET /tiles/runtime/procs as the admin: %s", raw.Body)
	if dir := os.Getenv("XBIN_PROCS_EVIDENCE"); dir != "" {
		_ = os.WriteFile(dir+"/procs-answer.json", raw.Body, 0o644)
	}
	var sandbox string
	var backend, child struct {
		host  int
		start int64
	}
	for _, s := range ans.Sandboxes {
		if s.Kind != "backend" || s.Deployment != "" {
			continue
		}
		sandbox = s.ID
		for i, p := range s.Procs {
			if fmt.Sprint(p.PID) == childNS && p.Cmd != nil && strings.Contains(*p.Cmd, "child") {
				child.host, child.start = p.HostPID, p.Start
				if p.FDs == nil || p.HostPID == 0 || p.RSS <= 0 || p.PPid != s.Procs[0].PID {
					t.Errorf("the child as listed: %+v", p)
				}
			}
			if i == 0 {
				backend.host, backend.start = p.HostPID, p.Start
			}
		}
	}
	if sandbox == "" || child.host == 0 || backend.host == 0 || !ans.CanKill {
		t.Fatalf("the listing: sandbox %q child %+v backend %+v: %s", sandbox, child, backend, raw.Body)
	}
	kill := func(pid int, start int64, sig string, who ...xbindtest.Header) xbindtest.Resp {
		return d.Call(t, http.MethodPost, "/api/xbin/tiles/runtime/kill",
			map[string]any{"tile": tile, "sandbox": sandbox, "pid": pid, "start": start, "signal": sig}, who...)
	}

	// a person with terminal level lists it, and can't end it
	if tl := list(tess); tl.CanKill || len(tl.Sandboxes) == 0 {
		t.Errorf("tess's listing: %+v", tl)
	}
	if r := kill(child.host, child.start, "KILL", tess); r.Status != 403 {
		t.Errorf("tess's kill: %d %s", r.Status, r)
	}
	// a stale start is refused; the right one ends the child
	if r := kill(child.host, child.start+1, "TERM"); r.Status != 409 || !strings.Contains(r.String(), "ended") {
		t.Errorf("a recycled pid's kill: %d %s", r.Status, r)
	}
	if r := kill(child.host, child.start, "TERM"); r.Status != 200 || !strings.Contains(r.String(), `"action":"signal"`) {
		t.Fatalf("the admin's kill: %d %s", r.Status, r)
	}
	if r := d.Must(t, http.MethodGet, "/api/"+tile+"/waited?pid="+childNS, nil, 200); !strings.Contains(string(r.Body), "terminated") {
		t.Errorf("the child ended: %s", r.Body)
	}
	if n := nonce(t, d, tile); n != first {
		t.Errorf("the backend restarted (%s → %s): ending a child ended the sandbox", first, n)
	}
	for _, s := range list().Sandboxes {
		for _, p := range s.Procs {
			if p.HostPID == child.host && p.Start == child.start {
				t.Errorf("the ended child is still listed: %+v", p)
			}
		}
	}
	if r := kill(child.host, child.start, "TERM"); r.Status != 409 {
		t.Errorf("a second kill of the ended child: %d %s", r.Status, r)
	}
	// xbind itself is never reached
	if r := kill(d.PID(), 1, "KILL"); r.Status != 409 {
		t.Errorf("xbind's own pid: %d %s", r.Status, r)
	}

	// the first process is the backend's stop: no crash, the next request
	// starts it again
	if r := kill(backend.host, backend.start, "KILL"); r.Status != 200 || !strings.Contains(r.String(), `"action":"stop"`) {
		t.Fatalf("the first process: %d %s", r.Status, r)
	}
	if n := nonce(t, d, tile); n == first {
		t.Errorf("the backend still runs its first process after its stop")
	}
	var backends map[string]struct{ State, Error string }
	d.Must(t, http.MethodGet, "/api/xbin/backends", nil, 200).Decode(t, &backends)
	if b := backends[tile]; b.State == "failed" || b.Error != "" {
		t.Errorf("after the stop: %+v", b)
	}
	// a restricted user's terminal (tess: no admin) has a leaf of its own:
	// her child is listed with its descriptors, and the admin ends it
	termID, typeIn := openTerm(t, d, tile, tess)
	typeIn("sleep 600 & echo spawned-$!\n")
	var termChild struct {
		host  int
		start int64
	}
	xbindtest.Eventually(t, time.Minute, "tess's sleep listed", func() (bool, string) {
		raw := d.Must(t, http.MethodGet, "/api/xbin/tiles/runtime/procs?tile="+tile, nil, 200)
		var out procsAnswer
		raw.Decode(t, &out)
		for _, s := range out.Sandboxes {
			if s.ID != termID {
				continue
			}
			for _, p := range s.Procs {
				if p.Name == "sleep" && p.FDs != nil {
					termChild.host, termChild.start = p.HostPID, p.Start
					if dir := os.Getenv("XBIN_PROCS_EVIDENCE"); dir != "" { // what xbind's uid reads of the process (D387's experiment)
						_ = os.WriteFile(dir+"/procs-restricted-terminal.json", raw.Body, 0o644)
						_ = os.WriteFile(dir+"/procs-restricted-terminal-probe.txt", []byte(probe(p.HostPID)), 0o644)
					}
					return p.HostPID != 0, ""
				}
			}
		}
		return false, string(raw.Body)
	})
	if r := d.Call(t, http.MethodPost, "/api/xbin/tiles/runtime/kill", map[string]any{"tile": tile, "sandbox": termID,
		"pid": termChild.host, "start": termChild.start, "signal": "KILL"}); r.Status != 200 {
		t.Fatalf("the admin's kill in tess's terminal: %d %s", r.Status, r)
	}
	xbindtest.Eventually(t, time.Minute, "tess's sleep gone, her terminal kept", func() (bool, string) {
		var out procsAnswer
		d.Must(t, http.MethodGet, "/api/xbin/tiles/runtime/procs?tile="+tile, nil, 200).Decode(t, &out)
		for _, s := range out.Sandboxes {
			if s.ID != termID {
				continue
			}
			for _, p := range s.Procs {
				if p.HostPID == termChild.host && p.Start == termChild.start {
					return false, "still listed"
				}
			}
			return len(s.Procs) > 0, ""
		}
		return false, "the terminal is gone"
	})

	logB, _ := os.ReadFile(d.WS + "/.xbin/log/" + util.CompKey(tile) + ".log")
	for _, want := range []string{"sent TERM to process", "stopped the backend sandbox"} {
		if !strings.Contains(string(logB), want) {
			t.Errorf("the backend log has no %q:\n%s", want, logB)
		}
	}
}

// openTerm opens a terminal on tile as who: its session id, and a way to
// type into it.
func openTerm(t *testing.T, d *xbindtest.Daemon, tile string, who xbindtest.Header) (string, func(string)) {
	t.Helper()
	conn, r, err := d.Dial(t, "/ws/term?cwd="+tile, who)
	if err != nil {
		t.Fatalf("/ws/term on %s: %v (%d %s)", tile, err, r.Status, r)
	}
	t.Cleanup(func() { conn.Close() })
	id := make(chan string, 1)
	go func() {
		for {
			kind, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var c struct{ Op, ID string }
			if kind == websocket.TextMessage && json.Unmarshal(msg, &c) == nil && c.Op == "session" {
				select {
				case id <- c.ID:
				default:
				}
			}
		}
	}()
	select {
	case sid := <-id:
		return sid, func(s string) {
			if err := conn.WriteMessage(websocket.BinaryMessage, []byte(s)); err != nil {
				t.Fatalf("typing: %v", err)
			}
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("/ws/term sent no session frame")
	}
	return "", nil
}

// probe is what this process (xbind's uid) can read of pid's /proc files.
func probe(pid int) string {
	dir := fmt.Sprintf("/proc/%d/", pid)
	var b strings.Builder
	st, _ := os.ReadFile(dir + "status")
	for _, ln := range strings.Split(string(st), "\n") {
		if strings.HasPrefix(ln, "Uid:") || strings.HasPrefix(ln, "NSpid:") {
			fmt.Fprintln(&b, ln)
		}
	}
	for _, f := range []string{"stat", "status", "cmdline", "statm", "io"} {
		_, err := os.ReadFile(dir + f)
		fmt.Fprintf(&b, "read %s: %v\n", f, err)
	}
	_, err := os.ReadDir(dir + "fd")
	fmt.Fprintf(&b, "list fd: %v\n", err)
	if fi, err := os.Stat(dir + "fd"); err == nil {
		fmt.Fprintf(&b, "stat fd: size %d\n", fi.Size())
	}
	return b.String()
}
