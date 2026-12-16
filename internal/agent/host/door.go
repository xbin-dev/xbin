package host

// door.go — the host's half of the door (D343): xbind's MCP server for
// this session. The agent starts `bx __agent-mcp --sock <MCPSock>` (relay.go)
// for the one server xbind names in session/new; the relay connects here,
// to a unix socket in a directory only the session's own user can enter
// (0700, made by the host under the sandbox's private /tmp, or by the
// daemon with isolation off), and every MCP call on it becomes a request
// of the host's own to the daemon — _xbin/mcp {method, params} — whose
// answer goes back on the socket. The daemon answers as the session whose
// host pipe the frame came on, so nothing here names a session or a tile.
//
// The rules that keep the door from being more than that:
//   - only initialize, tools/list and tools/call reach the daemon; anything
//     else on the socket is answered "method not found" here, notifications
//     are dropped — but one: notifications/cancelled, whose request id (and
//     nothing else) names a call of the same connection to cancel, as its
//     client going away would — and nothing on the socket is ever sent to
//     the agent;
//   - the host's requests take ids of its own namespace (hostID): an agent
//     request under such an id is refused (agentLoop), so the daemon's
//     answers to the host (taken in daemonLoop) are never the agent's, and
//     never reach it;
//   - bounded: one frame on the socket maxDoorLine, an answer maxDoorResult,
//     maxDoorCalls at once, maxDoorConns clients, a call doorCallTimeout —
//     and a call whose client goes away is cancelled at the daemon
//     (_xbin/mcp-cancel).

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/agent/acp"
)

const (
	doorIDPrefix  = acp.XbinPrefix // the host's own request ids: "_xbin/mcp/<n>"
	maxDoorLine   = 4 << 20        // one MCP frame on the socket, either way
	maxDoorResult = 2 << 20        // one answer from the daemon (its tools cap theirs lower)
	maxDoorCalls  = 8              // a session's calls in flight
	maxDoorConns  = 16             // MCP clients connected at once
)

// doorCallTimeout bounds one call: a build can take minutes (a var for the
// tests).
var doorCallTimeout = 15 * time.Minute

// doorMethods is the closed set of MCP methods that reach the daemon.
var doorMethods = map[string]bool{"initialize": true, "tools/list": true, "tools/call": true}

var errLineTooLong = errors.New("frame too long")

// door is the session's MCP socket and the host's calls in flight.
type door struct {
	h       *Host
	ln      *net.UnixListener
	path    string
	madeDir string // the directory the host made (it removes it); "" = the daemon's
	calls   chan struct{}
	conns   chan struct{}

	mu      sync.Mutex
	next    int64
	pending map[string]chan *acp.Message // the host's request id → its caller
	shut    bool
}

// openDoor listens at path: its directory is made 0700 if missing, and
// must be a real directory of this user that no one else may enter.
func (h *Host) openDoor(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("the socket path %q is not absolute", path)
	}
	dir := filepath.Dir(path)
	made := ""
	if err := os.Mkdir(dir, 0o700); err == nil {
		made = dir
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Geteuid() || fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s is not a private directory of this user (want a directory, mode 0700)", dir)
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&fs.ModeSocket == 0 {
			return fmt.Errorf("%s exists and is not a socket", path)
		}
		_ = os.Remove(path) // a socket left over in our own directory
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	d := &door{h: h, ln: ln, path: path, madeDir: made, calls: make(chan struct{}, maxDoorCalls),
		conns: make(chan struct{}, maxDoorConns), pending: map[string]chan *acp.Message{}}
	h.mu.Lock()
	h.door = d
	h.mu.Unlock()
	go d.serve()
	return nil
}

func (h *Host) doorRef() *door {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.door
}

// closeDoor stops listening and fails every call still waiting (the daemon
// is gone, or the host is ending).
func (h *Host) closeDoor() {
	d := h.doorRef()
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.shut {
		d.mu.Unlock()
		return
	}
	d.shut = true
	for id, ch := range d.pending {
		close(ch)
		delete(d.pending, id)
	}
	d.mu.Unlock()
	_ = d.ln.Close() // removes the socket file
	if d.madeDir != "" {
		_ = os.Remove(d.madeDir)
	}
}

// doorAnswer takes the daemon's answer to one of the host's requests.
func (h *Host) doorAnswer(m *acp.Message) {
	d := h.doorRef()
	if d == nil {
		return
	}
	k := hostKey(m.ID)
	d.mu.Lock()
	ch := d.pending[k]
	delete(d.pending, k)
	d.mu.Unlock()
	if ch != nil {
		ch <- m
	}
}

func (d *door) serve() {
	for {
		c, err := d.ln.AcceptUnix()
		if err != nil {
			return
		}
		if why := peerRefused(c); why != "" {
			d.h.note("door: refused a connection: " + why)
			_ = c.Close()
			continue
		}
		select {
		case d.conns <- struct{}{}:
		default:
			d.h.note(fmt.Sprintf("door: refused a connection: %d MCP clients are connected already", maxDoorConns))
			_ = c.Close()
			continue
		}
		go func() {
			defer func() { <-d.conns }()
			d.serveConn(c)
		}()
	}
}

// peerRefused: the socket's directory already keeps everyone else out;
// the kernel's word on who connected must agree ("" = it does).
func peerRefused(c *net.UnixConn) string {
	raw, err := c.SyscallConn()
	if err != nil {
		return err.Error()
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) { cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }); err != nil {
		return err.Error()
	}
	if cerr != nil {
		return cerr.Error()
	}
	if int(cred.Uid) != os.Geteuid() {
		return fmt.Sprintf("uid %d is not this session's", cred.Uid)
	}
	return ""
}

// serveConn is one MCP client: its requests in, the answers out, in any
// order; when it goes, what it still waits on is cancelled, and a call it
// cancels (notifications/cancelled) is cancelled alone.
func (d *door) serveConn(c *net.UnixConn) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
		_ = c.Close()
	}()
	var wmu sync.Mutex
	write := func(m *acp.Message) {
		wmu.Lock()
		defer wmu.Unlock()
		_ = acp.Encode(c, m)
	}
	var lmu sync.Mutex
	live := map[string]context.CancelFunc{} // this client's calls in flight, by its request id
	r := bufio.NewReaderSize(c, 64<<10)
	for {
		line, err := readLine(r, maxDoorLine)
		if err != nil {
			if errors.Is(err, errLineTooLong) {
				d.h.note(fmt.Sprintf("door: an MCP client sent a frame over %d bytes; its connection is closed", maxDoorLine))
			}
			return
		}
		var m acp.Message
		if json.Unmarshal(line, &m) != nil {
			continue // a line that is no frame: nothing to relay
		}
		if m.Method == mcpCancelled && !m.IsRequest() {
			// the client gave up on one of its calls: that call alone stops,
			// here and at the daemon (call's _xbin/mcp-cancel); its id is all
			// that is read of the notification
			if id, ok := cancelledID(m.Params); ok {
				lmu.Lock()
				stop := live[doorCallKey(id)]
				lmu.Unlock()
				if stop != nil {
					stop()
				}
			}
			continue
		}
		if !m.IsRequest() {
			continue // another notification, an answer: nothing to relay
		}
		if !doorMethods[m.Method] {
			write(&acp.Message{ID: m.ID, Error: &acp.Error{Code: acp.ErrNotFound, Message: "method not found: " + m.Method}})
			continue
		}
		key := doorCallKey(m.ID)
		lmu.Lock()
		_, dup := live[key]
		lmu.Unlock()
		if dup {
			write(&acp.Message{ID: m.ID, Error: &acp.Error{Code: acp.ErrInvalidReq, Message: "a call with this id is already running"}})
			continue
		}
		select {
		case d.calls <- struct{}{}:
		default:
			write(&acp.Message{ID: m.ID, Error: &acp.Error{Code: acp.ErrInternal,
				Message: fmt.Sprintf("too many xbin tool calls at once (%d): wait for one to finish", maxDoorCalls)}})
			continue
		}
		callCtx, stop := context.WithCancel(ctx)
		lmu.Lock()
		live[key] = stop
		lmu.Unlock()
		wg.Add(1)
		go func(m acp.Message) {
			defer wg.Done()
			defer func() { <-d.calls }()
			defer func() {
				lmu.Lock()
				delete(live, key)
				lmu.Unlock()
				stop()
			}()
			res, rerr := d.call(callCtx, m.Method, m.Params)
			if callCtx.Err() != nil {
				return // the client is gone, or cancelled it: nobody wants the answer (MCP: none is sent)
			}
			if rerr != nil {
				write(&acp.Message{ID: m.ID, Error: rerr})
				return
			}
			write(&acp.Message{ID: m.ID, Result: res})
		}(m)
	}
}

// doorCallKey is a client's request id as its connection's live map knows
// it: a string id by its value (however it was escaped), a number as
// written.
func doorCallKey(id json.RawMessage) string {
	var s string
	if json.Unmarshal(id, &s) == nil {
		return "s:" + s
	}
	return "r:" + strings.TrimSpace(string(id))
}

// call is one _xbin/mcp request to the daemon, under an id of the host's
// own, until its answer, the caller's end or doorCallTimeout.
func (d *door) call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *acp.Error) {
	ctx, cancel := context.WithTimeout(ctx, doorCallTimeout)
	defer cancel()
	ch := make(chan *acp.Message, 1)
	d.mu.Lock()
	if d.shut {
		d.mu.Unlock()
		return nil, &acp.Error{Code: acp.ErrInternal, Message: "the session is ending"}
	}
	d.next++
	id, _ := json.Marshal(fmt.Sprintf("%smcp/%d", doorIDPrefix, d.next))
	k := hostKey(id)
	d.pending[k] = ch
	d.mu.Unlock()
	drop := func() {
		d.mu.Lock()
		delete(d.pending, k)
		d.mu.Unlock()
	}
	p, _ := json.Marshal(acp.MCPParams{Method: method, Params: params})
	if err := d.h.daemon.Send(&acp.Message{ID: id, Method: acp.MXbinMCP, Params: p}); err != nil {
		drop()
		return nil, &acp.Error{Code: acp.ErrInternal, Message: "xbind is unreachable: " + err.Error()}
	}
	select {
	case resp, ok := <-ch:
		switch {
		case !ok:
			return nil, &acp.Error{Code: acp.ErrInternal, Message: "the session is ending"}
		case resp.Error != nil:
			return nil, resp.Error
		case len(resp.Result) > maxDoorResult:
			return nil, &acp.Error{Code: acp.ErrInternal, Message: fmt.Sprintf("xbind's answer is over %d bytes", maxDoorResult)}
		}
		return resp.Result, nil
	case <-ctx.Done():
		drop()
		_ = d.h.daemon.Notify(acp.MXbinMCPCancel, acp.MCPCancelParams{ID: id}) // what runs for it stops
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &acp.Error{Code: acp.ErrInternal, Message: fmt.Sprintf("xbind did not answer within %s", doorCallTimeout)}
		}
		return nil, &acp.Error{Code: acp.ErrCancelled, Message: "cancelled"}
	}
}

// hostID: a request id of the host's own namespace — a JSON string that
// starts "_xbin/" (however it is escaped).
func hostID(id json.RawMessage) bool {
	var s string
	return json.Unmarshal(id, &s) == nil && strings.HasPrefix(s, doorIDPrefix)
}

// hostKey is a host id as the pending map knows it: its string value.
func hostKey(id json.RawMessage) string {
	var s string
	_ = json.Unmarshal(id, &s)
	return s
}

// readLine is one line of at most max bytes (errLineTooLong past it); a
// last line without its newline counts at the end of the stream.
func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > max {
			return nil, errLineTooLong
		}
		line = append(line, frag...)
		switch {
		case err == nil:
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) > 0:
			return line, nil
		default:
			return nil, err
		}
	}
}
