package fsutil

// swap.go — how WriteAt and RemoveIn put a file in another's place without
// throwing away one nobody looked at.
//
// Whoever else writes the file does it in one of two ways. It renames a new
// file over the name: then what comes out of the exchange is another file
// than the one that was looked at. Or it opens the file and writes in it:
// then what comes out is the same file with other bytes — or with other
// bytes in a moment, when it is still open for writing; a lease tells
// (hold), and keeps the next one from opening it while it is looked at.
//
// Where the file system can't exchange two names (NFS, CephFS, 9p, many
// FUSE servers: EINVAL) the new file is renamed over the old one right
// after the last look, and a save in that instant is lost; one that can't
// lease (or a file of another user's) leaves only the bytes to go by.
//
// A crash in between leaves the temporary file beside the name: the new
// file before the exchange, the old one after it. The next write of the
// same name removes it once it is staleTemp old (sweep). IsTemp's names are
// no files of a tile: the watcher drives nothing by them, and the code
// view doesn't list them.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// errNoSwap is a file system (or a kernel) that can't do a rename's variant.
var errNoSwap = errors.New("the file system can't exchange two names")

const (
	// placeTries bounds the rounds of one write: each is another writer's
	// save that check accepted all the same (the same bytes again).
	placeTries = 100
	// writerWaits is how many times a program that has the file open for
	// writing is waited for, 1 ms and then twice as long each time: half a
	// second in all. One that keeps it open longer without changing it (a
	// program that logs into it) doesn't keep the file from being saved.
	writerWaits = 9
	// sweepNames bounds how much of a directory is read to find them.
	sweepNames = 4096
)

// staleTemp is how old a temporary file is when no write can still be using
// it.
var staleTemp = time.Hour

// swapTest is what a test sets: at runs at each step of a placing, noSwap
// makes the exchange answer as a file system without it, noLink the hard
// link that stands in for a rename to a new name.
var swapTest struct {
	at             func(step string)
	noSwap, noLink bool
}

// The steps a test can act at (SetSwapHookForTests).
const (
	StepChecked = "checked" // what is there was looked at; next, the new file takes its place
	StepSwapped = "swapped" // it has taken it; next, what came out is looked at
	StepBack    = "back"    // that wasn't what was looked at; next, it is put back
	StepWait    = "wait"    // a program has the file open for writing; next, a moment is let pass
)

// SetSwapHookForTests runs at at each step (Step…) of every WriteIn and
// RemoveIn until restore: what another program does at that moment.
func SetSwapHookForTests(at func(step string)) (restore func()) {
	was := swapTest.at
	swapTest.at = at
	return func() { swapTest.at = was }
}

// letWrite lets the nth moment pass in which a program that has the file open
// for writing may finish.
func letWrite(n int) {
	step(StepWait)
	time.Sleep(time.Millisecond << n)
}

func step(s string) {
	if swapTest.at != nil {
		swapTest.at(s)
	}
}

// placeLocks keeps two of this process's writes of one file apart (two
// people save it at once): each then finds the file as the other left it,
// not in the middle of an exchange.
var placeLocks [128]sync.Mutex

func placeLock(dir, name string) *sync.Mutex {
	h := uint32(2166136261)
	for _, s := range [2]string{dir, name} {
		for i := 0; i < len(s); i++ {
			h = (h ^ uint32(s[i])) * 16777619
		}
	}
	return &placeLocks[h%uint32(len(placeLocks))]
}

// placing is one file being written or removed in the directory dir.
type placing struct {
	dir   *os.Root
	d     *os.File // dir itself, for the renames an os.Root has no call for
	name  string
	check Check
	lock  *sync.Mutex

	tmp      string      // the name beside it; "" when no file of ours is there
	ours     os.FileInfo // the new file, as written to tmp
	data     []byte
	moved    bool // the directory's names were changed
	unsynced bool // … and that isn't on the disk yet
}

func newPlacing(dir *os.Root, name string, check Check) (*placing, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return nil, &os.PathError{Op: "open", Path: filepath.Join(dir.Name(), name), Err: ErrEscapes} // the renames take it as it is
	}
	d, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	p := &placing{dir: dir, d: d, name: name, check: check, lock: placeLock(dir.Name(), name)}
	p.lock.Lock()
	return p, nil
}

func (p *placing) close() {
	p.dropTemp()
	if p.moved {
		p.sweep()
	}
	if p.unsynced {
		p.sync()
	}
	_ = p.d.Close()
	p.lock.Unlock()
}

// named notes that the directory's names were changed.
func (p *placing) named() { p.moved, p.unsynced = true, true }

// sync puts the directory's names on the disk.
func (p *placing) sync() {
	_ = p.d.Sync()
	p.unsynced = false
}

func (p *placing) dropTemp() {
	if p.tmp != "" {
		_ = p.dir.Remove(p.tmp)
	}
	p.tmp, p.ours = "", nil
}

// look is what is at the name (nil: nothing), once check has accepted it.
func (p *placing) look(op string) (os.FileInfo, error) {
	fi, err := p.dir.Lstat(p.name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fi = nil
	case err != nil:
		return nil, err
	case fi.IsDir():
		return nil, isDir(op, p.dir, p.name)
	}
	if p.check != nil {
		if err := p.check(p.dir, p.name, fi); err != nil {
			return nil, err
		}
	}
	return fi, nil
}

// write puts data at the name; perm is a new file's mode.
func (p *placing) write(data []byte, perm os.FileMode) error {
	p.data = data
	waited := 0
	for range placeTries + writerWaits {
		fi, err := p.look("write")
		if err != nil {
			return err
		}
		mode := perm
		if fi != nil && fi.Mode().IsRegular() {
			mode = fi.Mode().Perm()
		}
		if p.ours == nil || p.ours.Mode().Perm() != mode {
			if err := p.writeTemp(mode); err != nil {
				return err
			}
			continue // writing it took its time: look again, right before the exchange
		}
		step(StepChecked)
		if p.check == nil { // whatever is there is to be replaced
			return p.renameOver()
		}
		if fi == nil {
			switch err := renameNew(p.d, p.tmp, p.name); {
			case err == nil:
				p.tmp = ""
				p.named()
				return nil
			case errors.Is(err, fs.ErrExist):
				continue // someone made the file meanwhile
			case errors.Is(err, errNoSwap):
				return p.renameOver()
			default:
				return err
			}
		}
		patient := waited < writerWaits
		if patient && p.openForWriting(p.name, fi) {
			letWrite(waited)
			waited++
			continue
		}
		switch err := swapNames(p.d, p.tmp, p.name); {
		case err == nil:
		case errors.Is(err, fs.ErrNotExist):
			continue // someone removed the file meanwhile
		case errors.Is(err, errNoSwap):
			return p.renameOver()
		default:
			return err
		}
		p.named()
		step(StepSwapped)
		out, err := p.dir.Lstat(p.tmp)
		if errors.Is(err, fs.ErrNotExist) { // a file server that took the exchange for a rename
			p.tmp = ""
			return nil
		}
		if err == nil && p.discard(fi, out, patient) {
			return nil
		}
		step(StepBack)
		if err := p.putBack(); err != nil {
			return err
		}
	}
	return p.restless()
}

// restless is the end of a write or a removal that never found the file
// still for long enough.
func (p *placing) restless() error {
	return fmt.Errorf("%s: something else keeps saving it", p.name)
}

// writeTemp writes the new file beside the name.
func (p *placing) writeTemp(mode os.FileMode) error {
	p.dropTemp()
	tmp := tempName(p.name)
	f, err := p.dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	p.tmp = tmp
	err = f.Chmod(mode) // the umask doesn't decide it
	if err == nil {
		_, err = f.Write(p.data)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		p.ours, err = p.dir.Lstat(tmp)
	}
	return err
}

// renameOver renames the new file over whatever is at the name.
func (p *placing) renameOver() error {
	if err := p.dir.Rename(p.tmp, p.name); err != nil {
		return err
	}
	p.tmp = ""
	p.named()
	return nil
}

// discard removes the file out, which is under the temporary name now, when
// it is still the one check accepted at the name (was): the same file, with
// the same mode, that check accepts again and nobody is writing in. patient:
// whether one that is only open for writing counts.
//
// The new names go to the disk before the old file goes away. That takes a
// disk its milliseconds, in which a program that had found the old file just
// before the exchange comes to open it: the lease shows it (without one, the
// bytes are looked at once more).
func (p *placing) discard(was, out os.FileInfo, patient bool) bool {
	if !os.SameFile(was, out) || was.Mode() != out.Mode() {
		return false
	}
	h := holdStill(p.dir, p.tmp, out)
	defer h.release()
	same := func() bool { return p.check == nil || p.check(p.dir, p.tmp, out) == nil }
	if patient && h.busy || !same() || patient && !h.still() {
		return false
	}
	p.sync()
	if !h.leased && !same() || patient && !h.still() {
		return false
	}
	p.dropTemp()
	return true
}

// putBack exchanges the two names again: what came out, someone's save, is
// at its name as before. What comes out this time is the new file, or a
// save somebody made over it in between: that is the later one, and goes to
// the name in turn. Afterwards the new file is at the temporary name again,
// or gone (p.ours nil).
func (p *placing) putBack() error {
	in, ours := p.ours, true // what is at the name, and whether it is the new file
	for range placeTries {
		next, err := p.dir.Lstat(p.tmp)
		if err == nil {
			err = swapNames(p.d, p.tmp, p.name)
		}
		if errors.Is(err, fs.ErrNotExist) { // the file was removed after that save was made
			p.dropTemp()
			return nil
		}
		if err != nil {
			p.tmp = "" // it is all there is of that save
			return err
		}
		if p.untouched(in, ours) {
			if !ours {
				p.dropTemp() // saved over by the one at the name now
			}
			return nil
		}
		in, ours = next, false
	}
	p.tmp = ""
	return p.restless()
}

// untouched reports whether the file at the temporary name is was, as it
// was put at the name an instant ago: nobody replaced it or wrote in it
// there. ours: it is the new file, whose bytes are known.
func (p *placing) untouched(was os.FileInfo, ours bool) bool {
	fi, err := p.dir.Lstat(p.tmp)
	if err != nil || !os.SameFile(was, fi) {
		return false
	}
	h := holdStill(p.dir, p.tmp, fi)
	for i := 0; h.busy && i < writerWaits; i++ {
		h.release()
		letWrite(i)
		h = holdStill(p.dir, p.tmp, fi)
	}
	defer h.release()
	if fi, err = p.dir.Lstat(p.tmp); err != nil || !os.SameFile(was, fi) || fi.Size() != was.Size() || !fi.ModTime().Equal(was.ModTime()) {
		return false
	}
	if !ours {
		return true
	}
	if h.f == nil {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(h.f, int64(len(p.data))+1))
	return err == nil && bytes.Equal(b, p.data)
}

// remove takes the file away from the name.
func (p *placing) remove() error {
	waited := 0
	for range placeTries + writerWaits {
		fi, err := p.look("remove")
		if err != nil || fi == nil {
			return err
		}
		step(StepChecked)
		patient := waited < writerWaits
		if p.check != nil && patient && p.openForWriting(p.name, fi) {
			letWrite(waited)
			waited++
			continue
		}
		tmp := tempName(p.name)
		if err := p.dir.Rename(p.name, tmp); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		p.tmp = tmp
		p.named()
		step(StepSwapped)
		out, err := p.dir.Lstat(tmp)
		if err == nil && (p.check == nil && !out.IsDir() || p.discard(fi, out, patient)) {
			p.dropTemp()
			return nil
		}
		step(StepBack)
		err = renameNew(p.d, tmp, p.name)
		if errors.Is(err, errNoSwap) {
			err = p.dir.Rename(tmp, p.name)
		}
		switch {
		case err == nil:
			p.tmp = ""
		case errors.Is(err, fs.ErrExist): // saved anew meanwhile: that is the later one
			p.dropTemp()
		default:
			p.tmp = "" // it is all there is of that save
			return err
		}
	}
	return p.restless()
}

// openForWriting reports whether some program has the file name open for
// writing, as far as can be told.
func (p *placing) openForWriting(name string, fi os.FileInfo) bool {
	h := holdStill(p.dir, name, fi)
	defer h.release()
	return h.busy
}

// hold is a file nobody opens for writing until release: whoever tries
// waits that long, and still tells that one has. busy: someone had it open
// for writing already. Where the file can't be leased — its file system
// knows none, it is another user's, it is no regular file — it says and
// does nothing.
type hold struct {
	f      *os.File
	leased bool
	busy   bool
}

func holdStill(dir *os.Root, name string, fi os.FileInfo) hold {
	if !fi.Mode().IsRegular() {
		return hold{}
	}
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return hold{}
	}
	if nfi, err := f.Stat(); err != nil || !os.SameFile(fi, nfi) {
		f.Close()
		return hold{}
	}
	h := hold{f: f}
	h.leased, h.busy = lease(f)
	return h
}

func (h hold) still() bool { return !h.leased || leaseHeld(h.f) }

func (h hold) release() {
	if h.f != nil {
		_ = h.f.Close() // the lease goes with it
	}
}

// sweep removes the temporary files that writes of this same name left
// when they were killed.
func (p *placing) sweep() {
	names, _ := p.d.Readdirnames(sweepNames)
	for _, n := range names {
		if tempOf(n) != p.name {
			continue
		}
		if fi, err := p.dir.Lstat(n); err == nil && fi.Mode().IsRegular() && time.Since(namedAt(fi)) > staleTemp {
			_ = p.dir.Remove(n)
		}
	}
}
