package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// S7 (the confirm review of 40efdace): bx's host-side check reads the
// table as xbind writes it — v2, paths (base64 for those that aren't
// UTF-8), keys recomputed — so bx new and bx logs refuse a path whose
// storage name is another's.
func TestHostNameHolderReadsTheV2Table(t *testing.T) {
	ws := t.TempDir()
	raw := "apps/\xff\xfe-customer-support-desk"
	table := `{"v":2,"tiles":["apps/customer-support-desk"],"tilesRaw":["` + base64.StdEncoding.EncodeToString([]byte(raw)) + `"],` +
		`"layers":["apps/customer-support-desk/src"],"contested":["apps/a-contested-tile-name-x","apps/a-contested-tile-name-y"],"scopes":[]}`
	if err := os.MkdirAll(filepath.Join(ws, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "data", "tile-names.json"), []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		comp, holder string
		other        bool
	}{
		{"apps/customer-support-desk", "apps/customer-support-desk", false},
		{"apps/customer-support-depad2s1fu", "apps/customer-support-desk", true},             // ground to the tile's
		{"apps/customer-support-desk-notes/2e0h12j", "apps/customer-support-desk/src", true}, // ground to a directory's layer
		{"apps/a-contested-tile-name-x", "the paths contesting it", true},                    //
		{raw, raw, false},        //
		{"apps/free", "", false}, //
	} {
		if h, other := hostNameHolder(ws, c.comp); h != c.holder || other != c.other {
			t.Errorf("%q: %q %v, want %q %v", c.comp, h, other, c.holder, c.other)
		}
	}
}
