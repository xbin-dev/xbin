//go:build linux && integration

package isolated

// capacity_test.go: the server's figures (GET /capacity) of a real isolated
// xbind with people's instances and encrypted volumes, against what the
// system itself says: its table of mounts, xbind's list of sandboxes.

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// capacityAgrees compares them. It is a step of the partitions smoke (caps),
// where people's instances run and one start was turned away.
func capacityAgrees(t *testing.T, d *xbindtest.Daemon) {
	t.Helper()
	type figure struct {
		Now     int64
		Today   struct{ High int64 }
		Limit   int64
		CapsHit struct{ Today int64 }
	}
	var a struct{ People, Backends, Volumes, FuseMounts, Memory figure }
	var pids []string // the backends'
	xbindtest.Eventually(t, 30*time.Second, "GET /capacity says what runs and what is mounted", func() (bool, string) {
		var sb struct {
			Sandboxes []struct {
				Kind, Partition string
				PID             int
			}
		}
		d.Must(t, "GET", "/api/xbin/sandboxes?sealed=1", nil, 200).Decode(t, &sb)
		var backends, people, volumes int64
		pids = nil
		for _, s := range sb.Sandboxes {
			if s.Kind != "backend" {
				continue
			}
			pids = append(pids, strconv.Itoa(s.PID))
			if backends++; s.Partition != "" {
				people++
			}
		}
		for _, at := range fuseMounts(t, "self") {
			if strings.HasPrefix(at, d.WS+"/") {
				volumes++
			}
		}
		r := d.Must(t, "GET", "/api/xbin/capacity", nil, 200)
		r.Decode(t, &a)
		return people >= 5 && volumes >= 5 && a.People.Now == people && a.Backends.Now == backends && a.Volumes.Now == volumes && a.Memory.Now > 0, strings.TrimSpace(string(r.Body))
	})
	if a.People.CapsHit.Today < 1 || a.People.Limit != 0 {
		t.Errorf("a start was turned away, and no number is set for the workspace: %+v", a.People)
	}
	if a.People.Today.High < a.People.Now || a.Volumes.Today.High < a.Volumes.Now || a.Memory.Today.High < a.Memory.Now || a.FuseMounts.Now < a.Volumes.Now {
		t.Errorf("the highs: %+v", a)
	}
	if a.Memory.Limit != runner.HostMemory() || a.FuseMounts.Limit != int64(resenc.MountMax()) {
		t.Errorf("the limits: %+v", a)
	}
	// small Go backends: megabytes each, not their programs' pages
	if mb := a.Memory.Now >> 20 / a.Backends.Now; mb > 200 {
		t.Errorf("a small backend holds %d MiB: %+v", mb, a.Memory)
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
