package runner

// uptodate.go — a start that builds nothing, because nothing that the tile's
// last build read has changed. `go build` finds that out as well, in a
// sandbox of its own and 90 ms, at every start of every Go backend; here it
// takes a look at each of the files, 1 ms for a small tile.
//
// After a build of a work tree that went well, what it read is written down
// (built.json beside the tile's caches, in a directory no build is given):
// the files and directories, the go.work and what the go command added to its
// sums, the toolchain, the settings, the binary. A start looks at all of it
// again. Nothing is taken from the watcher, which a tile's dependencies tell
// nobody about and which misses what happens while xbind is down. Whatever is
// unreadable, missing, unknown or in doubt means one thing: build.
//
// What a file is now is told by its size, its times and its inode, and what a
// directory is by its names as well. The time of the last change (ctime) is
// the one that no program can put back. It is as exact as the clock it comes
// from: a file that changed while the build ran, or in the last moment before
// it, can have changed after the build read it and look the same, so such a
// build is not written down and the next start builds once more. (One change
// has no time of its own: a write through a mapping that a program keeps
// open, until the kernel has written the page back. Editors don't write so.)
//
// Not here: sealed components, checkpoints and a release's own builds, which
// have rules of their own (build.go, buildcheckpoint.go, stock.go), an xbind
// without isolation, and one whose operator has set something for Go itself
// (goSettings): a flag can name a file, a program or another Go, which would
// have to be looked at too.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
)

// lastBuild is what is written down of a build.
type lastBuild struct {
	Format   int              `json:"format"`
	Tile     string           `json:"tile"`     // another tile's can have the same key (util.CompKey)
	Settings string           `json:"settings"` // buildSettings
	Work     string           `json:"work"`     // a hash of its go.work
	Sums     string           `json:"sums"`     // …and of the go.work.sum beside it, as the build left that
	Go       map[string]stamp `json:"go"`       // the toolchain's programs and version
	Read     map[string]stamp `json:"read"`     // what it read (buildreads.go); zero: looked for, and not there
	Bin      stamp            `json:"bin"`      // the binary
	Head     string           `json:"head"`     // …and a hash of how it begins
}

// lastBuildFormat changes with what a lastBuild means: one of another format
// says nothing.
const lastBuildFormat = 1

// lastBuildMax caps what is read back.
const lastBuildMax = 16 << 20

// stamp is what one look says of a file or a directory: its size, when its
// content and when anything about it last changed (ns), its inode. The zero
// stamp says that nothing is there. For a directory a hash of its names stands
// where a file has its size: its times tell of a file that comes, but not at
// once everywhere (CephFS changes them when its server has made the file, which
// is there for everybody on this machine before). And its size is that of all
// beneath it there, and comes to be right some time later.
type stamp [4]int64

func stampOf(st *unix.Stat_t) stamp {
	return stamp{st.Size, st.Mtim.Nano(), st.Ctim.Nano(), int64(st.Ino)}
}

// lastBuildFile is where what a build with the caches at gocache made is
// written down.
func lastBuildFile(gocache string) string { return filepath.Join(filepath.Dir(gocache), "built.json") }

// changedSince says what isn't as it was at the tile's last build, whose
// binary g.out is; "" when nothing has changed and that binary is what
// `go build` would leave there. cmd is the build as it would be run now. seen
// is what the files that the last build read are now.
func (r *Runner) changedSince(c *registry.Component, cmd confine.Cmd, g goBuild) (what string, seen map[string]stamp) {
	var was lastBuild
	b, ok := readRegular(g.record, lastBuildMax)
	switch {
	case !ok:
		return "nothing is written down of its last build", nil
	case json.Unmarshal(b, &was) != nil || was.Format != lastBuildFormat || len(was.Read) == 0 || was.Bin == stamp{}:
		return "what is written down of its last build can't be read", nil
	case was.Tile != c.Path:
		return "what is written down is another tile's", nil
	}
	paths := slices.Sorted(maps.Keys(was.Read))
	seen, err := r.lookAll(paths)
	if err != nil {
		return err.Error(), nil
	}
	for _, p := range paths {
		if seen[p] != was.Read[p] {
			return p, seen
		}
	}
	if bin, head, err := lookBin(g.out); err != nil || bin != was.Bin || hashOf(head) != was.Head {
		return "its binary isn't the one that was built", seen
	}
	if now, err := lookGo(g); err != nil || !maps.Equal(now, was.Go) {
		return "the Go toolchain", seen
	}
	if hashOf(g.work.GoWork) != was.Work {
		return "the modules it is built from", seen
	}
	if buildSettings(cmd) != was.Settings {
		return "how it is built", seen
	}
	if sumsOf(g.gowork) != was.Sums {
		return "go.work.sum", seen
	}
	return "", seen
}

// listed is the build cmd of entry with, beside it in the same sandbox, the go
// command's list of what it reads, which is all that the run then prints (D78:
// go reads the tile's files as configuration). The two take about as long, so
// it costs the build no time. A build that fails is over at once; a list that
// failed, whatever it has printed, ends with listFailed.
func listed(cmd confine.Cmd, entry string) confine.Cmd {
	const both = `"$0" list -buildvcs=false -deps -json=` + readsFields + ` "$1" 2>/dev/null & shift; "$0" "$@" && { wait $! || echo ` + listFailed + `; }`
	cmd.Argv = slices.Concat([]string{"sh", "-c", both, cmd.Argv[0], entry}, cmd.Argv[1:])
	cmd.MaxOutput = lastBuildMax
	return cmd
}

const listFailed = "failed"

// writtenDown is what is written down of the build of c that cmd was, that
// began then and has just gone well; list is what it read. An error: something
// of it is in doubt.
func (r *Runner) writtenDown(c *registry.Component, cmd confine.Cmd, g goBuild, list []byte, began time.Time) ([]byte, error) {
	if bytes.HasSuffix(list, []byte(listFailed+"\n")) {
		return nil, errors.New("the go command couldn't list what it read")
	}
	tc, err := g.toolchain()
	if err != nil {
		return nil, err
	}
	mods, _ := g.work.Reads()
	reads, err := r.readsOf(list, mods, func(dir string) bool { return within(dir, tc.goroot) || within(dir, g.modulesAt()) })
	if err != nil {
		return nil, err
	}
	// when it began, by xbind's clock and by that of the file system, which can
	// be another machine's: that gave the go.work written for the build its time
	gowork, err := os.Stat(g.gowork)
	if err != nil {
		return nil, err
	}
	start := min(began.UnixNano(), gowork.ModTime().UnixNano())
	if end := time.Now(); clockSet(time.Duration(end.UnixNano()-began.UnixNano()), end.Sub(began)) {
		return nil, errors.New("the clock was set while it ran")
	}
	now := lastBuild{Format: lastBuildFormat, Tile: c.Path, Settings: buildSettings(cmd), Work: hashOf(g.work.GoWork), Sums: sumsOf(g.gowork)}
	if now.Read, err = r.lookAll(slices.Collect(maps.Keys(reads))); err != nil {
		return nil, err
	}
	for p, s := range now.Read {
		seen, was := g.seen[p]
		switch {
		case s == stamp{} && reads[p]:
			return nil, fmt.Errorf("%s is gone", p)
		case was && s != seen || s != stamp{} && !s.before(start):
			return nil, fmt.Errorf("%s changed as it was built", p)
		}
	}
	if now.Go, err = lookGo(g); err != nil {
		return nil, err
	}
	for p, s := range now.Go {
		if !s.before(start) {
			return nil, fmt.Errorf("%s changed as it was built", p)
		}
	}
	bin, head, err := lookBin(g.out)
	if err != nil {
		return nil, err
	}
	now.Bin, now.Head = bin, hashOf(head)
	return json.Marshal(now)
}

// doubtBuild forgets what is written down of tile's last build: a version of
// it didn't start. Whatever the reason is, the next start asks the go command
// again, as it always did (a binary that a power cut left incomplete is made
// anew by it).
func (r *Runner) doubtBuild(tile string) {
	gocache, _ := goCaches(r.Root, tile)
	_ = os.Remove(lastBuildFile(gocache))
}

// buildSettings is a hash of the command a build runs and its environment,
// but for what says how it runs and not what comes of it.
func buildSettings(cmd confine.Cmd) string {
	h := sha256.New()
	for _, a := range cmd.Argv {
		fmt.Fprintf(h, "%q\n", a)
	}
	for _, e := range cmd.Env {
		switch k, _, _ := strings.Cut(e, "="); k {
		case "GOMEMLIMIT": // a part of the machine's memory, which isn't the same to the byte after each of its starts
		case "GOPROXY": // where modules come from; what they are is the go.sum files' to say
		case "GOCACHEPROG": // the caches it asks
		default:
			fmt.Fprintf(h, "%q\n", e)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// sumsOf is a hash of the go.work.sum beside gowork, which only builds with
// this very go.work add to (of nothing, where there is none).
func sumsOf(gowork string) string {
	b, _ := readRegular(gowork+".sum", workSumMax)
	return hashOf(b)
}

// lookBin is what the binary at p is, and how it begins: with zeros, where a
// crash left a file with its length and without its content.
func lookBin(p string) (stamp, []byte, error) {
	f, err := fsutil.OpenNoSymlinks(filepath.Dir(p), filepath.Base(p))
	if err != nil {
		return stamp{}, nil, err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return stamp{}, nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return stamp{}, nil, errors.New("the build left no binary")
	}
	head, err := io.ReadAll(io.LimitReader(f, 4<<10))
	return stampOf(&st), head, err
}

// dropBroken removes what is at p when it is no program: the go command
// doesn't write over a file that it takes for something else, and what a crash
// left of a binary can be that.
func dropBroken(p string) {
	if _, head, err := lookBin(p); err == nil && len(head) > 0 && !bytes.HasPrefix(head, []byte("\x7fELF")) {
		_ = os.Remove(p)
	}
}

// lookGo is what the toolchain of g is: its programs that a build runs, its
// version and its own settings, the host's files.
func lookGo(g goBuild) (map[string]stamp, error) {
	tc, err := g.toolchain()
	if err != nil {
		return nil, err
	}
	tools := filepath.Join(tc.goroot, "pkg", "tool", runtime.GOOS+"_"+runtime.GOARCH)
	out := map[string]stamp{}
	for _, p := range []string{tc.gobin, filepath.Join(tc.goroot, "VERSION"), filepath.Join(tc.goroot, "go.env"),
		filepath.Join(tools, "compile"), filepath.Join(tools, "asm"), filepath.Join(tools, "link")} {
		var st unix.Stat_t
		switch err := unix.Stat(p, &st); {
		case err == nil:
			out[p] = stampOf(&st)
		case errors.Is(err, unix.ENOENT):
			out[p] = stamp{}
		default:
			return nil, err
		}
	}
	return out, nil
}

// lookers is how many files lookAll looks at side by side: on a network file
// system each look is a question to another machine.
const lookers = 16

// lookAll is what each of paths is now (openRead: in the workspace or the
// SDK, through no link).
func (r *Runner) lookAll(paths []string) (map[string]stamp, error) {
	stamps := make([]stamp, len(paths))
	errs := make([]error, lookers)
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := range min(lookers, len(paths)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= len(paths) || errs[w] != nil {
					return
				}
				stamps[i], errs[w] = r.look(paths[i])
			}
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	out := make(map[string]stamp, len(paths))
	for i, p := range paths {
		out[p] = stamps[i]
	}
	return out, nil
}

func (r *Runner) look(p string) (stamp, error) {
	f, err := r.openRead(p)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOTDIR) {
		return stamp{}, nil
	}
	if err != nil {
		return stamp{}, err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return stamp{}, err
	}
	s := stampOf(&st)
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		names, err := f.Readdirnames(-1)
		if err != nil {
			return stamp{}, err
		}
		slices.Sort(names)
		h := sha256.Sum256([]byte(strings.Join(names, "\x00")))
		s[0] = int64(binary.LittleEndian.Uint64(h[:]))
	}
	return s, nil
}

// How exact a file's times are: the kernel's clock moves every 1 to 10 ms, and
// machines that write into one workspace agree to some ms. A time without a
// fraction may come from a file system that counts in seconds, or in twos.
var fineClock = 50 * time.Millisecond // (a test takes all that is young for too young)

const coarseClock = 3 * time.Second

// before reports whether what s says was so at start (ns), however exact the
// clock is that s has its times from.
func (s stamp) before(start int64) bool {
	changed, grain := max(s[1], s[2]), fineClock
	if changed%int64(time.Second) == 0 {
		grain = max(grain, coarseClock)
	}
	return changed < start-int64(grain)
}

// clockSet reports whether a clock was set while went passed, when by went by
// on it: one that was set back gives a file that changes now an old time.
func clockSet(by, went time.Duration) bool { return (by - went).Abs() >= 50*time.Millisecond }

// buildsUnder counts the builds that run with one output. Two at once can
// happen as live reload moves from one deployment to another, and which of
// them wrote the binary last is nobody's to say: neither is written down.
type buildsUnder struct {
	mu  sync.Mutex
	now map[string]int // running
	all map[string]int // begun
}

// begin counts a build onto out. What record says is of the build before it
// and goes. end, called at its end, puts what is written down of the new one
// there (nil: nothing is), when no other build began or ran meanwhile.
func (b *buildsUnder) begin(out, record string) (end func(text []byte) error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.now == nil {
		b.now, b.all = map[string]int{}, map[string]int{}
	}
	alone := b.now[out] == 0
	b.now[out]++
	b.all[out]++
	mine := b.all[out]
	_ = os.Remove(record) // (one that can't be removed tells of a binary that is soon another)
	return func(text []byte) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.now[out]--
		switch {
		case text == nil:
			return nil
		case !alone || b.all[out] != mine:
			return errors.New("another build of the tile ran at the same time")
		}
		return os.WriteFile(record, text, 0o600) // what a crash leaves of it doesn't parse
	}
}
