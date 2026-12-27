package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/server"
)

// prFrom files a PR on target as tile from's terminal, driven by user.
func (w *csWorld) prFrom(t *testing.T, from, user, target, title string) int {
	t.Helper()
	p := principalFor(t, w.b.Users, user)
	p.Component, p.Via = from, "terminal"
	rec, m := prOpen(t, w.b, p, target, title)
	if rec.Code != http.StatusOK {
		t.Fatalf("a PR on %s from %s: %d %s", target, from, rec.Code, rec.Body.String())
	}
	return m.Number
}

type agentPRs struct {
	PRs []struct {
		Number        int
		Title         string
		Message       string
		From          prFrom
		Comments      int
		Events        []prEvent
		State, Target string
	}
}

// covers D431 — a person's workspace agent reads the PRs open to a tile its
// person can read: the list, one with its thread, its series byte for byte
// as the person's own read; and nothing else of them. It files, comments on
// and decides none; a tile that isn't there, one its person can't read and
// one its org keeps the agent from answer as every read of a tile does; a
// tile that filed one or wrote in its thread and that the conversation can't
// see is "another tile", and one it can see taints it.
func TestDelegateReadsPRs(t *testing.T) {
	w := accessWorld(t)
	// (carol reads apps/x and her org's apps/pg, not apps/pu)
	n := w.prFrom(t, "apps/pu", "alice", "apps/x", "Fix overflow")
	w.prFrom(t, "apps/pg", "alice", "apps/x", "From finance")
	_, alice := w.session("alice")
	if code, body := w.do("POST", "/code/pr/comment", fmt.Sprintf(`{"target":"apps/x","n":%d,"body":"tests?"}`, n), alice); code != 200 {
		t.Fatalf("a comment: %d %s", code, body)
	}

	read := func(cred func(*http.Request)) (list agentPRs, one map[string]any, series string) {
		t.Helper()
		if code := w.getJSON(t, "/code/prs?target=apps/x&state=open", cred, &list); code != 200 {
			t.Fatalf("the list: %d", code)
		}
		if code := w.getJSON(t, fmt.Sprintf("/code/pr?target=apps/x&n=%d", n), cred, &one); code != 200 {
			t.Fatalf("one: %d", code)
		}
		code, body := w.do("GET", fmt.Sprintf("/code/pr/series?target=apps/x&n=%d", n), "", cred)
		if code != 200 {
			t.Fatalf("its series: %d", code)
		}
		return list, one, body
	}
	_, bob := w.session("bob") // (he reads all three; alice, whatever her entries say, not fin's)
	wantList, wantOne, wantSeries := read(bob)
	cred, handle := w.freshAgent(t, "bob", nil)
	gotList, gotOne, gotSeries := read(cred)
	if fmt.Sprint(gotList) != fmt.Sprint(wantList) || fmt.Sprint(gotOne) != fmt.Sprint(wantOne) || gotSeries != wantSeries || gotSeries != testSeries {
		t.Errorf("bob's agent reads\n%+v\n%v\nand he reads\n%+v\n%v", gotList, gotOne, wantList, wantOne)
	}
	if tainted := w.taintOf(t, "bob", handle); !slices.Contains(tainted, "fin") {
		t.Errorf("a PR from fin's apps/pg was named and the conversation isn't tainted with fin: %v", tainted)
	}

	// carol's agent: apps/pu is a tile she can't read
	cred, _ = w.freshAgent(t, "carol", nil)
	list, one, _ := read(cred)
	raw, _ := json.Marshal([]any{list, one})
	if strings.Contains(string(raw), "apps/pu") || strings.Count(string(raw), server.AnotherTile) < 2 {
		t.Errorf("carol's agent reads of a tile she can't: %s", raw)
	}
	if !strings.Contains(string(raw), `"apps/pg"`) {
		t.Errorf("carol's agent isn't told of the tile she can read: %s", raw)
	}
	// outside the conversation's scope: "another tile" too, and no taint
	scoped, handle := w.freshAgent(t, "bob", &delegation.SessionScope{Tiles: []string{"apps/x"}, Orgs: []string{}})
	list, _, _ = read(scoped)
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), "apps/pg") || slices.Contains(w.taintOf(t, "bob", handle), "fin") {
		t.Errorf("a tile outside the scope is named: %s", raw)
	}

	// brief: no text, no thread, a count
	list = agentPRs{}
	if code := w.getJSON(t, "/code/prs?target=apps/x&brief=1", cred, &list); code != 200 || len(list.PRs) != 2 {
		t.Fatalf("brief: %d %+v", code, list)
	}
	if r := list.PRs[1]; r.Number != n || r.Message != "" || r.Events != nil || r.Comments != 1 || r.Title != "Fix overflow" {
		t.Errorf("a brief row: %+v", r)
	}

	// what isn't given
	refused := func(what string, code int, body, want string) {
		t.Helper()
		if code != 403 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", what, code, body)
		}
	}
	for _, q := range []string{"/code/prs?target=%s", "/code/pr?n=1&target=%s", "/code/pr/series?n=1&target=%s"} {
		c1, hidden := w.do("GET", fmt.Sprintf(q, "apps/pu"), "", cred)
		c2, absent := w.do("GET", fmt.Sprintf(q, "apps/nope"), "", cred)
		refused(q, c1, hidden, `"tile"`)
		if c1 != c2 || hidden != absent {
			t.Errorf("%s tells a tile that isn't there from one carol can't read: %d %s, %d %s", q, c1, hidden, c2, absent)
		}
		if code, body := w.do("GET", fmt.Sprintf(q, ""), "", cred); code != 400 {
			t.Errorf("%s of no tile: %d %s", q, code, body)
		}
	}
	for _, q := range []string{"/code/prs", "/code/prs?from=1"} {
		for _, user := range []string{"alice", "bob"} { // (bob is an admin: his agent isn't)
			if code, body := w.do("GET", q, "", agentOf(user)); code != 400 {
				t.Errorf("%s for %s's agent: %d %s", q, user, code, body)
			}
		}
	}
	for path, body := range map[string]string{
		"/code/prs":        `{"target":"apps/x","title":"t","series":"diff --git a/x b/x\n"}`,
		"/code/pr/comment": `{"target":"apps/x","n":1,"body":"b"}`,
		"/code/pr/state":   `{"target":"apps/x","n":1,"state":"merged"}`,
	} {
		code, out := w.do("POST", path, body, agentOf("alice"))
		refused("POST "+path, code, out, "not-delegated")
	}
	code, body := w.do("GET", "/code/prs/summary", "", agentOf("alice"))
	refused("the shell's counts", code, body, "not-delegated")
	w.srv.AgentPolicy = delegation.OpenPolicy{Deny: map[string]error{"apps/x": errors.New("the org keeps agents out")}}
	code, body = w.do("GET", "/code/prs?target=apps/x", "", agentOf("alice"))
	refused("a tile its org keeps the agent from", code, body, "keeps agents out")
}

// covers D431 — how many PRs are open is on the map's row and in a tile's
// standing with the newest twenty, follows every change to them, and is a
// tile's own: one deleted and made again starts with none.
func TestOpenPRsOnTheMap(t *testing.T) {
	w := accessWorld(t)
	counts := func(user string) map[string]int {
		t.Helper()
		cred, _ := w.freshAgent(t, user, nil)
		var m struct {
			Tiles []struct {
				Tile string
				PRs  int
			}
		}
		if code := w.getJSON(t, "/delegate/map", cred, &m); code != 200 {
			t.Fatalf("the map: %d", code)
		}
		out := map[string]int{}
		for _, r := range m.Tiles {
			if r.PRs > 0 {
				out[r.Tile] = r.PRs
			}
		}
		return out
	}
	is := func(when string, want map[string]int) {
		t.Helper()
		if got := counts("alice"); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: the map says %v, want %v", when, got, want)
		}
	}
	is("no PR yet", map[string]int{})
	a := w.prFrom(t, "apps/pu", "alice", "apps/x", "one")
	b := w.prFrom(t, "apps/pu", "alice", "apps/x", "two")
	w.prFrom(t, "apps/x", "alice", "apps/pu", "three")
	is("three filed", map[string]int{"apps/x": 2, "apps/pu": 1})
	if got := counts("carol"); fmt.Sprint(got) != "map[apps/x:2]" {
		t.Errorf("carol's map, who can't read apps/pu: %v", got)
	}

	var st struct {
		PRs     []server.StandingPR
		PRsOpen int
	}
	cred, _ := w.freshAgent(t, "carol", nil)
	if code := w.getJSON(t, "/delegate/tile?tile=apps/x", cred, &st); code != 200 || st.PRsOpen != 2 || len(st.PRs) != 2 {
		t.Fatalf("the standing: %d %+v", code, st)
	}
	if p := st.PRs[0]; p.N != b || p.Title != "two" || p.From != server.AnotherTile || p.By != "alice" || p.Updated == "" {
		t.Errorf("the newest PR, as carol's agent reads it: %+v", p)
	}

	_, alice := w.session("alice")
	if code, body := w.do("POST", "/code/pr/state", fmt.Sprintf(`{"target":"apps/x","n":%d,"state":"rejected","comment":"no"}`, a), alice); code != 200 {
		t.Fatalf("rejecting: %d %s", code, body)
	}
	is("one rejected", map[string]int{"apps/x": 1, "apps/pu": 1})
	for i := range prStandingMax + 3 {
		w.prFrom(t, "apps/pu", "alice", "apps/x", fmt.Sprintf("more %d", i))
	}
	is("many filed", map[string]int{"apps/x": prStandingMax + 4, "apps/pu": 1})
	if code := w.getJSON(t, "/delegate/tile?tile=apps/x", cred, &st); code != 200 || st.PRsOpen != prStandingMax+4 || len(st.PRs) != prStandingMax {
		t.Errorf("the standing of many: %d, %d named of %d", code, len(st.PRs), st.PRsOpen)
	}
	if err := os.RemoveAll(w.b.prDir("apps/x")); err != nil { // what deleting the tile does to them
		t.Fatal(err)
	}
	is("the tile's PRs gone", map[string]int{"apps/pu": 1})
	w.prFrom(t, "apps/pu", "alice", "apps/x", "anew")
	is("a tile made again", map[string]int{"apps/x": 1, "apps/pu": 1})
}

// A count read while a PR is written is never kept over the write's.
func TestOpenPRsUnderWrites(t *testing.T) {
	w := accessWorld(t)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					w.b.OpenPRs([]string{"apps/x"})
				}
			}
		}()
	}
	const n = 60
	for i := range n {
		w.prFrom(t, "apps/pu", "alice", "apps/x", fmt.Sprint(i))
	}
	close(stop)
	wg.Wait()
	if got := w.b.OpenPRs([]string{"apps/x"})["apps/x"]; got != n {
		t.Errorf("%d PRs open, the count says %d", n, got)
	}
}
