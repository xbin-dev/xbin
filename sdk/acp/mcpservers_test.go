package acp

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Config.MCPServers go with session/new and with session/load, as the
// schema's stdio server: args and env lists, never null. Without any the
// field is the empty list every session has always sent (the default
// golden, TestDefaultWireGolden).
func TestMCPServersSent(t *testing.T) {
	servers := []MCPServer{{Name: "xbin", Command: "/opt/xbin/bin/bx", Args: []string{"__agent-mcp", "--sock", "/tmp/d/mcp.sock"}}, {Name: "bare", Command: "/bin/x"}}
	want := `"mcpServers":[{"name":"xbin","command":"/opt/xbin/bin/bx","args":["__agent-mcp","--sock","/tmp/d/mcp.sock"],"env":[]},{"name":"bare","command":"/bin/x","args":[],"env":[]}]`
	for _, resume := range []string{"", "s-0"} {
		c, _, rec, err := startWith(t, ClientOptions{}, nil, Config{MCPServers: servers, ResumeID: resume})
		if err != nil {
			t.Fatal(err)
		}
		collect(t, c, idle)
		c.Close()
		method := `"method":"session/new"`
		if resume != "" {
			method = `"method":"session/load"`
		}
		var frame string
		for _, f := range rec.all() {
			if strings.Contains(f, method) {
				frame = f
			}
		}
		if !strings.Contains(frame, want) {
			t.Fatalf("%s carries\n%s\nwant %s", method, frame, want)
		}
	}
}

// OnExtRequest takes a request the client does not handle and answers it
// later, from another goroutine; one it does not take, and every such
// request without the seam, is method-not-found, as before.
func TestOnExtRequestSeam(t *testing.T) {
	release := make(chan struct{})
	var seenMeta string
	o := ClientOptions{OnExtRequest: func(cfg Config, m *Message, reply func(any, *Error)) bool {
		if m.Method != "_x/call" {
			return false
		}
		seenMeta = cfg.Meta["k"] // on the read loop: before the answer
		go func() {
			<-release
			reply(map[string]string{"echo": string(m.Params)}, nil)
		}()
		return true
	}}
	c, f, _, err := startWith(t, o, nil, Config{Meta: map[string]string{"k": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	collect(t, c, idle)
	got := make(chan string, 1)
	go func() {
		var res map[string]string
		if err := f.conn.Call("_x/call", map[string]int{"n": 1}, &res); err != nil {
			got <- "error: " + err.Error()
			return
		}
		got <- res["echo"]
	}()
	// the read loop goes on while the call waits: another request is answered meanwhile
	var rerr *Error
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.conn.CallCtx(ctx, "_x/other", nil, nil); err == nil {
		t.Fatal("a request the seam did not take was answered")
	} else if e, ok := err.(*Error); !ok || e.Code != CodeMethodNotFound {
		t.Fatalf("not taken: %v", err)
	} else {
		rerr = e
	}
	select {
	case s := <-got:
		t.Fatalf("answered before its reply: %s", s)
	default:
	}
	close(release)
	select {
	case s := <-got:
		if s != `{"n":1}` {
			t.Fatalf("the reply: %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the reply never came")
	}
	if seenMeta != "v" || !strings.Contains(rerr.Message, "_x/other") {
		t.Fatalf("cfg %q, refusal %q", seenMeta, rerr.Message)
	}
	// no seam: method not found
	c2, f2, _, err := startWith(t, ClientOptions{}, nil, Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	collect(t, c2, idle)
	if err := f2.conn.CallCtx(ctx, "_x/call", nil, nil); err == nil || !strings.Contains(err.Error(), "method not found") {
		t.Fatalf("without the seam: %v", err)
	}
}

// What a CLI needs to start the MCP servers it is given: Gemini starts
// none in a folder it doesn't trust; the others need nothing.
func TestMCPEnv(t *testing.T) {
	for _, p := range Providers() {
		got := p.MCPEnv
		switch p.ID {
		case "gemini":
			if len(got) != 1 || got["GEMINI_CLI_TRUST_WORKSPACE"] != "true" {
				t.Errorf("gemini's MCPEnv: %v", got)
			}
		default:
			if len(got) != 0 {
				t.Errorf("%s's MCPEnv: %v", p.ID, got)
			}
		}
	}
}
