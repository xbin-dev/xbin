package imports

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// D289 — nothing in this package runs on a clock of its own: the loop
// sleeps until a known instant on a one-shot timer, and every reading of
// the time or timer goes through Clock (clock.go alone touches the host's),
// so the tests drive all of it.
func TestNoTickers(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	sub, _ := filepath.Glob("*/*.go")
	for _, f := range append(files, sub...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		bad := []string{"time.NewTicker", "time.Tick(", "time.Sleep("}
		if f != "clock.go" && !strings.HasPrefix(f, "importstest/") {
			bad = append(bad, "time.Now()", "time.NewTimer", "time.AfterFunc", "time.After(", "time.Since(", "time.Until(")
		}
		for _, w := range bad {
			if strings.Contains(string(b), w) {
				t.Errorf("%s uses %s", f, w)
			}
		}
	}
}
