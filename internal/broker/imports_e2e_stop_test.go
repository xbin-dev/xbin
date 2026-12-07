package broker

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// restart stops the update service and the plane as a stopping xbind
// does, lets down pass, and starts both again on what is on disk.
func (x *e2e) restart(down time.Duration) {
	x.t.Helper()
	x.svc.Close()
	b := x.b
	dp := &deployments.Plane{Root: b.Reg.Root, Reg: b.Reg, Hub: b.Hub, IsAdmin: b.IsAdmin, MayManage: b.MayManageDeployments,
		OwnerRef: func(tile string) string { return b.Users.Owner(tile) }}
	if err := dp.Boot(); err != nil {
		x.t.Fatal(err)
	}
	b.Reg.PinnedPrimary = dp.PinnedPrimary
	dp.MissingUses = b.MissingImportUses
	b.ImportPlane = dp
	b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers, RewriteDeploymentOwner: dp.RewriteDeploymentOwner, DeploymentSummary: dp.PrimarySummary}
	b.importAlerts = importAlerts{} // in memory: a new xbind starts with none, and the service sets them again
	x.dp = dp
	x.clk.Advance(down)
	x.start()
}

// covers D289 — a restart keeps what was seen and when (the wait counts
// from the first sight, not from the start), and a deadline that passed
// while xbind was down is caught up at the first pass after it starts.
func TestImportE2ERestartKeepsTheClock(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", `,"policy":{"mode":"auto","wait":"24h"}`)
	c1, _ := x.running("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))
	seenAt := x.clk.Now()
	x.check("mallory", "apps/cal", true)

	x.advance(10 * time.Hour)
	x.restart(5 * time.Hour) // up again at +15h: its wait isn't over
	if commit, _ := x.running("apps/cal"); commit != c1 {
		t.Fatalf("installed at the start, before its wait ended: %s", commit)
	}
	_, it := x.item("mallory", "apps/cal")
	if next := it["next"].(map[string]any); next["installsAt"] != seenAt.Add(24*time.Hour).UTC().Format(time.RFC3339) {
		t.Fatalf("after the restart the wait counts from %v: %v", next["installsAt"], it)
	}

	x.restart(20 * time.Hour) // down past its wait's end
	if commit, _ := x.running("apps/cal"); commit != c2 {
		t.Fatalf("the deadline that passed while xbind was down wasn't caught up: main runs %s", commit)
	}
	if st, err := x.svc.Store().Load("apps/cal"); err != nil || len(st.Seen) != 0 || st.Check.Next.IsZero() {
		t.Errorf("the state after the catch-up: %+v %v", st, err)
	}
}

// heldHost is a smart-HTTP host in front of a gittest server that can hold
// the fetches (not the ref listings) asked of it until released or the
// client goes away: a slow repository.
type heldHost struct {
	*httptest.Server
	mu      sync.Mutex
	hold    bool
	release chan struct{}
	held    chan struct{} // a fetch is being held
}

func newHeldHost(t *testing.T, upstream string) *heldHost {
	t.Helper()
	u, err := url.Parse(upstream)
	if err != nil {
		t.Fatal(err)
	}
	h := &heldHost{release: make(chan struct{}), held: make(chan struct{}, 16)}
	proxy := httputil.NewSingleHostReverseProxy(u)
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		h.mu.Lock()
		hold, release := h.hold, h.release
		h.mu.Unlock()
		if hold && bytes.Contains(body, []byte("command=fetch")) {
			h.held <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { h.setHold(false); h.CloseClientConnections(); h.Close() })
	return h
}

func (h *heldHost) setHold(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.hold && !on {
		close(h.release)
		h.release = make(chan struct{})
	}
	h.hold = on
}

// covers D289 — stopping xbind while an install's fetch hangs on a slow
// host: Close returns promptly, the fetch is cancelled, nothing is
// installed and nothing is left "installing" or failed; the next start
// installs the version.
func TestImportE2EStopDuringAFetch(t *testing.T) {
	x := newE2E(t)
	host := newHeldHost(t, x.git.URL)
	src := host.URL + "/acme/tiles.git/calendar"
	code, out := x.do(x.b.apiImportsCreate, "mallory", "POST", "/imports", `{"source":"`+src+`","path":"apps/cal"}`)
	if code != 200 {
		t.Fatalf("import: %d %v", code, out)
	}
	x.waitDeploy("apps/cal", int64(out["deploy"].(float64)))
	c1, _ := x.running("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))

	host.setHold(true)
	answered := make(chan int, 1)
	go func() {
		code, _ := x.do(x.b.apiImportsCheck, "mallory", "POST", "/imports/check", `{"tile":"apps/cal"}`)
		answered <- code
	}()
	select {
	case <-host.held:
	case <-time.After(30 * time.Second):
		t.Fatal("the install's fetch never reached the host")
	}
	stopped := make(chan struct{})
	go func() { x.svc.Close(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(15 * time.Second):
		t.Fatal("Close waited on a fetch the host holds")
	}
	if code := <-answered; code != http.StatusServiceUnavailable && code != http.StatusOK {
		t.Errorf("the check stopped mid-fetch answered %d", code)
	}
	if commit, _ := x.running("apps/cal"); commit != c1 {
		t.Fatalf("installed while stopping: %s", commit)
	}
	st, _ := x.svc.Store().Load("apps/cal")
	if st.Failed != nil || st.Check.Failures != 0 {
		t.Errorf("a stop was taken for a failure: %+v", st)
	}

	host.setHold(false)
	x.restart(2 * time.Hour) // its retry, or the wait's end, is due by then
	if commit, _ := x.running("apps/cal"); commit != c2 {
		_, it := x.item("mallory", "apps/cal")
		t.Fatalf("after the start main runs %s, want %s: %v", commit, c2, it)
	}
	if _, it := x.item("mallory", "apps/cal"); it["installing"] != nil {
		t.Errorf("still installing: %v", it)
	}
}

// covers D289 — a look (install false) records nothing: no first sight,
// no check time, so asking can't make an install come sooner.
func TestImportE2ELookRecordsNothing(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", `,"policy":{"mode":"auto","wait":"24h"}`)
	before, _ := x.svc.Store().Load("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"})
	_, it := x.check("mallory", "apps/cal", false)
	if next, _ := it["next"].(map[string]any); next == nil || next["commit"] != c2 {
		t.Fatalf("the look didn't see it: %v", it)
	}
	after, _ := x.svc.Store().Load("apps/cal")
	if len(after.Seen) != 0 || !after.Check.Last.Equal(before.Check.Last) {
		t.Errorf("a look recorded %+v (before %+v)", after, before)
	}
}
