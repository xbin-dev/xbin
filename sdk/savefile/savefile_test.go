//go:build linux

package savefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// swapDir is a directory with the file f.js ("base") in it, and an editor's
// save of it (Write, refused with errSaved when the file isn't "base" any
// more) into which a test steps.
type swapDir struct {
	t    *testing.T
	root string
	step func(step string) // what another program does at a step (Options.At)
}

var errSaved = errors.New("saved by someone else")

func newSwapDir(t *testing.T) *swapDir {
	d := &swapDir{t: t, root: t.TempDir()}
	d.put("f.js", "base")
	return d
}

func (d *swapDir) path(name string) string { return filepath.Join(d.root, name) }

// put replaces the file name, as another program's save does.
func (d *swapDir) put(name, text string) {
	d.t.Helper()
	if err := errors.Join(os.WriteFile(d.path(".other"), []byte(text), 0o644), os.Rename(d.path(".other"), d.path(name))); err != nil {
		d.t.Error(err)
	}
}

// text is the file name's text; "-" when it isn't there.
func (d *swapDir) text(name string) string {
	b, err := os.ReadFile(d.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return "-"
	}
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func (d *swapDir) temp() string {
	d.t.Helper()
	m, _ := filepath.Glob(d.path(".f.js.*.tmp"))
	if len(m) != 1 {
		d.t.Errorf("temporary files: %v, want one", m)
		return d.path("none")
	}
	return m[0]
}

// is accepts the file while it holds text ("-": while there is none).
func is(text string) Check {
	return func(dir Dir, name string, fi os.FileInfo) error {
		if fi == nil && text == "-" {
			return nil
		}
		if fi == nil || !fi.Mode().IsRegular() {
			return errSaved
		}
		f, err := dir.OpenFile(name, openStill, 0)
		if err != nil {
			return errSaved
		}
		defer f.Close()
		if b, err := io.ReadAll(f); err != nil || string(b) != text {
			return errSaved
		}
		return nil
	}
}

// at runs, at the nth time a write comes to a step, what is given for it.
func (d *swapDir) at(do map[string]func()) {
	n := map[string]int{}
	d.step = func(step string) {
		n[step]++
		if f := do[fmt.Sprintf("%s %d", step, n[step])]; f != nil {
			f()
		}
	}
}

// write is the editor's save of text as f.js, when check accepts what is there.
func (d *swapDir) write(text string, check Check) error {
	fi, err := Write(d.path("f.js"), strings.NewReader(text), Options{Check: check, At: d.step})
	if err == nil && fi.Size() != int64(len(text)) {
		d.t.Errorf("the write says %d bytes, want %d", fi.Size(), len(text))
	}
	return err
}

func (d *swapDir) remove(check Check) error {
	return RemoveIn(byPath(d.root), "f.js", Options{Check: check, At: d.step})
}

// want fails unless f.js holds text, nothing is left beside it, and err is
// what the write was to answer.
func (d *swapDir) want(err, wantErr error, text string) {
	d.t.Helper()
	if !errors.Is(err, wantErr) {
		d.t.Errorf("the write answered %v, want %v", err, wantErr)
	}
	if got := d.text("f.js"); got != text {
		d.t.Errorf("the file holds %q, want %q", got, text)
	}
	if m, _ := filepath.Glob(d.path(".*.tmp")); len(m) > 0 {
		d.t.Errorf("left beside it: %v", m)
	}
}

// Another program saves f.js between the editor's look at it and the moment
// the new file takes its place: that save stays, and the editor is told.
func TestWriteAgainstAnotherSave(t *testing.T) {
	write := func(d *swapDir, base string) error { return d.write("editor", is(base)) }
	inPlace := func(d *swapDir, path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			d.t.Error(err)
		}
	}
	for _, c := range []struct {
		name, base string
		steps      func(d *swapDir) map[string]func()
		err        error
		text       string
	}{
		{"nobody", "base", func(d *swapDir) map[string]func() { return nil }, nil, "editor"},
		{"replaced", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }}
		}, errSaved, "agent"},
		{"replaced by the same text", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "base") }}
		}, nil, "editor"},
		{"written in place", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { inPlace(d, d.path("f.js"), "agent") }}
		}, errSaved, "agent"},
		{"removed", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { _ = os.Remove(d.path("f.js")) }}
		}, errSaved, "-"},
		{"made", "-", func(d *swapDir) map[string]func() {
			_ = os.Remove(d.path("f.js"))
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }}
		}, errSaved, "agent"},
		// one more save, while the first is put back: the last one stays
		{"replaced twice", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }, "back 1": func() { d.put("f.js", "agent 2") }}
		}, errSaved, "agent 2"},
		{"replaced, then written in place", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }, "back 1": func() { inPlace(d, d.path("f.js"), "agent 2") }}
		}, errSaved, "agent 2"},
		{"replaced, then written in place to the same length", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }, "back 1": func() { inPlace(d, d.path("f.js"), "agent2") }}
		}, errSaved, "agent2"},
		{"replaced, then removed", "base", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }, "back 1": func() { _ = os.Remove(d.path("f.js")) }}
		}, errSaved, "-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newSwapDir(t)
			d.at(c.steps(d))
			d.want(write(d, c.base), c.err, c.text)
		})
	}

	// a program that has the file open when the editor comes to replace it,
	// and writes in it only then
	t.Run("open for writing", func(t *testing.T) {
		d := newSwapDir(t)
		var f *os.File
		d.at(map[string]func(){
			"checked 1": func() { f, _ = os.OpenFile(d.path("f.js"), os.O_WRONLY, 0) },
			"checked 3": func() { _, _ = f.WriteString("agent"); _ = f.Close() },
		})
		d.want(write(d, "base"), errSaved, "agent")
	})
	t.Run("found before the exchange, opened after it", func(t *testing.T) {
		d := newSwapDir(t)
		var f *os.File
		d.at(map[string]func(){
			"swapped 1": func() { f, _ = os.OpenFile(d.temp(), os.O_WRONLY, 0) },
			"back 1":    func() { _, _ = f.WriteString("agent"); _ = f.Close() },
		})
		d.want(write(d, "base"), errSaved, "agent")
	})
	// one that only comes to open it while what came out is looked at waits
	// until the file is at its name again
	t.Run("opened while it is looked at", func(t *testing.T) {
		d := newSwapDir(t)
		saved, waiting := make(chan error, 1), false
		done := func() {
			if waiting {
				waiting = false
				if err := <-saved; err != nil {
					t.Error(err)
				}
			}
		}
		d.at(map[string]func(){"wait 1": done}) // let it finish, however long that takes
		looks := 0
		err := d.write("editor", func(dir Dir, name string, fi os.FileInfo) error {
			if looks++; looks == 3 { // of what came out
				if !leased(t, fi) {
					t.Error("what came out is looked at without a lease on it")
					return is("base")(dir, name, fi)
				}
				waiting = true
				go func() { saved <- os.WriteFile(filepath.Join(d.root, name), []byte("agent"), 0o644) }()
				for !strings.Contains(locksOf(t, fi), "BREAKING") { // until it waits for the lease
					time.Sleep(time.Millisecond)
				}
			}
			return is("base")(dir, name, fi)
		})
		done()
		d.want(err, errSaved, "agent")
	})
	// a program that keeps the file open and doesn't write (it logs into it)
	// doesn't keep the editor from saving
	t.Run("kept open", func(t *testing.T) {
		d := newSwapDir(t)
		f, err := os.OpenFile(d.path("f.js"), os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		d.want(write(d, "base"), nil, "editor")
	})
	t.Run("made executable", func(t *testing.T) {
		d := newSwapDir(t)
		d.at(map[string]func(){"checked 1": func() { _ = os.Chmod(d.path("f.js"), 0o755) }})
		d.want(write(d, "base"), nil, "editor")
		if fi, _ := os.Stat(d.path("f.js")); fi.Mode().Perm() != 0o755 {
			t.Errorf("mode %v, want the 0755 it was given meanwhile", fi.Mode().Perm())
		}
	})
	t.Run("a directory in its place", func(t *testing.T) {
		d := newSwapDir(t)
		d.at(map[string]func(){"checked 1": func() {
			_ = os.Remove(d.path("f.js"))
			_ = os.MkdirAll(d.path("f.js/sub"), 0o755)
		}})
		if err := write(d, "base"); !errors.Is(err, syscall.EISDIR) {
			t.Error(err)
		}
		if _, err := os.Stat(d.path("f.js/sub")); err != nil {
			t.Error(err)
		}
	})
	t.Run("a link in its place", func(t *testing.T) {
		d := newSwapDir(t)
		d.put("victim", "base") // what the editor had opened, so only the link itself tells
		d.at(map[string]func(){"checked 1": func() {
			_ = os.Remove(d.path("f.js"))
			_ = os.Symlink("victim", d.path("f.js"))
		}})
		if err := write(d, "base"); !errors.Is(err, errSaved) || d.text("victim") != "base" {
			t.Errorf("%v, the link's target holds %q", err, d.text("victim"))
		}
		if to, err := os.Readlink(d.path("f.js")); to != "victim" {
			t.Errorf("the link: %q %v", to, err)
		}
	})
	t.Run("a file with two names", func(t *testing.T) {
		d := newSwapDir(t)
		if err := os.Link(d.path("f.js"), d.path("g.js")); err != nil {
			t.Fatal(err)
		}
		d.want(write(d, "base"), nil, "editor")
		if d.text("g.js") != "base" {
			t.Errorf("its other name holds %q", d.text("g.js"))
		}
	})
}

// leased reports whether there is a lease on fi's file. The kernel gives
// /proc/locks a page at a time, and a list that changes in between, as on a busy
// machine, can leave out a line: one that isn't there is looked for again.
func leased(t *testing.T, fi os.FileInfo) bool {
	for range 100 {
		if strings.Contains(locksOf(t, fi), "LEASE") {
			return true
		}
	}
	return false
}

// locksOf is /proc/locks' lines about fi's file.
func locksOf(t *testing.T, fi os.FileInfo) string {
	b, err := os.ReadFile("/proc/locks")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, fmt.Sprintf(":%d ", fi.Sys().(*syscall.Stat_t).Ino)) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// Where the file system can't exchange two names a write renames over the
// name right after its last look: all but a save in that instant is kept. A
// new file still never replaces one made meanwhile where there are hard links.
func TestWriteWithoutAnExchange(t *testing.T) {
	defer func() { swapTest.noSwap, swapTest.noLink = false, false }()
	for _, noLink := range []bool{false, true} {
		swapTest.noSwap, swapTest.noLink = true, noLink
		d := newSwapDir(t)
		d.want(d.write("editor", is("base")), nil, "editor")
		// a save while the new file was being written: the last look sees it
		looks := 0
		err := d.write("editor 2", func(dir Dir, name string, fi os.FileInfo) error {
			if looks++; looks == 2 {
				d.put("f.js", "agent")
				fi, _ = dir.Lstat(name)
			}
			return is("editor")(dir, name, fi)
		})
		d.want(err, errSaved, "agent")
		// … and one while it is found out that nothing can be exchanged here
		d.at(map[string]func(){"checked 1": func() { d.put("f.js", "agent 2") }})
		d.want(d.write("editor 3", is("agent")), errSaved, "agent 2")
		// a file that is gone by the last look, and made just after it
		if !noLink {
			d.at(map[string]func(){"checked 1": func() { _ = os.Remove(d.path("f.js")) }, "checked 2": func() { d.put("f.js", "agent 3") }})
			d.want(d.write("editor 4", func(dir Dir, name string, fi os.FileInfo) error {
				if fi == nil {
					return nil
				}
				return is("agent 2")(dir, name, fi)
			}), errSaved, "agent 3")
		}
		d.step = nil
		_ = os.Remove(d.path("f.js"))
		d.want(d.write("new", is("-")), nil, "new")
		_ = os.Remove(d.path("f.js"))
		if !noLink {
			d.at(map[string]func(){"checked 1": func() { d.put("f.js", "agent") }})
			d.want(d.write("new", is("-")), errSaved, "agent")
			d.step = nil
		}
		d.put("f.js", "base")
		if err := d.remove(is("base")); err != nil || d.text("f.js") != "-" {
			t.Errorf("removing: %v, %q", err, d.text("f.js"))
		}
	}
}

// RemoveIn takes away only what check accepted.
func TestRemoveIn(t *testing.T) {
	d := newSwapDir(t)
	d.want(d.remove(is("other")), errSaved, "base")
	d.want(d.remove(is("base")), nil, "-")
	d.want(d.remove(is("-")), nil, "-")
	if err := os.Symlink("victim", d.path("f.js")); err != nil {
		t.Fatal(err)
	}
	d.put("victim", "victim")
	d.want(d.remove(nil), nil, "-")
	if d.text("victim") != "victim" {
		t.Error("a link was followed")
	}
	if err := os.MkdirAll(d.path("f.js"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := d.remove(nil); !errors.Is(err, syscall.EISDIR) {
		t.Errorf("a directory: %v", err)
	}
	for _, name := range []string{"", ".", "..", "../f.js", "a/f.js", "f\x00"} {
		if err := RemoveIn(byPath(d.root), name, Options{}); !errors.Is(err, os.ErrInvalid) {
			t.Errorf("%q is no name in the directory: %v", name, err)
		}
	}

	for _, c := range []struct {
		name  string
		steps func(d *swapDir) map[string]func()
		text  string
	}{
		{"saved", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }}
		}, "agent"},
		{"saved twice", func(d *swapDir) map[string]func() {
			return map[string]func(){"checked 1": func() { d.put("f.js", "agent") }, "back 1": func() { d.put("f.js", "agent 2") }}
		}, "agent 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newSwapDir(t)
			d.at(c.steps(d))
			d.want(d.remove(is("base")), errSaved, c.text)
		})
	}
}

// What a write that was killed leaves is named so that nothing takes it for
// a file of the tile, and the next write of the same name removes it once no
// write can still be using it.
func TestWriteSweepsWhatAKilledWriteLeft(t *testing.T) {
	d := newSwapDir(t)
	left, others := tempName("f.js"), tempName("g.js")
	for _, n := range []string{left, others, ".f.js.tmp", ".f.js.0123.tmp"} {
		if !strings.Contains(n, "0123") && n != ".f.js.tmp" && !IsTemp(n) {
			t.Errorf("%s isn't known as a temporary file", n)
		}
		if err := os.WriteFile(d.path(n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"f.js", ".f.js.tmp", ".f.js.0123.tmp", ".f.js.0123456789abcdeg.tmp", "f.js.0123456789abcdef.tmp", "..0123456789abcdef.tmp", ".0123456789abcdef.tmp"} {
		if IsTemp(n) {
			t.Errorf("%s is taken for a temporary file", n)
		}
	}
	write := func() {
		t.Helper()
		if err := d.write("editor", nil); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if d.text(left) != "x" {
		t.Error("a temporary file made just now was removed: another program may be writing it")
	}
	defer func(was time.Duration) { staleTemp = was }(staleTemp)
	staleTemp = -time.Hour // everything is old
	write()
	if d.text(left) != "-" {
		t.Error("what a killed write left is still there")
	}
	for _, n := range []string{others, ".f.js.tmp", ".f.js.0123.tmp"} {
		if d.text(n) != "x" {
			t.Errorf("%s was removed: no write of f.js made it", n)
		}
	}
}
