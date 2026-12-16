package nativepack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"path"
	"sort"
	"strings"
)

// The limits of one pack (D349). A tile file past one is left out — named
// in the manifest's skipped list with why — and loads the way it always
// has, by its URL; nothing about the tile breaks. Vendor modules are
// xbind's own, a fixed set: they don't count.
const (
	MaxFiles      = 512     // tile files in a pack
	MaxTotal      = 8 << 20 // bytes of tile files in a pack
	MaxFile       = 2 << 20 // bytes of one file
	MaxDirEntries = 512     // entries listed under the directories of mobile.files, all together
)

// Version is the manifest format's version: SHA-256 hashes in lowercase
// hex, the fields below.
const Version = 1

// File is one file of a pack: its SHA-256 (hex), size and the content type
// xbind serves it with.
type File struct {
	H    string `json:"h"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

// Skipped is a file the pack leaves out, and why. It still loads by its
// URL; only the app's cache doesn't hold it.
type Skipped struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// Unfollowed is an import() whose argument is computed: the pack can't
// know what it loads. List its targets in mobile.files.
type Unfollowed struct {
	In   string `json:"in"`   // the importing file (tile-relative, or /vendor/…)
	Line int    `json:"line"` // 1-based
}

// Manifest is a pack: GET /c/<tile>/?native=pack answers it. Pack is the
// hex SHA-256 of the manifest's canonical JSON with Pack itself empty: the
// same files under the same names, the same entries and card, give the same
// hash whatever order they were found in, and any change gives another.
type Manifest struct {
	V          int             `json:"v"`
	Pack       string          `json:"pack"`
	Entry      string          `json:"entry"`
	Screen     string          `json:"screen,omitempty"`
	Files      map[string]File `json:"files"`
	Vendor     map[string]File `json:"vendor"`
	Size       int64           `json:"size"` // the tile files' bytes
	Card       json.RawMessage `json:"card,omitempty"`
	Screens    json.RawMessage `json:"screens,omitempty"`
	Skipped    []Skipped       `json:"skipped,omitempty"`
	Unfollowed []Unfollowed    `json:"unfollowed,omitempty"`
}

// Entry is one name in a directory listing.
type Entry struct {
	Name string
	Dir  bool
}

// ErrNotTile: the file isn't a regular file of the tile reached without
// leaving it (missing, a link out, a FIFO).
var ErrNotTile = errors.New("not a file of the tile")

// Source is where a pack's files come from: the same opener the /c/ plane
// serves the tile's code with — beneath a pinned checkpoint's materialized
// tree, or the work tree — so a file's hash is the hash of the bytes the
// plane serves under it.
type Source interface {
	// Open opens rel (clean, tile-relative) of the tile's code: a regular
	// file reached without leaving the tile. fs.ErrNotExist when there is
	// none; any other error: it can't be one of the tile's.
	Open(rel string) (io.ReadCloser, int64, error)
	// List lists directory rel of the tile's code (no link followed out).
	List(rel string) ([]Entry, error)
	// Vendor is /vendor/<name>'s bytes and their hex SHA-256 as xbind
	// serves them; false for no such file.
	Vendor(name string) ([]byte, string, bool)
	// Foreign: rel is not the tile's own code — a nested tile's directory,
	// an inert one, a path the plane never serves.
	Foreign(rel string) bool
}

// Input is what a pack is built from.
type Input struct {
	// Base is the document's base path: "/c/<tile>/", or "/c/<tile>+<dep>/"
	// for a deployment's; Own the other prefixes that name the tile's code
	// in it (a deployment's document maps "/c/<tile>/" to its own).
	Base string
	Own  []string
	// Entry is the native entry and Screen the mobile card entry ("" none),
	// tile-relative; Files the manifest's mobile.files (a directory ends
	// in "/").
	Entry, Screen string
	Files         []string
	// Imports is the document's import map.
	Imports map[string]string
	// DocModules are the /vendor/ modules the document loads itself
	// (xbin-client.js, xb-native.js).
	DocModules []string
	// Card and Screens ride along into the manifest (canonical JSON).
	Card, Screens json.RawMessage
}

// Build computes the pack: the entries, every file they import inside the
// tile and every /vendor/ module, followed transitively, plus mobile.files.
// It opens only those files.
func Build(src Source, in Input) (*Manifest, error) {
	own := append([]string{in.Base}, in.Own...)
	b := &builder{
		src: src, res: newResolver(in.Base, own, in.Imports),
		m: &Manifest{V: Version, Entry: in.Entry, Screen: in.Screen, Files: map[string]File{}, Vendor: map[string]File{},
			Card: in.Card, Screens: in.Screens},
		seen: map[string]bool{}, skipped: map[string]string{},
	}
	b.tile(in.Entry)
	if in.Screen != "" {
		b.tile(in.Screen)
	}
	for _, v := range in.DocModules {
		b.vendor(v)
	}
	for _, f := range in.Files {
		if strings.HasSuffix(f, "/") {
			b.dir(strings.TrimSuffix(f, "/"))
		} else {
			b.tile(f)
		}
	}
	for len(b.queue) > 0 {
		it := b.queue[0]
		b.queue = b.queue[1:]
		b.follow(it)
	}
	for p, why := range b.skipped {
		b.m.Skipped = append(b.m.Skipped, Skipped{Path: p, Why: why})
	}
	sort.Slice(b.m.Skipped, func(i, j int) bool { return b.m.Skipped[i].Path < b.m.Skipped[j].Path })
	sort.Slice(b.m.Unfollowed, func(i, j int) bool {
		a, c := b.m.Unfollowed[i], b.m.Unfollowed[j]
		return a.In < c.In || a.In == c.In && a.Line < c.Line
	})
	h, err := hashOf(b.m)
	if err != nil {
		return nil, err
	}
	b.m.Pack = h
	return b.m, nil
}

// hashOf is m's pack hash: the SHA-256 of its JSON with Pack empty (maps
// marshal with sorted keys, lists are sorted: canonical).
func hashOf(m *Manifest) (string, error) {
	c := *m
	c.Pack = ""
	j, err := json.Marshal(&c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(j)
	return hex.EncodeToString(sum[:]), nil
}

type item struct {
	tile   string // tile-relative path, or
	vendor string // a /vendor/ name
	body   []byte // a JavaScript module's bytes, to scan
}

type builder struct {
	src     Source
	res     *resolver
	m       *Manifest
	seen    map[string]bool // "t:<rel>" | "v:<name>"
	skipped map[string]string
	queue   []item
	listed  int // directory entries listed for mobile.files
}

func (b *builder) skip(p, why string) {
	if _, ok := b.skipped[p]; !ok {
		b.skipped[p] = why
	}
}

func isModule(name string) bool {
	return strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".mjs")
}

// TypeOf is the content type a pack lists for a file name.
func TypeOf(name string) string {
	if isModule(name) {
		return "text/javascript; charset=utf-8"
	}
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// tile adds the tile file rel: read, hashed and — a module — queued to be
// scanned, within the limits.
func (b *builder) tile(rel string) {
	if rel == "" || b.seen["t:"+rel] {
		return
	}
	b.seen["t:"+rel] = true
	if b.src.Foreign(rel) {
		b.skip(rel, "another tile's file, or one xbind doesn't serve: it loads from where it is")
		return
	}
	if len(b.m.Files) >= MaxFiles {
		b.skip(rel, fmt.Sprintf("the pack holds %d files already (the limit)", MaxFiles))
		return
	}
	f, size, err := b.src.Open(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		b.skip(rel, "no such file")
		return
	case err != nil:
		b.skip(rel, ErrNotTile.Error())
		return
	}
	defer f.Close()
	if size > MaxFile {
		b.skip(rel, fmt.Sprintf("over %d MiB", MaxFile>>20))
		return
	}
	if b.m.Size+size > MaxTotal {
		b.skip(rel, fmt.Sprintf("the pack would pass %d MiB", MaxTotal>>20))
		return
	}
	body, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil || len(body) > MaxFile || b.m.Size+int64(len(body)) > MaxTotal {
		b.skip(rel, "changed while it was read, or over the limits")
		return
	}
	sum := sha256.Sum256(body)
	b.m.Files[rel] = File{H: hex.EncodeToString(sum[:]), Size: int64(len(body)), Type: TypeOf(rel)}
	b.m.Size += int64(len(body))
	if isModule(rel) {
		b.queue = append(b.queue, item{tile: rel, body: body})
	}
}

func (b *builder) vendor(name string) {
	if name == "" || b.seen["v:"+name] {
		return
	}
	b.seen["v:"+name] = true
	body, sum, ok := b.src.Vendor(name)
	if !ok {
		b.skip("/vendor/"+name, "no such /vendor/ file")
		return
	}
	b.m.Vendor["/vendor/"+name] = File{H: sum, Size: int64(len(body)), Type: TypeOf(name)}
	if isModule(name) {
		b.queue = append(b.queue, item{vendor: name, body: body})
	}
}

// dir adds the files under directory rel (mobile.files), depth first in
// name order, never into node_modules or a hidden name, at most
// MaxDirEntries entries for all directories together.
func (b *builder) dir(rel string) {
	if b.src.Foreign(rel) {
		b.skip(rel+"/", "another tile's directory, or one xbind doesn't serve")
		return
	}
	ents, err := b.src.List(rel)
	if err != nil {
		b.skip(rel+"/", "no such directory of the tile")
		return
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name < ents[j].Name })
	for _, e := range ents {
		if b.listed >= MaxDirEntries {
			b.skip(rel+"/", fmt.Sprintf("its listing stopped at %d entries (the limit): name the rest", MaxDirEntries))
			return
		}
		b.listed++
		if e.Name == "node_modules" || strings.HasPrefix(e.Name, ".") {
			continue
		}
		p := e.Name
		if rel != "" {
			p = rel + "/" + e.Name
		}
		if e.Dir {
			b.dir(p)
		} else {
			b.tile(p)
		}
	}
}

// follow scans a module and adds what it imports.
func (b *builder) follow(it item) {
	from, in := "", it.tile
	if it.tile != "" {
		from = b.res.base + it.tile
	} else {
		from, in = "/vendor/"+it.vendor, "/vendor/"+it.vendor
	}
	for _, imp := range Scan(it.body) {
		if imp.Spec == "" {
			if it.tile != "" { // a /vendor/ module's (xb-native.js boot()'s own import of the entry) is xbind's
				b.m.Unfollowed = append(b.m.Unfollowed, Unfollowed{In: in, Line: imp.Line})
			}
			continue
		}
		p, err := b.res.resolve(imp.Spec, from)
		switch {
		case errors.Is(err, errBare):
			b.skip(imp.Spec, err.Error())
			continue
		case err != nil:
			b.skip(imp.Spec, err.Error())
			continue
		}
		if v := vendorName(p); v != "" {
			b.vendor(v)
			continue
		}
		if rel := b.res.tileRel(p); rel != "" {
			b.tile(rel)
			continue
		}
		if strings.HasPrefix(p, "/c/") {
			b.skip(p, "another tile's file: it loads from that tile")
		} else {
			b.skip(p, "outside the tile and /vendor/")
		}
	}
}
