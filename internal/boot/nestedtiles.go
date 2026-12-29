package boot

import (
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// tileApart reports whether tile, which lies in another tile's directory and
// which p may not read, was set apart from that one: it has an owner of its
// own, or an entry of p's account names it with no access. Any directory
// with an index.html in it is a tile, so one that nobody decided anything
// about is mostly a page or a build's output of the outer tile, which its
// people made there and go on changing. A session on the outer tile asks it
// (term.Manager.TileApart), and what reads that one's files by their path
// (broker/codeapart.go).
func (st *State) tileApart(p auth.Principal, tile string) bool {
	if st.Users == nil {
		return false
	}
	if st.Users.Owner(tile) != "" {
		return true
	}
	u, ok := st.Users.Get(p.UserID)
	return ok && u.Tiles[tile] == users.LevelNone
}
