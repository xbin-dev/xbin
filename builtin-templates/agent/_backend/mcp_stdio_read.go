// mcp_stdio_read.go — what a stdio MCP server writes (mcp_stdio.go): its
// stdout, one JSON-RPC message a line — answers to this client's calls, its
// notifications, requests of its own (ping), and noise, logged; a line over
// mcpStdioLineMax fails the call it answers — and its stderr, logged within
// mcpStdioLogMax, its last lines kept to say why it failed.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (p *stdioProc) readStdout(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, over, err := readLine(br, mcpStdioLineMax)
		if len(line) > 0 || over {
			p.handle(line, over)
		}
		if err != nil {
			return
		}
	}
}

func (p *stdioProc) readStderr(r io.Reader) {
	br := bufio.NewReaderSize(r, 4<<10)
	for {
		line, _, err := readLine(br, 2<<10)
		if s := strings.TrimSpace(string(line)); s != "" {
			p.tail.add(s)
			p.note("stderr: %s", s)
		}
		if err != nil {
			return
		}
	}
}

// readLine reads one line without its newline. A line over max isn't kept
// whole: its first and last mcpStdioKeep bytes are returned, over set.
func readLine(br *bufio.Reader, max int) (line []byte, over bool, err error) {
	var tail []byte
	keep := min(mcpStdioKeep, max)
	for {
		chunk, e := br.ReadSlice('\n')
		switch {
		case over:
			tail = lastBytes(append(tail, chunk...), keep)
		case len(line)+len(chunk) > max+1: // +1: its newline
			over = true
			tail = lastBytes(append(append([]byte(nil), line...), chunk...), keep)
			if n := keep - len(line); n > 0 {
				line = append(line, chunk[:min(n, len(chunk))]...)
			} else {
				line = line[:keep]
			}
		default:
			line = append(line, chunk...)
		}
		if e == bufio.ErrBufferFull {
			continue
		}
		if over {
			line = append(append(line, 0), tail...)
		}
		return bytes.TrimRight(line, "\r\n"), over, e
	}
}

func lastBytes(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return append([]byte(nil), b[len(b)-n:]...)
}

type stdioMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// handle routes one line from the server: an answer to its call, a
// notification, a request of the server's own, or noise (logged).
func (p *stdioProc) handle(line []byte, over bool) {
	if over {
		if id, ok := p.idIn(line); ok {
			p.deliver(id, stdioReply{over: true})
		} else {
			p.note("stdout: a message over %s, of no call waiting, was dropped", mcpSize(mcpStdioLineMax))
		}
		return
	}
	line = bytes.TrimSpace(line)
	var m stdioMsg
	if len(line) == 0 {
		return
	}
	if line[0] != '{' || json.Unmarshal(line, &m) != nil {
		p.note("stdout, not JSON-RPC: %s", line)
		return
	}
	hasID := len(m.ID) > 0 && string(m.ID) != "null"
	switch {
	case m.Method != "" && hasID:
		p.answer(m.ID, m.Method)
	case m.Method == "notifications/tools/list_changed":
		p.srv.markStale()
	case m.Method == "notifications/message":
		p.note("log: %s", m.Params)
	case m.Method != "": // progress, cancelled, resources…: nothing to do
	case hasID:
		id, err := strconv.ParseInt(string(m.ID), 10, 64)
		if err != nil {
			p.note("stdout: an answer to no call of ours (id %s)", m.ID)
			return
		}
		r := stdioReply{result: m.Result}
		if m.Error != nil {
			r.err = orStr(m.Error.Message, fmt.Sprintf("error %d", m.Error.Code))
		}
		p.deliver(id, r)
	}
}

func (p *stdioProc) deliver(id int64, r stdioReply) {
	p.pmu.Lock()
	ch := p.pending[id]
	delete(p.pending, id)
	p.pmu.Unlock()
	if ch != nil {
		ch <- r // buffered, one answer per call
	}
}

var stdioIDField = regexp.MustCompile(`(?:^|[^\\])"id"\s*:\s*(\d+)`)

// idIn finds whose answer an oversized line was: an id of a waiting call at
// its head (most encoders put id first) or its tail (TypeScript's SDK puts it
// last).
func (p *stdioProc) idIn(headTail []byte) (int64, bool) {
	head, tail, _ := bytes.Cut(headTail, []byte{0})
	var cands []int64
	if m := stdioIDField.FindSubmatch(head); m != nil {
		n, _ := strconv.ParseInt(string(m[1]), 10, 64)
		cands = append(cands, n)
	}
	if ms := stdioIDField.FindAllSubmatch(tail, -1); len(ms) > 0 {
		n, _ := strconv.ParseInt(string(ms[len(ms)-1][1]), 10, 64)
		cands = append(cands, n)
	}
	p.pmu.Lock()
	defer p.pmu.Unlock()
	for _, n := range cands {
		if _, ok := p.pending[n]; ok {
			return n, true
		}
	}
	return 0, false
}

// answer replies to a request of the server's own: ping, and nothing else
// (this client offers no roots, sampling or elicitation).
func (p *stdioProc) answer(id json.RawMessage, method string) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if method == "ping" {
		msg["result"] = map[string]any{}
	} else {
		msg["error"] = map[string]any{"code": -32601, "message": "method not found: this client offers no " + method}
	}
	mcpStdioGo(func() { // never on the reader: the server may be blocked writing to us
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = p.send(ctx, msg)
	})
}

// note logs one line of the server's, within mcpStdioLogMax per process.
func (p *stdioProc) note(format string, args ...any) {
	msg := mcpPlain(fmt.Sprintf(format, args...), 2<<10)
	n := p.logged.Add(int64(len(msg)))
	switch prev := n - int64(len(msg)); {
	case prev >= int64(mcpStdioLogMax):
		return
	case n >= int64(mcpStdioLogMax):
		logf("mcp %s: %s", p.srv.name, msg)
		logf("mcp %s: more output is not logged (over %s from this process); it is still read", p.srv.name, mcpSize(mcpStdioLogMax))
		return
	}
	logf("mcp %s: %s", p.srv.name, msg)
}

// tailWords is "; its last stderr: …" when it wrote any.
func (p *stdioProc) tailWords() string {
	if p == nil {
		return ""
	}
	if t := p.tail.String(); t != "" {
		return "; its last stderr: " + t
	}
	return ""
}

// stdioTail keeps a process's last stderr lines.
type stdioTail struct {
	mu    sync.Mutex
	lines []string
}

func (t *stdioTail) add(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, mcpPlain(s, 300))
	if len(t.lines) > 4 {
		t.lines = t.lines[len(t.lines)-4:]
	}
}

func (t *stdioTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, " | ")
}
