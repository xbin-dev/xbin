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
// What a file is now is told by its size, its times and its inode. The time
// of its last change (ctime) is the one that no program can put back. It is
// as exact as the clock it comes from: a file that changed while the build
// ran, or in the last moment before it, can have changed after the build read
// it and look the same, so such a build is not written down and the next
// start builds once more.
//
// Not here: sealed components, checkpoints and a release's own builds, which
// have rules of their own (build.go, buildcheckpoint.go, stock.go), and an
// xbind without isolation.

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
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

// changed is when s last changed, by the clock of its file system.
func (s stamp) changed() int64 { return max(s[1], s[2]) }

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
	if bin, head, err := lookBin(g.out); err != nil || bin != was.Bin || head != was.Head {
		return "its binary isn't the one that was built", seen
	}
	if now, err := lookGo(); err != nil || !maps.Equal(now, was.Go) {
		return "the Go toolchain", seen
	}
	if hashOf(g.work.GoWork) != was.Work {
		return "the modules it is built from", seen
	}
	if buildSettings(cmd) != was.Settings {
		return "how it is built", seen
	}
	if s, err := hashSums(g.gowork); err != nil || s != was.Sums {
		return "go.work.sum", seen
	}
	return "", seen
}

// besideBuild is the go command's list of what a build reads, taken while
// the build runs: it costs the build no time, and a build that fails has no
// use for it.
type besideBuild struct {
	stop  context.CancelFunc
	began atomic.Bool
	done  chan struct{}
	reads *buildReads
	first map[string]stamp // what the files were when the list was made…
	seen  map[string]stamp // …and those that the build before read, before this one began
	err   error
}

// listTurns bounds the lists at once: after an upgrade every tile of a small
// server can start in one moment, each with a go command more than it had.
var listTurns = make(chan struct{}, max(4, runtime.NumCPU()))

// listBeside starts `go list` as cmd, the build of entry, runs: with its
// binds, caches, network and settings (D78: go reads the tile's files as
// configuration).
func (r *Runner) listBeside(cmd confine.Cmd, entry string, g goBuild) *besideBuild {
	ctx, stop := context.WithCancel(context.Background())
	b := &besideBuild{stop: stop, done: make(chan struct{}), seen: g.seen}
	cmd.Argv = []string{cmd.Argv[0], "list", "-buildvcs=false", "-deps", "-json=" + readsFields, entry}
	cmd.MaxOutput, cmd.Truncate = lastBuildMax, false
	mods, _ := g.work.Reads()
	modules := g.modulesAt()
	tc, _ := hostToolchain()
	go func() {
		defer close(b.done)
		select {
		case listTurns <- struct{}{}:
			defer func() { <-listTurns }()
		case <-ctx.Done():
			b.err = errors.New("others were being listed")
			return
		}
		b.began.Store(true)
		res, err := confine.Run(ctx, cmd)
		if err != nil {
			b.err = err
			return
		}
		beyond := func(dir string) bool { return within(dir, tc.goroot) || within(dir, modules) }
		if b.reads, b.err = r.readsOf(res.Stdout, mods, beyond); b.err == nil {
			b.first, b.err = r.lookAll(b.reads.paths())
		}
	}()
	return b
}

// listWait is how long a build that is over waits for its list. The two take
// about as long and need the same; this is for the case nobody thought of.
const listWait = 10 * time.Second

// end waits for the list, unless the build failed or is over before the list
// had its turn: the start doesn't wait for that.
func (b *besideBuild) end(wanted bool) {
	defer b.stop()
	if !wanted || !b.began.Load() {
		b.stop()
	}
	select {
	case <-b.done:
	case <-time.After(listWait):
		b.stop()
		<-b.done
	}
}

// writtenDown is what is written down of the build of c that cmd was, that
// began then and has just gone well. An error: something of it is in doubt.
func (r *Runner) writtenDown(c *registry.Component, cmd confine.Cmd, g goBuild, b *besideBuild, began time.Time) ([]byte, error) {
	if b.err != nil {
		return nil, b.err
	}
	at, err := clockAt(began, g.gowork)
	if err != nil {
		return nil, err
	}
	if !at.steady(time.Now(), time.Since(began)) {
		return nil, errors.New("the clock was set while it ran")
	}
	now := lastBuild{Format: lastBuildFormat, Tile: c.Path, Settings: buildSettings(cmd), Work: hashOf(g.work.GoWork)}
	if now.Read, err = r.lookAll(b.reads.paths()); err != nil {
		return nil, err
	}
	for p, s := range now.Read {
		seen, was := b.seen[p]
		switch {
		case s == stamp{} && b.reads.there(p):
			return nil, fmt.Errorf("%s is gone", p)
		case s != b.first[p] || was && s != seen || s != stamp{} && !at.before(s):
			return nil, fmt.Errorf("%s changed as it was built", p)
		}
	}
	if now.Go, err = lookGo(); err != nil {
		return nil, err
	}
	for p, s := range now.Go {
		if !at.before(s) {
			return nil, fmt.Errorf("%s changed as it was built", p)
		}
	}
	if now.Sums, err = hashSums(g.gowork); err != nil {
		return nil, err
	}
	if now.Bin, now.Head, err = lookBin(g.out); err != nil {
		return nil, err
	}
	return json.Marshal(now)
}

// doubtBuild forgets what is written down of tile's last build: a version of
// it didn't start. Whatever the reason is, the next start asks the go command
// again, as it always did (a binary that a power cut left incomplete is made
// anew by it).
func (r *Runner) doubtBuild(tile string) {
	gocache, _ := goCaches(r.Root, tile)
	if err := os.Remove(lastBuildFile(gocache)); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, unix.ENOTDIR) {
		slog.Warn("go build: what is written down of a tile's last build can't be removed", "component", tile, "err", err)
	}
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

// plainSettings reports whether the operator's Go settings are all that a
// build takes from them: a flag that names a file or a program, and a
// toolchain out of the base image, would have to be looked at too. Those
// builds, and any with a flag that isn't known here, run at every start.
func plainSettings() bool {
	for _, f := range strings.Fields(goFlags()) {
		switch k, v, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(f, "-"), "-"), "="); k {
		case "modcacherw", "trimpath", "tags", "buildvcs", "p", "v", "x", "work":
		case "mod":
			if v != "readonly" && v != "mod" {
				return false
			}
		case "ldflags":
			if v != "-s" && v != "-w" {
				return false
			}
		default:
			return false
		}
	}
	return !strings.Contains(os.Getenv("GOTOOLCHAIN"), "path")
}

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// hashSums is a hash of the go.work.sum beside gowork, which only builds with
// this very go.work add to.
func hashSums(gowork string) (string, error) {
	f, err := fsutil.OpenNoSymlinks(filepath.Dir(gowork), "go.work.sum")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, workSumMax))
	return hashOf(b), err
}

// dropBroken removes what is at p when it is no program: the go command
// doesn't write over a file that it takes for something else, and one that a
// crash left with its length and without its content is that.
func dropBroken(p string) {
	f, err := fsutil.OpenNoSymlinks(filepath.Dir(p), filepath.Base(p))
	if err != nil {
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4))
	if err == nil && len(b) > 0 && string(b) != "\x7fELF" {
		_ = os.Remove(p)
	}
}

// lookBin is what the binary at p is, and a hash of its first bytes (zeros,
// where a crash left a file with its length and without its content).
func lookBin(p string) (stamp, string, error) {
	f, err := fsutil.OpenNoSymlinks(filepath.Dir(p), filepath.Base(p))
	if err != nil {
		return stamp{}, "", err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return stamp{}, "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return stamp{}, "", errors.New("the build left no binary")
	}
	b, err := io.ReadAll(io.LimitReader(f, 4<<10))
	return stampOf(&st), hashOf(b), err
}

// lookGo is what the toolchain is: its programs that a build runs, its
// version and its own settings, the host's files.
func lookGo() (map[string]stamp, error) {
	tc, err := hostToolchain()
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

// buildClock is when a build began: by xbind's clock, and by that of the file
// system the workspace is on, which can be another machine's.
type buildClock struct {
	here  time.Time
	there int64 // ns; the time it gave the go.work written for the build
}

func clockAt(began time.Time, gowork string) (buildClock, error) {
	fi, err := os.Stat(gowork)
	if err != nil {
		return buildClock{}, err
	}
	return buildClock{began, fi.ModTime().UnixNano()}, nil
}

// How exact a file's times are: the kernel's clock moves every 1 to 10 ms, and
// machines that write into one workspace agree to some ms. A time without a
// fraction may come from a file system that counts in seconds, or in twos.
var fineClock = 50 * time.Millisecond // (a test takes all that is young for too young)

const coarseClock = 3 * time.Second

// before reports whether what s says was so when the build began.
func (k buildClock) before(s stamp) bool {
	grain := fineClock
	if s.changed()%int64(time.Second) == 0 {
		grain = max(grain, coarseClock)
	}
	return s.changed() < min(k.here.UnixNano(), k.there)-int64(grain)
}

// steady reports whether xbind's clock says now what it should, ran after the
// build began: one that was set back gives a file that changes now an old
// time.
func (k buildClock) steady(now time.Time, ran time.Duration) bool {
	off := now.UnixNano() - k.here.UnixNano() - int64(ran)
	return max(off, -off) < int64(50*time.Millisecond)
}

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
		return writeUnsynced(record, text)
	}
}
