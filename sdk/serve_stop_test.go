package xbin

import (
	"bufio"
	"context"
	"fmt"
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

// The backend of TestServeStop: this test binary again, as a tile's process.
// It says on stdout when a request is in a handler, and /slow answers only
// when it is told on stdin — so the test decides every order.
func serveStopChild() {
	getEnds = serveStopGet
	said := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			said <- sc.Text()
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /slow", func(w http.ResponseWriter, r *http.Request) {
		fmt.Println("in slow")
		<-said
		if r.Context().Err() != nil {
			fmt.Println("slow was cancelled")
		}
		_, _ = io.WriteString(w, "saved")
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: hello\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		fmt.Println("events ended")
	})
	mux.HandleFunc("GET /poll", func(w http.ResponseWriter, r *http.Request) {
		fmt.Println("in poll")
		<-r.Context().Done()
		fmt.Println("poll ended")
	})
	Serve(mux)
	fmt.Println("serve returned")
}

const serveStopGet = 300 * time.Millisecond

func TestMain(m *testing.M) {
	if os.Getenv("XBIN_TEST_SERVE_STOP") != "" {
		serveStopChild()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A backend told to stop answers what it holds before it exits: a save while
// people press Save lost their POSTs, each answered 502. A page's event
// stream doesn't hold it up, and a GET that only waits is told to end.
func TestServeStop(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s.sock")
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "XBIN_TEST_SERVE_STOP=1", "XBIN_SOCKET="+sock)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var heard []string
	hear := func(want string) {
		t.Helper()
		for deadline := time.After(20 * time.Second); ; {
			select {
			case l, open := <-lines:
				if !open {
					t.Fatalf("the backend ended before %q: %q", want, heard)
				}
				heard = append(heard, l)
				if l == want {
					return
				}
			case <-deadline:
				t.Fatalf("never said %q: %q", want, heard)
			}
		}
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		for { // (it listens a moment after it started)
			c, err := (&net.Dialer{}).DialContext(ctx, "unix", sock)
			if err == nil || ctx.Err() != nil {
				return c, err
			}
			time.Sleep(5 * time.Millisecond)
		}
	}}}
	type answer struct {
		code int
		body string
		err  error
	}
	ask := func(method, path, accept string) <-chan answer {
		ch := make(chan answer, 1)
		go func() {
			req, _ := http.NewRequest(method, "http://tile"+path, nil)
			req.Header.Set("Accept", accept)
			res, err := client.Do(req)
			if err != nil {
				ch <- answer{err: err}
				return
			}
			defer res.Body.Close()
			b, err := io.ReadAll(res.Body)
			ch <- answer{res.StatusCode, string(b), err}
		}()
		return ch
	}
	req, _ := http.NewRequest("GET", "http://tile/events", nil)
	req.Header.Set("Accept", "text/event-stream")
	stream, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	slow := ask("POST", "/slow", "")
	hear("in slow")
	poll := ask("GET", "/poll", "*/*")
	hear("in poll")

	stopped := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	hear("events ended") // while the POST is still being answered: the page is free to reconnect
	if b, err := io.ReadAll(stream.Body); err != nil || !strings.Contains(string(b), "hello") {
		t.Fatalf("the event stream didn't end cleanly: %q %v", b, err)
	}
	hear("poll ended")
	if d := time.Since(stopped); d < serveStopGet {
		t.Fatalf("a GET was told to end after %s, want %s", d, serveStopGet)
	}
	<-poll
	if _, err := io.WriteString(in, "answer\n"); err != nil {
		t.Fatal(err)
	}
	if got := <-slow; got.err != nil || got.code != 200 || got.body != "saved" {
		t.Fatalf("the POST it was answering when it was told to stop: %+v", got)
	}
	hear("serve returned")
	for l := range lines {
		heard = append(heard, l)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("it ended with %v", err)
	}
	if strings.Contains(strings.Join(heard, "\n"), "slow was cancelled") {
		t.Fatal("the POST's context was cancelled")
	}
	if _, err := net.Dial("unix", sock); err == nil {
		t.Fatal("it still listens")
	}
}
