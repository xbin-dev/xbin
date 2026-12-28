package main

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type memKV struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (k *memKV) GetJSON(key string, v any) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if b, ok := k.m[key]; ok {
		return json.Unmarshal(b, v)
	}
	return xbin.ErrNotFound
}

func (k *memKV) PutJSON(key string, v any) error {
	b, err := json.Marshal(v)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[key] = b
	return err
}

func (k *memKV) list(key string) (out []string) { _ = k.GetJSON(key, &out); return out }

func fixture(kv *memKV) (*approver, *time.Time) {
	now := time.Unix(1_800_000_000, 0)
	a := newApprover(kv)
	a.now = func() time.Time { return now }
	return a, &now
}

// packet is an IPv4 packet with a transport header in front of payload.
func packet(proto byte, src, dst string, sport, dport uint16, flags byte, payload []byte) []byte {
	h := make([]byte, 20)
	if proto == protoUDP {
		h = h[:8]
	}
	binary.BigEndian.PutUint16(h[0:], sport)
	binary.BigEndian.PutUint16(h[2:], dport)
	if proto == protoTCP {
		h[13] = flags
	}
	return append(append(ipv4(proto, src, dst, 0), h...), payload...)
}

func q(name string) (out []byte) {
	for _, l := range strings.Split(name, ".") {
		out = append(append(out, byte(len(l))), l...)
	}
	return append(out, 0)
}

// answer is a DNS answer: name's CNAME to alias, then alias's addresses,
// every owner name a pointer to one written before.
func answer(name, alias string, ips ...string) []byte {
	m := []byte{1, 2, 0x81, 0x80, 0, 1, 0, byte(1 + len(ips)), 0, 0, 0, 0}
	m = append(append(m, q(name)...), 0, 1, 0, 1)
	al := q(alias)
	m = append(m, 0xc0, 12, 0, 5, 0, 1, 0, 0, 0, 60, 0, byte(len(al)))
	at := len(m)
	m = append(m, al...)
	for _, ip := range ips {
		m = append(m, 0xc0, byte(at), 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		m = append(m, net.ParseIP(ip).To4()...)
	}
	return m
}

func TestDNSNames(t *testing.T) {
	msg := answer("api.shop.example", "edge.cdn.example", "203.0.113.7", "203.0.113.8")
	name, ips := dnsNames(msg)
	if name != "api.shop.example" || !slices.Equal(ips, []string{"203.0.113.7", "203.0.113.8"}) {
		t.Fatalf("%q %v", name, ips)
	}
	for i := range msg { // cut anywhere: never a panic, never an address that isn't there
		if _, ips := dnsNames(msg[:i]); len(ips) > 1 {
			t.Fatalf("cut at %d: %v", i, ips)
		}
	}
	loop := append([]byte{1, 2, 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0}, 0xc0, 12, 0, 1, 0, 1)
	odd := answer("a b.example", "x.example", "203.0.113.7")
	query := slices.Clone(msg)
	query[2] = 1
	for what, m := range map[string][]byte{"a pointer to itself": loop, "a name with a space": odd, "a question": query} {
		if name, ips := dnsNames(m); name != "" || ips != nil {
			t.Errorf("%s: %q %v", what, name, ips)
		}
	}
}

func TestParseFlow(t *testing.T) {
	f := parseFlow(packet(protoTCP, "10.42.0.2", "203.0.113.7", 40001, 443, 0x02, nil), false)
	if f.port != 443 || f.local != 40001 || !f.opens || service(f.proto, f.port) != "tcp/443" {
		t.Fatalf("a SYN: %+v", f)
	}
	if f := parseFlow(packet(protoTCP, "203.0.113.7", "10.42.0.2", 443, 40001, 0x12, nil), true); f.port != 443 || f.opens {
		t.Fatalf("its answer: %+v", f)
	}
	dns := answer("a.example", "b.example", "203.0.113.7")
	if f := parseFlow(packet(protoUDP, "1.1.1.1", "10.42.0.2", 53, 5000, 0, dns), true); string(f.answer) != string(dns) {
		t.Fatalf("a resolver's answer: %+v", f)
	}
	if f := parseFlow(packet(protoUDP, "203.0.113.9", "10.42.0.2", 53, 5000, 0, dns), true); f.answer != nil {
		t.Fatal("any address may not name others")
	}
	if f := parseFlow(ipv4(protoTCP, "10.42.0.2", "203.0.113.7", 3), false); f.port != 0 {
		t.Fatalf("a runt: %+v", f)
	}
}

func see(a *approver, link int, ip string, sport, dport uint16) {
	p := packet(protoTCP, "10.42.0.2", ip, sport, dport, 0x02, nil)
	a.onFlow(link, net.ParseIP(ip).To4(), false, len(p), parseFlow(p, false))
}

func state(t *testing.T, a *approver, user string) (out struct {
	Pending, Approved, Denied []ipView
	Tell, MayDecide           bool
}) {
	t.Helper()
	r := as(httptest.NewRequest("GET", "/state", nil), user)
	w := httptest.NewRecorder()
	a.handleState(w, r)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("state: %d %s", w.Code, w.Body)
	}
	return out
}

// as makes r what xbind sends for the tile's page open in front of user:
// "alice" may edit the tile, "bob:read" may open it.
func as(r *http.Request, user string) *http.Request {
	name, level, _ := strings.Cut(user, ":")
	r.Header.Set("X-XBin-Role", "admin") // (the page is admin of its own tile, whoever looks at it)
	if name != "" {
		r.Header.Set("X-XBin-User", name)
		r.Header.Set("X-XBin-User-Level", cmp.Or(level, "write"))
	}
	return r
}

func post(a *approver, h http.HandlerFunc, user, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h(w, as(httptest.NewRequest("POST", "/", strings.NewReader(body)), user))
	return w
}

// An answer is for who may edit the tile: anyone else sees what asks, and
// changes nothing — by the page, by a notification's button, through a tile
// that acts for somebody.
func TestWhoAnswers(t *testing.T) {
	a, _ := fixture(&memKV{m: map[string][]byte{}})
	see(a, 1, "203.0.113.7", 1, 443)
	const one = `{"ip":"203.0.113.7","asking":true}`
	still := func(when string) {
		t.Helper()
		if s := state(t, a, "bob:read"); len(s.Pending) != 1 || len(s.Approved)+len(s.Denied) != 0 || s.MayDecide {
			t.Fatalf("%s: %+v", when, s)
		}
	}
	for _, cmd := range []string{"approve", "deny", "forget"} {
		if w := post(a, a.handleDecision(cmd), "bob:read", one); w.Code != 403 || !strings.Contains(w.Body.String(), "write access") {
			t.Fatalf("%s by a reader: %d %s", cmd, w.Code, w.Body)
		}
		still(cmd)
	}
	for name, set := range map[string]func(http.Header){
		"a tile that may read here, for somebody who may edit": func(h http.Header) { h.Set("X-XBin-Role", "reader") },
		"a tile with no role here":                             func(h http.Header) { h.Del("X-XBin-Role") },
		"somebody whose level nobody says":                     func(h http.Header) { h.Del("X-XBin-User-Level") },
		"an admin looking through somebody's eyes":             func(h http.Header) { h.Set("X-XBin-Preview", "1") },
	} {
		r := as(httptest.NewRequest("POST", "/", strings.NewReader(one)), "alice")
		set(r.Header)
		w := httptest.NewRecorder()
		if a.handleDecision("approve")(w, r); w.Code != 403 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
		still(name)
	}
	if w := post(a, a.handleTell, "bob:read", `{"on":true}`); w.Code != 403 || state(t, a, "bob:read").Tell {
		t.Fatalf("asked on the phone what isn't theirs to answer: %d", w.Code)
	}
	if w := post(a, a.handleTell, "bob:read", `{"on":false}`); w.Code != 200 {
		t.Fatalf("off is always theirs: %d", w.Code)
	}
	for _, who := range []string{"alice", "carol:terminal", ""} { // ("": the workspace itself, with no person behind it)
		if w := post(a, a.handleDecision("approve"), who, `{"ip":"203.0.113.7"}`); w.Code != 200 || !state(t, a, who).MayDecide {
			t.Fatalf("%q: %d %s", who, w.Code, w.Body)
		}
		if w := post(a, a.handleDecision("forget"), who, `{"ip":"203.0.113.7"}`); w.Code != 200 {
			t.Fatalf("%q takes it back: %d", who, w.Code)
		}
	}
	// who may no longer edit the tile is no longer asked
	var sent []string
	a.notify = func(n xbin.UserNotification) error { sent = append(sent, n.User); return nil }
	for _, u := range []string{"alice", "carol"} {
		if w := post(a, a.handleTell, u, `{"on":true}`); w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	a.answers = func(u string) bool { return u != "carol" }
	see(a, 1, "203.0.113.9", 2, 443)
	a.tellAll()
	if !slices.Equal(sent, []string{"alice"}) {
		t.Fatalf("asked: %v", sent)
	}
}

// What is said of a destination: the name it was looked up by, the ports,
// how often and by how many tiles.
func TestWhatIsKnown(t *testing.T) {
	a, _ := fixture(&memKV{m: map[string][]byte{}})
	a.rdns["203.0.113.7"] = "server-7.cdn.example"
	a.learn(answer("API.shop.example", "edge.cdn.example", "203.0.113.7"))
	see(a, 1, "203.0.113.7", 40001, 443)
	see(a, 1, "203.0.113.7", 40001, 443) // the same connection, tried again by TCP
	see(a, 2, "203.0.113.7", 40002, 8443)
	v := state(t, a, "").Pending
	if len(v) != 1 || v[0].Name != "api.shop.example" || v[0].RDNS != "server-7.cdn.example" || v[0].Tries != 2 || v[0].Tiles != 2 || !slices.Equal(v[0].Ports, []string{"tcp/443", "tcp/8443"}) {
		t.Fatalf("%+v", v)
	}
}

// An approval for an hour ends by itself and asks again; it is never in the
// list an older version of the tile would keep for good. What was decided is
// there after a restart, with its name, who and when.
func TestApproveForAWhile(t *testing.T) {
	kv := &memKV{m: map[string][]byte{}}
	a, now := fixture(kv)
	a.learn(answer("api.shop.example", "x.example", "203.0.113.7"))
	see(a, 1, "203.0.113.7", 40001, 443)
	if w := post(a, a.handleDecision("approve"), "alice", `{"ip":"203.0.113.7","seconds":3600}`); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if w := post(a, a.handleDecision("deny"), "alice", `{"ip":"203.0.113.9"}`); w.Code != 200 {
		t.Fatalf("deny: %d", w.Code)
	}
	a.store() // what the request left to do
	if got := kv.list("approved"); len(got) != 0 {
		t.Fatalf("kept for good: %v", got)
	}
	b := newApprover(kv) // real time: 1.8e9 is in its future, so the hour hasn't passed
	b.now = a.now
	s := state(t, b, "")
	if len(s.Approved) != 1 || s.Approved[0].Name != "api.shop.example" || s.Approved[0].By != "alice" || s.Approved[0].At != now.UnixMilli() ||
		s.Approved[0].Until != now.Add(time.Hour).UnixMilli() || len(s.Denied) != 1 {
		t.Fatalf("after a restart: %+v", s)
	}
	*now = now.Add(59 * time.Minute)
	if a.expire() {
		t.Fatal("ended early")
	}
	*now = now.Add(2 * time.Minute)
	if s := state(t, a, ""); len(s.Approved) != 0 || len(s.Pending) != 0 {
		t.Fatalf("after the hour: %+v", s)
	}
	see(a, 1, "203.0.113.7", 40009, 443)
	if s := state(t, a, ""); len(s.Pending) != 1 {
		t.Fatalf("it asks again: %+v", s)
	}
	for _, body := range []string{`{"ip":"x"}`, `{"ip":"2606:4700::1111"}`, `{"ip":"1.2.3.4","seconds":-5}`, `{"ip":"1.2.3.4","seconds":99999999999999}`, `{}`} {
		if w := post(a, a.handleDecision("approve"), "", body); w.Code != 400 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
}

// Who asked to be told is told, with the answer on it and everything it
// allows in its words; many at once are one; an answered one is taken back.
func TestAsks(t *testing.T) {
	a, _ := fixture(&memKV{m: map[string][]byte{}})
	var sent []xbin.UserNotification
	var back []string
	var mu sync.Mutex
	a.notify = func(n xbin.UserNotification) error { sent = append(sent, n); return nil }
	a.resolve = func(user, ref string) { mu.Lock(); back = append(back, user+ref); mu.Unlock() }
	took := func(ref string) bool { mu.Lock(); defer mu.Unlock(); return slices.Contains(back, ref) }
	see(a, 1, "203.0.113.1", 1, 443)
	if len(a.fresh) != 0 {
		t.Fatal("nobody asked to be told")
	}
	if w := post(a, a.handleTell, "", `{"on":true}`); w.Code != 403 {
		t.Fatalf("no person: %d", w.Code)
	}
	if w := post(a, a.handleTell, "alice", `{"on":true}`); w.Code != 200 || !state(t, a, "alice").Tell || state(t, a, "bob").Tell {
		t.Fatalf("tell: %d", w.Code)
	}
	a.learn(answer("api.shop.example", "x.example", "203.0.113.7"))
	see(a, 1, "203.0.113.7", 2, 443)
	a.mu.Lock()
	a.rdns["203.0.113.8"] = "github.com" // what any address's owner may write
	a.mu.Unlock()
	see(a, 1, "203.0.113.8", 3, 22)
	a.tellAll()
	if len(sent) != 2 || sent[0].User != "alice" || sent[0].Title != "Allow api.shop.example?" || sent[0].Body != "All traffic to 203.0.113.7, asked for HTTPS" || len(sent[0].Actions) != 3 {
		t.Fatalf("%+v", sent)
	}
	if n := sent[1]; n.Title != "Allow 203.0.113.8?" || n.Body != "All traffic to it, asked for SSH. It calls itself github.com" {
		t.Fatalf("a name nobody looked up: %+v", n)
	}
	for _, act := range sent[0].Actions { // what lets traffic out isn't a passer-by's to press
		if act.Unlock != (act.ID != "block") || act.Unlock != (act.Path == "/approve") {
			t.Fatalf("asks for the phone to be unlocked: %+v", act)
		}
	}
	// its button, twice: the second time it says that it was answered
	body, _ := json.Marshal(sent[0].Actions[1].Body)
	if w := post(a, a.handleDecision("approve"), "alice", string(body)); w.Code != 200 {
		t.Fatalf("the button: %d %s", w.Code, w.Body)
	}
	if w := post(a, a.handleDecision("deny"), "alice", string(body)); w.Code != 409 {
		t.Fatalf("pressed again: %d", w.Code)
	}
	a.answered("203.0.113.7")
	mu.Lock()
	if !slices.Contains(back, "ask-203.0.113.7") || slices.Contains(back, "asks") {
		t.Fatalf("taken back: %v", back)
	}
	mu.Unlock()
	sent = nil
	for i := range 6 {
		see(a, 1, "203.0.113."+string(rune('2'+i)), uint16(10+i), 443)
	}
	a.tellAll()
	if len(sent) != 1 || len(sent[0].Actions) != 0 || !strings.HasPrefix(sent[0].Title, "5 destinations") || !sent[0].Needs || sent[0].Level != "" {
		t.Fatalf("many: %+v", sent)
	}
	// alice wants to be told no more: what waits is off her screens (D438) — and an answer still ends it for whoever was told
	if w := post(a, a.handleTell, "alice", `{"on":false}`); w.Code != 200 {
		t.Fatalf("off: %d", w.Code)
	}
	for deadline := time.Now().Add(5 * time.Second); !took("aliceask-203.0.113.2") || !took("aliceasks"); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("off, and still in front of her: %v", back)
		}
	}
	for _, ip := range a.waiting() {
		if err := a.decide(ip, "approve", 0, "bob"); err != nil {
			t.Fatal(err)
		}
		a.answered(ip)
	}
	if !took("ask-203.0.113.2") || !took("asks") {
		t.Fatalf("answered with nobody told of new ones: %v", back)
	}
}

// covers D438 — an address answered while its question is on its way, and a
// person who wants to be told no more meanwhile: it is over after it was told,
// or it would stand for good.
func TestAnsweredAsItIsAsked(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(a *approver)
		want string
	}{
		{"answered", func(a *approver) {
			a.mu.Lock()
			a.approved["203.0.113.7"] = true
			a.mu.Unlock()
			a.answered("203.0.113.7")
		}, "-ask-203.0.113.7"},
		{"told no more", func(a *approver) { a.mu.Lock(); delete(a.tell, "alice"); a.mu.Unlock(); a.untell("alice") }, "-aliceask-203.0.113.7"},
		{"neither", func(*approver) {}, "+ask-203.0.113.7"},
	} {
		a, _ := fixture(&memKV{m: map[string][]byte{}})
		var did []string
		a.notify = func(n xbin.UserNotification) error { c.do(a); did = append(did, "+"+n.CollapseID); return nil }
		a.resolve = func(user, ref string) { did = append(did, "-"+user+ref) }
		if w := post(a, a.handleTell, "alice", `{"on":true}`); w.Code != 200 {
			t.Fatal(w.Code)
		}
		see(a, 1, "203.0.113.7", 2, 443)
		a.tellAll()
		last := ""
		for _, d := range did {
			if strings.HasSuffix(d, "ask-203.0.113.7") {
				last = d
			}
		}
		if last != c.want {
			t.Fatalf("%s: %q", c.name, did)
		}
	}
}
