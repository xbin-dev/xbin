package server

// tileicon.go — tile icons (D368, internal/tileicon): a tile's icon.svg or
// icon.png, which xbind checks, draws in its WebAssembly sandbox or
// decodes, and serves as PNGs of its own making.
//
//	GET /tile-icon?tile=<t>&size=<px>[&ground=day|night][&v=<tag>]   the PNG
//	GET /tile-icon/check?tile=<t>                                     what xbind makes of it (bx icon)
//
// and iconImage on /components rows: the icon's content tag, absent when
// the tile has none, so a client asks only when there is one.
//
// Who may: whoever sees the tile's row in /components — the same rule
// (listable), so the icon tells nobody anything the listing doesn't.
// Anyone else, and a tile that doesn't exist, get the same 404 before
// anything of the tile is looked at: no file is opened, no cache read.
//
// The files are the primary's — what the tile's pages serve (the
// checkpoint while it is pinned, an imported tile's version, a sealed
// component's release bytes) — opened as the /c/ plane opens them:
// beneath the tile, never through a link that leaves it, never a FIFO.

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tileicon"
)

// iconService is the server's tile icon state: made on first use.
type iconService struct {
	once sync.Once
	svc  *tileicon.Service
}

func (s *Server) tileIcons() *tileicon.Service {
	s.icons.once.Do(func() { s.icons.svc = tileicon.NewService(nil) })
	return s.icons.svc
}

func (s *Server) registerTileIconAPI() {
	s.RegisterAPI("GET /tile-icon", s.apiTileIcon)
	s.RegisterAPI("GET /tile-icon/check", s.apiTileIconCheck)
}

// listable is the rule /components lists a tile by: chrome to everyone;
// otherwise a caller who may read the tile, or an element holding a code
// grant on it — and for a person's workspace agent, not a tile its
// person's organisation keeps out of the conversation.
func (s *Server) listable(p auth.Principal, c *registry.Component) bool {
	if isChrome(c.Path) {
		return true
	}
	if !p.CanReadTile(c.Path) && !s.codeGranted(p, c.Path) {
		return false
	}
	return !s.delegateHides(p, c.Path)
}

// iconFiles opens a tile's icon files as its primary serves them.
type iconFiles struct {
	s      *Server
	owner  string
	root   string
	pinned bool
}

func (o iconFiles) Open(name string) (io.ReadCloser, fs.FileInfo, error) {
	cleaned := path.Join(o.owner, name)
	var f *os.File
	var fi os.FileInfo
	var err error
	if o.pinned {
		f, fi, err = o.s.openPinned(o.root, o.owner, cleaned)
	} else {
		f, fi, err = o.s.openStrict(o.owner, cleaned)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil, fs.ErrNotExist
	case errors.Is(err, fsutil.ErrEscapes):
		return nil, nil, tileicon.ErrEscapes
	case errors.Is(err, fsutil.ErrNotRegular):
		return nil, nil, tileicon.ErrNotRegular
	case err != nil:
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, tileicon.ErrNotRegular
	}
	return f, fi, nil
}

// iconSourceOf is where c's icon is read from and what its state is kept
// under: the primary's code root and the tile's save generation (the
// watcher bumps it on a write in the tile). false: c has no code to serve.
func (s *Server) iconSourceOf(c *registry.Component) (tileicon.Key, tileicon.Source, bool) {
	root, pinned, ok := s.codeRoot(c, "")
	if !ok {
		return tileicon.Key{}, nil, false
	}
	key := tileicon.Key{Tile: c.Path, Root: root, Gen: s.Reg.SaveGen(c.Path)}
	return key, iconFiles{s: s, owner: c.Path, root: root, pinned: pinned}, true
}

// iconTag is c's /components iconImage: its icon's tag when it has a
// usable one, as far as checking it without drawing it tells (a draw that
// fails later is remembered, and the tag leaves the row).
func (s *Server) iconTag(c *registry.Component) string {
	key, src, ok := s.iconSourceOf(c)
	if !ok {
		return ""
	}
	return s.tileIcons().Lookup(key, src).Tag
}

// TileIconBrief is /tile-status's icon: {file, tag?, problem?}, nil when
// the tile has no icon file (or isn't a tile).
func (s *Server) TileIconBrief(tile string) any {
	c, ok := s.Reg.Component(tile)
	if !ok {
		return nil
	}
	key, src, ok := s.iconSourceOf(c)
	if !ok {
		return nil
	}
	st := s.tileIcons().Lookup(key, src)
	if st.File == "" {
		return nil
	}
	out := map[string]string{"file": st.File}
	if st.Tag != "" {
		out["tag"] = st.Tag
	}
	if st.Problem != "" {
		out["problem"] = st.Problem
	}
	return out
}

// iconTile is the tile ?tile= names when the caller may see it; false
// answers the caller exactly as for a tile that doesn't exist.
func (s *Server) iconTile(r *http.Request) (*registry.Component, bool) {
	t := r.URL.Query().Get("tile")
	c, ok := s.Reg.Component(t)
	if !ok || c.Path != t || !s.listable(auth.PrincipalOf(r), c) {
		return nil, false
	}
	return c, true
}

const iconDocs = "/docs/protocol/tiles.md#tile-icons"

func noSuchTile(w http.ResponseWriter) { WriteError(w, http.StatusNotFound, "no such tile", iconDocs) }

// noIcon is the words for a tile without a usable icon.
func noIcon(tile string, st tileicon.State) string {
	if st.File == "" {
		return tile + " has no icon: put an icon.svg or icon.png at its root"
	}
	return "no icon: " + st.Problem
}

// apiTileIcon — GET /tile-icon?tile=&size=[&ground=][&v=]: the tile's
// icon at one of tileicon.Sizes, as a PNG xbind encoded. With v= naming
// the icon's current tag the answer is immutable (the URL changes with the
// icon); otherwise it is revalidated (ETag).
func (s *Server) apiTileIcon(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	size, err := strconv.Atoi(q.Get("size"))
	if err != nil || !tileicon.SizeOK(size) {
		WriteError(w, http.StatusBadRequest, "size= is one of "+sizesWords(), iconDocs)
		return
	}
	ground, ok := tileicon.ParseGround(q.Get("ground"))
	if !ok {
		WriteError(w, http.StatusBadRequest, "ground= is day or night (absent: day)", iconDocs)
		return
	}
	c, ok := s.iconTile(r)
	if !ok {
		noSuchTile(w)
		return
	}
	key, src, ok := s.iconSourceOf(c)
	if !ok {
		WriteError(w, http.StatusNotFound, noIcon(c.Path, tileicon.State{}), iconDocs)
		return
	}
	b, st := s.tileIcons().Get(key, src, size, ground)
	if b == nil {
		WriteError(w, http.StatusNotFound, noIcon(c.Path, st), iconDocs)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox") // opened as a page, it is a picture and nothing runs
	h.Set("ETag", `"`+st.Tag+"-"+string(ground)+"-"+strconv.Itoa(size)+`"`)
	if q.Get("v") == st.Tag {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "private, no-cache")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// iconCheck is GET /tile-icon/check's answer.
type iconCheck struct {
	Tile     string             `json:"tile"`
	File     string             `json:"file,omitempty"`
	Tag      string             `json:"tag,omitempty"`
	Problem  string             `json:"problem,omitempty"`
	Findings []tileicon.Finding `json:"findings,omitempty"`
	Sizes    []int              `json:"sizes"`
	Bytes    map[string]int     `json:"bytes,omitempty"`
	MS       int64              `json:"ms,omitempty"`
	Limits   iconLimits         `json:"limits"`
}

type iconLimits struct {
	Files       []string `json:"files"`
	SVGBytes    int      `json:"svgBytes"`
	PNGBytes    int      `json:"pngBytes"`
	PNGMin      int      `json:"pngMin"`
	PNGMax      int      `json:"pngMax"`
	PNGBest     int      `json:"pngRecommended"`
	SVGElements int      `json:"svgElements"`
	SVGDepth    int      `json:"svgDepth"`
}

// apiTileIconCheck — GET /tile-icon/check?tile=: what xbind makes of the
// tile's icon, drawing it when it isn't drawn yet: the file, its tag or
// the problem, the SVG lint's findings, each size's bytes. bx icon.
func (s *Server) apiTileIconCheck(w http.ResponseWriter, r *http.Request) {
	c, ok := s.iconTile(r)
	if !ok {
		noSuchTile(w)
		return
	}
	out := iconCheck{Tile: c.Path, Sizes: tileicon.Sizes, Limits: iconLimits{
		Files: []string{tileicon.SVGName, tileicon.PNGName}, SVGBytes: tileicon.MaxSVGBytes, PNGBytes: tileicon.MaxPNGBytes,
		PNGMin: tileicon.MinPNGSide, PNGMax: tileicon.MaxPNGSide, PNGBest: tileicon.RecommendedPNGSide,
		SVGElements: tileicon.Safety.MaxElements, SVGDepth: tileicon.Safety.MaxDepth,
	}}
	if key, src, ok := s.iconSourceOf(c); ok {
		icon, st := s.tileIcons().Make(key, src, tileicon.Day)
		out.File, out.Tag, out.Problem, out.Findings = st.File, st.Tag, st.Problem, st.Findings
		if icon != nil {
			out.Bytes = make(map[string]int, len(icon.PNG))
			for n, b := range icon.PNG {
				out.Bytes[strconv.Itoa(n)] = len(b)
			}
			out.MS = icon.Took.Milliseconds()
		}
	}
	WriteJSON(w, http.StatusOK, out)
}

func sizesWords() string {
	var b strings.Builder
	for i, n := range tileicon.Sizes {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Itoa(n))
	}
	return b.String()
}
