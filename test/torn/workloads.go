package main

// What the databases are put through. Each workload is short, because every
// moment of it becomes a few states, and each transaction touches pages that
// belong together (a table and its index), because a mixture must show.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// workload is something programs do with databases.
type workload struct {
	name     string
	fromInit bool // the volume's own making is recorded too
	spills   bool // it has transactions that don't fit into SQLite's memory
	run      func(s *session)
	sets     func() []setting // the settings of a full run
	quick    []setting        // those of a short one
	known    string           // why a database with small pages may end up broken here
	today    string           // why a program that isn't safe yet may lose one here
}

var (
	deleteFull   = setting{Journal: "DELETE", Sync: "FULL", Page: 4096}
	truncateFull = setting{Journal: "TRUNCATE", Sync: "FULL", Page: 4096}
	persistFull  = setting{Journal: "PERSIST", Sync: "FULL", Page: 4096}
	walFull      = setting{Journal: "WAL", Sync: "FULL", Page: 4096}
	walNormal    = setting{Journal: "WAL", Sync: "NORMAL", Page: 4096}
)

func (s setting) normal() setting { s.Sync = "NORMAL"; return s }

func (s setting) with(page int) setting { s.Page = page; return s }

// limited is with a journal_size_limit that ends in the middle of a block.
func (s setting) limited() setting { s.Limit = 10000; return s }

// pageSizes are SQLite's default until 2016, of which four share a block of the
// volume, its default since, the next one, and the largest.
var pageSizes = []int{1024, 4096, 8192, 65536}

// everySetting is all journal modes with all that promise something.
func everySetting() (all []setting) {
	for _, p := range pageSizes {
		for _, j := range []string{"DELETE", "TRUNCATE", "PERSIST", "WAL"} {
			for _, y := range []string{"FULL", "NORMAL"} {
				all = append(all, setting{Journal: j, Sync: y, Page: p})
			}
		}
		all = append(all,
			setting{Journal: "DELETE", Sync: "EXTRA", Page: p},
			setting{Journal: "DELETE", Sync: "FULL", Page: p, Exclusive: true},
			setting{Journal: "WAL", Sync: "FULL", Page: p, Exclusive: true},
			setting{Journal: "WAL", Sync: "NORMAL", Page: p, Exclusive: true})
	}
	return all
}

// some is these settings with all page sizes.
func some(sets ...setting) func() []setting {
	return func() (all []setting) {
		for _, s := range sets {
			for _, p := range pageSizes {
				all = append(all, s.with(p))
			}
		}
		return all
	}
}

func only(sets ...setting) func() []setting { return func() []setting { return sets } }

var workloads = []*workload{
	{name: "small", run: small, sets: everySetting, quick: []setting{
		deleteFull, truncateFull, persistFull,
		walFull, walNormal, deleteFull.with(1024), walFull.with(1024), walFull.with(65536),
	}},
	{name: "large", run: large, spills: true, sets: everySetting, quick: []setting{deleteFull, walFull}},
	{name: "first large", run: firstLarge, spills: true, sets: some(deleteFull, truncateFull, persistFull, walFull, deleteFull.normal(), truncateFull.normal(), persistFull.normal(), walNormal), quick: []setting{deleteFull}},
	{name: "free pages", run: freePages, spills: true, sets: some(deleteFull, persistFull, walFull, deleteFull.normal(), walNormal), quick: []setting{deleteFull}},
	{name: "killed backend", run: killedBackend, spills: true, sets: some(deleteFull, persistFull, walFull, deleteFull.normal(), walNormal), quick: []setting{walFull}},
	{name: "size limit", run: sizeLimit, sets: some(persistFull.limited(), walFull.limited(), walNormal.limited()), quick: []setting{persistFull.limited(), walFull.limited()},
		today: "a log that SQLite cuts to its limit loses its last block for a moment, and a commit that was told as done with it"},
	{name: "checkpoints", run: checkpoints, sets: some(walFull, walNormal), quick: []setting{walNormal}},
	{name: "used log", run: usedLog, sets: some(walFull, walNormal)},
	{name: "shrinking", run: shrinking, sets: some(deleteFull, truncateFull, deleteFull.normal(), truncateFull.normal(), walFull, walNormal), quick: []setting{deleteFull},
		known: "a file that is cut in the middle of a block loses the beginning of that block for a moment"},
	{name: "two processes", run: twoProcesses, sets: some(deleteFull, persistFull, walFull, walNormal)},
	{name: "two databases", run: twoDatabases, sets: some(deleteFull, walFull, walNormal)},
	{name: "other files", run: otherFiles, sets: only(deleteFull, walFull), quick: []setting{walFull}},
	{name: "agent", run: agent, sets: only(deleteFull, walFull), quick: []setting{deleteFull}},
	{name: "new folder", run: newFolder, sets: only(deleteFull, walFull), quick: []setting{deleteFull}},
	{name: "folder of an earlier mount", run: earlierFolder, sets: only(deleteFull, walFull), quick: []setting{deleteFull}},
	{name: "long name", run: longName, sets: only(deleteFull, walFull), quick: []setting{deleteFull}},
	{name: "new volume", fromInit: true, run: newVolume, sets: only(deleteFull, walFull), quick: []setting{walFull}},
}

// reopen is what the next start does with a database after a cut: whoever
// opens it first has it put right, and goes on. A second cut may come at any
// moment of that. The next start is ten minutes after the first cut, as a server
// takes some until it has its power back and is up. A program that goes by the
// times of files has to know then that what it put right itself, before the
// second cut, isn't the work of another.
//
// reopenAtOnce is right after it, as when only the program was killed.
var (
	reopen       = &workload{name: "cut again", run: useAgain}
	reopenAtOnce = &workload{name: "cut again at once", run: useAgain}
)

// The same with the old program: after the cut somebody went back to the last
// release, and then the power went once more. What the program under
// test had kept for itself is out of date and in the way. The old one's own
// writes were never protected, so a refusal is no fault here.
//
// What was safe from a power cut before the first one has to be there after the
// second. A transaction that was not, but happened to be all on the disk, may be
// gone again: the old program shows it, but the first thing it writes goes into
// the block that the transaction ends in. If that can't be read then, nobody can
// say whether it was the first cut that broke it, and the transaction never
// came to its end, or the second.
//
// goBack is ten minutes after the first cut, as long as it takes at least to
// install another release. goBackAtOnce is right after it, for a program that
// goes by the times of files can't tell then who wrote last. What comes of
// that is reported and nothing more.
var (
	goBack       = &workload{name: "cut again, old program", run: useAsFound}
	goBackAtOnce = &workload{name: "cut again, old program at once", run: useAsFound}
)

// useAsFound is useAgain for the old program, which may have lost something
// right away without a word: what follows says nothing about the judged one.
func useAsFound(s *session) { useEach(s, true) }

func useAgain(s *session) { useEach(s, false) }

func useEach(s *session, asFound bool) {
	for _, d := range s.dbs {
		if dir := filepath.Dir(d.path); dir != "." { // it may be there or not
			s.fileStep("make a folder", request{Do: "mkdir", Path: dir})
		}
		c := s.open(0, d.path)
		c.run("first read", "SELECT count(*) FROM sqlite_schema")
		if asFound {
			rp, err := c.h.must(request{Do: "dump", Conn: c.name})
			check(err)
			if was := d.bounds[len(d.bounds)-1].Content; rp.Text != was {
				check(fmt.Errorf("the old program finds %s, not %s", rp.Text, was))
			}
		}
		c.tx("small commit", "CREATE TABLE after_the_cut(id INTEGER PRIMARY KEY, v TEXT)", "INSERT INTO after_the_cut(v) VALUES('one')")
		c.tx("small commit", "INSERT INTO after_the_cut(v) VALUES('two')")
		c.close()
	}
}

// schema makes the tables most workloads use: a keyed table with an index,
// and one that only grows.
var schema = []string{
	"CREATE TABLE a(id INTEGER PRIMARY KEY, k INT, v TEXT)",
	"CREATE INDEX ak ON a(k)",
	"CREATE TABLE b(id INTEGER PRIMARY KEY, v TEXT)",
}

// fill adds n rows of about size bytes to a.
func fill(from, n, size int) string {
	return fmt.Sprintf("WITH RECURSIVE n(i) AS (SELECT %d UNION ALL SELECT i+1 FROM n WHERE i<%d) "+
		"INSERT INTO a SELECT i, i*37%%1000, char(65+i%%26)||hex(zeroblob(%d+i%%20)) FROM n", from, from+n-1, size/2)
}

// change rewrites every m-th row, in the table and in the index.
func change(t, m int) string {
	return fmt.Sprintf("UPDATE a SET v=char(%d)||substr(v,2), k=(k+%d)%%1000 WHERE id%%%d=%d", 97+t%26, t+1, m, t%m)
}

func add(v string) string { return "INSERT INTO b(v) VALUES('" + v + "')" }

// small is a new database with ordinary transactions, until its last
// connection closes.
func small(s *session) {
	s.rest()
	c := s.open(0, "t.db")
	c.tx("make tables", schema...)
	c.tx("first rows", fill(1, 40, 100))
	c.tx("small commit", change(1, 9))
	c.auto("small commit", add("one"))
	c.tx("small commit", change(2, 7), add("two"))
	c.tx("small commit", "DELETE FROM a WHERE id%5=0", add("three"))
	c.close()
}

// rowsFor is how many rows of what size fill about so many pages.
func rowsFor(set setting, pages int) (rows, size int) {
	size = max(100, set.Page/12)
	return pages * set.Page / (size + 20), size
}

// large has transactions that don't fit into SQLite's memory: pages of the
// database (or of the log) are written before the commit, and the journal has
// several parts. One of them is rolled back.
func large(s *session) {
	pages, cache := 40, 8
	if s.set.Page > 8192 {
		pages, cache = 12, 5
	}
	rows, size := rowsFor(s.set, pages)
	c := s.open(0, "t.db", fmt.Sprintf("cache_size=%d", cache))
	c.tx("make tables", append(slices.Clone(schema), fill(1, rows, size))...)
	c.tx("small commit", add("zero"))
	s.rest()
	c.tx("large commit", change(1, 1), change(3, 2), add("one")) // some pages are written twice
	c.tx("small commit", change(2, 50))
	c.undone("rollback of a large one", change(4, 1), "DELETE FROM a WHERE id%3=0")
	c.tx("small commit", change(5, 50), add("two"))
	c.close()
}

// firstLarge begins with a transaction that doesn't fit into SQLite's memory,
// as an import into a new database: there is nothing to put into the journal,
// and pages of the database are written long before the commit.
func firstLarge(s *session) {
	s.rest()
	rows, size := rowsFor(s.set, 24)
	c := s.open(0, "t.db", "cache_size=5")
	c.tx("large first commit", append(slices.Clone(schema), fill(1, rows, size), add("one"))...)
	c.tx("small commit", change(1, 50))
	c.close()
}

// freePages removes most rows and then fills the pages that are free with a
// transaction that doesn't fit into SQLite's memory. The journal has nothing of
// such a page, for nothing was in it.
func freePages(s *session) {
	rows, size := rowsFor(s.set, 24)
	c := s.open(0, "t.db", "cache_size=5")
	c.tx("make tables", append(slices.Clone(schema), fill(1, rows, size))...)
	c.tx("most rows go", fmt.Sprintf("DELETE FROM a WHERE id>%d", rows/4))
	s.rest()
	c.tx("small commit", change(1, 9))
	c.undone("rollback of a large one", fill(rows+1, rows/2, size))
	c.tx("large commit", fill(2*rows+1, rows/2, size))
	c.tx("small commit", change(2, 9), add("end"))
	c.close()
}

// killedBackend: a process is killed while it writes a large transaction. What
// it leaves, a journal or a log with a part of that in it, the next one puts
// right and goes on with.
func killedBackend(s *session) {
	rows, size := rowsFor(s.set, 20)
	c := s.open(0, "t.db", "cache_size=5")
	c.tx("make tables", append(slices.Clone(schema), fill(1, rows, size))...)
	s.rest()
	for i := range 2 {
		c.tx("small commit", change(3*i, 50), add("before"))
		c.killed("a kill in a large one", change(3*i+1, 1))
		c = s.open(0, "t.db")
		c.tx("small commit after the kill", change(3*i+2, 50), add("after"))
		c.tx("small commit after the kill", add("again"))
	}
	c.close()
}

// usedLog goes through the same log over and over: what is left in it from
// before lies behind each commit, and most often begins in the same block.
func usedLog(s *session) {
	c := s.open(0, "t.db", "wal_autocheckpoint=0")
	c.tx("make tables", append(slices.Clone(schema), fill(1, 60, 100))...)
	s.rest()
	for i := range 4 {
		for k := range 4 - i {
			c.tx("small commit", change(4*i+k, 9), add(strings.Repeat("x", 700*i)))
		}
		c.run("checkpoint", "PRAGMA wal_checkpoint(RESTART)")
	}
	c.tx("small commit", add("last"))
	c.close()
}

// sizeLimit has SQLite cut its files to the length that the setting allows: a
// journal that stays after each commit, a log after the first commit into it
// when it is used again.
func sizeLimit(s *session) {
	rows, size := rowsFor(s.set, 12)
	c := s.open(0, "t.db")
	c.tx("make tables", append(slices.Clone(schema), fill(1, rows, size))...)
	s.rest()
	for i := range 2 {
		c.tx("commit over the limit", change(i, 1), add("x"))
		if s.set.Journal == "WAL" {
			c.run("checkpoint", "PRAGMA wal_checkpoint(RESTART)")
		}
		c.tx("small commit", change(i+3, 40))
		c.tx("small commit", add("y"))
	}
	c.close()
}

// checkpoints brings the log back into the database in all ways there are,
// while others read, and uses it again from the start.
func checkpoints(s *session) {
	c := s.open(0, "t.db", "wal_autocheckpoint=12")
	r := s.open(1, "t.db", "wal_autocheckpoint=0")
	c.tx("make tables", append(slices.Clone(schema), fill(1, 60, 100))...)
	s.rest()
	for i := range 6 { // the automatic one comes in between
		c.tx("small commit", change(i, 9), add("x"))
	}
	r.run("reader begins", "BEGIN")
	r.run("reader begins", "SELECT count(*) FROM a")
	c.tx("small commit beside a reader", change(7, 9))
	c.run("checkpoint", "PRAGMA wal_checkpoint(PASSIVE)")
	c.tx("small commit beside a reader", change(8, 9), add("y"))
	r.run("reader ends", "COMMIT")
	c.run("checkpoint", "PRAGMA wal_checkpoint(RESTART)")
	c.tx("small commit into the used log", change(9, 9))
	c.tx("small commit into the used log", change(10, 9), add("z"))
	c.run("checkpoint", "PRAGMA wal_checkpoint(TRUNCATE)")
	c.tx("small commit into the empty log", change(11, 9))
	r.tx("small commit into the empty log", add("from the other"))
	r.close()
	c.close()
}

// shrinking gives pages back: a file that gets shorter at a commit, and
// VACUUM, which writes all of it anew.
func shrinking(s *session) {
	rows, size := rowsFor(s.set, 14)
	c := s.open(0, "t.db", "auto_vacuum=FULL")
	c.tx("make tables", append(slices.Clone(schema), fill(1, rows, size))...)
	s.rest()
	c.tx("shrinking commit", fmt.Sprintf("DELETE FROM a WHERE id>%d", rows/2))
	c.tx("small commit", change(1, 5), add("one"))
	c.run("auto_vacuum off", "PRAGMA auto_vacuum=NONE")
	c.tx("small commit", fmt.Sprintf("DELETE FROM a WHERE id%%4=1 AND id<%d", rows/2))
	c.auto("VACUUM", "VACUUM")
	c.tx("small commit", change(2, 5), add("two"))
	c.close()
}

// twoProcesses take turns, as two versions of a backend do during a change.
func twoProcesses(s *session) {
	a := s.open(0, "t.db")
	a.tx("make tables", append(slices.Clone(schema), fill(1, 40, 100))...)
	s.rest()
	b := s.open(1, "t.db")
	for i := range 3 {
		a.tx("small commit", change(2*i, 9), add("a"))
		b.tx("small commit of the other", change(2*i+1, 9), add("b"))
	}
	a.close()
	b.tx("small commit", change(7, 9))
	b.close()
}

// twoDatabases in one volume, their commits in turn.
func twoDatabases(s *session) {
	a, b := s.open(0, "t.db"), s.open(0, "second.db")
	a.tx("make tables", append(slices.Clone(schema), fill(1, 40, 100))...)
	b.tx("make tables", append(slices.Clone(schema), fill(1, 30, 120))...)
	s.rest()
	for i := range 3 {
		a.tx("small commit", change(i, 9), add("a"))
		b.tx("small commit", change(i, 7), add("b"))
	}
	a.close()
	b.tx("small commit", change(4, 7))
	b.close()
}

// otherFiles: a tile keeps more than a database in its folder. Two of the
// names look like a journal and a log, and are neither.
func otherFiles(s *session) {
	text := func(c string, n int) []byte { return []byte(strings.Repeat(c, n)) }
	s.put("notes", 0, text("n", 9000), true)
	s.put("notes-journal", 0, text("j", 9000), true)
	s.put("notes-wal", 0, text("w", 9000), true)
	s.put("lone-wal", 0, text("l", 5000), true)
	c := s.open(0, "t.db")
	c.tx("make tables", append(slices.Clone(schema), fill(1, 40, 100))...)
	s.put("report.txt", 0, text("1", 6000), true)
	s.rest()
	c.tx("small commit", change(1, 9), add("one"))
	s.put("notes-journal", 100, text("J", 200), false)
	s.put("notes-wal", 8500, text("W", 3000), false)
	c.tx("small commit", change(2, 9), add("two"))
	s.put("report.new", 0, text("2", 7000), true)
	s.rename("report.new", "report.txt")
	s.put("notes-journal", 4200, text("K", 100), true)
	c.tx("small commit", change(3, 9), add("three"))
	s.shorten("notes-wal", 4000)
	s.put("lone-wal", 0, text("L", 10), false)
	s.put("notes", 5000, text("N", 10), false)
	c.tx("small commit", change(4, 9), add("four"))
	c.close()
}

// agent is what the agent tile does (builtin-templates/agent/_backend): the
// default journal, a busy timeout, immediate transactions, its main tables
// and the full text index over the messages.
func agent(s *session) {
	c := s.open(0, "agent.db")
	c.tx("make tables",
		"CREATE TABLE runs(id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'idle', wake_at INTEGER NOT NULL DEFAULT 0, summary TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, updated INTEGER NOT NULL)",
		"CREATE TABLE messages(id INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL, seq INTEGER NOT NULL, role TEXT NOT NULL, content TEXT NOT NULL DEFAULT '', tokens INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL)",
		"CREATE INDEX idx_messages_run ON messages(run_id, seq)",
		"CREATE VIRTUAL TABLE messages_fts USING fts5(content, run_id UNINDEXED, msg_id UNINDEXED, tokenize='porter')",
		"CREATE TABLE steps(id INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL, seq INTEGER NOT NULL, kind TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL)",
		"CREATE INDEX idx_steps_run ON steps(run_id, seq)",
		"CREATE TABLE memory(run_id INTEGER NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL DEFAULT '', PRIMARY KEY(run_id, key))",
		"CREATE TABLE inbox(id INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL, kind TEXT NOT NULL, body TEXT NOT NULL DEFAULT '{}', client_id TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, delivered_at INTEGER NOT NULL DEFAULT 0)",
		"CREATE INDEX idx_inbox_run ON inbox(run_id, delivered_at, id)",
		"CREATE UNIQUE INDEX idx_inbox_client ON inbox(run_id, client_id) WHERE client_id<>''",
	)
	s.rest()
	now := 1800000000
	say := func(id, run, seq int, role, text string) []string {
		return []string{
			fmt.Sprintf("INSERT INTO messages(run_id, seq, role, content, tokens, created) VALUES(%d, %d, '%s', '%s', %d, %d)", run, seq, role, text, len(text)/4, now+seq),
			fmt.Sprintf("INSERT INTO messages_fts(content, run_id, msg_id) VALUES('%s', %d, %d)", text, run, id),
		}
	}
	id := 0
	for run := 1; run <= 2; run++ {
		c.tx("a run begins", fmt.Sprintf("INSERT INTO runs(title, status, created, updated) VALUES('run %d', 'running', %d, %d)", run, now, now),
			fmt.Sprintf("INSERT INTO inbox(run_id, kind, body, client_id, created) VALUES(%d, 'message', '{\"text\":\"go\"}', 'c%d', %d)", run, run, now))
		for turn := range 2 {
			id++
			c.tx("a message arrives", append(say(id, run, 2*turn, "user", strings.Repeat("please look at the pages of the report ", 6)),
				fmt.Sprintf("UPDATE inbox SET delivered_at=%d WHERE run_id=%d AND delivered_at=0", now+turn, run))...)
			id++
			c.tx("an answer is kept", append(say(id, run, 2*turn+1, "assistant", strings.Repeat("the pages were read and compared, nothing is missing in them ", 25)),
				fmt.Sprintf("INSERT INTO steps(run_id, seq, kind, detail, created) VALUES(%d, %d, 'llm_call', '%s', %d)", run, turn, strings.Repeat("{\"tokens\":100},", 30), now+turn),
				fmt.Sprintf("INSERT INTO memory VALUES(%d, 'plan', 'turn %d') ON CONFLICT(run_id, key) DO UPDATE SET value=excluded.value", run, turn),
				fmt.Sprintf("UPDATE runs SET status='%s', updated=%d WHERE id=%d", []string{"running", "idle"}[turn%2], now+turn, run))...)
		}
	}
	c.close()
}

// newFolder is a database in a folder in a folder that were made just before:
// what the volume keeps for them must be as safe as the database.
func newFolder(s *session) {
	s.rest()
	s.fileStep("make a folder", request{Do: "mkdir", Path: "new"})
	s.fileStep("rename the folder", request{Do: "rename", Path: "new", To: "data"})
	s.fileStep("make a folder", request{Do: "mkdir", Path: "data/deep"})
	newDatabase(s, "data/deep/t.db")
}

// earlierFolder is a database in folders that were made just before the volume
// was unmounted and mounted again, as xbind does when nobody uses it. They
// aren't on the disk yet, and the program that serves the volume now can't know
// that.
func earlierFolder(s *session) {
	s.rest()
	s.fileStep("make a folder", request{Do: "mkdir", Path: "data"})
	s.fileStep("make a folder", request{Do: "mkdir", Path: "data/deep"})
	if s.prog != nil {
		s.unmount()
		s.mount()
	}
	newDatabase(s, "data/deep/t.db")
}

// longName is a database whose files have names so long that the volume keeps
// each in a file of its own (more than 175 bytes).
func longName(s *session) {
	s.rest()
	newDatabase(s, strings.Repeat("a long name ", 15)+".db")
}

// newVolume is a tile's first minute: the volume is made, then the database.
func newVolume(s *session) { newDatabase(s, "t.db") }

func newDatabase(s *session, path string) {
	c := s.open(0, path)
	c.tx("make tables", schema...)
	c.tx("first rows", fill(1, 40, 100))
	c.tx("small commit", change(1, 9))
	c.close()
}
