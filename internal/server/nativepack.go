package server

// nativepack.go — native code as packs (D349): the routes and the header
// through which the xbin app keeps a native tile's code by content hash and
// fetches only what changed. The pack itself (what is in it, its hash, the
// cache) is internal/nativepack; this is where xbind serves it:
//
//   GET /c/<tile>/?native=pack            the tile's pack manifest (its
//   GET /c/<tile>+<name>/?native=pack     deployment's), gated as ?native=1
//   GET /c/<tile>/<file>?h=<sha256>       a file by hash: immutable when the
//   GET /vendor/<name>?h=<sha256>         bytes match, 409 "pack changed" if not
//   GET /api/xbin/native/packs?tiles=…    the current pack of several tiles
//   X-XBin-Native-Pack: <sha256>          on every runtime document
//
// Nothing is computed at boot, upgrade or save: a pack is built when one of
// these is asked for, from the files its entries reach, and kept per
// (tile, deployment, code root, inputs, save generation).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/nativepack"
	"github.com/xbin-dev/xbin/internal/registry"
)

// NativePackHeader names the current pack on a runtime document.
const NativePackHeader = "X-XBin-Native-Pack"

// packDocModules are the /vendor/ modules every runtime document loads
// itself, before the tile's entry: they are in every pack.
var packDocModules = []string{"xbin-client.js", "xb-native.js"}

// packChangedMsg is the 409 a by-hash request gets when the file's bytes
// are not the ones its hash names.
const packChangedMsg = "pack changed: this file's bytes are no longer the ones h names — fetch the tile's pack again (?native=pack)"

func (s *Server) packCache() *nativepack.Cache {
	s.packsOnce.Do(func() { s.packs = nativepack.NewCache() })
	return s.packs
}

// nativePackRequest reports a GET/HEAD for a pack manifest (?native=pack).
func nativePackRequest(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Query().Get("native") == "pack"
}

// packSource reads one tile's code for a pack with the opener the /c/
// plane serves it with: beneath a pinned checkpoint's tree, or the work
// tree beneath the tile (the dev overlay's copy first, as openStrict).
type packSource struct {
	s      *Server
	owner  string
	root   string
	pinned bool
}

func (p packSource) Open(rel string) (io.ReadCloser, int64, error) {
	cleaned := path.Join(p.owner, rel)
	var f *os.File
	var fi os.FileInfo
	var err error
	if p.pinned {
		f, fi, err = p.s.openPinned(p.root, p.owner, cleaned)
	} else {
		f, fi, err = p.s.openStrict(p.owner, cleaned)
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fs.ErrNotExist
		}
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, 0, nativepack.ErrNotTile
	}
	return f, fi.Size(), nil
}

func (p packSource) List(rel string) ([]nativepack.Entry, error) {
	var f *os.File
	var err error
	if p.pinned {
		f, err = fsutil.OpenBeneath(p.root, rel)
	} else {
		f, err = fsutil.OpenIn(p.s.Reg.Root, p.owner, rel)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ents, err := f.ReadDir(nativepack.MaxDirEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	out := make([]nativepack.Entry, 0, len(ents))
	for _, e := range ents {
		out = append(out, nativepack.Entry{Name: e.Name(), Dir: e.IsDir()})
	}
	return out, nil
}

func (p packSource) Vendor(name string) ([]byte, string, bool) {
	return p.s.vendorFile(name)
}

func (p packSource) Foreign(rel string) bool {
	cleaned := path.Join(p.owner, rel)
	if !pathAllowed(cleaned) && !p.s.sealedOwned(cleaned) {
		return true
	}
	if _, inert := p.s.Reg.InertAt(cleaned); inert {
		return true
	}
	return p.s.owningComponent(cleaned) != p.owner
}

// vendorFile is /vendor/<name> as handleVendor serves it, with its hex
// SHA-256; false for no such file.
func (s *Server) vendorFile(name string) ([]byte, string, bool) {
	if name == "" || strings.Contains(name, "..") || topLevelPage(name) || s.WebFS == nil {
		return nil, "", false
	}
	for _, p := range []string{name, "vendor/" + name} {
		if b, err := fs.ReadFile(s.WebFS, p); err == nil {
			return b, s.vendorSum(p, b), true
		}
	}
	return nil, "", false
}

// nativePack is the pack of comp's native code as r's document is served
// (the deployment a deployment URL names, else the primary); nil with an
// error the caller says, or nil, nil when comp has no native entry.
func (s *Server) nativePack(r *http.Request, comp *registry.Component) (*nativepack.Manifest, error) {
	key, src, in, err := s.nativePackKey(r, comp)
	if err != nil || key.Tile == "" {
		return nil, err
	}
	return s.packCache().Get(key, func() (*nativepack.Manifest, error) { return nativepack.Build(src, in) })
}

// nativePackKey is what nativePack builds from: the cache key, the source
// and the input; a zero key when comp has no native entry.
func (s *Server) nativePackKey(r *http.Request, comp *registry.Component) (nativepack.Key, packSource, nativepack.Input, error) {
	var in nativepack.Input
	if comp == nil || (comp.Native == "" && !comp.CardOnly()) { // a card entry alone is a pack too (D350's second round)
		return nativepack.Key{}, packSource{}, in, nil
	}
	reg, ok := s.Reg.Component(comp.Path)
	if !ok {
		return nativepack.Key{}, packSource{}, in, fmt.Errorf("no such tile")
	}
	sv := s.servedDeployment(r, comp.Path)
	dep := ""
	if sv.dep != sv.primary {
		dep = sv.dep
	}
	root, pinned, ok := s.codeRoot(reg, dep)
	if !ok {
		return nativepack.Key{}, packSource{}, in, fmt.Errorf("no code to serve")
	}
	imports := s.Reg.ImportMapFor(comp)
	in = nativepack.Input{Base: "/c/" + comp.Path + "/", Entry: comp.Native, Imports: imports, DocModules: packDocModules}
	if dep != "" {
		in.Base = "/c/" + comp.Path + "+" + dep + "/"
		in.Own = []string{"/c/" + comp.Path + "/"}
		in.Imports = make(map[string]string, len(imports)+1)
		for k, v := range imports {
			in.Imports[k] = v
		}
		in.Imports["/c/"+comp.Path+"/"] = in.Base // as deploymentHead
	}
	if m := comp.Mobile; m != nil {
		in.Screen, in.Files = m.Screen, m.Files
		if m.Card != nil {
			in.Card, _ = json.Marshal(m.Card)
		}
		if len(m.Screens) > 0 {
			in.Screens, _ = json.Marshal(m.Screens)
		}
	}
	key := nativepack.Key{Tile: comp.Path, Deployment: sv.dep, Root: root,
		Inputs: fmt.Sprintf("%s.%d", nativepack.Fingerprint(in), s.Reg.SaveGen(comp.Path))}
	return key, packSource{s: s, owner: comp.Path, root: root, pinned: pinned}, in, nil
}

// peekPack is comp's pack hash as r's documents are served (the primary
// for a request without a deployment URL) when one is computed now; ""
// otherwise. It computes nothing (for /components).
func (s *Server) peekPack(r *http.Request, comp *registry.Component) string {
	key, _, _, err := s.nativePackKey(r, comp)
	if err != nil || key.Tile == "" {
		return ""
	}
	h, _ := s.packCache().Peek(key)
	return h
}

// servePackManifest answers ?native=pack for comp (gated by the caller
// exactly as the runtime document): the manifest as JSON under its hash as
// a strong ETag, revalidated on every use.
func (s *Server) servePackManifest(w http.ResponseWriter, r *http.Request, comp *registry.Component) {
	m, err := s.nativePack(r, comp)
	if err != nil {
		http.Error(w, "no pack: "+err.Error(), http.StatusNotFound)
		return
	}
	if m == nil {
		http.Error(w, "this tile has no native app UI (no native.js, and no \"native\" in its xbin.json)", http.StatusNotFound)
		return
	}
	b, err := json.Marshal(m)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+m.Pack+`"`)
	h.Set(NativePackHeader, m.Pack)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// packHashOK: h is a lowercase hex SHA-256.
func packHashOK(h string) bool {
	if len(h) != 64 {
		return false
	}
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// serveCodeFile is serveTileFile for owner's file cleaned, with the pack's
// by-hash answer: a request naming ?h=<sha256> is read whole (a pack file is
// never over nativepack.MaxFile), hashed, and served only if the bytes hash
// to h — immutable where the plane may keep files at all (keep) — or
// answered 409 "pack changed" with no body of the file. The bytes served
// are the bytes hashed, so a hash never names other bytes. A mismatch the
// cached pack itself still lists (a save the watcher missed) drops that
// pack: the next manifest is computed again.
func (s *Server) serveCodeFile(w http.ResponseWriter, r *http.Request, owner, cleaned, name string, fi os.FileInfo, f io.ReadSeeker, keep bool) {
	h := r.URL.Query().Get("h")
	if h == "" || r.Method != http.MethodGet && r.Method != http.MethodHead {
		serveTileFile(w, r, name, fi, f, keep)
		return
	}
	if !packHashOK(h) {
		http.Error(w, "h must be a file's SHA-256, 64 lowercase hex digits (docs/native.md §Packs)", http.StatusBadRequest)
		return
	}
	var b []byte
	var err error
	if fi.Size() <= nativepack.MaxFile {
		b, err = io.ReadAll(io.LimitReader(f, nativepack.MaxFile+1))
	}
	sum := sha256.Sum256(b)
	got := hex.EncodeToString(sum[:])
	if err != nil || fi.Size() > nativepack.MaxFile || len(b) > nativepack.MaxFile || got != h {
		if err == nil && len(b) <= nativepack.MaxFile {
			s.packCache().Heal(owner, tileRel(owner, cleaned), got)
		}
		writePackChanged(w)
		return
	}
	hd := w.Header()
	if keep {
		hd.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		hd.Set("Cache-Control", "no-store")
	}
	hd.Set("ETag", `"`+h+`"`)
	varyOn(hd, "Origin")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

func writePackChanged(w http.ResponseWriter) {
	h := w.Header()
	h.Del("ETag")
	h.Del("Last-Modified")
	h.Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusConflict, map[string]any{"error": packChangedMsg, "pack": "changed"})
}

// apiNativePacks — GET /native/packs?tiles=a,b+dev,… (≤ 64): the current
// pack hash of each tile the caller may open natively, as one request for a
// whole screen. Each is answered exactly as GET /c/<tile>/?native=pack
// would answer the caller (the same gates, a deployment URL's for
// "<tile>+<name>"): {packs: {tile: sha256}, errors: {tile: {status, error}}}.
func (s *Server) apiNativePacks(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("tiles")
	var tiles []string
	for _, t := range strings.Split(raw, ",") {
		if t = strings.Trim(strings.TrimSpace(t), "/"); t != "" {
			tiles = append(tiles, t)
		}
	}
	if len(tiles) == 0 || len(tiles) > 64 {
		apiErr(w, http.StatusBadRequest, "need ?tiles=<path>,<path>… (1–64 tile paths; <tile>+<deployment> for a deployment)")
		return
	}
	packs := map[string]string{}
	errs := map[string]any{}
	for _, t := range tiles {
		if _, seen := packs[t]; seen {
			continue
		}
		code, hash, msg := s.packThroughPlane(r, t)
		if code == http.StatusOK {
			packs[t] = hash
		} else {
			errs[t] = map[string]any{"status": code, "error": msg}
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{"packs": packs, "errors": errs})
}

// packThroughPlane asks the /c/ plane for tile's ?native=pack as r's
// principal — the plane's own gates decide, nothing is decided twice.
func (s *Server) packThroughPlane(r *http.Request, tile string) (int, string, string) {
	if strings.ContainsAny(tile, "?#") || strings.Contains(tile, "~") {
		return http.StatusBadRequest, "", "not a tile path"
	}
	r2 := r.Clone(r.Context())
	r2.Method = http.MethodGet
	r2.URL = &url.URL{Path: "/c/" + tile + "/", RawQuery: "native=pack"}
	r2.RequestURI = r2.URL.RequestURI()
	r2.Header = r.Header.Clone()
	for _, h := range []string{"If-None-Match", "If-Modified-Since", "Range", "If-Range"} {
		r2.Header.Del(h)
	}
	r2.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	s.handleComponentStatic(rec, r2)
	if rec.Code != http.StatusOK {
		return rec.Code, "", strings.TrimSpace(rec.Body.String())
	}
	return http.StatusOK, rec.Header().Get(NativePackHeader), ""
}
