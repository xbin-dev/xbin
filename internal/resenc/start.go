package resenc

// start.go: what a volume's gocryptfs is started with: arguments, the files it
// inherits, its environment. Each of xbin's own flags only where the binary
// has it (probe): with a distribution's gocryptfs, or an older one of
// ours, a volume is served as it always was.

import (
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// start mounts v's view, by end: gocryptfs forks the daemon that will serve
// it, waits until the view is mounted, and ends. The answer is the number of
// the process that was started; the daemon has one shortly after it
// (daemonAfter).
func (g *gocryptfs) start(v View, end time.Time) (first int, err error) {
	args := []string{"-q", "-passfile", "/dev/stdin"}
	if v.ReadOnly {
		args = append(args, "-ro")
	}
	if v.SingleTenant {
		args = append(args, singleTenantFlag)
	}
	if g.undo && !g.keeps {
		args = append(args, "-xbin-no-undo") // (one that is there is still used)
	}
	var files []*os.File
	hand := func(flag string, f *os.File) {
		files = append(files, f)
		args = append(args, flag, strconv.Itoa(2+len(files))) // the first file is fd 3
	}
	if g.stopFD {
		// the stop signal is not the view's end (stopFD): xbind ends it
		r, err := stopFD()
		if err != nil {
			return 0, err
		}
		hand("-xbin-stop-fd", r)
	}
	var events *os.File
	if g.events && !v.Alone { // (its one caller sees himself what can't be read)
		r, w, err := os.Pipe()
		if err != nil {
			slog.Warn("resource encryption: nothing will be heard of the files of a volume that can't be read", "cipher", v.Cipher, "err", err)
		} else {
			defer w.Close() // the gocryptfs has its own: the pipe ends when that one does
			hand("-xbin-event-fd", w)
			events = r
		}
	}
	first, err = g.run(end, v.Password, files, append(args, v.Cipher, v.Dir)...)
	switch {
	case events == nil:
	case err != nil:
		events.Close()
	default:
		go g.hear(v, events)
	}
	return first, err
}

const singleTenantFlag = "-xbin-single-tenant"

// undoEnv, when it is "on", has each volume's gocryptfs keep an undo log for
// SQLite's files (docs/resources.md, Encryption at rest). It is off by itself in
// the first release that has it: a fault in it would cost a database that
// nothing else had harmed. The homes ask for the same (internal/homestore).
const undoEnv = "XBIN_VOLUME_UNDO"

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
