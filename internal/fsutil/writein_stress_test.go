package fsutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// An editor saves a file through WriteIn as fast as it can, each time over
// what it has just read, while an agent saves the same file: replacing it, as
// an edit tool does, once or three times in a row. After each of the agent's
// saves the editor's write under way is let finish, and the file must hold
// what the agent saved last, or an editor's text made from that.
//
// XBIN_STRESS_SAVES=3000 makes it a measurement, of saves made in place too
// (a shell's > and >>). Those aren't held to none lost: a program that found
// the file before the exchange and comes to open it only after the old one
// was removed writes in a file without a name. Three in four million were
// lost that way on a machine that did nothing else; what a program does in
// any other moment is TestWriteInAgainstAnotherSave's.
func TestWriteInLosesNoSave(t *testing.T) {
	saves, measure := 400, false
	if n, err := strconv.Atoi(os.Getenv("XBIN_STRESS_SAVES")); err == nil && n > 0 {
		saves, measure = n, true
	}
	replace := func(p, s string) error {
		tmp := filepath.Join(filepath.Dir(p), ".other")
		if err := os.WriteFile(tmp, []byte(s), 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, p)
	}
	inPlace := func(p, s string) error { return os.WriteFile(p, []byte(s), 0o644) }
	add := func(p, s string) error {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		if err != nil {
			return err
		}
		_, err = f.WriteString(s)
		return errors.Join(err, f.Close())
	}
	for _, how := range []struct {
		name    string
		save    func(p, s string) error
		burst   int
		inPlace bool
	}{{"replaced", replace, 1, false}, {"replaced three times", replace, 3, false}, {"in place", inPlace, 1, true}, {"added to", add, 1, true}, {"in place three times", inPlace, 3, true}} {
		if how.inPlace && !measure {
			continue
		}
		t.Run(how.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			p := filepath.Join(root, "f.js")
			if err := os.WriteFile(p, []byte("agent 0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var gate sync.Mutex // held while the editor writes, and while the agent looks
			var over atomic.Bool
			var written, refused int
			errChanged := errors.New("changed")
			done := make(chan error, 1)
			go func() {
				for k := 1; !over.Load(); k++ {
					b, _ := os.ReadFile(p)
					base := string(b)
					i := strings.LastIndex(base, "agent ")
					if i < 0 || !strings.HasSuffix(base, "\n") {
						continue // the agent is in the middle of writing it
					}
					line, _, _ := strings.Cut(base[i:], "\n")
					text := line + "\neditor " + strconv.Itoa(k) + "\n"
					gate.Lock()
					err := WriteIn(root, "f.js", []byte(text), WriteInOpts{Perm: 0o644, Check: func(dir *os.Root, name string, fi os.FileInfo) error {
						if fi == nil {
							return errChanged
						}
						f, err := dir.Open(name)
						if err != nil {
							return errChanged
						}
						defer f.Close()
						if now, err := io.ReadAll(f); err != nil || string(now) != base {
							return errChanged
						}
						return nil
					}})
					gate.Unlock()
					switch {
					case err == nil:
						written++
					case errors.Is(err, errChanged):
						refused++
					default:
						done <- err
						return
					}
				}
				done <- nil
			}()
			var lost []string
			n := 0
			for i := 0; i < saves; i++ {
				for range how.burst {
					n++
					if err := how.save(p, fmt.Sprintf("agent %d\n", n)); err != nil {
						t.Error(err)
					}
				}
				gate.Lock()
				b, _ := os.ReadFile(p)
				gate.Unlock()
				if !strings.Contains(string(b), fmt.Sprintf("agent %d\n", n)) {
					lost = append(lost, fmt.Sprintf("%d: %q", n, b))
				}
			}
			over.Store(true)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			t.Logf("%d saves, %d of them lost; the editor: %d saved, %d refused", saves, len(lost), written, refused)
			if len(lost) > 0 && !how.inPlace {
				t.Errorf("%d of %d saves lost, the first %s", len(lost), saves, lost[0])
			}
			if left, _ := filepath.Glob(filepath.Join(root, ".*.tmp")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}
