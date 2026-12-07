package broker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/users"
)

// signInSealer seals by reversing the bytes under a tag of the label.
type signInSealer struct{ sealed bool }

func (f *signInSealer) Initialized() bool { return true }
func (f *signInSealer) Sealed() bool      { return f.sealed }
func (f *signInSealer) EncryptFor(label string, pt []byte) ([]byte, error) {
	out := []byte(label + ":")
	for i := len(pt) - 1; i >= 0; i-- {
		out = append(out, pt[i]^0x5a)
	}
	return out, nil
}
func (f *signInSealer) DecryptFor(label string, blob []byte) ([]byte, error) {
	rest, ok := bytes.CutPrefix(blob, []byte(label+":"))
	if !ok {
		return nil, errors.New("another label")
	}
	out := make([]byte, 0, len(rest))
	for i := len(rest) - 1; i >= 0; i-- {
		out = append(out, rest[i]^0x5a)
	}
	return out, nil
}

// fakeKeys makes keys without dialing: what gitsrc.Remote.NewKey answers.
type fakeKeys struct {
	mu    sync.Mutex
	made  []string // the addresses keys were made for
	scans []string
	now   gitsrc.HostKeys // what the host presents now
}

const fakePrivate = "-----BEGIN OPENSSH PRIVATE KEY-----\nPRIVATEKEYMATERIAL\n-----END OPENSSH PRIVATE KEY-----\n"

func (k *fakeKeys) NewKey(_ context.Context, sshURL, typ string) (*gitsrc.MadeKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.made = append(k.made, sshURL)
	d, _ := gitsrc.Dialed(sshURL)
	return &gitsrc.MadeKey{Type: gitsrc.KeyRSA, Why: d.Host + " does not accept post-quantum keys yet", Private: []byte(fakePrivate),
		Public: "ssh-rsa " + sshBlob("ssh-rsa", 64, 3) + " xbin-import", Fingerprint: "SHA256:key",
		Host: gitsrc.HostKeys{Keys: []gitsrc.HostKey{{Type: "ssh-ed25519", Fingerprint: "SHA256:host1"}}, KnownHosts: []byte(knownName(d.Host) + " ssh-ed25519 " + sshBlob("ssh-ed25519", 32, 1) + "\n")}}, nil
}

// sshBlob is a well-formed ssh public key blob of type typ, base64: n bytes
// of b after the type.
func sshBlob(typ string, n int, b byte) string {
	blob := binary.BigEndian.AppendUint32(nil, uint32(len(typ)))
	blob = append(blob, typ...)
	blob = binary.BigEndian.AppendUint32(blob, uint32(n))
	for i := 0; i < n; i++ {
		blob = append(blob, b)
	}
	return base64.StdEncoding.EncodeToString(blob)
}

// knownName is how known_hosts names host[:port].
func knownName(host string) string {
	if h, p, err := net.SplitHostPort(host); err == nil {
		return "[" + h + "]:" + p
	}
	return host
}

func (k *fakeKeys) ScanHostKeys(_ context.Context, sshURL string) (gitsrc.HostKeys, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.scans = append(k.scans, sshURL)
	return k.now, nil
}

// scopedSource is the fixture's source, noting which sign-in each of its
// runs would get from the store — the question gitsrc asks where git starts.
type scopedSource struct {
	ImportSource
	store *gitauth.Store
	mu    sync.Mutex
	used  []string // "<op> <sign-in id or ->"
}

func (s *scopedSource) note(ctx context.Context, op, url string) {
	a, id, err := s.store.Use(gitsrc.ScopeOf(ctx), url)
	if a == nil || err != nil {
		id = "-"
	}
	s.mu.Lock()
	s.used = append(s.used, op+" "+id)
	s.mu.Unlock()
}

func (s *scopedSource) Resolve(ctx context.Context, text, ref string) (gitsrc.Resolved, error) {
	res, err := s.ImportSource.Resolve(ctx, text, ref)
	if err == nil {
		s.note(ctx, "resolve", res.Source.URL)
	}
	return res, err
}

func (s *scopedSource) Fetch(ctx context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (gitsrc.Fetched, error) {
	s.note(ctx, "fetch", src.URL)
	return s.ImportSource.Fetch(ctx, st, src, commit)
}

func (s *scopedSource) runs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.used...)
}

type signInFx struct {
	b      *Broker
	st     *users.Store
	store  *gitauth.Store
	vault  *signInSealer
	keys   *fakeKeys
	src    *scopedSource
	dp     *deployments.Plane
	events <-chan events.Event
}

func newSignInFx(t *testing.T) *signInFx {
	t.Helper()
	b, st, dp, _ := importFx(t)
	if _, err := st.Upsert(users.User{ID: "wendy", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	v := &signInSealer{}
	// a tile's sign-in lives while its tile has an import, as boot wires it
	store := gitauth.New(gitauth.Options{Dir: b.Reg.Root + "/data/imports", Vault: v,
		Imported: func(tile string) bool { _, ok := dp.ImportOf(tile); return ok || b.ImportAttaching(tile) }})
	keys := &fakeKeys{}
	b.ImportSignIns, b.ImportKeys = store, keys
	src := &scopedSource{ImportSource: b.ImportSource, store: store}
	b.ImportSource = src
	dp.ImportGone = func(tile string) { store.TileGone(tile, "the tile's import ended") } // as boot wires it
	ch, cancel := b.Hub.Subscribe(func(e events.Event) bool { return e.Type == "imports" })
	t.Cleanup(cancel)
	return &signInFx{b: b, st: st, store: store, vault: v, keys: keys, src: src, dp: dp, events: ch}
}

const routeSecret = "route-test-secret-0123456789-not-a-real-token"

func (x *signInFx) do(t *testing.T, h http.HandlerFunc, p auth.Principal, method, target, body string, path map[string]string) (int, map[string]any, string) {
	t.Helper()
	w := call(t, h, p, method, target, body, path)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Body.String()
}

func (x *signInFx) drained() string {
	var b strings.Builder
	for {
		select {
		case e := <-x.events:
			raw, _ := json.Marshal(e)
			b.Write(raw)
			b.WriteByte('\n')
		default:
			return b.String()
		}
	}
}

// covers D296 — who may make, read and remove a sign-in, by scope; never a
// tile's credential, a person's workspace agent or a read-only session.
func TestSignInRoutesWhoMay(t *testing.T) {
	x := newSignInFx(t)
	admin := auth.Principal{Owner: true}
	mallory := principalFor(t, x.st, "mallory")
	wendy := principalFor(t, x.st, "wendy")
	token := `{"kind":"token","scope":"workspace","host":"git.example","prefix":"acme","username":"ana","secret":"` + routeSecret + `"}`

	if code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins", token, nil); code != 403 {
		t.Errorf("a member made a workspace sign-in: %d %v", code, out)
	}
	code, out, _ := x.do(t, x.b.apiSignInsMake, admin, "POST", "/imports/signins", token, nil)
	if code != 201 {
		t.Fatalf("an admin's workspace sign-in: %d %v", code, out)
	}
	ws := out["signin"].(map[string]any)
	if ws["scope"] != "workspace" || ws["host"] != "git.example" || ws["prefix"] != "acme" || ws["username"] != "ana" || ws["kind"] != "token" {
		t.Errorf("answer: %v", ws)
	}
	draft := `{"kind":"token","scope":"draft","source":"` + srcStatic + `","secret":"` + routeSecret + `"}`
	code, out, _ = x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins", draft, nil)
	if code != 201 {
		t.Fatalf("a member's draft: %d %v", code, out)
	}
	md := out["signin"].(map[string]any)
	if md["scope"] != "draft" || md["host"] != "example.com" || md["maker"] != "user:mallory" || md["expiresAt"] == nil {
		t.Errorf("draft: %v", md)
	}

	list := func(p auth.Principal, q string) []string {
		code, out, _ := x.do(t, x.b.apiSignInsList, p, "GET", "/imports/signins"+q, "", nil)
		if code != 200 {
			return []string{"status " + http.StatusText(code)}
		}
		var ids []string
		for _, s := range out["signins"].([]any) {
			ids = append(ids, s.(map[string]any)["id"].(string))
		}
		return ids
	}
	if got := list(admin, ""); len(got) != 1 || got[0] != ws["id"] {
		t.Errorf("the admin's list: %v", got)
	}
	if got := list(mallory, ""); len(got) != 1 || got[0] != md["id"] {
		t.Errorf("mallory's list: %v", got)
	}
	if got := list(wendy, ""); len(got) != 0 {
		t.Errorf("wendy sees: %v", got)
	}

	// another's draft is no sign-in of hers: 404 alike
	del := func(p auth.Principal, id string) int {
		code, _, _ := x.do(t, x.b.apiSignInsRemove, p, "DELETE", "/imports/signins/"+id, "", map[string]string{"id": id})
		return code
	}
	if c := del(wendy, md["id"].(string)); c != 404 {
		t.Errorf("wendy removed mallory's draft: %d", c)
	}
	if c := del(mallory, ws["id"].(string)); c != 404 {
		t.Errorf("a member removed a workspace sign-in: %d", c)
	}
	if c := del(mallory, md["id"].(string)); c != 200 {
		t.Errorf("mallory's own draft: %d", c)
	}

	// never a tile's credential, an agent, a read-only session
	tileTerm := auth.Principal{Component: keyAttack, UserID: "mallory", User: mallory.User, Access: mallory.Access, Via: "terminal"}
	agent := mallory
	agent.Agent, agent.Via = "agent-1", "delegate"
	viewAs := mallory
	viewAs.Impersonator = "user:admin"
	for name, p := range map[string]auth.Principal{"a tile's terminal": tileTerm, "a workspace agent": agent} {
		if code, _, _ := x.do(t, x.b.apiSignInsList, p, "GET", "/imports/signins", "", nil); code != 403 {
			t.Errorf("%s listed: %d", name, code)
		}
		if code, _, _ := x.do(t, x.b.apiSignInsMake, p, "POST", "/imports/signins", draft, nil); code != 403 {
			t.Errorf("%s made one: %d", name, code)
		}
	}
	if code, _, _ := x.do(t, x.b.apiSignInsMake, viewAs, "POST", "/imports/signins", draft, nil); code != 403 {
		t.Errorf("a read-only session made one: %d", code)
	}
	// an admin viewing as someone: the read-only refusal is the one gate
	// in the way of a workspace sign-in made or removed (the review of
	// 2026-12-07: a draft's case is refused earlier by mayImport, so it
	// proved nothing of this one)
	if _, err := x.st.Upsert(users.User{ID: "ada", Role: users.RoleAdmin}, "password"); err != nil {
		t.Fatal(err)
	}
	adminViewing := principalFor(t, x.st, "ada")
	adminViewing.Impersonator = "user:mallory"
	if code, out, _ := x.do(t, x.b.apiSignInsMake, adminViewing, "POST", "/imports/signins", token, nil); code != 403 || !strings.Contains(fmt.Sprint(out["error"]), "read-only") {
		t.Errorf("a read-only admin session made a workspace sign-in: %d %v", code, out)
	}
	if code, out, _ := x.do(t, x.b.apiSignInsRemove, adminViewing, "DELETE", "/imports/signins/"+ws["id"].(string), "", map[string]string{"id": ws["id"].(string)}); code != 403 || !strings.Contains(fmt.Sprint(out["error"]), "read-only") {
		t.Errorf("a read-only admin session removed a workspace sign-in: %d %v", code, out)
	}
	if got := list(admin, ""); len(got) != 1 || got[0] != ws["id"] {
		t.Errorf("the workspace sign-in after a read-only session's removal: %v", got)
	}

	// the body's shape
	for name, tc := range map[string]struct {
		target, body string
		code         int
		refusal      string
	}{
		"a secret in the address": {"/imports/signins?secret=" + routeSecret, draft, 400, "secret-in-address"},
		"a token in the address":  {"/imports/signins?token=x", draft, 400, "secret-in-address"},
		"over 16 KiB":             {"/imports/signins", `{"kind":"token","scope":"draft","source":"` + srcStatic + `","secret":"` + strings.Repeat("x", 17<<10) + `"}`, 413, "too-large"},
		"plain http":              {"/imports/signins", `{"kind":"token","scope":"draft","source":"http://git.example/acme/x.git","secret":"x"}`, 400, "insecure"},
		"a token for ssh":         {"/imports/signins", `{"kind":"token","scope":"draft","source":"git@git.example:acme/x.git","secret":"x"}`, 400, "kind"},
		"an ssh key with secret":  {"/imports/signins", `{"kind":"ssh","scope":"draft","source":"git@git.example:acme/x.git","secret":"x"}`, 400, "invalid"},
		"no secret":               {"/imports/signins", `{"kind":"token","scope":"draft","source":"` + srcStatic + `"}`, 400, "invalid"},
		"two lines":               {"/imports/signins", `{"kind":"token","scope":"draft","source":"` + srcStatic + `","secret":"a\nb"}`, 400, "invalid"},
		"an unknown field":        {"/imports/signins", `{"kind":"token","scope":"draft","source":"` + srcStatic + `","secret":"x","password":"y"}`, 400, "invalid"},
	} {
		code, out, body := x.do(t, x.b.apiSignInsMake, mallory, "POST", tc.target, tc.body, nil)
		if code != tc.code || out["refusal"] != tc.refusal {
			t.Errorf("%s: %d %v", name, code, out)
		}
		if strings.Contains(body, routeSecret) {
			t.Errorf("%s: the refusal quotes the secret: %s", name, body)
		}
	}
	if got := list(mallory, ""); len(got) != 0 {
		t.Errorf("a refused request kept something: %v", got)
	}
}

// covers D296 — the secret is in no answer, event or log line; the vault's
// states: lists work while sealed, making is refused.
func TestSignInSecretStaysIn(t *testing.T) {
	var logs bytes.Buffer
	var mu sync.Mutex
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedBuf{&logs, &mu}, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	var bodies []string
	code, out, body := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"draft","source":"`+srcStatic+`","secret":"`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	bodies = append(bodies, body)
	id := out["signin"].(map[string]any)["id"].(string)
	code, out, body = x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","signin":"`+id+`"}`, nil)
	if code != 200 {
		t.Fatalf("import with the sign-in: %d %v", code, out)
	}
	mallory = principalFor(t, x.st, "mallory") // the tile is hers now
	bodies = append(bodies, body)
	_, _, body = x.do(t, x.b.apiSignInsList, mallory, "GET", "/imports/signins?tile=apps/cal", "", nil)
	bodies = append(bodies, body)
	_, _, body = x.do(t, x.b.apiImportsList, mallory, "GET", "/imports?tile=apps/cal", "", nil)
	bodies = append(bodies, body)
	mu.Lock()
	all := strings.Join(bodies, "\n") + x.drained() + logs.String()
	mu.Unlock()
	for _, leak := range []string{routeSecret, "ROUTE-SECRET"} {
		if strings.Contains(all, leak) {
			t.Fatalf("the secret left the store: %s", all)
		}
	}
	if !strings.Contains(logs.String(), "imports.signin.make") || !strings.Contains(logs.String(), "imports.signin.use") ||
		!strings.Contains(logs.String(), "imports.signin.attach") {
		t.Errorf("the audit log misses a step: %s", logs.String())
	}

	x.vault.sealed = true
	code, out, _ = x.do(t, x.b.apiSignInsList, mallory, "GET", "/imports/signins?tile=apps/cal", "", nil)
	if code != 200 || out["vault"] != "sealed" || len(out["signins"].([]any)) != 1 {
		t.Errorf("a list while sealed: %d %v", code, out)
	}
	code, out, _ = x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"draft","source":"`+srcStatic+`","secret":"x"}`, nil)
	if code != 503 || out["refusal"] != "vault-sealed" {
		t.Errorf("make while sealed: %d %v", code, out)
	}
	code, out, _ = x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"ssh","scope":"draft","source":"git@git.example:acme/x.git"}`, nil)
	if code != 503 || len(x.keys.made) != 0 {
		t.Errorf("an ssh key while sealed: %d %v (made %v)", code, out, x.keys.made)
	}
}

type lockedBuf struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (w lockedBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// covers D296 — a draft named on POST /imports is what its runs use, and
// becomes the tile's; the tile's item names it; stopping following drops
// it; a draft is its maker's alone, and never one for another host.
func TestSignInDraftBecomesTheTiles(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	wendy := principalFor(t, x.st, "wendy")
	code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"draft","source":"`+srcStatic+`","username":"ana","secret":"`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	other, _ := x.store.MakeToken(gitauth.NewSignIn{Scope: gitauth.ScopeDraft, Maker: "user:mallory", Host: "elsewhere.example"}, []byte("x"))

	if code, out, _ := x.do(t, x.b.apiImportsResolve, wendy, "GET", "/imports/resolve?source="+srcStatic+"&signin="+id, "", nil); code != 404 || out["refusal"] != "signin" {
		t.Errorf("wendy named mallory's draft: %d %v", code, out)
	}
	if code, out, _ := x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","signin":"`+other.ID+`"}`, nil); code != 400 || out["refusal"] != "signin" {
		t.Errorf("a draft for another host: %d %v", code, out)
	}
	before := len(x.src.runs())
	code, out, _ = x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","signin":"`+id+`"}`, nil)
	if code != 200 {
		t.Fatalf("import: %d %v", code, out)
	}
	mallory = principalFor(t, x.st, "mallory") // as her next request has it: the tile is hers now
	runs := x.src.runs()[before:]
	if len(runs) < 2 || runs[0] != "resolve "+id || runs[len(runs)-1] != "fetch "+id {
		t.Errorf("the import's runs used %v, want the draft %s", runs, id)
	}
	sg, ok := x.store.Get(id)
	if !ok || sg.Scope != gitauth.ScopeTile || sg.Tile != "apps/cal" {
		t.Fatalf("after the import: %+v %v", sg, ok)
	}
	// the event reaches the tile's writers: the sign-in's kind and scope,
	// never its id or user name (the review of 2026-12-07)
	if ev := x.drained(); !strings.Contains(ev, `"op":"signin"`) || !strings.Contains(ev, `"signin":{"kind":"token","scope":"tile"}`) ||
		strings.Contains(ev, id) || strings.Contains(ev, `"ana"`) {
		t.Errorf("the imports event for the tile's sign-in: %s", ev)
	}
	code, out, body := x.do(t, x.b.apiImportsList, mallory, "GET", "/imports?tile=apps/cal", "", nil)
	items, _ := out["items"].([]any)
	if code != 200 || len(items) != 1 {
		t.Fatalf("GET /imports?tile=apps/cal: %d %s", code, body)
	}
	item := items[0].(map[string]any)
	if s, _ := item["signin"].(map[string]any); s == nil || s["id"] != id || s["scope"] != "tile" || s["username"] != "ana" {
		t.Errorf("the item's signin: %v", item["signin"])
	}

	// a tile's sign-in: who may change its settings; a new token takes the old one's place
	if code, _, _ := x.do(t, x.b.apiSignInsMake, wendy, "POST", "/imports/signins",
		`{"kind":"token","scope":"tile","tile":"apps/cal","secret":"x"}`, nil); code != 403 && code != 404 {
		t.Errorf("wendy made apps/cal's sign-in: %d", code)
	}
	code, out, _ = x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"tile","tile":"apps/cal","username":"ana","secret":"new-`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("replacing the token: %d %v", code, out)
	}
	if _, ok := x.store.Get(id); ok {
		t.Error("the old token stayed beside the new one")
	}
	if l, _ := x.store.List(gitauth.Filter{Tile: "apps/cal"}); len(l) != 1 {
		t.Errorf("apps/cal's sign-ins: %v", l)
	}

	// stop following (the plane's act behind POST /imports/detach): the
	// tile's sign-in goes with the import
	if err := x.dp.DetachImport(context.Background(), "apps/cal", "user:mallory"); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if l, _ := x.store.List(gitauth.Filter{Tile: "apps/cal"}); len(l) != 0 {
		t.Errorf("after stop following: %v", l)
	}
}

// covers D296 — an ssh key is made under the dial gate and answers its public
// half and the host's keys; a host key is looked at, then trusted by name.
func TestSignInKeyAndHostKey(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	code, out, body := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"ssh","scope":"draft","source":"git@git.example:acme/tiles.git"}`, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	sg := out["signin"].(map[string]any)
	if sg["publicKey"] == nil || sg["keyType"] != "rsa4096" || sg["why"] != "git.example does not accept post-quantum keys yet" ||
		strings.Contains(body, "PRIVATEKEYMATERIAL") || len(x.keys.made) != 1 || x.keys.made[0] != "git@git.example:acme/tiles.git" {
		t.Errorf("answer: %s (made %v)", body, x.keys.made)
	}
	id := sg["id"].(string)
	now := "git.example ssh-ed25519 " + sshBlob("ssh-ed25519", 32, 2) + "\n"
	x.keys.now = gitsrc.HostKeys{Keys: []gitsrc.HostKey{{Type: "ssh-ed25519", Fingerprint: "SHA256:host2"}}, KnownHosts: []byte(now)}
	hk := func(body string) (int, map[string]any) {
		code, out, _ := x.do(t, x.b.apiSignInsHostKey, mallory, "POST", "/imports/signins/"+id+"/hostkey", body, map[string]string{"id": id})
		return code, out
	}
	code, out = hk(`{}`)
	if code != 200 || out["same"] != false || len(out["now"].([]any)) != 1 {
		t.Fatalf("look: %d %v", code, out)
	}
	if code, out = hk(`{"fingerprints":["SHA256:other"]}`); code != 409 || out["refusal"] != "moved" {
		t.Errorf("other fingerprints: %d %v", code, out)
	}
	if code, out = hk(`{"fingerprints":["SHA256:host2"]}`); code != 200 {
		t.Fatalf("trust: %d %v", code, out)
	}
	if string(x.store.KnownHosts(id)) != now {
		t.Errorf("trusted now: %q", x.store.KnownHosts(id))
	}
}

// covers D296 — a failed look-up says a sign-in could help, or which one
// the host refused, and a host key that changed has its own word.
func TestSignInErrorFields(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	for name, tc := range map[string]struct {
		err     error
		status  int
		refusal string
		field   string
	}{
		"needs one": {&gitsrc.Error{Kind: gitsrc.ErrUnreachable, Msg: "https://example.com/acme/cal can't be read.",
			NeedsSignIn: &gitsrc.NeedsSignIn{Host: "example.com", Prefix: "acme/cal", Kinds: []string{"token"}}}, 502, "unreachable", "needsSignIn"},
		"refused": {&gitsrc.Error{Kind: gitsrc.ErrUnreachable, Msg: "example.com refused the token sign-in of ana.",
			SignIn: &gitsrc.Ref{ID: "sg_0123456789ab", Kind: "token", Username: "ana"}}, 502, "unreachable", "signin"},
		"host key": {&gitsrc.Error{Kind: gitsrc.ErrUnreachable, Msg: "The ssh host key of git.example isn't one the ssh sign-in sg_0123456789ab trusts.",
			HostKey: true, SignIn: &gitsrc.Ref{ID: "sg_0123456789ab", Kind: "ssh"}}, 502, "host-key", "signin"},
		"vault sealed": {&gitsrc.Error{Kind: gitsrc.ErrSignInUnavailable, Msg: "the workspace vault is sealed"}, 503, "signin-unavailable", ""},
	} {
		x.b.ImportSource = failingSource{tc.err}
		code, out, _ := x.do(t, x.b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcStatic, "", nil)
		if code != tc.status || out["refusal"] != tc.refusal || tc.field != "" && out[tc.field] == nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
}

type failingSource struct{ err error }

func (f failingSource) Resolve(context.Context, string, string) (gitsrc.Resolved, error) {
	return gitsrc.Resolved{}, f.err
}
func (f failingSource) Fetch(context.Context, gitsrc.Stage, gitsrc.Source, string) (gitsrc.Fetched, error) {
	return gitsrc.Fetched{}, f.err
}

// changedActs records which tiles' check sharing a sign-in change ended.
type changedActs struct {
	ImportActs
	got *[]string
}

func (c changedActs) SignInChanged(tile string) { *c.got = append(*c.got, tile) }

// covers D296 — a sign-in made, replaced or removed, and the vault sealed
// or unsealed, end the sharing of the last check (imports.Service
// SignInChanged): the tile's own for a tile's sign-in, every tile's ("")
// for a workspace's and for the vault.
func TestSignInChangeEndsCheckSharing(t *testing.T) {
	x := newSignInFx(t)
	var got []string
	x.b.ImportActs = changedActs{ImportActs: x.b.ImportActs, got: &got}
	admin := auth.Principal{Owner: true}
	code, out, _ := x.do(t, x.b.apiSignInsMake, admin, "POST", "/imports/signins",
		`{"kind":"token","scope":"workspace","host":"github.com","prefix":"acme","secret":"`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("an admin's workspace sign-in: %d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	if code, _, _ := x.do(t, x.b.apiSignInsRemove, admin, "DELETE", "/imports/signins/"+id, "", map[string]string{"id": id}); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	if strings.Join(got, ",") != "," {
		t.Errorf("a workspace's sign-in made and removed ended %q, want every tile's twice", got)
	}
	got = nil
	x.b.publishSignIn("apps/cal", nil, "user:mallory") // a tile's: made, replaced, removed or re-trusted
	if len(got) != 1 || got[0] != "apps/cal" {
		t.Errorf("a tile's sign-in changed ended %q, want apps/cal's", got)
	}
}
