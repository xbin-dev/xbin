package confine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "first"}} {
		if _, err := Git(context.Background(), dir, nil, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

// Direct mode (isolation off): git runs with the hardened environment — the
// daemon's own global config never reaches a repo — and a failure carries
// git's words and exit code.
func TestGitDirect(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if Isolated() {
		t.Fatal("confinement is on in a unit test")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[alias]\n\tlog = nope\n[core]\n\tpager = false\n"), 0o644)
	t.Setenv("GIT_DIR", "/nonexistent") // the daemon's GIT_* never steer a tool
	dir := testRepo(t)
	out, err := GitRead(context.Background(), dir, "log", "--format=%s")
	if err != nil || strings.TrimSpace(out) != "first" {
		t.Fatalf("log: %q %v", out, err)
	}
	_, err = GitRead(context.Background(), dir, "rev-parse", "--verify", "-q", "nope^{commit}")
	if code, ok := ExitCode(err); !ok || code != 1 {
		t.Fatalf("a failing git: %v", err)
	}
	_, err = Run(context.Background(), Cmd{Argv: []string{"sleep", "5"}, Timeout: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout: %v", err)
	}
}

// XBIN_CONFINE_TRACE: every run, a failing one too, appends its line —
// start and end in Unix nanoseconds, sandboxed or not, the tool — and
// without the variable nothing is written.
func TestTraceRuns(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "confine.trace")
	t.Setenv("XBIN_CONFINE_TRACE", trace)
	before := time.Now().UnixNano()
	if _, err := Run(context.Background(), Cmd{Argv: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c", "exit 3"}}); err == nil {
		t.Fatal("exit 3 succeeded")
	}
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		t.Fatalf("the trace: %q", b)
	}
	for i, tool := range []string{"true", "sh"} {
		var start, end int64
		var sb int
		var got string
		if n, _ := fmt.Sscanf(lines[i], "%d %d %d %s", &start, &end, &sb, &got); n != 4 || got != tool || sb != 0 ||
			start < before || end < start || end > time.Now().UnixNano() {
			t.Errorf("line %d: %q (want a direct run of %s)", i, lines[i], tool)
		}
	}
	t.Setenv("XBIN_CONFINE_TRACE", "")
	if _, err := Run(context.Background(), Cmd{Argv: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(trace); string(b2) != string(b) {
		t.Errorf("a run without XBIN_CONFINE_TRACE traced: %q", b2)
	}
}

// MaxOutput bounds what xbind keeps of a tool's output — a tool run on a
// tile's data says as much as the tile's writer makes it say. Up to v0.3.85
// the bound was never applied: the buffer embedded bytes.Buffer, whose
// ReadFrom os/exec's copy prefers to Write, so the whole output was kept in
// xbind's memory whatever the cap. Direct here (isolation off); the same
// checks run in a sandbox in TestMaxOutputSandboxed.
func TestMaxOutput(t *testing.T) {
	if Isolated() {
		t.Fatal("confinement is on in a unit test")
	}
	checkMaxOutput(t)
	// nothing a writer can be asked for goes around Write
	var w any = &capped{max: 1}
	if _, ok := w.(io.ReaderFrom); ok {
		t.Error("capped is an io.ReaderFrom: a copy into it skips the cap")
	}
}

// checkMaxOutput is the output bound's contract, as Run keeps it however
// it runs the tool (direct, or in the sandbox a caller configured).
func checkMaxOutput(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	const max = 64 << 10

	// over the bound on stdout, by default: the first max bytes, a typed
	// error in a person's words, and the tool ended there — one that would
	// print forever (a pipeline: its processes too) ends at the bound, not
	// at the deadline, and xbind holds no more than the bound
	for _, argv := range [][]string{{"yes"}, {"sh", "-c", "yes | cat"}} {
		start := time.Now()
		res, err := Run(ctx, Cmd{Argv: argv, MaxOutput: max, Timeout: time.Minute})
		var oe *OutputCapError
		if !errors.As(err, &oe) || !errors.Is(err, ErrOutputCap) {
			t.Fatalf("%v over its bound: err %v, want an *OutputCapError", argv, err)
		}
		if want := argv[0] + " said more than 64 KiB: stopped"; oe.Tool != argv[0] || oe.Stream != "stdout" || oe.Max != max || err.Error() != want {
			t.Errorf("%v over its bound: %+v %q, want %q", argv, *oe, err, want)
		}
		if len(res.Stdout) != max || cap(res.Stdout) > max || strings.Trim(string(res.Stdout), "y\n") != "" {
			t.Errorf("%v over its bound: kept %d bytes (room for %d) of its stdout, want its first %d", argv, len(res.Stdout), cap(res.Stdout), max)
		}
		if took := time.Since(start); took > 15*time.Second {
			t.Errorf("%v over its bound ran on for %s: it was not ended at the bound", argv, took)
		}
	}
	// the default bound is 1 GiB — far past what a tool says of a real
	// tile: what the bound was at first (64 MiB) and a byte is kept whole
	if DefaultMaxOutput != 1<<30 || SizeWords(DefaultMaxOutput) != "1 GiB" {
		t.Errorf("the default bound is %s, want 1 GiB", SizeWords(DefaultMaxOutput))
	}
	res, err := Run(ctx, Cmd{Argv: []string{"head", "-c", fmt.Sprint(64<<20 + 1), "/dev/zero"}})
	if err != nil || len(res.Stdout) != 64<<20+1 {
		t.Errorf("64 MiB and a byte with the default bound: kept %d bytes, err %v; want all of it", len(res.Stdout), err)
	}

	// under or at the bound: everything, as ever
	res, err = Run(ctx, Cmd{Argv: []string{"sh", "-c", "printf abc; printf defgh >&2"}, MaxOutput: 4})
	if err != nil || string(res.Stdout) != "abc" || string(res.Stderr) != "defg" {
		t.Errorf("under the bound: stdout %q stderr %q err %v; want abc, defg (stderr cut at 4)", res.Stdout, res.Stderr, err)
	}
	res, err = Run(ctx, Cmd{Argv: []string{"printf", "abcd"}, MaxOutput: 4})
	if err != nil || string(res.Stdout) != "abcd" {
		t.Errorf("at the bound: stdout %q err %v", res.Stdout, err)
	}

	// stderr over its bound is diagnostics: dropped, no error, the tool
	// runs on to its end
	res, err = Run(ctx, Cmd{Argv: []string{"sh", "-c", "head -c 3000000 /dev/zero >&2; echo ran-on"}, MaxOutput: max})
	if err != nil || len(res.Stderr) != max || string(res.Stdout) != "ran-on\n" {
		t.Errorf("stderr over its bound: kept %d bytes of it, stdout %q, err %v; want %d, ran-on, no error", len(res.Stderr), res.Stdout, err, max)
	}

	// Truncate: stdout's first bytes, no error, the tool neither blocked nor
	// ended — its exit status is still its answer
	for code, want := range map[int]error{0: nil, 3: &ExitError{Code: 3, Stderr: "ran-on"}} {
		script := fmt.Sprintf("head -c 3000000 /dev/zero; echo ran-on >&2; exit %d", code)
		res, err = Run(ctx, Cmd{Argv: []string{"sh", "-c", script}, MaxOutput: max, Truncate: true})
		if fmt.Sprint(err) != fmt.Sprint(want) || len(res.Stdout) != max || cap(res.Stdout) > max || string(res.Stderr) != "ran-on\n" {
			t.Errorf("Truncate, exit %d: kept %d bytes, stderr %q, err %v; want %d, ran-on, %v", code, len(res.Stdout), res.Stderr, err, max, want)
		}
		if c, _ := ExitCode(err); c != code {
			t.Errorf("Truncate, exit %d: exit code %d", code, c)
		}
	}

	// git's wrappers pass the error on as it is: no "exit status" of the
	// kill in its place
	dir := testRepo(t)
	out, err := GitBytes(ctx, Cmd{Dir: dir, ReadOnlyDir: true, MaxOutput: 8}, "log", "--format=%H") // bind-ok: the test's own temporary repository
	if !errors.Is(err, ErrOutputCap) || err.Error() != "git said more than 8 bytes: stopped" || len(out) != 8 {
		t.Errorf("git over its bound: %q, %v", out, err)
	}

	// What all runs in flight keep together is bounded too (totalMax): a
	// bound one run may reach alone is no bound on xbind's memory when a
	// tile's writer can start many. A run gives back what it held when it
	// returns, so nothing is held between runs.
	if n := held.Load(); n != 0 {
		t.Fatalf("%d bytes of output held with no run in flight", n)
	}
	defer func(old int64) { totalMax = old }(totalMax)
	totalMax = 100_000
	// a run whose stdout no longer fits is ended and fails — Truncate too,
	// which would otherwise answer a cut output as if it were whole
	for _, trunc := range []bool{false, true} {
		start := time.Now()
		res, err = Run(ctx, Cmd{Argv: []string{"sh", "-c", "yes | cat"}, MaxOutput: 1 << 20, Truncate: trunc, Timeout: time.Minute})
		var oe *OutputCapError
		want := "sh stopped: the tools xbind is running have together said more than 100000 bytes"
		if !errors.As(err, &oe) || !errors.Is(err, ErrOutputCap) || !oe.Total || err.Error() != want {
			t.Errorf("over the runs' total (Truncate %v): err %v, want %q", trunc, err, want)
		}
		if len(res.Stdout) > 100_000 {
			t.Errorf("over the runs' total (Truncate %v): kept %d bytes, more than the total", trunc, len(res.Stdout))
		}
		if took := time.Since(start); took > 15*time.Second {
			t.Errorf("over the runs' total (Truncate %v): ran on for %s, not ended there", trunc, took)
		}
		if n := held.Load(); n != 0 {
			t.Fatalf("%d bytes still held after the run returned", n)
		}
	}
	// with the total taken by other runs: stderr is dropped and the tool
	// runs on to its own answer; any stdout fails the run
	if !holdOutput(100_000) {
		t.Fatal("the whole total could not be taken with nothing held")
	}
	res, err = Run(ctx, Cmd{Argv: []string{"sh", "-c", "head -c 5000 /dev/zero >&2; exit 3"}})
	if c, _ := ExitCode(err); c != 3 || len(res.Stderr) != 0 || len(res.Stdout) != 0 {
		t.Errorf("stderr with the total taken: exit %d (err %v), kept %d of stderr; want exit 3 and none", c, err, len(res.Stderr))
	}
	if _, err = Run(ctx, Cmd{Argv: []string{"printf", "a"}}); !errors.Is(err, ErrOutputCap) {
		t.Errorf("a byte of stdout with the total taken: err %v, want the output bound's", err)
	}
	held.Add(-100_000)
	if n := held.Load(); n != 0 {
		t.Fatalf("%d bytes held at the end", n)
	}
	// and with room again, a run is whole
	if res, err = Run(ctx, Cmd{Argv: []string{"printf", "abc"}}); err != nil || string(res.Stdout) != "abc" {
		t.Errorf("after the total was given back: %q, %v", res.Stdout, err)
	}
}
