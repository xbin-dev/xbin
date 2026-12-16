package main

import (
	"strings"
	"testing"
)

// An edit's old text: exact first, unchanged; then CRLF read as LF, plain
// quotes and dashes, trailing whitespace ignored — in that order, each a
// range of the file as it is, the file's line endings and the new text's
// indentation kept; a loose match unique unless replace_all.
func TestEditMatching(t *testing.T) {
	for _, c := range []struct {
		name          string
		content       string
		old, new      string
		all           bool
		want, how     string
		wantN, wantAt int
	}{
		{name: "exact", content: "a\nfoo  \nb\n", old: "foo  ", new: "bar", want: "a\nbar\nb\n", wantN: 1, wantAt: 2},
		{name: "exact wins over loose", content: "x — y\nx - y\n", old: "x - y", new: "z", want: "x — y\nz\n", wantN: 1, wantAt: 8},
		{name: "exact CRLF as given", content: "a\r\nb\r\n", old: "a\r\nb", new: "c", want: "c\r\n", wantN: 1},
		{name: "CRLF read as LF", content: "one\r\ntwo\r\nthree\r\n", old: "one\ntwo\n", new: "1\n2\n2.5\n",
			want: "1\r\n2\r\n2.5\r\nthree\r\n", how: "CRLF line endings", wantN: 1},
		{name: "CRLF, a lone \\r kept", content: "a\rb\r\nc\r\n", old: "b\nc", new: "B\nC", want: "a\rB\r\nC\r\n", how: "CRLF", wantN: 1, wantAt: 2},
		{name: "curly quotes", content: "say “hi” and ‘bye’\n", old: `say "hi" and 'bye'`, new: `say "yo"`,
			want: "say \"yo\"\n", how: "typographic quotes", wantN: 1},
		{name: "ASCII in the file, curly in old", content: `it's "fine"` + "\n", old: "it’s “fine”", new: "ok",
			want: "ok\n", how: "typographic quotes", wantN: 1},
		{name: "dashes and no-break spaces", content: "a — b c – d\n", old: "a - b c - d", new: "e", want: "e\n", how: "dashes", wantN: 1},
		{name: "trailing whitespace", content: "func f() {  \n\treturn 1\t\n}\n", old: "func f() {\n\treturn 1\n}", new: "func f() {\n\treturn 2\n}",
			want: "func f() {\n\treturn 2\n}\n", how: "trailing whitespace", wantN: 1},
		{name: "trailing whitespace, CRLF", content: "x = 1   \r\ny = 2\r\n", old: "x = 1\ny = 2\n", new: "x = 3\ny = 4\n",
			want: "x = 3\r\ny = 4\r\n", how: "trailing whitespace", wantN: 1},
		{name: "indentation is the model's", content: "    if a {   \n        b()\n    }\n", old: "    if a {\n        b()", new: "    if a {\n        c()",
			want: "    if a {\n        c()\n    }\n", how: "trailing whitespace", wantN: 1},
		{name: "loose, all", content: "“q” “q”\n", old: `"q"`, new: `'r'`, all: true, want: "'r' 'r'\n", how: "typographic", wantN: 2},
	} {
		r, err := applyEdit(c.content, c.old, c.new, c.all, "f.txt", "read")
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if r.Updated != c.want || r.N != c.wantN || !strings.Contains(r.How, c.how) || (c.how == "") != (r.How == "") {
			t.Errorf("%s: %q (%d, %q), want %q (%d, %q)", c.name, r.Updated, r.N, r.How, c.want, c.wantN, c.how)
		}
		if c.wantAt > 0 && r.At != c.wantAt {
			t.Errorf("%s: at %d, want %d", c.name, r.At, c.wantAt)
		}
		if !strings.HasPrefix(r.Updated[r.At:], r.Inserted) {
			t.Errorf("%s: the inserted text isn't at %d: %q", c.name, r.At, r.Updated[r.At:])
		}
	}
	for _, c := range []struct {
		name, content, old, new string
		want                    []string
	}{
		{"exact twice", "x\nx\n", "x", "y", []string{"old_string appears 2 times in f.txt — add surrounding lines"}},
		{"loose twice", "“q” “q”\n", `"q"`, "r", []string{"old_string appears 2 times in f.txt (with typographic quotes, dashes and spaces read as plain ones)"}},
		{"trailing twice", "a \nb\na\t\nb \n", "a\nb", "c", []string{"appears 2 times", "trailing whitespace ignored"}},
		{"already applied", "func f() {\n\treturn computeTheAnswer()\n}\n", "return 41", "return computeTheAnswer()",
			[]string{"old_string not found in f.txt — but new_string is already in it, so this edit looks already applied (read it to check)"}},
		{"a short new text is no proof", "x = 2\n", "x = 1", "2", []string{"old_string not found in f.txt"}},
		{"closest lines", "package p\n\nfunc a() {\n\tone()\n\ttwo()\n\tthree()\n}\n", "func a() {\n\tone()\n\tTWO()\n\tthree()\n}", "x",
			[]string{"old_string not found in f.txt — read it and copy the text exactly\nThe closest lines in f.txt:\n     3\tfunc a() {\n     4\t\tone()\n     5\t\ttwo()\n     6\t\tthree()\n     7\t}"}},
		{"whitespace differs, the line named", "a\nfunc A() int { return 2 }\n", "func  A()", "x",
			[]string{"the whitespace differs; read it and copy exactly\nThe closest lines in f.txt:\n     2\tfunc A() int { return 2 }"}},
		{"nothing close", "alpha\nbeta\n", "gamma delta", "x", []string{"old_string not found in f.txt"}},
		{"blank old matches no blank lines loosely", "a\n\n\nb\n", " \n \n", "x", []string{"old_string not found"}},
	} {
		_, err := applyEdit(c.content, c.old, c.new, false, "f.txt", "read")
		if err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q lacks %q", c.name, err.Error(), w)
			}
		}
	}
	if _, err := applyEdit("alpha\nbeta\n", "gamma delta", "x", false, "f.txt", "read"); err.Error() != "old_string not found in f.txt" {
		t.Errorf("nothing close says nothing more: %q", err)
	}
	// a mixed file: the region's own ending
	r, err := applyEdit("a\r\nb\r\nc\nd\n", "c\nd", "C\nD", false, "f", "read")
	if err != nil || r.Updated != "a\r\nb\r\nC\nD\n" {
		t.Errorf("a mixed file keeps the region's endings: %q %v", r.Updated, err)
	}
	r, err = applyEdit("a\r\nb\r\nc\r\n", "a\nb", "A\nB", false, "f", "read")
	if err != nil || r.Updated != "A\r\nB\r\nc\r\n" {
		t.Errorf("a CRLF region: %q %v", r.Updated, err)
	}
}

// The way back from a view's offsets lands on whole characters of the file.
func TestEditViews(t *testing.T) {
	s := "x“y”\r\nz—w\r\n"
	v, back := lfView(s)
	if v != "x“y”\nz—w\n" {
		t.Fatalf("lf view: %q", v)
	}
	for vi, want := range map[int]int{0: 0, 8: 8, 9: 10, len(v): len(s)} {
		if got := back(vi); got != want {
			t.Errorf("lf back(%d) = %d, want %d", vi, got, want)
		}
	}
	p, pback := editPlainView(v)
	if p != "x\"y\"\nz-w\n" {
		t.Fatalf("plain view: %q", p)
	}
	for pi, want := range map[int]int{0: 0, 1: 1, 2: 4, 3: 5, 4: 8, 5: 9, 7: 13, len(p): len(v)} {
		if got := pback(pi); got != want {
			t.Errorf("plain back(%d) = %d, want %d", pi, got, want)
		}
	}
	if q, _ := editPlainView("plain ascii"); q != "plain ascii" {
		t.Fatal("nothing to replace: the same string")
	}
	if q, _ := editPlainView("bad \xff byte ’"); q != "bad \xff byte '" {
		t.Fatalf("an invalid byte is kept: %q", q)
	}
}
