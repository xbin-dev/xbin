package resenc

// kernel.go: what a Manager does to the machine. In xbind that is gocryptfs,
// fusermount and /proc (gocryptfs.go); a test puts a stand-in there
// (resenctest).

import (
	"os"
	"time"
)

// View is a volume to mount: its ciphertext, decrypted, at a folder.
type View struct {
	ScopeKey, Name string // which volume it is
	Alone          bool   // it is one caller's alone (view.go): nobody else is told of its files

	Cipher, Dir  string // absolute
	Password     string
	SingleTenant bool // Volume.SingleTenant
	ReadOnly     bool
}

// Kernel makes views and takes them away. It is never asked whether one is in
// use, because it can't know (see the package's comment).
type Kernel interface {
	// Mount makes the volume where there is none yet, and mounts its view.
	// The answer is the gocryptfs that serves it. With an error there is one
	// only if it was started, serves nobody and can't be ended.
	Mount(v View) (Server, error)
	// Unmount takes xbind's mount at dir away, and the folder with it: that
	// ends the copies of the mount that other namespaces got when they were
	// made. What a sandbox has bound for itself stays, and is served on. It
	// is refused while a file of the view is open in xbind's own namespace;
	// lazily it never is. Where nothing is mounted it does nothing.
	Unmount(dir string, lazy bool) error
	// Mounted says whether a view is mounted at dir, whatever state its
	// gocryptfs is in. It never waits.
	Mounted(dir string) bool
	// MountedUnder lists what is mounted at dir and under it. It reads the
	// machine's table of mounts: nothing for a request.
	MountedUnder(dir string) []string
	// Open opens the view at dir. The bare folder under a view that is gone
	// is an error, never the answer.
	Open(dir string) (*os.Root, error)
	// Serving finds the gocryptfs that serve a ciphertext in one of folders,
	// by that ciphertext's folder. It looks at every process of the machine:
	// for the boot.
	Serving(folders ...string) map[string][]Server
}

// Server is one gocryptfs that was started.
type Server interface {
	// Alive says whether it still runs. It never waits.
	Alive() bool
	// Wait waits for its end, d at most, and says whether it came.
	Wait(d time.Duration) bool
	// End ends it, whoever uses its view: all they have open fails from then
	// on. An error means that it still runs.
	End() error
	// Users names some of the processes that have its view. It takes a second
	// at most. None: nobody has it, as far as can be seen, and it only hasn't
	// ended yet. It has something to write to a slow disk, or the machine is so
	// busy that the kernel hasn't let go yet of what a sandbox had that ended.
	Users() []string
	// Device is the device of its view (stat's st_dev), which nothing else is on
	// while the view is there. 0: it isn't known.
	Device() uint64
	// Forget lets go of what asking about it takes. It is called last.
	Forget()
}
