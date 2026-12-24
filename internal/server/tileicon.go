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

// WarmTileIcons makes the renderer ready: its module takes a third of a
// second to compile, which the first shell to load after a start waited for
// with every connection its browser has — and with them all that was asked
// for next, the workspace agent's dock first (D415).
func (s *Server) WarmTileIcons() { s.tileIcons().Warm() }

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

// iconTitle is what a tile's fallback is drawn from (D369): its title, or
// when it has none the name the shell shows for it — the last part of its
// path. Read from the registry: no file of the tile is.
func iconTitle(c *registry.Component) string {
	if t := c.Manifest.DisplayTitle(); t != "" {
		return t
	}
	return path.Base(c.Path)
}

// iconImage is c's /components iconImage and iconOwn: its own icon's tag
// when it has a usable one, as far as checking it without drawing it
// tells (a draw that fails later is remembered, and the row then carries
// the fallback); otherwise the fallback's tag, from its title (D369).
func (s *Server) iconImage(c *registry.Component) (tag string, own bool) {
	if key, src, ok := s.iconSourceOf(c); ok {
		if t := s.tileIcons().Lookup(key, src).Tag; t != "" {
			return t, true
		}
	}
	return tileicon.FallbackTag(tileicon.FallbackChar(iconTitle(c))), false
}

// TileIconBrief is /tile-status's icon: {file, tag?, problem?, design?},
// nil when the tile has no icon file (or isn't a tile). design is how many
// findings the design profile has on the file and its drawing alone
// (D369; the comparison with other tiles' icons is bx icon's): drawing it
// when it isn't drawn yet.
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
	out := map[string]any{"file": st.File}
	if st.Tag != "" {
		var icon *tileicon.Icon
		if icon, st = s.tileIcons().Make(key, src, tileicon.Day); icon != nil {
			out["design"] = len(tileicon.DesignFindings(st, icon))
		}
	}
	if st.Tag != "" {
		out["tag"] = st.Tag
	}
	if st.Problem != "" {
		out["problem"] = st.Problem
	}
	return out
}

// IconRule is what xbind tells a building agent about a tile without an
// icon (D369) — the same words as every place that teaches building a
// tile (docs/tile-icons.md "Every tile has an icon"; internal/tileicon
// TestIconRuleEverywhere), in one line.
const IconRule = "Every tile has an icon. A tile is not finished without icon.svg at its root. When the tile has none, start with it, before you build: start a sub-agent of your own in the background, which draws while you work — hand it the text of /docs/tile-icon-brief.md, the tile's title and one line on what the tile does. Then check its work with `bx icon <tile>` until it exits 0, and look at the picture it writes (look-16.png). Only when you have no tool that starts a sub-agent, say so and do the brief yourself as a separate, focused step, first. A sub-agent given another job leaves the icon alone. (xbin_docs reads the brief.)"

// IconNote is the line the door's instructions carry at the start of an
// agent session on tile when the tile has no usable icon of its own
// (D369, agenttools.Registry.AddNote): "" when it has one, or when there
// is no such tile. Read from what the listing knows: no drawing.
func (s *Server) IconNote(tile string) string {
	c, ok := s.Reg.Component(tile)
	if !ok {
		return ""
	}
	var st tileicon.State
	if key, src, ok := s.iconSourceOf(c); ok {
		if st = s.tileIcons().Lookup(key, src); st.Tag != "" {
			return ""
		}
	}
	why := "has no icon of its own yet"
	if st.File != "" {
		why = "has no usable icon (" + st.File + ": " + clipWords(st.Problem, 120) + ")"
	}
	return "This tile " + why + ": the shell shows a grey plate with the letter " + tileicon.FallbackChar(iconTitle(c)) +
		", which reads as not finished. " + IconRule
}

func clipWords(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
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

// apiTileIcon — GET /tile-icon?tile=&size=[&ground=][&v=]: the tile's
// icon at one of tileicon.Sizes, as a PNG xbind encoded — its own, or the
// fallback drawn from its title when it has none (D369): every tile the
// caller may list has a picture. With v= naming the picture's current tag
// the answer is immutable (the URL changes with the picture); otherwise it
// is revalidated (ETag).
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
	var b []byte
	var tag string
	if key, src, ok := s.iconSourceOf(c); ok {
		var st tileicon.State
		b, st = s.tileIcons().Get(key, src, size, ground)
		tag = st.Tag
	}
	if b == nil {
		icon, _, p := s.tileIcons().Fallback(iconTitle(c), ground)
		if p != nil {
			WriteError(w, http.StatusServiceUnavailable, "xbind can't draw icons now: "+p.Msg, iconDocs)
			return
		}
		b, tag = icon.PNG[size], icon.Tag
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox") // opened as a page, it is a picture and nothing runs
	h.Set("ETag", `"`+tag+"-"+string(ground)+"-"+strconv.Itoa(size)+`"`)
	if q.Get("v") == tag {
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

	// The design system (D369): the profile, what it says of the icon
	// (advice: it never refuses one), the plate and how much of it the
	// pictogram covers, the nearest other tiles' icons at 16 px, and the
	// fallback shown while the tile has no usable icon of its own.
	Profile    iconProfile              `json:"profile"`
	Design     []tileicon.DesignFinding `json:"design"`
	Plate      string                   `json:"plate,omitempty"`
	Coverage   *int                     `json:"coverage,omitempty"`
	Neighbours []tileicon.Near          `json:"neighbours,omitempty"`
	Fallback   *iconFallback            `json:"fallback,omitempty"`
}

type iconProfile struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Guide   string `json:"guide"`
	Brief   string `json:"brief"`
}

type iconFallback struct {
	Char string `json:"char"`
	Tag  string `json:"tag"`
}

// iconNear is how many of a tile's nearest neighbours its check names.
const iconNear = 5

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
// the problem, the SVG lint's findings, each size's bytes — and what the
// design profile says of it, against the icons of the other tiles the
// caller may list (D369). bx icon.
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
	}, Profile: iconProfile{Name: tileicon.Design.Name, Version: tileicon.Design.Version,
		Guide: "/docs/tile-icons.md", Brief: "/docs/tile-icon-brief.md"}, Design: []tileicon.DesignFinding{}}
	if key, src, ok := s.iconSourceOf(c); ok {
		icon, st := s.tileIcons().Make(key, src, tileicon.Day)
		out.File, out.Tag, out.Problem, out.Findings = st.File, st.Tag, st.Problem, st.Findings
		if icon != nil {
			out.Bytes = make(map[string]int, len(icon.PNG))
			for n, b := range icon.PNG {
				out.Bytes[strconv.Itoa(n)] = len(b)
			}
			out.MS = icon.Took.Milliseconds()
			out.Design = append(out.Design, tileicon.DesignFindings(st, icon)...)
			if l := icon.Look; l != nil {
				pct := (l.Tone*100 + 512) / 1024
				out.Coverage = &pct
				if p := tileicon.Design.PlateOf(l.Plate); p != nil {
					out.Plate = p.Token
				}
				near, f := tileicon.Distinct(l, s.iconNeighbours(auth.PrincipalOf(r), c, st.Tag))
				if f != nil {
					out.Design = append(out.Design, *f)
				}
				out.Neighbours = near[:min(len(near), iconNear)]
			}
		}
	}
	if out.Tag == "" {
		ch := tileicon.FallbackChar(iconTitle(c))
		out.Fallback = &iconFallback{Char: ch, Tag: tileicon.FallbackTag(ch)}
	}
	WriteJSON(w, http.StatusOK, out)
}

// iconNeighbours are the icons distinct compares c's with: every other
// tile the caller may list that has a usable icon of its own — not one
// whose icon is the same file as c's (the instances of one template share
// their template's icon: it is one icon, not two that look alike).
func (s *Server) iconNeighbours(p auth.Principal, c *registry.Component, tag string) []tileicon.Neighbour {
	var out []tileicon.Neighbour
	for _, o := range s.Reg.Components() {
		if o.Path == c.Path || !s.listable(p, o) {
			continue
		}
		key, src, ok := s.iconSourceOf(o)
		if !ok {
			continue
		}
		if l, st := s.tileIcons().LookOf(key, src); l != nil && st.Tag != tag {
			out = append(out, tileicon.Neighbour{Tile: o.Path, Tag: st.Tag, Look: l})
		}
	}
	return out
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
