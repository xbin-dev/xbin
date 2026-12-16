package nativepack

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
)

// MaxCached bounds the manifests kept in memory (each a few KB).
const MaxCached = 512

// Key names one pack: a tile, the deployment whose code it is, that code's
// root (a pinned checkpoint's materialized tree — content-addressed, so a
// deploy is a new key — or "" for the work tree) and a fingerprint of the
// inputs the registry and the workspace give it (entries, mobile.files,
// card, the import map).
type Key struct {
	Tile, Deployment, Root, Inputs string
}

// Fingerprint is the Inputs part of a Key for in.
func Fingerprint(in Input) string {
	j, _ := json.Marshal(in)
	sum := sha256.Sum256(j)
	return hex.EncodeToString(sum[:16])
}

// Cache keeps computed packs in memory, per Key and per tile generation.
// Nothing is computed until asked for (never at boot, upgrade or save);
// Invalidate — the watcher's save path, or a by-hash request that found
// other bytes — bumps a tile's generation and drops what it had, without
// opening a file. Computing a pack happens once per key at a time: callers
// asking meanwhile wait for that result.
type Cache struct {
	mu      sync.Mutex
	gen     map[string]uint64 // tile → generation
	epoch   uint64            // bumped by InvalidateAll
	entries map[ckey]*list.Element
	lru     *list.List // of *centry, most recent first
	flight  map[ckey]*flight
}

type ckey struct {
	Key
	gen, epoch uint64
}

type centry struct {
	k ckey
	m *Manifest
}

type flight struct {
	done chan struct{}
	m    *Manifest
	err  error
}

// NewCache returns an empty cache.
func NewCache() *Cache {
	return &Cache{gen: map[string]uint64{}, entries: map[ckey]*list.Element{}, lru: list.New(), flight: map[ckey]*flight{}}
}

// Get answers k's pack, computing it with build when the cache has none
// for k at the tile's current generation. A build that fails is not kept.
func (c *Cache) Get(k Key, build func() (*Manifest, error)) (*Manifest, error) {
	c.mu.Lock()
	ck := ckey{k, c.gen[k.Tile], c.epoch}
	if el, ok := c.entries[ck]; ok {
		c.lru.MoveToFront(el)
		m := el.Value.(*centry).m
		c.mu.Unlock()
		return m, nil
	}
	if f, ok := c.flight[ck]; ok {
		c.mu.Unlock()
		<-f.done
		return f.m, f.err
	}
	f := &flight{done: make(chan struct{})}
	c.flight[ck] = f
	c.mu.Unlock()

	f.m, f.err = build()

	c.mu.Lock()
	delete(c.flight, ck)
	// kept only if no invalidation came meanwhile: a build that started
	// before a save may have read the old bytes
	if f.err == nil && c.gen[k.Tile] == ck.gen && c.epoch == ck.epoch {
		c.entries[ck] = c.lru.PushFront(&centry{ck, f.m})
		for c.lru.Len() > MaxCached {
			old := c.lru.Back()
			c.lru.Remove(old)
			delete(c.entries, old.Value.(*centry).k)
		}
	}
	c.mu.Unlock()
	close(f.done)
	return f.m, f.err
}

// Peek is k's pack hash when it is computed at the tile's current
// generation; it computes nothing.
func (c *Cache) Peek(k Key) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[ckey{k, c.gen[k.Tile], c.epoch}]; ok {
		return el.Value.(*centry).m.Pack, true
	}
	return "", false
}

// Invalidate drops tile's packs: the next Get computes them again.
func (c *Cache) Invalidate(tile string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidateLocked(tile)
}

func (c *Cache) invalidateLocked(tile string) {
	c.gen[tile]++
	for k, el := range c.entries {
		if k.Tile == tile {
			c.lru.Remove(el)
			delete(c.entries, k)
		}
	}
}

// InvalidateAll drops every pack (the /vendor/ files changed: `make dev`
// serves web/ from disk).
func (c *Cache) InvalidateAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
	c.entries = map[ckey]*list.Element{}
	c.lru.Init()
}

// Heal is a by-hash request's report that the tile file rel now hashes to
// actual: a cached pack of tile that still lists another hash for it was
// built before a save the watcher never reported, and is dropped. A pack
// that lists actual (a client asking for an old hash) is right and stays,
// so no request can make xbind rebuild a pack that is current.
func (c *Cache) Heal(tile, rel, actual string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, el := range c.entries {
		if k.Tile != tile {
			continue
		}
		if f, ok := el.Value.(*centry).m.Files[rel]; ok && f.H != actual {
			c.invalidateLocked(tile)
			return
		}
	}
}

// HealVendor is Heal for /vendor/<name>: any pack listing another hash for
// it drops every pack (only `make dev` changes /vendor/ under a running
// xbind).
func (c *Cache) HealVendor(name, actual string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, el := range c.entries {
		if f, ok := el.Value.(*centry).m.Vendor["/vendor/"+name]; ok && f.H != actual {
			c.epoch++
			c.entries = map[ckey]*list.Element{}
			c.lru.Init()
			return
		}
	}
}
