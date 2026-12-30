package cgroup

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// xbind takes its own cgroup: it moves into the leaf "init" and has the
// controllers for the tiles' leaves, each it can get, or says what is in the
// way. A tile without limits was a thing nobody heard of.
func TestOwn(t *testing.T) {
	const xbind = 4242
	for _, c := range []struct {
		name     string
		given    string // the controllers the cgroup above passes on
		others   []int  // what else runs in xbind's cgroup
		readOnly bool
		on       string // the controllers its leaves have then
		why      string // what the reason says ("" = none: limits stand)
	}{
		{name: "alone", given: "cpu memory pids", on: "cpu memory pids"},
		{name: "without cpu", given: "memory pids", on: "memory pids"},
		{name: "without memory", given: "cpu pids", on: "cpu pids", why: "the memory controller isn't given"},
		{name: "beside another", given: "cpu memory pids", others: []int{os.Getpid()}, why: strings.TrimSpace(readStr("/proc/self/comm")) + " " + strconv.Itoa(os.Getpid())},
		{name: "beside many", given: "cpu memory pids", others: []int{9000001, 9000002, 9000003, 9000004, 9000005, 9000006}, why: "9000001, 9000002, 9000003, 9000004, 2 more"},
		{name: "not delegated", given: "cpu memory pids", readOnly: true, why: "isn't delegated"},
	} {
		t.Run(c.name, func(t *testing.T) {
			above := t.TempDir()
			f := &fakeCgroupfs{base: filepath.Join(above, "xbin.service")}
			put := func(p, v string) {
				t.Helper()
				if err := os.WriteFile(p, []byte(v), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			put(filepath.Join(above, "cgroup.subtree_control"), c.given)
			if err := os.Mkdir(f.base, 0o755); err != nil {
				t.Fatal(err)
			}
			procs := filepath.Join(f.base, "cgroup.procs")
			lines := strconv.Itoa(xbind) + "\n"
			for _, pid := range c.others {
				lines += strconv.Itoa(pid) + "\n"
			}
			put(procs, lines)
			if c.readOnly {
				if os.Geteuid() == 0 {
					t.Skip("root writes anywhere")
				}
				if err := os.Chmod(f.base, 0o555); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(f.base, 0o755) })
			}
			m := &Manager{base: f.base, write: func(p, v string) error {
				err := f.write(p, v)
				if err == nil && p == filepath.Join(f.base, "init", "cgroup.procs") { // it has left the base
					put(procs, strings.Replace("\n"+readStr(procs), "\n"+v+"\n", "\n", 1)[1:])
				}
				return err
			}}
			why := m.own(xbind)
			if (why == "") != (c.why == "") || !strings.Contains(why, c.why) {
				t.Errorf("why: %q, want %q in it", why, c.why)
			}
			on := strings.Fields(readStr(filepath.Join(f.base, "cgroup.subtree_control")))
			slices.Sort(on)
			if got := strings.Join(on, " "); got != c.on {
				t.Errorf("its leaves have %q, want %q", got, c.on)
			}
			if !c.readOnly && !slices.Contains(pidsIn(filepath.Join(f.base, "init")), xbind) {
				t.Error("xbind isn't in init")
			}
		})
	}
	var none *Manager
	if none.Why() == "" || (&Manager{enabled: true, why: "stale"}).Why() != "" {
		t.Error("a Manager without limits says why, and one with them doesn't")
	}
}
