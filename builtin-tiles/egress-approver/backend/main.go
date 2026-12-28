// Egress approver backend: a default-deny net provider (docs/overview/11-interfaces.md)
// with a human in the loop.
//
// Dataplane. xbind splices each bound client's egress into a point-to-point
// link here (bxc0, bxc1, …); our own egress is bx0. We enable IP forwarding and
// install a per-destination *forward* gate (gate_linux.go): client traffic is
// dropped unless its remote IP has been approved. The gate is forward-only, so
// this tile's own lookups below still reach the internet.
//
// Control plane. An AF_PACKET tap on the client links (sniff in gate_linux.go)
// reports every forwarded packet — even the ones the gate drops. From that we
// (a) surface each new remote IP for the owner to approve/deny, with reverse DNS
// and RDAP/whois on demand, and (b) meter bytes in/out per remote since start.
// Decisions persist in a kv resource (rules.go), byte counters are memory-only by
// design. People who asked to be told get a notification for each new
// destination, with the answer on it (asks.go).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// resolveTimeout bounds a reverse-DNS lookup so a slow/no-PTR address never
// leaves the UI showing "resolving…" indefinitely.
const resolveTimeout = 3 * time.Second

func lookupPTR(ip string) string {
	ctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
	defer cancel()
	if names, err := net.DefaultResolver.LookupAddr(ctx, ip); err == nil && len(names) > 0 {
		return strings.TrimSuffix(names[0], ".")
	}
	return ""
}

// stat accumulates what we know about one remote IP since the last restart.
type stat struct {
	FirstSeen time.Time
	LastSeen  time.Time
	BytesIn   int64    // internet → client
	BytesOut  int64    // client → internet
	Ports     []string // the ports asked for ("tcp/443"), in the order they were, at most 8
	Tries     int      // connections tried: a client's own port seen for the first time

	last  uint16       // the client's port of the newest try: its repeats aren't another
	links map[int]bool // the clients' links it was asked for on
}

// onFlow hears every packet on a client's link (gate_linux.go).
type onFlow func(link int, remote net.IP, inbound bool, n int, f flow)

type store interface {
	GetJSON(key string, v any) error
	PutJSON(key string, v any) error
}

type approver struct {
	mu       sync.Mutex
	approved map[string]bool  // decided: allowed out (persisted)
	denied   map[string]bool  // decided: blocked, stop prompting (persisted)
	seen     map[string]*stat // every trackable remote observed
	rdns     map[string]string
	rdnsWIP  map[string]bool
	names    map[string]string // ip → the name a client looked it up by (flows.go)
	until    map[string]int64  // approved for a while: its end, unix ms (rules.go)
	rules    map[string]rule   // what is noted beside a decision (rules.go)
	tell     map[string]bool   // who is told of a new destination (asks.go)
	fresh    []string          // new destinations not told of yet

	egress  string // our own egress iface (bx0), "" until found
	clients int    // number of client links we're gating

	storeMu sync.Mutex
	kv      store
	now     func() time.Time
	changed func()                            // what the views show changed (xbin.TileChanged)
	notify  func(xbin.UserNotification) error // xbin.NotifyUserWith
	resolve func(user, ref string)            // xbin.ResolveNotification: it is done (user "": for everyone)
	answers func(user string) bool            // whether user may answer now (xbin.AccessOf)
}

func newApprover(kv store) *approver {
	a := &approver{
		approved: map[string]bool{}, denied: map[string]bool{},
		seen: map[string]*stat{}, rdns: map[string]string{}, rdnsWIP: map[string]bool{}, names: map[string]string{},
		kv: kv, now: time.Now, changed: func() {}, notify: func(xbin.UserNotification) error { return nil }, resolve: func(string, string) {},
		answers: func(string) bool { return true },
	}
	a.load()
	return a
}

// onFlow records one observed packet and, for a brand-new undecided remote,
// kicks off a reverse-DNS lookup so the owner has a name to recognise it by.
func (a *approver) onFlow(link int, remote net.IP, inbound bool, n int, f flow) {
	if f.answer != nil {
		a.learn(f.answer)
	}
	if !trackable(remote) {
		return
	}
	ip := remote.String()
	now := a.now()
	a.mu.Lock()
	s := a.seen[ip]
	isNew := s == nil && !a.approved[ip] && !a.denied[ip]
	if s == nil {
		s = &stat{FirstSeen: now, links: map[int]bool{}}
		a.seen[ip] = s
		if a.rdns[ip] == "" && !a.rdnsWIP[ip] {
			a.rdnsWIP[ip] = true
			go a.lookupRDNS(ip)
		}
	}
	s.LastSeen = now
	if inbound {
		s.BytesIn += int64(n)
	} else {
		s.BytesOut += int64(n)
		s.links[link] = true
		if f.port != 0 {
			if p := service(f.proto, f.port); len(s.Ports) < 8 && !slices.Contains(s.Ports, p) {
				s.Ports = append(s.Ports, p)
			}
		}
		if f.opens && f.local != s.last {
			s.last = f.local
			s.Tries++
		}
	}
	a.mu.Unlock()
	if isNew {
		a.asked(ip)
	}
}

// learn takes the names out of a DNS answer. The table is bounded: past its
// size it starts again (a name comes back with the next lookup).
func (a *approver) learn(msg []byte) {
	name, ips := dnsNames(msg)
	if len(ips) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.names) > 5000 {
		a.names = map[string]string{}
	}
	for _, ip := range ips {
		a.names[ip] = strings.ToLower(name)
	}
}

func (a *approver) lookupRDNS(ip string) {
	name := lookupPTR(ip)
	a.mu.Lock()
	a.rdns[ip] = name
	delete(a.rdnsWIP, ip)
	a.mu.Unlock()
	a.changed()
}

// keysSorted returns a set's members, sorted (for persistence + the gate).
func keysSorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// --- JSON API (served to this tile's own frontend) ---------------------------

type ipView struct {
	IP        string `json:"ip"`
	RDNS      string `json:"rdns"`
	FirstSeen int64  `json:"firstSeen"` // unix ms
	LastSeen  int64  `json:"lastSeen"`
	BytesIn   int64  `json:"bytesIn"`
	BytesOut  int64  `json:"bytesOut"`

	Name  string   `json:"name,omitempty"`  // the name it was looked up by, or was when it was decided
	Ports []string `json:"ports,omitempty"` // the ports asked for ("tcp/443")
	Tries int      `json:"tries,omitempty"` // connections tried
	Tiles int      `json:"tiles,omitempty"` // how many of the clients asked for it
	Until int64    `json:"until,omitempty"` // approved until then (unix ms); absent: for good
	At    int64    `json:"at,omitempty"`    // when it was decided, and by whom
	By    string   `json:"by,omitempty"`
}

// view is ip as the API says it; s is nil when it wasn't seen since the start.
func (a *approver) view(ip string, s *stat) ipView {
	r := a.rules[ip]
	v := ipView{IP: ip, RDNS: a.rdns[ip], Name: a.names[ip], Until: a.until[ip], At: r.At, By: r.By}
	if v.Name == "" && r.Name != v.RDNS {
		v.Name = r.Name
	}
	if s != nil {
		v.FirstSeen, v.LastSeen, v.BytesIn, v.BytesOut = s.FirstSeen.UnixMilli(), s.LastSeen.UnixMilli(), s.BytesIn, s.BytesOut
		v.Ports, v.Tries, v.Tiles = slices.Clone(s.Ports), s.Tries, len(s.links)
	}
	return v
}

func (a *approver) handleState(w http.ResponseWriter, r *http.Request) {
	a.expire()
	a.mu.Lock()
	var pending, approved, denied []ipView
	for ip, s := range a.seen {
		v := a.view(ip, s)
		switch {
		case a.approved[ip]:
			approved = append(approved, v)
		case a.denied[ip]:
			denied = append(denied, v)
		default:
			pending = append(pending, v)
		}
	}
	// A decided IP we haven't seen traffic from yet still belongs in its list.
	for ip := range a.approved {
		if a.seen[ip] == nil {
			approved = append(approved, a.view(ip, nil))
		}
	}
	for ip := range a.denied {
		if a.seen[ip] == nil {
			denied = append(denied, a.view(ip, nil))
		}
	}
	clients, egress := a.clients, a.egress != ""
	tell := a.tell[xbin.Caller(r).User]
	a.mu.Unlock()

	sort.Slice(pending, func(i, j int) bool { return pending[i].FirstSeen < pending[j].FirstSeen })
	byRecent := func(v []ipView) func(i, j int) bool {
		return func(i, j int) bool {
			if v[i].LastSeen != v[j].LastSeen {
				return v[i].LastSeen > v[j].LastSeen
			}
			return v[i].IP < v[j].IP // the unseen ones, in one order
		}
	}
	sort.Slice(approved, byRecent(approved))
	sort.Slice(denied, byRecent(denied))

	_, _ = xbin.JSONETag(w, r, map[string]any{
		"pending": pending, "approved": approved, "denied": denied,
		"clients": clients, "egressReady": egress, "tell": tell, "mayDecide": mayDecide(r),
	})
}

// mayDecide reports whether r's person may answer. What is allowed is open to
// every tile bound here, so an answer is for those who may edit this tile;
// who may only open it looks on. A call of the tile's page has the tile's own
// role, whoever clicked, so the person's level is asked; another tile's has
// what it was granted, whoever it rides, so its role is too.
func mayDecide(r *http.Request) bool {
	c := xbin.Caller(r)
	return c.UserCanWrite() && xbin.RoleSatisfies(c.Role, "writer")
}

func (a *approver) handleDecision(cmd string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !mayDecide(r) {
			xbin.WriteError(w, http.StatusForbidden, "answering needs write access to this tile")
			return
		}
		var body struct {
			IP      string
			Seconds int64 // approve: for so long, then it asks again
			Asking  bool  // only while it still waits for an answer (a notification's button)
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.IP == "" {
			http.Error(w, `{"error":"need {ip}"}`, http.StatusBadRequest)
			return
		}
		if body.Asking {
			a.mu.Lock()
			done := a.approved[body.IP] || a.denied[body.IP]
			a.mu.Unlock()
			if done {
				http.Error(w, `{"error":"it was answered already"}`, http.StatusConflict)
				return
			}
		}
		lasts := time.Duration(max(-1, min(body.Seconds, int64(maxFor/time.Second)+1))) * time.Second
		if err := a.decide(body.IP, cmd, lasts, xbin.Caller(r).User); err != nil {
			http.Error(w, `{"error":`+jsonQuote(err.Error())+`}`, http.StatusBadRequest)
			return
		}
		xbin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

// handleDetail returns reverse DNS + a live RDAP (whois) lookup for one IP.
func (a *approver) handleDetail(w http.ResponseWriter, r *http.Request) {
	ip := r.URL.Query().Get("ip")
	if net.ParseIP(ip) == nil {
		http.Error(w, `{"error":"need ?ip="}`, http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	rdns := a.rdns[ip]
	a.mu.Unlock()
	if rdns == "" {
		rdns = lookupPTR(ip)
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"ip": ip, "rdns": rdns, "rdap": rdapLookup(ip)})
}

func (a *approver) handleStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"clients": a.clients, "egress": a.egress, "approved": len(a.approved)})
}

func main() {
	a := newApprover(xbin.KV(xbin.Resource("approvals")))
	a.changed = func() {
		go func() {
			ctx, stop := bye()
			defer stop()
			_ = xbin.TileChanged(ctx)
		}()
	}
	a.notify = func(n xbin.UserNotification) error {
		ctx, stop := bye()
		defer stop()
		return xbin.NotifyUserWith(ctx, n)
	}
	a.answers = func(user string) bool {
		ctx, stop := bye()
		defer stop()
		acc, err := xbin.AccessOf(ctx, user)
		return err == nil && acc.CanWrite()
	}
	a.resolve = func(user, ref string) {
		ctx, stop := bye()
		defer stop()
		_ = xbin.ResolveNotification(ctx, user, ref, xbin.NotificationResolved)
	}

	// Bring up the dataplane: find our links, enable forwarding, install the
	// default-deny gate, and load persisted approvals into it. Failures here are
	// logged but non-fatal — the control plane still runs so the owner sees state
	// (e.g. when running outside a sandbox, or before any client is bound).
	a.egress, a.clients = discoverLinks()
	if err := setupGate(a.egress); err != nil {
		logf("gate setup: %v", err)
	}
	if err := applyGate(a.egress, keysSorted(a.approved)); err != nil {
		logf("apply approvals: %v", err)
	}
	go sniffClients(a.onFlow)
	go func() {
		for range time.Tick(15 * time.Second) {
			a.expire()
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /state", a.handleState)
	mux.HandleFunc("POST /approve", a.handleDecision("approve"))
	mux.HandleFunc("POST /deny", a.handleDecision("deny"))
	mux.HandleFunc("POST /forget", a.handleDecision("forget"))
	mux.HandleFunc("PUT /tell", a.handleTell)
	mux.HandleFunc("GET /detail", a.handleDetail)
	mux.HandleFunc("GET /status", a.handleStatus)
	xbin.Serve(mux)
}

// jsonQuote JSON-quotes a string (small helper for inline error bodies).
func jsonQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func logf(format string, args ...any) { fmt.Printf("egress-approver: "+format+"\n", args...) }
