package tilesbx

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A run's output past maxOutput keeps its first quarter in head and its
// last three quarters in tail, elided bytes between — the contract's
// example: maxOutput 65536 and 66560 bytes give 16384 + 49152, 1024 elided.
// Output that fits is all in head.
func TestHeadTail(t *testing.T) {
	stream := make([]byte, 66560)
	for i := range stream {
		stream[i] = 'a' + byte(i%26)
	}
	for _, chunk := range []int{1, 7, 4096, 66560} { // however it arrives
		h := newHeadTail(65536)
		for p := stream; len(p) > 0; {
			n := min(chunk, len(p))
			h.Write(p[:n])
			p = p[n:]
		}
		out := h.result()
		if len(out.Head) != 16384 || len(out.Tail) != 49152 || out.Elided != 1024 || out.Bytes != 66560 {
			t.Fatalf("chunks of %d: head %d, tail %d, elided %d, bytes %d", chunk, len(out.Head), len(out.Tail), out.Elided, out.Bytes)
		}
		if out.Head != string(stream[:16384]) || out.Tail != string(stream[66560-49152:]) {
			t.Fatalf("chunks of %d: head or tail isn't the stream's", chunk)
		}
	}
	h := newHeadTail(65536)
	h.Write(stream[:65536])
	if out := h.result(); len(out.Head) != 65536 || out.Tail != "" || out.Elided != 0 || out.Bytes != 65536 {
		t.Fatalf("output that fits: head %d, tail %d, elided %d", len(out.Head), len(out.Tail), out.Elided)
	}
	h = newHeadTail(65536)
	h.Write(stream[:65537])
	if out := h.result(); len(out.Head) != 16384 || len(out.Tail) != 49152 || out.Elided != 1 {
		t.Fatalf("one byte over: head %d, tail %d, elided %d", len(out.Head), len(out.Tail), out.Elided)
	}
	// a small cap, and an empty stream
	h = newHeadTail(10)
	h.Write([]byte("0123456789ABCDEFGHIJ"))
	if out := h.result(); out.Head != "01" || out.Tail != "CDEFGHIJ" || out.Elided != 10 || out.Bytes != 20 {
		t.Fatalf("a 10-byte cap: %+v", out)
	}
	if out := newHeadTail(10).result(); out.Head != "" || out.Bytes != 0 {
		t.Fatalf("nothing: %+v", out)
	}
}

// The bound is real on the path a run's output takes — io.Copy from the
// sandbox's stream socket into touchWriter — not only on a direct Write: a
// writer that is an io.ReaderFrom (as confine's buffer was, up to v0.3.85)
// gets the copy's ReadFrom instead of Write and keeps everything. Neither
// writer is one, and 3 MB down a real socket keeps head and tail in the
// bound.
func TestHeadTailBoundThroughCopy(t *testing.T) {
	for _, w := range []any{&headTail{}, touchWriter{}} {
		if _, ok := w.(io.ReaderFrom); ok {
			t.Fatalf("%T is an io.ReaderFrom: a copy into it skips the bound", w)
		}
	}
	a, b, err := socketPair()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	go func() {
		_, _ = a.Write(bytes.Repeat([]byte("x"), 3_000_000))
		a.Close()
	}()
	m := &Manager{now: time.Now}
	h := newHeadTail(65536)
	if _, err := io.Copy(touchWriter{m, &run{}, h}, b); err != nil {
		t.Fatal(err)
	}
	out := h.result()
	if len(out.Head)+len(out.Tail) > 65536 || cap(h.head)+cap(h.tail) > 2*65536 || out.Bytes != 3_000_000 || out.Elided != 3_000_000-65536 {
		t.Fatalf("3 MB through the copy: head %d, tail %d (room %d), elided %d, bytes %d", len(out.Head), len(out.Tail), cap(h.head)+cap(h.tail), out.Elided, out.Bytes)
	}
}

// socketPair is a connected pair of unix stream sockets, as net.Conns.
func socketPair() (net.Conn, net.Conn, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	var cs [2]net.Conn
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "pair")
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			return nil, nil, err
		}
		cs[i] = c
	}
	return cs[0], cs[1], nil
}

// A run's text is UTF-8 with invalid bytes replaced — the bytes a head or
// tail cut splits included.
func TestHeadTailUTF8(t *testing.T) {
	h := newHeadTail(1 << 10)
	h.Write([]byte("ok \xff done"))
	if out := h.result(); out.Head != "ok \uFFFD done" || out.Bytes != 9 {
		t.Fatalf("invalid bytes: %q", out.Head)
	}
	h = newHeadTail(8) // head 2 bytes: "€" (3 bytes) is cut
	h.Write([]byte("€uro and more text"))
	out := h.result()
	if out.Head != "\uFFFD" || out.Tail != "e text" || out.Bytes != 20 {
		t.Fatalf("a cut character: %+v", out)
	}
	if !bytes.Equal([]byte(out.Head), []byte("\uFFFD")) {
		t.Fatal("not valid UTF-8")
	}
}

func TestSignalWords(t *testing.T) {
	for n, want := range map[int]string{9: "KILL", 15: "TERM", 2: "INT", 1: "HUP", 11: "SEGV", 40: "SIG40"} {
		if got := signalWord(n); got != want {
			t.Errorf("signalWord(%d) = %q, want %q", n, got, want)
		}
	}
}

// A command's environment: IN_SANDBOX always, SANDBOX_ID, SANDBOX_NAME and
// HOME from xbind, then defaults.env and the command's own over them; never
// an XBIN_* variable.
func TestSessionEnv(t *testing.T) {
	d := &Def{Name: "sb-1", Defaults: Defaults{Env: map[string]string{"SANDBOX_NAME": "My box", "A": "def", "XBIN_TOKEN": "x"}}}
	env := strings.Join(sessionEnv(d, nil, map[string]string{"A": "cmd", "IN_SANDBOX": "0", "xbin_gateway": "y"}, nil), "\n")
	for _, want := range []string{"IN_SANDBOX=1", "SANDBOX_ID=sb-1", "SANDBOX_NAME=My box", "HOME=/root", "A=cmd", "PATH=" + defaultPATH} {
		if !strings.Contains("\n"+env+"\n", "\n"+want+"\n") {
			t.Errorf("no %s in\n%s", want, env)
		}
	}
	if strings.Contains(strings.ToUpper(env), "XBIN_") {
		t.Errorf("an xbin variable got through:\n%s", env)
	}
	u := uint32(1000)
	if env := strings.Join(sessionEnv(d, nil, nil, &u), "\n"); !strings.Contains(env, "HOME=/\n") {
		t.Errorf("a non-root user's HOME:\n%s", env)
	}
	d.Defaults.Env["HOME"] = "/home/dev"
	if env := strings.Join(sessionEnv(d, nil, nil, &u), "\n"); !strings.Contains(env, "HOME=/home/dev") {
		t.Errorf("defaults.env's HOME:\n%s", env)
	}
	// the rootfs toolchains are on PATH (D134), and what the rootfs adds
	// sits under defaults.env and the command's own
	if !strings.Contains(defaultPATH, "/usr/local/node/bin") || !strings.Contains(defaultPATH, "/usr/local/go/bin") {
		t.Errorf("PATH lacks the rootfs toolchains: %s", defaultPATH)
	}
	rootfs := map[string]string{"PLAYWRIGHT_BROWSERS_PATH": "/usr/local/ms-playwright", "A": "rootfs"}
	env = strings.Join(sessionEnv(d, rootfs, nil, nil), "\n")
	for _, want := range []string{"PLAYWRIGHT_BROWSERS_PATH=/usr/local/ms-playwright", "A=def"} {
		if !strings.Contains("\n"+env+"\n", "\n"+want+"\n") {
			t.Errorf("no %s in\n%s", want, env)
		}
	}
}

// The LLM connector's two variables are the only ones of xbind's a command
// may carry — a command's, never a definition's defaults.
func TestConnectorEnv(t *testing.T) {
	conn := map[string]string{"XBIN_LLM_URL": "http://10.0.2.2:4180/v1", "XBIN_LLM_KEY": "xbl_k", "A": "1"}
	if err := checkCommandEnv(conn); err != nil {
		t.Fatalf("a command with the connector's variables: %v", err)
	}
	for _, k := range []string{"XBIN_TOKEN", "XBIN_LLM_KEYS", "xbin_llm_key", "XBIN_GATEWAY"} {
		if err := checkCommandEnv(map[string]string{k: "x", "XBIN_LLM_KEY": "xbl_k"}); err == nil {
			t.Errorf("a command with %s passed", k)
		}
	}
	if err := checkEnv(conn, "defaults.env"); err == nil {
		t.Error("the connector's variables passed as a definition's defaults")
	}
	d := &Def{Name: "sb-1", Defaults: Defaults{Env: map[string]string{"XBIN_LLM_KEY": "stored"}}}
	env := "\n" + strings.Join(sessionEnv(d, nil, conn, nil), "\n") + "\n"
	for _, want := range []string{"XBIN_LLM_URL=http://10.0.2.2:4180/v1", "XBIN_LLM_KEY=xbl_k", "A=1"} {
		if !strings.Contains(env, "\n"+want+"\n") {
			t.Errorf("no %s in%s", want, env)
		}
	}
	if env := strings.Join(sessionEnv(d, nil, nil, nil), "\n"); strings.Contains(env, "XBIN_") {
		t.Errorf("a stored connector variable got into a command:\n%s", env)
	}
}

// A terminal's command gets TERM, COLORTERM and LANG unless defaults.env or
// its own env names them; a command without a terminal gets none of them.
func TestTTYEnv(t *testing.T) {
	m := &Manager{}
	d := &Def{Name: "sb-1", Defaults: Defaults{Env: map[string]string{"LANG": "de_DE.UTF-8"}}}
	env := func(req ExecRequest) string {
		t.Helper()
		ex, err := m.checkExec(d, &req)
		if err != nil {
			t.Fatal(err)
		}
		return "\n" + strings.Join(ex.Env, "\n") + "\n"
	}
	got := env(ExecRequest{Cmd: "vi", TTY: true, Env: map[string]string{"COLORTERM": "24bit"}})
	for _, want := range []string{"TERM=xterm-256color", "COLORTERM=24bit", "LANG=de_DE.UTF-8", "IN_SANDBOX=1"} {
		if !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("a terminal's environment lacks %s:%s", want, got)
		}
	}
	delete(d.Defaults.Env, "LANG")
	if got := env(ExecRequest{Argv: []string{"sh", "-l"}, TTY: true}); !strings.Contains(got, "\nLANG=C.UTF-8\n") || !strings.Contains(got, "\nCOLORTERM=truecolor\n") {
		t.Errorf("a terminal's defaults:%s", got)
	}
	if got := env(ExecRequest{Cmd: "make"}); strings.Contains(got, "TERM=") || strings.Contains(got, "LANG=") {
		t.Errorf("a command without a terminal got a terminal's environment:%s", got)
	}
}

// rootfsEnv names Playwright's browsers only where the rootfs has them.
func TestRootfsEnv(t *testing.T) {
	root := t.TempDir()
	m := &Manager{rootfs: root}
	if env := m.rootfsEnv(); env != nil {
		t.Errorf("a rootfs without browsers: %v", env)
	}
	if err := os.MkdirAll(filepath.Join(root, "usr/local/ms-playwright"), 0o755); err != nil {
		t.Fatal(err)
	}
	if env := m.rootfsEnv(); env["PLAYWRIGHT_BROWSERS_PATH"] != "/usr/local/ms-playwright" {
		t.Errorf("a rootfs with browsers: %v", env)
	}
	if env := (&Manager{}).rootfsEnv(); env != nil {
		t.Errorf("no rootfs: %v", env)
	}
}
