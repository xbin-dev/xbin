package boot

// sandboxes.go — GET /api/xbin/sandboxes: every sandbox xbind runs, how the
// host can run them, and what the sandbox layer refused or failed at (D112;
// the admin console's runtime → sandboxes tab). And the at-limit alerts of
// the sessions with a cgroup leaf of their own.
//
// Rows follow the registry's name rule (D127j): main's backend rows are what
// they were before tile deployments; another deployment's carry its name,
// under the tile's path, with stats of its own leaf (D127h).

import (
	"cmp"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/hostkernel"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tilesbx"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vm"
)

// sandboxScope is what a caller of GET /sandboxes may see.
type sandboxScope struct {
	all     bool   // the host's health too
	tile    string // one tile's ("" = every tile)
	dep     string // one deployment's ("" = every deployment's; "main" = main's)
	manager bool   // a manager tile: its own tile sandboxes, nothing of the host's
	long    bool   // ?long=1: active carries the day's points (D323)
}

// sandboxScopeOf: a manager tile's backend (cap:sandboxes) sees its own
// tile sandboxes (D120); an admin sees everything (?tile= and ?deployment=
// narrow); anyone else, nothing.
func (st *State) sandboxScopeOf(p auth.Principal, q url.Values) (sandboxScope, bool) {
	if st.TileSbx != nil && st.TileSbx.Manages(p) {
		return sandboxScope{manager: true}, true
	}
	if st.Broker.IsAdmin(p) {
		return sandboxScope{all: true, tile: strings.Trim(q.Get("tile"), "/"), dep: q.Get("deployment"), long: q.Get("long") == "1"}, true
	}
	return sandboxScope{}, false
}

// badDeploymentName is the error catalogue's text for a malformed name.
const badDeploymentName = `deployment names are lowercase letters, digits and "-", start with a letter, at most 24 characters`

func (st *State) registerSandboxAPI(srv *server.Server) {
	srv.RegisterAPI("GET /sandboxes", func(w http.ResponseWriter, r *http.Request) {
		sc, ok := st.sandboxScopeOf(auth.PrincipalOf(r), r.URL.Query())
		switch {
		case !ok:
			http.Error(w, "admin only", http.StatusForbidden)
		case sc.manager:
			st.TileSbx.ServeList(w, r)
		case sc.dep != "" && !util.DeploymentNameOK(sc.dep):
			server.WriteError(w, http.StatusBadRequest, badDeploymentName, "/docs/protocol.md")
		default:
			server.WriteJSON(w, http.StatusOK, st.sandboxesView(sc))
		}
	})
}

// sandboxRow is a registry entry as the admin sees it.
type sandboxRow struct {
	sbx.Entry
	Class  sbx.Class `json:"class"`            // apps | terminals | sub (sbx.ClassOf, D323)
	Owner  string    `json:"owner,omitempty"`  // the tile's owner (users store)
	Name   string    `json:"name,omitempty"`   // a session's tab name
	Status string    `json:"status,omitempty"` // an agent session's
	// Personal: a person's terminal or agent session on a partitioned tile
	// (listed without its name, PD-09); the admin console labels it.
	Personal bool `json:"personal,omitempty"`
	// Of a session on several tiles (D441): who owns them, each once, the
	// first tile's first; and the memory its leaf holds it to, in bytes.
	Owners    []string      `json:"owners,omitempty"`
	MemMax    int64         `json:"memMax,omitempty"`
	UptimeSec int64         `json:"uptimeSec"`
	Stats     *sandboxStats `json:"stats,omitempty"`
}

// sandboxStats is a row's latest sample. Scope "tile": a main backend's —
// its tile's, or, while the tile runs another deployment, its own leaf's —
// shared by its generations (count it once per leaf); "deployment": another
// deployment's backend leaf, the same way; "sandbox": the session's own.
type sandboxStats struct {
	CPU   float64 `json:"cpu"`
	Mem   int64   `json:"mem"`
	Pids  int64   `json:"pids"`
	Scope string  `json:"scope"`
}

// vmView is the VM half of the health: what the probe found, the policy as
// effective and as stored (zero = default), and what running VMs hold — in
// all, the part tile sandboxes hold (their sub-budget), per tile, and, by
// none of them, what the sessions on several tiles hold (nil: no VM).
type vmView struct {
	vm.Health
	Policy    vm.Policy           `json:"policy"`
	Stored    vm.Policy           `json:"stored"`
	Used      vm.Usage            `json:"used"`
	UsedTiles vm.Usage            `json:"usedTiles"`
	UsedBy    map[string]vm.Usage `json:"usedBy"`
	Several   *vm.Usage           `json:"usedSeveral,omitempty"`
}

// sandboxDisk is a VM disk on the host: a tile's terminal layer's (kind
// terminal), a tile sandbox's (kind tile, with its sandbox's name and uid,
// from its state dir's `<name>.<uid>`) — both carry the tile's CompKey — or
// a person's terminal layer on a partitioned tile (kind person-terminal,
// carrying the tile's TileKey and no person id).
type sandboxDisk struct {
	vm.Disk
	Tile  string `json:"tile,omitempty"` // "" = no tile has that key now
	InUse bool   `json:"inUse"`
}

// disks are listed at most every 15 s (a glob and a stat per disk, over the
// terminal layers and the tile sandboxes).
var sandboxDisks struct {
	sync.Mutex
	at   time.Time
	list []vm.Disk
}

func (st *State) listDisks() []vm.Disk {
	sandboxDisks.Lock()
	defer sandboxDisks.Unlock()
	if sandboxDisks.list == nil || time.Since(sandboxDisks.at) > 15*time.Second {
		sandboxDisks.list, sandboxDisks.at = vm.ListDisks(st.WS), time.Now()
	}
	return sandboxDisks.list
}

func (st *State) sandboxesView(sc sandboxScope) map[string]any {
	f := sbx.Filter{Tile: sc.tile, Deployment: sc.dep}
	entries := st.Sbx.List(f)
	bySandbox, byTile, cg := st.Run.SandboxStats()
	split, byGen := st.deploymentStats(sc.tile)
	owners := st.Users.Owners()
	rows := make([]sandboxRow, 0, len(entries))
	disksInUse := map[string]bool{}
	for _, e := range entries {
		row := sandboxRow{Entry: e, Class: sbx.ClassOf(e), Owner: owners[e.Tile], UptimeSec: int64(time.Since(e.Started).Seconds())}
		if e.Disk != "" {
			disksInUse[e.Disk] = true
		}
		row.Stats = statsOf(e, bySandbox, byTile, split, byGen)
		switch e.Kind {
		case sbx.Tile: // a tile sandbox (D120): its name, its own leaf's sample
			row.Name = e.Name
		case sbx.Backend:
			row.Net = st.Broker.NetLabel(e.Tile).Effective
		default:
			if info, ok := st.Term.Info(e.ID); ok {
				row.Name, row.Status = info.Name, info.Status
				if info.Personal() {
					row.Name, row.Personal = "", true // a person's session on a partitioned tile: no name in the admin's view (PD-09)
				}
			}
		}
		if len(e.Tiles) > 0 {
			row.Owners, row.MemMax = ownersOf(e.Tiles, owners), st.Run.LeafMemMax(e)
		}
		rows = append(rows, row)
	}
	tiles := map[string]string{}  // layer key → tile
	people := map[string]string{} // a person layer's tile key (vm.DiskPersonTerminal) → tile
	for _, c := range st.Reg.Components() {
		tiles[util.CompKey(c.Path)] = c.Path
		people[util.TileKey(c.Path)] = c.Path
	}
	disks := []sandboxDisk{}
	for _, d := range st.listDisks() {
		t := tiles[d.Key]
		if ck, dir := util.DirKeyTile(d.Key); t == "" && dir {
			t = tiles[ck] // a directory's layer inside the tile (util.DirKey)
		}
		if d.Kind == vm.DiskPersonTerminal {
			t = people[d.Key]
		}
		if sc.tile != "" && t != sc.tile {
			continue
		}
		disks = append(disks, sandboxDisk{Disk: d, Tile: t, InUse: disksInUse[d.Path]})
	}
	out := map[string]any{
		"sandboxes": rows, "disks": disks, "failures": st.Sbx.Failures(f),
		"failureCounts": st.Sbx.FailureCounts(), "cgroup": cg, "intervalSec": 2,
		"tileSandboxes": []tilesbx.AdminRow{},
	}
	if sc.all { // every class, counted now, and the sampler's history (D323): the whole registry's, whatever ?tile= narrows
		out["active"] = st.Run.ActiveSandboxes(sc.long)
	}
	if st.TileSbx != nil { // every tile sandbox definition: stopped ones, and those of removed tiles
		out["tileSandboxes"] = st.TileSbx.AdminList(sc.tile)
	}
	if sc.dep != "" {
		out["deployment"] = sc.dep // the echo (12-compat NP-12-2)
	}
	if sc.all {
		out["health"] = map[string]any{
			"isolation":     st.isolationHealth(),
			"tileSandboxes": st.tileSandboxHealth(),
			"vm": vmView{Health: st.VM.Health(), Policy: st.VM.Policy(), Stored: st.VM.StoredPolicy(),
				Used: st.VM.Used(), UsedTiles: st.VM.UsedTiles(), UsedBy: st.VM.UsedBy(), Several: severalUsage(st.VM)},
		}
	}
	return out
}

// ownersOf is who owns tiles, each once, in the tiles' order.
func ownersOf(tiles []string, owners map[string]string) []string {
	var out []string
	for _, t := range tiles {
		if o := cmp.Or(owners[t], "workspace"); !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

// severalUsage is what the VMs of sessions on several tiles hold, nil for
// none.
func severalUsage(m *vm.Manager) *vm.Usage {
	if u := m.UsedSeveral(); u.VMs > 0 {
		return &u
	}
	return nil
}

// statsOf is registry row e's latest sample (GET /sandboxes' stats, and
// the tile Runtime view's usage, D387): a tile sandbox's and a session's
// own; a backend's, its tile's — or, on a tile that runs a deployment or a
// partition beyond main (split), its leaf's (deploymentStats). nil before
// the sampler has one.
func statsOf(e sbx.Entry, bySandbox, byTile map[string]runner.StatsPoint, split map[string]bool, byGen map[string]*sandboxStats) *sandboxStats {
	if e.Kind == sbx.Backend {
		if split[e.Tile] {
			return byGen[genStatsKey(e)]
		}
		if p, ok := byTile[e.Tile]; ok {
			return &sandboxStats{CPU: p.CPU, Mem: p.Mem, Pids: p.Pids, Scope: "tile"}
		}
		return nil
	}
	if p, ok := bySandbox[e.ID]; ok {
		return &sandboxStats{CPU: p.CPU, Mem: p.Mem, Pids: p.Pids, Scope: "sandbox"}
	}
	return nil
}

// deploymentStats samples the backends of the tiles that run a deployment
// beyond main (split; tile "" = every tile): each deployment's generations by
// the leaf they share — main's with scope "tile", the others' "deployment"
// — so a tile's leaves each count once and main's row never repeats another
// deployment's use. Zero-state and main-only tiles keep their tile's series.
func (st *State) deploymentStats(tile string) (split map[string]bool, byGen map[string]*sandboxStats) {
	backends := st.Sbx.List(sbx.Filter{Tile: tile, Kind: sbx.Backend})
	split = map[string]bool{}
	for _, e := range backends {
		if e.Deployment != "" || e.Partition != "" { // a person's partition's leaf is its own too
			split[e.Tile] = true
		}
	}
	byGen = map[string]*sandboxStats{}
	if len(split) == 0 {
		return split, byGen
	}
	var gens []sbx.Entry
	for _, e := range backends {
		if split[e.Tile] {
			gens = append(gens, e)
		}
	}
	now := time.Now()
	scopes := map[string]string{}
	for _, e := range gens {
		switch {
		case e.Partition != "":
			scopes[genStatsKey(e)] = "partition"
		case e.Deployment != "":
			scopes[genStatsKey(e)] = "deployment"
		default:
			scopes[genStatsKey(e)] = "tile"
		}
	}
	for k, u := range st.Run.GenUsage(gens, genStatsKey) {
		byGen[k] = &sandboxStats{CPU: genCPURate(k, u.CPUUsec, now), Mem: u.MemCurrent, Pids: u.PidsCurrent, Scope: scopes[k]}
	}
	return split, byGen
}

// genStatsKey groups a backend generation with the others of its deployment
// that share its leaf.
func genStatsKey(e sbx.Entry) string {
	return e.Tile + "\x00" + e.Deployment + "\x00" + e.Partition + "\x00" + e.Leaf
}

// genCPU keeps each deployment stats group's last CPU reading: its rate is
// taken between two polls (the tab polls every intervalSec), and a poll
// within a second of the last repeats its rate.
var genCPU struct {
	sync.Mutex
	last map[string]cpuReading
}

type cpuReading struct {
	at   time.Time
	usec int64
	pct  float64
}

// genCPURate is group k's CPU, percent of one core, since its last reading.
func genCPURate(k string, usec int64, now time.Time) float64 {
	genCPU.Lock()
	defer genCPU.Unlock()
	if genCPU.last == nil {
		genCPU.last = map[string]cpuReading{}
	}
	for key, r := range genCPU.last {
		if now.Sub(r.at) > time.Minute {
			delete(genCPU.last, key)
		}
	}
	prev, ok := genCPU.last[k]
	dt := now.Sub(prev.at).Seconds()
	if ok && dt < 1 {
		return prev.pct
	}
	pct := 0.0
	if ok && usec >= prev.usec {
		pct = math.Round(float64(usec-prev.usec)/dt/1e4*10) / 10 // µs/s → % of one core
	}
	genCPU.last[k] = cpuReading{at: now, usec: usec, pct: pct}
	return pct
}

// isolationHealth is how isolated this workspace's sandboxes are: tier 3
// (--isolate: every backend and terminal sandboxed), 2 (per-scope uids),
// 1 (none), and the pieces behind it.
func (st *State) isolationHealth() map[string]any {
	iso := st.isolationInfo()
	tier := 1
	switch {
	case st.Run.Isolate:
		tier = 3
	case iso["scopeUids"] == true:
		tier = 2
	}
	iso["tier"] = tier
	iso["cgroup"] = st.Run.Cgroup.Enabled()
	if why := st.cgroups.Why(); why != "" {
		iso["cgroupNote"] = why
	}
	if st.Run.Isolate {
		iso["uidRange"], iso["uidRangeNote"] = st.uidRange, st.uidRangeNote
	}
	return iso
}

// isolationInfo is the part of /runtime's host that says how sandboxes are
// built here.
func (st *State) isolationInfo() map[string]any {
	return map[string]any{
		"isolate": st.Run.Isolate, "rootfs": st.Run.Rootfs, "scopeUids": st.Cfg.ScopeUIDs && st.priv.Euid() == 0,
		"protections": sandbox.DetectProtections(), // terminal mount/read guard availability
		"hostKernel":  hostKernelState(),           // running kernel vs installed ones: a reboot pending?
	}
}

// hostKernel is the host kernel's patch state (internal/hostkernel), read
// at most every 30 s: the runtime views poll every 2.
var hostKernel struct {
	sync.Mutex
	at time.Time
	st hostkernel.State
}

func hostKernelState() hostkernel.State {
	hostKernel.Lock()
	defer hostKernel.Unlock()
	if hostKernel.at.IsZero() || time.Since(hostKernel.at) > 30*time.Second {
		hostKernel.st, hostKernel.at = hostkernel.Probe("/", kernelRelease()), time.Now()
	}
	return hostKernel.st
}

// sessionLimitAlerts is the at-limit alerts of the sessions with a cgroup
// leaf of their own (a VM's, a restricted user's; D112) — delta-tracked per
// leaf like the tiles', and forgotten once the session is gone. atLimit
// reads a leaf's counts (cgroup.Manager.AtLimit).
func sessionLimitAlerts(atLimit func(sbx.Entry) (mem, pids int64, ok bool), reg *sbx.Registry, lastMem, lastPids map[string]int64) []broker.Alert {
	var out []broker.Alert
	seen := map[string]bool{}
	for _, e := range reg.List(sbx.Filter{}) {
		if e.Kind == sbx.Backend || e.Leaf == "" {
			continue // a backend is its tile's (the caller's loop)
		}
		seen[e.Leaf] = true
		mem, pids, ok := atLimit(e)
		if !ok {
			continue
		}
		say := func(kind, what string) {
			a := broker.Alert{Level: "warn", Kind: kind, Tile: e.Tile, Message: sessionWhat(e) + what}
			if len(e.Tiles) > 0 {
				a.Several = &broker.SeveralAlert{Tiles: e.Tiles, Message: sessionOn(e, tilesNamed(e.Tiles)) + what}
			}
			out = append(out, a)
		}
		if mem > lastMem[e.Leaf] {
			say("oom", " hit its memory limit (was OOM-killed)")
		}
		if pids > lastPids[e.Leaf] {
			say("pids", " hit its process (pids) limit — a runaway fork/spawn?")
		}
		lastMem[e.Leaf], lastPids[e.Leaf] = mem, pids
	}
	for k := range lastMem {
		if !seen[k] {
			delete(lastMem, k)
			delete(lastPids, k)
		}
	}
	return out
}

// sessionWhat names a session for an alert: "a VM terminal of alice on apps/x",
// or a tile's own sandbox: `the tile sandbox "build" of apps/x`.
func sessionWhat(e sbx.Entry) string {
	if e.Kind == sbx.Tile {
		s := "the tile sandbox"
		if e.Mode == sbx.VM {
			s = "the VM tile sandbox"
		}
		if e.Name != "" {
			s += fmt.Sprintf(" %q", e.Name)
		}
		return s + " of " + e.Tile
	}
	on := e.Tile
	if n := len(e.Tiles) - 1; n > 0 { // (how many, not which: the first tile's readers may not know the others)
		on += fmt.Sprintf(" and %d more tile%s", n, map[bool]string{true: "", false: "s"}[n == 1])
	}
	return sessionOn(e, on)
}

// tilesNamed is a session's tiles by name, eight at most.
func tilesNamed(tiles []string) string {
	if n := len(tiles) - 8; n > 0 {
		return strings.Join(tiles[:8], ", ") + fmt.Sprintf(" and %d more", n)
	}
	last := len(tiles) - 1
	return strings.Join(tiles[:last], ", ") + " and " + tiles[last]
}

// sessionOn is a session in words, its tiles as on has them.
func sessionOn(e sbx.Entry, on string) string {
	kind := "terminal"
	if e.Kind == sbx.Agent {
		kind = "agent session"
	}
	if e.Mode == sbx.VM {
		kind = "VM " + kind
	}
	s := "a " + kind
	if strings.HasPrefix(kind, "agent") {
		s = "an " + kind
	}
	if e.User != "" {
		s += " of " + e.User
	}
	return s + " on " + on
}

// tileSandboxHealth is the tile sandboxes' part of the health (§3.10): why
// they run without cgroup limits (cgroup: "" = they have them, or nothing
// does), the relays' shared flow budget, the total book (the memory every
// running tile sandbox may take, and the processes they hold, of the
// policy's total; pids used -1 = unknown), why the policy file can't be
// read (policyError: tile sandboxes are off meanwhile), whether starts are
// held for a low disk, and what waits for the confined remover (trash).
func (st *State) tileSandboxHealth() map[string]any {
	if st.TileSbx == nil {
		return nil
	}
	m := st.TileSbx
	used, cap := m.FlowBudget()
	memUsed, memCap := m.TotalBook()
	pidsUsed, pidsCap := m.TotalPids()
	trashN, trashBytes := m.TrashBacklog()
	return map[string]any{"cgroup": m.CgroupNote(), "flows": map[string]int{"used": used, "cap": cap},
		"total": map[string]any{"memMiB": map[string]int{"used": memUsed, "cap": memCap},
			"pids": map[string]int64{"used": pidsUsed, "cap": pidsCap}},
		"policyError": m.PolicyError(), "lowDisk": m.Isolated() && m.DiskLow(),
		"trash": map[string]int64{"entries": int64(trashN), "bytes": trashBytes}}
}
