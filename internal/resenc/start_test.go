package resenc

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// standIn is a Manager over a script in gocryptfs's place that has the flags
// given, and runs do in place of a mount. It answers what each run got.
func standIn(t *testing.T, flags, do string) (m *Manager, runs func() []run) {
	t.Helper()
	dir := t.TempDir()
	logf := filepath.Join(dir, "log")
	script := `#!/bin/sh
for a; do last=$a; done
case "$1" in
-hh) echo "` + flags + `"; exit 0 ;;
esac
{ echo "args $*"; env | sed 's/^/env /'; ls /proc/self/fd | sed 's/^/fd /'; echo end; } >> ` + logf + `
case "$1" in
-init) echo '{}' > "$last/gocryptfs.conf"; printf 0123456789abcdef > "$last/gocryptfs.diriv" ;;
*) ` + do + ` ;;
esac
`
	bin := filepath.Join(dir, "gocryptfs")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m = New(t.TempDir(), bin, func(string) ([]byte, error) { return make([]byte, 32), nil })
	return m, func() (all []run) {
		b, _ := os.ReadFile(logf)
		var r run
		for sc := bufio.NewScanner(strings.NewReader(string(b))); sc.Scan(); {
			what, v, _ := strings.Cut(sc.Text(), " ")
			switch what {
			case "args":
				r = run{args: v}
			case "env":
				r.env = append(r.env, v)
			case "fd":
				r.fds = append(r.fds, v)
			case "end":
				all = append(all, r)
			}
		}
		return all
	}
}

// The last gocryptfs of a volume left its undo log, and the next one takes a
// while to put the databases right before it mounts. It isn't ended when the time
// of an ordinary mount is up.
func TestAMountThatMendsMayTakeLonger(t *testing.T) {
	dir := t.TempDir()
	began, goOn := filepath.Join(dir, "began"), filepath.Join(dir, "go")
	m, _ := standIn(t, xbinFlags, "touch "+began+"; while [ ! -e "+goOn+" ]; do sleep 0.01; done; echo it mended them; exit 7")
	db := Volume{Label: "x/db", ScopeKey: "apps~x", Name: "db"}
	cipher := m.CipherDir(db.ScopeKey, db.Name)
	if err := os.MkdirAll(cipher, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{confFile: "{}", nameKey: "0123456789abcdef", undoFile: "log"} {
		if err := os.WriteFile(filepath.Join(cipher, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const short = 50 * time.Millisecond
	was := mountLimit
	mountLimit = short
	defer func() { mountLimit = was }()
	go func() {
		for ; ; time.Sleep(10 * time.Millisecond) {
			if fi, err := os.Stat(began); err == nil && time.Since(fi.ModTime()) > 4*short {
				_ = os.WriteFile(goOn, nil, 0o600)
				return
			}
		}
	}()
	if _, err := m.Use(db, "a start", 0, nil); err == nil || !strings.Contains(err.Error(), "it mended them") {
		t.Errorf("%v; it was to end by itself", err)
	}
}

type run struct {
	args     string
	env, fds []string
}

// real is m's Kernel, a gocryptfs that has said what it understands.
func real(m *Manager) *gocryptfs {
	g := m.kernel.(*gocryptfs)
	g.probe()
	return g
}

func soon() time.Time { return time.Now().Add(time.Minute) }

const (
	xbinFlags = "-xbin-single-tenant -xbin-stop-fd -xbin-event-fd"
	undoFlags = xbinFlags + " -xbin-no-undo"
)

// What a volume's gocryptfs is started with: xbin's flags where it has them,
// the pipes at the numbers it is told, sixteen processors at most, and none of
// xbind's own settings, of which the vault's passphrase is one.
func TestWhatAVolumesGocryptfsGets(t *testing.T) {
	t.Setenv("XBIN_VAULT_PASSPHRASE", "a secret")
	t.Setenv("XBIN_GOCRYPTFS_WRITEBACK", "1")
	t.Setenv("GOMAXPROCS", "as it was")
	t.Setenv("SOMETHING_ELSE", "kept")
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(0))
	for _, c := range []struct {
		flags        string
		singleTenant bool
		readOnly     bool
		has          int    // the processors xbind runs on
		args         string // before the two folders
		procs        string
	}{
		{"", false, false, 64, "-q -passfile /dev/stdin", "16"},
		{"", false, false, 16, "-q -passfile /dev/stdin", "as it was"},
		{"", false, false, 1, "-q -passfile /dev/stdin", "as it was"},
		{xbinFlags, false, false, 17, "-q -passfile /dev/stdin -xbin-stop-fd 3 -xbin-event-fd 4", "16"},
		{xbinFlags, true, false, 64, "-q -passfile /dev/stdin -xbin-single-tenant -xbin-stop-fd 3 -xbin-event-fd 4", "as it was"},
		{xbinFlags, false, true, 64, "-q -passfile /dev/stdin -ro -xbin-stop-fd 3 -xbin-event-fd 4", "16"},
		{"-xbin-event-fd", false, false, 64, "-q -passfile /dev/stdin -xbin-event-fd 3", "16"},
		{undoFlags, false, false, 64, "-q -passfile /dev/stdin -xbin-stop-fd 3 -xbin-event-fd 4", "16"},
		{"off " + undoFlags, false, false, 64, "-q -passfile /dev/stdin -xbin-no-undo -xbin-stop-fd 3 -xbin-event-fd 4", "16"},
		{"off " + xbinFlags, false, false, 64, "-q -passfile /dev/stdin -xbin-stop-fd 3 -xbin-event-fd 4", "16"},
	} {
		runtime.GOMAXPROCS(c.has)
		flags, off := strings.CutPrefix(c.flags, "off ")
		t.Setenv("XBIN_VOLUME_UNDO", map[bool]string{false: "", true: "off"}[off])
		m, runs := standIn(t, flags, "exit 0")
		if _, err := real(m).start(View{ScopeKey: "apps~x", Name: "db", Cipher: "/c", Dir: "/m", Password: "pw", SingleTenant: c.singleTenant, ReadOnly: c.readOnly}, soon()); err != nil {
			t.Fatal(err)
		}
		all := runs()
		if len(all) != 1 {
			t.Fatalf("%d runs", len(all))
		}
		r := all[0]
		if want := c.args + " /c /m"; r.args != want {
			t.Errorf("a gocryptfs with %q gets\n  %s\nwant\n  %s", c.flags, r.args, want)
		}
		for _, want := range []string{"GOMAXPROCS=" + c.procs, "XBIN_GOCRYPTFS_WRITEBACK=1", "SOMETHING_ELSE=kept"} {
			if !slices.Contains(r.env, want) {
				t.Errorf("%q: %s isn't in its environment", c.args, want)
			}
		}
		if strings.Contains(strings.Join(r.env, "\n"), "PASSPHRASE") {
			t.Errorf("%q: the vault's passphrase is in its environment", c.args)
		}
		for i := range strings.Count(c.args, "-fd ") {
			if !slices.Contains(r.fds, fmt.Sprint(3+i)) {
				t.Errorf("%q: it has no fd %d: %v", c.args, 3+i, r.fds)
			}
		}
	}
}

// What a volume's gocryptfs says is passed on with the volume's name, whatever
// else comes through the pipe, until it ends; one that says nothing, or a mount
// that fails, leaves nobody waiting.
func TestEventsOfAVolume(t *testing.T) {
	m, _ := standIn(t, xbinFlags, `cat <<'X' >&4
{"kind":"up","pid":4711}
this is no JSON
{"kind":"unreadable","path":"data/x \"y\"\n.db","block":3}
{"kind":"something new","path":"z"}
X
(echo '{"kind":"empty","path":"last","block":-1}' >&4) &`)
	heard := make(chan Event, 10)
	m.OnEvent = func(e Event) { heard <- e }
	if _, err := real(m).start(View{ScopeKey: "apps~x", Name: "db", Cipher: "/c", Dir: "/m", Password: "pw"}, soon()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []Event{
		{Kind: "up", Pid: 4711},
		{Kind: Unreadable, Path: "data/x \"y\"\n.db", Block: 3},
		{Kind: "something new", Path: "z"},
		{Kind: "empty", Path: "last", Block: -1}, // from what stayed after the start
	} {
		want.ScopeKey, want.Name = "apps~x", "db"
		select {
		case got := <-heard:
			if got != want {
				t.Errorf("heard %+v, want %+v", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("nothing heard, want %+v", want)
		}
	}
}
