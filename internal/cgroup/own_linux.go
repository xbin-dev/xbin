//go:build linux

package cgroup

// own_linux.go — xbind's own cgroup: what it does with it at start, and why
// tiles have no limits where it can't.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// New sets up (if possible) a delegated subtree: xbind moves itself into a
// leaf so controllers can be enabled for sibling per-component groups. It
// comes before xbind starts anything: a process is born in the cgroup of the
// one that starts it, so what ran already would stay in the base, and the
// kernel enables nothing for the children of a cgroup with processes in it.
// Returns a disabled Manager (safe no-op) when delegation isn't available;
// Why says what is missing. Once enabled it sweeps what a crashed xbind left
// of the per-tile layout.
func New() *Manager {
	m := &Manager{}
	rel, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		m.why = "no cgroups here: " + err.Error()
		return m
	}
	// "0::/path\n"
	_, path, ok := strings.Cut(strings.TrimSpace(string(rel)), "::")
	if !ok {
		m.why = "no cgroup v2 here"
		return m
	}
	m.base = filepath.Join(mount, path)
	if m.why = m.own(os.Getpid()); m.why == "" {
		m.enabled = true
		m.sweep()
	}
	return m
}

// own moves pid, xbind, from the base into its leaf "init" and enables the
// controllers for the base's children. It returns why these can't have a
// memory limit, "" when they can.
func (m *Manager) own(pid int) string {
	leaf := filepath.Join(m.base, "init")
	if err := os.Mkdir(leaf, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return "xbind's cgroup isn't delegated to it (Delegate=yes in its systemd unit): " + err.Error()
	}
	if err := m.writeFile(filepath.Join(leaf, "cgroup.procs"), strconv.Itoa(pid)); err != nil {
		return "xbind can't move inside its cgroup: " + err.Error()
	}
	m.enableControllers(m.base)
	if strings.Contains(readStr(filepath.Join(m.base, "cgroup.subtree_control")), "memory") {
		return ""
	}
	if pids := parsePids(readStr(filepath.Join(m.base, "cgroup.procs"))); len(pids) > 0 {
		return "other processes are in xbind's cgroup, which has to be its own: " + processNames(pids)
	}
	return "the memory controller isn't given to xbind's cgroup"
}

// processNames is pids with their names, the first few of them.
func processNames(pids []int) string {
	const most = 4
	var out []string
	for i, pid := range pids {
		if i == most {
			out = append(out, fmt.Sprintf("%d more", len(pids)-most))
			break
		}
		name := strings.TrimSpace(readStr(fmt.Sprintf("/proc/%d/comm", pid)))
		out = append(out, strings.TrimSpace(name+" "+strconv.Itoa(pid)))
	}
	return strings.Join(out, ", ")
}

// Why is why this Manager gives no limits: "" when it does.
func (m *Manager) Why() string {
	switch {
	case m == nil:
		return "not set up"
	case m.enabled:
		return ""
	}
	return m.why
}
