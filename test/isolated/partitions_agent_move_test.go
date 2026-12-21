//go:build linux && integration

package isolated

// partitions_agent_move_test.go — the unshare-moves case of
// TestPartitionsAgent (work pack AF of the partitioned-tiles plan, the
// owner's ruling 90 §I10; the template's API.md "Partitioned instances" →
// "Shared conversations"): a shared conversation that stops being shared
// moves to its owner's own partition.
//
//   - alice's conversation shared with bob, at the global instance; bob
//     leaves it — nobody else is in it now — and it moves: the global
//     instance mails alice's partition, which reads it (as alice, over her
//     own-global calls), takes it in hidden, has global delete its copy,
//     then lists it;
//   - at no moment is it listed in both of alice's homes (polled
//     throughout, each look her own list first: paHomesLook,
//     TestPaHomesLookOrder); in the end it is in her own list (an id from
//     2^40) with its transcript, gone from global's (404), its tombstone
//     saying where it went, and alice's stream of it got the event naming
//     the new id;
//   - bob, at the global instance, learns nothing of the move and can't
//     drive it; nor can alice's own page (403: only her partition's backend
//     has the key the move was mailed with).

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

func paUnshareMoves(t *testing.T, e *psEnv) {
	d := e.d
	call := func(person, method, path string, body any, global bool) xbindtest.Resp {
		t.Helper()
		p := "/api/" + paAgent + path
		if global {
			sep := "?"
			if strings.Contains(p, "?") {
				sep = "&"
			}
			p += sep + "xbin-partition=global"
		}
		return d.Call(t, method, p, body, e.fr(t, paAgent, person))
	}
	must := func(want int, person, method, path string, body any, global bool) xbindtest.Resp {
		t.Helper()
		r := call(person, method, path, body, global)
		if r.Status != want {
			t.Fatalf("%s: %s %s (global %v): %d %s (want %d)", person, method, path, global, r.Status, r, want)
		}
		return r
	}
	titled := func(person string, global bool, title string) []int64 {
		t.Helper()
		var out struct {
			Pinned, Items []struct {
				ID    int64
				Title string
			}
		}
		must(200, person, "GET", "/conversations?scope=mine", nil, global).Decode(t, &out)
		var ids []int64
		for _, it := range append(out.Pinned, out.Items...) {
			if it.Title == title {
				ids = append(ids, it.ID)
			}
		}
		return ids
	}

	var x struct{ ID int64 }
	must(200, "alice", "POST", "/ask", map[string]any{"text": "the moving plan",
		"share": map[string]any{"members": []map[string]string{{"user": "bob", "role": "participant"}}}}, true).Decode(t, &x)
	if x.ID <= 0 || x.ID >= pa2to40 {
		t.Fatalf("the shared conversation: %+v", x)
	}
	xbindtest.Eventually(t, 2*time.Minute, "the shared conversation answered", func() (bool, string) {
		var r paRun
		_ = json.Unmarshal(call("alice", "GET", fmt.Sprintf("/runs/%d", x.ID), nil, true).Body, &r)
		return r.Run.Status == "idle" && len(r.Messages) >= 3, fmt.Sprint(r.Run.Status, len(r.Messages))
	})
	const title = "moving plan (e2e)"
	must(200, "alice", "PATCH", fmt.Sprintf("/runs/%d", x.ID), map[string]string{"title": title}, true)
	stream := paFollow(t, d, e.fr(t, paAgent, "alice"), x.ID)
	xbindtest.Eventually(t, time.Minute, "alice's stream says hello", func() (bool, string) { return stream.count(0, "hello", nil) > 0, "" })

	// bob leaves: nobody else is in it — it moves to alice's own space,
	// looked at in both of her homes at every poll until it is there
	ownList := func() []int64 { return titled("alice", false, title) }
	globalList := func() []int64 { return titled("alice", true, title) }
	var to int64
	polls, both := 0, 0
	move := func() {
		must(200, "bob", "DELETE", fmt.Sprintf("/runs/%d/members/bob", x.ID), nil, true)
		xbindtest.Eventually(t, 3*time.Minute, "the conversation moved to alice's partition", func() (bool, string) {
			polls++
			atGlobal, own := paHomesLook(ownList, globalList)
			if len(atGlobal) > 0 && len(own) > 0 {
				both++
			}
			var m struct {
				State string
				To    int64
			}
			_ = json.Unmarshal(call("alice", "GET", fmt.Sprintf("/moves/%d", x.ID), nil, true).Body, &m)
			to = m.To
			return m.State == "moved" && len(own) == 1 && own[0] == m.To && len(atGlobal) == 0,
				fmt.Sprintf("move %+v, global %v, own %v", m, atGlobal, own)
		})
	}
	// The move runs inside one more look, between its two reads (its first
	// before bob leaves, its second once it moved): reads that straddle
	// every step of the move, which the look must not take for a moment
	// that listed it in both homes (paHomesLook)
	then := func(read func() []int64) func() []int64 {
		return func() []int64 {
			ids := read()
			if m := move; m != nil {
				move = nil
				m()
			}
			return ids
		}
	}
	if atGlobal, own := paHomesLook(then(ownList), then(globalList)); len(atGlobal) > 0 && len(own) > 0 {
		t.Errorf("BUG: a look the whole move ran through saw it in both of alice's homes: global %v, own %v", atGlobal, own)
	}
	if both > 0 {
		t.Errorf("BUG: listed in both of alice's homes at %d of %d looks", both, polls)
	}
	if to < pa2to40 {
		t.Fatalf("moved to %d (want one of alice's own ids)", to)
	}
	var y paRun
	must(200, "alice", "GET", fmt.Sprintf("/runs/%d", to), nil, false).Decode(t, &y)
	if y.Run.Owner != "alice" || !strings.Contains(fmt.Sprint(y.Messages), "the moving plan") {
		t.Errorf("the moved conversation: %+v", y)
	}
	if st := call("alice", "GET", fmt.Sprintf("/runs/%d", x.ID), nil, true).Status; st != 404 {
		t.Errorf("the shared copy after the move: %d, want 404", st)
	}
	// bob, at the global instance, learns nothing of alice's move and can't
	// drive it (done answers him as for an id with no move at all); nor can
	// alice's own page — xbind stamps it as her partition, but only her
	// partition's backend has the key the move was mailed with
	for _, c := range []struct {
		person, method, path string
		want                 int
		body                 string
	}{
		{"bob", "GET", "/moves/%d", 404, ""},
		{"bob", "GET", "/moves/%d/export", 404, ""},
		{"bob", "POST", "/moves/%d/done", 200, `"state":"gone"`},
		{"bob", "POST", "/moves/%d/abandon", 404, ""},
		{"bob", "GET", "/runs/%d", 404, ""},
		{"bob", "GET", "/runs/%d/raw?path=x", 404, ""},
		{"alice", "GET", "/moves/%d/export", 403, ""},
		{"alice", "POST", "/moves/%d/done", 403, ""},
		{"alice", "POST", "/moves/%d/abandon", 403, ""},
	} {
		body := any(nil)
		if c.method == "POST" {
			body = map[string]any{"to": to + 1}
		}
		if r := call(c.person, c.method, fmt.Sprintf(c.path, x.ID), body, true); r.Status != c.want || !strings.Contains(string(r.Body), c.body) {
			t.Errorf("BUG: %s's page, %s %s at the global instance: %d %s (want %d %s)", c.person, c.method, fmt.Sprintf(c.path, x.ID), r.Status, r, c.want, c.body)
		}
	}
	if st := call("bob", "POST", "/moves/99999/done", map[string]any{"to": to + 1}, true); st.Status != 200 || !strings.Contains(string(st.Body), `"state":"gone"`) {
		t.Errorf("bob's done on no move at all: %d %s (want the same as on alice's)", st.Status, st)
	}
	var after struct{ State string }
	must(200, "alice", "GET", fmt.Sprintf("/moves/%d", x.ID), nil, true).Decode(t, &after)
	if after.State != "moved" {
		t.Errorf("the tombstone after the refused calls: %+v", after)
	}
	xbindtest.Eventually(t, time.Minute, "alice's stream heard where it went", func() (bool, string) {
		n := stream.count(x.ID, "run", func(d json.RawMessage) bool { return strings.Contains(string(d), fmt.Sprintf(`"movedTo":%d`, to)) })
		return n > 0, stream.last(5)
	})
}

// paHomesLook is one look at a person's two homes for a moving
// conversation: what each lists of it — her own list first, then global's.
// The move takes it off global's list before her partition shows it (global
// answers done once it deleted it, and only then does the partition show
// its copy), so a look that saw it at her own and then still at global saw a
// moment that listed it twice. The other order sees "both" with no such
// moment: global's read before the delete, her own after the show.
func paHomesLook(own, global func() []int64) (atGlobal, mine []int64) {
	mine = own()
	return global(), mine
}

// TestPaHomesLookOrder: a look at alice's two homes reports the moving
// conversation in both only when some moment lists it in both. The move's
// steps, as her two lists show them, in the order the template makes them;
// the move goes on before, between and after the look's two reads in every
// way it can.
func TestPaHomesLookOrder(t *testing.T) {
	steps := []struct {
		name        string
		global, own bool
	}{
		{"asked at global, then imported hidden in her partition (homes_move.go moveIfUnshared, homes_move_user.go moveIn)", true, false},
		{"global's done deleted it, then answered (homes_move_out.go handleMoveDone, moveOut)", false, false},
		{"her partition showed its copy once done answered (homes_move_user.go moveConfirm)", false, true},
	}
	for _, s := range steps {
		if s.global && s.own {
			t.Fatalf("the move lists it in both homes at %q", s.name)
		}
	}
	for a := range steps {
		for b := a; b < len(steps); b++ {
			at, reads := a, 0
			read := func(global bool) func() []int64 {
				return func() []int64 {
					s := steps[at]
					if reads++; reads == 1 {
						at = b // the move goes on between the look's two reads
					}
					if global && s.global || !global && s.own {
						return []int64{1}
					}
					return nil
				}
			}
			if atGlobal, own := paHomesLook(read(false), read(true)); len(atGlobal) > 0 && len(own) > 0 {
				t.Errorf("a look saw it in both homes, though no moment lists it twice: its first read at %q, its second at %q", steps[a].name, steps[b].name)
			}
		}
	}
}
