package main

// overview.go — GET /overview: what is kept, for the tile's native view and
// card: each tile with how many versions, how much, the newest and how often
// they come, read from one listing of the bucket; and the backups that
// failed since (a failure is over when the next one of its key is stored).
//
// An archive key names its tile by a hash (xbind's, internal/util CompKey
// and TileKey): "apps~shop-1a2b3c4d" for a tile's archive, ".data.<k>",
// ".deployments.<k>.<name>" and ".partitions.<k>.<deployment>.<p>" for what
// belongs to it, k the tile's other hash. The first says the path itself
// unless it is long; the others are matched to the paths the first ones say.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// kept is what the bucket holds of one tile.
type kept struct {
	Tile     string `json:"tile"`          // its path; "" when no key says it
	Cut      bool   `json:"cut,omitempty"` // the path is longer: only its start is known
	Key      string `json:"key,omitempty"` // its own archive's key: GET /archive/{key}/versions
	Versions int    `json:"versions"`      // of its own archive
	Bytes    int64  `json:"bytes"`         // everything of it
	Last     int64  `json:"last"`          // the newest of its own archive (of anything of it, without one), unix ms
	Size     int64  `json:"size"`          // of that one
	Every    int64  `json:"every,omitempty"`
	People   int    `json:"people,omitempty"` // people whose own data is kept apart
	Data     int    `json:"data,omitempty"`   // versions of data archives beside its own

	times []time.Time
	who   map[string]bool
}

// failure is a backup that wasn't stored.
type failure struct {
	At    int64  `json:"at"` // unix ms
	Key   string `json:"key"`
	Tile  string `json:"tile,omitempty"`
	Error string `json:"error"`
	Count int    `json:"count"`
}

var (
	compKeyRe = regexp.MustCompile(`^(.+)-([0-9a-f]{8})$`)
	restKeyRe = regexp.MustCompile(`^\.(data|deployments|partitions)\.([0-9a-f]{32})(?:\.(.+))?$`)
)

// tileOf reads the path out of a tile's own archive key: whole when its hash
// agrees, else only how it begins (a path of over 24 characters is cut).
func tileOf(key string) (tile string, whole, ok bool) {
	m := compKeyRe.FindStringSubmatch(key)
	if m == nil {
		return "", false, false
	}
	tile = strings.ReplaceAll(m[1], "~", "/")
	h := sha256.Sum256([]byte(tile))
	return tile, hex.EncodeToString(h[:4]) == m[2], true
}

func tileKey(p string) string {
	h := sha256.Sum256([]byte("xbin-tile-key-v1\x00" + p))
	return hex.EncodeToString(h[:16])
}

// overviewOf groups a listing by tile, the one stored last first.
func overviewOf(prefix string, objs []s3obj) []*kept {
	by := map[string]*kept{} // by the tile's own key, else by the other hash
	hashes := map[string]*kept{}
	type rest struct {
		kind, tile, more string
		o                s3obj
	}
	var others []rest
	for _, o := range objs {
		key, file, ok := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(o.Key, strings.Trim(prefix, "/")), "/"), "/")
		if !ok || !strings.HasSuffix(file, ".tar") || strings.Contains(file, "/") {
			continue // a marker (.subkeys/…), or nothing of ours
		}
		if m := restKeyRe.FindStringSubmatch(key); m != nil {
			others = append(others, rest{m[1], m[2], m[3], o})
			continue
		}
		tile, whole, ok := tileOf(key)
		if !ok {
			continue
		}
		k := by[key]
		if k == nil {
			k = &kept{Tile: tile, Cut: !whole, Key: key}
			by[key] = k
			if whole {
				hashes[tileKey(tile)] = k
			}
		}
		k.Versions++
		k.Bytes += o.Size
		k.times = append(k.times, o.LastModified)
		if at := o.LastModified.UnixMilli(); at > k.Last {
			k.Last, k.Size = at, o.Size
		}
	}
	for _, r := range others {
		k := hashes[r.tile]
		if k == nil {
			k = &kept{}
			by["."+r.tile], hashes[r.tile] = k, k
		}
		k.Bytes += r.o.Size
		k.Data++
		if r.kind == "partitions" {
			if k.who == nil {
				k.who = map[string]bool{}
			}
			k.who[r.more] = true
		}
		if at := r.o.LastModified.UnixMilli(); k.Key == "" && at > k.Last {
			k.Last, k.Size = at, r.o.Size
		}
	}
	out := make([]*kept, 0, len(by))
	for _, k := range by {
		k.Every, k.People = every(k.times), len(k.who)
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b *kept) int {
		if a.Last != b.Last {
			return int(max(-1, min(1, b.Last-a.Last)))
		}
		return strings.Compare(a.Tile+a.Key, b.Tile+b.Key)
	})
	return out
}

// every is how far apart the last versions are, in seconds: the middle one
// of the last gaps, 0 for fewer than three versions.
func every(times []time.Time) int64 {
	if len(times) < 3 {
		return 0
	}
	slices.SortFunc(times, time.Time.Compare)
	if n := len(times) - 10; n > 0 {
		times = times[n:]
	}
	gaps := make([]time.Duration, len(times)-1)
	for i := range gaps {
		gaps[i] = times[i+1].Sub(times[i])
	}
	slices.Sort(gaps)
	return int64(gaps[len(gaps)/2] / time.Second)
}

// seen is the listing of the last minute and the failures.
var seen struct {
	sync.Mutex
	at     time.Time
	of     config
	tiles  []*kept
	loaded bool
	failed []failure
}

type jsonKV interface {
	GetJSON(key string, v any) error
	PutJSON(key string, v any) error
}

// failKV and changed are main's (tests replace them).
var (
	failKV  jsonKV = kv
	changed        = func() {}
)

// noted says how a backup of key went: err nil when it was stored.
func noted(key string, err error) {
	seen.Lock()
	loadFailed()
	seen.at = time.Time{} // the bucket changed
	n, count := len(seen.failed), 1
	seen.failed = slices.DeleteFunc(seen.failed, func(f failure) bool {
		if f.Key == key {
			count += f.Count
		}
		return f.Key == key
	})
	if err != nil {
		msg := err.Error()
		if r := []rune(msg); len(r) > 400 {
			msg = string(r[:400]) + "…"
		}
		f := failure{At: time.Now().UnixMilli(), Key: key, Error: msg, Count: count}
		if tile, _, ok := tileOf(key); ok {
			f.Tile = tile
		}
		seen.failed = append(seen.failed, f)
		if over := len(seen.failed) - 50; over > 0 {
			seen.failed = slices.Delete(seen.failed, 0, over)
		}
	}
	if err != nil || len(seen.failed) != n {
		_ = failKV.PutJSON("failures", seen.failed)
	}
	seen.Unlock()
	changed()
}

func loadFailed() { // seen held
	if !seen.loaded {
		seen.loaded = true
		_ = failKV.GetJSON("failures", &seen.failed)
	}
}

// overview: which tiles there are is for who may change this tile: who may
// only open it is told whether it is set up, no more.
func overview(w http.ResponseWriter, r *http.Request) {
	c := xbin.Caller(r)
	may := c.User == "" || c.UserCanWrite()
	s3, cfg, err := client()
	host := cfg.Endpoint
	if u, uerr := url.Parse(cfg.Endpoint); uerr == nil && u.Host != "" {
		host = u.Host
	}
	out := map[string]any{"configured": err == nil, "bucket": cfg.Bucket, "host": host, "mayChange": may}
	if err != nil || !may {
		xbin.WriteJSON(w, http.StatusOK, out)
		return
	}
	seen.Lock()
	loadFailed()
	failed, tiles := slices.Clone(seen.failed), seen.tiles
	old := seen.of != cfg || time.Since(seen.at) > time.Minute || r.URL.Query().Has("fresh")
	seen.Unlock()
	if old {
		pre := strings.Trim(cfg.Prefix, "/")
		if pre != "" {
			pre = path.Clean(pre) + "/"
		}
		at := time.Now()
		objs, lerr := s3.List(pre)
		if lerr != nil {
			out["error"] = lerr.Error()
			tiles = nil
		} else {
			tiles = overviewOf(pre, objs)
			seen.Lock()
			seen.at, seen.of, seen.tiles = at, cfg, tiles
			seen.Unlock()
		}
	}
	slices.Reverse(failed)
	total := int64(0)
	for _, k := range tiles {
		total += k.Bytes
	}
	if tiles == nil {
		tiles = []*kept{}
	}
	if failed == nil {
		failed = []failure{}
	}
	out["tiles"], out["failures"], out["bytes"] = tiles, failed, total
	_, _ = xbin.JSONETag(w, r, out)
}
