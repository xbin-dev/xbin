package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tileicon"
	"github.com/xbin-dev/xbin/internal/users"
)

func iconPNG(t *testing.T, side int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func iconSVG(fill string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="` + fill + `"/></svg>`
}

// iconWorkspace: tiles with every kind of icon file, and a secret one.
func iconWorkspace(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"apps/a/xbin.json":      `{"icon": "calendar"}`,
		"apps/a/icon.svg":       iconSVG("#ff0000"),
		"apps/b/xbin.json":      `{}`,
		"apps/b/icon.png":       string(iconPNG(t, 256, color.NRGBA{0, 0, 255, 255})),
		"apps/none/xbin.json":   `{"icon": "mail"}`,
		"apps/bad/xbin.json":    `{}`,
		"apps/bad/icon.png":     string(iconPNG(t, 255, color.NRGBA{0, 0, 255, 255})),
		"apps/link/xbin.json":   `{}`,
		"apps/secret/xbin.json": `{"title": "Secret"}`,
		"apps/secret/icon.svg":  iconSVG("#00ff00"),
		".xbin/token":           "NOT-THE-TILES-owner-token\n",
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../.xbin/token", filepath.Join(root, "apps", "link", "icon.svg")); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.Load(root, false)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Reg: reg, Auth: a}
	s.Pol = testPolicy{}
	return s
}

var (
	iconOwner = auth.Principal{Owner: true}
	iconBob   = auth.Principal{UserID: "bob", Via: "session", User: &users.User{ID: "bob", Role: users.RoleUser,
		Tiles: map[string]string{"apps/a": users.LevelRead, "apps/b": users.LevelRead}}}
)

func iconGet(s *Server, url string, p auth.Principal, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", url, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))
	w := httptest.NewRecorder()
	switch {
	case strings.HasPrefix(url, "/api/xbin/tile-icon/check"):
		s.apiTileIconCheck(w, r)
	case strings.HasPrefix(url, "/api/xbin/tile-icon"):
		s.apiTileIcon(w, r)
	default:
		s.apiComponents(w, r)
	}
	return w
}

func iconRows(t *testing.T, s *Server, p auth.Principal) map[string]string {
	t.Helper()
	rec := iconGet(s, "/api/xbin/components", p, nil)
	var rows []struct {
		Path      string `json:"path"`
		Icon      string `json:"icon"`
		IconImage string `json:"iconImage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Path] = r.IconImage
	}
	return out
}

func TestTileIconRoute(t *testing.T) {
	s := iconWorkspace(t)
	rows := iconRows(t, s, iconOwner)
	for tile, has := range map[string]bool{"apps/a": true, "apps/b": true, "apps/secret": true, "apps/none": false, "apps/bad": false, "apps/link": false} {
		if (rows[tile] != "") != has {
			t.Fatalf("%s: iconImage %q", tile, rows[tile])
		}
	}
	tag := rows["apps/a"]

	rec := iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=64", iconOwner, nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	h := rec.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "private, no-cache" || h.Get("ETag") != `"`+tag+`-day-64"` ||
		!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("headers %v", h)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || img.Bounds().Dx() != 64 {
		t.Fatalf("%v %v", err, img)
	}
	if c := color.NRGBAModel.Convert(img.At(32, 32)).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Fatalf("pixel %v", c)
	}
	// immutable under its tag; revalidated otherwise
	rec = iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=64&v="+tag, iconOwner, nil)
	if rec.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("v=tag: %v", rec.Header())
	}
	if rec := iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=64&v=0123", iconOwner, nil); rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("v=old: %v", rec.Header())
	}
	if rec := iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=64", iconOwner, map[string]string{"If-None-Match": `"` + tag + `-day-64"`}); rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", rec.Code)
	}
	// ground: in the ETag, the same picture today
	night := iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=64&ground=night", iconOwner, nil)
	if night.Code != 200 || night.Header().Get("ETag") != `"`+tag+`-night-64"` || !bytes.Equal(night.Body.Bytes(), iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=64&ground=day", iconOwner, nil).Body.Bytes()) {
		t.Fatalf("night: %d %v", night.Code, night.Header())
	}
	for _, q := range []string{"size=17", "size=", "size=64&ground=dark", "size=64&ground=Night"} {
		if rec := iconGet(s, "/api/xbin/tile-icon?tile=apps/a&"+q, iconOwner, nil); rec.Code != 400 {
			t.Fatalf("%s: %d", q, rec.Code)
		}
	}
	// a PNG is served as xbind's encoding, at every size
	for _, n := range tileicon.Sizes {
		rec := iconGet(s, fmt.Sprintf("/api/xbin/tile-icon?tile=apps/b&size=%d", n), iconOwner, nil)
		cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if rec.Code != 200 || err != nil || cfg.Width != n {
			t.Fatalf("apps/b at %d: %d %v", n, rec.Code, err)
		}
	}
	// no icon, with the reason
	for tile, want := range map[string]string{
		"apps/none": "apps/none has no icon: put an icon.svg or icon.png at its root",
		"apps/bad":  "no icon: icon.png is 255×255",
		"apps/link": "no icon: icon.svg is a link that leaves the tile",
	} {
		rec := iconGet(s, "/api/xbin/tile-icon?tile="+tile+"&size=64", iconOwner, nil)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("%s: %d %s", tile, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "NOT-THE-TILES") {
			t.Fatal("the link's target reached the answer")
		}
	}
	// /tile-status's brief
	if b, _ := json.Marshal(s.TileIconBrief("apps/bad")); !strings.Contains(string(b), `"problem":"icon.png is 255×255`) {
		t.Fatalf("brief: %s", b)
	}
	if b := s.TileIconBrief("apps/none"); b != nil {
		t.Fatalf("brief of a tile without an icon: %v", b)
	}
	// the check: what bx icon prints
	rec = iconGet(s, "/api/xbin/tile-icon/check?tile=apps/a", iconOwner, nil)
	var chk iconCheck
	if err := json.Unmarshal(rec.Body.Bytes(), &chk); err != nil || chk.File != "icon.svg" || chk.Tag != tag || len(chk.Bytes) != len(tileicon.Sizes) || chk.Limits.SVGBytes != 64<<10 {
		t.Fatalf("check: %s", rec.Body)
	}
	rec = iconGet(s, "/api/xbin/tile-icon/check?tile=apps/none", iconOwner, nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), `"file"`) {
		t.Fatalf("check of none: %d %s", rec.Code, rec.Body)
	}
}

// TestTileIconInvisible: a tile the caller may not see answers exactly as a
// tile that doesn't exist — status, headers, body — before anything of it
// is opened; an element principal sees what its listing shows it (a
// backend: its own tile only); inbound X-XBin-* headers change nothing.
func TestTileIconInvisible(t *testing.T) {
	s := iconWorkspace(t)
	answer := func(rec *httptest.ResponseRecorder) string {
		return fmt.Sprint(rec.Code, rec.Header(), rec.Body.String())
	}
	instanceA := auth.Principal{Component: "apps/a", Via: "instance"}
	forged := map[string]string{"X-XBin-From": "apps/secret", "X-XBin-User": "root", "X-XBin-Owner": "1", "X-XBin-Component": "apps/secret"}
	for _, route := range []string{"/api/xbin/tile-icon?size=64&tile=", "/api/xbin/tile-icon/check?tile="} {
		for _, p := range []auth.Principal{iconBob, instanceA} {
			s.tileIcons() // made, so the counter below is the routes'
			before := tileiconOpens(s)
			ghost := answer(iconGet(s, route+"apps/ghost", p, nil))
			for _, hdr := range []map[string]string{nil, forged} {
				if got := answer(iconGet(s, route+"apps/secret", p, hdr)); got != ghost {
					t.Fatalf("%s as %+v: %s\nvs a tile that doesn't exist: %s", route, p.Via, got, ghost)
				}
			}
			if !strings.Contains(ghost, "404") || !strings.Contains(ghost, "no such tile") {
				t.Fatalf("ghost: %s", ghost)
			}
			if n := tileiconOpens(s); n != before {
				t.Fatalf("%d files opened for a tile the caller may not see", n-before)
			}
		}
	}
	// what each may see
	if rec := iconGet(s, "/api/xbin/tile-icon?size=16&tile=apps/a", iconBob, forged); rec.Code != 200 {
		t.Fatalf("bob, his tile: %d", rec.Code)
	}
	if rec := iconGet(s, "/api/xbin/tile-icon?size=16&tile=apps/a", instanceA, nil); rec.Code != 200 {
		t.Fatalf("a backend, its own tile: %d", rec.Code)
	}
	if rec := iconGet(s, "/api/xbin/tile-icon?size=16&tile=apps/b", instanceA, nil); rec.Code != 404 {
		t.Fatalf("a backend, another tile: %d", rec.Code)
	}
	// bob's listing: no row, so no icon, for the secret tile
	rows := iconRows(t, s, iconBob)
	if _, listed := rows["apps/secret"]; listed || rows["apps/a"] == "" {
		t.Fatalf("bob's rows %v", rows)
	}
	// a spelling that isn't the tile's path is no tile
	for _, q := range []string{"apps/a/", "/apps/a", "apps//a", "apps/a/../secret", "apps/a+dev"} {
		if rec := iconGet(s, "/api/xbin/tile-icon?size=16&tile="+q, iconOwner, nil); rec.Code != 404 {
			t.Fatalf("%q: %d", q, rec.Code)
		}
	}
}

func tileiconOpens(s *Server) int64 { return s.tileIcons().Opens() }

// TestTileIconEdited: an edited icon shows without a restart — at the
// next request by the file's identity, and in the listing once the
// watcher's save is noted.
func TestTileIconEdited(t *testing.T) {
	s := iconWorkspace(t)
	old := iconRows(t, s, iconOwner)["apps/a"]
	file := filepath.Join(s.Reg.Root, "apps", "a", "icon.svg")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(iconSVG("#0000ff")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, file); err != nil {
		t.Fatal(err)
	}
	if got := iconRows(t, s, iconOwner)["apps/a"]; got != old {
		t.Fatal("the listing read the tile again without a save noted")
	}
	rec := iconGet(s, "/api/xbin/tile-icon?tile=apps/a&size=16", iconOwner, nil)
	img, _ := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if c := color.NRGBAModel.Convert(img.At(8, 8)).(color.NRGBA); c != (color.NRGBA{0, 0, 255, 255}) {
		t.Fatalf("after the edit: %v", c)
	}
	newTag := strings.Split(strings.Trim(rec.Header().Get("ETag"), `"`), "-")[0]
	if newTag == old {
		t.Fatal("the tag didn't change")
	}
	s.Reg.NoteSaved([]string{"apps/a"}, time.Now())
	if got := iconRows(t, s, iconOwner)["apps/a"]; got != newTag {
		t.Fatalf("listing after the save: %q, want %q", got, newTag)
	}
	// an icon.svg beside the icon.png: the SVG wins
	if err := os.WriteFile(filepath.Join(s.Reg.Root, "apps", "b", "icon.svg"), []byte(iconSVG("#00ff00")), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Reg.NoteSaved([]string{"apps/b"}, time.Now())
	rec = iconGet(s, "/api/xbin/tile-icon/check?tile=apps/b", iconOwner, nil)
	if !strings.Contains(rec.Body.String(), `"file":"icon.svg"`) {
		t.Fatalf("both files: %s", rec.Body)
	}
}

// TestTileIconRouteConcurrent: many sizes of many tiles through the route
// at once while one tile's icon is replaced; every 200 is a PNG of the size
// asked whose ETag names the tag of what it shows. -race -count=20.
func TestTileIconRouteConcurrent(t *testing.T) {
	s := iconWorkspace(t)
	file := filepath.Join(s.Reg.Root, "apps", "a", "icon.svg")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			tmp := fmt.Sprintf("%s.%d", file, i)
			fill := []string{"#ff0000", "#0000ff"}[i%2]
			if err := os.WriteFile(tmp, []byte(iconSVG(fill)), 0o644); err != nil {
				t.Error(err)
				return
			}
			if err := os.Rename(tmp, file); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	seen := sync.Map{} // ETag → body
	var readers sync.WaitGroup
	for g := 0; g < 12; g++ {
		readers.Add(1)
		go func(g int) {
			defer readers.Done()
			for i := 0; i < 20; i++ {
				tile := []string{"apps/a", "apps/b", "apps/secret"}[(g+i)%3]
				n := tileicon.Sizes[(g*7+i)%len(tileicon.Sizes)]
				rec := iconGet(s, fmt.Sprintf("/api/xbin/tile-icon?tile=%s&size=%d", tile, n), iconOwner, nil)
				if rec.Code != 200 {
					t.Errorf("%s %d: %d %s", tile, n, rec.Code, rec.Body)
					return
				}
				cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
				if err != nil || cfg.Width != n {
					t.Errorf("%s %d: %v", tile, n, err)
					return
				}
				etag := rec.Header().Get("ETag")
				if prev, loaded := seen.LoadOrStore(etag, rec.Body.String()); loaded && prev.(string) != rec.Body.String() {
					t.Errorf("%s: one ETag, two pictures", etag)
					return
				}
			}
		}(g)
	}
	readers.Wait()
	close(stop)
	wg.Wait()
}
