// The terminals of the UI tests' sandboxes (native/ios/UITests/
// XbinAgentSandboxesTests.swift). GET /sandboxes/<ref>/terminal?tab=<name> is
// a shell in a pty over a WebSocket, as the agent template's own relay is
// (its API.md): a tab's shell goes on without its page and what it said comes
// again when the page is back. GET /said tells a test what the shells said.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/ws"
)

const keep = 64 << 10 // of what a shell said

type shell struct {
	mu   sync.Mutex
	pty  *os.File
	said []byte
	page *ws.Conn
	size [2]uint16 // columns, rows
}

var (
	mu     sync.Mutex
	shells = map[string]*shell{}
)

func ioctl(f *os.File, op uintptr, p unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), op, uintptr(p)); e != 0 {
		return e
	}
	return nil
}

// start: an interactive shell with a prompt of its own and nobody's settings.
func start(name string) (*shell, error) {
	pty, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	var unlock, n int32
	if err = ioctl(pty, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err == nil {
		err = ioctl(pty, syscall.TIOCGPTN, unsafe.Pointer(&n))
	}
	if err != nil {
		pty.Close()
		return nil, err
	}
	tty, err := os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		pty.Close()
		return nil, err
	}
	defer tty.Close()
	c := exec.Command("bash", "--norc", "--noprofile", "-i")
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=/tmp", "TERM=xterm-256color", "LANG=C.UTF-8", "HISTFILE=", "PS1=" + name + " $ "}
	c.Dir, c.Stdin, c.Stdout, c.Stderr = "/tmp", tty, tty, tty
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		pty.Close()
		return nil, err
	}
	s := &shell{pty: pty}
	go s.read()
	go c.Wait()
	return s, nil
}

func (s *shell) read() {
	buf := make([]byte, 32<<10)
	for {
		n, err := s.pty.Read(buf)
		s.mu.Lock()
		s.said = append(s.said, buf[:n]...)
		s.said = s.said[max(0, len(s.said)-keep):]
		if s.page != nil && n > 0 {
			s.page.WriteMessage(ws.BinaryMessage, buf[:n])
		}
		if err != nil && s.page != nil {
			s.page.Close()
		}
		s.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func terminal(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	mu.Lock()
	s := shells[tab]
	if s == nil {
		var err error
		if s, err = start("api"); err != nil {
			mu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		shells[tab] = s
	}
	mu.Unlock()
	c, err := ws.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	s.mu.Lock()
	if s.page != nil {
		s.page.Close()
	}
	s.page = c
	c.WriteMessage(ws.BinaryMessage, s.said)
	s.mu.Unlock()
	for {
		typ, msg, err := c.ReadMessage()
		if err != nil {
			break
		}
		if typ == ws.BinaryMessage {
			s.pty.Write(msg)
			continue
		}
		var op struct {
			Op         string
			Cols, Rows uint16
		}
		if json.Unmarshal(msg, &op) == nil && op.Op == "resize" && op.Cols > 0 && op.Rows > 0 {
			ioctl(s.pty, syscall.TIOCSWINSZ, unsafe.Pointer(&[4]uint16{op.Rows, op.Cols}))
			s.mu.Lock()
			s.size = [2]uint16{op.Cols, op.Rows}
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	if s.page == c {
		s.page = nil
	}
	s.mu.Unlock()
}

// said: each shell's words and the size it was told, as the page shows it.
func said(w http.ResponseWriter, r *http.Request) {
	type one struct {
		Tab  string `json:"tab"`
		Said string `json:"said"`
		Cols uint16 `json:"cols"`
		Rows uint16 `json:"rows"`
		Open bool   `json:"open"`
	}
	out := []one{}
	mu.Lock()
	for tab, s := range shells {
		s.mu.Lock()
		out = append(out, one{tab, string(s.said), s.size[0], s.size[1], s.page != nil})
		s.mu.Unlock()
	}
	mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /said", said)
	mux.HandleFunc("GET /sandboxes/", terminal)
	xbin.Serve(mux)
}
