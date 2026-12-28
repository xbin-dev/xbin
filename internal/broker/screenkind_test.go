package broker

import (
	"os"
	"strings"
	"testing"
)

// covers D348 — a screen icon is one emoji: pictographs with their
// selectors, skin tones, tags and joins, flags, keycaps; never text, two
// emoji, spaces or more than 32 bytes.
func TestValidScreenIcon(t *testing.T) {
	for _, ok := range []string{"🚦", "📦", "☀️", "☀", "👍🏽", "🧑‍💻", "👩🏽‍💻", "🏳️‍🌈", "🇵🇱", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "1️⃣", "#⃣", "❤️", "👨‍👩‍👧"} {
		if !ValidScreenIcon(ok) {
			t.Errorf("%q (% x) refused", ok, ok)
		}
	}
	for _, bad := range []string{"", "a", "ab", "Ops", "1", "🚦🚦", " 🚦", "🚦 ", "🚦a", "‍🚦", "🚦‍", "🇵", "🇵🇱🇵", "👨‍👩‍👧‍👦👨‍👩‍👧‍👦", "\x00", "🏴󠁧󠁢", "\xff", "<b>"} {
		if ValidScreenIcon(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// covers D348 — every emoji the picker offers (/vendor/bx-emoji.js, its list
// web/vendor/emoji-data.js) may be a screen's icon: a line of the list is a
// subgroup, its entries "<emoji> <name>;<keywords>" between "|".
func TestValidScreenIconPicker(t *testing.T) {
	data, err := os.ReadFile("../../web/vendor/emoji-data.js")
	if err != nil {
		t.Fatal(err)
	}
	_, list, ok := strings.Cut(string(data), "export const GROUPS = [\n")
	if !ok {
		t.Fatal("emoji-data.js has no GROUPS")
	}
	n := 0
	for _, line := range strings.Split(list, "\n") {
		if _, text, ok := strings.Cut(line, ", `"); ok { // a group's first line: ['key', 'label', 'rep', `…
			line = text
		}
		for _, entry := range strings.Split(line, "|") {
			e, _, ok := strings.Cut(entry, " ")
			if !ok {
				continue // the closing lines
			}
			n++
			if !ValidScreenIcon(e) {
				t.Errorf("%q (% x) refused: %s", e, e, entry)
			}
		}
	}
	if n < 1800 {
		t.Fatalf("read %d emoji of the list: did its format change?", n)
	}
}

// covers D348 — a web screen never becomes a mobile one, nor back; web
// modes switch freely.
func TestScreenKindChange(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{{"", "fixed", true}, {"tiled", "", true}, {"", "mobile", false}, {"mobile", "doc", false}, {"mobile", "mobile", true}} {
		if screenKindChangeAllowed(tc.from, tc.to) != tc.ok {
			t.Errorf("%q → %q: want %v", tc.from, tc.to, tc.ok)
		}
	}
}
