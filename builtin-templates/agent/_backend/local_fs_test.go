//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/savefile"
)

// Somebody does something to a file between a write's last look at it and the
// moment the new file takes its place. What they did stands, and a write that
// was made from what was there before is refused; one that is made says what it
// replaced, which is what was there then.
func TestLocalWriteAgainstAnotherSave(t *testing.T) {
	put := func(p, text string) error {
		return errors.Join(os.WriteFile(p+"~", []byte(text), 0o644), os.Rename(p+"~", p))
	}
	ctx := context.Background()
	var told *tileChange
	localWrote = func(_ context.Context, _ string, c tileChange) { told = &c }
	t.Cleanup(func() { localWrote, localWriteStep = nil, nil })
	for _, c := range []struct {
		name string
		by   string // the write's precondition: "content" (an edit's), "stat" (a write's in a session), "new", or none
		do   func(p string) error
		text string
		mode os.FileMode // of the file afterwards; 0: whatever
		old  string      // what a write that is made says it replaced
	}{
		{name: "nobody", by: "content", text: "edit", mode: 0o640, old: "base"},
		{name: "nobody, by stat", by: "stat", text: "edit", mode: 0o640, old: "base"},
		{name: "made, nobody", by: "new", text: "edit", mode: 0o644},
		{name: "replaced", by: "content", do: func(p string) error { return put(p, "theirs") }, text: "theirs"},
		{name: "replaced, by stat", by: "stat", do: func(p string) error { return put(p, "theirs") }, text: "theirs"},
		{name: "written in place", by: "content", do: func(p string) error { return os.WriteFile(p, []byte("theirs"), 0) }, text: "theirs", mode: 0o640},
		{name: "removed", by: "content", do: os.Remove},
		{name: "made", by: "new", do: func(p string) error { return put(p, "theirs") }, text: "theirs"},
		{name: "made executable", by: "content", do: func(p string) error { return os.Chmod(p, 0o750) }, text: "edit", mode: 0o750, old: "base"},
		{name: "a link in its place", by: "content", do: func(p string) error { return errors.Join(os.Remove(p), os.Symlink("victim", p)) }, text: "victim"},
		{name: "replaced, no precondition", do: func(p string) error { return put(p, "theirs") }, text: "edit", old: "theirs"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, dir := &localEnv{}, t.TempDir()
			p, victim := filepath.Join(dir, "f"), filepath.Join(dir, "victim")
			if err := os.WriteFile(victim, []byte("victim"), 0o644); err != nil {
				t.Fatal(err)
			}
			w := sbxWrite{IfNoneMatch: c.by == "new"}
			if c.by != "new" {
				if err := errors.Join(os.WriteFile(p, []byte("base"), 0o600), os.Chmod(p, 0o640)); err != nil {
					t.Fatal(err)
				}
			}
			switch c.by {
			case "content":
				_, w.IfMatch, _ = e.ReadFile(ctx, "", p, 0, 0, 100)
			case "stat":
				w.IfMatch = fileTag(p)
			}
			did := false
			localWriteStep = func(_, step string) {
				if step == savefile.StepChecked && c.do != nil && !did {
					did = true
					if err := c.do(p); err != nil {
						t.Error(err)
					}
				}
			}
			told = nil
			st, err := e.WriteFile(ctx, "", p, strings.NewReader("edit"), w)
			if b, _ := os.ReadFile(p); string(b) != c.text {
				t.Errorf("the file holds %q, want %q", b, c.text)
			}
			if c.text != "edit" {
				if sbxRefusal(err) != "precondition" || told != nil {
					t.Errorf("%v (%+v), want it refused", err, told)
				}
			} else if err != nil || told == nil {
				t.Errorf("%v (%+v), want it written", err, told)
			} else {
				if told.old != c.old || told.had != (c.old != "") || told.now != "edit" || !told.text {
					t.Errorf("it says it replaced %+v, want %q", told, c.old)
				}
				if tag := fileTag(p); st.ETag != tag || told.tag != tag {
					t.Errorf("etags %s and %s, the file's is %s", st.ETag, told.tag, tag)
				}
			}
			if fi, _ := os.Lstat(p); c.mode != 0 && fi.Mode().Perm() != c.mode {
				t.Errorf("mode %v, want %v", fi.Mode().Perm(), c.mode)
			}
			if b, _ := os.ReadFile(victim); string(b) != "victim" {
				t.Errorf("a link was followed: %q", b)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}

// What a write says it left is what it wrote, not what somebody saved right
// after: a run that is told it has seen that would write over it next.
func TestLocalWriteSaysWhatItWrote(t *testing.T) {
	ctx, p := context.Background(), filepath.Join(t.TempDir(), "f")
	var f tileFiles
	localWrote = func(_ context.Context, path string, c tileChange) {
		if err := os.WriteFile(path, []byte("theirs, after"), 0o644); err != nil {
			t.Error(err)
		}
		f.saw(1, path, c.tag, true)
	}
	t.Cleanup(func() { localWrote = nil })
	f.ran(2) // another run uses commands
	if _, err := (&localEnv{}).WriteFile(ctx, "", p, strings.NewReader("mine"), sbxWrite{}); err != nil {
		t.Fatal(err)
	}
	f.ran(2)
	if _, _, unknown := f.before(1, p); !unknown {
		t.Error("the run is told it has seen what was saved after its write")
	}
}

// The agent edits a file with its own tools (a read, then a write with the
// etag that was read), and at any moment of that write a program beside it
// saves the same file, once or three times in a row. When both are done the
// file must hold what the program saved last, or an edit that was made from
// that.
//
// XBIN_STRESS_SAVES=20000 makes it a measurement, of saves made in place too
// (a shell's >). Those aren't held to none lost: a program that found the file
// before the exchange and opens it only after the old one was removed writes
// in a file without a name (sdk/savefile).
func TestLocalWriteLosesNoSave(t *testing.T) {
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
			e, ctx, dir := &localEnv{}, context.Background(), t.TempDir()
			p := filepath.Join(dir, "f.js")
			save := func(s string) {
				tmp := p
				if !how.inPlace {
					tmp = filepath.Join(dir, ".other")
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
				data, etag, err := e.ReadFile(ctx, "", p, 0, 0, 1<<20)
				if err != nil {
					t.Fatal(err)
				}
				line, _, _ := strings.Cut(string(data), "\n")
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
				_, err = e.WriteFile(ctx, "", p, strings.NewReader(line+"\nedit "+strconv.Itoa(i)+"\n"), sbxWrite{IfMatch: etag})
				if err == nil {
					written++
				} else if refused++; sbxRefusal(err) != "precondition" {
					t.Error(err)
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
			if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}
