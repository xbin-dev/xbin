package main

// The judge: a state is put into a folder, served by a fresh process of the
// program, and its databases are opened with SQLite as the next start of a
// tile would. Everything is read and compared, then written to, closed and
// opened again. After a clean unmount the old program has to find the same.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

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
	dir  string
	prog *program // nil: no encryption
	old  *program // reads the volume afterwards; nil: nobody does
	back bool     // the old one runs on it first, as after going back to the last release
	kind helperKind
	h    *helper
	n    int
	held []string // what each database of this state was found to hold
	up   *mounted // the volume that is served now
}

// mount has p serve a state's volume. Whatever happens, judge ends it.
func (w *worker) mount(p *program, cipher, view string) (m *mounted, err error) {
	if w.up != nil {
		panic("a volume is still up")
	}
	w.up, err = p.mount(cipher, view)
	return w.up, err
}

// unmount ends what mount began.
func (w *worker) unmount() error {
	m := w.up
	w.up = nil
	return m.unmount()
}

// put writes the files of a state into the new folder dir.
func put(files []stateFile, dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	links := map[int]string{}
	var buf []byte
	for i := range files {
		f := &files[i]
		p := filepath.Join(dir, f.path)
		switch old, again := links[f.num]; {
		case f.folder:
			if err := os.Mkdir(p, 0o700); err != nil {
				return err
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
	}
	return nil
}

// ours is an error of this test, not of what it tests.
type ours struct{ error }

// judge opens one state. The error is about the test itself.
func (w *worker) judge(files []stateFile, e *expect) (v verdict, err error) {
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
	if w.h == nil || w.h.dead != nil {
		if w.h, err = startHelper(w.kind); err != nil {
			return v, err
		}
	}
	w.n++
	dir := filepath.Join(w.dir, fmt.Sprint(w.n))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return v, err
	}
	defer os.RemoveAll(dir)
	if w.back && w.old != nil && w.prog != nil {
		if v, done, err := w.backAndForth(files, e, dir); done || err != nil {
			return v, err
		}
	}
	v, err = w.open(files, e, dir)
	if err != nil || v.kind != wrong && v.kind != broken || !slices.ContainsFunc(e.Databases, func(d expectDB) bool { return d.Set.shaky() }) {
		return v, err
	}
	if w.prog == nil || w.plainFails(files, e, dir) {
		v.kind = alone
	}
	return v, nil
}

// backAndForth lets the old program have a state first: somebody went back to
// the last release after the cut, used the database, and came forward again.
// What the program under test kept for itself is out of date then and must do
// no harm. Where the old one brings the database back and writes to it, the
// new one has to find that. done is false when the old one can't.
func (w *worker) backAndForth(files []stateFile, e *expect, dir string) (v verdict, done bool, err error) {
	cipher, view := filepath.Join(dir, "cipher3"), filepath.Join(dir, "view3")
	if err := errors.Join(put(files, cipher), os.Mkdir(view, 0o700)); err != nil {
		return v, false, err
	}
	if w.old.ensureInit(cipher) != nil {
		return v, false, nil
	}
	if _, err := w.mount(w.old, cipher, view); err != nil {
		return v, false, nil
	}
	v = w.databases(view, e)
	if err := w.unmount(); err != nil || v.kind != right {
		return v, false, nil
	}
	said := ""
	bad := func(text string) (verdict, bool, error) {
		return verdict{kind: wrong, where: "back from the old program", text: text, said: said}, true, nil
	}
	m, err := w.mount(w.prog, cipher, view)
	if err != nil {
		return bad(err.Error())
	}
	a := w.again(view, e)
	err = w.unmount()
	if said = m.last(); err != nil {
		return bad(err.Error())
	}
	if a.kind != right {
		return bad(a.String())
	}
	if left := leftovers(cipher); left != "" {
		return bad(left + " is still in the ciphertext folder")
	}
	return v, true, nil
}

// plainFails reports whether SQLite makes nothing better of a state when the
// files lie there without encryption. A block that can't be read has no such
// form: then the answer is no.
func (w *worker) plainFails(files []stateFile, e *expect, dir string) bool {
	cipher, view, plain := filepath.Join(dir, "cipher2"), filepath.Join(dir, "view2"), filepath.Join(dir, "plain")
	reader := w.old
	if reader == nil {
		reader = w.prog
	}
	must := func(err error) {
		if err != nil {
			panic(ours{err})
		}
	}
	must(put(files, cipher))
	must(os.Mkdir(view, 0o700))
	must(os.Mkdir(plain, 0o700))
	if _, err := w.mount(reader, cipher, view); err != nil {
		return false
	}
	whole := true
	for _, d := range e.Databases {
		for _, f := range []string{d.Path, d.Path + "-journal", d.Path + "-wal"} {
			b, err := os.ReadFile(filepath.Join(view, f))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if whole = whole && err == nil; whole {
				must(os.MkdirAll(filepath.Dir(filepath.Join(plain, f)), 0o700))
				must(os.WriteFile(filepath.Join(plain, f), b, 0o600))
			}
		}
	}
	must(w.unmount())
	return whole && w.databases(plain, &expect{Databases: e.Databases}).kind != right
}

// open puts a state into dir and opens it.
func (w *worker) open(files []stateFile, e *expect, dir string) (v verdict, err error) {
	if w.h.dead != nil { // it may have ended over the same state with the old program
		if w.h, err = startHelper(w.kind); err != nil {
			return v, err
		}
	}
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
	// the next start: xbind makes a volume that isn't there, then mounts it
	if err := w.prog.ensureInit(cipher); err != nil {
		return verdict{kind: refused, where: "mount", text: err.Error()}, nil
	}
	m, err := w.mount(w.prog, cipher, view)
	if err != nil {
		return verdict{kind: refused, where: "mount", text: err.Error()}, nil
	}
	v = w.databases(view, e)
	if err := w.unmount(); err != nil && v.kind == right {
		v = verdict{kind: wrong, where: "unmount", text: err.Error()}
	}
	v.said = m.last()
	if v.kind != right {
		return v, nil
	}
	if left := leftovers(cipher); left != "" {
		return verdict{kind: wrong, where: "after the unmount", text: left + " is still in the ciphertext folder", said: v.said}, nil
	}
	if w.old == nil {
		return v, nil
	}
	if m, err = w.mount(w.old, cipher, view); err != nil {
		return verdict{kind: wrong, where: "old program", text: err.Error(), said: v.said}, nil
	}
	o := w.again(view, e)
	if err := w.unmount(); err != nil && o.kind == right {
		o = verdict{kind: wrong, text: err.Error()}
	}
	if o.kind != right {
		o.kind, o.where, o.said = wrong, "old program", v.said+"\n"+m.last()
		return o, nil
	}
	return v, nil
}

// leftovers is a file in the ciphertext folder that no volume has, if any.
func leftovers(cipher string) string {
	es, err := os.ReadDir(cipher)
	if err != nil {
		panic(ours{err})
	}
	for _, e := range es {
		n := e.Name()
		if strings.HasPrefix(n, "gocryptfs.") && n != "gocryptfs.conf" && n != "gocryptfs.diriv" && !strings.HasPrefix(n, "gocryptfs.longname.") {
			return n
		}
	}
	return ""
}

// The judge's own table, which it writes into every database it could read.
const mine = "zz_judge"

var skipMine = []string{mine}

// ask has the helper do something. When it ends in the middle of that, the
// answer is an error too.
func (w *worker) ask(rq request) reply {
	rp, err := w.h.ask(rq)
	if err != nil {
		if !errors.Is(err, errDied) {
			panic(ours{err})
		}
		return reply{Err: err.Error(), Code: codeDied}
	}
	return rp
}

const codeDied = -1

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
	if c := rp.Code & 0xff; rp.Code == codeDied || (c != sqliteCorrupt && c != sqliteNotADB) {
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
			gone := strings.Contains(rp.Err, "no such file") || strings.Contains(rp.Err, "FileNotFound")
			if why := e.Others.judge(name, &rp, gone, e.First, e.Last, w.prog == nil); why != "" {
				return verdict{kind: wrong, where: "other file " + name, text: why}
			}
		}
		if rp := w.ask(request{Do: "list", Path: view}); rp.Err != "" {
			return verdict{kind: wrong, where: "list the folder", text: rp.Err}
		}
	}
	return v
}

// worse: a tells more against a program than b.
func worse(a, b verdict) bool {
	rank := func(v verdict) int {
		return slices.Index([]string{right + "as told", right + "earlier", right + "the one under way", refused, broken, wrong}, v.kind+v.found)
	}
	return rank(a) > rank(b)
}

// rows is what the judge writes: enough to need new pages, or old free ones.
const (
	myRows   = 12
	myLength = 3000
)

// database judges one: what is in it, and whether it can be used.
func (w *worker) database(path string, d *expectDB) (v verdict, content string) {
	v, content = w.look(path, d)
	if v.kind != right {
		w.ask(request{Do: "close", Conn: "j"})
		return v, content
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
	if rp := w.ask(request{Do: "close", Conn: "j"}); rp.Err != "" {
		return w.failed("close", path, rp), content
	}
	if f := w.reopen(path, content); f.kind != right {
		return f, content
	}
	return v, content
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
