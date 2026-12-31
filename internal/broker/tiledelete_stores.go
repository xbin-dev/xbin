package broker

// tiledelete_stores.go — the one registry of a tile's stores that a delete
// moves into the holding area and a restore moves back (D351). Every
// store xbind keeps under a tile's path or a key derived from it is here,
// each with the paths of it a delete finds on disk now — what the delete
// renames, one journaled step a path — or, for rows in a shared file or
// state held in memory, a step kind of its own (tiledelete_steps.go). A
// test (TestDeleteStoresCoverEveryStore) fails when a store named by the
// registry's lists (nameStores, the stores a create moves aside, a scope's
// data) or the study's inventory has no entry here: a store someone adds
// later must not be left behind, readable by a new tile at the same path.
//
// Paths are workspace-relative, built from the tile's path and its keys
// only (CompKey, TileKey, ScopeKey, escS), and checked again by the mover
// (internal/tiledelete): inside the workspace, no link on the way.

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// delTarget is one delete's tile, its keys and holding roots.
type delTarget struct {
	Tile, CK, TK string
	// Scope is the tile's scope ("" none); RootsScope: the tile roots it,
	// so the scope's data is the tile's own and moves with it; OwnsMain:
	// main's namespace at today's keys is the scope's own (ownsMainData).
	Scope      string
	RootsScope bool
	OwnsMain   bool
	SK, EscS   string
	// xbinApart: .xbin is on another filesystem than data/, so its stores
	// go to .xbin/deleted/<id> (xhold); data/ stores and the tile's source
	// to data/deleted/<id> (hold).
	xbinApart   bool
	hold, xhold string
	// jobs are the tile's agent jobs, read before the delete forgets them
	// (their files move with the agent-jobs store)
	jobs []string
}

// deleteTarget reads tile's keys and where its stores go.
func (b *Broker) deleteTarget(tile string) (*delTarget, error) {
	c, ok := b.Reg.Component(tile)
	if !ok {
		return nil, refuse(404, "no such tile: %s", tile)
	}
	_, roots := b.Reg.Scope(tile)
	t := &delTarget{Tile: tile, CK: util.CompKey(tile), TK: util.TileKey(tile), Scope: c.Scope, RootsScope: roots,
		SK: scopeDataKey(tile), EscS: escS(tile)}
	if roots {
		t.Scope = tile
		t.OwnsMain = b.ownsMainData(tile)
	}
	if f := b.tdelHooks().JobsOf; f != nil {
		t.jobs = f(tile)
	}
	dd, ok1 := tiledelete.Device(b.Reg.Root, "data")
	xd, ok2 := tiledelete.Device(b.Reg.Root, ".xbin")
	t.xbinApart = ok1 && ok2 && dd != xd
	return t, nil
}

// setHolds names the holding roots of record id.
func (t *delTarget) setHolds(id string) {
	t.hold = tiledelete.HoldRel(tiledelete.Dir, id)
	t.xhold = t.hold
	if t.xbinApart {
		t.xhold = tiledelete.HoldRel(tiledelete.XbinDir, id)
	}
}

func (t *delTarget) holds() []string {
	if t.xhold != t.hold {
		return []string{t.hold, t.xhold}
	}
	return []string{t.hold}
}

// dataScope is the scope whose data the delete moves ("" none).
func (t *delTarget) dataScope() string {
	if t.RootsScope {
		return t.Tile
	}
	return ""
}

// heldAt is where the store at rel goes.
func (t *delTarget) heldAt(rel string) string {
	if strings.HasPrefix(rel, ".xbin/") {
		return tiledelete.TreeRel(t.xhold, rel)
	}
	return tiledelete.TreeRel(t.hold, rel)
}

// fileStore is one kind of store a delete renames: its name, the patterns
// it covers (for the coverage test and the docs), and the paths of it the
// tile has on disk now.
type fileStore struct {
	name   string
	covers []string
	paths  func(b *Broker, t *delTarget) []string
}

// lstat'd: the rels that exist (no link followed).
func (b *Broker) existing(rels ...string) []string {
	var out []string
	for _, rel := range rels {
		if _, err := os.Lstat(filepath.Join(b.Reg.Root, filepath.FromSlash(rel))); err == nil {
			out = append(out, rel)
		}
	}
	return out
}

// listDir lists the names in the workspace-relative directory rel (xbind's
// own: one listing, never a walk).
func (b *Broker) listDir(rel string) []os.DirEntry {
	ents, _ := os.ReadDir(filepath.Join(b.Reg.Root, filepath.FromSlash(rel))) // walk-ok: data/ and .xbin/ are xbind's own
	return ents
}

// deleteStores is the registry, in the order a delete moves them (the
// tile's source goes last, in a step of its own: deleteSteps).
var deleteStores = []fileStore{
	{"vault", []string{"data/vault/<CK>.json"}, func(b *Broker, t *delTarget) []string {
		return b.existing("data/vault/" + t.CK + ".json")
	}},
	{"vault-deployments", []string{"data/vault/.deployments/<TK>/"}, func(b *Broker, t *delTarget) []string {
		return b.existing("data/vault/" + deploymentsLevel + "/" + t.TK)
	}},
	{"vault-partitions", []string{deleteNamespaceCovers[4]}, func(b *Broker, t *delTarget) []string {
		return b.existing(vaultPartitionsRel(t.TK))
	}},
	{"backup-keys", []string{"data/vault/.backup-keys/<id>.json (the tile's)"}, func(b *Broker, t *delTarget) []string {
		keys, _ := b.backupKeys().list()
		var out []string
		for _, k := range keys {
			if k.Tile == t.Tile && k.Imported == "" {
				out = append(out, "data/vault/"+backupKeysDir+"/"+k.ID+".json")
			}
		}
		slices.Sort(out)
		return b.existing(out...)
	}},
	{"resources", []string{"data/resources/<SK>/", "data/resources-enc/<SK>/", "data/resource-types/<SK>/", ".xbin/resenc-left/<SK>/"}, func(b *Broker, t *delTarget) []string {
		if !t.OwnsMain {
			return nil
		}
		main, _ := scopeKeys(t.Scope, util.MainDeployment) // main's keys: never an error
		return b.existing(main.Enc, main.Plain, "data/resource-types/"+main.DirKey, plainLeftRel(main.DirKey))
	}},
	{"namespaces", append(slices.Clone(deleteNamespaceCovers[:4]), ".xbin/resenc-left/.deployments/<escS>/", ".xbin/resenc-left/.partitions/<escS>/"), func(b *Broker, t *delTarget) []string {
		if !t.RootsScope {
			return nil
		}
		return b.existing(deleteNamespaceRoots(t.Scope)...)
	}},
	{"deployments", []string{"data/deployments/<TK>.json", "data/deployments/<TK>/", "data/checkpoints/<TK>.git",
		"data/checkpoints/<TK>.view.git", ".xbin/deploy/<TK>/", "data/imports/<TK>.json", ".xbin/imports/<TK>.git"}, func(b *Broker, t *delTarget) []string {
		if f := b.tdelHooks().DeploymentPaths; f != nil {
			return b.existing(f(t.Tile)...)
		}
		return nil
	}},
	{"partitions", []string{"data/partitions/<TK>/", ".xbin/partition/<TK>/", ".xbin/term-part/<TK>/"}, func(b *Broker, t *delTarget) []string {
		return b.existing("data/"+partitionsDir+"/"+t.TK, ".xbin/partition/"+t.TK, ".xbin/term-part/"+t.TK)
	}},
	{"agent-history", []string{"data/agent-history/<home>/<CK>/", deleteNamespaceCovers[5]}, func(b *Broker, t *delTarget) []string {
		var out []string
		for _, h := range b.listDir("data/agent-history") {
			if !h.IsDir() {
				continue
			}
			if "data/agent-history/"+h.Name() == historyPartitionsRel {
				for _, pk := range b.listDir(historyPartitionsRel) {
					if pk.IsDir() {
						out = append(out, path.Join(historyPartitionsRel, pk.Name(), t.TK))
					}
				}
				continue
			}
			out = append(out, "data/agent-history/"+h.Name()+"/"+t.CK)
		}
		return b.existing(out...)
	}},
	{"agent-jobs", []string{"data/agent-jobs/<id>.json (the tile's)"}, func(b *Broker, t *delTarget) []string {
		h := b.tdelHooks()
		if h.JobFile == nil {
			return nil
		}
		var out []string
		for _, id := range t.jobs {
			out = append(out, h.JobFile(id))
		}
		return b.existing(out...)
	}},
	{"prefs", []string{"data/prefs/<user>/<CK>.json", "data/prefs/<user>/<DirKey>.json", "data/prefs/<user>/.deployments/<TK>/"}, func(b *Broker, t *delTarget) []string {
		var out []string
		for _, u := range b.listDir("data/prefs") {
			if !u.IsDir() {
				continue
			}
			dir := "data/prefs/" + u.Name()
			for _, f := range b.listDir(dir) {
				name, ok := strings.CutSuffix(f.Name(), ".json")
				if !ok || f.IsDir() {
					continue
				}
				if tk, isDir := util.DirKeyTile(name); name == t.CK || isDir && tk == t.CK {
					out = append(out, dir+"/"+f.Name())
				}
			}
			out = append(out, dir+"/"+deploymentsLevel+"/"+t.TK)
		}
		return b.existing(out...)
	}},
	{"prs", []string{"data/prs/<CK>/"}, func(b *Broker, t *delTarget) []string {
		return b.existing("data/prs/" + t.CK)
	}},
	{"backup-refs", []string{"data/backup-refs/<CK>.json", "data/backup-refs/partitions/<CK>.json"}, func(b *Broker, t *delTarget) []string {
		return b.existing("data/backup-refs/"+t.CK+".json", "data/backup-refs/partitions/"+t.CK+".json")
	}},
	{"runtime", []string{".xbin/env/<CK>/", ".xbin/build/<CK>/", ".xbin/cache/tile/<CK>/", ".xbin/log/<CK>.log"}, func(b *Broker, t *delTarget) []string {
		return b.existing(".xbin/env/"+t.CK, ".xbin/build/"+t.CK, ".xbin/cache/tile/"+t.CK, ".xbin/log/"+t.CK+".log")
	}},
	{"terminal-layers", []string{".xbin/term/<CK>/", ".xbin/term/<DirKey>/"}, func(b *Broker, t *delTarget) []string {
		out := []string{".xbin/term/" + t.CK}
		for _, e := range b.listDir(".xbin/term") {
			if tk, isDir := util.DirKeyTile(e.Name()); isDir && tk == t.CK {
				out = append(out, ".xbin/term/"+e.Name())
			}
		}
		return b.existing(out...)
	}},
}

// The stores a delete reaches by a step kind of its own, not a rename:
// rows in shared files and state kept in memory (tiledelete_steps.go), and
// the tile sandboxes, which tilesbx parks (their definitions and state,
// .xbin/sbx/<CK>). Named here for the coverage test.
var deleteStepStores = []string{
	"xbin.json: grants, bindings both ways, bindingCaps, ifaceInstances, ingressHosts, lifecycle, lifecycleAt",
	"data/users.json: owner, user and org entries, default visibility, chrome approval, access requests",
	"data/cron-jobs.json", "data/bus-subscriptions.json", "data/backup-schedule.json",
	"data/agent-levels.json", "data/tile-limits.json", "data/partition-limits.json",
	"data/kv.db: res:<SK>/<name> buckets",
	"data/sandboxes.json", ".xbin/sbx/<CK>/",
	"the deployments' and people's partitions' registrations held in memory",
	"the partition mode record held in memory",
	"the agent jobs held in memory", "the deployment record held in memory",
	"data/tile-names.json: the tile's names",
}

// storeOf names the store a held path came from (a record's journal).
func storeOf(rel string) string {
	for _, s := range deleteStores {
		for _, c := range s.covers {
			pre, _, _ := strings.Cut(c, "<")
			if pre != "" && strings.HasPrefix(rel, pre) {
				return s.name
			}
		}
	}
	return path.Base(rel)
}
