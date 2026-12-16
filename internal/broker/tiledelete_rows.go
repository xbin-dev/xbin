package broker

// tiledelete_rows.go — the stores of a delete that are rows in a file other
// tiles share, or state held in memory (D351): each is read and written into
// the step before it is removed, removed only while it is still what was
// recorded (a change meanwhile reads and records again), and put back
// without overwriting a row that is there now. A restore puts back only
// what grants no authority; bindings and grants, both directions, are
// offered (the record's Unbound) for the restorer to re-apply through the
// normal routes, which check them.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/limits"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/users"
)

// rowStore is one shared file's rows of a tile.
type rowStore struct {
	name string
	take func(c *delCtx, s *tiledelete.Step) error
	put  func(c *delCtx, s *tiledelete.Step) error
}

var rowStores = []rowStore{
	{"workspace", takeWorkspaceRows, putWorkspaceRows},
	{"users", takeUserRows, putUserRows},
	{"cron", takeCronRows, putCronRows},
	{"bus", takeBusRows, putBusRows},
	{"backup-schedule", takeBackupSchedule, putBackupSchedule},
	{"agent-levels", takeAgentLevel, putAgentLevel},
	{"tile-limits", takeTileLimits, putTileLimits},
	{"partition-limits", takePartitionLimits, putPartitionLimits},
}

func rowStoreNamed(name string) (rowStore, bool) {
	i := slices.IndexFunc(rowStores, func(r rowStore) bool { return r.name == name })
	if i < 0 {
		return rowStore{}, false
	}
	return rowStores[i], true
}

// record writes v as s's data and saves the journal: before any removal.
func (c *delCtx) record(s *tiledelete.Step, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.Data = raw
	return c.save()
}

// ---- xbin.json ----

// wsRows are the workspace manifest's rows naming a tile: grants either
// way, its bindings and every binding to it (each ref with its route
// config, the most it granted), its interface instances and ingress
// hosts, its lifecycle.
type wsRows struct {
	Grants    []registry.Grant     `json:"grants,omitempty"`
	Bindings  []tiledelete.Binding `json:"bindings,omitempty"`
	Instances map[string]string    `json:"instances,omitempty"`
	Hosts     []string             `json:"hosts,omitempty"`
	Lifecycle [2]string            `json:"lifecycle"`
}

// grantNames reports whether g names tile on either side: from it, to it,
// its code, one of its instances, or — when it roots its scope — one of
// its resources.
func grantNames(g registry.Grant, tile string, rootsScope bool) bool {
	tg := g.Target
	return g.From == tile || tg == tile || tg == "code:"+tile || strings.HasPrefix(tg, tile+"#") ||
		rootsScope && strings.HasPrefix(tg, resTarget{Scope: tile}.String())
}

func wsRowsOf(ws *registry.WorkspaceManifest, tile string, rootsScope bool) wsRows {
	var r wsRows
	for _, g := range ws.Grants {
		if grantNames(g, tile, rootsScope) {
			r.Grants = append(r.Grants, g)
		}
	}
	for _, comp := range slices.Sorted(maps.Keys(ws.Bindings)) {
		for _, slot := range slices.Sorted(maps.Keys(ws.Bindings[comp])) {
			for _, ref := range ws.Bindings[comp][slot] {
				prov := providerPath(ref.Ref)
				if comp != tile && prov != tile {
					continue
				}
				raw, _ := json.Marshal(ref)
				r.Bindings = append(r.Bindings, tiledelete.Binding{Consumer: comp, Slot: slot, Ref: raw, Provider: prov,
					Cap: ws.BindingCaps[comp][slot][ref.Ref], Mine: comp == tile})
			}
		}
	}
	r.Instances = maps.Clone(ws.IfaceInstances[tile])
	r.Hosts = slices.Clone(ws.IngressHosts[tile])
	r.Lifecycle = [2]string{ws.Lifecycle[tile], ws.LifecycleAt[tile]}
	return r
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func takeWorkspaceRows(c *delCtx, s *tiledelete.Step) error {
	b, t := c.b, c.t
	for try := 0; try < 8; try++ {
		ws := b.Reg.Workspace()
		want := wsRowsOf(&ws, t.Tile, t.RootsScope)
		if err := c.record(s, want); err != nil {
			return err
		}
		changed := false
		err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			if !sameJSON(wsRowsOf(ws, t.Tile, t.RootsScope), want) {
				changed = true // read again and record what is there now
				return
			}
			ws.Grants = slices.DeleteFunc(ws.Grants, func(g registry.Grant) bool { return grantNames(g, t.Tile, t.RootsScope) })
			delete(ws.Bindings, t.Tile)
			delete(ws.BindingCaps, t.Tile)
			for comp, slots := range ws.Bindings {
				for slot, refs := range slots {
					kept := slices.DeleteFunc(slices.Clone(refs), func(r registry.BindRef) bool { return providerPath(r.Ref) == t.Tile })
					switch {
					case len(kept) == len(refs):
					case len(kept) == 0:
						delete(slots, slot)
					default:
						slots[slot] = kept
					}
				}
				if len(slots) == 0 {
					delete(ws.Bindings, comp)
				}
			}
			delete(ws.IfaceInstances, t.Tile)
			delete(ws.IngressHosts, t.Tile)
			delete(ws.Lifecycle, t.Tile)
			delete(ws.LifecycleAt, t.Tile)
		})
		if err != nil {
			return err
		}
		if changed {
			continue
		}
		// what the restore offers back, and who must hear their wiring changed
		c.rec.Unbound.Grants, c.rec.Unbound.Bindings = nil, nil
		for _, g := range want.Grants {
			c.rec.Unbound.Grants = append(c.rec.Unbound.Grants, tiledelete.Grant{From: g.From, Target: g.Target, Role: g.Role, ApprovedBy: g.ApprovedBy, ApprovedAt: g.ApprovedAt})
		}
		c.rec.Unbound.Bindings = want.Bindings
		for _, bd := range want.Bindings {
			if bd.Mine && bd.Provider != t.Tile && !slices.Contains(c.touchedProviders, bd.Provider) {
				c.touchedProviders = append(c.touchedProviders, bd.Provider)
			}
			if !bd.Mine && bd.Consumer != "*" && !slices.Contains(c.touchedConsumers, bd.Consumer) {
				c.touchedConsumers = append(c.touchedConsumers, bd.Consumer)
			}
		}
		for _, g := range want.Grants {
			if g.From != t.Tile && !slices.Contains(c.touchedConsumers, g.From) {
				c.touchedConsumers = append(c.touchedConsumers, g.From)
			}
		}
		return c.save()
	}
	return errors.New("the workspace's grants and bindings of the tile kept changing")
}

// putWorkspaceRows puts the rows back: all of them for a rollback; for a
// restore only its own interface instances, ingress hosts and lifecycle
// row — its bindings and grants, both directions, are offered (Unbound).
func putWorkspaceRows(c *delCtx, s *tiledelete.Step) error {
	var r wsRows
	if s.Data == nil {
		return nil
	}
	if err := json.Unmarshal(s.Data, &r); err != nil {
		return err
	}
	t := c.t
	return c.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		if len(r.Instances) > 0 && ws.IfaceInstances[t.Tile] == nil {
			if ws.IfaceInstances == nil {
				ws.IfaceInstances = map[string]map[string]string{}
			}
			ws.IfaceInstances[t.Tile] = r.Instances
		}
		if len(r.Hosts) > 0 && ws.IngressHosts[t.Tile] == nil {
			if ws.IngressHosts == nil {
				ws.IngressHosts = map[string][]string{}
			}
			ws.IngressHosts[t.Tile] = r.Hosts
		}
		if r.Lifecycle[0] != "" {
			if ws.Lifecycle == nil {
				ws.Lifecycle = map[string]string{}
			}
			if ws.LifecycleAt == nil {
				ws.LifecycleAt = map[string]string{}
			}
			ws.Lifecycle[t.Tile], ws.LifecycleAt[t.Tile] = r.Lifecycle[0], r.Lifecycle[1]
		}
		if c.restoring {
			return
		}
		for _, g := range r.Grants {
			if !slices.ContainsFunc(ws.Grants, func(o registry.Grant) bool { return o.From == g.From && o.Target == g.Target && o.Role == g.Role }) {
				ws.Grants = append(ws.Grants, g)
			}
		}
		for _, bd := range r.Bindings {
			var ref registry.BindRef
			if json.Unmarshal(bd.Ref, &ref) != nil {
				continue
			}
			if ws.Bindings == nil {
				ws.Bindings = map[string]map[string]registry.Binding{}
			}
			if ws.Bindings[bd.Consumer] == nil {
				ws.Bindings[bd.Consumer] = map[string]registry.Binding{}
			}
			refs := ws.Bindings[bd.Consumer][bd.Slot]
			if slices.ContainsFunc(refs, func(o registry.BindRef) bool { return o.Ref == ref.Ref }) {
				continue
			}
			ws.Bindings[bd.Consumer][bd.Slot] = append(refs, ref)
			if bd.Cap != "" {
				if ws.BindingCaps == nil {
					ws.BindingCaps = map[string]map[string]map[string]string{}
				}
				if ws.BindingCaps[bd.Consumer] == nil {
					ws.BindingCaps[bd.Consumer] = map[string]map[string]string{}
				}
				if ws.BindingCaps[bd.Consumer][bd.Slot] == nil {
					ws.BindingCaps[bd.Consumer][bd.Slot] = map[string]string{}
				}
				ws.BindingCaps[bd.Consumer][bd.Slot][ref.Ref] = bd.Cap
			}
		}
	})
}

// ---- users.json ----

func takeUserRows(c *delCtx, s *tiledelete.Step) error {
	st := c.b.Users
	if st == nil {
		return nil
	}
	for try := 0; try < 8; try++ {
		want := st.TileEntriesOf(c.t.Tile)
		if err := c.record(s, want); err != nil {
			return err
		}
		ok, err := st.TakeTileEntries(c.t.Tile, want)
		if err != nil || ok {
			return err
		}
	}
	return errors.New("the tile's people's entries kept changing")
}

func putUserRows(c *delCtx, s *tiledelete.Step) error {
	st := c.b.Users
	if st == nil || s.Data == nil {
		return nil
	}
	var e users.TileEntries
	if err := json.Unmarshal(s.Data, &e); err != nil {
		return err
	}
	admin := !c.restoring || c.admin
	left, err := st.PutTileEntries(c.t.Tile, e, admin)
	c.leftOut = append(c.leftOut, left...)
	return err
}

// ---- cron, bus, backup schedules (main's registrations) ----

func takeCronRows(c *delCtx, s *tiledelete.Step) error {
	cr := c.b.cron
	if cr == nil {
		return nil
	}
	cr.mu.Lock()
	var jobs []cronJob
	for _, j := range cr.jobs {
		if j.Component == c.t.Tile {
			jobs = append(jobs, j)
		}
	}
	cr.mu.Unlock()
	slices.SortFunc(jobs, func(a, b cronJob) int { return strings.Compare(a.Name, b.Name) })
	if err := c.record(s, jobs); err != nil {
		return err
	}
	for _, j := range jobs {
		cr.remove(j.Component, j.Name)
	}
	if len(jobs) > 0 {
		cr.persist()
	}
	return nil
}

func putCronRows(c *delCtx, s *tiledelete.Step) error {
	var jobs []cronJob
	if c.b.cron == nil || s.Data == nil || json.Unmarshal(s.Data, &jobs) != nil || len(jobs) == 0 {
		return nil
	}
	var errs []error
	for _, j := range jobs {
		if !c.b.cron.known(j.Component, j.Name) {
			errs = append(errs, c.b.cron.add(j))
		}
	}
	c.b.cron.persist()
	return errors.Join(errs...)
}

func takeBusRows(c *delCtx, s *tiledelete.Step) error {
	bs := c.b.bus
	if bs == nil {
		return nil
	}
	subs := bs.forComponent(c.t.Tile)
	if err := c.record(s, subs); err != nil {
		return err
	}
	for _, sub := range subs {
		bs.remove(sub.Component, sub.Name)
	}
	if len(subs) > 0 {
		bs.persist()
	}
	return nil
}

func putBusRows(c *delCtx, s *tiledelete.Step) error {
	var subs []busSub
	if c.b.bus == nil || s.Data == nil || json.Unmarshal(s.Data, &subs) != nil || len(subs) == 0 {
		return nil
	}
	var errs []error
	for _, sub := range subs {
		errs = append(errs, c.b.bus.put(sub))
	}
	c.b.bus.persist()
	return errors.Join(errs...)
}

func takeBackupSchedule(c *delCtx, s *tiledelete.Step) error {
	cr := c.b.cron
	if cr == nil {
		return nil
	}
	cr.mu.Lock()
	sch, ok := cr.backups[c.t.Tile]
	cr.mu.Unlock()
	if !ok {
		return c.record(s, nil)
	}
	if err := c.record(s, sch); err != nil {
		return err
	}
	cr.removeBackup(c.t.Tile)
	cr.persistBackups()
	return nil
}

func putBackupSchedule(c *delCtx, s *tiledelete.Step) error {
	var sch backupSchedule
	if c.b.cron == nil || s.Data == nil || string(s.Data) == "null" || json.Unmarshal(s.Data, &sch) != nil || sch.Component == "" {
		return nil
	}
	c.b.cron.mu.Lock()
	_, there := c.b.cron.backups[sch.Component]
	c.b.cron.mu.Unlock()
	if there {
		return nil
	}
	if err := c.b.cron.addBackup(sch); err != nil {
		return err
	}
	c.b.cron.persistBackups()
	return nil
}

// ---- agent levels, tile limits, partition limits ----

func takeAgentLevel(c *delCtx, s *tiledelete.Step) error {
	b := c.b
	b.agentLv.mu.Lock()
	defer b.agentLv.mu.Unlock()
	lv := b.levelsLocked()
	if lv.broken != nil {
		return c.record(s, nil) // unreadable: nothing of it is written by anyone
	}
	rec, ok := lv.tiles[c.t.Tile]
	if !ok {
		return c.record(s, nil)
	}
	if err := c.record(s, rec); err != nil {
		return err
	}
	delete(lv.tiles, c.t.Tile)
	return b.saveLevelsLocked(lv)
}

func putAgentLevel(c *delCtx, s *tiledelete.Step) error {
	var rec agentLevelRec
	if s.Data == nil || string(s.Data) == "null" || json.Unmarshal(s.Data, &rec) != nil || rec.Level == "" {
		return nil
	}
	b := c.b
	b.agentLv.mu.Lock()
	defer b.agentLv.mu.Unlock()
	lv := b.levelsLocked()
	if lv.broken != nil {
		return nil
	}
	if _, there := lv.tiles[c.t.Tile]; there {
		return nil
	}
	lv.tiles[c.t.Tile] = rec
	return b.saveLevelsLocked(lv)
}

// tlRows are a tile's decisions in data/tile-limits.json: its own book and,
// when it roots its scope, its scope's (the disk quota).
type tlRows struct {
	Tile  *limits.Book `json:"tile,omitempty"`
	Scope *limits.Book `json:"scope,omitempty"`
	Key   string       `json:"scopeKey,omitempty"`
}

func takeTileLimits(c *delCtx, s *tiledelete.Step) error {
	b := c.b
	b.tl.mu.Lock()
	defer b.tl.mu.Unlock()
	cur := b.tlDocLocked()
	if !b.tl.read {
		return c.record(s, nil) // unreadable: defaults apply to every tile, nothing is written
	}
	r := tlRows{Tile: cur.Tiles[c.t.Tile]}
	if c.t.RootsScope {
		r.Key = limitScopeKey(c.t.Scope)
		r.Scope = cur.Scopes[r.Key]
	}
	if r.Tile == nil && r.Scope == nil {
		return c.record(s, nil)
	}
	if err := c.record(s, r); err != nil {
		return err
	}
	next := &limits.File{Schema: cur.Schema, Tiles: maps.Clone(cur.Tiles), Scopes: maps.Clone(cur.Scopes)}
	delete(next.Tiles, c.t.Tile)
	if r.Key != "" {
		delete(next.Scopes, r.Key)
	}
	return b.tlSaveLocked(next, false)
}

func putTileLimits(c *delCtx, s *tiledelete.Step) error {
	var r tlRows
	if s.Data == nil || string(s.Data) == "null" || json.Unmarshal(s.Data, &r) != nil {
		return nil
	}
	b := c.b
	b.tl.mu.Lock()
	defer b.tl.mu.Unlock()
	cur := b.tlDocLocked()
	if !b.tl.read {
		return nil
	}
	next := &limits.File{Schema: cur.Schema, Tiles: maps.Clone(cur.Tiles), Scopes: maps.Clone(cur.Scopes)}
	changed := false
	if r.Tile != nil && next.Tiles[c.t.Tile] == nil {
		if next.Tiles == nil {
			next.Tiles = map[string]*limits.Book{}
		}
		next.Tiles[c.t.Tile], changed = r.Tile, true
	}
	if r.Scope != nil && r.Key != "" && next.Scopes[r.Key] == nil {
		if next.Scopes == nil {
			next.Scopes = map[string]*limits.Book{}
		}
		next.Scopes[r.Key], changed = r.Scope, true
	}
	if !changed {
		return nil
	}
	return b.tlSaveLocked(next, false)
}

func takePartitionLimits(c *delCtx, s *tiledelete.Step) error {
	b := c.b
	b.plim.mu.Lock()
	defer b.plim.mu.Unlock()
	doc := b.limits()
	if b.plim.doc == nil {
		return c.record(s, nil) // unreadable
	}
	row, ok := doc.Tiles[c.t.Tile]
	if !ok {
		return c.record(s, nil)
	}
	if err := c.record(s, row); err != nil {
		return err
	}
	next := *doc
	next.Tiles = maps.Clone(doc.Tiles)
	delete(next.Tiles, c.t.Tile)
	if err := b.writePartitionLimits(&next); err != nil {
		return err
	}
	b.plim.doc = &next
	return nil
}

func putPartitionLimits(c *delCtx, s *tiledelete.Step) error {
	var row tileLimits
	if s.Data == nil || string(s.Data) == "null" || json.Unmarshal(s.Data, &row) != nil {
		return nil
	}
	b := c.b
	b.plim.mu.Lock()
	defer b.plim.mu.Unlock()
	doc := b.limits()
	if b.plim.doc == nil {
		return nil
	}
	if _, there := doc.Tiles[c.t.Tile]; there {
		return nil
	}
	next := *doc
	next.Tiles = maps.Clone(doc.Tiles)
	if next.Tiles == nil {
		next.Tiles = map[string]tileLimits{}
	}
	next.Tiles[c.t.Tile] = row
	if err := b.writePartitionLimits(&next); err != nil {
		return err
	}
	b.plim.doc = &next
	return nil
}

// ---- kv ----

// kvCopyRel is the record's copy of the tile's kv buckets.
func kvCopyRel(rec *tiledelete.Record) string {
	return tiledelete.HoldRel(tiledelete.Dir, rec.ID) + "/kv.db"
}

// kvBuckets names main's kv buckets of the tile's scope: res:<scope>/<name>,
// one name segment (a nested scope's are its own).
func (c *delCtx) kvBuckets() (*bolt.DB, []string, error) {
	db, err := c.b.scopeKV(c.t.Scope, "main", false)
	if err != nil || db == nil {
		return nil, nil, err
	}
	_, buckets, err := kvCount(db, []byte(resTarget{Scope: c.t.Scope}.String()))
	return db, buckets, err
}

// kvCopy copies the tile's buckets, value by value and still sealed (no key
// is needed), into the record's kv.db: bounded by the tile's own kv, which
// is small by design (values ≤ 1 MiB).
func (c *delCtx) kvCopy(s *tiledelete.Step) error {
	db, buckets, err := c.kvBuckets()
	if err != nil {
		return err
	}
	if err := c.record(s, buckets); err != nil {
		return err
	}
	if len(buckets) == 0 {
		return nil
	}
	dst, err := bolt.Open(filepath.Join(c.b.Reg.Root, filepath.FromSlash(kvCopyRel(c.rec))), 0o600, &bolt.Options{Timeout: 5 * time.Second})
	if err != nil {
		return err
	}
	defer dst.Close()
	return db.View(func(src *bolt.Tx) error {
		return dst.Update(func(dt *bolt.Tx) error {
			for _, name := range buckets {
				if err := copyBucket(src.Bucket([]byte(name)), dt, []byte(name)); err != nil {
					return fmt.Errorf("copying %s: %w", name, err)
				}
			}
			return nil
		})
	})
}

// kvDrop drops the copied buckets from data/kv.db (the copy is in the
// journal, done: the source side of a copy goes only after the copy).
func (c *delCtx) kvDrop(s *tiledelete.Step) error {
	var buckets []string
	for _, js := range c.rec.Journal {
		if js.Op == opKVCopy && js.Done {
			_ = json.Unmarshal(js.Data, &buckets)
		}
	}
	if err := c.record(s, buckets); err != nil {
		return err
	}
	db, _, err := c.kvBuckets()
	if err != nil || db == nil || len(buckets) == 0 {
		return err
	}
	return db.Update(func(tx *bolt.Tx) error {
		for _, name := range buckets {
			if err := tx.DeleteBucket([]byte(name)); err != nil && !errors.Is(err, bolt.ErrBucketNotFound) {
				return err
			}
		}
		return nil
	})
}

// kvPutBack copies the buckets back from the record's kv.db, each one data/
// kv.db hasn't now.
func (c *delCtx) kvPutBack(s *tiledelete.Step) error {
	var buckets []string
	if s.Data != nil {
		_ = json.Unmarshal(s.Data, &buckets)
	}
	if len(buckets) == 0 {
		return nil
	}
	copyPath := filepath.Join(c.b.Reg.Root, filepath.FromSlash(kvCopyRel(c.rec)))
	if _, err := os.Lstat(copyPath); err != nil {
		return fmt.Errorf("the kv copy is gone: %w", err)
	}
	src, err := bolt.Open(copyPath, 0o600, &bolt.Options{Timeout: 5 * time.Second, ReadOnly: true})
	if err != nil {
		return err
	}
	defer src.Close()
	db, err := c.b.scopeKV(c.t.Scope, "main", true)
	if err != nil {
		return err
	}
	return src.View(func(st *bolt.Tx) error {
		return db.Update(func(dt *bolt.Tx) error {
			for _, name := range buckets {
				if dt.Bucket([]byte(name)) != nil {
					continue // there again: a newer one stands
				}
				if err := copyBucket(st.Bucket([]byte(name)), dt, []byte(name)); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// bucketParent is what a bucket is made in: a transaction or a bucket.
type bucketParent interface {
	CreateBucketIfNotExists(name []byte) (*bolt.Bucket, error)
}

// copyBucket copies src, nested buckets included, into parent as name.
func copyBucket(src *bolt.Bucket, parent bucketParent, name []byte) error {
	if src == nil {
		return nil
	}
	dst, err := parent.CreateBucketIfNotExists(name)
	if err != nil {
		return err
	}
	return src.ForEach(func(k, v []byte) error {
		if v == nil {
			return copyBucket(src.Bucket(k), dst, k)
		}
		return dst.Put(bytes.Clone(k), bytes.Clone(v))
	})
}
