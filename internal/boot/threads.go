package boot

import (
	"context"
	"runtime/debug"
	"time"
)

// maxThreads is how many threads xbind may have; Go ends a program that has
// more than its limit, which is 10,000 unless it says otherwise. A child
// that runs costs xbind none (sandbox.AwaitExit). A backend, a terminal or a
// sandbox with a network of its own still does: the relay reads its device
// in a thread that waits in the kernel, a splice to a provider tile in two.
const maxThreads = 100_000

// allowThreads raises the limit, before anything is started.
func allowThreads() { debug.SetMaxThreads(maxThreads) }

// endLongStops keeps a timer that is due every second, until ctx is done.
// Go 1.26 and 1.27 have a fault (reentersyscall in runtime/proc.go): a thread
// looks whether all threads are to stop before it says that it is in a system
// call, not after. One that goes into a call that waits, just as the collector
// stops everybody, keeps its processor, and who would take it away sleeps
// until the next timer, or for a minute where there is none: until then
// nothing of xbind runs. With this it is a second at most (58 million stops:
// the longest 0.9 s; without, a minute about once in five million). Our
// gocryptfs has the same. Go has mended it (go.dev/issue/81759), which comes
// with 1.27.6: this goes with the first release that is built with that, and
// so does gocryptfs's timer (hack/gocryptfs-patches/0007-xbin-light.patch).
func endLongStops(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}
