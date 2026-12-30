package broker

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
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
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// ---- the authority as it was decided before the grant table had an index ----

// linear is grantedRole and what it asks as they were until 2026-12-30: every
// row of the table looked at, every scope copied. What was decided then is what
// has to be decided now, for every caller and target.
type linear struct{ b *Broker }

func (l linear) parseRes(target string) (resTarget, *registry.Resource, bool) {
	rest, ok := strings.CutPrefix(target, "res:")
	if !ok {
		return resTarget{}, nil, false
	}
	if name, ok := strings.CutPrefix(rest, "workspace/"); ok {
		if r, ok := l.b.Reg.Workspace().Resources[name]; ok {
			return resTarget{Scope: "", Name: name}, &r, true
		}
		return resTarget{Scope: "", Name: name}, nil, false
	}
	scopes := l.b.Reg.Scopes()
	p := rest
	for p != "." && p != "" && p != "/" {
		dir := path.Dir(p)
		if sm, ok := scopes[dir]; ok && dir != "." {
			name := strings.TrimPrefix(rest, dir+"/")
			if r, ok := sm.Resources[name]; ok {
				return resTarget{Scope: dir, Name: name}, &r, true
			}
			return resTarget{Scope: dir, Name: name}, nil, false
		}
		p = dir
	}
	return resTarget{}, nil, false
}

func (l linear) resScope(target string) (resTarget, bool) {
	rest, ok := strings.CutPrefix(target, "res:")
	if !ok {
		return resTarget{}, false
	}
	if name, ok := strings.CutPrefix(rest, "workspace/"); ok {
		return resTarget{Name: name}, true
	}
	scopes := l.b.Reg.Scopes()
	for p := rest; p != "." && p != "" && p != "/"; {
		dir := path.Dir(p)
		if _, ok := scopes[dir]; ok && dir != "." {
			return resTarget{Scope: dir, Name: strings.TrimPrefix(rest, dir+"/")}, true
		}
		p = dir
	}
	return resTarget{}, false
}

func (l linear) sameScope(caller *registry.Component, target string) bool {
	if rt, _, ok := l.parseRes(target); ok || strings.HasPrefix(target, "res:") {
		return ok && rt.Scope != "" && rt.Scope == caller.Scope
	}
	tc, ok := l.b.Reg.Component(target)
	return ok && tc.Scope != "" && tc.Scope == caller.Scope
}

func (l linear) ceilingAllows(from, target string) bool {
	if l.b.Users == nil || from == "" {
		return true
	}
	c := l.b.Users.Ceiling(from)
	deny := func(kind string) bool { _, ok := c.DenyRow(kind); return !ok }
	callOK := func(t string) bool {
		if caller, ok := l.b.Reg.Component(from); ok {
			rt, own := l.resScope(t)
			if l.sameScope(caller, t) || own && rt.Scope != "" && (rt.Scope == caller.Scope || rt.Scope == caller.Path) {
				return true
			}
		}
		_, blocked := c.MayCallBlocker(t)
		return !blocked
	}
	switch {
	case target == "xbin", strings.HasPrefix(target, "xbin:"), target == "code",
		target == ContainersCap, target == OpenLinksCap, target == SandboxesCap:
		return deny(users.PolicyDenyXbinCaps)
	case strings.HasPrefix(target, "code:"):
		return callOK(strings.TrimPrefix(target, "code:"))
	case strings.HasPrefix(target, "gpu:"):
		return deny(users.PolicyDenyGPU)
	case target == NetAdminCap, strings.HasPrefix(target, "net:"):
		return deny(users.PolicyDenyNet)
	}
	return callOK(target)
}

func (l linear) httpBindingRole(from, target string) (string, bool) {
	c, ok := l.b.Reg.Component(from)
	if !ok || target == "" {
		return "", false
	}
	if _, builtin := httpBuiltins[target]; builtin {
		return "", false
	}
	for _, slot := range slices.Sorted(maps.Keys(c.Manifest.Interfaces)) {
		req := c.Manifest.Interfaces[slot]
		if req.Kind != "http" {
			continue
		}
		ws := l.b.Reg.Workspace()
		for _, ref := range ws.Bindings[from][slot].Refs() {
			prov, _ := splitRef(ref)
			if _, ok := httpBuiltinFor(ref, req.Service); ok || prov != target {
				continue
			}
			p, ok := l.b.Reg.Component(prov)
			if !ok {
				continue
			}
			def, ok := httpProvideFor(p, req.Service)
			if !ok {
				continue
			}
			if role := cappedRole(ws.BindingCaps[from][slot][prov], provideRole(def)); role != "" {
				return role, true
			}
		}
	}
	return "", false
}

func (l linear) grantedRole(from, target string) (string, bool) {
	if !l.ceilingAllows(from, target) {
		return "", false
	}
	best := ""
	for _, g := range l.b.Reg.Workspace().Grants {
		if g.From == from && g.Target == target {
			if best == "" || roleSatisfies(g.Role, best, nil) {
				best = g.Role
			}
		}
	}
	if best != "" {
		return best, true
	}
	if role, ok := l.httpBindingRole(from, target); ok {
		return role, true
	}
	caller, ok := l.b.Reg.Component(from)
	if !ok {
		return "", false
	}
	for _, u := range caller.Manifest.Uses {
		if u.Target != target {
			continue
		}
		if l.sameScope(caller, target) {
			if len(caller.CodeUses) > 0 {
				return usedRole(target, []registry.Use{u}, caller.CodeUses)
			}
			return u.Role, true
		}
	}
	if role, ok := usedRole(target, caller.CodeUses); ok && l.sameScope(caller, target) {
		return role, true
	}
	return "", false
}

// ---- random workspaces ----

// authorityWorld is a workspace made at random, every kind of row in it: tiles
// in scopes of their own, of others and of none; uses and grants on tiles,
// resources, source and capabilities, twice and in any order, with roles in and
// out of the usual order; http slots bound to one, several or no provider, held
// to an approved role; a sealed component, and rows about it that no file may
// hold; tiles whose primary is pinned to code that uses something else; policy
// rows over them.
func authorityWorld(t *testing.T, rnd *rand.Rand) (b *Broker, callers, targets []string) {
	t.Helper()
	pick := func(of []string) string { return of[rnd.IntN(len(of))] }
	some := func() bool { return rnd.IntN(3) == 0 }
	tiles := []string{"apps/a", "apps/b", "apps/b/in", "apps/c", "org/x", "org/y", "loose"}
	roles := []string{"reader", "writer", "admin", "auditor", "subscriber", "publisher", ""}
	targets = []string{"res:workspace/shared", "res:workspace/none", "res:/x", "res:", "res:apps", "xbin", "xbin:users", "xbin:llm",
		"code", "cap:open-links", "cap:sandboxes", "cap:containers", "cap:net-admin", "gpu:0", "net:internet", "", "apps/gone", "xbin/fix", "res:xbin/fix/state", "code:xbin/fix"}
	for _, c := range tiles {
		targets = append(targets, c, "code:"+c, "res:"+c+"/kv", "res:"+c+"/bus", "res:"+c+"/none", "res:"+c+"/deep/kv")
	}
	callers = append([]string{"", "apps/gone", "xbin/fix", "alice"}, tiles...)
	uses := func() []registry.Use {
		var out []registry.Use
		for range rnd.IntN(5) {
			out = append(out, registry.Use{Target: pick(targets), Role: pick(roles)})
		}
		return out
	}
	root := t.TempDir()
	write := func(rel string, body any) {
		data, err := json.Marshal(body)
		if s, ok := body.(string); ok {
			data, err = []byte(s), nil
		}
		if err == nil {
			err = os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(root, rel), data, 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	slots := []string{"api", "back", "llm"}
	// one provide for a service: which of two a binding means is not decided
	// (httpProvideFor goes through a map)
	serviceOf := map[string]string{"api": "crm", "back": "mail", "llm": "openai"}
	pinned := map[string]*registry.PinnedCode{}
	for _, c := range tiles {
		m := map[string]any{"uses": uses(), "interfaces": map[string]any{}, "provides": map[string]any{}}
		for _, s := range slots {
			if some() {
				m["interfaces"].(map[string]any)[s] = map[string]any{"kind": pick([]string{"http", "http", "stream"}), "service": pick([]string{"", "crm", "mail", "openai"}), "multi": some()}
			}
			if some() {
				m["provides"].(map[string]any)[s] = map[string]any{"kind": "http", "service": serviceOf[s], "role": pick(roles)}
			}
		}
		write(c+"/xbin.json", m)
		write(c+"/index.html", "<p>")
		if rnd.IntN(2) == 0 {
			write(c+"/scope.json", `{"resources":{"kv":{"type":"kv"},"bus":{"type":"bus"}}}`)
		}
		if some() {
			pinned[c] = &registry.PinnedCode{HasIndex: true, Manifest: registry.Manifest{Uses: uses()},
				Scope: &registry.ScopeManifest{Resources: map[string]registry.Resource{"kv": {Type: "kv"}}}}
		}
	}
	if some() {
		write("org/scope.json", `{"resources":{"x/kv":{"type":"kv"},"kv":{"type":"kv"}}}`)
	}
	ws := registry.WorkspaceManifest{Schema: 1, Resources: map[string]registry.Resource{"shared": {Type: "kv"}},
		Bindings: map[string]map[string]registry.Binding{}, BindingCaps: map[string]map[string]map[string]string{}}
	for range rnd.IntN(120) {
		g := registry.Grant{From: pick(callers), Target: pick(targets), Role: pick(roles)}
		ws.Grants = append(ws.Grants, g)
		if some() { // the same pair again, near or far from it
			g.Role = pick(roles)
			ws.Grants = slices.Insert(ws.Grants, rnd.IntN(len(ws.Grants)+1), g)
		}
	}
	for _, c := range append([]string{"xbin/fix"}, tiles...) {
		for _, s := range slots {
			if some() {
				continue
			}
			var bind registry.Binding
			for range rnd.IntN(3) {
				prov := pick(append([]string{"xbin:llm", "xbin/fix", "apps/gone"}, tiles...))
				if some() {
					if ws.BindingCaps[c] == nil {
						ws.BindingCaps[c] = map[string]map[string]string{}
					}
					ws.BindingCaps[c][s] = map[string]string{prov: pick(roles)}
				}
				bind = append(bind, registry.BindRef{Ref: prov + pick([]string{"", "", "#one"})})
			}
			if ws.Bindings[c] == nil {
				ws.Bindings[c] = map[string]registry.Binding{}
			}
			ws.Bindings[c][s] = bind
		}
	}
	write("xbin.json", ws)
	dir := filepath.Join(root, ".xbin", "sealed", "fix", "0123456789abcdef01234567")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code := registry.SealedCode{Path: "xbin/fix", Dir: dir,
		Manifest: []byte(`{"uses":[{"target":"res:xbin/fix/state","role":"writer"},{"target":"apps/a","role":"reader"}],"interfaces":{"llm":{"kind":"http","service":"openai"}}}`),
		Scope:    []byte(`{"resources":{"state":{"type":"kv"}}}`), Slots: []string{"llm"}, Defaults: map[string]string{"llm": "xbin:llm"},
		Providers: map[string][]string{"llm": {"apps/b"}}, Grants: []registry.Use{{Target: "cap:open-links", Role: "writer"}, {Target: "apps/c", Role: "reader"}}}
	reg := &registry.Registry{Root: root, Sealed: func() []registry.SealedCode { return []registry.SealedCode{code} },
		PinnedPrimary: func(rel string) (*registry.PinnedCode, bool) { pc, ok := pinned[rel]; return pc, ok }}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	llm := some()
	reg.SealedProvider = func(string) bool { return llm }
	st, err := users.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var rows []users.PolicyRow
	for range rnd.IntN(4) {
		row := users.PolicyRow{Tiles: pick([]string{"apps/*", "org/*", "apps/b", "*"})}
		if some() {
			row.Deny = []string{pick([]string{users.PolicyDenyNet, users.PolicyDenyGPU, users.PolicyDenyXbinCaps})}
		} else {
			row.MayCall = []string{pick([]string{"apps/*", "res:apps/*", "org/x", "nothing"})}
		}
		rows = append(rows, row)
	}
	if err := st.SetPolicy(rows); err != nil {
		t.Fatal(err)
	}
	return &Broker{Reg: reg, Users: st}, callers, targets
}

// The index answers what looking at every row did, for every caller and
// target of random workspaces: the best of a pair's rows in their order, then
// a binding's role, then a use within the scope, the policy over all of them;
// and still after the table changed.
func TestGrantedRoleIsWhatEveryRowSays(t *testing.T) {
	rnd := rand.New(rand.NewPCG(2026, 12))
	asked, held, bySeveral := 0, 0, 0
	for world := range 60 {
		b, callers, targets := authorityWorld(t, rnd)
		was := linear{b}
		for change := range 3 {
			for _, from := range callers {
				for _, target := range targets {
					role, ok := b.grantedRole(from, target)
					if wasRole, wasOK := was.grantedRole(from, target); role != wasRole || ok != wasOK {
						data, _ := os.ReadFile(filepath.Join(b.Reg.Root, "xbin.json"))
						t.Fatalf("world %d, change %d: %q holds %q (%v) on %q; looking at every row it was %q (%v)\n%s", world, change, from, role, ok, target, wasRole, wasOK, data)
					}
					rt, res, rok := b.parseRes(target)
					if wrt, wres, wok := was.parseRes(target); rt != wrt || rok != wok || (res == nil) != (wres == nil) || res != nil && *res != *wres {
						t.Fatalf("world %d: %q is %+v %v %v, by the copy of all scopes %+v %v %v", world, target, rt, res, rok, wrt, wres, wok)
					}
					asked++
					if ok {
						held++
						if len(b.Reg.GrantRoles(from, target)) > 1 {
							bySeveral++
						}
					}
				}
			}
			if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) { // some rows go, one comes
				ws.Grants = slices.DeleteFunc(ws.Grants, func(g registry.Grant) bool {
					return rnd.IntN(3) == 0 && !util.SealedPath(g.From) && !util.SealedTarget(g.Target)
				})
				ws.Grants = append(ws.Grants, registry.Grant{From: "apps/a", Target: "apps/b", Role: "auditor"}, registry.Grant{From: "apps/a", Target: "apps/b", Role: "writer"})
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if held < 3000 || bySeveral < 1000 { // (the worlds are the same at every run)
		t.Errorf("%d of %d answers were a role, %d of them from several rows: the worlds test too little", held, asked, bySeveral)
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
