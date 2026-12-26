package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type memKV map[string][]byte

func (m memKV) GetJSON(k string, v any) error {
	if b, ok := m[k]; ok {
		return json.Unmarshal(b, v)
	}
	return xbin.ErrNotFound
}
func (m memKV) PutJSON(k string, v any) error { b, err := json.Marshal(v); m[k] = b; return err }

// noFailures starts the overview's state over, with a kv of its own.
func noFailures(t *testing.T) {
	t.Helper()
	prev := failKV
	failKV = memKV{}
	seen.Lock()
	seen.at, seen.tiles, seen.failed, seen.loaded = time.Time{}, nil, nil, false
	seen.Unlock()
	t.Cleanup(func() { failKV = prev })
}

// The keys here are xbind's own (internal/util CompKey, TileKey): a tile is
// named from its archive's key, and what else is kept of it goes with it.
func TestOverviewOf(t *testing.T) {
	day := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	const long, gone = "users~someone~a-very-lon-0a1b2c3d", "0123456789abcdef0123456789abcdef"
	var objs []s3obj
	for i := range 5 {
		objs = append(objs, s3obj{Key: fmt.Sprintf("pre/%s/v%d.tar", compKey("apps/shop"), i), Size: int64(100 + i), LastModified: day.Add(time.Duration(i) * 24 * time.Hour)})
	}
	objs = append(objs,
		s3obj{Key: "pre/.data." + tileKey("apps/shop") + "/v1.tar", Size: 1000, LastModified: day.Add(200 * time.Hour)},
		s3obj{Key: "pre/.partitions." + tileKey("apps/shop") + ".main.u-1/v1.tar", Size: 10, LastModified: day},
		s3obj{Key: "pre/.partitions." + tileKey("apps/shop") + ".main.u-1/v2.tar", Size: 10, LastModified: day},
		s3obj{Key: "pre/.partitions." + tileKey("apps/shop") + ".main.u-2/v1.tar", Size: 10, LastModified: day},
		s3obj{Key: "pre/" + long + "/v1.tar", Size: 7, LastModified: day},
		s3obj{Key: "pre/.deployments." + gone + ".dev/v1.tar", Size: 5, LastModified: day.Add(-time.Hour)},
		s3obj{Key: "pre/.subkeys/bk-1/" + compKey("apps/shop") + "/v1", LastModified: day},
		s3obj{Key: "pre/readme.txt", LastModified: day})
	got := overviewOf("pre/", objs)
	if len(got) != 3 {
		t.Fatalf("%d tiles", len(got))
	}
	s := got[0]
	if s.Tile != "apps/shop" || s.Cut || s.Versions != 5 || s.Bytes != 510+1000+30 || s.Size != 104 || s.Every != 86400 || s.People != 2 || s.Data != 4 || s.Last != day.Add(96*time.Hour).UnixMilli() {
		t.Errorf("apps/shop: %+v", s)
	}
	if l := got[1]; !l.Cut || l.Tile != "users/someone/a-very-lon" || l.Every != 0 {
		t.Errorf("a long path: %+v", l)
	}
	if g := got[2]; g.Tile != "" || g.Key != "" || g.Bytes != 5 {
		t.Errorf("one no key names: %+v", g)
	}
}

// compKey is a tile's archive key as xbind makes it, for a path short enough
// to stand in it whole.
func compKey(p string) string {
	h := sha256.Sum256([]byte(p))
	return strings.ReplaceAll(p, "/", "~") + "-" + hex.EncodeToString(h[:4])
}

// A backup that failed is said until one of the same tile is stored; the
// tiles are named to who may change this one only.
func TestOverviewFailures(t *testing.T) {
	noFailures(t)
	f, h := withFakeS3(t)
	get := func(level string) (out struct {
		Configured, MayChange bool
		Tiles                 []kept
		Failures              []failure
		Bytes                 int64
	}) {
		t.Helper()
		r := httptest.NewRequest("GET", "/overview?fresh=1", nil)
		if level != "" {
			r.Header.Set("X-XBin-User", "bob")
			r.Header.Set("X-XBin-User-Level", level)
		}
		w := httptest.NewRecorder()
		overview(w, r)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("GET /overview: %d %s", w.Code, w.Body)
		}
		return out
	}
	key := compKey("apps/x")
	put(t, h, key, "", []byte("plain tar"))
	f.failPut = "pre/"
	for range 2 {
		if w := call(t, h, "PUT", "/archive/"+key, "", []byte("x")); w.Code != http.StatusBadGateway {
			t.Fatalf("PUT: %d", w.Code)
		}
	}
	o := get("write")
	if !o.Configured || len(o.Tiles) != 1 || o.Tiles[0].Tile != "apps/x" || o.Bytes != 9 || len(o.Failures) != 1 || o.Failures[0].Tile != "apps/x" || o.Failures[0].Count != 2 || !strings.Contains(o.Failures[0].Error, "500") {
		t.Fatalf("%+v", o)
	}
	seen.Lock()
	seen.loaded, seen.failed = false, nil // a restart
	seen.Unlock()
	if o := get("write"); len(o.Failures) != 1 {
		t.Fatalf("after a restart: %+v", o.Failures)
	}
	if o := get("read"); !o.Configured || o.MayChange || o.Tiles != nil || o.Failures != nil {
		t.Fatalf("to a reader: %+v", o)
	}
	f.failPut = ""
	put(t, h, key, "", []byte("plain tar"))
	if o := get(""); len(o.Failures) != 0 || o.Tiles[0].Versions != 2 {
		t.Fatalf("after the next one: %+v", o)
	}
}
