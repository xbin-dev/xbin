package util

import (
	"crypto/sha256"
	"encoding/hex"
)

// DirKey names a store kept for a directory that is not a registered tile
// but lies in one — a terminal session's directory (its layer,
// .xbin/term/<key>), a frame's sub-path (its prefs bucket) — as
// CompKey(tile) + "+" + 32 hex digits (128 bits) of SHA-256 of the
// directory's full path. tile is the registered tile path lies in (the
// registry's Resolve), path the directory, both workspace-relative; a
// tile's own stores keep CompKey(tile).
//
// It can't be ground into another's, as CompKey can (32 bits):
//
//   - it is never a CompKey: a CompKey is at most 33 bytes (24 of the path,
//     '-', 8 hex digits), a DirKey at least 43 (a CompKey of 10 or more,
//     '+', 32 hex digits). No byte that is safe in a file name is kept out
//     of a CompKey (a path holds any byte but '/' and NUL), so the shape
//     tells them apart, not the separator alone; '+' is the separator as
//     no new tile path holds one (PlusNameRefusal) and it is plain in a
//     file name, an overlay or a VM drive option, a log line;
//   - two directories never share one: read from the right, its last 33
//     bytes are '+' and the hash of the full path, which differs for any
//     two paths; the prefix names the tile, whose CompKey the claims table
//     gives to that tile alone (internal/registry tilenames.go).
//
// It travels only where the layer or bucket does (the directory names under
// .xbin/term and data/prefs/<user>, a VM terminal's disk inside the layer,
// logs); no socket or cgroup is named after it.
func DirKey(tile, path string) string {
	h := sha256.Sum256([]byte(path))
	return CompKey(tile) + "+" + hex.EncodeToString(h[:16])
}

// dirKeyTail is the length of DirKey's suffix: '+' and 32 hex digits.
const dirKeyTail = 1 + 32

// DirKeyTile is the CompKey of the tile a DirKey names ("", false: key is
// no DirKey's shape — a CompKey, "_root", a view).
func DirKeyTile(key string) (string, bool) {
	i := len(key) - dirKeyTail
	if i < 10 || key[i] != '+' {
		return "", false
	}
	for _, c := range []byte(key[i+1:]) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", false
		}
	}
	return key[:i], true
}
