// Package xbin is the Go SDK for xbin component backends.
//
// A minimal backend:
//
//	func main() {
//		mux := http.NewServeMux()
//		mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
//			fmt.Fprintf(w, "hello, %s (role %s)\n", xbin.Caller(r).From, xbin.Caller(r).Role)
//		})
//		mux.Handle("POST /things", xbin.Role("writer", createThing))
//		xbin.Serve(mux)
//	}
//
// The runner injects everything via env: XBIN_SOCKET (where to listen),
// XBIN_COMPONENT (own path), XBIN_GATEWAY + XBIN_TOKEN (how to call other
// elements and xbin APIs), XBIN_RES_* (granted resources), and
// XBIN_DEPLOYMENT (the tile deployment, only when it is not the tile's
// primary) and XBIN_PARTITION (the partition of a partitioned tile this
// instance runs, partition.go). Full builder docs: /docs/sdk.md in any xbin
// workspace.
package xbin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Serve listens on the xbin-provided unix socket and blocks until SIGTERM,
// then takes no new request and returns once those it is answering are over
// (at most 25 s: the runner allows 30; see docs/elements.md). What would last
// is told to end, by its request's context: a page's event stream at once, so
// that it reconnects to the generation that took over, any other GET after
// 5 s. A WebSocket is nobody's request any more and ends with the process.
//
// While it serves, it keeps the program's memory small: what an idle one
// doesn't need goes back to the system (memory.go).
func Serve(h http.Handler) {
	sock := os.Getenv("XBIN_SOCKET")
	if sock == "" {
		fmt.Fprintln(os.Stderr, "xbin: XBIN_SOCKET not set (not running under xbind?)")
		os.Exit(1)
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "xbin: listen:", err)
		os.Exit(1)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	stopping, stopNow := context.WithCancel(context.Background())
	srv := newServer(serveWaits(ctx, endsLasting(stopping, h))) // what waits for people is kept told (waits.go)
	keepSmall()                                                 // memory.go
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
		<-sig
		stopNow()
		ctx, cancel := context.WithTimeout(context.Background(), drainFor)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "xbin: serve:", err)
		os.Exit(1)
	}
	<-drained // (the server is "closed" as soon as the shutdown begins: what it is answering isn't over)
}

const drainFor = 25 * time.Second // the runner kills at 30

var getEnds = 5 * time.Second // (a test's is shorter)

// endsLasting has a stopping backend end what a client only listens to: a GET
// that asks for an event stream when stopping is done, any other GET getEnds
// later. A handler that never looks at its request's context isn't cut off:
// it has the whole drain.
func endsLasting(stopping context.Context, h http.Handler) http.Handler {
	if h == nil {
		h = http.DefaultServeMux // (as http.Server)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			end := func() { time.AfterFunc(getEnds, cancel) }
			if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
				end = cancel
			}
			defer context.AfterFunc(stopping, end)()
			r = r.WithContext(ctx)
		}
		h.ServeHTTP(w, r)
	})
}

// newServer builds the backend's HTTP server. IdleTimeout matters: xbind's
// proxy pools keep-alive connections, and without it every parked idle conn
// held a goroutine + buffers forever (one per RPC, permanently — measured in
// the wild). The proxy keeps an idle conn for less than these 120s, so the
// client side always closes first. Hijacked conns (WebSocket) are exempt from
// both timeouts, and there is no overall read/write timeout — SSE/chunked
// streams run as long as both sides want.
func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		IdleTimeout:       120 * time.Second,
		ReadHeaderTimeout: 30 * time.Second,
	}
}

// Self returns this component's path (its identity).
func Self() string { return os.Getenv("XBIN_COMPONENT") }

// Deployment returns this backend's tile deployment when it is not the tile's
// primary, "" otherwise. Self() stays the tile path. xbind sets the value at
// spawn and restarts the backend when the primary changes, so it holds for
// the process's life.
func Deployment() string { return os.Getenv("XBIN_DEPLOYMENT") }

// CallerInfo is the verified identity xbind attached to an inbound request.
type CallerInfo struct {
	From  string // "owner", "user:<id>", a component path, "xbin/cron" or "xbin/bus"
	Role  string // role the caller was granted on this component
	Owner bool
	// User is the signed-in HUMAN driving the call, when there is one —
	// whether they called directly or through the tile's own frontend or
	// terminal ("" = automation, cron, or the bootstrap owner token). Use it
	// to gate in-app: a viewer-level user opening the tile's UI reaches this
	// backend at full role otherwise (the frame is the tile acting as
	// itself), so destructive actions should check UserLevel.
	User string
	// UserLevel is that user's access level on THIS tile:
	// read | write | terminal ("" when User is empty).
	UserLevel string
	// ViewedBy is set when an admin is VIEWING the workspace as User (D64):
	// the admin's id ("owner" for the root token). The call reads as User;
	// don't show it data that is private to User.
	ViewedBy string
	// Preview is set when the call is made while xbind renders User's own
	// view in its preview browser (X-XBin-Preview: 1, docs/sdk.md): nobody
	// is clicking, and the session is read-only. xbind refuses the render's
	// writes by method and opens its sockets at reader; what it can't see
	// is a GET or a socket message with an effect — marking something
	// read, recording presence, advancing a cursor. Skip those when Preview
	// (or ViewedBy) is set.
	Preview bool
	// Deployment is the calling tile's deployment when the call comes from one
	// of its non-primary deployments (X-XBin-Deployment); "" otherwise. From
	// stays the bare tile path.
	Deployment string
	// Partition is the partition the call acts in (X-XBin-Partition,
	// docs/partitions.md): "user:<id>" or "global". xbind sets it on calls
	// from a partitioned tile's principals — its instances, frames,
	// terminals, … — to any tile, and on calls into a partitioned tile that
	// act for a partition: a person reaching their own ("user:<id>"), the
	// root token reaching the global instance ("global"), and a user
	// partition calling its own global instance ("user:<id>" of that person,
	// although From is this tile — never treat such a call as the tile
	// itself). "" otherwise, e.g. for a tile that isn't partitioned calling
	// in. A display name: key per-caller state on PartitionID.
	Partition string
	// PartitionID is X-XBin-Partition-Id: the stable, opaque key of the
	// caller's user partition ("" for a global instance and for callers that
	// aren't partitioned). A provider that keeps per-caller state keys it on
	// (From, Deployment, PartitionID) — so "" and "global" are one consumer,
	// and a person deleted and recreated under the same id never inherits the
	// old person's records.
	PartitionID string
	// Agent is X-XBin-Agent: set when the call is made by User's workspace
	// agent — a sealed system component of xbind acting for them — and
	// names that component; "" when the person, or a tile, made the call
	// themselves. From is then "user:<id>" and Role their level on this
	// tile ("reader" or "writer"), never "admin": From "user:<id>" does not
	// mean an admin (it did before workspace agents — judge by Role, or by
	// UserLevel). The agent holds the person's level and no more, and every
	// write it makes was approved by the person; a tile that wants to keep
	// some actions for the person's own hand checks ByAgent, or says
	// "agent": "read" | "off" in its manifest.
	Agent string
}

// ByAgent reports whether the call was made by the user's workspace agent
// acting for them, rather than by the person's own hand (CallerInfo.Agent).
func (c CallerInfo) ByAgent() bool { return c.Agent != "" }

// Caller returns the verified caller of an inbound request. Trustworthy
// because xbind strips inbound X-XBin-* headers before injecting these.
func Caller(r *http.Request) CallerInfo {
	from := r.Header.Get("X-XBin-From")
	return CallerInfo{
		From: from, Role: r.Header.Get("X-XBin-Role"), Owner: from == "owner",
		User: r.Header.Get("X-XBin-User"), UserLevel: r.Header.Get("X-XBin-User-Level"),
		ViewedBy: r.Header.Get("X-XBin-Viewed-By"), Preview: r.Header.Get("X-XBin-Preview") == "1",
		Deployment: r.Header.Get("X-XBin-Deployment"),
		Partition:  r.Header.Get("X-XBin-Partition"), PartitionID: r.Header.Get("X-XBin-Partition-Id"),
		Agent: r.Header.Get("X-XBin-Agent"),
	}
}

// UserCanWrite reports whether the driving user holds write (or terminal) on
// this tile — the in-app gate for mutating actions. True for automation and
// owner-token calls (no attributed user = the workspace plane itself).
// Never in a preview (Preview): there xbind sends Role "reader" and
// UserLevel "read" whatever the person holds, so every gate on an identity
// header refuses a change.
func (c CallerInfo) UserCanWrite() bool {
	if c.Preview {
		return false // xbind rendering User's view: nobody is writing (xbind also says User-Level "read" then)
	}
	if c.User == "" {
		return true
	}
	return c.UserLevel == "write" || c.UserLevel == "terminal"
}

// Ingress reports whether the request is anonymous PUBLIC traffic that
// arrived through a published endpoint (docs/ingress.md). Such requests
// carry no role and reach only the paths declared public in the manifest's
// "exposes"; the app owns any further auth on them. The public hostname it
// arrived on rides in X-XBin-Ingress-Host.
func (c CallerInfo) Ingress() bool { return c.From == "ingress" }

// roleRank orders the conventional role names. Custom roles are exact-match.
func roleRank(role string) int {
	switch role {
	case "reader":
		return 1
	case "writer":
		return 2
	case "admin":
		return 3
	}
	return 0
}

// normRole folds the bus aliases xbind grants (`subscriber` = reader,
// `publisher` = writer) onto the ranked roles, exactly as the broker does
// when it evaluates a call — so a tile granted `subscriber` passes a
// Role("reader") guard instead of getting a 403 from its own SDK.
func normRole(r string) string {
	switch r {
	case "subscriber":
		return "reader"
	case "publisher":
		return "writer"
	}
	return r
}

// RoleSatisfies reports whether `have` satisfies `want` (admin ⊃ writer ⊃
// reader, with the bus aliases folded in; custom names must match exactly).
func RoleSatisfies(have, want string) bool {
	have, want = normRole(have), normRole(want)
	if have == want {
		return true
	}
	hr, wr := roleRank(have), roleRank(want)
	return hr > 0 && wr > 0 && hr >= wr
}

// Role guards a handler: 403 unless the caller's granted role satisfies want.
func Role(want string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := Caller(r)
		if !RoleSatisfies(c.Role, want) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `{"error":"role %q required (caller %s has %q)","docs":"/docs/auth.md"}`,
				want, c.From, c.Role)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// RoleFunc is Role for plain handler funcs.
func RoleFunc(want string, h http.HandlerFunc) http.Handler { return Role(want, h) }

// Client returns an *http.Client that calls through the xbin gateway with
// this instance's identity. Use URLs like:
//
//	resp, err := xbin.Client().Get("http://xbin/api/apps/calendar/events")
//
// Cross-element calls require a grant (docs/auth.md).
//
// There is deliberately NO overall timeout: long-running responses (SSE,
// chunked streams) run until either side closes. Bound individual calls
// with a request context:
//
//	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
//	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
//	resp, err := xbin.Client().Do(req)
//
// The returned client is shared (connection keep-alive across calls).
func Client() *http.Client {
	clientOnce.Do(func() {
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return GatewayDial(ctx)
			},
			MaxIdleConns:    16,
			IdleConnTimeout: 90 * time.Second,
		}
		sharedClient = &http.Client{
			Transport: &gatewayTransport{base: tr, token: os.Getenv("XBIN_TOKEN")},
		}
	})
	return sharedClient
}

var (
	clientOnce   sync.Once
	sharedClient *http.Client
)

// GatewayDial opens a raw connection to the xbin gateway socket. Use it to
// speak protocols http.Client can't — e.g. WebSocket to another element
// with any WS library:
//
//	d := websocket.Dialer{NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
//		return xbin.GatewayDial(ctx)
//	}}
//	h := http.Header{"Authorization": {"Bearer " + os.Getenv("XBIN_TOKEN")}}
//	conn, _, err := d.DialContext(ctx, "ws://xbin/api/apps/other/stream", h)
func GatewayDial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	return d.DialContext(ctx, "unix", os.Getenv("XBIN_GATEWAY"))
}

type gatewayTransport struct {
	base  http.RoundTripper
	token string
}

func (t *gatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(r)
}

// Resource returns the DSN/path of a granted resource by its short name
// ("db" → env XBIN_RES_DB). Empty string when not granted.
func Resource(name string) string {
	key := "XBIN_RES_" + strings.ToUpper(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, name))
	return os.Getenv(key)
}

// Secret reads a key from this component's private vault (docs/auth.md §vault).
func Secret(name string) (string, error) {
	resp, err := Client().Get("http://xbin/api/xbin/vault/" + Self() + "/" + name)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("vault: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	var v struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return "", err
	}
	return v.Value, nil
}

// SetSecret writes a key into this component's private vault. A tile's
// frontend can't reach the vault API (D30), so a settings page hands a token
// to its own backend, which stores it here.
func SetSecret(name, value string) error {
	body, err := json.Marshal(map[string]string{"value": value})
	if err != nil {
		return err
	}
	return vaultCall(http.MethodPut, name, body)
}

// DeleteSecret removes a key from this component's private vault.
func DeleteSecret(name string) error {
	return vaultCall(http.MethodDelete, name, nil)
}

func vaultCall(method, name string, body []byte) error {
	req, err := http.NewRequest(method, "http://xbin/api/xbin/vault/"+Self()+"/"+url.PathEscape(name), bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := Client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("vault: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

// Publish sends a message to a granted bus resource
// (e.g. Publish("res:apps/calendar/events", "created", ev)).
func Publish(resource, topic string, data any) error {
	body, err := json.Marshal(map[string]any{"resource": resource, "topic": topic, "data": data})
	if err != nil {
		return err
	}
	resp, err := Client().Post("http://xbin/api/xbin/bus/publish", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("bus publish: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

// BusEvent is what a bus push subscription POSTs to your endpoint, with
// From: xbin/bus (docs/resources.md). ID is the event's own id — the same for
// every subscription it reaches — so a handler can dedupe.
type BusEvent struct {
	ID           string          `json:"id"`
	Subscription string          `json:"subscription"`
	Resource     string          `json:"resource"`
	Topic        string          `json:"topic"` // under the resource
	Data         json.RawMessage `json:"data,omitempty"`
	TS           int64           `json:"ts"` // unix ms, when it was published
}

// Subscribe asks xbind to POST the events of a bus resource whose topic
// starts with prefix ("" = all) to path on this backend, as a BusEvent. The
// component needs `reader` on the bus (declare it in "uses"). Subscriptions
// persist and are idempotent by name — calling it at every start is fine. An
// idle backend is started for a delivery; delivery is at-most-once. The one
// exception is a user partition of a partitioned tile (docs/partitions.md,
// in development): events of a shared bus or another tile's bus reach it
// only while it runs and never start it.
func Subscribe(name, resource, prefix, path string) error {
	body, err := json.Marshal(map[string]string{"name": name, "resource": resource, "prefix": prefix, "path": path})
	if err != nil {
		return err
	}
	return busSubCall("PUT", "http://xbin/api/xbin/bus/subscriptions", body)
}

// Unsubscribe removes this component's subscription name.
func Unsubscribe(name string) error {
	return busSubCall("DELETE", "http://xbin/api/xbin/bus/subscriptions/"+url.PathEscape(name), nil)
}

func busSubCall(method, u string, body []byte) error {
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := Client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("bus subscription: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

// Status reports this component's condition to the workspace — health, or a
// problem that clears itself when resolved. level is "ok" | "info" | "warn" |
// "error"; the shell shows warn/error as a breathing dot on the tile and tints
// the screen tab. "ok" with an empty message CLEARS the status (see
// ClearStatus); "ok" WITH a message shows a healthy indicator. Call it again to
// update, and clear it once the condition passes. Keep messages to a short
// headline. Guidelines: the workspace AGENTS.md.
func Status(level, message string) error { return reportStatus(level, message, false) }

// ClearStatus removes this component's status — the same as Status("ok", "").
func ClearStatus() error { return reportStatus("ok", "", false) }

// Notify raises a one-shot user notification (a toast) at the given level
// without changing the persistent status — for transient events ("backup done",
// "12 items imported"). Use Status for conditions that persist until resolved.
func Notify(level, message string) error { return reportStatus(level, message, true) }

func reportStatus(level, message string, transient bool) error {
	body, err := json.Marshal(map[string]any{"level": level, "message": message, "transient": transient})
	if err != nil {
		return err
	}
	resp, err := Client().Post("http://xbin/api/xbin/tile-report", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("status: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}
