package registry

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// randomManifest is a workspace manifest with rows of every kind sealedView
// reads: grants and bindings among tiles, about the sealed component (as a hand
// may write them), duplicates, resource names in and out of the rule.
func randomManifest(rnd *rand.Rand) WorkspaceManifest {
	pick := func(of ...string) string { return of[rnd.IntN(len(of))] }
	comp := func() string {
		return pick("apps/a", "apps/a", "apps/b", "apps/gw", "apps/gone", "xbin/fix", "/xbin//fix", "")
	}
	ws := WorkspaceManifest{Schema: 1}
	for range rnd.IntN(12) {
		target := pick("", "res:", "code:") + comp()
		if strings.HasPrefix(target, "res:") {
			target += "/db"
		}
		ws.Grants = append(ws.Grants, Grant{From: comp(), Target: pick(target, target, "xbin", "cap:open-links", "gpu:0"),
			Role: pick("reader", "writer", "admin", "auditor", "publisher", "")})
	}
	for range rnd.IntN(5) {
		if ws.Bindings == nil {
			ws.Bindings = map[string]map[string]Binding{}
		}
		c := comp()
		if ws.Bindings[c] == nil {
			ws.Bindings[c] = map[string]Binding{}
		}
		var b Binding
		for range rnd.IntN(3) {
			b = append(b, BindRef{Ref: comp() + pick("", "#one")})
		}
		ws.Bindings[c][pick("llm", "net", "x")] = b
	}
	if rnd.IntN(2) == 0 {
		ws.IfaceInstances = map[string]map[string]string{comp(): {"i": "/i"}}
	}
	if rnd.IntN(2) == 0 {
		ws.IngressHosts = map[string][]string{comp(): {"a.example.com"}}
	}
	if rnd.IntN(2) == 0 {
		ws.Lifecycle = map[string]string{comp(): pick(StateDisabled, StateOffloaded, StateHidden)}
	}
	if rnd.IntN(2) == 0 {
		ws.Resources = map[string]Resource{pick("db", "a/b", "../x"): {Type: "kv"}, "ok": {Type: "bus"}}
	}
	return ws
}

// The manifest every reader gets, made once for each change, is what a view
// made anew at each question says, after every kind of change: xbind's own, a
// person's in the file, a provider that becomes available or goes. And the rows
// of a pair are the table's, in its order.
func TestWorkspaceIsWhatAFreshViewSays(t *testing.T) {
	reg, root := sealedReg(t, `{"schema":1}`)
	available := false
	reg.SealedProvider = func(ref string) bool { return available && ref == "xbin:llm" }
	rnd := rand.New(rand.NewPCG(7, 26))
	check := func(what string) {
		t.Helper()
		want := sealedView(reg.workspace, reg.sealed, reg.SealedProvider)
		want.Resources = validResources(want.Resources)
		got := reg.Workspace()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: Workspace() =\n%+v\na view made now says\n%+v", what, got, want)
		}
		seen := map[grantEnds]bool{}
		for _, g := range append(slices.Clone(want.Grants), Grant{From: "apps/a", Target: "apps/none"}) {
			ends := grantEnds{g.From, g.Target}
			if seen[ends] {
				continue
			}
			seen[ends] = true
			var roles []string
			for _, o := range want.Grants {
				if o.From == g.From && o.Target == g.Target {
					roles = append(roles, o.Role)
				}
			}
			if got := reg.GrantRoles(g.From, g.Target); !slices.Equal(got, roles) {
				t.Fatalf("%s: GrantRoles(%q, %q) = %q, the table has %q", what, g.From, g.Target, got, roles)
			}
		}
	}
	check("at the start")
	for i := range 300 {
		switch rnd.IntN(4) {
		case 0:
			available = !available
			check(fmt.Sprintf("%d: the default provider %v", i, available))
		case 1: // by xbind; a row the file may not hold is refused, and changes nothing
			next := randomManifest(rnd)
			err := reg.MutateWorkspace(func(ws *WorkspaceManifest) { *ws = next })
			check(fmt.Sprintf("%d: a change (%v)", i, err))
		default: // by a person, who may write anything
			text, err := jsonMarshalIndent(randomManifest(rnd))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "xbin.json"), text, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := reg.Rescan(); err != nil {
				t.Fatal(err)
			}
			check(fmt.Sprintf("%d: the file %s", i, text))
		}
	}
}

// Questions make no view: one is made after a change, for all that follow.
func TestAViewIsMadeOnceForEachChange(t *testing.T) {
	reg, _ := sealedReg(t, `{"schema":1,"grants":[{"from":"apps/a","target":"apps/gw","role":"reader"}]}`)
	available := true
	reg.SealedProvider = func(string) bool { return available }
	ask := func() {
		for range 50 {
			_, _ = reg.Workspace(), reg.GrantRoles("apps/a", "apps/gw")
		}
	}
	views := func() uint64 { v, _ := reg.WorkForTests(); return v }
	ask()
	n := views()
	for _, c := range []struct {
		what   string
		change func()
		made   uint64
	}{
		{"nothing", func() {}, 0},
		{"a change", func() { _ = reg.MutateWorkspace(func(ws *WorkspaceManifest) { ws.Grants = nil }) }, 1},
		{"a change that is refused", func() {
			_ = reg.MutateWorkspace(func(ws *WorkspaceManifest) {
				ws.Grants = []Grant{{From: "xbin/fix", Target: "apps/a", Role: "reader"}}
			})
		}, 0},
		{"a rescan", func() { _ = reg.Rescan() }, 1},
		{"a default's provider gone", func() { available = false }, 1},
	} {
		c.change()
		ask()
		if got := views() - n; got != c.made {
			t.Errorf("after %s a hundred questions made %d views, want %d", c.what, got, c.made)
		}
		n = views()
	}
}

// A grant that was taken away is in no answer to a question asked once the
// change returned, however many ask at the time, and one that was given is in
// every answer. (With -race: what the readers share is never written.)
func TestNoViewIsOlderThanTheLastChange(t *testing.T) {
	reg, _ := sealedReg(t, `{"schema":1}`)
	reg.SealedProvider = func(string) bool { return true }
	const readers = 8
	// at counts the moments of the changes: 0 nothing is granted, 1 it is being
	// given, 2 it is there, 3 it is being taken away, 4 nothing is granted …
	// A reader that finds the same even moment before and after its question
	// knows the one right answer.
	var at, asked atomic.Uint64
	wrong := make(chan string, readers)
	var wg sync.WaitGroup
	for range readers {
		wg.Go(func() {
			for {
				now := at.Load()
				if now == endOfChanges {
					return
				}
				roles, rows := reg.GrantRoles("apps/a", "apps/gw"), reg.Workspace().Grants
				if now%2 == 1 || at.Load() != now {
					continue // it changed meanwhile: both answers are right
				}
				want := 0
				if now%4 == 2 {
					want = 1
				}
				if len(roles) != want || len(rows) != want {
					wrong <- fmt.Sprintf("moment %d: the roles %q, the rows %v, want %d", now, roles, rows, want)
					return
				}
				asked.Add(1)
			}
		})
	}
	settled := func() { // at the next moment, and until the readers have asked in it
		at.Add(1)
		for n := asked.Load() + 2*readers; asked.Load() < n && len(wrong) == 0; {
			runtime.Gosched()
		}
	}
	for range 40 {
		for _, grants := range [][]Grant{{{From: "apps/a", Target: "apps/gw", Role: "reader"}}, nil} {
			at.Add(1)
			if err := reg.MutateWorkspace(func(ws *WorkspaceManifest) { ws.Grants = grants }); err != nil {
				t.Fatal(err)
			}
			settled()
		}
	}
	at.Store(endOfChanges)
	wg.Wait()
	select {
	case w := <-wrong:
		t.Error(w)
	default:
	}
}

const endOfChanges = 1 << 40
