package term

// homefresh.go — people's FRESH homes on tiles they have not trusted (D255,
// home.go; plans/homes/fresh-home-on-untrusted-tiles.md §6).
//
// A fresh home is a home that exists only for one person on one tile whose
// source they have not trusted: seeded with the skeleton a new home gets
// and nothing of their real home, kept from session to session, bound at
// the real home's path in their sessions there. It lives where D245's
// copy-on-write layers lived, so the list, the forget route and the rules
// below carry over:
//
//	data/home-copies/<home key>/<id>/
//	    meta.json   the tile, its identity, when; the person's answer — xbind's
//	    home/       the fresh home (bound as ~)
//	    seeded told xbind's marks: the skeleton is in home/; a session said what it is
//	    upper/ work/ overlay   a D245 layer (v0.3.82–85), KEPT FROM BEFORE: never
//	                mounted, never changed — it may hold copies of real-home
//	                files a copy session changed (keys, logins, history)
//
// What is what is read from the disk, never from meta.json's optional
// fields: home/ is the fresh home, upper/ is a layer kept from before. An
// xbind of v0.3.82–85 run in between (a downgrade) rewrites meta.json with
// its own fields and makes upper/ and work/: after the upgrade back, home/
// is still the home and that upper/ is kept from before.
//
// <id> hashes the tile's identity (its directory's own), so a tile made
// again at the same path has another, empty home — and a tile that is
// moved or renamed keeps its own (meta.json's path follows it).
//
// XBIND NEVER DELETES ONE ON ITS OWN (the owner's rule for homes: "must
// not remove old ones"): not when its tile is deleted, moved or made again,
// not when its person's account is deleted. Only "forget" does — the
// person's own click, or an admin's for an account that no longer exists.
// One whose tile is gone is kept and listed as such. data/ is mounted in no
// sandbox and masked in every terminal: a fresh home is seen through its
// bind only, by that person's sessions on that tile. xbind never reads what
// is in one (sessions of the tile's code wrote it): it is seeded, measured
// and removed by confined runs. Nothing but the person's forget removes
// anything here.
//
// WHERE a person's home for a tile lives is answered in one place,
// freshHomeAt (the encrypted-homes work places it in the person's volume).

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/layers"
	"github.com/xbin-dev/xbin/internal/signins"
)

// homeCopiesDir is where fresh homes live, under data/ (D245's name: the
// place its copies had, kept so nothing on disk moves).
const homeCopiesDir = "home-copies"

// HomeHook is the Manager's share of what boot gives fresh homes.
type HomeHook struct {
	// HomeSkeleton answers the files a new home is seeded with (name in
	// the home → content): the embedded template's .bashrc and friends.
	// nil ⇒ a fresh home starts empty.
	HomeSkeleton func() map[string][]byte
}

// homeCopies is the Manager's share of the fresh homes: who is on which.
type homeCopies struct {
	mu       sync.Mutex
	keys     map[string]*sync.Mutex // layer dir → making, adopting and removing it, one at a time
	refs     map[string]int         // layer dir → live sessions on it (counted from the bind to the sandbox's end)
	removing map[string]bool        // layer dir → being forgotten: no session starts on it
	sizes    map[string]copySize    // layer dir → its size as last measured (a list re-reads within copySizeTTL)
	follow   sync.Mutex             // FollowHomeCopies, one at a time
	// tests: stand in for confine.DiskUsage and for the confined runs that
	// seed a fresh home and clean an adopted layer's whiteouts
	usage func(dir string) (int64, error)
	run   func(c confine.Cmd) error
}

// copySize is a layer's measured size.
type copySize struct {
	bytes int64
	at    time.Time
}

// copySizeTTL is how long a layer's measured size is reused: measuring is
// a confined run per layer.
const copySizeTTL = 30 * time.Second

// size is the size on disk of part (homePart, beforePart) of the layer at
// dir (-1: it could not be measured).
func (c *homeCopies) size(dir, part string) int64 {
	key := dir + "\x00" + part
	c.mu.Lock()
	got, ok := c.sizes[key]
	usage := c.usage
	c.mu.Unlock()
	if ok && time.Since(got.at) < copySizeTTL {
		return got.bytes
	}
	if usage == nil {
		usage = func(dir string) (int64, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return confine.DiskUsage(ctx, dir) // bind-ok: dir is data/home-copies/<key>/<id>/home or …/upper — data/ is xbind's, masked in every sandbox, and each entry on the way is one xbind made; a session writes inside home/ (its mount), never an entry on the path, and an upper kept from before is mounted by nothing (a link there is never measured: size skips it)
		}
	}
	var n int64
	for _, sub := range partDirs(part) {
		fi, err := os.Lstat(filepath.Join(dir, sub))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil && !fi.IsDir() { // (a link is never followed: what it names isn't the person's)
			if fi.Mode().IsRegular() {
				n += fi.Size()
			}
			continue
		}
		k, err := usage(filepath.Join(dir, sub))
		if err != nil {
			return -1
		}
		n += k
	}
	c.mu.Lock()
	if c.sizes == nil {
		c.sizes = map[string]copySize{}
	}
	c.sizes[key] = copySize{n, time.Now()}
	c.mu.Unlock()
	return n
}

// The parts of a layer, as the disk has them.
const (
	homePart   = "home"    // home/: the fresh home
	beforePart = "before"  // upper/ (+ work/, the stamp): D245's copy, kept from before
	beforeID   = ".before" // a row's id suffix for the part kept from before
)

// partDirs are the directories of a part that hold files of the person's.
func partDirs(part string) []string {
	if part == beforePart {
		return []string{"upper"}
	}
	return []string{"home"}
}

// hasHome reports a layer whose fresh home has been made (home/ is there).
func hasHome(dir string) bool { return plainDir(filepath.Join(dir, "home")) }

// keptFromBefore reports a layer that holds a D245 copy (upper/ is there,
// whatever it is): kept as it is, never mounted.
func keptFromBefore(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "upper"))
	return err == nil
}

// mark and marked are xbind's own marks in a layer (seeded, told): files
// beside the parts, never in them.
func mark(dir, name string) error {
	return fsutil.WriteFileAtomic(filepath.Join(dir, name), []byte("1\n"), 0o600)
}

func marked(dir, name string) bool {
	fi, err := os.Lstat(filepath.Join(dir, name))
	return err == nil && fi.Mode().IsRegular()
}

// copyMeta is a layer's meta.json: the tile it is for, and the person's
// answer. (D245's had the first five fields and a told flag; what is on
// disk is never read from it.)
type copyMeta struct {
	V       int    `json:"v"`
	Tile    string `json:"tile"`
	Name    string `json:"name,omitempty"`
	Ident   string `json:"ident"`
	Created int64  `json:"created"`
	// Chosen: when the person answered "use a fresh home here" for this
	// tile (Unix ms), and where (Via: "sheet", "approval", "untrust").
	// 0: not answered — a client that can ask asks.
	Chosen int64  `json:"chosen,omitempty"`
	Via    string `json:"via,omitempty"`
}

// HomeCopyInfo is one of a person's homes on tiles, as their list shows
// it: a tile's fresh home — or, with Before, the copy of their home that
// an earlier xbin (v0.3.82–85) kept for that tile, kept as it was.
type HomeCopyInfo struct {
	// ID: the layer's ("hc_…"); a part kept from before: the layer's and
	// ".before". Forget takes it.
	ID      string `json:"id"`
	Tile    string `json:"tile"`
	Name    string `json:"name,omitempty"`
	Created int64  `json:"created"`
	// Bytes is its size on disk (-1: not measured).
	Bytes int64 `json:"bytes"`
	// Sessions: how many live sessions are on it.
	Sessions int `json:"sessions"`
	// Gone: the tile it was made for is not there any more — deleted, or
	// another directory stands at its path (the tile was made again, the
	// workspace restored) and no registered tile has its identity: not
	// used, kept until its person forgets it. xbind never removes it.
	Gone bool `json:"gone,omitempty"`
	// Before: this is the copy of the home kept from v0.3.82–85 — never
	// mounted, never changed; it may hold copies of real-home files changed
	// there (keys, logins, history). Forgotten by its own id.
	Before bool `json:"before,omitempty"`
	// Chosen: the person answered "use a fresh home here" for the tile.
	Chosen bool `json:"chosen,omitempty"`
	// Encrypted: this home is kept inside the person's encrypted volume
	// (hometile.go) — their home is encrypted. BytesAt: Bytes is its size
	// as last measured, at this time (Unix ms) — not measured now (the
	// vault is sealed, or the measure failed); 0: measured just now.
	Encrypted bool  `json:"encrypted,omitempty"`
	BytesAt   int64 `json:"bytesAt,omitempty"`
	// Kept: this is the tile's PLAINTEXT home under data/home-copies, kept
	// as it was once the person's home is encrypted (the original its
	// migration copied into the volume, or one an older xbind made in
	// between): never mounted again. Forgotten by its own id ("<id>.kept").
	Kept bool `json:"kept,omitempty"`
	// KeptWhy (Kept): why its person's move into their volume left it out
	// — refused for what it holds, or the space ("": it was moved, and this
	// is its original).
	KeptWhy string `json:"keptWhy,omitempty"`
}

func homeCopyID(ident string) string {
	h := sha256.Sum256([]byte(ident))
	return "hc_" + hex.EncodeToString(h[:12])
}

func (m *Manager) homeCopiesRoot(homeKey string) string {
	return filepath.Join(m.freshHomesRoot(), homeKey)
}

// freshHomesRoot is data/home-copies: xbind's own (data/ is masked in every
// sandbox) — the root every fresh home is bound and run in from, its path
// below walked without following a link (sandbox.Beneath, Cmd.Root; D257).
func (m *Manager) freshHomesRoot() string {
	return filepath.Join(m.Root, "data", homeCopiesDir)
}

// freshHomeAt answers WHERE homeKey's home for the tile src names lives:
// its layer directory (the home is a directory in it: copyMeta.Home). THE
// ONE PLACE this is decided — every bind, list and forget goes through it,
// or through the directory it names.
func (m *Manager) freshHomeAt(homeKey string, src signins.Source) (string, error) {
	if src.ID == "" || src.Tile == "" {
		return "", errors.New("the tile has no identity xbind can read")
	}
	return filepath.Join(m.homeCopiesRoot(homeKey), homeCopyID(src.ID)), nil
}

func (c *homeCopies) lock(dir string) func() {
	c.mu.Lock()
	if c.keys == nil {
		c.keys = map[string]*sync.Mutex{}
	}
	mu := c.keys[dir]
	if mu == nil {
		mu = &sync.Mutex{}
		c.keys[dir] = mu
	}
	c.mu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func readCopyMeta(dir string) (copyMeta, error) {
	var meta copyMeta
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return meta, err
	}
	return meta, json.Unmarshal(b, &meta)
}

func writeCopyMeta(dir string, meta copyMeta) error {
	meta.V = 2
	b, _ := json.MarshalIndent(meta, "", "  ")
	return fsutil.WriteFileAtomic(filepath.Join(dir, "meta.json"), append(b, '\n'), 0o600)
}

// plainDir reports p a directory reached without a link (Lstat).
func plainDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

// layerMeta reads dir's meta.json, or makes the layer and its meta.json
// for the tile src names (the layer's lock held). The recorded path
// follows the tile when it moved.
func layerMeta(dir string, src signins.Source) (copyMeta, error) {
	meta, err := readCopyMeta(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return meta, err
		}
		if !plainDir(dir) {
			return meta, fmt.Errorf("%s is not a directory", dir)
		}
		meta = copyMeta{V: 2, Tile: src.Tile, Name: src.Name, Ident: src.ID, Created: time.Now().UnixMilli()}
		return meta, writeCopyMeta(dir, meta)
	case err != nil:
		return meta, fmt.Errorf("its record is unreadable: %w", err)
	}
	if meta.Ident == src.ID && (meta.Tile != src.Tile || meta.Name != src.Name) {
		meta.Tile, meta.Name = src.Tile, src.Name // the tile was moved or renamed since
		_ = writeCopyMeta(dir, meta)
	}
	return meta, nil
}

// prepareFresh makes the fresh home of the layer at dir ready to bind and
// answers its directory (the layer's lock held): home/, an empty directory
// xbind makes, seeded with the skeleton by a confined run. A D245 layer in
// the same directory (upper/, work/) is left exactly as it is: never
// mounted, never changed. Nothing here removes anything.
func (c *homeCopies) prepareFresh(m *Manager, dir string, src signins.Source) (string, error) {
	if _, err := layerMeta(dir, src); err != nil {
		return "", err
	}
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if !plainDir(home) {
		return "", errors.New("its directory is not one xbind can use")
	}
	if marked(dir, "seeded") {
		return home, nil
	}
	// the skeleton put in by a confined run (never xbind's own process
	// writing into a home); again after a run that failed: nothing it put
	// there is overwritten
	if err := c.seed(m, home); err != nil {
		return "", fmt.Errorf("its skeleton could not be put in: %w", err)
	}
	return home, mark(dir, "seeded")
}

// seed puts the skeleton into the new fresh home at dir by a confined run:
// a tar stream of xbind's own embedded files, extracted without
// overwriting anything.
func (c *homeCopies) seed(m *Manager, dir string) error {
	if m.HomeSkeleton == nil {
		return nil
	}
	files := m.HomeSkeleton()
	if len(files) == 0 {
		return nil
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, n := range names {
		if n == "" || strings.Contains(n, "/") || n == "." || n == ".." {
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(files[n])), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := tw.Write(files[n]); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	// the home is named from data/home-copies (xbind's own) and walked from
	// there following no link (Cmd.Root, D257); what is in it is the
	// sessions' — tar overwrites nothing there, and sees nothing outside it
	return c.runConfined(confine.Cmd{Argv: []string{"tar", "-x", "-f", "-", "--skip-old-files", "--no-same-owner", "-C", dir},
		Root: m.freshHomesRoot(), Dir: dir, Stdin: &buf, Env: []string{"LC_ALL=C"}, Timeout: time.Minute, MaxOutput: 1 << 16})
}

func (c *homeCopies) runConfined(cmd confine.Cmd) error {
	c.mu.Lock()
	run := c.run
	c.mu.Unlock()
	if run != nil {
		return run(cmd)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmd.Timeout)
	defer cancel()
	_, err := confine.Run(ctx, cmd)
	return err
}

// acquire readies homeKey's fresh home on the tile src names for one
// session — making or seeding it under its lock — and counts the session on
// it. → the layer, the home's directory, and the release the
// session's end calls.
func (c *homeCopies) acquire(m *Manager, homeKey string, src signins.Source) (dir, home string, release func(), err error) {
	if dir, err = m.freshHomeAt(homeKey, src); err != nil {
		return "", "", nil, err
	}
	unlock := c.lock(dir)
	defer unlock()
	c.mu.Lock()
	removing := c.removing[dir]
	c.mu.Unlock()
	if removing {
		return "", "", nil, errors.New("it is being forgotten — try again in a moment")
	}
	if home, err = c.prepareFresh(m, dir, src); err != nil {
		return "", "", nil, err
	}
	c.mu.Lock()
	if c.refs == nil {
		c.refs = map[string]int{}
	}
	c.refs[dir]++
	c.mu.Unlock()
	var once sync.Once
	return dir, home, func() {
		once.Do(func() {
			c.mu.Lock()
			if c.refs[dir]--; c.refs[dir] <= 0 {
				delete(c.refs, dir)
			}
			c.mu.Unlock()
		})
	}, nil
}

// tell reports — once per fresh home — that a session should say what it
// is (first), and whether a copy of the home from before is kept beside it.
func (c *homeCopies) tell(dir string) (before, first bool) {
	unlock := c.lock(dir)
	defer unlock()
	if marked(dir, "told") || mark(dir, "told") != nil {
		return false, false
	}
	return keptFromBefore(dir), true
}

// live is how many sessions are on the fresh home at dir.
func (c *homeCopies) live(dir string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refs[dir]
}

// homeChoseFresh reports homeKey's answer "use a fresh home here" for the
// tile src names.
func (m *Manager) homeChoseFresh(homeKey string, src signins.Source) bool {
	dir, err := m.freshHomeAt(homeKey, src)
	if err != nil {
		return false
	}
	meta, err := readCopyMeta(dir)
	return err == nil && meta.Chosen != 0 && meta.Ident == src.ID
}

// ChooseFreshHome remembers homeKey's answer "use a fresh home here" for
// the tile src names (via: "sheet", "approval", "untrust"). The home itself
// is made by the next session there. The caller withdrew a trust first.
func (m *Manager) ChooseFreshHome(homeKey string, src signins.Source, via string) error {
	dir, err := m.freshHomeAt(homeKey, src)
	if err != nil {
		return err
	}
	unlock := m.copies.lock(dir)
	defer unlock()
	meta, err := layerMeta(dir, src)
	if err != nil {
		return err
	}
	meta.Chosen, meta.Via = time.Now().UnixMilli(), via
	slog.Info("audit", "event", "home.choose", "home", homeKey, "tile", src.Tile, "choice", HomeChoseFresh, "via", via)
	return writeCopyMeta(dir, meta)
}

// ClearHomeChoice forgets homeKey's answer "fresh" for the tile whose
// identity is ident — they trust it now: should that trust stop holding,
// they are asked again, with the tile as it is then. The home stays.
func (m *Manager) ClearHomeChoice(homeKey, ident string) {
	if ident == "" {
		return
	}
	dir := filepath.Join(m.homeCopiesRoot(homeKey), homeCopyID(ident))
	unlock := m.copies.lock(dir)
	defer unlock()
	meta, err := readCopyMeta(dir)
	if err != nil || meta.Chosen == 0 {
		return
	}
	meta.Chosen, meta.Via = 0, ""
	_ = writeCopyMeta(dir, meta)
}

// endCopySessions ends the live sessions on the fresh home at dir, saying
// why.
func (m *Manager) endCopySessions(dir, why string) int {
	n := 0
	for _, s := range m.sorted() {
		if s.home.dir == dir && s.claimEnd() {
			m.endForHome(s, why)
			n++
		}
	}
	return n
}

// HomeCopies lists homeKey's fresh homes, and the copies of their home
// kept from v0.3.82–85 (a row of their own each, Before), newest first,
// each with its size on disk (measured by a confined run, reused for
// copySizeTTL). A layer only answered for — no session made its home yet —
// is not listed.
func (m *Manager) HomeCopies(homeKey string) []HomeCopyInfo {
	return m.homeRows(homeKey, true)
}

func (m *Manager) homeRows(homeKey string, sized bool) []HomeCopyInfo {
	out := []HomeCopyInfo{}
	// an encrypted home's tile homes are in its volume (hometile.go): as
	// xbind's record has them, measured first when that is due
	stale := false
	if sized && m.Homes != nil {
		stale = m.measureVolume(homeKey)
	}
	vol, encrypted, err := m.volumeTiles(homeKey)
	if err != nil {
		slog.Warn("reading the tile homes of an encrypted home", "home", homeKey, "err", err)
	}
	left := map[string]string{}
	if encrypted {
		left = m.Homes.LeftTiles(homeKey)
	}
	ents, _ := os.ReadDir(m.homeCopiesRoot(homeKey))
	for _, e := range ents {
		dir := filepath.Join(m.homeCopiesRoot(homeKey), e.Name())
		if !e.IsDir() {
			continue
		}
		meta, gone, err := m.copyTile(dir)
		if err != nil {
			continue // (one in the volume is listed below, its tile not known)
		}
		row := HomeCopyInfo{ID: e.Name(), Tile: meta.Tile, Name: meta.Name, Created: meta.Created, Bytes: -1, Gone: gone, Chosen: meta.Chosen != 0}
		if t, ok := vol[e.Name()]; ok {
			home := volumeRow(row, t, stale)
			home.Sessions = m.copies.live(dir)
			out = append(out, home)
			delete(vol, e.Name())
		}
		if hasHome(dir) {
			home := row
			if encrypted { // a plaintext one, kept as it was: never mounted again
				home.ID, home.Kept, home.Chosen = e.Name()+keptID, true, false
				home.KeptWhy = left[e.Name()]
			} else {
				home.Sessions = m.copies.live(dir)
			}
			if sized {
				home.Bytes = m.copies.size(dir, homePart)
			}
			out = append(out, home)
		}
		if keptFromBefore(dir) {
			before := row
			before.ID, before.Before, before.Chosen = e.Name()+beforeID, true, false
			if sized {
				before.Bytes = m.copies.size(dir, beforePart)
			}
			out = append(out, before)
		}
	}
	// a tile home in the volume whose record here is gone (removed by hand,
	// or an unreadable meta.json): listed all the same, its tile not known
	for id, t := range vol {
		out = append(out, volumeRow(HomeCopyInfo{ID: id, Created: t.Since, Bytes: -1, Gone: true}, t, stale))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out
}

// HomeCopyKeys lists the home keys that have fresh homes (an admin's list
// of what is kept from accounts that no longer exist: the server knows
// which keys are accounts).
func (m *Manager) HomeCopyKeys() []string {
	var out []string
	ents, _ := os.ReadDir(filepath.Join(m.Root, "data", homeCopiesDir))
	for _, e := range ents {
		if sub, _ := os.ReadDir(filepath.Join(m.Root, "data", homeCopiesDir, e.Name())); e.IsDir() && len(sub) > 0 {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// copyTile reads the layer at dir and says where its tile is NOW. A fresh
// home is its tile's by identity: when the identity is no longer at the
// recorded path but a registered tile has it (the tile was moved or
// renamed), the recorded path follows it. gone: no registered tile has
// the identity, and the recorded path is absent or holds another
// directory — an identity that can't be read just now says nothing.
// Nothing here removes anything.
func (m *Manager) copyTile(dir string) (meta copyMeta, gone bool, err error) {
	meta, err = readCopyMeta(dir)
	if err != nil || m.TileIdentity == nil {
		return meta, false, err
	}
	at := ""
	absent := tileAbsent(m.Root, meta.Tile)
	if !absent {
		at = m.TileIdentity(meta.Tile)
	}
	if at == meta.Ident || (!absent && at == "") {
		return meta, false, nil // there, or not known
	}
	if m.TilePathOf != nil {
		if now := m.TilePathOf(meta.Ident); now != "" && now != meta.Tile {
			unlock := m.copies.lock(dir)
			defer unlock()
			if cur, err := readCopyMeta(dir); err == nil && cur.Ident == meta.Ident {
				cur.Tile = now
				if err := writeCopyMeta(dir, cur); err == nil {
					slog.Info("home: a fresh home follows its tile", "from", meta.Tile, "to", now)
				}
				return cur, false, nil
			}
		}
	}
	return meta, true, nil
}

// HomeCopyOn reports homeKey's fresh home on the tile src names, as its
// list shows it (unmeasured) — also one only answered for, which no
// session has made yet (forgetting it forgets the answer) — nil when
// there is none. Before says a copy of the home is kept from before for
// the tile (its own row in the list).
func (m *Manager) HomeCopyOn(homeKey string, src signins.Source) *HomeCopyInfo {
	dir, err := m.freshHomeAt(homeKey, src)
	if err != nil {
		return nil
	}
	meta, gone, err := m.copyTile(dir)
	if err != nil {
		return nil
	}
	info := &HomeCopyInfo{ID: filepath.Base(dir), Tile: meta.Tile, Name: meta.Name, Created: meta.Created, Bytes: -1, Sessions: m.copies.live(dir), Gone: gone,
		Before: keptFromBefore(dir), Chosen: meta.Chosen != 0}
	if vol, encrypted, _ := m.volumeTiles(homeKey); encrypted {
		// (Kept: a plaintext one is kept beside it, its own row in the list)
		_, info.Encrypted = vol[info.ID]
		info.Kept = hasHome(dir)
	}
	return info
}

// ErrNoHomeCopy: the person has no such fresh home.
var ErrNoHomeCopy = errors.New("no such home of yours on a tile")

// ForgetHomeCopy removes homeKey's home id — "forget this tile's home",
// what they set up there: the sessions on it are ended first (why says so
// in each), and home/ is removed by a confined run, with the answer kept
// for the tile. With the suffix ".before" it removes the copy of the home
// kept from v0.3.82–85 instead (upper/, work/, its stamp): never mounted,
// so no session ends. The layer itself goes once neither part is left. It
// answers the tile it was for and how many sessions it ended.
//
// It ENDS the sessions on it rather than refusing while one runs: the
// person asked for it to be gone. A start that is under way is waited for
// (it holds the layer's lock while it prepares the home), then ends itself
// as it registers (registered): no session is left on a home that was
// removed under it. One that takes longer than the wait to come up — a VM —
// makes the forget fail, with nothing removed.
func (m *Manager) ForgetHomeCopy(homeKey, id, why string) (tile string, ended int, err error) {
	layerID, before := strings.CutSuffix(id, beforeID)
	layerID, kept := strings.CutSuffix(layerID, keptID)
	if layerID == "" || filepath.Base(layerID) != layerID || layerID == "." || layerID == ".." || strings.Contains(layerID, beforeID) || strings.Contains(layerID, keptID) || (before && kept) {
		return "", 0, ErrNoHomeCopy
	}
	dir := filepath.Join(m.homeCopiesRoot(homeKey), layerID)
	// an encrypted home's tile homes are in its volume, and a plaintext one
	// beside it is kept (hometile.go): which the id names depends on it
	vol, encrypted, err := m.volumeTiles(homeKey)
	if err != nil {
		return "", 0, fmt.Errorf("where your homes on tiles are kept could not be read, so nothing was removed: %w", err)
	}
	_, inVolume := vol[layerID]
	meta, err := readCopyMeta(dir)
	switch {
	case encrypted && !before && !kept && (inVolume || (err == nil && meta.Chosen != 0)):
		if err != nil {
			meta = copyMeta{}
		}
		if !inVolume { // only the answer: forgotten with the layer's record
			unlock := m.copies.lock(dir)
			defer unlock()
			return meta.Tile, 0, m.forgetLayerRecord(homeKey, layerID, meta)
		}
		ended, err := m.forgetVolumeTile(homeKey, layerID, meta, why)
		return meta.Tile, ended, err
	case err != nil, before && !keptFromBefore(dir), kept && (!encrypted || !hasHome(dir)), !before && !kept && (encrypted || (!hasHome(dir) && meta.Chosen == 0)):
		return "", 0, ErrNoHomeCopy
	case kept:
		return meta.Tile, 0, m.forgetKept(homeKey, layerID, meta)
	}
	c := &m.copies
	if before {
		return meta.Tile, 0, m.forgetBefore(homeKey, layerID)
	}
	unlock := c.lock(dir) // a start that holds it is done first: its session is counted, or it failed
	c.mu.Lock()
	if c.removing == nil {
		c.removing = map[string]bool{}
	}
	if c.removing[dir] {
		c.mu.Unlock()
		unlock()
		return meta.Tile, 0, nil // another forget is at it
	}
	c.removing[dir] = true // no session starts on it from here on; one being opened ends as it registers
	c.mu.Unlock()
	unlock()
	defer func() {
		c.mu.Lock()
		delete(c.removing, dir)
		delete(c.sizes, dir+"\x00"+homePart)
		c.mu.Unlock()
	}()
	ended = m.endCopySessions(dir, why)
	deadline := time.Now().Add(forgetWait)
	for c.live(dir) > 0 {
		ended += m.endCopySessions(dir, why) // (one that registered since)
		if time.Now().After(deadline) {
			return meta.Tile, ended, errors.New("a session on this home is still starting or ending — nothing was removed; try again in a moment")
		}
		time.Sleep(20 * time.Millisecond)
	}
	unlock = c.lock(dir)
	defer unlock()
	if c.live(dir) > 0 { // (cannot be: nothing starts on a layer being forgotten)
		return meta.Tile, ended, errors.New("a session started on this home — nothing was removed; try again")
	}
	// the removal holds the person's plain use (homestore/plain.go): a
	// migration of their home — which takes this tile home with it — never
	// switches over while it runs, and one that switched over first is said
	// (the review's F2, F3)
	relPlain, err := m.forgetPlainUse(homeKey)
	if err != nil {
		return meta.Tile, ended, err
	}
	defer relPlain()
	if !keptFromBefore(dir) {
		// confined: what the tile's code wrote is never walked by xbind
		if err := m.removeLayer(dir); err != nil { // bind-ok: dir is data/home-copies/<key>/<id> (id checked a single name above) — data/ is xbind's, masked in every sandbox; a session writes inside the layer's home/, never an entry on the path
			return meta.Tile, ended, fmt.Errorf("it could not be removed: %w", err)
		}
	} else { // the copy kept from before stays, with the layer's record: only the home and xbind's marks for it go
		if err := m.removeLayer(filepath.Join(dir, "home")); err != nil { // bind-ok: the layer's home/, an entry xbind made in data/home-copies/<key>/<id> (data/ masked in every sandbox); a session writes inside it, never its entry
			return meta.Tile, ended, fmt.Errorf("it could not be removed: %w", err)
		}
		if err := removeMarks(dir, "seeded", "told"); err != nil {
			return meta.Tile, ended, fmt.Errorf("it could not be removed: %w", err)
		}
		if meta.Chosen != 0 { // forgotten with its home: the next session asks again
			meta.Chosen, meta.Via = 0, ""
			if err := writeCopyMeta(dir, meta); err != nil {
				return meta.Tile, ended, err
			}
		}
	}
	slog.Info("audit", "event", "home.copy.forget", "home", homeKey, "tile", meta.Tile, "ended", ended)
	return meta.Tile, ended, nil
}

// forgetBefore removes the copy of homeKey's home kept from v0.3.82–85 in
// the layer layerID (a single name, checked by ForgetHomeCopy) — its upper/
// and work/ by confined runs, its stamp — under the layer's lock (no
// session is on it: it is never mounted). The layer goes with it when it
// holds nothing else: no fresh home, no answer.
func (m *Manager) forgetBefore(homeKey, layerID string) error {
	dir := filepath.Join(m.homeCopiesRoot(homeKey), layerID)
	unlock := m.copies.lock(dir)
	defer unlock()
	defer func() {
		m.copies.mu.Lock()
		delete(m.copies.sizes, dir+"\x00"+beforePart)
		m.copies.mu.Unlock()
	}()
	meta, err := readCopyMeta(dir)
	if err != nil || !keptFromBefore(dir) {
		return nil // another forget was at it
	}
	if !hasHome(dir) && meta.Chosen == 0 && !m.copies.forgetting(dir) {
		if err := m.removeLayer(dir); err != nil { // bind-ok: dir is data/home-copies/<key>/<id> (id checked a single name by ForgetHomeCopy) — data/ is xbind's, masked in every sandbox; nothing of the layer is mounted (no home/ in it)
			return fmt.Errorf("it could not be removed: %w", err)
		}
	} else {
		for _, p := range []string{"upper", "work"} {
			if err := m.removeLayer(filepath.Join(dir, p)); err != nil { // bind-ok: upper/ and work/ of data/home-copies/<key>/<id>, entries an xbind of v0.3.82–85 made, in data/ (masked in every sandbox); mounted by nothing since D255, and an overlay wrote inside upper/, never its entry
				return fmt.Errorf("it could not be removed: %w", err)
			}
		}
		if err := removeMarks(dir, layers.OverlayFile); err != nil {
			return fmt.Errorf("it could not be removed: %w", err)
		}
	}
	slog.Info("audit", "event", "home.copy.forget", "home", homeKey, "tile", meta.Tile, "before", true)
	return nil
}

// removeMarks removes xbind's own files beside a layer's parts.
func removeMarks(dir string, names ...string) error {
	for _, f := range names {
		if err := os.Remove(filepath.Join(dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// forgetWait is how long a forget waits for the sessions on a fresh home
// to be gone (a var: tests shorten it).
var forgetWait = 20 * time.Second

// forgetting reports a layer that is being forgotten.
func (c *homeCopies) forgetting(dir string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.removing[dir]
}

// EndHomeCopySessions ends the sessions on homeKey's fresh homes (the
// account was deleted) and answers how many. The homes STAY: what a
// deleted account's sessions wrote is kept, listed to the workspace's
// admins, and removed only by their "forget" (ForgetHomeCopy with that key).
func (m *Manager) EndHomeCopySessions(homeKey, why string) int {
	n := 0
	root := m.homeCopiesRoot(homeKey)
	ents, _ := os.ReadDir(root)
	for _, e := range ents {
		n += m.endCopySessions(filepath.Join(root, e.Name()), why)
	}
	return n
}

// FollowHomeCopies holds every fresh home to where its tile is now: a tile
// that was moved or renamed takes its people's homes with it (copyTile).
// Called at boot and after a rescan that changed the tiles — off the watch
// loop: it reads every layer's meta.json. It REMOVES NOTHING: one whose
// tile is gone stays, for its person to see ("its tile is gone") and
// forget. It answers how many it looked at and how many are gone.
func (m *Manager) FollowHomeCopies() (seen, gone int) {
	m.copies.follow.Lock() // one at a time: a later rescan waits for an earlier one's look
	defer m.copies.follow.Unlock()
	root := filepath.Join(m.Root, "data", homeCopiesDir)
	homes, _ := os.ReadDir(root)
	for _, h := range homes {
		ents, _ := os.ReadDir(filepath.Join(root, h.Name()))
		for _, e := range ents {
			if _, g, err := m.copyTile(filepath.Join(root, h.Name(), e.Name())); err == nil {
				seen++
				if g {
					gone++
				}
			}
		}
	}
	return seen, gone
}

// tileAbsent reports that the workspace-relative path tile is positively
// not there: one of its components does not exist, and every component
// before it is a real directory (not a link to somewhere that may be
// unmounted, not something that could not be read). Any doubt is "no".
func tileAbsent(root, tile string) bool {
	at := root
	for _, c := range strings.Split(strings.Trim(filepath.ToSlash(tile), "/"), "/") {
		if c == "" || c == "." || c == ".." {
			return false
		}
		at = filepath.Join(at, c)
		fi, err := os.Lstat(at)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return true
		case err != nil || !fi.IsDir():
			return false // unreadable, a link, a file: not known
		}
	}
	return false
}

// writeNeedsHome answers a start that said it can ask, on a tile where its
// person has not answered which home they want: 409 {error, needsHome:
// the question, docs} — nothing was started.
func writeNeedsHome(w http.ResponseWriter, e *NeedsHomeError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": e.Error(), "needsHome": e.Question, "docs": HomeDocs})
}

// ErrMovedJustNow: a forget of a plaintext tile home met its person's
// home moved into its encrypted volume — with this tile home — just now.
var ErrMovedJustNow = errors.New("your home was moved into its encrypted volume just now, with this tile's home: nothing was removed — forget it again (it is the encrypted one now)")

// forgetPlainUse is a forget's hold on its person's plaintext home (none
// to take without a store, or for the root token's): released once the
// removal is done.
func (m *Manager) forgetPlainUse(homeKey string) (func(), error) {
	if m.Homes == nil || homeKey == "" {
		return func() {}, nil
	}
	rel, err := m.Homes.UsePlain(homeKey, homestore.Pin{})
	switch {
	case errors.Is(err, homestore.ErrNowEncrypted):
		return nil, ErrMovedJustNow
	case err != nil:
		return nil, fmt.Errorf("nothing was removed: %w", err)
	}
	return rel, nil
}
