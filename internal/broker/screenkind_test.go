package broker

import "testing"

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
