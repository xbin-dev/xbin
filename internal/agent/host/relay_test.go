package host

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent/acp"
)

// relayRig runs Relay (`bx __agent-mcp`) against a fake host socket: the
// test writes the MCP client's lines and reads its answers; the fake host
// records what reaches it and answers with answer (nil: never).
type relayRig struct {
	toRelay  *io.PipeWriter
	answers  chan *acp.Message
	reached  chan *acp.Message
	hostConn chan net.Conn
	code     chan int
	errw     *safeBuf
}

func newRelayRig(t *testing.T, answer func(m *acp.Message) *acp.Message) *relayRig {
	t.Helper()
	sock := filepath.Join(shortDir(t), "mcp.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	r := &relayRig{answers: make(chan *acp.Message, 64), reached: make(chan *acp.Message, 64), hostConn: make(chan net.Conn, 1), code: make(chan int, 1), errw: &safeBuf{}}
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		r.hostConn <- c
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			var m acp.Message
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			r.reached <- &m
			if answer != nil {
				if a := answer(&m); a != nil {
					_ = acp.Encode(c, a)
				}
			}
		}
	}()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r.toRelay = inW
	go func() { r.code <- Relay([]string{"--sock", sock}, inR, outW, r.errw); outW.Close() }()
	go func() {
		dec := acp.NewDecoder(outR)
		for {
			m, err := dec.Next()
			if err != nil {
				if err == acp.ErrBadLine {
					continue
				}
				close(r.answers)
				return
			}
			r.answers <- m
		}
	}()
	t.Cleanup(func() { inW.Close() })
	return r
}

func (r *relayRig) line(t *testing.T, s string) {
	t.Helper()
	if _, err := r.toRelay.Write([]byte(s + "\n")); err != nil {
		t.Fatal(err)
	}
}

// reach is the next frame that reached the host (5 s).
func (r *relayRig) reach(t *testing.T) *acp.Message {
	t.Helper()
	select {
	case m := <-r.reached:
		return m
	case <-time.After(5 * time.Second):
		t.Fatalf("nothing reached the host; stderr: %s", r.errw.String())
	}
	return nil
}

func (r *relayRig) next(t *testing.T) *acp.Message {
	t.Helper()
	select {
	case m, ok := <-r.answers:
		if !ok {
			t.Fatal("the relay ended")
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatalf("no answer; stderr: %s", r.errw.String())
	}
	return nil
}

// The relay passes initialize, tools/list and tools/call to the host as
// they are, the host's answers back; it answers ping itself, drops
// notifications but notifications/cancelled, and refuses every other method
// without the host seeing it.
func TestRelay(t *testing.T) {
	r := newRelayRig(t, func(m *acp.Message) *acp.Message {
		return &acp.Message{ID: m.ID, Result: json.RawMessage(`{"via":"` + m.Method + `"}`)}
	})
	r.line(t, `{"jsonrpc":"2.0","id":0,"method":"server/discover","params":{}}`)
	if m := r.next(t); string(m.ID) != "0" || m.Error == nil || m.Error.Code != acp.ErrNotFound {
		t.Fatalf("server/discover: %+v", m)
	}
	r.line(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`)
	if m := r.next(t); string(m.ID) != "1" || string(m.Result) != `{"via":"initialize"}` {
		t.Fatalf("initialize: %+v", m)
	}
	got := <-r.reached
	if got.Method != "initialize" || !strings.Contains(string(got.Params), `"protocolVersion":"2025-11-25"`) {
		t.Fatalf("what reached the host: %s %s", got.Method, got.Params)
	}
	r.line(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	r.line(t, `{"jsonrpc":"2.0","id":"p","method":"ping"}`)
	if m := r.next(t); string(m.ID) != `"p"` || string(m.Result) != `{}` {
		t.Fatalf("ping: %+v", m)
	}
	r.line(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if m := r.next(t); string(m.Result) != `{"via":"tools/list"}` {
		t.Fatalf("tools/list: %+v", m)
	}
	r.line(t, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"xbin_docs","arguments":{}}}`)
	if m := r.next(t); string(m.Result) != `{"via":"tools/call"}` {
		t.Fatalf("tools/call: %+v", m)
	}
	r.line(t, `{"jsonrpc":"2.0","id":4,"method":"resources/list"}`)
	r.line(t, `not json`)
	if m := r.next(t); string(m.ID) != "4" || m.Error == nil || m.Error.Code != acp.ErrNotFound {
		t.Fatalf("resources/list: %+v", m)
	}
	if m := r.next(t); string(m.ID) != "null" || m.Error == nil || m.Error.Code != acp.ErrParse {
		t.Fatalf("a bad line: %+v", m)
	}
	for _, want := range []string{"tools/list", "tools/call"} { // and nothing else reached it
		if m := <-r.reached; m.Method != want {
			t.Fatalf("the host saw %s, want %s", m.Method, want)
		}
	}
	select {
	case m := <-r.reached:
		t.Fatalf("the host saw more: %s", m.Method)
	case <-time.After(100 * time.Millisecond):
	}
	// notifications/cancelled passes, rebuilt from its request id alone; one
	// that names no request, and a request under that method, don't
	r.line(t, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"x\u0031","reason":"esc","_meta":{"a":1},"more":true}}`)
	if m := r.reach(t); m.Method != "notifications/cancelled" || len(m.ID) != 0 || string(m.Params) != `{"requestId":"x\u0031"}` {
		t.Fatalf("a cancel reached the host as %s %s %s", m.ID, m.Method, m.Params)
	}
	r.line(t, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`)
	if m := r.reach(t); string(m.Params) != `{"requestId":7}` {
		t.Fatalf("a numeric id: %s", m.Params)
	}
	for _, junk := range []string{`{"requestId":{"x":1}}`, `{"requestId":null}`, `{"requestId":[1]}`, `{}`, `"x"`} {
		r.line(t, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":`+junk+`}`)
	}
	r.line(t, `{"jsonrpc":"2.0","id":5,"method":"notifications/cancelled","params":{"requestId":1}}`)
	if m := r.next(t); string(m.ID) != "5" || m.Error == nil || m.Error.Code != acp.ErrNotFound {
		t.Fatalf("a request named notifications/cancelled: %+v", m)
	}
	select {
	case m := <-r.reached:
		t.Fatalf("the host saw more: %s %s", m.Method, m.Params)
	case <-time.After(100 * time.Millisecond):
	}
	// the client closes its end: the relay ends, 0
	r.toRelay.Close()
	select {
	case code := <-r.code:
		if code != 0 {
			t.Fatalf("exit %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the relay outlived its client")
	}
}

// What the host sends that is not an answer never reaches the client; the
// host gone, the relay ends.
func TestRelayHostSide(t *testing.T) {
	r := newRelayRig(t, func(m *acp.Message) *acp.Message {
		return &acp.Message{ID: json.RawMessage(`9`), Method: "sampling/createMessage", Params: json.RawMessage(`{}`)}
	})
	r.line(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	<-r.reached
	select {
	case m := <-r.answers:
		t.Fatalf("a request from the host reached the client: %+v", m)
	case <-time.After(200 * time.Millisecond):
	}
	(<-r.hostConn).Close()
	select {
	case code := <-r.code:
		if code != 0 || !strings.Contains(r.errw.String(), "closed the connection") {
			t.Fatalf("exit %d: %s", code, r.errw.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the relay outlived the host")
	}
}

// Without --sock, or with nothing listening there, it says so and fails.
func TestRelayArguments(t *testing.T) {
	var errw safeBuf
	if code := Relay(nil, strings.NewReader(""), io.Discard, &errw); code != 2 || !strings.Contains(errw.String(), "usage") {
		t.Fatalf("no --sock: %d %s", code, errw.String())
	}
	errw = safeBuf{}
	if code := Relay([]string{"--sock=" + filepath.Join(shortDir(t), "none.sock")}, strings.NewReader(""), io.Discard, &errw); code != 1 || !strings.Contains(errw.String(), "not reachable") {
		t.Fatalf("nothing there: %d %s", code, errw.String())
	}
}
