package main

// The judge: a state is put into a folder, served by a fresh process of the
// program, and its databases are opened with SQLite as the next start of a
// tile would. Everything is read and compared, then written to, closed and
// opened again. After a clean unmount the old program has to find the same.
// Some states are also given to the old program first.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// expect is what must be found in a state.
type expect struct {
	Databases   []expectDB `json:"databases"`
	Others      *others    `json:"others,omitempty"`
	First, Last int        // the moments at which the power may have gone
}

type expectDB struct {
	Path     string  `json:"path"`
	Set      setting `json:"set"`
	Contents []bound `json:"contents"` // all it ever had, in order
	Allow    span    `json:"allow"`    // which of them it may have
	Told     int     `json:"told"`     // the last one that was told as done
}

// Verdicts.
const (
	right   = "right"
	alone   = "SQLite alone" // wrong, but so it is without encryption (setting.shaky)
	refused = "refused"      // an error, because something can't be read
	broken  = "broken"       // SQLite calls it malformed, though all of it can be read
	wrong   = "wrong"        // it opens with something else
	stuck   = "stuck"        // there was no answer in a minute
)

type verdict struct {
	kind  string
	where string // the step at which it went wrong
	text  string
	found string // of a right one: as told, the one under way, earlier
	said  string // the program's own words
}

func (v verdict) String() string {
	if v.kind == right {
		return right + " (" + v.found + ")"
	}
	return fmt.Sprintf("%s: %s: %s", v.kind, v.where, v.text)
}

// worker judges one state after the other.
type worker struct {
	dir     string
	prog    *program // nil: no encryption
	old     *program // that of the last release; nil: there is none
	after   bool     // the old one reads the volume afterwards
	back    bool     // it also has the state first, as when somebody goes back to the last release
	itsOwn  bool     // the state comes from a session of the old one (goBack)
	compare bool     // it mustn't have right what this one refuses
	kind    helperKind
	h       *helper
	n       int
	held    []string // what each database of this state was found to hold
	up      *mounted // the volume that is served now
}

// mount has p serve a state's volume, after what xbind does before that.
// Whatever happens, judge ends it.
func (w *worker) mount(p *program, cipher, view string) (m *mounted, err error) {
	if w.up != nil {
		panic("a volume is still up")
	}
	if err := w.helper(); err != nil {
		panic(ours{err})
	}
	if err := p.ensureInit(cipher, nil); err != nil {
		return nil, err
	}
	if m, err = p.mount(cipher, view, nil); err == nil {
		w.up = m
	}
	return m, err
}

// helper starts one if there is none; an earlier state may have ended it.
func (w *worker) helper() (err error) {
	if w.h != nil && w.h.dead == nil {
		return nil
	}
	if w.h, err = startHelper(w.kind); err == nil {
		w.h.serves(func() *mounted { return w.up })
	}
	return err
}

// failedTo is the verdict for an error of the program itself.
func failedTo(kind, where string, m *mounted, err error) verdict {
	v := verdict{kind: kind, where: where, text: err.Error()}
	if m != nil {
		v.said = m.last()
	}
	if errors.Is(err, errStuck) {
		v.kind = stuck
	}
	return v
}

// unmount ends what mount began.
func (w *worker) unmount() error {
	m := w.up
	w.up = nil
	return m.unmount()
}

// A state is as old as this, all of its files the same; what was changed
// later (stateFile.later) is so much younger. A program may go by the times of
// files to find out whether another one was at work in between.
const (
	stateAge  = 20 * time.Minute
	muchLater = 10 * time.Minute
)

// put writes the files of a state into the new folder dir.
func put(files []stateFile, dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	old := unix.NsecToTimespec(time.Now().Add(-stateAge).UnixNano())
	young := unix.NsecToTimespec(time.Now().Add(-stateAge + muchLater).UnixNano())
	links := map[int]string{}
	var buf []byte
	for i := range files {
		f := &files[i]
		p := filepath.Join(dir, f.path)
		switch old, again := links[f.num]; {
		case f.folder:
			err := os.Mkdir(p, 0o700)
			for k, v := range f.xattr {
				err = errors.Join(err, unix.Setxattr(p, k, []byte(v), 0))
			}
			if err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			continue
		case f.target != "":
			if err := os.Symlink(f.target, p); err != nil {
				return err
			}
			continue
		case again:
			if err := os.Link(old, p); err != nil {
				return err
			}
			continue
		}
		links[f.num] = p
		buf = f.bytes(buf)
		fd, err := unix.Open(p, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0o600)
		if err != nil {
			return &os.PathError{Op: "create", Path: p, Err: err}
		}
		if len(buf) > 0 {
			var n int
			if n, err = unix.Pwrite(fd, buf, 0); err == nil && n != len(buf) {
				err = syscall.ENOSPC
			}
		}
		if err == nil && f.mode != 0o600 {
			err = unix.Fchmod(fd, f.mode)
		}
		for k, v := range f.xattr {
			if err == nil {
				err = unix.Fsetxattr(fd, k, []byte(v), 0)
			}
		}
		if err = errors.Join(err, unix.Close(fd)); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		when := old
		if f.later {
			when = young
		}
		if err := unix.UtimesNanoAt(unix.AT_FDCWD, p, []unix.Timespec{when, when}, 0); err != nil {
			return &os.PathError{Op: "set the time of", Path: p, Err: err}
		}
	}
	return nil
}

// ours is an error of this test, not of what it tests.
type ours struct{ error }

// judge opens one state. twins are what the same cut may leave without
// encryption (cutter.plainly), where SQLite alone isn't safe. The error is about
// the test itself.
func (w *worker) judge(files []stateFile, e *expect, twins []map[string][]byte) (v verdict, err error) {
	defer func() {
		p := recover()
		if w.up != nil {
			w.up.kill()
			w.up = nil
		}
		switch p := p.(type) {
		case nil:
		case ours:
			err = p.error
		default:
			panic(p) // a mistake in this test must never pass for a verdict
		}
		if err == nil && v.kind == "" {
			err = errors.New("no verdict")
		}
	}()
	if err := w.helper(); err != nil {
		return v, err
	}
	w.n++
	dir := filepath.Join(w.dir, fmt.Sprint(w.n))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return v, err
	}
	defer os.RemoveAll(dir)
	if v, err = w.open(files, e, dir); err != nil {
		return v, err
	}
	switch v.kind {
	case right:
		if w.back && w.old != nil && w.prog != nil {
			held := w.held
			b, err := w.backAndForth(files, e, dir)
			if err != nil || b.kind != right {
				return b, err
			}
			w.held = held
		}
	case wrong, broken:
		if e.shaky() {
			sorry := w.prog == nil
			for i := 0; i < len(twins) && !sorry; i++ {
				if sorry, err = w.plainFails(twins[i], e, filepath.Join(dir, fmt.Sprintf("plain%d", i))); err != nil {
					return v, err
				}
			}
			if sorry {
				v.kind = alone
			}
		}
	}
	if w.itsOwn && v.kind == wrong {
		old, err := w.oldHasIt(files, e, dir, "cipher5")
		if err != nil {
			return v, err
		}
		if old.kind == wrong { // nobody brings it back
			v.text = "the old program lost it by itself: " + v.String()
			v.kind, v.where = refused, "lost by the old program"
		}
	} else if w.compare && w.old != nil && w.prog != nil && (v.kind == refused || v.kind == broken) {
		old, err := w.oldHasIt(files, e, dir, "cipher4")
		if err != nil {
			return v, err
		}
		if old.kind == right {
			v.text = "the old program has this right, this one doesn't: " + v.String()
			v.kind, v.where = wrong, "compared with the old program"
		}
	}
	return v, nil
}

// shaky: see setting.shaky.
func (e *expect) shaky() bool {
	return slices.ContainsFunc(e.Databases, func(d expectDB) bool { return d.Set.shaky() })
}

// oldHasIt puts a state into dir/name for the old program and answers what comes
// of it, right only if all is. It leaves what the old one made of the state.
func (w *worker) oldHasIt(files []stateFile, e *expect, dir, name string) (v verdict, err error) {
	cipher, view := filepath.Join(dir, name), filepath.Join(dir, name+"-view")
	if err := errors.Join(put(files, cipher), os.Mkdir(view, 0o700)); err != nil {
		return v, err
	}
	if _, err := w.mount(w.old, cipher, view); err != nil {
		return verdict{kind: refused, where: "mount"}, nil
	}
	v = w.databases(view, e)
	if w.unmount() != nil && v.kind == right {
		v = verdict{kind: refused, where: "unmount"}
	}
	return v, nil
}

// backAndForth lets the old program have a state first: after the cut somebody
// went back to the last release, used the database if that could, and came
// forward again. What the program under test had kept for itself is out of date
// then and must do no harm. What the old one brought back and wrote has to be
// there; where it couldn't open the database, this one has to do what it does
// without that. Two things can't be asked. Where the old one lost something by
// itself, that is written down: nobody brings it back. And where it failed while
// it changed each row, there and back, it may have done the first of the two.
func (w *worker) backAndForth(files []stateFile, e *expect, dir string) (v verdict, err error) {
	const name = "cipher3"
	old, err := w.oldHasIt(files, e, dir, name)
	if err != nil {
		return v, err
	}
	v = verdict{kind: right}
	had := old.kind == right
	if !had && e.shaky() || old.kind == wrong || old.kind == broken || strings.HasPrefix(old.where, changing) {
		return v, nil // whatever comes now may be SQLite's own doing, or is the old one's
	}
	cipher, view := filepath.Join(dir, name), filepath.Join(dir, "view3")
	if err := os.Mkdir(view, 0o700); err != nil {
		return v, err
	}
	m, err := w.mount(w.prog, cipher, view)
	if err != nil {
		v = failedTo(refused, "mount", m, err)
	} else {
		if had {
			v = w.again(view, e)
		} else {
			v = w.looks(view, e)
		}
		if err := w.unmount(); err != nil && v.kind == right {
			v = failedTo(wrong, "unmount", m, err)
		}
		v.said = m.last() + v.said
	}
	if left := leftovers(cipher); left != "" && v.kind == right {
		v = verdict{kind: wrong, where: "after the unmount", text: left + " is still in the ciphertext folder", said: v.said}
	}
	if v.kind != right {
		if had && v.kind != stuck {
			v.kind = wrong // it was right already
		}
		v.where = strings.TrimSpace("after the old program " + map[bool]string{true: "used it", false: "tried"}[had] + ": " + v.where)
	}
	return v, nil
}

// looks is what is in the databases of a state, without a change to them.
func (w *worker) looks(view string, e *expect) verdict {
	v := verdict{kind: right}
	for i := range e.Databases {
		d := &e.Databases[i]
		dv, _ := w.look(filepath.Join(view, d.Path), d)
		w.ask(request{Do: "close", Conn: "j"})
		if worse(dv, v) {
			v = dv
		}
		if w.h.dead != nil {
			break
		}
	}
	return v
}

// plainFails reports whether SQLite makes nothing better of a state without
// encryption. twin is its databases, journals and logs.
func (w *worker) plainFails(twin map[string][]byte, e *expect, dir string) (bool, error) {
	for name, b := range twin {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return false, err
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return false, err
		}
	}
	held := w.held
	defer func() { w.held = held }()
	if err := errors.Join(os.MkdirAll(dir, 0o700), w.helper()); err != nil {
		return false, err
	}
	return w.databases(dir, &expect{Databases: e.Databases}).kind != right, nil
}

// notThere: the error of a helper says that there is no such file.
func notThere(err string) bool {
	return strings.Contains(err, "no such file") || strings.Contains(err, "FileNotFound")
}

// open puts a state into dir and opens it.
func (w *worker) open(files []stateFile, e *expect, dir string) (v verdict, err error) {
	cipher, view := filepath.Join(dir, "cipher"), filepath.Join(dir, "view")
	if err := put(files, cipher); err != nil {
		return v, err
	}
	if w.prog == nil {
		return w.databases(cipher, e), nil
	}
	if err := os.Mkdir(view, 0o700); err != nil {
		return v, err
	}
	m, err := w.mount(w.prog, cipher, view)
	if err != nil {
		return failedTo(refused, "mount", m, err), nil
	}
	v = w.databases(view, e)
	if err := w.unmount(); err != nil && v.kind == right {
		v = failedTo(wrong, "unmount", m, err)
	}
	v.said = m.last() + v.said
	if v.kind != right {
		return v, nil
	}
	if left := leftovers(cipher); left != "" {
		return verdict{kind: wrong, where: "after the unmount", text: left + " is still in the ciphertext folder", said: v.said}, nil
	}
	if w.old == nil || !w.after {
		return v, nil
	}
	if m, err = w.mount(w.old, cipher, view); err != nil {
		return failedTo(wrong, "old program", m, err), nil
	}
	o := w.again(view, e)
	if err := w.unmount(); err != nil && o.kind == right {
		o = failedTo(wrong, "unmount", m, err)
	}
	if o.kind != right {
		if o.kind != stuck {
			o.kind = wrong
		}
		o.where, o.said = "old program: "+o.where, v.said+"\n"+m.last()+o.said
		return o, nil
	}
	return v, nil
}

// leftovers is a file in the ciphertext folder that no volume has, if there is
// any: neither one of the format's own nor one with an encrypted name.
func leftovers(cipher string) (found string) {
	err := filepath.WalkDir(cipher, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == cipher {
			return err
		}
		switch n := e.Name(); {
		case n == "gocryptfs.diriv", n == "gocryptfs.conf" && filepath.Dir(p) == cipher, strings.HasPrefix(n, "gocryptfs.longname."):
			return nil
		default:
			if b, err := base64.RawURLEncoding.DecodeString(n); err == nil && len(b) > 0 && len(b)%16 == 0 {
				return nil
			}
			found, _ = filepath.Rel(cipher, p)
			return fs.SkipAll
		}
	})
	if err != nil {
		panic(ours{err})
	}
	return found
}

// The judge's own table, which it writes into every database it could read.
const mine = "zz_judge"

var skipMine = []string{mine}

// ask has the helper do something. When it ends in the middle of that, or
// doesn't answer, that is an error too.
func (w *worker) ask(rq request) reply {
	rp, err := w.h.ask(rq)
	switch {
	case err == nil:
		return rp
	case errors.Is(err, errStuck):
		return reply{Err: err.Error(), Code: codeStuck}
	case errors.Is(err, errDied):
		return reply{Err: err.Error(), Code: codeDied}
	}
	panic(ours{err})
}

const (
	codeDied  = -1
	codeStuck = -2
)

// SQLite's codes for a file that is broken, as opposed to one that can't be
// read.
const (
	sqliteCorrupt = 11
	sqliteNotADB  = 26
)

// failed is the verdict for an error at a step with the database path.
// SQLite says "malformed" also when the system answered EIO
// (SQLITE_IOERR_CORRUPTFS), so the files are looked through.
func (w *worker) failed(where, path string, rp reply) verdict {
	v := verdict{kind: refused, where: where, text: rp.Err}
	if rp.Code == codeStuck {
		v.kind, v.said = stuck, w.h.said
	}
	if c := rp.Code & 0xff; rp.Code < 0 || (c != sqliteCorrupt && c != sqliteNotADB) {
		return v
	}
	for _, f := range []string{path, path + "-journal", path + "-wal"} {
		for _, b := range w.ask(request{Do: "read", Path: f}).Blocks {
			if b.Err != "" {
				v.text += ", because a block of " + filepath.Base(f) + " can't be read"
				return v
			}
		}
	}
	v.kind = broken
	return v
}

// databases judges all databases of a state, then the other files.
func (w *worker) databases(view string, e *expect) verdict {
	v := verdict{kind: right}
	w.held = make([]string, len(e.Databases))
	for i := range e.Databases {
		d := &e.Databases[i]
		var dv verdict
		dv, w.held[i] = w.database(filepath.Join(view, d.Path), d)
		if dv.kind == right {
			dv = w.listed(filepath.Join(view, d.Path), dv)
		}
		if worse(dv, v) {
			dv.where = strings.TrimSpace(dv.where + " " + d.Path)
			v = dv
		}
		if w.h.dead != nil {
			return v
		}
	}
	if v.kind == right && e.Others != nil {
		for _, name := range e.Others.paths() {
			rp := w.ask(request{Do: "read", Path: filepath.Join(view, name)})
			if w.h.dead != nil {
				return w.failed("other file "+name, "", rp)
			}
			if why := e.Others.judge(name, &rp, notThere(rp.Err), e.First, e.Last, w.prog == nil); why != "" {
				return verdict{kind: wrong, where: "other file " + name, text: why}
			}
		}
		if rp := w.ask(request{Do: "list", Path: view}); rp.Err != "" {
			return verdict{kind: wrong, where: "list the folder", text: rp.Err}
		}
	}
	return v
}

// listed looks for the file of a database, which was found right (v), in the
// list of its folder. The program finds a file with a long name without that,
// but nobody else does.
func (w *worker) listed(path string, v verdict) verdict {
	rp := w.ask(request{Do: "list", Path: filepath.Dir(path)})
	if rp.Err != "" {
		return w.failed("list the folder of", "", rp)
	}
	if !slices.Contains(rp.Names, filepath.Base(path)) {
		return verdict{kind: refused, where: "list the folder of", text: "it isn't in the list"}
	}
	return v
}

// worse: a tells more against a program than b.
func worse(a, b verdict) bool {
	rank := func(v verdict) int {
		return slices.Index([]string{right + "as told", right + "earlier", right + "the one under way", refused, broken, wrong, stuck}, v.kind+v.found)
	}
	return rank(a) > rank(b)
}

// rows is what the judge writes: enough to need new pages, or old free ones.
const (
	myRows   = 12
	myLength = 3000
)

// changing is the last thing that the judge does with a database.
const changing = "change each row"

// database judges one: what is in it, and whether it can be used. Every other
// time somebody only reads it at first, and closes it.
func (w *worker) database(path string, d *expectDB) (v verdict, content string) {
	v, content = w.look(path, d)
	if v.kind != right {
		w.ask(request{Do: "close", Conn: "j"})
		return v, content
	}
	if w.n%2 == 0 {
		if rp := w.ask(request{Do: "close", Conn: "j"}); rp.Err != "" {
			return w.failed("close", path, rp), content
		}
		if f := w.readable("read to the end, after it was only read,", path); f.kind != right {
			return f, content
		}
		if rp := w.ask(request{Do: "open", Conn: "j", Path: path}); rp.Err != "" {
			return w.failed("open", path, rp), content
		}
	}
	write := []string{}
	for _, p := range d.Set.pragmas() {
		write = append(write, "PRAGMA "+p)
	}
	write = append(write, "BEGIN IMMEDIATE", "PRAGMA user_version=77", "REINDEX",
		"CREATE TABLE "+mine+"(id INTEGER PRIMARY KEY, v TEXT)",
		fmt.Sprintf("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<%d) INSERT INTO %s SELECT i, hex(zeroblob(%d)) FROM n", myRows, mine, myLength/2),
		"COMMIT")
	for _, q := range write {
		if rp := w.ask(request{Do: "run", Conn: "j", SQL: q}); rp.Err != "" {
			w.ask(request{Do: "close", Conn: "j"})
			f := w.failed("write", path, rp)
			f.text += " (" + strings.SplitN(q, "(", 2)[0] + ")"
			return f, content
		}
	}
	// two transactions that change each row, and with that each page of each
	// table: the second takes back what the first did
	for _, by := range []int64{1, -1} {
		if rp := w.ask(request{Do: "change", Conn: "j", Size: by}); rp.Err != "" {
			w.ask(request{Do: "close", Conn: "j"})
			return w.failed(changing, path, rp), content
		}
	}
	if rp := w.ask(request{Do: "close", Conn: "j"}); rp.Err != "" {
		return w.failed("close", path, rp), content
	}
	if f := w.reopen(path, content); f.kind != right {
		return f, content
	}
	if f := w.readable("read to the end", path); f.kind != right {
		return f, content
	}
	return v, content
}

// readable reads a database that is closed and all that lies beside it to the
// end, as somebody does who makes a copy.
func (w *worker) readable(where, path string) verdict {
	for _, f := range []string{path, path + "-journal", path + "-wal", path + "-shm"} {
		rp := w.ask(request{Do: "read", Path: f})
		if w.h.dead != nil {
			return w.failed(where, "", rp)
		}
		if rp.Err != "" && !notThere(rp.Err) {
			return verdict{kind: refused, where: where, text: filepath.Base(f) + ": " + rp.Err}
		}
		for n, b := range rp.Blocks {
			if b.Err != "" {
				return verdict{kind: refused, where: where, text: fmt.Sprintf("block %d of %s: %s", n, filepath.Base(f), b.Err)}
			}
		}
	}
	return verdict{kind: right}
}

// look opens the database and compares what is in it with what may be.
func (w *worker) look(path string, d *expectDB) (verdict, string) {
	if strings.Contains(d.Path, "/") { // whoever uses it makes its folder first; it may be there
		w.ask(request{Do: "mkdir", Path: filepath.Dir(path)})
	}
	for _, rq := range []request{{Do: "open", Conn: "j", Path: path}, {Do: "run", Conn: "j", SQL: "PRAGMA busy_timeout=5000"}} {
		if rp := w.ask(rq); rp.Err != "" {
			return w.failed("open", path, rp), ""
		}
	}
	rp := w.ask(request{Do: "dump", Conn: "j", Skip: skipMine})
	if rp.Err != "" {
		return w.failed("read", path, rp), ""
	}
	content := rp.Text
	if rp = w.ask(request{Do: "check", Conn: "j"}); rp.Err != "" {
		return w.failed("integrity_check", path, rp), ""
	}
	if rp.Text != "ok" {
		return verdict{kind: wrong, where: "integrity_check", text: firstLine([]byte(rp.Text))}, ""
	}
	return d.compare(content), content
}

// compare looks for content among those the database may have.
func (d *expectDB) compare(content string) verdict {
	for n := d.Allow.Hi; n >= d.Allow.Lo; n-- {
		if d.Contents[n].Content != content {
			continue
		}
		v := verdict{kind: right, found: "as told"}
		if n > d.Told {
			v.found = "the one under way"
		} else if n < d.Told {
			v.found = "earlier"
		}
		return v
	}
	may := fmt.Sprintf("may be after %q", d.Contents[d.Allow.Lo].What)
	if d.Allow.Hi > d.Allow.Lo {
		may += fmt.Sprintf(" to %q", d.Contents[d.Allow.Hi].What)
	}
	for n, b := range d.Contents {
		if b.Content != content {
			continue
		}
		text := "a transaction is gone that was told as done"
		if n > d.Allow.Hi {
			text = "a transaction is there that never ended"
		}
		return verdict{kind: wrong, where: "content", text: fmt.Sprintf("%s: it is as after %q, and %s", text, b.What, may)}
	}
	return verdict{kind: wrong, where: "content", text: fmt.Sprintf("it holds what it never held (%s), and %s", content, may)}
}

// reopen opens the database once more: it must hold content and what the
// judge wrote.
func (w *worker) reopen(path, content string) verdict {
	defer w.ask(request{Do: "close", Conn: "j"})
	for _, st := range []struct {
		rq   request
		want string
	}{
		{request{Do: "open", Conn: "j", Path: path}, ""},
		{request{Do: "run", Conn: "j", SQL: "PRAGMA busy_timeout=5000"}, "5000"},
		{request{Do: "dump", Conn: "j", Skip: skipMine}, content},
		{request{Do: "check", Conn: "j"}, "ok"},
		{request{Do: "run", Conn: "j", SQL: "SELECT count(*), sum(length(v)) FROM " + mine}, fmt.Sprintf("%d %d", myRows, myRows*(myLength/2*2))},
	} {
		rp := w.ask(st.rq)
		if rp.Err != "" {
			return w.failed("second open", path, rp)
		}
		if rp.Text != st.want {
			return verdict{kind: wrong, where: "second open", text: fmt.Sprintf("%s %s answers %q, want %q", st.rq.Do, st.rq.SQL, firstLine([]byte(rp.Text)), st.want)}
		}
	}
	return verdict{kind: right}
}

// again is what the old program has to find: every database as the judge
// left it.
func (w *worker) again(view string, e *expect) verdict {
	for i := range e.Databases {
		if v := w.reopen(filepath.Join(view, e.Databases[i].Path), w.held[i]); v.kind != right {
			return v
		}
	}
	if rp := w.ask(request{Do: "list", Path: view}); rp.Err != "" {
		return verdict{kind: wrong, text: "list the folder: " + rp.Err}
	}
	return verdict{kind: right}
}
