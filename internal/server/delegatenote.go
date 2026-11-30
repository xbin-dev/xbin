package server

// delegatenote.go — "Deny and tell my agent" (D269; docs/protocol/
// delegation.md §Deny with words): a person denies a request, or rejects a
// proposal, with words for the agent that filed it. The words are the
// person's own, typed in xbin's chrome in their own session: kept with the
// decision (Request.Note, ChangeSet.Note), read by the person and by that
// agent, never by anyone else's; the log says a note was given, never what.

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxNote bounds a denial's words, in bytes (UTF-8): a few sentences about
// what should change, not a document.
const maxNote = 2000

// errNote is the refusal of words that aren't a note.
var errNote = errors.New(`note: what should change, as plain text — at most 2000 bytes, no control characters but line breaks and tabs`)

// noteOf is the note a denial carries: raw trimmed, "" for none. Not text, too
// long, or only blanks given as one: errNote.
func noteOf(raw *string) (string, error) {
	if raw == nil {
		return "", nil
	}
	n := strings.TrimSpace(*raw)
	if n == "" || len(n) > maxNote || !utf8.ValidString(n) {
		return "", errNote
	}
	for _, r := range n {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", errNote
		}
	}
	return n, nil
}
