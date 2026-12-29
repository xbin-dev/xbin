//go:build linux

package agentcore

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
	"github.com/xbin-dev/xbin/sdk/savefile"
)

// A program in the sandbox does something to f between a write's last look at
// it and the moment the new file takes its place. What it did stands, and a
// write with a precondition is refused with the etag of what is there now.
func TestWriteAgainstAnotherSave(t *testing.T) {
	put := func(p, text string) error {
		return errors.Join(os.WriteFile(p+"~", []byte(text), 0o644), os.Rename(p+"~", p))
	}
	for _, c := range []struct {
		name   string
		do     func(p string) error
		create bool // the write is one that makes the file
		blind  bool // … or one without a precondition
		text   string
		mode   uint32 // of the file afterwards; 0: whatever
	}{
		{name: "nobody", text: "edit", mode: 0o640},
		{name: "made, nobody", create: true, text: "edit", mode: 0o644},
		{name: "replaced", do: func(p string) error { return put(p, "theirs") }, text: "theirs"},
		{name: "written in place", do: func(p string) error { return os.WriteFile(p, []byte("theirs"), 0) }, text: "theirs", mode: 0o640},
		{name: "removed", do: os.Remove},
		{name: "made", create: true, do: func(p string) error { return put(p, "theirs") }, text: "theirs"},
		{name: "made executable", do: func(p string) error { return os.Chmod(p, 0o750) }, text: "edit", mode: 0o750},
		{name: "a link in its place", do: func(p string) error { return errors.Join(os.Remove(p), os.Symlink("victim", p)) }, text: "victim"},
		{name: "replaced, no precondition", blind: true, do: func(p string) error { return put(p, "theirs") }, text: "edit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, nil)
			p, victim := filepath.Join(h.root, "f"), filepath.Join(h.root, "victim")
			if err := os.WriteFile(victim, []byte("victim"), 0o644); err != nil {
				t.Fatal(err)
			}
			op, body := write("/f", "edit")
			if op.Create = c.create; !c.create {
				if err := errors.Join(os.WriteFile(p, []byte("base"), 0o600), os.Chmod(p, 0o640)); err != nil {
					t.Fatal(err)
				}
				if !c.blind {
					op.IfMatch = h.ok(proto.FileOp{Op: "stat", Path: "/f"}, nil).Stat.ETag
				}
			}
			did := false
			h.core.writeStep = func(step string) {
				if step == savefile.StepChecked && c.do != nil && !did {
					did = true
					if err := c.do(p); err != nil {
						t.Error(err)
					}
				}
			}
			r, _, _ := h.call(op, body)
			now := ""
			var mode uint32
			if st, _, _ := h.call(proto.FileOp{Op: "stat", Path: "/f"}, nil); st.OK {
				now, mode = st.Stat.ETag, st.Stat.Mode
			}
			if c.text == "edit" {
				if !r.OK || r.Stat.ETag != now || r.Stat.Mode != mode {
					t.Errorf("%+v (%+v), want it written, and its etag %s and mode %o", r, r.Stat, now, mode)
				}
			} else if said := ""; r.Refusal != proto.RefusePrecondition {
				t.Errorf("%+v, want it refused", r)
			} else {
				if r.Stat != nil {
					said = r.Stat.ETag
				}
				if said != now {
					t.Errorf("refused with the etag %q, the file's is %q", said, now)
				}
			}
			if b, _ := os.ReadFile(p); string(b) != c.text {
				t.Errorf("the file holds %q, want %q", b, c.text)
			}
			if c.mode != 0 && mode != c.mode {
				t.Errorf("mode %o, want %o", mode, c.mode)
			}
			if b, _ := os.ReadFile(victim); string(b) != "victim" {
				t.Errorf("a link was followed: %q", b)
			}
			if left, _ := filepath.Glob(filepath.Join(h.root, ".*")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}

// Where a rename can't refuse a name that is taken, a move still replaces
// nothing: not a file, not a directory, whether it moves the one or the other.
func TestRenameUnlessThere(t *testing.T) {
	root := t.TempDir()
	dir, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dir)
	at := func(n string) string { return filepath.Join(root, n) }
	if err := errors.Join(os.WriteFile(at("file"), []byte("file"), 0o600), os.WriteFile(at("taken"), []byte("taken"), 0o600),
		os.Mkdir(at("dir"), 0o755), os.Mkdir(at("taken.d"), 0o755), os.Symlink("file", at("link"))); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"file", "dir", "link"} {
		for _, to := range []string{"taken", "taken.d"} {
			if err := renameUnlessThere(dir, from, dir, to); err != unix.EEXIST {
				t.Errorf("%s to %s: %v, want EEXIST", from, to, err)
			}
		}
		if err := renameUnlessThere(dir, from, dir, from+"2"); err != nil {
			t.Errorf("%s to a new name: %v", from, err)
		}
		if _, err := os.Lstat(at(from)); !os.IsNotExist(err) {
			t.Errorf("%s has its old name yet: %v", from, err)
		}
	}
	if to, err := os.Readlink(at("link2")); to != "file" {
		t.Errorf("the link was followed: %q %v", to, err)
	}
	if b, _ := os.ReadFile(at("taken")); string(b) != "taken" {
		t.Errorf("replaced: %q", b)
	}
	if err := renameUnlessThere(dir, "none", dir, "new"); err != unix.ENOENT {
		t.Errorf("nothing to move: %v", err)
	}
}

// An agent in the sandbox edits a file through the file operations (a read,
// then a write with the etag that was read), and at any moment of that write
// a program beside it saves the same file, once or three times in a row. When
// both are done the file must hold what the program saved last, or an edit
// that was made from that.
//
// XBIN_STRESS_SAVES=20000 makes it a measurement, of saves made in place too
// (a shell's >). Those aren't held to none lost: a program that found the file
// before the exchange and opens it only after the old one was removed writes
// in a file without a name (sdk/savefile).
func TestWriteLosesNoSave(t *testing.T) {
	saves, measure := 100, false
	if n, err := strconv.Atoi(os.Getenv("XBIN_STRESS_SAVES")); err == nil && n > 0 {
		saves, measure = n, true
	}
	for _, how := range []struct {
		name    string
		burst   int
		inPlace bool
	}{{"replaced", 1, false}, {"replaced three times", 3, false}, {"in place", 1, true}} {
		if how.inPlace && !measure {
			continue
		}
		t.Run(how.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			p := filepath.Join(h.root, "f.js")
			save := func(s string) {
				tmp := p
				if !how.inPlace {
					tmp = filepath.Join(h.root, ".other")
				}
				err := os.WriteFile(tmp, []byte(s), 0o644)
				if err == nil && tmp != p {
					err = os.Rename(tmp, p)
				}
				if err != nil {
					t.Error(err)
				}
			}
			save("agent 0\n")
			var lost []string
			var written, refused, n int
			took := time.Millisecond // about as long as an edit's write takes
			for i := range saves {
				first, data, _ := h.call(proto.FileOp{Op: "read", Path: "/f.js"}, nil)
				line, _, _ := strings.Cut(string(data), "\n")
				op, body := write("/f.js", line+"\nedit "+strconv.Itoa(i)+"\n")
				op.IfMatch = first.Stat.ETag
				start, wait, done := time.Now(), rand.N(took), make(chan struct{})
				go func() {
					defer close(done)
					for time.Since(start) < wait { // (a sleep is far too coarse)
					}
					for range how.burst {
						n++
						save(fmt.Sprintf("agent %d\n", n))
					}
				}()
				r, _, _ := h.call(op, body)
				if r.OK {
					written++
				} else if refused++; r.Refusal != proto.RefusePrecondition {
					t.Errorf("the edit: %+v", r)
				}
				took = max(time.Since(start), took*9/10)
				<-done
				if b, _ := os.ReadFile(p); !strings.HasPrefix(string(b), fmt.Sprintf("agent %d\n", n)) {
					lost = append(lost, fmt.Sprintf("%d: %q", n, b))
				}
			}
			t.Logf("%d saves, %d of them lost; the edits: %d written, %d refused", saves, len(lost), written, refused)
			if len(lost) > 0 && !how.inPlace {
				t.Errorf("%d of %d saves lost, the first %s", len(lost), saves, lost[0])
			}
			if left, _ := filepath.Glob(filepath.Join(h.root, ".*")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}
