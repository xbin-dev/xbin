package tileicon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSmokeDir makes an icon of every icon.svg/png-like file a glob names
// and prints how each went: XBIN_ICON_SMOKE='/path/*/icons/*.svg' go test
// -run TestSmokeDir -v ./internal/tileicon/. Skipped without it.
func TestSmokeDir(t *testing.T) {
	glob := os.Getenv("XBIN_ICON_SMOKE")
	if glob == "" {
		t.Skip("XBIN_ICON_SMOKE unset")
	}
	files, err := filepath.Glob(glob)
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(shared)
	var ok, bad int
	var total time.Duration
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := SVGName
		if filepath.Ext(f) == ".png" {
			name = PNGName
		}
		st, _ := examineBytes(name, data)
		if !st.Has() {
			bad++
			t.Logf("NO   %s: %s", f, st.Problem)
			continue
		}
		start := time.Now()
		icon, p, _ := s.make(name, data, Day)
		took := time.Since(start)
		if p != nil {
			bad++
			t.Logf("NO   %s: %s (%v)", f, p.Msg, took)
			continue
		}
		ok++
		total += took
		notes := ""
		for _, f := range st.Findings {
			notes += " [" + f.Level + " " + f.Rule + "]"
		}
		t.Logf("OK   %s: %v, %d bytes at 512%s", f, took.Round(time.Millisecond/10), len(icon.PNG[512]), notes)
	}
	t.Logf("%d files: %d made, %d refused; %v making them", len(files), ok, bad, total.Round(time.Millisecond))
}
