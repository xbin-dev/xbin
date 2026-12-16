package broker

import (
	"strings"
	"unicode/utf8"
)

// Mobile screens and screen icons (D348). A mobile screen is a screen of
// the xbin app's: a person's own lives in their layout pref with mode
// "mobile" (and parked, so a shell that doesn't know the mode keeps it and
// shows it nowhere); an org's is an org screen with mode "mobile", which
// GET /screens returns in orgMobile — never in org, the list every shell
// and app before it draws. Every screen, web or mobile, personal or org,
// may carry an icon: one emoji.

// ScreenModeMobile is the mode of the xbin app's own screens.
const ScreenModeMobile = "mobile"

// screenKindChangeAllowed reports whether an org screen may move from mode
// from to mode to. A web screen never becomes a mobile one or back: a
// mobile screen is made new (the "mobile copy"), so a web screen never
// vanishes from every shell's tab bar, nor a phone's screen from the app.
// The one place to change if the owner prefers converting in place.
func screenKindChangeAllowed(from, to string) bool {
	return (from == ScreenModeMobile) == (to == ScreenModeMobile)
}

// screenIconMax is the most bytes a screen icon takes: room for a flag
// with tags or a family's joined emoji, not for text.
const screenIconMax = 32

// ValidScreenIcon reports whether s is one emoji: a pictograph with its
// presentation selector, skin tone, tags and joined pictographs, a flag (two
// regional indicators), or a keycap — at most screenIconMax bytes. The
// shell (shell/modes.js screenIcon) and the app apply the same rule to a
// person's own screens; xbind applies it to org screens.
func ValidScreenIcon(s string) bool {
	if s == "" || len(s) > screenIconMax || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	rs := []rune(s)
	// a flag: two regional indicators
	if len(rs) == 2 && isRegionalIndicator(rs[0]) && isRegionalIndicator(rs[1]) {
		return true
	}
	// a keycap: [0-9#*] FE0F? 20E3
	if (rs[0] >= '0' && rs[0] <= '9' || rs[0] == '#' || rs[0] == '*') && len(rs) >= 2 {
		i := 1
		if rs[i] == 0xFE0F {
			i++
		}
		return i == len(rs)-1 && rs[i] == 0x20E3
	}
	i := 0
	for {
		if i >= len(rs) || !isPictographic(rs[i]) {
			return false
		}
		i++
		if i < len(rs) && (rs[i] == 0xFE0F || rs[i] == 0xFE0E) {
			i++
		}
		if i < len(rs) && rs[i] >= 0x1F3FB && rs[i] <= 0x1F3FF { // a skin tone
			i++
		}
		if i < len(rs) && rs[i] >= 0xE0020 && rs[i] <= 0xE007E { // tags (a subdivision flag)
			for i < len(rs) && rs[i] >= 0xE0020 && rs[i] <= 0xE007E {
				i++
			}
			if i >= len(rs) || rs[i] != 0xE007F {
				return false
			}
			i++
		}
		if i == len(rs) {
			return true
		}
		if rs[i] != 0x200D { // only a joiner may follow
			return false
		}
		i++
	}
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// isPictographic is Unicode's Extended_Pictographic, as ranges (the blocks
// emoji come from; text symbols like letters and digits are outside).
func isPictographic(r rune) bool {
	switch {
	case r == 0x00A9, r == 0x00AE, r == 0x203C, r == 0x2049, r == 0x2122, r == 0x2139,
		r >= 0x2194 && r <= 0x2199, r >= 0x21A9 && r <= 0x21AA, r >= 0x231A && r <= 0x231B,
		r == 0x2328, r == 0x2388, r == 0x23CF, r >= 0x23E9 && r <= 0x23F3, r >= 0x23F8 && r <= 0x23FA,
		r == 0x24C2, r >= 0x25AA && r <= 0x25AB, r == 0x25B6, r == 0x25C0, r >= 0x25FB && r <= 0x25FE,
		r >= 0x2600 && r <= 0x27BF, r >= 0x2934 && r <= 0x2935, r >= 0x2B05 && r <= 0x2B07,
		r >= 0x2B1B && r <= 0x2B1C, r == 0x2B50, r == 0x2B55, r == 0x3030, r == 0x303D,
		r == 0x3297, r == 0x3299, r >= 0x1F000 && r <= 0x1F0FF, r >= 0x1F10D && r <= 0x1F10F,
		r == 0x1F12F, r >= 0x1F16C && r <= 0x1F171, r >= 0x1F17E && r <= 0x1F17F, r == 0x1F18E,
		r >= 0x1F191 && r <= 0x1F19A, r >= 0x1F1AD && r <= 0x1F1E5, r >= 0x1F201 && r <= 0x1F20F,
		r == 0x1F21A, r == 0x1F22F, r >= 0x1F232 && r <= 0x1F23A, r >= 0x1F23C && r <= 0x1F23F,
		r >= 0x1F249 && r <= 0x1F3FA, r >= 0x1F400 && r <= 0x1F53D, r >= 0x1F546 && r <= 0x1F64F,
		r >= 0x1F680 && r <= 0x1F6FF, r >= 0x1F774 && r <= 0x1F77F, r >= 0x1F7D5 && r <= 0x1F7FF,
		r >= 0x1F80C && r <= 0x1F80F, r >= 0x1F848 && r <= 0x1F84F, r >= 0x1F85A && r <= 0x1F85F,
		r >= 0x1F888 && r <= 0x1F88F, r >= 0x1F8AE && r <= 0x1F8FF, r >= 0x1F90C && r <= 0x1F93A,
		r >= 0x1F93C && r <= 0x1F945, r >= 0x1F947 && r <= 0x1FAFF, r >= 0x1FC00 && r <= 0x1FFFD:
		return true
	}
	return false
}
