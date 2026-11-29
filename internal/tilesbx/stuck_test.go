package tilesbx

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeProcFS writes a /proc of procs: pid → {ppid, comm, state, wchan, stack}.
func fakeProcFS(t *testing.T, procs map[int][5]string) string {
	t.Helper()
	root := t.TempDir()
	for pid, p := range procs {
		dir := filepath.Join(root, strconv.Itoa(pid))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		stat := strconv.Itoa(pid) + " (" + p[1] + ") " + p[2] + " " + p[0] + " 1 1 0 -1"
		files := map[string]string{"stat": stat, "wchan": p[3], "cmdline": "secret-token\x00--key=hunter2", "environ": "XBIN_TOKEN=secret"}
		if p[4] != "" {
			files["stack"] = p[4]
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Mkdir(filepath.Join(root, "self"), 0o755); err != nil { // not a pid: skipped
		t.Fatal(err)
	}
	return root
}

// A stop past endWait describes PID 1 and its descendants — pid, parent,
// comm (a comm with spaces and parentheses too), state, wait channel and,
// where readable, the top of the kernel stack — and nothing else of the
// host's; never a command line or an environment; at most max of them.
func TestDescribeProcs(t *testing.T) {
	root := fakeProcFS(t, map[int][5]string{
		100: {"1", "sandbox init", "S", "do_wait", ""},
		101: {"100", "fuse-overlayfs", "D", "request_wait_answer", "[<0>] request_wait_answer+0x13a/0x210\n[<0>] fuse_simple_request+0x18c/0x2c0\n"},
		102: {"101", "sh (x)", "D", "0", ""},
		103: {"102", "sleep", "Z", "", ""},
		200: {"1", "someone else", "R", "0", ""},
	})
	got := describeProcs(root, 100, 64, time.Now().Add(time.Second))
	want := `100 ppid 1 "sandbox init" S do_wait; 101 ppid 100 "fuse-overlayfs" D request_wait_answer stack request_wait_answer; ` +
		`102 ppid 101 "sh (x)" D -; 103 ppid 102 "sleep" Z -`
	if got != want {
		t.Errorf("describeProcs:\n got %s\nwant %s", got, want)
	}
	for _, leak := range []string{"secret", "hunter2", "XBIN_TOKEN", "someone else"} {
		if strings.Contains(got, leak) {
			t.Errorf("the description holds %q: %s", leak, got)
		}
	}
	if got := describeProcs(root, 100, 2, time.Now().Add(time.Second)); !strings.HasSuffix(got, "; +2 more") || strings.Count(got, "ppid") != 2 {
		t.Errorf("bounded at 2: %s", got)
	}
	if got := describeProcs(root, 100, 64, time.Now().Add(-time.Second)); !strings.Contains(got, "ran out of time") {
		t.Errorf("past its deadline: %s", got)
	}
	if got := describeProcs(root, 999, 64, time.Now().Add(time.Second)); got != "999 gone" {
		t.Errorf("a pid that's gone: %s", got)
	}
}
