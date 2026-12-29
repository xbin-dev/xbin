//go:build linux

package savefile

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
)

// An editor saves a file over what it has just read, and at any moment of
// that write an agent saves the same file: replacing it, as an edit tool
// does, once or three times in a row. When both are done the file must hold
// what the agent saved last, or an editor's text made from that.
//
// XBIN_STRESS_SAVES=20000 makes it a measurement, of saves made in place too
// (a shell's > and >>). Those aren't held to none lost: a program that found
// the file before the exchange and comes to open it only after the old one
// was removed writes in a file without a name. What a program does in any
// other moment is TestWriteAgainstAnotherSave's.
func TestWriteLosesNoSave(t *testing.T) {
	saves, measure := 100, false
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
			p := filepath.Join(t.TempDir(), "f.js")
			if err := replace(p, "agent 0\n"); err != nil {
				t.Fatal(err)
			}
			var lost []string
			var written, refused, n int
			took := time.Millisecond // about as long as an editor's write takes
			for i := range saves {
				was, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				at := strings.LastIndex(string(was), "agent ")
				line, _, _ := strings.Cut(string(was[at:]), "\n")
				start, wait, done := time.Now(), rand.N(took), make(chan struct{})
				go func() {
					defer close(done)
					for time.Since(start) < wait { // (a sleep is far too coarse)
					}
					for range how.burst {
						n++
						if err := how.save(p, fmt.Sprintf("agent %d\n", n)); err != nil {
							t.Error(err)
						}
					}
				}()
				_, err = Write(p, strings.NewReader(line+"\neditor "+strconv.Itoa(i)+"\n"), Options{Check: Still(was)})
				switch {
				case err == nil:
					written++
				case errors.Is(err, ErrChanged):
					refused++
				default:
					t.Error(err)
				}
				took = max(time.Since(start), took*9/10)
				<-done
				if b, _ := os.ReadFile(p); !strings.Contains(string(b), fmt.Sprintf("agent %d\n", n)) {
					lost = append(lost, fmt.Sprintf("%d: %q", n, b))
				}
			}
			t.Logf("%d saves, %d of them lost; the editor: %d saved, %d refused", saves, len(lost), written, refused)
			if len(lost) > 0 && !how.inPlace {
				t.Errorf("%d of %d saves lost, the first %s", len(lost), saves, lost[0])
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".*")); len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}
