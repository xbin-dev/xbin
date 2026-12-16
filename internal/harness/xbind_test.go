package harness

import (
	"errors"
	"path/filepath"
	"testing"
)

// covers D342 — xbin Agent in the coding agents' versions: one row, first,
// whose version is xbind's own (part of xbin: no update, no release, no
// built-in to go back to), shown as the workspace's bound says, available
// or not; GET /agent/providers' version is xbind's; Update and Use refuse it.
func TestXbinAgentRow(t *testing.T) {
	shown := true
	for _, iso := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "h")
		s := New(Config{Dir: dir, Rootfs: t.TempDir(), Bx: "/x/bx", Isolated: iso, Xbind: "0.3.99", Shown: func(id string) bool { return id != "xbin" || shown }})
		for _, sh := range []bool{true, false} {
			shown = sh
			v := s.View()
			x := v.Harnesses[0]
			if x.ID != "xbin" || x.Name != "xbin Agent" || x.PartOf != PartOfXbin || x.Shown != sh || x.State != "idle" || x.Update || x.UpdateScope != "" || x.OlderImages != 0 {
				t.Fatalf("isolated %v shown %v: %+v", iso, sh, x)
			}
			if a := x.Active; a.Source != SourceXbind || a.Release != "" || len(a.Packages) != 1 || a.Packages[0] != (PkgVer{Name: "xbind", Version: "0.3.99"}) {
				t.Fatalf("its version: %+v", a)
			}
			if len(x.Releases) != 0 || len(x.Latest.Packages) != 0 || x.Latest.Error != "" {
				t.Fatalf("releases or a latest: %+v", x)
			}
			for _, h := range v.Harnesses[1:] {
				if h.PartOf != "" {
					t.Errorf("%s is part of xbin", h.ID)
				}
			}
		}
		if got := s.Version("xbin"); got != "0.3.99" {
			t.Errorf("its version for the launchers: %q", got)
		}
		if err := s.Update("xbin"); !errors.Is(err, ErrPartOfXbin) {
			t.Errorf("update: %v", err)
		}
		if err := s.Use("xbin", "builtin"); !errors.Is(err, ErrPartOfXbin) {
			t.Errorf("use: %v", err)
		}
	}
	var none *Service
	if none.Version("xbin") != "" {
		t.Error("no store: a version")
	}
}
