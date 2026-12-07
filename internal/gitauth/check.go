package gitauth

// check.go — what the store reads back is checked again (the review of
// 2026-12-07). The files are xbind's own, 0600, in a directory no sandbox
// mounts; but a copy of data/ can be restored, a disk can damage a file,
// and an admin can edit one by hand — and what is in them reaches git's
// credential helper (whose output git reads line by line: a user name with
// a newline would name another host) and ssh (a known_hosts line with a
// marker trusts a certificate authority for every host). So every entry is
// held to the bounds it was made under before anything of it is used; one
// that fails is listed as broken and never handed out, and so is a secret
// that isn't one xbind kept.

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// The metadata file's bound, and what keeps it within. A sign-in is at
// most maxEntryBytes as the file writes it — its host's keys are its
// bulk, and a host that presents more or larger keys than that holds is
// refused when the sign-in is made — and the file holds at most MaxEntries
// sign-ins, so it is at most 500 × 32 KiB = 16 000 KiB and its wrapper
// (`{"v": 1, "signins": [...]}`, a few dozen bytes), under the 16 MiB =
// 16 384 KiB a read takes (maxFile): no make can push the file past what
// the next read accepts, which would stop every private import
// (TestTheFileStaysWithinItsBound). A sign-in is 1–6 KiB in practice.
const (
	MaxEntries    = 500
	maxEntryBytes = 32 << 10
	maxFile       = 16 << 20
)

var idForm = regexp.MustCompile(`^sg_[0-9a-f]{12}$`)

// broken says why e isn't an entry the store would have written — a
// sentence — or "".
func (e entry) broken() string {
	bad := func(what string) string {
		return "its record " + what + ", so it isn't used: it was changed outside xbind, or is damaged. Remove it and make it again."
	}
	switch {
	case !idForm.MatchString(e.ID):
		return bad("has an id xbind doesn't make")
	case e.Kind != gitsrc.KindToken && e.Kind != gitsrc.KindSSH:
		return bad("names a kind of sign-in xbind doesn't have")
	case e.Scope == ScopeTile && (e.Tile == "" || !plainText(e.Tile, 1024)),
		(e.Scope == ScopeWorkspace || e.Scope == ScopeDraft) && e.Tile != "",
		e.Scope != ScopeTile && e.Scope != ScopeWorkspace && e.Scope != ScopeDraft:
		return bad("names a scope or a tile it can't have")
	case e.Maker == "" || !plainText(e.Maker, 256):
		return bad("names no maker xbind writes")
	case e.CreatedAt < 0 || e.LastUsedAt < 0 || e.ExpiresAt < 0 || e.CheckedAt < 0:
		return bad("holds a time that isn't one")
	}
	if h, err := NormHost(e.Kind, e.Host); err != nil || h != e.Host {
		return bad("names its host in a form xbind doesn't write")
	}
	if p, err := CleanPrefix(e.Prefix); err != nil || p != e.Prefix {
		return bad("names a path prefix xbind doesn't write")
	}
	if e.Kind == gitsrc.KindToken {
		if u, err := CleanUsername(e.Username); err != nil || u != e.Username {
			return bad("names a user name a token's can't be")
		}
		if e.KeyType != "" || e.PublicKey != "" || e.Fingerprint != "" || e.Why != "" || len(e.HostKeys) > 0 || e.KnownHosts != "" || e.CanBePostQuantum {
			return bad("holds an ssh key's fields on a token")
		}
	} else {
		switch {
		case e.Username != "":
			return bad("holds a user name on an ssh key")
		case e.KeyType != gitsrc.KeyPQ && e.KeyType != gitsrc.KeyRSA, !gitsrc.PublicKeyOK(e.PublicKey, e.KeyType):
			return bad("holds a public key xbind doesn't make")
		case !plainText(e.Fingerprint, 128), !plainText(e.Why, 1024), len(e.HostKeys) > 16:
			return bad("holds a key's words that aren't xbind's")
		case !gitsrc.TrustedKnownHosts([]byte(e.KnownHosts), e.Host):
			return bad("trusts host keys in a form xbind doesn't write")
		}
		for _, k := range e.HostKeys {
			if !plainText(k.Type, 64) || !plainText(k.Fingerprint, 128) {
				return bad("holds a host key's words that aren't xbind's")
			}
		}
	}
	if entryBytes(e) > maxEntryBytes {
		return bad("is larger than a sign-in may be")
	}
	return ""
}

// entryBytes is what e takes in the file (its indentation there included).
func entryBytes(e entry) int {
	b, err := json.MarshalIndent(e, "    ", "  ")
	if err != nil {
		return maxEntryBytes + 1
	}
	return len(b) + 8
}

// plainText: at most n bytes of UTF-8, no control character.
func plainText(s string, n int) bool {
	return len(s) <= n && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// secretOK reports whether secret is one the store keeps for a sign-in of
// kind: a token as CleanToken leaves it; a private key in OpenSSH's own
// file format, as ssh-keygen writes it.
func secretOK(kind, secret string) bool {
	if kind == gitsrc.KindToken {
		t, err := CleanToken([]byte(secret))
		ok := err == nil && string(t) == secret
		clear(t)
		return ok
	}
	return len(secret) <= 64<<10 && strings.HasPrefix(secret, "-----BEGIN OPENSSH PRIVATE KEY-----\n") &&
		strings.HasSuffix(secret, "-----END OPENSSH PRIVATE KEY-----\n") && !strings.ContainsRune(secret, 0)
}

// lostWords is a lost sign-in's sentence.
const lostWords = "its secret was lost when the workspace vault was set up again: remove it and make it again"
