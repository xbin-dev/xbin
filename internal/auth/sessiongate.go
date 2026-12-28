package auth

import "github.com/xbin-dev/xbin/internal/util"

// CanTerminalTileVia is CanTerminalTile for the session API (D74): a
// terminal token passes for its OWN tile while the driving user still holds
// terminal level there (an owner-driven one always); other tiles and every
// other element are refused, as CanTerminalTile refuses them.
func (p Principal) CanTerminalTileVia(path string) bool {
	if util.SealedPath(path) {
		return false // no terminal level on a sealed component (CanTerminalTile)
	}
	if p.Component == "" || p.Via != "terminal" {
		return p.CanTerminalTile(path)
	}
	return path == p.Component && p.PersonTerminalTile(path)
}

// PersonTerminalTile reports, for a terminal token, whether the person whose
// terminal it is has terminal level on path now (the root token's
// everywhere): what a session on several tiles is judged by on each of them
// (term/several.go). It is no pass for the token, which acts on its own tile
// alone. false for every other principal.
func (p Principal) PersonTerminalTile(path string) bool {
	switch {
	case p.Component == "" || p.Via != "terminal" || util.SealedPath(path):
		return false
	case p.UserID == "":
		return true
	case p.Access != nil:
		return p.Access.CanTerminalTile(path)
	}
	return p.User != nil && p.User.CanTerminalTile(path)
}
