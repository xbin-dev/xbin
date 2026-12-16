// toolenv_edit.go — how an edit finds its old text, in every mode (D342;
// the sandbox's edit and file_edit share applyEdit, files.go). Exact text
// first, as always — an edit that matched before matches the same way now.
// Only when that finds nothing, in this order:
//
//  1. the file's CRLF line endings read as LF (a model copies what read
//     showed it, without the \r);
//  2. typographic quotes, dashes and spaces read as plain ones (‘’ “” – —
//     and no-break spaces: what a model writes back as ' " - and a space);
//  3. trailing whitespace ignored, line by line.
//
// Each is one-to-one on characters, so the match is a range of the file as
// it is; the new text keeps the file's line endings (CRLF stays CRLF) and
// is put in as given (its indentation too). A loose match must be unique,
// as an exact one must, unless replace_all. On a miss the error says the
// edit looks already applied when the new text is there, or shows the lines
// closest to the old text, numbered as read shows them, so the next try can
// succeed without reading the file again.
package main

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// editResult is a successful edit.
type editResult struct {
	Updated  string
	N        int    // replacements made
	At       int    // where the first one starts in Updated
	Inserted string // the text the first one put there
	How      string // "" for an exact match; else how the old text was found, for the answer
}

// editSpan is a byte range of the file.
type editSpan struct{ start, end int }

// applyEdit replaces oldS in content with newS, refusing to guess: once (it
// must be unique), or every occurrence with all. readTool is the tool the
// model re-reads the file with (file_edit and the sandbox's edit share
// this); path names the file in errors. A refusal still says how many it
// found (N).
func applyEdit(content, oldS, newS string, all bool, path, readTool string) (editResult, error) {
	if n := strings.Count(content, oldS); n > 0 {
		if n > 1 && !all {
			return editResult{N: n}, fmt.Errorf("old_string appears %d times in %s — add surrounding lines to make it unique, or set replace_all", n, path)
		}
		at := strings.Index(content, oldS)
		if all {
			return editResult{Updated: strings.ReplaceAll(content, oldS, newS), N: n, At: at, Inserted: newS}, nil
		}
		return editResult{Updated: strings.Replace(content, oldS, newS, 1), N: n, At: at, Inserted: newS}, nil
	}
	spans, how := findLoose(content, oldS)
	switch {
	case len(spans) == 0:
		return editResult{}, fmt.Errorf("old_string not found in %s%s", path, editMissHint(content, oldS, newS, path, readTool))
	case len(spans) > 1 && !all:
		return editResult{N: len(spans)}, fmt.Errorf("old_string appears %d times in %s (with %s) — add surrounding lines to make it unique, or set replace_all", len(spans), path, how)
	case !all:
		spans = spans[:1]
	}
	repl := strings.ReplaceAll(newS, "\r\n", "\n")
	fileEnding := lineEnding(content, "\n")
	var b strings.Builder
	b.Grow(len(content) + len(spans)*(len(repl)+8))
	res := editResult{N: len(spans), At: -1, How: how}
	prev := 0
	for _, sp := range spans {
		b.WriteString(content[prev:sp.start])
		r := withEnding(repl, content[sp.start:sp.end], fileEnding)
		if res.At < 0 {
			res.At, res.Inserted = b.Len(), r
		}
		b.WriteString(r)
		prev = sp.end
	}
	b.WriteString(content[prev:])
	res.Updated = b.String()
	return res, nil
}

// findLoose finds oldS by the loose rules, in order; how says which found it.
func findLoose(content, oldS string) ([]editSpan, string) {
	view, toContent := lfView(content)
	search := strings.ReplaceAll(oldS, "\r\n", "\n")
	if strings.TrimSpace(search) == "" {
		return nil, ""
	}
	mapped := func(spans []editSpan, back func(int) int) []editSpan {
		for i := range spans {
			spans[i] = editSpan{toContent(back(spans[i].start)), toContent(back(spans[i].end))}
		}
		return spans
	}
	same := func(i int) int { return i }
	if view != content || search != oldS {
		if sp := findAll(view, search); len(sp) > 0 {
			return mapped(sp, same), "the file's CRLF line endings read as LF"
		}
	}
	if nv, back := editPlainView(view); nv != view || editPlain(search) != search {
		if sp := findAll(nv, editPlain(search)); len(sp) > 0 {
			return mapped(sp, back), "typographic quotes, dashes and spaces read as plain ones"
		}
	}
	if sp := lineSpans(view, search); len(sp) > 0 {
		return mapped(sp, same), "trailing whitespace ignored"
	}
	return nil, ""
}

// findAll is every non-overlapping occurrence of sub in s.
func findAll(s, sub string) []editSpan {
	var out []editSpan
	for at := 0; ; {
		k := strings.Index(s[at:], sub)
		if k < 0 {
			return out
		}
		out = append(out, editSpan{at + k, at + k + len(sub)})
		at += k + len(sub)
	}
}

// lfView is s with its CRLFs as LFs, and the way back from an offset in it
// to one in s (a range that takes in a line's end takes in its \r too).
func lfView(s string) (string, func(int) int) {
	if !strings.Contains(s, "\r\n") {
		return s, func(i int) int { return i }
	}
	var removed []int // where, in the view, each dropped \r's \n is
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			removed = append(removed, b.Len())
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), func(v int) int { return v + sort.SearchInts(removed, v) }
}

// editPlainRune is the plain character a typographic one is read as.
func editPlainRune(r rune) (byte, bool) {
	switch r {
	case '‘', '’', '‚', '‛':
		return '\'', true
	case '“', '”', '„', '‟':
		return '"', true
	case '‐', '‑', '‒', '–', '—', '―', '−':
		return '-', true
	case ' ', ' ', ' ', '　':
		return ' ', true
	}
	if r >= ' ' && r <= ' ' {
		return ' ', true
	}
	return 0, false
}

// editPlain is s with its typographic quotes, dashes and spaces plain.
func editPlain(s string) string {
	v, _ := editPlainView(s)
	return v
}

// editPlainView is editPlain, and the way back from an offset in it to one in
// s (each replaced character is one byte here, two or three there).
func editPlainView(s string) (string, func(int) int) {
	type mark struct{ at, delta int } // from at on (in the view), offsets in s are delta more
	var marks []mark
	var b strings.Builder
	delta := 0
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if c, ok := editPlainRune(r); ok && w > 1 {
			if marks == nil {
				b.Grow(len(s))
				b.WriteString(s[:i])
			}
			b.WriteByte(c)
			delta += w - 1
			marks = append(marks, mark{b.Len(), delta})
		} else if marks != nil {
			b.WriteString(s[i : i+w])
		}
		i += w
	}
	if marks == nil {
		return s, func(i int) int { return i }
	}
	return b.String(), func(p int) int {
		k := sort.Search(len(marks), func(i int) bool { return marks[i].at > p })
		if k == 0 {
			return p
		}
		return p + marks[k-1].delta
	}
}

// lineKey is a line as the trailing-whitespace rule compares it.
func lineKey(l string) string {
	return strings.TrimRightFunc(editPlain(l), unicode.IsSpace)
}

// lineSpans finds search line by line, each line compared without its
// trailing whitespace (and plain): the range runs from the first line's
// start to the last one's end — its newline too when search ends in one.
func lineSpans(view, search string) []editSpan {
	trailing := strings.HasSuffix(search, "\n")
	want := strings.Split(search, "\n")
	if trailing {
		want = want[:len(want)-1]
	}
	keys := make([]string, len(want))
	blank := true
	for i, w := range want {
		keys[i] = lineKey(w)
		blank = blank && keys[i] == ""
	}
	if blank {
		return nil // blank lines are everywhere
	}
	type line struct {
		start, end, contentEnd int
		key                    string
		nl                     bool
	}
	var lines []line
	for at := 0; at < len(view); {
		text, end, nl := view[at:], len(view), false
		if k := strings.IndexByte(view[at:], '\n'); k >= 0 {
			text, end, nl = view[at:at+k], at+k+1, true
		}
		ce := at + len(strings.TrimSuffix(text, "\r"))
		lines = append(lines, line{at, end, ce, lineKey(text), nl})
		at = end
	}
	var out []editSpan
	for i := 0; i+len(keys) <= len(lines); i++ {
		ok := true
		for k := range keys {
			if lines[i+k].key != keys[k] {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		last := lines[i+len(keys)-1]
		if trailing && !last.nl {
			continue
		}
		sp := editSpan{lines[i].start, last.contentEnd}
		if trailing {
			sp.end = last.end
		}
		if n := len(out); n > 0 && out[n-1].end > sp.start {
			continue // overlaps the one before
		}
		out = append(out, sp)
	}
	return out
}

// lineEnding is text's usual line ending: \r\n when most of its lines end
// so, \n when most don't, fallback when it has none (or as many of each).
func lineEnding(text, fallback string) string {
	crlf := strings.Count(text, "\r\n")
	lf := strings.Count(text, "\n") - crlf
	switch {
	case crlf == 0 && lf == 0, crlf == lf:
		return fallback
	case crlf > lf:
		return "\r\n"
	}
	return "\n"
}

// withEnding is repl (LF) with the line endings of the region it replaces
// (the file's, when the region has none).
func withEnding(repl, region, fileEnding string) string {
	if !strings.Contains(repl, "\n") || lineEnding(region, fileEnding) != "\r\n" {
		return repl
	}
	return strings.ReplaceAll(repl, "\n", "\r\n")
}

// --- a miss --------------------------------------------------------------------------

const (
	missLines    = 12  // closest lines shown
	missLineMax  = 200 // characters of one
	appliedFloor = 20  // a new text shorter than this is too common to say "already applied"
)

// editMissHint is what follows "old_string not found in <path>".
func editMissHint(content, oldS, newS, path, readTool string) string {
	view, _ := lfView(content)
	repl := strings.ReplaceAll(newS, "\r\n", "\n")
	if len(strings.TrimSpace(repl)) >= appliedFloor && strings.Contains(editPlain(view), editPlain(repl)) {
		return " — but new_string is already in it, so this edit looks already applied (" + readTool + " it to check)"
	}
	closest := closestLines(view, oldS)
	if closest != "" {
		closest = "\nThe closest lines in " + path + ":\n" + closest
	}
	// a near-miss is almost always whitespace: point at it rather than let
	// the model guess
	if squeeze := strings.Join(strings.Fields(oldS), " "); squeeze != "" &&
		strings.Contains(strings.Join(strings.Fields(content), " "), squeeze) {
		return " — the text is present but the whitespace differs; " + readTool + " it and copy exactly" + closest
	}
	if closest != "" {
		return " — " + readTool + " it and copy the text exactly" + closest
	}
	return ""
}

// closestLines are the lines of view closest to oldS, numbered as read
// shows them ("" when none is close): lines vote for where oldS starts when
// they match one of its lines ignoring all whitespace, and at least half of
// its lines must agree. Only the span from the first to the last line that
// matched is shown (at most missLines). A one-line oldS that is part of a
// line shows the lines holding it, whitespace aside.
func closestLines(view, oldS string) string {
	key := func(l string) string { return strings.Join(strings.Fields(editPlain(l)), " ") }
	distinct := func(k string) bool {
		return strings.IndexFunc(k, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
	}
	lines := strings.Split(view, "\n")
	search := strings.Split(strings.TrimSuffix(strings.ReplaceAll(oldS, "\r\n", "\n"), "\n"), "\n")
	pos := map[string][]int{}
	for i, l := range lines {
		if k := key(l); distinct(k) {
			pos[k] = append(pos[k], i)
		}
	}
	votes := map[int]int{}
	wanted := 0
	for off, l := range search {
		k := key(l)
		if !distinct(k) {
			continue
		}
		wanted++
		for _, i := range pos[k] {
			votes[i-off]++
		}
	}
	best, count := 0, 0
	for start, n := range votes {
		if n > count || n == count && start < best {
			best, count = start, n
		}
	}
	var show []int
	if count > 0 && count*2 >= wanted {
		var matched []int
		for off, l := range search {
			k, i := key(l), best+off
			if k != "" && i >= 0 && i < len(lines) && key(lines[i]) == k {
				matched = append(matched, i)
			}
		}
		if len(matched) > 0 {
			for i := matched[0]; i < min(matched[len(matched)-1]+1, matched[0]+missLines); i++ {
				show = append(show, i)
			}
		}
	}
	if len(show) == 0 && len(search) == 1 { // part of a line: the lines that hold it
		if k := key(search[0]); distinct(k) {
			for i, l := range lines {
				if strings.Contains(key(l), k) {
					show = append(show, i)
					if len(show) == 3 {
						break
					}
				}
			}
		}
	}
	var b strings.Builder
	for _, i := range show {
		l := strings.TrimSuffix(lines[i], "\r")
		if utf8.RuneCountInString(l) > missLineMax {
			l = string([]rune(l)[:missLineMax]) + "…"
		}
		fmt.Fprintf(&b, "%6d\t%s\n", i+1, l)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
