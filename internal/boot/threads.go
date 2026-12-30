package boot

import "runtime/debug"

// maxThreads is how many threads xbind may have; Go ends a program that has
// more than its limit, which is 10,000 unless it says otherwise. A child
// that runs costs xbind none (sandbox.AwaitExit). A backend, a terminal or a
// sandbox with a network of its own still does: the relay reads its device
// in a thread that waits in the kernel, a splice to a provider tile in two.
const maxThreads = 100_000

// allowThreads raises the limit, before anything is started.
func allowThreads() { debug.SetMaxThreads(maxThreads) }
