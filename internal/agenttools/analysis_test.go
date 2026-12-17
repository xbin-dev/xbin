package agenttools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// covers D356 (stage B) — the door's analysis gate: a hidden analysis
// session (Session.Analysis set) is offered the tools marked Analysis and
// no other, whatever their Offered says; every other session is never
// offered an analysis tool, whatever its Offered says.
func TestAnalysisToolsAreTheAnalysisSessionsAlone(t *testing.T) {
	r := New("v-test")
	every := func(Session) bool { return true }
	handle := func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
		return Result{Text: "ran for " + s.ID}, nil
	}
	r.MustRegister(Tool{Name: "plain", Description: "a tool every session has", Schema: objSchema, Handle: handle})
	r.MustRegister(Tool{Name: "plain_offered", Description: "a tool whose predicate offers it to all", Schema: objSchema, Offered: every, Handle: handle})
	r.MustRegister(Tool{Name: "traj_read", Description: "an analysis tool offered to all", Schema: objSchema, Analysis: true, Offered: every, Rules: "Read the trajectory.", Handle: handle})
	r.MustRegister(Tool{Name: "traj_bound", Description: "an analysis tool of analysis a1 only", Schema: objSchema, Analysis: true,
		Offered: func(s Session) bool { return s.Analysis == "a1" && s.ID == "s-an" }, Handle: handle})

	names := func(s Session) []string {
		var out []string
		for _, tl := range r.offered(s) {
			out = append(out, tl.Name)
		}
		return out
	}
	ctx := context.Background()
	call := func(s Session, name string) Result {
		raw, rerr := r.Serve(ctx, s, "tools/call", json.RawMessage(`{"name":"`+name+`","arguments":{}}`))
		if rerr != nil {
			t.Fatalf("tools/call %s: %v", name, rerr)
		}
		var res struct {
			Content []struct{ Text string }
			IsError bool
		}
		_ = json.Unmarshal(raw, &res)
		return Result{Text: res.Content[0].Text, IsError: res.IsError}
	}

	t.Run("an ordinary session never sees an analysis tool", func(t *testing.T) {
		s := Session{ID: "s-plain", Tile: "apps/x", Provider: "xbin", API: true}
		if got := strings.Join(names(s), ","); got != "plain,plain_offered" {
			t.Fatalf("offered %s", got)
		}
		for _, n := range []string{"traj_read", "traj_bound"} {
			if res := call(s, n); !res.IsError || !strings.Contains(res.Text, "not offered") {
				t.Fatalf("%s called from an ordinary session: %+v", n, res)
			}
		}
	})
	t.Run("the analysis session sees its tools and no other", func(t *testing.T) {
		s := Session{ID: "s-an", Tile: "apps/x", Provider: "xbin", Analysis: "a1"}
		if got := strings.Join(names(s), ","); got != "traj_read,traj_bound" {
			t.Fatalf("offered %s", got)
		}
		for _, n := range []string{"plain", "plain_offered"} {
			if res := call(s, n); !res.IsError || !strings.Contains(res.Text, "not offered") {
				t.Fatalf("%s called from the analysis session: %+v", n, res)
			}
		}
		if res := call(s, "traj_bound"); res.IsError || res.Text != "ran for s-an" {
			t.Fatalf("its own tool: %+v", res)
		}
		in := r.Instructions(s)
		if !strings.Contains(in, "the one trajectory under analysis") || !strings.Contains(in, "Read the trajectory.") || strings.Contains(in, "`bx`") {
			t.Fatalf("its instructions: %q", in)
		}
	})
	t.Run("another analysis's session is offered only what is bound to it", func(t *testing.T) {
		s := Session{ID: "s-other", Analysis: "a2"}
		if got := strings.Join(names(s), ","); got != "traj_read" {
			t.Fatalf("offered %s", got)
		}
		if res := call(s, "traj_bound"); !res.IsError {
			t.Fatalf("another analysis called a1's tool: %+v", res)
		}
	})
}
