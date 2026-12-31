package resenc

// start.go: what a volume's gocryptfs is started with: arguments, the files it
// inherits, its environment. Each of xbin's own flags only where the binary
// has it (probeHelp): with a distribution's gocryptfs, or an older one of
// ours, a volume is served as it always was.

import (
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// served is a volume to be served, and how.
type served struct {
	// which one: for what its gocryptfs says of its files (events.go). None
	// for a view that one caller of xbind's reads (MountView): he sees himself
	// what can't be read, and a new tile may be where the deleted one was.
	scopeKey, name string
	cipher, mount  string // absolute: the gocryptfs is found by its command line (daemonsOn)
	singleTenant   bool   // see Ensure
	readOnly       bool
}

// start has a gocryptfs serve v and returns once the view is there, or with
// what gocryptfs said when it isn't.
func (m *Manager) start(v served, pw string) error {
	m.probeHelp()
	args := []string{"-q", "-passfile", "/dev/stdin"}
	if v.readOnly {
		args = append(args, "-ro")
	}
	if v.singleTenant {
		args = append(args, singleTenantFlag)
	}
	if m.undoFlag && os.Getenv("XBIN_VOLUME_UNDO") == "off" {
		args = append(args, "-xbin-no-undo") // (docs/resources.md, Encryption at rest)
	}
	var files []*os.File
	hand := func(flag string, f *os.File) {
		files = append(files, f)
		args = append(args, flag, strconv.Itoa(2+len(files))) // the first file is fd 3
	}
	if m.stopFlags {
		// the stop signal is not the view's end (stopFD): xbind ends it
		r, err := stopFD()
		if err != nil {
			return err
		}
		hand("-xbin-stop-fd", r)
	}
	var events *os.File
	if m.eventFlag && v.name != "" {
		r, w, err := os.Pipe()
		if err != nil {
			slog.Warn("resource encryption: nothing will be heard of the files of a volume that can't be read", "cipher", v.cipher, "err", err)
		} else {
			defer w.Close() // the gocryptfs has its own: the pipe ends when that one does
			hand("-xbin-event-fd", w)
			events = r
		}
	}
	err := m.runWith(pw, files, append(args, v.cipher, v.mount)...)
	switch {
	case events == nil:
	case err != nil:
		events.Close()
	default:
		go m.hear(v, events)
	}
	return err
}

const singleTenantFlag = "-xbin-single-tenant"

// environ is the environment of a gocryptfs started with args: xbind's, but
// not xbind's own settings. The vault's passphrase may be among them, and
// there is a gocryptfs, and its logger, for each volume. Only what is meant
// for gocryptfs stays.
//
// On a server with more processors than volumeProcs it is told to run on that
// many. The volume of a tile that runs containers keeps what the server has:
// large files go through it.
func environ(args []string) []string {
	env := slices.DeleteFunc(os.Environ(), func(e string) bool {
		return strings.HasPrefix(e, "XBIN_") && !strings.HasPrefix(e, "XBIN_GOCRYPTFS_")
	})
	if runtime.GOMAXPROCS(0) > volumeProcs && !slices.Contains(args, singleTenantFlag) {
		env = append(env, "GOMAXPROCS="+strconv.Itoa(volumeProcs))
	}
	return env
}

// volumeProcs is how many processors a volume's gocryptfs runs on at most. Go
// keeps some memory for each: a small volume's gocryptfs holds 10.6 MB with
// 192, 5.5 with 16 and 4.6 with 4. But with 4 a volume that eight or more
// programs use at once is half as fast. (A home that 32 use takes 1.4 times as
// long.)
const volumeProcs = 16
