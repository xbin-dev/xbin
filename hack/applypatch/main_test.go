package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const base = "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n"

// A diff is applied exactly: its lines where it says, or at the nearest
// place the whole hunk matches; a new file is made, a deleted one goes,
// the file's mode stays.
func TestApply(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", base)
	write(t, dir, "sub/gone.txt", "bye\n")
	diff := `From: somebody
Subject: a patch

diff --git a/a.txt b/a.txt
index 111..222 100644
--- a/a.txt
+++ b/a.txt
@@ -1,4 +1,5 @@
 one
+one and a half
 two
-three
+THREE
 four
@@ -8,3 +9,4 @@
 eight
 nine
 ten
+eleven
diff --git a/new/file.go b/new/file.go
new file mode 100644
--- /dev/null
+++ b/new/file.go
@@ -0,0 +1,2 @@
+package x
+// made by the patch
diff --git a/sub/gone.txt b/sub/gone.txt
deleted file mode 100644
--- a/sub/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
-bye
`
	if err := apply(strings.NewReader(diff), dir, 1); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, "a.txt"), "one\none and a half\ntwo\nTHREE\nfour\nfive\nsix\nseven\neight\nnine\nten\neleven\n"; got != want {
		t.Fatalf("a.txt:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, dir, "new/file.go"); got != "package x\n// made by the patch\n" {
		t.Fatalf("the new file: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, "sub/gone.txt")); err == nil {
		t.Fatal("the deleted file is still there")
	}
	if fi, _ := os.Stat(filepath.Join(dir, "a.txt")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("the file's mode changed to %o", fi.Mode().Perm())
	}

	// lines that moved: the hunk is found where it matches (no fuzz)
	moved := t.TempDir()
	write(t, moved, "a.txt", "zero\nzero\nzero\n"+base)
	if err := apply(strings.NewReader("--- a/a.txt\n+++ b/a.txt\n@@ -2,3 +2,3 @@\n two\n-three\n+3\n four\n"), moved, 1); err != nil {
		t.Fatalf("a hunk three lines further down: %v", err)
	}
	if got := read(t, moved, "a.txt"); !strings.Contains(got, "two\n3\nfour\n") || strings.Contains(got, "three") {
		t.Fatalf("after the moved hunk:\n%s", got)
	}

	// a last line without a newline, both ways
	nl := t.TempDir()
	write(t, nl, "f", "a\nb")
	if err := apply(strings.NewReader("--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n"), nl, 1); err != nil {
		t.Fatal(err)
	}
	if got := read(t, nl, "f"); got != "a\nc\n" {
		t.Fatalf("a final newline added: %q", got)
	}
	if err := apply(strings.NewReader("--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n a\n-c\n+d\n\\ No newline at end of file\n"), nl, 1); err != nil {
		t.Fatal(err)
	}
	if got := read(t, nl, "f"); got != "a\nd" {
		t.Fatalf("a final newline taken away: %q", got)
	}
}

// What does not apply exactly is refused, and the tree is as it was: a
// build from a patch that half applied is a binary nobody reviewed.
func TestApplyRefuses(t *testing.T) {
	for name, c := range map[string]struct{ diff, says string }{
		"a context line that differs":       {"--- a/a.txt\n+++ b/a.txt\n@@ -1,3 +1,3 @@\n one\n-TWO\n+2\n three\n", "does not apply"},
		"a removed line that is not there":  {"--- a/a.txt\n+++ b/a.txt\n@@ -9,2 +9,1 @@\n nine\n-eleven\n", "does not apply"},
		"a file that is not there":          {"--- a/b.txt\n+++ b/b.txt\n@@ -1 +1 @@\n-x\n+y\n", "no such file"},
		"a new file that is there already":  {"--- /dev/null\n+++ b/a.txt\n@@ -0,0 +1 @@\n+x\n", "there already"},
		"a path that leaves the tree":       {"--- a/../../etc/x\n+++ b/../../etc/x\n@@ -0,0 +1 @@\n+x\n", "leaves the tree"},
		"a diff cut short":                  {"--- a/a.txt\n+++ b/a.txt\n@@ -1,3 +1,3 @@\n one\n", "ends inside a hunk"},
		"no diff at all":                    {"nothing here\n", "no file patch"},
		"a second hunk that does not apply": {"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n one\n-two\n+2\n@@ -5,2 +5,2 @@\n five\n-SIX\n+6\n", "does not apply"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "a.txt", base)
			err := apply(strings.NewReader(c.diff), dir, 1)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("%v, want an error saying %q", err, c.says)
			}
			if got := read(t, dir, "a.txt"); got != base {
				t.Fatalf("the file was changed by a patch that was refused:\n%s", got)
			}
			if ents, _ := os.ReadDir(dir); len(ents) != 1 {
				t.Fatalf("something was made: %v", ents)
			}
		})
	}
}
