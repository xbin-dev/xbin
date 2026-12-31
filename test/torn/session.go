package main

// A session runs one workload on a new volume while everything that reaches
// the ciphertext folder is written down. What the databases must hold comes
// from a shadow of each: SQLite in memory, given the same statements.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// setting is how a database is used.
type setting struct {
	Journal   string `json:"journal"` // DELETE, TRUNCATE, PERSIST or WAL
	Sync      string `json:"sync"`    // NORMAL, FULL or EXTRA
	Page      int    `json:"page"`
	Exclusive bool   `json:"exclusive,omitempty"` // locking_mode
	Limit     int    `json:"limit,omitempty"`     // journal_size_limit; 0: none
}

func (s setting) String() string {
	x := ""
	if s.Exclusive {
		x = " exclusive"
	}
	if s.Limit > 0 {
		x += " limited"
	}
	return fmt.Sprintf("%s%s %s %d", s.Journal, x, s.Sync, s.Page)
}

// pragmas is what a connection says before anything else.
func (s setting) pragmas() []string {
	ps := []string{"busy_timeout=5000", fmt.Sprintf("page_size=%d", s.Page)}
	if s.Exclusive {
		ps = append(ps, "locking_mode=EXCLUSIVE")
	}
	if s.Limit > 0 {
		ps = append(ps, fmt.Sprintf("journal_size_limit=%d", s.Limit))
	}
	return append(ps, "journal_mode="+s.Journal, "synchronous="+s.Sync)
}

// sureness is when a transaction that was told as done can't be lost any
// more, by what SQLite promises for the setting.
type sureness int

const (
	// atOnce: everything it takes was synced before the commit returned.
	atOnce sureness = iota
	// withNames: the commit's last act, the removal of the journal (with
	// NORMAL also its truncation), isn't synced: until it is on the disk,
	// SQLite rolls the transaction back.
	withNames
	// atCheckpoint: the log is synced by the next checkpoint only.
	atCheckpoint
	// onlySeen: it may be there after a power cut, and nothing promised that
	// (database.at).
	onlySeen
)

// shaky: SQLite alone doesn't survive every power cut with this setting. The
// journal is synced once, together with the number of its records, and the
// checksum of a record looks at every 200th byte (pager_cksum): a page of
// the journal that is missing can pass for whole.
func (s setting) shaky() bool { return s.Journal != "WAL" && s.Sync == "NORMAL" }

func (s setting) sureness() sureness {
	switch {
	case s.Journal == "WAL" && s.Sync == "NORMAL":
		return atCheckpoint
	case s.Journal == "WAL", s.Sync == "EXTRA", s.Journal == "PERSIST", s.Exclusive:
		return atOnce
	case s.Journal == "TRUNCATE" && s.Sync == "FULL":
		return atOnce
	}
	return withNames
}

// bound is a content that a database had between two transactions.
type bound struct {
	Content string `json:"content"`
	What    string `json:"what"`
	begin   int    // calls made before the statement that commits it began
	end     int    // calls made before it was told as done
	sure    sureness
}

// stmt is a statement or transaction of the workload, for the report.
type stmt struct {
	what       string
	begin, end int
	db         int // -1: none
}

type database struct {
	path   string // in the volume
	set    setting
	shadow *sqlConn
	said   []string // what the shadow was told, without what was rolled back
	bounds []bound
	upTo   []int // for each bound, how much of said makes it
}

// at is the database as it was at bound n, for a session that begins there: with
// what a power cut left. This cut allowed all of may. seen: once the session has
// its volume, n must be there. Until then, or for ever, any of may.
func (d *database) at(n int, may span, seen bool) (*database, error) {
	shadow, err := openSQL(":memory:")
	if err != nil {
		return nil, err
	}
	for _, q := range d.said[:d.upTo[n]] {
		if _, err := shadow.row(q); err != nil {
			shadow.close()
			return nil, fmt.Errorf("the shadow once more: %s: %w", q, err)
		}
	}
	from := &database{path: d.path, set: d.set, shadow: shadow}
	add := func(i int, what string, sure sureness) {
		from.bounds = append(from.bounds, bound{Content: d.bounds[i].Content, What: what, begin: -1, end: -1, sure: sure})
		from.upTo = append(from.upTo, 0)
	}
	for i := may.Lo; i <= may.Hi; i++ {
		if i != n {
			add(i, "as it could have been after the first cut", onlySeen)
		}
	}
	if seen {
		add(n, foundFirst, atOnce)
	} else {
		add(n, foundFirst, onlySeen)
	}
	return from, nil
}

const foundFirst = "as it was found after the first cut"

type session struct {
	set   setting
	prog  *program // nil: no encryption, the files lie in the recorded folder itself
	kind  helperKind
	rec   *recorder
	seen  string // the recorded folder
	view  string
	procs map[int]*helper
	dbs   []*database
	stmts []stmt
	rests []int
	other *others
	mnt   *mounted
}

// failure carries an error out of a workload: what a program that uses the
// database was told.
type failure struct{ error }

func (f failure) Unwrap() error { return f.error }

func check(err error) {
	if err != nil {
		panic(failure{err})
	}
}

// proc is the helper process number n, started at its first use.
func (s *session) proc(n int) *helper {
	if s.procs[n] == nil {
		h, err := startHelper(s.kind)
		if err != nil {
			panic(ours{err})
		}
		h.serves(func() *mounted { return s.mnt })
		s.procs[n] = h
	}
	return s.procs[n]
}

// step runs f as one step called what.
func (s *session) step(what string, db int, f func()) {
	begin := s.rec.mark()
	f()
	s.stmts = append(s.stmts, stmt{what, begin, s.rec.mark(), db})
}

// mount has the program serve the volume, which it makes if there is none.
func (s *session) mount() {
	s.step("mount", -1, func() {
		check(s.prog.ensureInit(s.seen, s.rec))
		var err error
		s.mnt, err = s.prog.mount(s.seen, s.view, s.rec)
		check(err)
	})
}

func (s *session) unmount() {
	s.step("unmount", -1, func() {
		m := s.mnt
		s.mnt = nil
		check(m.unmount())
	})
}

// rest is a minute in which nothing happens: the kernel writes everything out.
func (s *session) rest() { s.rests = append(s.rests, s.rec.mark()) }

// conn is a connection to a database, in one of the processes.
type conn struct {
	s    *session
	h    *helper
	proc int
	name string
	n    int // which database
	db   *database
}

// open connects process proc to the database path and applies the setting.
func (s *session) open(proc int, path string, more ...string) *conn {
	n := -1
	for i, d := range s.dbs {
		if d.path == path {
			n = i
		}
	}
	if n < 0 {
		shadow, err := openSQL(":memory:")
		check(err)
		empty, err := shadow.dump(nil)
		check(err)
		n = len(s.dbs)
		s.dbs = append(s.dbs, &database{path: path, set: s.set, shadow: shadow, bounds: []bound{{Content: empty, What: "nothing"}}, upTo: []int{0}})
	}
	c := &conn{s: s, h: s.proc(proc), proc: proc, name: fmt.Sprintf("c%d", len(s.stmts)), n: n, db: s.dbs[n]}
	s.step("open", n, func() {
		_, err := c.h.must(request{Do: "open", Conn: c.name, Path: filepath.Join(s.view, path)})
		check(err)
		for _, p := range append(s.set.pragmas(), more...) {
			c.do("PRAGMA " + p)
		}
	})
	return c
}

// do runs one statement.
func (c *conn) do(q string) string {
	rp, err := c.h.must(request{Do: "run", Conn: c.name, SQL: q})
	check(err)
	return rp.Text
}

// run is a step that changes no content: a pragma, a checkpoint.
func (c *conn) run(what, q string) (answer string) {
	c.s.step(what, c.n, func() { answer = c.do(q) })
	return answer
}

// commit runs the statement that ends a transaction, or is one by itself.
// The shadow has done the rest of it already.
func (c *conn) commit(what, q string) {
	_, err := c.db.shadow.row(q)
	check(err)
	content, err := c.db.shadow.dump(nil)
	check(err)
	begin := c.s.rec.mark()
	c.do(q)
	c.db.said = append(c.db.said, q)
	c.db.upTo = append(c.db.upTo, len(c.db.said))
	c.db.bounds = append(c.db.bounds, bound{
		Content: content, What: fmt.Sprintf("%d: %s", len(c.db.bounds), what),
		begin: begin, end: c.s.rec.mark(), sure: c.db.set.sureness(),
	})
}

// auto is a statement that is a transaction by itself.
func (c *conn) auto(what, q string) {
	c.s.step(what, c.n, func() { c.commit(what, q) })
}

// tx is a transaction as our tiles write them.
func (c *conn) tx(what string, qs ...string) { c.transaction(what, true, qs) }

// undone is a transaction that is rolled back.
func (c *conn) undone(what string, qs ...string) { c.transaction(what, false, qs) }

func (c *conn) transaction(what string, keep bool, qs []string) {
	c.s.step(what, c.n, func() {
		both := func(q string) {
			_, err := c.db.shadow.row(q)
			check(err)
			if keep {
				c.db.said = append(c.db.said, q)
			}
			c.do(q)
		}
		both("BEGIN IMMEDIATE")
		for _, q := range qs {
			both(q)
		}
		if keep {
			c.commit(what, "COMMIT")
		} else {
			both("ROLLBACK")
		}
	})
}

// killed is a transaction in the middle of which its process is killed. The
// shadow never hears of it.
func (c *conn) killed(what string, qs ...string) {
	c.s.step(what, c.n, func() {
		c.do("BEGIN IMMEDIATE")
		for _, q := range qs {
			c.do(q)
		}
		c.h.kill()
		delete(c.s.procs, c.proc)
	})
}

// close ends the connection; the last one of a log has a checkpoint and the
// removal of the log with it.
func (c *conn) close() {
	c.s.step("close", c.n, func() {
		_, err := c.h.must(request{Do: "close", Conn: c.name})
		check(err)
	})
}

// recording is a finished session: everything needed to make states of it.
type recording struct {
	name  string
	set   setting
	base  []op // what was there before
	ops   []op
	rests []int
	stmts []stmt
	dbs   []*database
	other *others

	volume *volume           // nil: no encryption
	plain  map[string]string // a file's path in the ciphertext folder -> its path in the volume
}

// start is where a session begins that doesn't begin with a new volume: with
// what a power cut left of one.
type start struct {
	files []stateFile
	dbs   []*database // with what they were found to hold
}

// record runs the workload w in the empty folder dir, on a new volume or on
// from. With fromInit the making of the volume is part of the recording,
// otherwise it is on the disk before it begins.
func record(p *program, kind helperKind, w *workload, set setting, dir string, from *start) (r *recording, err error) {
	s := &session{set: set, prog: p, kind: kind, procs: map[int]*helper{}, other: &others{Names: map[string][]naming{}}}
	store, seen, view := filepath.Join(dir, "store"), filepath.Join(dir, "seen"), filepath.Join(dir, "view")
	for _, d := range []string{seen, view} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return nil, err
		}
	}
	if from != nil {
		s.dbs = from.dbs
		err = put(from.files, store)
	} else {
		err = os.Mkdir(store, 0o700)
	}
	if err != nil {
		return nil, err
	}
	if p != nil && !w.fromInit {
		if err := p.ensureInit(store, nil); err != nil {
			return nil, err
		}
	}
	if s.rec, err = newRecorder(store); err != nil {
		return nil, err
	}
	s.rec.guard = true
	r = &recording{name: w.name, set: set}
	if r.base, err = s.rec.adopt(); err != nil {
		return nil, err
	}
	stop, err := s.rec.serve(seen)
	if err != nil {
		return nil, fmt.Errorf("mount the recording file system: %w", err)
	}
	defer func() {
		if e := stop(); err == nil && e != nil {
			err = fmt.Errorf("unmount the recording file system: %w", e)
		}
	}()
	defer func() {
		for _, h := range s.procs {
			h.stop()
		}
		if s.mnt != nil {
			s.mnt.kill()
		}
		for _, d := range s.dbs {
			d.shadow.close()
		}
	}()
	defer func() {
		switch p := recover().(type) {
		case nil:
		case failure:
			err = fmt.Errorf("%s, %v: %w", w.name, set, p)
			if errors.Is(err, errStuck) && s.mnt != nil {
				err = fmt.Errorf("%w\n%s", err, indent(s.mnt.last()))
			}
		case ours:
			err = p.error
		default:
			panic(p)
		}
	}()
	if p == nil {
		s.view, s.rec.mapped = seen, true
	} else {
		s.seen, s.view = seen, view
		s.mount()
		for _, d := range s.dbs { // nobody has seen anything before
			d.bounds[len(d.bounds)-1].end = s.rec.mark()
		}
	}
	w.run(s)
	for _, h := range s.procs {
		h.stop()
	}
	if s.mnt != nil {
		s.unmount()
	}
	if s.rec.err != nil {
		return nil, s.rec.err
	}
	r.ops, r.rests, r.stmts, r.dbs, r.other = s.rec.ops, s.rests, s.stmts, s.dbs, s.other
	last, err := r.complete(store)
	if err != nil {
		return nil, fmt.Errorf("%s, %v: %w", w.name, set, err)
	}
	var paths []string
	for _, d := range r.dbs {
		paths = append(paths, d.path, d.path+"-journal", d.path+"-wal", d.path+"-shm")
	}
	paths = append(paths, r.other.paths()...)
	if p == nil {
		r.plain = map[string]string{}
		for _, f := range paths {
			r.plain[f] = f
		}
		return r, nil
	}
	if r.plain, err = p.namesOf(store, paths, dir); err != nil {
		return nil, err
	}
	conf, err := os.ReadFile(filepath.Join(store, "gocryptfs.conf"))
	if err != nil {
		return nil, err
	}
	if r.volume, err = openVolume(conf); err != nil {
		return nil, err
	}
	if b := (&cutter{r: r, roles: r.rolesOf()}).broken(last); from == nil && b[0] != "nothing" {
		return nil, fmt.Errorf("%s, %v: this judge can't read %q in a volume that was unmounted cleanly", w.name, set, b)
	}
	return r, nil
}

// complete holds the recording against the folder it was made over: all calls
// together must make what is there. It answers that.
func (r *recording) complete(store string) (files []stateFile, err error) {
	d := newDisk(r.base, r.ops)
	for range r.ops {
		d.step()
	}
	files, _, _ = d.build(d.at, newest{}, 0, nobody)
	want := map[string]*stateFile{}
	for i := range files {
		want[files[i].path] = &files[i]
	}
	err = filepath.WalkDir(store, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == store {
			return err
		}
		rel, _ := filepath.Rel(store, p)
		f := want[rel]
		if f == nil {
			return fmt.Errorf("the recording doesn't know %s", rel)
		}
		delete(want, rel)
		if e.Type().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if string(b) != string(f.bytes(nil)) {
				return fmt.Errorf("the recording makes something else of %s", rel)
			}
		}
		return nil
	})
	if err == nil && len(want) > 0 {
		err = errors.New("the recording has files that aren't there")
	}
	return files, err
}

// namesOf finds out what files of the volume are called in the ciphertext:
// it makes each of them in a copy of the volume that has no files, and looks
// what appeared.
func (p *program) namesOf(store string, paths []string, dir string) (map[string]string, error) {
	cipher, view := filepath.Join(dir, "names"), filepath.Join(dir, "names-view")
	if err := os.Mkdir(view, 0o700); err != nil {
		return nil, err
	}
	err := filepath.WalkDir(store, func(f string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(store, f)
		switch {
		case e.IsDir():
			return os.Mkdir(filepath.Join(cipher, rel), 0o700)
		case e.Name() == "gocryptfs.conf", e.Name() == "gocryptfs.diriv":
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(cipher, rel), b, 0o400)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m, err := p.mount(cipher, view, nil)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	seen := map[string]bool{}
	look := func() (fresh []string, err error) {
		err = filepath.WalkDir(cipher, func(f string, e fs.DirEntry, err error) error {
			if err == nil && !seen[f] {
				seen[f] = true
				rel, _ := filepath.Rel(cipher, f)
				n := e.Name()
				if !strings.HasPrefix(n, "gocryptfs.") || strings.HasPrefix(n, "gocryptfs.longname.") && !strings.HasSuffix(n, ".name") {
					fresh = append(fresh, rel)
				}
			}
			return err
		})
		return fresh, err
	}
	if _, err = look(); err == nil {
		for _, f := range paths {
			var fresh []string
			if err = unix.Mknod(filepath.Join(view, f), unix.S_IFREG|0o600, 0); err != nil {
				err = &os.PathError{Op: "make", Path: f, Err: err}
				break
			}
			if fresh, err = look(); err != nil {
				break
			}
			if len(fresh) != 1 {
				err = fmt.Errorf("%s made %d files in the ciphertext", f, len(fresh))
				break
			}
			names[fresh[0]] = f
		}
	}
	return names, errors.Join(err, m.unmount())
}

func nobody(int) int { return -1 }
