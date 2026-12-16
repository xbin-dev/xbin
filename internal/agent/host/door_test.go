package host

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent/acp"
)

// doorRig is a host over pipes with `cat` (or script) as its agent and a
// door at sock: the test is the daemon (frames reads what the host sends
// it, send writes to the host) and the MCP client (dial).
type doorRig struct {
	h      *Host
	sock   string
	in     *io.PipeWriter
	frames chan *acp.Message
	errs   *safeBuf
	done   chan struct{} // closed when Run has returned
}

func newDoorRig(t *testing.T, script string) *doorRig {
	t.Helper()
	dir := shortDir(t)
	sock := filepath.Join(dir, "door", "mcp.sock")
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &doorRig{sock: sock, in: inW, frames: make(chan *acp.Message, 256), errs: &safeBuf{}, done: make(chan struct{})}
	r.h = New(inR, outW, r.errs)
	go func() { r.h.Run(); close(r.done) }()
	go func() {
		dec := acp.NewDecoder(outR)
		for {
			m, err := dec.Next()
			if err != nil {
				if err == acp.ErrBadLine {
					continue
				}
				close(r.frames)
				return
			}
			r.frames <- m
		}
	}()
	if script == "" {
		script = "cat"
	}
	spawn, _ := json.Marshal(acp.SpawnParams{Argv: []string{"sh", "-c", script}, Env: []string{"PATH=" + os.Getenv("PATH")}, Cwd: dir, MCPSock: sock})
	r.send(t, &acp.Message{Method: acp.MXbinSpawn, Params: spawn})
	r.until(t, func(m *acp.Message) bool { return m.Method == acp.MXbinHello })
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			t.Error("the host did not end")
		}
	})
	return r
}

// shortDir is a temporary directory with a short path (a unix socket's is
// at most 107 bytes; t.TempDir's can be longer).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "door")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func (r *doorRig) send(t *testing.T, m *acp.Message) {
	t.Helper()
	var b bytes.Buffer
	_ = acp.Encode(&b, m)
	if _, err := r.in.Write(b.Bytes()); err != nil {
		t.Fatal(err)
	}
}

// until reads the host's frames to the daemon until one matches (5 s).
func (r *doorRig) until(t *testing.T, pred func(m *acp.Message) bool) *acp.Message {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-r.frames:
			if !ok {
				t.Fatal("the host closed its pipe")
			}
			if pred(m) {
				return m
			}
		case <-deadline:
			t.Fatalf("not seen; host notes:\n%s", r.errs.String())
		}
	}
}

// none checks no frame matching pred arrives within d.
func (r *doorRig) none(t *testing.T, d time.Duration, pred func(m *acp.Message) bool) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case m, ok := <-r.frames:
			if !ok {
				return
			}
			if pred(m) {
				t.Fatalf("an unexpected frame reached the daemon: %s %s %s %v", m.ID, m.Method, m.Result, m.Error)
			}
		case <-deadline:
			return
		}
	}
}

func isMCP(m *acp.Message) bool { return m.Method == acp.MXbinMCP }

// mcpClient is one connection to the door, as the relay makes it.
type mcpClient struct {
	c   net.Conn
	mu  sync.Mutex
	got map[string]*acp.Message
	ch  chan struct{}
}

func (r *doorRig) dial(t *testing.T) *mcpClient {
	t.Helper()
	c, err := net.Dial("unix", r.sock)
	if err != nil {
		t.Fatal(err)
	}
	mc := &mcpClient{c: c, got: map[string]*acp.Message{}, ch: make(chan struct{}, 64)}
	go func() {
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			var m acp.Message
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				mc.mu.Lock()
				mc.got[string(m.ID)] = &m
				mc.mu.Unlock()
				mc.ch <- struct{}{}
			}
		}
		close(mc.ch)
	}()
	t.Cleanup(func() { c.Close() })
	return mc
}

func (mc *mcpClient) req(t *testing.T, id, method, params string) {
	t.Helper()
	line := `{"jsonrpc":"2.0","id":` + id + `,"method":"` + method + `"`
	if params != "" {
		line += `,"params":` + params
	}
	if _, err := mc.c.Write([]byte(line + "}\n")); err != nil {
		t.Fatal(err)
	}
}

// answer waits for the answer to id (5 s).
func (mc *mcpClient) answer(t *testing.T, id string) *acp.Message {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		mc.mu.Lock()
		m := mc.got[id]
		mc.mu.Unlock()
		if m != nil {
			return m
		}
		select {
		case _, ok := <-mc.ch:
			if !ok {
				t.Fatalf("the connection closed before the answer to %s", id)
			}
		case <-deadline:
			t.Fatalf("no answer to %s", id)
		}
	}
}

// A call on the socket becomes the host's own _xbin/mcp request, under an
// id of its namespace; the daemon's answer goes back to the caller and
// never to the agent (cat would echo it to the daemon); the socket is the
// session user's alone.
func TestDoorRelaysACallAndKeepsTheAnswer(t *testing.T) {
	r := newDoorRig(t, "")
	fi, err := os.Stat(r.sock)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the socket: %v %v", fi.Mode(), err)
	}
	if di, _ := os.Stat(filepath.Dir(r.sock)); di.Mode().Perm() != 0o700 {
		t.Fatalf("its directory: %v", di.Mode())
	}
	mc := r.dial(t)
	mc.req(t, "7", "tools/list", `{"cursor":"c"}`)
	call := r.until(t, isMCP)
	var p acp.MCPParams
	if err := json.Unmarshal(call.Params, &p); err != nil || p.Method != "tools/list" || string(p.Params) != `{"cursor":"c"}` {
		t.Fatalf("the relayed call: %s", call.Params)
	}
	if !hostID(call.ID) || string(call.ID) != `"_xbin/mcp/1"` {
		t.Fatalf("the host's id: %s", call.ID)
	}
	r.send(t, &acp.Message{ID: call.ID, Result: json.RawMessage(`{"tools":[]}`)})
	if m := mc.answer(t, "7"); string(m.Result) != `{"tools":[]}` || m.Error != nil {
		t.Fatalf("the answer: %+v", m)
	}
	// cat echoes whatever reaches the agent: the daemon's answer to the host never did
	r.none(t, 300*time.Millisecond, func(m *acp.Message) bool { return string(m.ID) == `"_xbin/mcp/1"` })
	// a method outside the closed set is answered here; the daemon never sees it
	mc.req(t, `"d"`, "server/discover", "")
	mc.req(t, `"r"`, "resources/list", "")
	if m := mc.answer(t, `"d"`); m.Error == nil || m.Error.Code != acp.ErrNotFound {
		t.Fatalf("server/discover: %+v", m)
	}
	if m := mc.answer(t, `"r"`); m.Error == nil || m.Error.Code != acp.ErrNotFound {
		t.Fatalf("resources/list: %+v", m)
	}
	// a notification is dropped
	_, _ = mc.c.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	r.none(t, 300*time.Millisecond, isMCP)
}

// The agent can't speak for the host: an _xbin/mcp frame from it is
// dropped (a request answered "method not found"), and a request of its
// under an id of the host's namespace is refused, so the daemon never
// sees either.
func TestDoorAgentCannotUseTheHostsVocabulary(t *testing.T) {
	forged := `{"jsonrpc":"2.0","id":5,"method":"_xbin/mcp","params":{"method":"tools/call","params":{"name":"x"}}}`
	squat := `{"jsonrpc":"2.0","id":"_xbin/mcp/1","method":"session/request_permission","params":{}}`
	marker := `{"jsonrpc":"2.0","method":"session/update","params":{"marker":"after"}}`
	r := newDoorRig(t, "echo '"+forged+"'; echo '"+squat+"'; echo '"+marker+"'; cat")
	var seen []*acp.Message
	r.until(t, func(m *acp.Message) bool {
		seen = append(seen, m)
		return strings.Contains(string(m.Params), `"marker":"after"`)
	})
	for _, m := range seen {
		if m.Method == acp.MXbinMCP || m.Method == acp.MRequestPermission {
			t.Fatalf("the agent's frame reached the daemon: %s %s", m.Method, m.Params)
		}
	}
	// what the host answered the agent comes back through cat, as the agent's answers
	refusals := map[string]string{}
	r.until(t, func(m *acp.Message) bool {
		if m.IsResponse() && m.Error != nil {
			refusals[string(m.ID)] = m.Error.Message
		}
		return len(refusals) == 2
	})
	if !strings.Contains(refusals["5"], "method not found: _xbin/mcp") || !strings.Contains(refusals[`"_xbin/mcp/1"`], "agent host's") {
		t.Fatalf("the agent's answers: %v", refusals)
	}
	notes := r.errs.String()
	if !strings.Contains(notes, "dropped a _xbin/mcp frame") || !strings.Contains(notes, "refused a session/request_permission request") {
		t.Fatalf("the host's notes: %s", notes)
	}
	// and the host's own door still works: its first id is _xbin/mcp/1 all the same
	mc := r.dial(t)
	mc.req(t, "1", "initialize", `{}`)
	call := r.until(t, isMCP)
	r.send(t, &acp.Message{ID: call.ID, Result: json.RawMessage(`{"ok":true}`)})
	if m := mc.answer(t, "1"); string(m.Result) != `{"ok":true}` {
		t.Fatalf("after the squat: %+v", m)
	}
}

// Calls run at once up to maxDoorCalls, each answered to its own caller
// whatever the order; one more is refused at once.
func TestDoorConcurrentCalls(t *testing.T) {
	r := newDoorRig(t, "")
	a, b := r.dial(t), r.dial(t)
	ids := map[string]string{} // host id → "<client>:<its id>"
	for i := 0; i < maxDoorCalls; i++ {
		c, name := a, "a"
		if i%2 == 1 {
			c, name = b, "b"
		}
		c.req(t, fmt.Sprint(i), "tools/call", fmt.Sprintf(`{"n":%d}`, i))
		call := r.until(t, isMCP)
		var p acp.MCPParams
		_ = json.Unmarshal(call.Params, &p)
		if _, dup := ids[string(call.ID)]; dup {
			t.Fatalf("the host reused an id: %s", call.ID)
		}
		ids[string(call.ID)] = fmt.Sprintf("%s:%d:%s", name, i, p.Params)
	}
	a.req(t, "99", "tools/call", `{}`)
	if m := a.answer(t, "99"); m.Error == nil || !strings.Contains(m.Error.Message, "too many xbin tool calls at once") {
		t.Fatalf("one over: %+v", m)
	}
	for hid, who := range ids { // answered in map order: not the order asked
		_ = hid
		r.send(t, &acp.Message{ID: json.RawMessage(hid), Result: json.RawMessage(`{"for":"` + strings.ReplaceAll(who, `"`, `'`) + `"}`)})
	}
	for i := 0; i < maxDoorCalls; i++ {
		c, name := a, "a"
		if i%2 == 1 {
			c, name = b, "b"
		}
		m := c.answer(t, fmt.Sprint(i))
		if want := fmt.Sprintf(`{"for":"%s:%d:{'n':%d}"}`, name, i, i); string(m.Result) != want {
			t.Fatalf("call %d got %s, want %s", i, m.Result, want)
		}
	}
	// the slots are free again
	a.req(t, "100", "tools/list", "")
	call := r.until(t, isMCP)
	r.send(t, &acp.Message{ID: call.ID, Result: json.RawMessage(`{}`)})
	if m := a.answer(t, "100"); m.Error != nil {
		t.Fatalf("after: %+v", m)
	}
}

// A client that goes away mid-call cancels it at the daemon; a call the
// daemon doesn't answer in time is answered so, and cancelled there; an
// answer that comes after is dropped — never the agent's.
func TestDoorCancelAndTimeout(t *testing.T) {
	r := newDoorRig(t, "")
	mc := r.dial(t)
	mc.req(t, "1", "tools/call", `{"name":"slow"}`)
	call := r.until(t, isMCP)
	mc.c.Close()
	cancel := r.until(t, func(m *acp.Message) bool { return m.Method == acp.MXbinMCPCancel })
	var cp acp.MCPCancelParams
	if json.Unmarshal(cancel.Params, &cp) != nil || string(cp.ID) != string(call.ID) {
		t.Fatalf("the cancel names %s, want %s", cancel.Params, call.ID)
	}
	r.send(t, &acp.Message{ID: call.ID, Result: json.RawMessage(`{"late":true}`)}) // too late: dropped
	r.none(t, 300*time.Millisecond, func(m *acp.Message) bool { return strings.Contains(string(m.Result), "late") })

	old := doorCallTimeout
	doorCallTimeout = 200 * time.Millisecond
	t.Cleanup(func() { doorCallTimeout = old })
	mc2 := r.dial(t)
	mc2.req(t, "2", "tools/call", `{}`)
	call2 := r.until(t, isMCP)
	if m := mc2.answer(t, "2"); m.Error == nil || !strings.Contains(m.Error.Message, "did not answer within") {
		t.Fatalf("timeout: %+v", m)
	}
	cancel2 := r.until(t, func(m *acp.Message) bool { return m.Method == acp.MXbinMCPCancel })
	if !strings.Contains(string(cancel2.Params), string(call2.ID)) {
		t.Fatalf("the timeout's cancel: %s", cancel2.Params)
	}
}

// One frame over maxDoorLine closes that client's connection (others go
// on); the host gone, the socket and its directory go too.
func TestDoorBoundsAndCleanup(t *testing.T) {
	r := newDoorRig(t, "")
	big := r.dial(t)
	_, _ = big.c.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"x":"` + strings.Repeat("a", maxDoorLine) + `"}}` + "\n"))
	deadline := time.After(5 * time.Second)
	for open := true; open; {
		select {
		case _, open = <-big.ch:
		case <-deadline:
			t.Fatal("an oversized frame left its connection open")
		}
	}
	r.none(t, 200*time.Millisecond, isMCP)
	if !strings.Contains(r.errs.String(), "frame over") {
		t.Fatalf("not noted: %s", r.errs.String())
	}
	ok := r.dial(t)
	ok.req(t, "2", "tools/list", "")
	call := r.until(t, isMCP)
	r.send(t, &acp.Message{ID: call.ID, Result: json.RawMessage(`{}`)})
	ok.answer(t, "2")
	// the daemon leaves: the host ends, the socket and the directory it made go
	r.in.Close()
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the host did not end")
	}
	if _, err := os.Lstat(filepath.Dir(r.sock)); !os.IsNotExist(err) {
		t.Fatalf("the door's directory is left: %v", err)
	}
}

// A directory others may enter (or a link) is no place for the socket: no
// door, said in the session's log, and the agent runs all the same.
func TestDoorRefusesAnOpenDirectory(t *testing.T) {
	dir := shortDir(t)
	open := filepath.Join(dir, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	h := New(nil, io.Discard, io.Discard)
	if err := h.openDoor(filepath.Join(open, "mcp.sock")); err == nil || !strings.Contains(err.Error(), "not a private directory") {
		t.Fatalf("an open directory: %v", err)
	}
	link := filepath.Join(dir, "link")
	priv := filepath.Join(dir, "priv")
	_ = os.Mkdir(priv, 0o700)
	_ = os.Symlink(priv, link)
	if err := h.openDoor(filepath.Join(link, "mcp.sock")); err == nil {
		t.Fatal("a link to a directory was taken")
	}
	if err := h.openDoor("relative/mcp.sock"); err == nil {
		t.Fatal("a relative path was taken")
	}
	// through the spawn frame: noted, and the agent still starts
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errs := &safeBuf{}
	h2 := New(inR, outW, errs)
	go h2.Run()
	defer inW.Close()
	frames := make(chan *acp.Message, 16)
	go func() {
		dec := acp.NewDecoder(outR)
		for {
			m, err := dec.Next()
			if err != nil {
				return
			}
			frames <- m
		}
	}()
	spawn, _ := json.Marshal(acp.SpawnParams{Argv: []string{"cat"}, Env: []string{"PATH=" + os.Getenv("PATH")}, Cwd: dir, MCPSock: filepath.Join(open, "mcp.sock")})
	var b bytes.Buffer
	_ = acp.Encode(&b, &acp.Message{Method: acp.MXbinSpawn, Params: spawn})
	_, _ = inW.Write(b.Bytes())
	var said string
	for deadline := time.After(5 * time.Second); said == ""; {
		select {
		case m := <-frames:
			if m.Method == acp.MXbinLog {
				said = string(m.Params)
			}
		case <-deadline:
			t.Fatalf("no log line; notes: %s", errs.String())
		}
	}
	if !strings.Contains(said, "xbin's tools are not available") {
		t.Fatalf("the log line: %s", said)
	}
}

// A client's notifications/cancelled stops the one call it names, at the
// daemon too (_xbin/mcp-cancel naming the host's id for it), and no answer
// is sent for it; its other calls, and another client's call under the
// same id, go on. A cancel of an id nobody runs, or one that names no
// request (an object, null), does nothing; a second call under an id that
// still runs is refused.
func TestDoorClientCancelsOneCall(t *testing.T) {
	r := newDoorRig(t, "")
	a, b := r.dial(t), r.dial(t)
	hostIDs := map[string]json.RawMessage{} // "<client>:<id>" → the host's id
	for _, c := range []struct {
		mc   *mcpClient
		name string
		id   string
	}{{a, "a", "1"}, {a, "a", `"two"`}, {b, "b", "1"}} {
		c.mc.req(t, c.id, "tools/call", `{"name":"slow"}`)
		hostIDs[c.name+":"+c.id] = r.until(t, isMCP).ID
	}
	a.req(t, "1", "tools/call", `{"name":"again"}`)
	if m := a.answer(t, "1"); m.Error == nil || !strings.Contains(m.Error.Message, "already running") {
		t.Fatalf("a second call under a running id: %+v", m)
	}
	for _, junk := range []string{
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":99}}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":{"id":1}}}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":null}}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled"}`,
		`{"jsonrpc":"2.0","method":"notifications/progress","params":{"requestId":1}}`,
	} {
		_, _ = a.c.Write([]byte(junk + "\n"))
	}
	r.none(t, 300*time.Millisecond, func(m *acp.Message) bool { return m.Method == acp.MXbinMCPCancel })

	_, _ = a.c.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1,"reason":"user pressed esc"}}` + "\n"))
	cancel := r.until(t, func(m *acp.Message) bool { return m.Method == acp.MXbinMCPCancel })
	var cp acp.MCPCancelParams
	if json.Unmarshal(cancel.Params, &cp) != nil || string(cp.ID) != string(hostIDs["a:1"]) {
		t.Fatalf("the cancel names %s, want %s", cancel.Params, hostIDs["a:1"])
	}
	r.none(t, 300*time.Millisecond, func(m *acp.Message) bool { return m.Method == acp.MXbinMCPCancel })
	// the daemon answers all three: the cancelled one's answer goes nowhere
	for _, k := range []string{"a:1", `a:"two"`, "b:1"} {
		r.send(t, &acp.Message{ID: hostIDs[k], Result: json.RawMessage(`{"for":"` + strings.ReplaceAll(k, `"`, `'`) + `"}`)})
	}
	if m := a.answer(t, `"two"`); string(m.Result) != `{"for":"a:'two'"}` {
		t.Fatalf("a's other call: %+v", m)
	}
	if m := b.answer(t, "1"); string(m.Result) != `{"for":"b:1"}` {
		t.Fatalf("b's call under the same id: %+v", m)
	}
	time.Sleep(100 * time.Millisecond)
	a.mu.Lock()
	got := a.got["1"]
	a.mu.Unlock()
	if got != nil && got.Result != nil {
		t.Fatalf("the cancelled call was answered: %+v", got)
	}
	// its id is free again
	a.req(t, "1", "tools/list", "")
	call := r.until(t, isMCP)
	r.send(t, &acp.Message{ID: call.ID, Result: json.RawMessage(`{"tools":[]}`)})
	deadline := time.After(5 * time.Second)
	for {
		a.mu.Lock()
		m := a.got["1"]
		a.mu.Unlock()
		if m != nil && string(m.Result) == `{"tools":[]}` {
			break
		}
		select {
		case <-a.ch:
		case <-deadline:
			t.Fatal("no answer to the id used again")
		}
	}
}
