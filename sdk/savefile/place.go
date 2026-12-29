package savefile

// place.go — how a file is put in another's place without throwing away one
// nobody looked at.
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
// same name removes it once it is staleTemp old (sweep).

import (
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// errNoSwap is a file system (or a kernel) that can't do a rename's variant.
var errNoSwap = errors.New("the file system can't exchange two names")

const (
	// placeTries bounds the rounds of one write: each is another writer's
	// save that Check accepted all the same (the same bytes again).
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

// swapTest is what a test sets: noSwap makes the exchange answer as a file
// system without it, noLink the hard link that stands in for a rename to a
// new name.
var swapTest struct{ noSwap, noLink bool }

// The steps Options.At is called at.
const (
	StepChecked = "checked" // what is there was looked at; next, the new file takes its place
	StepSwapped = "swapped" // it has taken it; next, what came out is looked at
	StepBack    = "back"    // that wasn't what was looked at; next, it is put back
	StepWait    = "wait"    // a program has the file open for writing; next, a moment is let pass
)

// letWrite lets the nth moment pass in which a program that has the file open
// for writing may finish.
func (p *placing) letWrite(n int) {
	p.step(StepWait)
	time.Sleep(time.Millisecond << n)
}

func (p *placing) step(s string) {
	if p.o.At != nil {
		p.o.At(s)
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
	dir  Dir
	d    *os.File // dir itself, for the renames a Dir has no call for
	name string
	o    Options
	lock *sync.Mutex

	body  io.Reader
	begun bool  // body was read from
	start int64 // where it began, when it can be read again (-1: it can't)

	tmp      string      // the name beside it; "" when no file of ours is there
	own      *os.File    // the new file, open for reading (nil: none)
	ours     os.FileInfo // … as it was written
	dress    dress       // … and what the one it was dressed for looked like
	sum      uint64      // … and its bytes, by seed
	seed     maphash.Seed
	noSwap   bool // this file system can't exchange two names
	moved    bool // the directory's names were changed
	unsynced bool // … and that isn't on the disk yet
}

// dress is what a file has beside its text. The zero one is no file's.
type dress struct {
	mode     os.FileMode
	uid, gid uint32
}

func dressOf(fi os.FileInfo) dress {
	if fi == nil {
		return dress{}
	}
	d := dress{mode: fi.Mode()}
	d.uid, d.gid = ownerOf(fi)
	return d
}

func newPlacing(dir Dir, name string, o Options) (*placing, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return nil, &os.PathError{Op: "open", Path: filepath.Join(dir.Name(), name), Err: os.ErrInvalid} // the renames take it as it is
	}
	d, err := dir.OpenFile(".", os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrPermission) { // one may write in it and not list it: nothing is swept, nor its names synced
		d, err = dir.OpenFile(".", openNames, 0)
	}
	if err != nil {
		return nil, err
	}
	p := &placing{dir: dir, d: d, name: name, o: o, lock: placeLock(dir.Name(), name), seed: maphash.MakeSeed()}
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
	if p.own != nil {
		_ = p.own.Close()
	}
	p.tmp, p.own = "", nil
}

// look is what is at the name (nil: nothing), once Check has accepted it.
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
	if p.o.Check != nil {
		if err := p.o.Check(p.dir, p.name, fi); err != nil {
			return nil, err
		}
	}
	return fi, nil
}

// write puts what body holds at the name.
func (p *placing) write(body io.Reader) (os.FileInfo, error) {
	p.body = body
	waited := 0
	for range placeTries + writerWaits {
		fi, err := p.look("write")
		if err != nil {
			return nil, err
		}
		// Writing the new file takes its time, and so may dressing it: look
		// again after either, right before the exchange.
		if p.own == nil {
			if err := p.writeTemp(fi); err != nil {
				return nil, err
			}
			continue
		}
		if p.dress != dressOf(fi) {
			if err := p.redress(fi); err != nil {
				return nil, err
			}
			continue
		}
		p.step(StepChecked)
		if p.o.Check == nil || p.noSwap && fi != nil { // whatever is there is to be replaced, or was looked at just now
			return p.renameOver()
		}
		if fi == nil {
			switch err := renameNew(p.d, p.tmp, p.name); {
			case err == nil:
				p.tmp = ""
				p.named()
				return p.ours, nil
			case errors.Is(err, fs.ErrExist):
				continue // someone made the file meanwhile
			case errors.Is(err, errNoSwap):
				return p.renameOver()
			default:
				return nil, err
			}
		}
		patient := waited < writerWaits
		if patient && p.openForWriting(p.name, fi) {
			p.letWrite(waited)
			waited++
			continue
		}
		switch err := swapNames(p.d, p.tmp, p.name); {
		case err == nil:
		case errors.Is(err, fs.ErrNotExist):
			continue // someone removed the file meanwhile
		case errors.Is(err, errNoSwap):
			p.noSwap = true
			continue // look once more, and rename right after that
		default:
			return nil, err
		}
		p.named()
		p.step(StepSwapped)
		out, err := p.dir.Lstat(p.tmp)
		if errors.Is(err, fs.ErrNotExist) { // a file server that took the exchange for a rename
			p.tmp = ""
			return p.ours, nil
		}
		if err == nil && p.discard(fi, out, patient) {
			return p.ours, nil
		}
		p.step(StepBack)
		if err := p.putBack(); err != nil {
			return nil, err
		}
	}
	return nil, p.restless()
}

// restless is the end of a write or a removal that never found the file
// still for long enough.
func (p *placing) restless() error {
	return fmt.Errorf("%s: something else keeps saving it", p.name)
}

// writeTemp writes the new file beside the name, dressed for the one it is to
// replace (nil: none). The lock is let go meanwhile: a body may be long in
// coming, and other files' writes wait for the same lock.
func (p *placing) writeTemp(was os.FileInfo) error {
	p.lock.Unlock()
	defer p.lock.Lock()
	p.dropTemp()
	if err := p.rewind(); err != nil {
		return err
	}
	tmp := tempName(p.name)
	f, err := p.dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	p.tmp = tmp
	// open for reading from here on, whatever its mode will let one do
	if p.own, err = p.dir.OpenFile(tmp, os.O_RDONLY, 0); err != nil {
		p.own = nil
	}
	sum := &maphash.Hash{}
	sum.SetSeed(p.seed)
	if err == nil {
		_, err = io.CopyBuffer(io.MultiWriter(f, sum), p.body, make([]byte, 256<<10))
	}
	if err == nil {
		err = p.o.dress(f, was)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		p.ours, err = p.own.Stat()
	}
	p.sum, p.dress = sum.Sum64(), dressOf(was)
	return err
}

// rewind goes back to where body began. One that can't (a connection) is
// written once: when its file was saved over as it stood at the name for an
// instant, and Check accepts what is there now, there is nothing left to write.
func (p *placing) rewind() error {
	s, ok := p.body.(io.Seeker)
	if !p.begun {
		p.begun, p.start = true, -1
		if ok {
			if at, err := s.Seek(0, io.SeekCurrent); err == nil {
				p.start = at
			}
		}
		return nil
	}
	if p.start < 0 {
		return p.restless()
	}
	_, err := s.Seek(p.start, io.SeekStart)
	return err
}

// redress is for a file whose mode or owner changed since the new one was
// written to replace it, or that came or went.
func (p *placing) redress(was os.FileInfo) error {
	err := p.o.dress(p.own, was)
	if err == nil {
		err = p.own.Sync()
	}
	if err == nil {
		p.ours, err = p.own.Stat()
	}
	p.dress = dressOf(was)
	return err
}

// dress gives the new file f its mode and its owner.
func (o Options) dress(f *os.File, was os.FileInfo) error {
	if o.Dress != nil {
		return o.Dress(f, was)
	}
	mode := o.Mode.Perm()
	switch {
	case was != nil && was.Mode().IsRegular():
		mode = was.Mode().Perm()
	case mode == 0:
		mode = 0o644
	}
	return f.Chmod(mode) // the umask doesn't decide it
}

// renameOver renames the new file over whatever is at the name.
func (p *placing) renameOver() (os.FileInfo, error) {
	if err := p.dir.Rename(p.tmp, p.name); err != nil {
		return nil, err
	}
	p.tmp = ""
	p.named()
	return p.ours, nil
}

// discard removes the file out, which is under the temporary name now, when
// it is still the one Check accepted at the name (was): the same file, with
// the same mode and owner, that Check accepts again and nobody is writing in.
// patient: whether one that is only open for writing counts.
//
// The new names go to the disk before the old file goes away. That takes a
// disk its milliseconds, in which a program that had found the old file just
// before the exchange comes to open it: the lease shows it (without one, the
// bytes are looked at once more).
func (p *placing) discard(was, out os.FileInfo, patient bool) bool {
	if !os.SameFile(was, out) || dressOf(was) != dressOf(out) {
		return false
	}
	h := holdStill(p.dir, p.tmp, out)
	defer h.release()
	same := func() bool { return p.o.Check == nil || p.o.Check(p.dir, p.tmp, out) == nil }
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
// or gone (p.own nil).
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
		p.letWrite(i)
		h = holdStill(p.dir, p.tmp, fi)
	}
	defer h.release()
	if fi, err = p.dir.Lstat(p.tmp); err != nil || !os.SameFile(was, fi) || fi.Size() != was.Size() || !fi.ModTime().Equal(was.ModTime()) {
		return false
	}
	if !ours {
		return true
	}
	sum := &maphash.Hash{}
	sum.SetSeed(p.seed)
	n, err := io.Copy(sum, io.NewSectionReader(p.own, 0, was.Size()+1))
	return err == nil && n == was.Size() && sum.Sum64() == p.sum
}

// remove takes the file away from the name.
func (p *placing) remove() error {
	waited := 0
	for range placeTries + writerWaits {
		fi, err := p.look("remove")
		if err != nil || fi == nil {
			return err
		}
		p.step(StepChecked)
		patient := waited < writerWaits
		if p.o.Check != nil && patient && p.openForWriting(p.name, fi) {
			p.letWrite(waited)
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
		p.step(StepSwapped)
		out, err := p.dir.Lstat(tmp)
		if err == nil && (p.o.Check == nil && !out.IsDir() || p.discard(fi, out, patient)) {
			p.dropTemp()
			return nil
		}
		p.step(StepBack)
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

func holdStill(dir Dir, name string, fi os.FileInfo) hold {
	if !fi.Mode().IsRegular() {
		return hold{}
	}
	f, err := dir.OpenFile(name, openStill, 0)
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
		if tempOf(n) != tempStem(p.name) {
			continue
		}
		if fi, err := p.dir.Lstat(n); err == nil && fi.Mode().IsRegular() && time.Since(namedAt(fi)) > staleTemp {
			_ = p.dir.Remove(n)
		}
	}
}
