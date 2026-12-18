package screenlayout

import (
	"fmt"
	"strconv"
	"strings"
)

// The outline: an arrangement as an indented text, what a review draws as
// a line's before and after (beforeText, afterText).
//
//	Side by side:
//	  apps/crm (size 2)
//	  One above the other:
//	    apps/a
//	    apps/b
//
// A phone screen is its cards, one a line with its size; a Document, Fixed
// width or Canvas screen its tiles in reading order. Tiles the
// conversation may not see are a count at the end, never named.

func sizeWords(s float64) string {
	if s == 0 || s == 1 {
		return ""
	}
	return " (size " + strconv.FormatFloat(s, 'f', -1, 64) + ")"
}

// OutlineWeb is a Tiled screen's arrangement as an outline.
func OutlineWeb(n Node) string {
	var b strings.Builder
	var walk func(n Node, ind string)
	walk = func(n Node, ind string) {
		if n.Tile != "" {
			b.WriteString(ind + n.Tile + sizeWords(n.Size) + "\n")
			return
		}
		head := "One above the other"
		if n.Row {
			head = "Side by side"
		}
		b.WriteString(ind + head + sizeWords(n.Size) + ":\n")
		for _, k := range n.Kids {
			walk(k, ind+"  ")
		}
	}
	if n.Tile == "" && len(n.Kids) == 0 {
		return ""
	}
	walk(n, "")
	return strings.TrimSuffix(b.String(), "\n")
}

// OutlineCards is a phone screen's cards as an outline.
func OutlineCards(cards []Card) string {
	lines := make([]string, len(cards))
	for i, c := range cards {
		lines[i] = fmt.Sprintf("%d. %s (%s)", i+1, c.Tile, SizeWords(c))
	}
	return strings.Join(lines, "\n")
}

// OutlineOrder is a Document, Fixed width or Canvas screen's tiles.
func OutlineOrder(paths []string) string { return strings.Join(paths, "\n") }

// WithKept adds the count of tiles the conversation may not see to an
// outline.
func WithKept(text string, kept int) string {
	if kept == 0 {
		return text
	}
	w := fmt.Sprintf("and %d more tiles your agent can't see, kept as they are", kept)
	if kept == 1 {
		w = "and 1 more tile your agent can't see, kept as it is"
	}
	if text == "" {
		return w
	}
	return text + "\n" + w
}

// Count is "3 tiles", "1 tile" — or cards.
func Count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// ModeWords is how a review names a mode.
func ModeWords(mode string) string {
	switch mode {
	case ModeTiled:
		return "Tiled"
	case ModeDoc:
		return "Document"
	case ModeFixed:
		return "Fixed width"
	case ModeMobile:
		return "Phone"
	}
	return "Canvas"
}
