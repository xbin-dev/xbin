package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// madeDB is a database as a file of a state, and what is in it.
func madeDB(t *testing.T, qs ...string) (stateFile, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.db")
	c, err := openSQL(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range qs {
		if _, err := c.row(q); err != nil {
			t.Fatal(err)
		}
	}
	content, err := c.dump(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return fileOf("t.db", b), content
}

func fileOf(name string, b []byte) stateFile {
	f := stateFile{path: name, num: len(name), mode: 0o600, size: int64(len(b))}
	for off := 0; off < len(b); off += pageSize {
		f.pages = append(f.pages, newPage(b[off:min(off+pageSize, len(b))]))
	}
	return f
}

// TestVerdicts: databases by hand, without encryption: each is called what it
// is.
func TestVerdicts(t *testing.T) {
	one := append(append([]string{}, schema...), fill(1, 60, 100))
	first, a := madeDB(t, one...)
	second, b := madeDB(t, append(one, change(1, 7))...)
	other, _ := madeDB(t, append(one, change(2, 7))...)
	half := first
	half.pages = append([]*page{}, first.pages...)
	half.pages[len(half.pages)-1] = second.pages[len(half.pages)-1] // the index, but not its table
	short := first
	short.size, short.pages = pageSize, first.pages[:1]
	none, empty := stateFile{}, ""
	if c, err := openSQL(":memory:"); err == nil {
		empty, _ = c.dump(nil)
		c.close()
	}
	d := expectDB{Path: "t.db", Set: deleteFull, Contents: []bound{{Content: empty, What: "nothing"}, {Content: a, What: "first"}, {Content: b, What: "second"}}, Told: 1}
	w := &worker{dir: t.TempDir(), kind: "go"}
	defer func() { w.h.stop() }()
	for _, c := range []struct {
		name  string
		file  stateFile
		allow span
		want  string
	}{
		{"as told", first, span{1, 2}, "right (as told)"},
		{"the next one", second, span{1, 2}, "right (the one under way)"},
		{"an earlier one that is allowed", none, span{0, 1}, "right (earlier)"},
		{"a commit is gone", first, span{2, 2}, "wrong: content"},
		{"it is all gone", none, span{1, 2}, "wrong: content"},
		{"one that never ended", second, span{1, 1}, "wrong: content"},
		{"something else", other, span{1, 2}, "wrong: content"},
		{"half a transaction", half, span{1, 2}, "wrong: integrity_check"},
		{"the end is missing", short, span{1, 2}, "broken: read"},
	} {
		d.Allow = c.allow
		var files []stateFile
		if c.file.path != "" {
			files = append(files, c.file)
		}
		v, err := w.judge(files, &expect{Databases: []expectDB{d}}, nil)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		} else if !strings.HasPrefix(v.String(), c.want) {
			t.Errorf("%s: %v, want %s", c.name, v, c.want)
		}
	}
}

// TestMistakesAreNoVerdicts: when this test itself goes wrong, it says so. A
// state that nobody looked at must not count as right.
func TestMistakesAreNoVerdicts(t *testing.T) {
	first, _ := madeDB(t, schema...)
	w := &worker{dir: t.TempDir(), kind: "go"}
	defer func() { w.h.stop() }()
	d := expectDB{Path: "t.db", Set: deleteFull, Allow: span{0, 7}} // there are no contents 0 to 7
	func() {
		defer func() {
			if recover() == nil {
				t.Error("a mistake was swallowed")
			}
		}()
		v, err := w.judge([]stateFile{first}, &expect{Databases: []expectDB{d}}, nil)
		t.Errorf("verdict %v, error %v", v, err)
	}()
	w2 := &worker{dir: filepath.Join(t.TempDir(), "isn't there"), kind: "go", h: w.h}
	if v, err := w2.judge([]stateFile{first}, &expect{}, nil); err == nil {
		t.Errorf("no folder to work in, and yet a verdict: %v", v)
	}
}

// TestChange: the two transactions of the judge write to each page of each
// table, and in the end everything is as it was.
func TestChange(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	c, err := openSQL(p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	row := func(q string) string {
		t.Helper()
		s, err := c.row(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return s
	}
	for _, q := range append(append([]string{}, schema...), fill(1, 400, 100), add("one"), add(""),
		"CREATE TABLE u(k TEXT, w TEXT)", "CREATE UNIQUE INDEX uk ON u(k) WHERE k<>''", "INSERT INTO u VALUES('',NULL),('','q'),('r','s')",
		"CREATE VIRTUAL TABLE f USING fts5(x)", "INSERT INTO f VALUES('some words')") {
		row(q)
	}
	before, err := c.dump(nil)
	if err != nil {
		t.Fatal(err)
	}
	pages := row("PRAGMA page_count")
	row("PRAGMA journal_mode=WAL")
	row("PRAGMA wal_checkpoint(TRUNCATE)")
	if err := c.change(true); err != nil {
		t.Fatal(err)
	}
	if row("SELECT count(*) FROM a WHERE v NOT LIKE '%x'") != "0" || row("SELECT count(*) FROM u WHERE k=''") != "2" {
		t.Error("the first transaction left rows as they were, or touched empty ones")
	}
	fi, err := os.Stat(p + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if n := (fi.Size() - 32) / (4096 + 24); n < 10 {
		t.Errorf("only %d pages of %s were written", n, pages)
	}
	if err := c.change(false); err != nil {
		t.Fatal(err)
	}
	if after, err := c.dump(nil); err != nil || after != before {
		t.Errorf("in the end it holds %s (%v), not %s", after, err, before)
	}
}
