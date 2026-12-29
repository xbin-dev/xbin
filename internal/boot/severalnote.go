package boot

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agenttools"
)

// severalnote.go — what a coding agent in a session on several tiles is
// told of them, in the instructions of xbind's tool server: the one road
// that reaches every one of them. It is the same text for the same tiles
// (a client's cache holds it, and a resumed conversation isn't told again),
// what matters first and the list last: Claude Code keeps the beginning
// alone, and the list says itself where it stops.

// noteRoom is what a session's instructions may be up to the end of the list:
// for Claude Code what every version of it keeps (rulesNote), for the others
// enough for the fifty tiles a session may have.
func noteRoom(s agenttools.Session) int {
	if s.Provider == "claude" {
		return 2048
	}
	return 12 << 10
}

// maxCallsNamed is how many of the tiles one calls its line names.
const maxCallsNamed = 6

// severalNote says what a session on several tiles is.
func (st *State) severalNote(s agenttools.Session) string {
	if len(s.Tiles) < 2 {
		return ""
	}
	other := s.Tiles[1]
	at := filepath.Join(st.WS, filepath.FromSlash(other))
	var b strings.Builder
	fmt.Fprintf(&b, "You work on %d tiles at once in this session and can change all of them; they are listed below. ", len(s.Tiles))
	b.WriteString("When your turn ends, every tile you changed is built and they go live together, by themselves. ")
	// (a build in between is live for the people who use the tiles)
	b.WriteString("tile_build does the same at once: write the whole change first, in every tile and its pages, then call it. ")
	// (as in one tile, but until the last of them is up: AGENTS.md, Blue/green swap)
	b.WriteString("The new versions start while the old ones still answer, on the same data: a migration leaves every table and column they read in place. A column that changes its type is a new column beside the old one, never a new table. ")
	fmt.Fprintf(&b, "Each is a git repository of its own. Name files by their whole path (%s/…), never relative to a directory. ", at)
	b.WriteString("What a tile's own AGENTS.md says holds in that tile: read it before you change that tile. ")
	b.WriteString("Before your turn ends, call tile_build without a tile: it builds all you changed and says what doesn't compile.")
	if s.API {
		fmt.Fprintf(&b, " In a shell, `bx` acts as the tile whose directory you stand in, or as the one you name (`bx -t %s status`); `bx token %s` prints that tile's token, for curl; `bx preview '%s?id=7' --text` says what its page shows at such a link.", other, other, other)
	}
	return b.String()
}

// severalList names the tiles of a session on several: the directory, what
// people call it, its own AGENTS.md where the agent wasn't given it, and
// which of the others it calls. Where that doesn't fit, the tiles alone, and
// where those don't, how many are left out and where they are named.
func (st *State) severalList(s agenttools.Session) string {
	if len(s.Tiles) < 2 {
		return ""
	}
	// what comes before it: what the server is (Registry.Instructions), the
	// note above and rulesNote
	room := noteRoom(s) - 320 - len(st.severalNote(s)) - len(st.rulesNote(s))
	calls := st.callsAmong(s.Tiles)
	given := !s.AtHome && docsOf(s) != "" // the first one's own rules
	long, short := "The tiles:", fmt.Sprintf("The tiles, each in %s/<tile>; * has an AGENTS.md:", st.WS)
	lines := make([]string, 0, len(s.Tiles))
	for i, t := range s.Tiles {
		l := "\n- " + filepath.Join(st.WS, filepath.FromSlash(t))
		if title := st.titleOf(t); title != "" {
			l += " (" + title + ")"
		}
		mark := ""
		if f := st.ownRules(t); f != "" && (i > 0 || !given) {
			l += ", read " + f + " first"
			mark = "*"
		}
		calling := ""
		if c := calls[t]; len(c) > maxCallsNamed+1 {
			calling = fmt.Sprintf(", calls %s and %d more", strings.Join(c[:maxCallsNamed], ", "), len(c)-maxCallsNamed)
		} else if len(c) > 0 {
			calling = ", calls " + strings.Join(c, ", ")
		}
		long += l + calling
		lines = append(lines, "\n- "+t+mark+calling)
	}
	if len(long) <= room {
		return long
	}
	const more = "\n- and %d more: tile_status names all of them"
	for i, l := range lines {
		rest := 0
		if i+1 < len(lines) {
			rest = len(more)
		}
		if len(short)+len(l)+rest > room {
			return short + fmt.Sprintf(more, len(lines)-i)
		}
		short += l
	}
	return short
}

// titleOf is what people call a tile; "" when it has no title.
func (st *State) titleOf(tile string) string {
	if st.Reg == nil {
		return ""
	}
	c, ok := st.Reg.Component(tile)
	if !ok {
		return ""
	}
	title := c.Manifest.DisplayTitle()
	if utf8.RuneCountInString(title) > 40 {
		title = string([]rune(title)[:40]) + "…"
	}
	return title
}

// callsAmong is which of tiles each of them calls: its grants and its bound
// slots, as the broker has them now.
func (st *State) callsAmong(tiles []string) map[string][]string {
	out := map[string][]string{}
	if st.Broker == nil {
		return out
	}
	for _, t := range tiles {
		for _, e := range st.Broker.EdgesOf(t) {
			for _, to := range strings.Split(e.To, ", ") {
				to, _, _ = strings.Cut(to, "#")
				if to != t && slices.Contains(tiles, to) && !slices.Contains(out[t], to) {
					out[t] = append(out[t], to)
				}
			}
		}
		slices.Sort(out[t])
	}
	return out
}
