package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// screenStub records whose own screens it was asked to write.
type screenStub struct {
	planStub
	wrote *[]string
}

func (screenStub) PreviewScreen(auth.Principal, delegation.ChangeOp, []delegation.PlannedTile, func(string) bool) (delegation.ChangePreview, error) {
	return delegation.ChangePreview{}, nil
}

func (s screenStub) ApplyOwnScreen(p auth.Principal, _ delegation.ChangeOp, _ func(string) bool, _ string) (json.RawMessage, error) {
	*s.wrote = append(*s.wrote, p.UserID)
	return json.RawMessage(`{"screen":"me/x"}`), nil
}

// A line on a person's own screens is written only into the approving
// person's own layout, and only when they are the plan's own person: never
// from an admin's copy of a request, never by anyone else.
func TestScreenOwnLineOnlyByItsPerson(t *testing.T) {
	var wrote []string
	s := &Server{ChangeSets: screenStub{wrote: &wrote}}
	own := delegation.ChangeItem{ChangeOp: delegation.ChangeOp{Kind: delegation.KindScreenLayout, Args: json.RawMessage(`{"screen":"me/home","layout":["a"]}`)}}
	alice := auth.Principal{UserID: "alice", Via: "session"}
	for _, c := range []struct {
		name     string
		approver auth.Principal
		cs       delegation.ChangeSet
		ok       bool
	}{
		{"the plan's person", alice, delegation.ChangeSet{User: "alice"}, true},
		{"another person", auth.Principal{UserID: "bob", Via: "session"}, delegation.ChangeSet{User: "alice"}, false},
		{"an admin's copy of a request", auth.Principal{UserID: "bob", Via: "session"}, delegation.ChangeSet{User: "bob", From: "alice"}, false},
		{"a person's own copy that came from another", alice, delegation.ChangeSet{User: "alice", From: "carol"}, false},
		{"no person", auth.Principal{Via: "session"}, delegation.ChangeSet{User: ""}, false},
	} {
		wrote = nil
		it := own
		status, msg, _ := s.screenCallOut(context.Background(), c.approver, planAgent{}, &c.cs, &it, delegation.ChangePreview{})
		switch {
		case c.ok && (status != 200 || !slices.Equal(wrote, []string{"alice"})):
			t.Errorf("%s: %d %q %v", c.name, status, msg, wrote)
		case !c.ok && (status < 300 || len(wrote) != 0):
			t.Errorf("%s: applied (%d, wrote %v)", c.name, status, wrote)
		}
	}
}

// A shared screen's line is sent as its own route's call and no other: a
// call that names a person's layout (the audit's name for xbind's own
// write) would replace that layout whole, so it is never made.
func TestScreenSharedLineIsItsRouteAndNoOther(t *testing.T) {
	var wrote []string
	s := &Server{ChangeSets: screenStub{wrote: &wrote}}
	shared := delegation.ChangeItem{ChangeOp: delegation.ChangeOp{Kind: delegation.KindScreenLayout, Args: json.RawMessage(`{"screen":"org/acme/x","layout":["a"]}`)}}
	alice := auth.Principal{UserID: "alice", Via: "session"}
	for _, call := range []delegation.AdminCall{
		{Method: http.MethodPut, Path: "/prefs/layout", Body: json.RawMessage(`{"screen":"me/home"}`)},
		{Method: http.MethodDelete, Path: "/screens/org", Body: json.RawMessage(`{"id":"x","org":"acme"}`)},
		{Method: http.MethodPut, Path: "/screens/folders"},
		{},
	} {
		it := shared
		status, msg, out := s.screenCallOut(context.Background(), alice, planAgent{}, &delegation.ChangeSet{User: "alice"}, &it, delegation.ChangePreview{Call: call})
		if status < 300 || out != nil || len(wrote) != 0 || !strings.Contains(msg, "nothing was applied") {
			t.Errorf("%s %s: %d %q %s (wrote %v)", call.Method, call.Path, status, msg, out, wrote)
		}
	}
}

// The agent reads a screen line of a set xbind made (an undo) by its
// arguments only — never the tiles it was described with; a line of its
// own plan as proposed. Clients that can't draw the kinds can't apply them.
func TestScreenLinesForTheAgent(t *testing.T) {
	s := &Server{}
	it := delegation.ChangeItem{N: 1, ChangeOp: delegation.ChangeOp{Kind: delegation.KindScreenLayout, Args: json.RawMessage(`{"screen":"me/home","layout":["apps/a"]}`)},
		Line: "Arrange your screen “Home”: removes secret/b", Before: json.RawMessage(`{"tiles":["apps/a","secret/b"]}`), BeforeText: "secret/b", Result: delegation.ItemApplied}
	agent := delegateActor{user: "alice", agent: true, p: auth.Principal{UserID: "alice", Agent: "apps/q"}}
	undo := s.setFor(agent, delegation.ChangeSet{User: "alice", Items: []delegation.ChangeItem{it}})
	if bts, _ := json.Marshal(undo); strings.Contains(string(bts), "secret/b") || undo.Items[0].Line != "Arrange the screen me/home" || undo.Items[0].Result != delegation.ItemApplied {
		t.Errorf("an undo's line as the agent reads it: %s", bts)
	}
	mine := s.setFor(agent, delegation.ChangeSet{User: "alice", Agent: "apps/q", Items: []delegation.ChangeItem{it}})
	if mine.Items[0].Line != it.Line {
		t.Errorf("its own plan's line: %q", mine.Items[0].Line)
	}
	for _, k := range []string{delegation.KindScreenNew, delegation.KindScreenLayout, delegation.KindScreenSet} {
		cs := delegation.ChangeSet{Items: []delegation.ChangeItem{{ChangeOp: delegation.ChangeOp{Kind: k}}}}
		if got := knowsRefusal(cs, []int{1}, []string{"notes"}); !slices.Equal(got, []string{k}) {
			t.Errorf("%s from a client that doesn't know it: %v", k, got)
		}
	}
}
