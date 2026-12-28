package tileicon

// cache.go — what each tile's icon is, and the pictures made from it.
//
// A tile's state is found when it is asked for: one open of icon.svg, and
// of icon.png when there is no SVG, through the caller's Source (the
// files the tile's primary serves, opened beneath the tile). It is kept
// under the caller's Key — the tile, the code root it serves from, and
// the registry's save generation, which the workspace watcher bumps when
// it sees a write in the tile — so a listing that asks again reads
// nothing. The icon route verifies (Get: the file's identity, by open and
// fstat) so a save the watcher missed still shows.
//
// The pictures are kept under their content tag, made once however many
// ask at once (one flight per tag), in a bounded LRU (MaxIcons, MaxBytes).
// A tag that can't be made (an SVG that is too slow, needs too much
// memory, or that resvg can't read; a PNG Go can't decode) is remembered
// as such (bounded too), so it is drawn once, not once per request, and
// the tile's state says why from then on. Nothing is written to disk.

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"image"
	"io"
	"io/fs"
	"sync"
	"syscall"
	"time"
)

// Bounds of what the cache holds.
const (
	MaxIcons    = 256      // made icons (each: every size)
	MaxBytes    = 32 << 20 // their PNG bytes in all
	maxTiles    = 16384    // tile states
	maxBadTags  = 4096     // tags that can't be made
	maxLooks    = 16384    // design looks kept by tag (D369; ~60 bytes each)
	readerSlack = 1        // read one byte past a limit to see a file is over it
)

// Errors a Source answers besides fs.ErrNotExist.
var (
	// ErrEscapes: the name is a link that leaves the tile.
	ErrEscapes = errors.New("a link that leaves the tile")
	// ErrNotRegular: the name is a directory, a FIFO, a device.
	ErrNotRegular = errors.New("not a regular file")
)

// Source opens a file at a tile's root for reading (fs.ErrNotExist when
// there is none). It must never block on what it opens and never follow a
// link out of the tile.
type Source interface {
	Open(name string) (io.ReadCloser, fs.FileInfo, error)
}

// Key names what a tile's state is valid for: the tile, the root its
// files are served from, and the registry's save generation for it.
type Key struct {
	Tile string
	Root string
	Gen  uint64
}

// State is what a tile's icon is now.
type State struct {
	// File is the icon file found ("" when the tile has none).
	File string `json:"file,omitempty"`
	// Tag is the icon's content tag when there is a usable icon.
	Tag string `json:"tag,omitempty"`
	// Problem says why the file found is no icon.
	Problem string `json:"problem,omitempty"`
	// Findings are the SVG lint's (errors and notes).
	Findings []Finding `json:"findings,omitempty"`
	// Design are an icon.svg's findings under the design profile's static
	// rules (D369): advice, never a refusal.
	Design []DesignFinding `json:"design,omitempty"`
}

// Has reports a usable icon.
func (s State) Has() bool { return s.Tag != "" }

// Icon is an icon made: its PNG at each of Sizes.
type Icon struct {
	File   string
	Tag    string
	Ground Ground // what it was drawn for (an icon.png: Day, for every ground)
	key    string // iconKey(Tag, Ground)
	PNG    map[int][]byte
	Took   time.Duration // how long making it took
	// Look is what the design profile's render checks read from the
	// drawing (D369): nil for an SVG that breaks a static rule.
	Look  *Look
	bytes int

	smallOnce sync.Once // Small, made when first asked for
	small     []byte
}

type ident struct {
	name  string
	size  int64
	mtime int64
	ino   uint64
}

func identOf(name string, fi fs.FileInfo) ident {
	id := ident{name: name, size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		id.ino = uint64(st.Ino)
	}
	return id
}

type tileState struct {
	key   Key
	id    ident // the identity of what was found ({} when nothing)
	state State
}

type flight struct {
	done chan struct{}
	icon *Icon
	prob *Problem
}

// Service keeps tiles' icon states and made icons. Safe for concurrent use.
type Service struct {
	r *Renderer

	mu       sync.Mutex
	tiles    map[string]*tileState
	lru      *list.List // of *Icon, most recent first
	icons    map[string]*list.Element
	used     int // bytes of the icons held
	bad      map[string]*Problem
	badOrder []string
	flights  map[string]*flight
	looks    map[string]*Look // by tag: what distinct reads of other tiles' icons
	lookFIFO []string

	maxIcons, maxBytes int
	opens              int64 // Source opens (tests: nothing is read for a caller who may not see the tile)
}

// NewService is an empty service drawing with r (NewRenderer when nil).
func NewService(r *Renderer) *Service {
	if r == nil {
		r = NewRenderer()
	}
	return &Service{
		r: r, tiles: map[string]*tileState{}, lru: list.New(), icons: map[string]*list.Element{},
		bad: map[string]*Problem{}, flights: map[string]*flight{}, looks: map[string]*Look{},
		maxIcons: MaxIcons, maxBytes: MaxBytes,
	}
}

// Warm makes the renderer ready for its first icon (Renderer.Warm).
func (s *Service) Warm() { s.r.Warm() }

// Lookup is the tile's icon state under key: what is kept, when it was
// found under the same key; else found now. A key that differs only in its
// save generation — something in the tile was saved, as an agent at work
// does many times a second — costs the opens and one stat: the icon file
// is read again only when it is another file now (resolve, by identity),
// not once per save and listing. For listings.
func (s *Service) Lookup(key Key, src Source) State {
	s.mu.Lock()
	ts := s.tiles[key.Tile]
	if ts != nil && ts.key == key {
		st := s.withBad(ts.state)
		s.mu.Unlock()
		return st
	}
	var kept *tileState
	if ts != nil && ts.key.Root == key.Root {
		kept = ts
	}
	s.mu.Unlock()
	st, _ := s.resolve(key, src, kept)
	return st
}

// Verify is Lookup that checks the file found is still the one kept (by
// name, size, modification time and inode) and finds it again when not.
// data is the file's bytes when it was read now.
func (s *Service) Verify(key Key, src Source) (State, []byte) {
	s.mu.Lock()
	ts := s.tiles[key.Tile]
	var kept *tileState
	if ts != nil && ts.key == key {
		kept = ts
	}
	s.mu.Unlock()
	return s.resolve(key, src, kept)
}

// resolve finds the tile's icon file; when kept names the same file with
// the same identity, kept's state stands and nothing is read.
func (s *Service) resolve(key Key, src Source, kept *tileState) (State, []byte) {
	name, rc, fi, err := s.find(src)
	var st State
	var id ident
	var data []byte
	switch {
	case name == "":
		// no icon file
	case err != nil:
		st = State{File: name, Problem: openProblem(name, err).Msg}
		id = ident{name: name}
	default:
		id = identOf(name, fi)
		if kept != nil && kept.id == id {
			rc.Close()
			s.mu.Lock()
			if kept.key != key { // the same file under a later save generation: kept under the new key
				s.tiles[key.Tile] = &tileState{key: key, id: id, state: kept.state}
			}
			out := s.withBad(kept.state)
			s.mu.Unlock()
			return out, nil
		}
		st, data = examine(name, rc, fi.Size())
		rc.Close()
	}
	s.mu.Lock()
	if len(s.tiles) >= maxTiles {
		for k := range s.tiles { // a random one: tiles come and go
			delete(s.tiles, k)
			break
		}
	}
	s.tiles[key.Tile] = &tileState{key: key, id: id, state: st}
	out := s.withBad(st)
	s.mu.Unlock()
	return out, data
}

// find opens icon.svg, else icon.png: the name found ("" for none) and the
// open file, or the error opening a name that is there but can't be read.
func (s *Service) find(src Source) (string, io.ReadCloser, fs.FileInfo, error) {
	for _, name := range []string{SVGName, PNGName} {
		s.mu.Lock()
		s.opens++
		s.mu.Unlock()
		rc, fi, err := src.Open(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return name, rc, fi, err
	}
	return "", nil, nil, nil
}

func openProblem(name string, err error) *Problem {
	switch {
	case errors.Is(err, ErrEscapes):
		return problem(name, "%s is a link that leaves the tile", name)
	case errors.Is(err, ErrNotRegular):
		return problem(name, "%s is not a regular file", name)
	}
	return problem(name, "%s can't be read", name)
}

// examine reads an icon file and runs the checks that need no drawing:
// its size, then for an SVG the safety profile, for a PNG its chunks and
// header.
func examine(name string, r io.Reader, size int64) (State, []byte) {
	st := State{File: name}
	limit := maxBytes(name)
	if size > int64(limit) {
		st.Problem = tooBig(name, size).Msg
		return st, nil
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(limit+readerSlack)))
	if err != nil {
		st.Problem = problem(name, "%s can't be read", name).Msg
		return st, nil
	}
	if len(data) > limit {
		st.Problem = tooBig(name, int64(len(data))).Msg
		return st, nil
	}
	var p *Problem
	if name == SVGName {
		p, st.Findings = CheckSVG(data)
		if p == nil {
			st.Design, _ = LintDesign(data)
		}
	} else {
		_, p = checkPNG(data)
	}
	if p != nil {
		st.Problem = p.Msg
		return st, nil
	}
	st.Tag = Tag(name, data)
	return st, data
}

// examineBytes is examine for bytes in hand.
func examineBytes(name string, data []byte) (State, []byte) {
	return examine(name, bytes.NewReader(data), int64(len(data)))
}

// withBad is st with what is known of its tag: a tag that couldn't be
// made (on the day ground, which a tile's state describes) is no icon.
// s.mu held.
func (s *Service) withBad(st State) State {
	if st.Tag != "" {
		if p := s.bad[iconKey(st.Tag, Day)]; p != nil {
			st.Problem, st.Tag = p.Msg, ""
		}
	}
	return st
}

// Get answers the tile's icon at size (one of Sizes) on ground — made now
// when it isn't held — and the state it is of. No icon: nil and the state,
// whose Problem says why when there is a file.
func (s *Service) Get(key Key, src Source, size int, ground Ground) ([]byte, State) {
	icon, st := s.Make(key, src, ground)
	if icon == nil {
		return nil, st
	}
	return icon.PNG[size], st
}

// Make is the tile's icon on ground, made (and held) when it isn't held
// already. An icon.png is the same on every ground.
func (s *Service) Make(key Key, src Source, ground Ground) (*Icon, State) {
	st, data := s.Verify(key, src)
	if !st.Has() {
		return nil, st
	}
	if st.File == PNGName {
		ground = Day
	}
	if icon := s.held(iconKey(st.Tag, ground)); icon != nil {
		return icon, st
	}
	if data == nil { // the state was kept: read the file it names again
		st, data = s.resolve(key, src, nil)
		if !st.Has() {
			return nil, st
		}
		if icon := s.held(iconKey(st.Tag, ground)); icon != nil {
			return icon, st
		}
	}
	icon, p := s.makeOnce(st.Tag, ground, st.File, data)
	if p != nil {
		st.Problem, st.Tag = p.Msg, ""
		return nil, st
	}
	return icon, st
}

// LookOf is the design look of the tile's own icon under key (D369):
// kept by tag once its icon was made, so comparing a tile with its
// neighbours draws each neighbour once, not once per check. nil when the
// tile has no usable icon or its icon.svg breaks a static rule.
func (s *Service) LookOf(key Key, src Source) (*Look, State) {
	st := s.Lookup(key, src)
	if !st.Has() {
		return nil, st
	}
	s.mu.Lock()
	l, ok := s.looks[st.Tag]
	s.mu.Unlock()
	if ok {
		return l, st
	}
	icon, st := s.Make(key, src, Day)
	if icon == nil {
		return nil, st
	}
	return icon.Look, st
}

// iconKey is what a made icon is held under: its tag and its ground.
func iconKey(tag string, ground Ground) string { return tag + "/" + string(ground) }

func (s *Service) held(k string) *Icon {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.icons[k]; e != nil {
		s.lru.MoveToFront(e)
		return e.Value.(*Icon)
	}
	return nil
}

// makeOnce makes tag's icon on ground from data, once however many ask
// at once.
func (s *Service) makeOnce(tag string, ground Ground, name string, data []byte) (*Icon, *Problem) {
	k := iconKey(tag, ground)
	s.mu.Lock()
	if p := s.bad[k]; p != nil {
		s.mu.Unlock()
		return nil, p
	}
	if f := s.flights[k]; f != nil {
		s.mu.Unlock()
		<-f.done
		return f.icon, f.prob
	}
	f := &flight{done: make(chan struct{})}
	s.flights[k] = f
	s.mu.Unlock()

	var transient bool
	f.icon, f.prob, transient = s.make(name, data, ground)

	s.mu.Lock()
	delete(s.flights, k)
	switch {
	case f.prob != nil && !transient:
		if len(s.badOrder) >= maxBadTags {
			delete(s.bad, s.badOrder[0])
			s.badOrder = s.badOrder[1:]
		}
		s.bad[k] = f.prob
		s.badOrder = append(s.badOrder, k)
	case f.icon != nil:
		f.icon.Tag, f.icon.Ground, f.icon.key = tag, ground, k
		s.hold(f.icon)
		if _, ok := s.looks[tag]; !ok {
			if len(s.lookFIFO) >= maxLooks {
				delete(s.looks, s.lookFIFO[0])
				s.lookFIFO = s.lookFIFO[1:]
			}
			s.looks[tag] = f.icon.Look
			s.lookFIFO = append(s.lookFIFO, tag)
		}
	}
	s.mu.Unlock()
	close(f.done)
	return f.icon, f.prob
}

// hold puts icon in the LRU and evicts past the bounds. s.mu held.
func (s *Service) hold(icon *Icon) {
	s.icons[icon.key] = s.lru.PushFront(icon)
	s.used += icon.bytes
	for s.lru.Len() > s.maxIcons || s.used > s.maxBytes && s.lru.Len() > 1 {
		e := s.lru.Back()
		old := e.Value.(*Icon)
		s.lru.Remove(e)
		delete(s.icons, old.key)
		s.used -= old.bytes
	}
}

// make draws (SVG) or decodes (PNG) the file's bytes into a square
// picture and makes every size from it. The render is xbind's, not a
// caller's: it runs to its own bound whoever asked first goes away.
//
// transient: the problem is xbind's (the renderer is unavailable), not the
// file's — it isn't remembered against the tag.
func (s *Service) make(name string, data []byte, ground Ground) (icon *Icon, p *Problem, transient bool) {
	start := time.Now()
	var master *image.RGBA
	if name == SVGName {
		if p, _ := CheckSVG(data); p != nil {
			return nil, p, false
		}
		img, err := s.r.Render(context.Background(), forGround(data, ground), Sizes[len(Sizes)-1])
		if err != nil {
			return nil, renderProblem(err), errors.Is(err, errUnavailable)
		}
		master = img
	} else {
		img, p := decodePNG(data)
		if p != nil {
			return nil, p, false
		}
		master = img
	}
	icon = &Icon{File: name, PNG: make(map[int][]byte, len(Sizes))}
	var drawn *image.RGBA // at lookSide: what the design profile's render checks read
	for _, n := range Sizes {
		img := resize(master, n)
		if n == lookSide {
			drawn = img
		}
		b, err := encodePNG(img)
		if err != nil {
			return nil, problem(name, "xbind couldn't encode the icon: %v", err), true
		}
		icon.PNG[n] = b
		icon.bytes += len(b)
	}
	if name == SVGName {
		if fs, plate, tone := LintDesignTone(data); len(fs) == 0 {
			icon.Look = lookOf(drawn, plate, tone)
		}
	} else {
		plate, tone := nearestPlate(drawn)
		icon.Look = lookOf(drawn, plate, tone)
	}
	icon.Took = time.Since(start)
	return icon, nil, false
}

// renderProblem is a failed render in the words the tile's state shows.
func renderProblem(err error) *Problem {
	var re *RenderError
	switch {
	case errors.Is(err, ErrTooSlow), errors.Is(err, ErrTooMuchMemory):
		return problem(SVGName, "%s", err.Error())
	case errors.As(err, &re):
		return problem(SVGName, "%s", re.Error())
	}
	return problem(SVGName, "its SVG couldn't be drawn (%v)", err)
}

// Opens is how many times s has opened a tile's icon file: what a caller
// may check it caused none of (a tile the caller may not see is answered
// before anything of it is opened).
func (s *Service) Opens() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opens
}
