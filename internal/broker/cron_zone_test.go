package broker

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Whose clock a schedule is read on, by its name: as Go finds this machine's.
func TestZoneNameOf(t *testing.T) {
	dir := t.TempDir()
	link := func(name, to string) string {
		db := filepath.Join(dir, "zoneinfo", filepath.FromSlash(to))
		if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(db, []byte("TZif2"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := filepath.Join(dir, name)
		if err := os.Symlink(db, at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	copied := filepath.Join(dir, "copied")
	if err := os.WriteFile(copied, []byte("TZif2"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ local, tz, file, want string }{
		{"Local", "", link("waw", "Europe/Warsaw"), "Europe/Warsaw"},
		{"Local", "", link("posix", "posix/America/New_York"), "America/New_York"},
		{"Local", "", filepath.Join(dir, "none"), "UTC"}, // no file is UTC
		{"Local", "", copied, ""},                        // a copy keeps no name
		{"Local", "", link("odd", "Nowhere/Land"), ""},
		{"Local", "Asia/Tokyo", copied, "Asia/Tokyo"},
		{"Local", ":Asia/Tokyo", copied, "Asia/Tokyo"},
		{"Local", "CET-1CEST", filepath.Join(dir, "waw"), ""}, // a rule, not a name: not the file's
		{"UTC", "", filepath.Join(dir, "waw"), "UTC"},
	} {
		if got := zoneNameOf(c.local, c.tz, c.file); got != c.want {
			t.Errorf("zoneNameOf(%q, %q, %s) = %q, want %q", c.local, c.tz, filepath.Base(c.file), got, c.want)
		}
	}
	if z := cronZone(); z != "" { // this machine's reads the same clock
		loc, err := time.LoadLocation(z)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		_, here := at.Zone()
		if _, there := at.In(loc).Zone(); here != there {
			t.Errorf("cronZone %s is %d s from UTC, this machine %d", z, there, here)
		}
	}
}
