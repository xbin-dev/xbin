package server

// picturelink.go — GET /api/xbin/push/picture/<token> (D438,
// docs/protocol/notifications.md §Pictures): the one picture of a
// notification a phone's extension, which has no session, may fetch. The
// token is the whole credential and the only thing a caller says; the push
// plane answers (internal/push picture.go APIPicture). Here: it is reached
// without signing in, by anyone, and reaches nothing else.
//
// Every GET below the prefix is this handler's, whatever follows it and
// whatever credential comes with it: a token that is malformed gets the
// answer of one that is unknown, and no principal is looked for, so nothing
// about a caller's session is touched or told. The path is kept out of
// xbind's request log (redactAssetToken).

import (
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tileicon"
)

const pictureLinkPrefix = "/api/xbin/push/picture/"

// servePictureLink answers r when it is a picture link's; false: it isn't.
func (s *Server) servePictureLink(w http.ResponseWriter, r *http.Request) bool {
	token, ok := strings.CutPrefix(r.URL.Path, pictureLinkPrefix)
	if !ok || r.Method != http.MethodGet || s.PictureLink == nil {
		return false
	}
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{}))
	r.SetPathValue("token", token)
	s.PictureLink(w, r)
	return true
}

// PushIcon is tile's icon as a push carries it (tileicon's Small): its own,
// or the letter plate the shell shows for it; nil for no tile, or one that
// can't be made small enough.
func (s *Server) PushIcon(tile string) []byte {
	c, ok := s.Reg.Component(tile)
	if !ok {
		return nil
	}
	if key, src, ok := s.iconSourceOf(c); ok {
		if icon, _ := s.tileIcons().Make(key, src, tileicon.Day); icon != nil {
			return icon.Small()
		}
	}
	if icon, _, _ := s.tileIcons().Fallback(iconTitle(c), tileicon.Day); icon != nil {
		return icon.Small()
	}
	return nil
}
