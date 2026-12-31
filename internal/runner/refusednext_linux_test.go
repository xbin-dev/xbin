package runner

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// What a look at one tile's backends finds, on a /proc made for it.
func TestRefusedNextLook(t *testing.T) {
	const (
		ring  = "anon_inode:[io_uring]"
		node  = "00400000-00500000 r-xp 00000000 00:31 77      /usr/local/node/bin/node\n7f00-7f10 r-xp 00000000 00:31 78      /usr/lib/libc.so.6\n"
		cmake = "7f00-7f10 r-xp 00000000 00:31 77      /usr/lib/x86_64-linux-gnu/libuv.so.1.0.0\n"
		loop  = "7f00-7f10 r-xp 00000000 00:31 77      /usr/lib/python3/dist-packages/uvloop/loop.cpython-314-x86_64-linux-gnu.so\n"
		fio   = "7f00-7f10 r-xp 00000000 00:31 77      /usr/bin/fio\n7f10-7f20 rw-p 00000000 00:00 0      [stack]\n"
	)
	type process struct {
		ns   string   // its user namespace
		fds  []string // what it has open
		size string   // what fdinfo says of a ring
		maps string
	}
	for _, c := range []struct {
		what  string
		libuv bool // a Node or a Python tile
		procs []process
		want  string
	}{
		{"none of it", false, []process{{"a", []string{"socket:[1]", "anon_inode:[eventpoll]", "/x/" + ring}, "", fio}}, "map[]"},
		{"a ring", false, []process{{"a", []string{"socket:[1]", ring}, "SqMask:\t0x7\n", fio}}, "map[io_uring:1]"},
		{"a ring of a program it started", false, []process{{"a", nil, "", fio}, {"a", []string{ring}, "SqMask:\t0x7\n", fio}}, "map[io_uring:2]"},
		{"libuv's two in a Node tile", true, []process{{"a", []string{ring}, "SqMask:\t0xff\n", node}, {"a", []string{ring}, "SqMask:\t0x3f\n", node}}, "map[]"},
		{"another one in a Node tile", true, []process{{"a", []string{ring}, "SqMask:\t0x3ff\n", node}}, "map[io_uring:1]"},
		{"Node in another tile", false, []process{{"a", []string{ring}, "SqMask:\t0xff\n", node}}, "map[]"},
		{"a Node that was replaced since", false, []process{{"a", []string{ring}, "SqMask:\t0xff\n", strings.Replace(node, "node\n", "node (deleted)\n", 1)}}, "map[]"},
		{"CMake, which has libuv", false, []process{{"a", []string{ring}, "SqMask:\t0xff\n", cmake}}, "map[]"},
		{"Python with uvloop in another tile", false, []process{{"a", []string{ring}, "SqMask:\t0xff\n", loop}}, "map[]"},
		{"a program without libuv, a ring of that size", false, []process{{"a", []string{ring}, "SqMask:\t0xff\n", fio}}, "map[io_uring:1]"},
		{"Linux 5.16", true, []process{{"a", []string{ring}, "SqMask:\t\t0x7\n", node}}, "map[io_uring:1]"},
		{"Linux 5.15, which doesn't say the size", false, []process{{"a", []string{ring}, "SqThread:\t-1\n", fio}}, "map[io_uring:1]"},
		{"Linux 5.15 and Node", false, []process{{"a", []string{ring}, "SqThread:\t-1\n", node}}, "map[]"},
		{"a program that is ending", false, []process{{"a", []string{ring}, "", ""}}, "map[]"},
		{"a user namespace of its own", false, []process{{"a", nil, "", fio}, {"a", nil, "", fio}, {"b", nil, "", fio}}, "map[user namespaces:3]"},
		{"a first process that has ended", false, []process{{"", nil, "", fio}, {"b", nil, "", fio}}, "map[]"},
	} {
		proc, pids := t.TempDir(), []int{}
		for i, p := range c.procs {
			pids = append(pids, i+1)
			dir := filepath.Join(proc, strconv.Itoa(i+1))
			for _, d := range []string{"ns", "fd", "fdinfo"} {
				if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			links, files := map[string]string{}, map[string]string{"maps": p.maps}
			if p.ns != "" {
				links["ns/user"] = "user:[" + p.ns + "]"
			}
			for n, to := range p.fds {
				links["fd/"+strconv.Itoa(n)], files["fdinfo/"+strconv.Itoa(n)] = to, "pos:\t0\n"+p.size
			}
			for name, to := range links {
				if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			for name, s := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if got := fmt.Sprint(refusedNextOf(proc, pids, c.libuv, time.Now().Add(time.Hour))); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
		if uses := refusedNextOf(proc, pids, c.libuv, time.Now().Add(-time.Hour)); uses[useRing] != 0 {
			t.Errorf("%s: descriptors are read when the time for it is over", c.what)
		}
	}
}

// TestRefusedNextHelper is no test: it is the program TestRefusedNext starts
// as tiles' backends. It asks for a ring of so many entries, or starts a child
// in a user namespace of its own, or does nothing, and stays until its input
// ends.
func TestRefusedNextHelper(t *testing.T) {
	does := os.Getenv("RUNNER_REFUSED_NEXT")
	if does == "" {
		return
	}
	var err error
	if n, _ := strconv.Atoi(does); n > 0 {
		for range 200 { // (a ring that isn't among the first)
			_, _ = unix.Open("/dev/null", unix.O_RDONLY|unix.O_CLOEXEC, 0)
		}
		var params [120]byte // struct io_uring_params
		if _, _, e := unix.Syscall(unix.SYS_IO_URING_SETUP, uintptr(n), uintptr(unsafe.Pointer(&params)), 0); e != 0 {
			err = fmt.Errorf("io_uring_setup: %w", e)
		}
	} else if does == "child" {
		cmd := exec.Command("cat")
		cmd.Stdin, cmd.SysProcAttr = os.Stdin, &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER}
		if err = cmd.Start(); err != nil {
			err = fmt.Errorf("a child in a user namespace: %w", err)
		}
	}
	fmt.Println("done:", err)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// Which tiles are named, for real processes: what is said in the log, what
// stays, and what ends it.
func TestRefusedNext(t *testing.T) {
	start := func(does string) (pid int) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestRefusedNextHelper$")
		cmd.Env = append(os.Environ(), "RUNNER_REFUSED_NEXT="+does)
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
		t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
		if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "done: <nil>\n" {
			t.Skipf("nobody may do this here: %s (%v)", line, err)
		}
		return cmd.Process.Pid
	}
	ring, large, child, idle := start("8"), start("256"), start("child"), start("nothing")

	var comps []*registry.Component
	for p, runtime := range map[string]string{"ring": "go", "large": "go", "ns": "go", "node": "node", "vm": "go", "host": "go", "net": "go", "containers": "go", "sealed": "go", "late": "go"} {
		comps = append(comps, &registry.Component{Path: "apps/" + p, Manifest: registry.Manifest{Runtime: runtime}})
	}
	defer func(d, w time.Duration) { refusedNextFor, refusedNextWait = d, w }(refusedNextFor, refusedNextWait)
	refusedNextFor, refusedNextWait = time.Hour, time.Hour
	r, f, _ := newSeamRunner(t, comps...)
	r.Sandboxes = sbx.New()
	r.NetCaps = func(c *registry.Component) bool { return c.Path == "apps/net" }
	r.ContainerCaps = func(c *registry.Component) bool { return c.Path == "apps/containers" }
	sealed, _ := r.Reg.Component("apps/sealed")
	sealed.Sealed = true
	log, was := &bytes.Buffer{}, slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })

	run := func(tile string, pid int, mode sbx.Mode) (stop func()) { // in place of the one that ran
		return r.Sandboxes.Add(sbx.Entry{ID: tile, Kind: sbx.Backend, Tile: tile, Mode: mode, PID: pid, Started: f.now()})
	}
	check := func(when string, age time.Duration, want string) {
		t.Helper()
		f.advance(time.Second)
		if got := fmt.Sprint(r.RefusedNext(age)); got != "map["+want+"]" {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
		f.advance(time.Second)
	}
	const inRing, inLarge, inNS = "apps/ring:[io_uring]", "apps/large:[io_uring]", "apps/ns:[user namespaces]"

	check("nothing runs", 0, "")
	stop := run("apps/ring", ring, sbx.Namespace)
	run("apps/large", large, sbx.Namespace)
	run("apps/ns", child, sbx.Namespace)
	run("apps/node", large, sbx.Namespace) // (of libuv's size)
	run("apps/vm", ring, sbx.VM)
	run("apps/host", ring, sbx.Host)
	run("apps/net", ring, sbx.Namespace)
	run("apps/containers", ring, sbx.Namespace)
	run("apps/sealed", ring, sbx.Namespace)
	run("apps/late", idle, sbx.Namespace)
	check("the first look", 0, inLarge+" "+inNS+" "+inRing)
	stop()
	check("one has stopped", 0, inLarge+" "+inNS+" "+inRing)
	run("apps/ring", idle, sbx.Namespace)
	run("apps/ns", child, sbx.VM)
	check("it does without now, and another runs in a VM", 0, inLarge)
	run("apps/ring", ring, sbx.Namespace)
	r.Sandboxes.Set("apps/large", func(e *sbx.Entry) { e.PID = idle })
	check("it is back, and another closed its ring", 0, inLarge+" "+inRing)
	if n := strings.Count(log.String(), "uses what the next release refuses it"); n != 3 {
		t.Errorf("the log says it %d times, want once for each of three:\n%s", n, log)
	}

	// another person's instance of a tile, which had it, has ended: one from before still runs
	run("apps/large", idle, sbx.Namespace)
	f.advance(time.Second)
	other := sbx.Entry{ID: "another", Kind: sbx.Backend, Tile: "apps/large", Mode: sbx.Namespace, PID: large, Started: f.now()}
	r.Sandboxes.Add(other)
	check("one of two has it", 0, inLarge+" "+inRing)
	other.PID, other.Started = idle, f.now()
	r.Sandboxes.Add(other)
	check("that one has started again without, the first runs on", 0, inLarge+" "+inRing)
	run("apps/large", idle, sbx.Namespace)
	check("now both have", 0, inRing)

	run("apps/late", ring, sbx.Namespace)
	r.histSnapshot()
	check("the slow tick finds the last look young", time.Hour, inRing)
	f.advance(RefusedNextEvery)
	r.histSnapshot()
	check("the slow tick has looked", time.Hour, "apps/late:[io_uring] "+inRing)
	if err := errors.Join(os.RemoveAll(filepath.Join(f.root, "apps/ring")), r.Reg.Rescan()); err != nil {
		t.Fatal(err)
	}
	check("a tile was deleted", time.Hour, "apps/late:[io_uring]")
	if err := errors.Join(os.WriteFile(filepath.Join(f.root, "apps/late/xbin.json"), []byte("{}"), 0o644), r.Reg.Rescan()); err != nil {
		t.Fatal(err)
	}
	check("another has no backend any more", time.Hour, "")
}

// A tile that makes a look at it hang keeps nobody waiting: neither the slow
// tick nor who asks, and no second look is begun beside it.
func TestRefusedNextLookThatHangs(t *testing.T) {
	defer func(w time.Duration) { refusedNextWait = w }(refusedNextWait)
	refusedNextWait = time.Millisecond
	r, f, _ := newSeamRunner(t, &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}})
	r.refused.saw(tileUse{"apps/x", useRing}, f.now(), 1)
	looks, end := make(chan struct{}, 9), make(chan struct{})
	r.refused.look = func() { looks <- struct{}{}; <-end }
	for i := range 3 {
		f.advance(time.Second)
		if got := fmt.Sprint(r.RefusedNext(0)); got != "map[apps/x:[io_uring]]" {
			t.Errorf("asked %d times while a look hangs: %s, want what was seen before", i+1, got)
		}
	}
	<-looks
	if len(looks) != 0 {
		t.Errorf("%d more looks were begun beside the one that hangs", len(looks))
	}
	refusedNextWait = time.Hour
	close(end)
	for r.refused.busy() {
		runtime.Gosched()
	}
	f.advance(time.Second)
	if r.RefusedNext(0); len(looks) != 1 {
		t.Errorf("once it is over, %d looks when somebody asks, want one", len(looks))
	}
}

func (k *refusedNext) busy() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.looking
}
