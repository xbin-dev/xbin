//go:build linux

package savefile

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// once is a body that is read once: what comes over a connection.
func once(s string) io.Reader { return io.MultiReader(strings.NewReader(s)) }

// Still is the check for a file that was read: it accepts it as it was read
// and nothing else.
func TestStill(t *testing.T) {
	d := newSwapDir(t)
	for _, c := range []struct {
		name string
		was  []byte
		err  error
		text string
	}{
		{"other text", []byte("bass"), ErrChanged, "base"},
		{"a longer text", []byte("base "), ErrChanged, "base"},
		{"none", nil, ErrChanged, "base"},
		{"as it was", []byte("base"), nil, "editor"},
	} {
		d.want(d.write("editor", Still(c.was)), c.err, c.text)
	}
	_ = os.Remove(d.path("f.js"))
	d.want(d.write("editor", Still([]byte{})), ErrChanged, "-")
	d.want(d.write("editor", Still(nil)), nil, "editor")
	d.put("victim", "editor")
	if err := errors.Join(os.Remove(d.path("f.js")), os.Symlink("victim", d.path("f.js"))); err != nil {
		t.Fatal(err)
	}
	if err := d.write("new", Still([]byte("editor"))); !errors.Is(err, ErrChanged) || d.text("victim") != "editor" {
		t.Errorf("a link to the same text: %v", err)
	}
	d.want(d.write("new", nil), nil, "new")
	if d.text("victim") != "editor" {
		t.Error("a link was followed")
	}
}

// A body that ends in an error changes nothing, and its error is the write's.
func TestWriteOfABodyThatFails(t *testing.T) {
	d := newSwapDir(t)
	broke := errors.New("the connection broke")
	_, err := Write(d.path("f.js"), io.MultiReader(strings.NewReader("edi"), iotest.ErrReader(broke)), Options{Check: is("base")})
	if err != broke {
		t.Errorf("%v, want the body's own error", err)
	}
	d.want(err, broke, "base")
	// refused before any of it is read
	_, err = Write(d.path("f.js"), iotest.ErrReader(broke), Options{Check: is("other")})
	d.want(err, errSaved, "base")
}

// A body can be long in coming: while it does, others save the same file, and
// the last look sees that.
func TestWriteOfASlowBody(t *testing.T) {
	d := newSwapDir(t)
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := Write(d.path("f.js"), r, Options{Check: is("base")})
		done <- err
	}()
	if _, err := io.WriteString(w, "sl"); err != nil { // taken: the write is under way
		t.Fatal(err)
	}
	if err := d.write("quick", is("base")); err != nil {
		t.Error(err)
	}
	if _, err := io.WriteString(w, "ow"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	d.want(<-done, errSaved, "quick")
}

// The new file stood at the name for an instant and was saved over, and Check
// accepts that save too. A body that can be read again is written again; one
// that can't says so. Neither save is lost without a word.
func TestWriteSavedOverWhileItIsPutBack(t *testing.T) {
	for _, c := range []struct {
		name string
		body func() io.Reader
		ok   bool
	}{
		{"read again", func() io.Reader { return bytes.NewReader([]byte("editor")) }, true},
		{"read once", func() io.Reader { return once("editor") }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newSwapDir(t)
			d.at(map[string]func(){"checked 1": func() { d.put("f.js", "agent") }, "back 1": func() { d.put("f.js", "agent 2") }})
			var seen []string
			_, err := Write(d.path("f.js"), c.body(), Options{At: d.step, Check: func(_ Dir, name string, now os.FileInfo) error {
				seen = append(seen, d.text(name))
				return nil
			}})
			if last := seen[len(seen)-1]; last != "agent 2" {
				t.Errorf("the last that Check saw is %q, want agent 2 (%q)", last, seen)
			}
			if c.ok {
				d.want(err, nil, "editor")
			} else if err == nil || d.text("f.js") != "agent 2" {
				t.Errorf("%v, the file holds %q", err, d.text("f.js"))
			}
			if m, _ := filepath.Glob(d.path(".*.tmp")); len(m) > 0 {
				t.Errorf("left beside it: %v", m)
			}
		})
	}
}

// The mode of the file that is replaced may keep its owner from reading or
// writing the new one: that one is written and compared all the same.
func TestWriteOverAFileOneMayNotRead(t *testing.T) {
	for _, mode := range []os.FileMode{0o444, 0o200, 0} {
		d := newSwapDir(t)
		if err := os.Chmod(d.path("f.js"), mode); err != nil {
			t.Fatal(err)
		}
		n := 0
		d.at(map[string]func(){"checked 1": func() { n++; d.put("f.js", "agent"); _ = os.Chmod(d.path("f.js"), mode) }})
		was, _ := os.Lstat(d.path("f.js"))
		err := d.write("editor", func(_ Dir, _ string, now os.FileInfo) error {
			if now == nil || !os.SameFile(was, now) {
				return errSaved
			}
			return nil
		})
		if fi, _ := os.Lstat(d.path("f.js")); fi.Mode().Perm() != mode {
			t.Errorf("mode %v, want %v", fi.Mode().Perm(), mode)
		}
		_ = os.Chmod(d.path("f.js"), 0o600)
		if d.want(err, errSaved, "agent"); n != 1 {
			t.Errorf("%04o: the save was made %d times", mode, n)
		}
	}
}

// Dress decides the new file's mode and owner, and is asked again when the
// file it is to replace changed its own meanwhile.
func TestWriteDress(t *testing.T) {
	d := newSwapDir(t)
	d.at(map[string]func(){"checked 1": func() { _ = os.Chmod(d.path("f.js"), 0o711) }})
	var asked []os.FileMode
	fi, err := Write(d.path("f.js"), once("editor"), Options{Check: is("base"), At: d.step, Dress: func(f *os.File, was os.FileInfo) error {
		asked = append(asked, was.Mode().Perm())
		return f.Chmod(was.Mode().Perm() | 0o020)
	}})
	d.want(err, nil, "editor")
	if len(asked) != 2 || asked[1] != 0o711 {
		t.Errorf("asked for %v", asked)
	}
	if now, _ := os.Lstat(d.path("f.js")); now.Mode().Perm() != 0o731 || fi.Mode() != now.Mode() || !os.SameFile(fi, now) {
		t.Errorf("mode %v, and the write says %v", now.Mode(), fi.Mode())
	}
	// a new file: 0644, or what Mode says
	for _, c := range [][2]os.FileMode{{0, 0o644}, {0o755, 0o755}} {
		_ = os.Remove(d.path("n"))
		if fi, err := Write(d.path("n"), once("x"), Options{Mode: c[0]}); err != nil || fi.Mode().Perm() != c[1] {
			t.Errorf("a new file with Mode %v: %v %v", c[0], fi, err)
		}
	}
}

// A directory one may write in and not list (a drop box) takes a save like any
// other.
func TestWriteInADirectoryOneMayNotList(t *testing.T) {
	d := newSwapDir(t)
	if err := os.Chmod(d.root, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(d.root, 0o700) })
	d.at(map[string]func(){"checked 1": func() { d.put("f.js", "agent") }})
	err := d.write("editor", is("base"))
	err2 := d.write("editor", is("agent"))
	_ = os.Chmod(d.root, 0o700)
	if !errors.Is(err, errSaved) {
		t.Errorf("saved over: %v", err)
	}
	d.want(err2, nil, "editor")
}

// The longest name a file system takes has a temporary one too.
func TestWriteOfALongName(t *testing.T) {
	d := newSwapDir(t)
	for _, name := range []string{strings.Repeat("n", 255), strings.Repeat("é", 127)} {
		if _, err := Write(d.path(name), once("x"), Options{Check: is("-")}); err != nil || d.text(name) != "x" {
			t.Errorf("a name of %d bytes: %v, %q", len(name), err, d.text(name))
		}
		if tmp := tempName(name); len(tmp) > 255 || !IsTemp(tmp) || tempOf(tmp) != tempStem(name) {
			t.Errorf("its temporary name: %q", tmp)
		}
	}
	// and a path without a directory is in this one
	t.Chdir(d.root)
	if _, err := Write("bare", once("x"), Options{}); err != nil || d.text("bare") != "x" {
		t.Errorf("a bare name: %v", err)
	}
}
