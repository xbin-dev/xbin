package boot

// orphans.go: PID 1's duty, where xbind is a container's first process. What
// something xbind started leaves running when it ends (a gocryptfs that went
// to the background, say) becomes xbind's child, and stays in the process
// table after its own end until xbind has waited for it.
//
// Only for those. A child that xbind started is waited for by whoever started
// it, who needs its exit status, and until then its pid to name it: maps are
// written for a sandbox's init by the number (sandbox/reap_linux.go). From the
// outside the two look the same. So a child that ended is left alone at first,
// and waited for here only once it has been there for orphanGrace: by then
// whoever started it has come.

import (
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// orphanGrace is how long an ended child is left to whoever started it. It
// costs an entry in the process table, nothing else.
const orphanGrace = 10 * time.Second

// reapZombies waits for what xbind was left with, for as long as it runs.
func reapZombies() {
	ended := make(chan os.Signal, 1) // one is enough: it says "look"
	signal.Notify(ended, syscall.SIGCHLD)
	reapOrphans(ended, endedChildren, func(pid int) {
		var ws syscall.WaitStatus
		_, _ = syscall.Wait4(pid, &ws, syscall.WNOHANG, nil)
	}, func() { time.Sleep(orphanGrace) })
}

// reapOrphans looks at the ended children on every signal, and again after
// each grace while there are any: who was there at the look before is reaped.
func reapOrphans(signals <-chan os.Signal, look func() map[int]string, reap func(pid int), grace func()) {
	for range signals {
		var before map[int]string
		for {
			now := look()
			for pid, start := range now {
				if before[pid] == start { // the same process, not another with its number
					reap(pid)
					delete(now, pid)
				}
			}
			if len(now) == 0 {
				break
			}
			before = now
			grace()
		}
	}
}

// endedChildren are this process's children that ended and that nobody has
// waited for, each with the time it started, which with its pid is its name.
func endedChildren() map[int]string {
	out := map[int]string{}
	ents, _ := os.ReadDir("/proc") // walk-ok: the process table, one container's
	self := strconv.Itoa(os.Getpid())
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// "pid (name) state ppid …": the name may hold anything, its last ')' ends it
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
		if len(f) > 19 && f[0] == "Z" && f[1] == self {
			out[pid] = f[19]
		}
	}
	return out
}
