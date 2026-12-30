package broker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
)

// ---- what a pair's rows and a resource's path say ----

// A pair with several rows holds the best of their roles, in whatever order they
// stand: reader, writer, admin, the bus's names for the first two among them. Of
// roles that can't be compared it is the first. Its edge (edgepolicy.go) is at
// the same role.
func TestAPairHoldsTheBestOfItsRows(t *testing.T) {
	b := grantWorld(t, 3)
	from, _ := b.Reg.Component("apps/t0")
	for _, c := range []struct{ rows, role string }{
		{"reader", "reader"}, {"reader writer", "writer"}, {"writer reader", "writer"}, {"reader admin writer", "admin"}, {"admin reader", "admin"},
		{"auditor reader", "auditor"}, {"reader auditor", "reader"}, {"subscriber publisher", "publisher"}, {"publisher reader", "publisher"},
		{"reader subscriber", "subscriber"}, {"Admin reader", "Admin"}, {"", ""},
	} {
		if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			ws.Grants = []registry.Grant{{From: "apps/t1", Target: "apps/t2", Role: "admin"}} // rows of others before, between and after
			for _, role := range strings.Split(c.rows, " ") {
				ws.Grants = append(ws.Grants, registry.Grant{From: "apps/t0", Target: "apps/t2", Role: role}, registry.Grant{From: "apps/t0", Target: "apps/t1", Role: "admin"})
			}
		}); err != nil {
			t.Fatal(err)
		}
		if role, ok := b.grantedRole("apps/t0", "apps/t2"); role != c.role || ok != (c.role != "") {
			t.Errorf("the rows %q: %q %v, want %q", c.rows, role, ok, c.role)
		}
		if one, all := b.grantRoles(from, "apps/t2")["apps/t2"], b.grantRoles(from, "")["apps/t2"]; one != c.role || all != c.role {
			t.Errorf("the rows %q: the edge is at %q, among all edges at %q, want %q", c.rows, one, all, c.role)
		}
	}
}

// A resource belongs to the nearest scope above it, never to one at its own path.
func TestAResourceIsOfTheScopeAboveIt(t *testing.T) {
	b := grantWorld(t, 2) // the scopes apps/t0 and apps/t1, each with kv and bus
	for target, want := range map[string]string{
		"res:apps/t0/kv": "apps/t0 kv kv", "res:apps/t0/none": "apps/t0 none ", "res:apps/t0/deep/kv": "apps/t0 deep/kv ", "res:apps/t0//kv": "apps/t0 /kv ", "res:apps/t0/": "apps/t0  ",
		"res:apps/t0": "  ", "res:apps/gone/kv": "  ", "res:/x": "  ", "res:": "  ", "res:.": "  ", "apps/t0/kv": "  ", "res:workspace/kv": " kv ",
	} {
		rt, res, _ := b.parseRes(target)
		typ := ""
		if res != nil {
			typ = res.Type
		}
		if got := rt.Scope + " " + rt.Name + " " + typ; got != want {
			t.Errorf("%s: %q, want %q", target, got, want)
		}
		if at, _ := b.resScope(target); at != rt {
			t.Errorf("%s: resScope says %+v, parseRes %+v", target, at, rt)
		}
	}
}

// ---- at each request ----

// grantWorld is a broker over n tiles, each a scope of its own with a kv and a
// bus, n grants among them, and the sealed component every install has.
func grantWorld(t *testing.T, n int) *Broker {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var grants []string
	for i := range n {
		tile := fmt.Sprintf("apps/t%d", i)
		grants = append(grants, fmt.Sprintf(`{"from":%q,"target":"apps/t%d","role":"reader"}`, tile, (i+1)%n))
		write(tile+"/xbin.json", fmt.Sprintf(`{"runtime":"node","uses":[{"target":"res:%s/kv","role":"writer"},{"target":"res:%s/bus","role":"writer"}]}`, tile, tile))
		write(tile+"/scope.json", `{"resources":{"kv":{"type":"kv"},"bus":{"type":"bus"}}}`)
	}
	write("xbin.json", `{"schema":1,"grants":[`+strings.Join(grants, ",")+`]}`)
	dir := filepath.Join(root, ".xbin", "sealed", "fix", "0123456789abcdef01234567")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code := registry.SealedCode{Path: "xbin/fix", Dir: dir, Manifest: []byte(`{"interfaces":{"llm":{"kind":"http","service":"openai"}}}`),
		Slots: []string{"llm"}, Defaults: map[string]string{"llm": "xbin:llm"}}
	reg, err := registry.OpenSealed(root, func() []registry.SealedCode { return []registry.SealedCode{code} })
	if err != nil {
		t.Fatal(err)
	}
	reg.SealedProvider = func(string) bool { return true }
	b, err := New(reg, events.NewHub(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.Users, b.AllowInsecureVault = testUsers(t, &Broker{}), true
	b.disk.close() // its one scan goes through every scope: over before anything is counted
	for scanned := false; !scanned; runtime.Gosched() {
		b.disk.mu.RLock()
		scanned = !b.disk.lastScan.IsZero()
		b.disk.mu.RUnlock()
	}
	return b
}

// A call from tile to tile, a kv, blob or bus call and a page's interfaces go
// through no list of all grants and copy no list of all scopes, whatever their
// answer is.
func TestARequestGoesThroughNoListOfTheWorkspace(t *testing.T) {
	b := grantWorld(t, 12)
	p := auth.Principal{Component: "apps/t0", Via: "instance"}
	target := func(path string) *registry.Component { c, _ := b.Reg.Component(path); return c }
	send := func(h http.HandlerFunc, method, rest, body string) *httptest.ResponseRecorder {
		return call(t, h, p, method, "/x", body, map[string]string{"rest": rest})
	}
	steps := []struct {
		what string
		do   func() bool // whether it was allowed
		want bool
	}{
		{"a granted call", func() bool { return b.Route(p, target("apps/t1"), "").Deny == nil }, true},
		{"a call that isn't granted", func() bool { return b.Route(p, target("apps/t5"), "").Deny == nil }, false},
		{"a kv put", func() bool {
			return send(b.apiKVPut, http.MethodPut, "res:apps/t0/kv/a/b", "v").Code == http.StatusOK
		}, true},
		{"a kv get", func() bool { return send(b.apiKVGet, http.MethodGet, "res:apps/t0/kv/a/b", "").Body.String() == "v" }, true},
		{"a kv get of another scope's", func() bool {
			return send(b.apiKVGet, http.MethodGet, "res:apps/t3/kv/a", "").Code != http.StatusForbidden
		}, false},
		{"a blob get of none", func() bool {
			return send(b.apiBlobGet, http.MethodGet, "res:apps/t0/none/a", "").Code != http.StatusNotFound
		}, false},
		{"a bus publish", func() bool {
			return send(b.apiBusPublish, http.MethodPost, "", `{"resource":"res:apps/t0/bus","topic":"x"}`).Code == http.StatusOK
		}, true},
		{"a bus event's audience", func() bool { return b.busFilter(p, events.Event{Type: "bus", Topic: "res:apps/t0/bus/x"}) }, true},
		{"a tile's right to administer", func() bool { return b.IsAdmin(p) }, false},
		{"a page's interfaces", func() bool { return b.HTTPInterfaces("xbin/fix") != nil }, true},
		{"what a backend starts with", func() bool { return len(b.EnvFor(target("apps/t0"))) > 0 }, true},
	}
	for _, s := range steps { // once, so that nothing is left to be made
		if got := s.do(); got != s.want {
			t.Fatalf("%s: %v, want %v", s.what, got, s.want)
		}
	}
	for _, s := range steps {
		views, copies := b.Reg.WorkForTests()
		for range 20 {
			s.do()
		}
		if v, c := b.Reg.WorkForTests(); v != views || c != copies {
			t.Errorf("%s, twenty times: %d views of the manifest made, %d copies of all scopes, want none", s.what, v-views, c-copies)
		}
	}
}

// Everybody who reads the manifest reads the same one until it changes: what
// lists, previews and starts do with their answers leaves it as it is, the order
// of its rows too.
func TestReadersLeaveTheManifestAsItIs(t *testing.T) {
	b := grantWorld(t, 5)
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		slices.Reverse(ws.Grants)
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/t3", Target: "cap:sandboxes", Role: "writer"}, registry.Grant{From: "apps/t0", Target: "apps/t1", Role: "writer"},
			registry.Grant{From: "apps/gone", Target: "res:apps/t1/kv", Role: "reader"}, registry.Grant{From: "apps/t0", Target: "code:apps/t2", Role: "reader"})
		ws.Bindings = map[string]map[string]registry.Binding{"apps/t4": {"b": registry.BindTo("apps/t2", "apps/t1"), "a": registry.BindTo("internet")}, "apps/t1": {"web": {{Ref: "runtime", Host: "b.example.com"}, {Ref: "runtime", Host: "a.example.com"}}}}
		ws.IfaceInstances = map[string]map[string]string{"apps/t2": {"z": "/z", "a": "/a"}}
		ws.IngressHosts = map[string][]string{"apps/t1": {"z.example.com", "a.example.com"}}
		ws.Lifecycle = map[string]string{"apps/t2": registry.StateDisabled}
	}); err != nil {
		t.Fatal(err)
	}
	text := func() string {
		data, err := json.MarshalIndent(b.Reg.Workspace(), "", " ")
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	was := text()
	views, _ := b.Reg.WorkForTests()
	check := func(what string) {
		t.Helper()
		if now := text(); now != was {
			t.Errorf("%s changed the manifest everybody reads:\n%s\nit was\n%s", what, now, was)
			was = now
		}
	}
	owner := auth.Principal{Owner: true}
	for _, get := range []struct {
		url string
		h   http.HandlerFunc
	}{
		{"/grants", b.apiGrantsList}, {"/grants?sealed=1", b.apiGrantsList}, {"/bindings", b.apiBindingsList}, {"/auth-overview", b.apiAuthOverview},
		{"/auth-overview?sealed=1", b.apiAuthOverview}, {"/resources", b.apiResources}, {"/ingress-routes", b.apiIngressRoutes}, {"/alerts", b.apiAlerts},
		{"/net-sets", b.apiNetSetsList}, {"/access-matrix", b.apiAccessMatrix}, {"/owner/preview?component=apps/t0&to=user:x", b.apiOwnerPreview},
		{"/partitions", b.apiPartitionsList}, {"/agent-levels?tile=apps/t0", b.apiAgentLevelsGet},
	} {
		call(t, get.h, owner, http.MethodGet, get.url, "", nil)
		check("GET " + get.url)
	}
	for _, c := range b.Reg.Components() {
		_, _ = b.EnvFor(c), b.tileEdges(c)
		_ = b.NetProviderRoster(c)
		_ = b.TileStanding(owner, c.Path, true)
		_ = b.pathLeftovers(c.Path, "user:x", "x")
		_ = b.powerOf(c.Path)
		check("what " + c.Path + " starts with and holds")
	}
	b.Provision()
	b.RefreshPending()
	b.capSweep()
	_, _ = b.heldPower()
	_, _ = b.InertNetBindings(), b.IngressRoutes()
	check("what a save asks for")
	if n, _ := b.Reg.WorkForTests(); n != views {
		t.Errorf("the manifest was made %d times more: the one looked at wasn't everybody's", n-views)
	}
}

// A grant that a person takes away is over with the next call, while calls
// are on their way, and one they give holds from the next. (With -race.)
func TestARevokeHoldsFromTheNextCall(t *testing.T) {
	b := grantWorld(t, 3)
	from := auth.Principal{Component: "apps/t0", Via: "instance"}
	target, _ := b.Reg.Component("apps/t2")
	change := func(method string) {
		t.Helper()
		h := b.apiGrantsAdd
		if method == http.MethodDelete {
			h = b.apiGrantsRevoke
		}
		if w := call(t, h, auth.Principal{Owner: true}, method, "/grants", `{"from":"apps/t0","target":"apps/t2","role":"reader"}`, nil); w.Code != http.StatusOK {
			t.Fatalf("%s /grants: %d %s", method, w.Code, w.Body)
		}
	}
	allowed := func() bool { return b.Route(from, target, "").Deny == nil }
	// revokes counts, twice each: odd, a revoke has answered and nobody began to
	// approve again. A caller that finds the same odd count before and after its
	// call knows the call's answer.
	var revokes, asked atomic.Int64
	stop, wrong := make(chan struct{}), make(chan string, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if n := revokes.Load(); n%2 == 1 && allowed() && revokes.Load() == n {
					wrong <- "a call was let through after the revoke had answered"
					return
				}
				asked.Add(1)
			}
		})
	}
	for range 25 {
		change(http.MethodPost)
		if !allowed() {
			t.Fatal("the call after an approval is refused")
		}
		change(http.MethodDelete)
		revokes.Add(1)
		if allowed() {
			t.Fatal("the call after a revoke is let through")
		}
		for n := asked.Load() + 16; asked.Load() < n && len(wrong) == 0; { // the others ask too, before it is given again
			runtime.Gosched()
		}
		revokes.Add(1)
	}
	close(stop)
	wg.Wait()
	select {
	case w := <-wrong:
		t.Error(w)
	default:
	}
}
