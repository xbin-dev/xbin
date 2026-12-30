//go:build linux && integration

package isolated

// capacity_test.go: the server's figures (GET /capacity) of a real isolated
// xbind with people's instances and encrypted volumes, against what the
// system itself says: its table of mounts, xbind's list of sandboxes; and
// that the highs outlive a restart.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

type capFigure struct {
	Now    int64
	Today  struct{ High, At int64 }
	Days30 struct{ High, At int64 }
	Limit  int64
	Near   bool
}

type capAnswer struct {
	At, Since                                               int64
	People, Backends, Volumes, FuseMounts, Requests, Memory capFigure
}

// fuseMounts is the FUSE mounts in the table of mounts that process pid sees
// ("self": the server's own), each one's device number, which is its alone on
// the whole machine, with where it is.
func fuseMounts(t *testing.T, pid string) map[string]string {
	t.Helper()
	b, err := os.ReadFile("/proc/" + pid + "/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		left, right, _ := strings.Cut(l, " - ")
		if f := strings.Fields(left); len(f) > 4 && strings.HasPrefix(right, "fuse.") {
			out[f[2]] = f[4]
		}
	}
	return out
}

func TestCapacity(t *testing.T) {
	t.Parallel()
	e := psSetup(t)
	d := e.d
	read := func() (a capAnswer) {
		d.Must(t, "GET", "/api/xbin/capacity", nil, 200).Decode(t, &a)
		return a
	}
	if a := read(); a.People.Now != 0 || a.People.Limit <= 0 || a.Memory.Limit != runner.HostMemory() || a.FuseMounts.Limit != int64(resenc.MountMax()) {
		t.Errorf("before anybody came: %+v", a)
	}
	psWrite(t, d, psTile, `["user", "global"]`)
	e.waitState(t, psTile, "partitioned")
	for _, p := range []string{"alice", "bob"} {
		e.who(t, "/api/"+psTile+"/who", e.fr(t, psTile, p))
		e.put(t, "/api/"+psTile+"/fs/files/note", p, e.fr(t, psTile, p))
	}
	e.who(t, "/api/"+psTile+"/who") // and the global instance

	var a capAnswer
	var pids []string // the backends'
	xbindtest.Eventually(t, 30*time.Second, "GET /capacity says what runs and what is mounted", func() (bool, string) {
		var sb struct {
			Sandboxes []struct {
				Kind, Partition string
				PID             int
			}
		}
		pids = nil
		d.Must(t, "GET", "/api/xbin/sandboxes?sealed=1", nil, 200).Decode(t, &sb)
		var backends, people int64
		for _, s := range sb.Sandboxes {
			if s.Kind == "backend" {
				pids = append(pids, strconv.Itoa(s.PID))
				backends++
				if s.Partition != "" {
					people++
				}
			}
		}
		var volumes int64
		for _, at := range fuseMounts(t, "self") {
			if strings.HasPrefix(at, d.WS+"/") {
				volumes++
			}
		}
		a = read()
		return people == 2 && a.People.Now == people && a.Backends.Now == backends && volumes >= 2 && a.Volumes.Now == volumes && // (alice's and bob's at least)
				a.Memory.Now > 0, // (looked at every ten seconds at most, and first before anything ran)
			strings.TrimSpace(string(d.Call(t, "GET", "/api/xbin/capacity", nil).Body))
	})
	if a.People.Today.High != 2 || a.Backends.Today.High < 3 || a.Volumes.Days30.High < a.Volumes.Now || a.FuseMounts.Now < a.Volumes.Now {
		t.Errorf("the highs: %+v", a)
	}
	// three small Go backends: megabytes each, not their programs' pages
	if mb := a.Memory.Now >> 20; mb > 600 || a.Memory.Today.High < a.Memory.Now {
		t.Errorf("three small backends hold %d MiB: %+v", mb, a.Memory)
	}
	if a.Requests.Today.High < 1 {
		t.Errorf("no request was counted: %+v", a.Requests)
	}
	if a.People.Near || a.FuseMounts.Now*100 < 80*a.FuseMounts.Limit && a.FuseMounts.Days30.High*100 < 80*a.FuseMounts.Limit && a.FuseMounts.Near {
		t.Errorf("near an end that is far: %+v", a)
	}
	// a sandbox's root is a FUSE mount in the sandbox's own namespaces: it
	// isn't in the server's table, so the server's limit doesn't count it
	server := fuseMounts(t, "self")
	for _, pid := range pids {
		for dev, at := range fuseMounts(t, pid) {
			if _, too := server[dev]; too && at == "/" {
				t.Errorf("the root of the backend with pid %s is in the server's table of mounts", pid)
			}
		}
	}

	d.Restart(t)
	b := read()
	if b.People.Now != 0 || b.People.Today.High != 2 || b.People.Today.At != a.People.Today.At || b.Since != a.Since {
		t.Errorf("after a restart: %+v, before it %+v", b.People, a.People)
	}
	st, err := os.Stat(filepath.Join(d.WS, ".xbin", "hist", "capacity.json"))
	if err != nil || st.Mode().Perm() != 0o600 || st.Size() > 4096 {
		t.Errorf("what is kept: %v %v", st, err)
	}
}
