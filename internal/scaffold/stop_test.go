package scaffold

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A new Python tile told to stop answers what it is answering before it
// exits: at each save, somebody may be waiting for it.
func TestPythonBackendAnswersWhatItHolds(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	dir := t.TempDir()
	in, goOn, sock := filepath.Join(dir, "in"), filepath.Join(dir, "go"), filepath.Join(dir, "s")
	src := strings.Replace(pythonTpl, "    def do_GET(self):\n", `    def do_GET(self):
        import time
        open("`+in+`", "w").close()
        while not os.path.exists("`+goOn+`"):
            time.sleep(0.005)
`, 1)
	file := filepath.Join(dir, "server.py")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py, file)
	cmd.Env, cmd.Stderr = append(os.Environ(), "XBIN_SOCKET="+sock), os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	exists := func(p string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(p); err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s", p)
			}
		}
	}
	exists(sock)
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (c net.Conn, err error) {
		for range 200 { // its name is there a moment before it listens
			if c, err = (&net.Dialer{}).DialContext(ctx, "unix", sock); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		return c, err
	}}}
	answer := make(chan string, 1)
	go func() {
		res, err := client.Get("http://tile/")
		if err != nil {
			answer <- err.Error()
			return
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			b = []byte(err.Error())
		}
		answer <- string(b)
	}()
	exists(in)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goOn, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if a := <-answer; a != `{"hello": null}` {
		t.Errorf("it answered %q", a)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("it ended with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("it never ended")
	}
}
