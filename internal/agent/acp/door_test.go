package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
)

// doorRig starts a session with door; the fake agent stands in for the
// host, whose own requests (_xbin/mcp) it sends on the same pipe.
func doorRig(t *testing.T, door Door) (*Client, *fakeAgent) {
	t.Helper()
	f, spawn := newFake(echoEnd)
	c := NewSession(nil, door, nil)
	cfg := agent.Config{Provider: agent.Provider{ID: "fake"}, Cwd: "/w/apps/x", Spawn: spawn, Perms: agent.NewPermissions(), Meta: map[string]string{"tile": "apps/x"}}
	if err := c.Start(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	collect(t, c, idle)
	return c, f
}

// hostCall is the host's _xbin/mcp request.
func hostCall(f *fakeAgent, method string, params any) (json.RawMessage, error) {
	raw, _ := json.Marshal(params)
	var res json.RawMessage
	err := f.conn.Call(MXbinMCP, MCPParams{Method: method, Params: raw}, &res)
	return res, err
}

func TestDoorAnswersTheSessionsCalls(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	_, f := doorRig(t, func(ctx context.Context, method string, params json.RawMessage) (any, *Error) {
		mu.Lock()
		seen = append(seen, method+" "+string(params))
		mu.Unlock()
		if method == "tools/call" {
			return nil, &Error{Code: ErrInvalidParam, Message: "no"}
		}
		return map[string]string{"answered": method}, nil
	})
	res, err := hostCall(f, "tools/list", map[string]int{"x": 1})
	if err != nil || string(res) != `{"answered":"tools/list"}` {
		t.Fatalf("tools/list: %s %v", res, err)
	}
	if _, err := hostCall(f, "tools/call", nil); err == nil || !strings.Contains(err.Error(), "no") {
		t.Fatalf("an error the door answered: %v", err)
	}
	// params that are not an _xbin/mcp call: refused, the door never asked
	var re *Error
	if err := f.conn.Call(MXbinMCP, map[string]int{"method": 3}, nil); !errors.As(err, &re) || re.Code != ErrInvalidParam {
		t.Fatalf("bad params: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(seen, "|") != `tools/list {"x":1}|tools/call null` {
		t.Fatalf("the door saw %q", seen)
	}
}

// A session made without a door answers the host at once: it has no tools.
func TestDoorlessSessionAnswers(t *testing.T) {
	f, spawn := newFake(echoEnd)
	c := NewFor(nil)
	if err := c.Start(context.Background(), agent.Config{Provider: agent.Provider{ID: "fake"}, Cwd: "/w", Spawn: spawn, Perms: agent.NewPermissions()}); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	collect(t, c, idle)
	if _, err := hostCall(f, "tools/list", nil); err == nil || !strings.Contains(err.Error(), "no xbin tools") {
		t.Fatalf("no door: %v", err)
	}
}

// A call runs off the read loop: the session keeps going while it waits;
// _xbin/mcp-cancel for its id cancels it; the session's end cancels the
// rest.
func TestDoorCancelAndSessionEnd(t *testing.T) {
	started := make(chan string, 4)
	ended := make(chan string, 4)
	c, f := doorRig(t, func(ctx context.Context, method string, params json.RawMessage) (any, *Error) {
		started <- method
		<-ctx.Done()
		ended <- method + ": " + ctx.Err().Error()
		return nil, &Error{Code: ErrInternal, Message: "cancelled"}
	})
	// the host's ids, as it makes them: strings of its own namespace
	send := func(id, method string) {
		raw, _ := json.Marshal(MCPParams{Method: method})
		_ = f.conn.Send(&Message{ID: json.RawMessage(id), Method: MXbinMCP, Params: raw})
	}
	send(`"_xbin/mcp/1"`, "tools/call")
	send(`"_xbin/mcp/2"`, "tools/list")
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("the calls never started")
		}
	}
	// the read loop is free: a prompt still runs a turn
	if err := c.Send(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	collect(t, c, func(e agent.Event) bool { return e.Type == agent.EvTurnEnd })
	// the first one's caller goes away (the id escaped differently: the same id)
	_ = f.conn.Notify(MXbinMCPCancel, MCPCancelParams{ID: json.RawMessage(`"_xbin\/mcp\/1"`)})
	select {
	case got := <-ended:
		if got != "tools/call: context canceled" {
			t.Fatalf("cancel: %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("_xbin/mcp-cancel did not cancel the call")
	}
	// the session ends: the other one ends with it
	c.Close()
	select {
	case got := <-ended:
		if got != "tools/list: context canceled" {
			t.Fatalf("session end: %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the session's end left a call running")
	}
}

// At most MaxDoorCalls at once; a door's panic is that call's error and
// the next call is answered.
func TestDoorLimitsAndPanic(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(gate) }) }
	defer release()
	held := make(chan struct{}, MaxDoorCalls)
	_, f := doorRig(t, func(ctx context.Context, method string, params json.RawMessage) (any, *Error) {
		switch method {
		case "panic":
			panic("boom")
		case "hold":
			held <- struct{}{}
			<-gate
		}
		return map[string]string{"ok": method}, nil
	})
	replies := make(chan error, MaxDoorCalls)
	for i := 0; i < MaxDoorCalls; i++ {
		go func() { _, err := hostCall(f, "hold", nil); replies <- err }()
	}
	for i := 0; i < MaxDoorCalls; i++ {
		select {
		case <-held:
		case <-time.After(5 * time.Second):
			t.Fatal("the held calls never all ran")
		}
	}
	if _, err := hostCall(f, "one-more", nil); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("too many xbin tool calls at once (%d)", MaxDoorCalls)) {
		t.Fatalf("over the limit: %v", err)
	}
	release()
	for i := 0; i < MaxDoorCalls; i++ {
		if err := <-replies; err != nil {
			t.Fatalf("a held call: %v", err)
		}
	}
	if _, err := hostCall(f, "panic", nil); err == nil || !strings.Contains(err.Error(), "xbind failed this call") {
		t.Fatalf("panic: %v", err)
	}
	if res, err := hostCall(f, "after", nil); err != nil || string(res) != `{"ok":"after"}` {
		t.Fatalf("after a panic: %s %v", res, err)
	}
}

// An id that is running, sent again, is refused: the door never runs two
// calls under one id.
func TestDoorDuplicateID(t *testing.T) {
	gate := make(chan struct{})
	started := make(chan struct{}, 2)
	_, f := doorRig(t, func(ctx context.Context, method string, params json.RawMessage) (any, *Error) {
		started <- struct{}{}
		<-gate
		return map[string]string{"ok": method}, nil
	})
	defer close(gate)
	raw, _ := json.Marshal(MCPParams{Method: "hold"})
	id := json.RawMessage(`"_xbin/mcp/7"`)
	answer := f.conn.Expect(id)
	_ = f.conn.Send(&Message{ID: id, Method: MXbinMCP, Params: raw})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first call never started")
	}
	_ = f.conn.Send(&Message{ID: id, Method: MXbinMCP, Params: raw})
	select {
	case m := <-answer:
		if m == nil || m.Error == nil || !strings.Contains(m.Error.Message, "already running") {
			t.Fatalf("the duplicate: %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the duplicate was not refused")
	}
	select {
	case <-started:
		t.Fatal("the door ran a second call under one id")
	case <-time.After(100 * time.Millisecond):
	}
}
