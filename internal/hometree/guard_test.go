package hometree

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var removal = regexp.MustCompile(`\b(os\.Remove(All)?|[A-Za-z_.]*\.Remove(All)?|(unix|syscall)\.(Unlink(at)?|Rmdir|Rename(at2?)?)|os\.Rename|os\.Truncate)\(`)

// EVERY REMOVAL OR RENAME IN THIS PACKAGE IS INSIDE THE COPY, and says so
// (`// removes-ok: <why>` on its line or the two above): the copier
// removes what the copy holds and the source does not, its own temporary
// names, and renames a finished entry over its name — in Dst/Name, never
// in the source (D256: xbind never removes anything of a person's).
func TestRemovalsAreTheCopysOwn(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	var bad, ok []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		var prev [2]string
		sc := bufio.NewScanner(f)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			code, _, _ := strings.Cut(line, "//")
			if removal.MatchString(code) {
				at := name + ":" + strconv.Itoa(n) + ": " + strings.TrimSpace(code)
				if strings.Contains(line+prev[0]+prev[1], "removes-ok:") {
					ok = append(ok, at)
				} else {
					bad = append(bad, at)
				}
			}
			prev[1], prev[0] = prev[0], line
		}
		f.Close()
	}
	if len(bad) > 0 {
		t.Fatalf("internal/hometree removes or renames without saying it is the copy's own (`// removes-ok: <why>`):\n  %s", strings.Join(bad, "\n  "))
	}
	if len(ok) < 4 {
		t.Fatalf("found %d removals — did the code move, or the pattern stop matching?", len(ok))
	}
}
