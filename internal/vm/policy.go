package vm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/xbin-dev/xbin/internal/sbx"
)

// Policy is the workspace admin's switch and sizing for VM sandboxes
// (plans/vm-sandbox.md). Off by default: nothing changes for a workspace
// until an admin turns VMs on — or deploy/install.sh does, writing an "on"
// policy for an installed workspace that has none (D110). Once on, anyone
// who may open a terminal on a tile may make it a VM, and a backend opts in
// with its manifest — a VM is stronger isolation than the namespace
// sandbox, so the gate is its cost (memory), which the budget caps.
type Policy struct {
	Terminals bool `json:"terminals"` // VM terminals may be opened
	Backends  bool `json:"backends"`  // backends with "vm" in the manifest run in VMs
	MemMiB    int  `json:"memMiB"`    // guest memory per VM (default DefaultMemMiB)
	VCPUs     int  `json:"vcpus"`     // vCPUs per VM (default DefaultVCPUs)
	MaxVMs    int  `json:"maxVMs"`    // concurrent VMs (default 8)
	BudgetMiB int  `json:"budgetMiB"` // guest memory across running VMs (0 = maxVMs × memMiB)
	DiskGiB   int  `json:"diskGiB"`   // a VM terminal's persistent disk (sparse; default 20)

	// The sandboxes manager tiles run (plans/tile-sandbox-runtime.md, D120).
	// Off without a policy, like the switches above; the installer's fresh
	// policy turns Tiles on where KVM is usable, and a stored policy from
	// before them follows Backends (decodePolicy). Their VMs count against the
	// workspace's count and budget and, as well, against TilesBudgetMiB, so
	// tile sandboxes can't starve people's VM terminals.
	Tiles          bool `json:"tiles"`          // a manager tile's sandboxes may run in VMs
	TilesBudgetMiB int  `json:"tilesBudgetMiB"` // guest memory across tile-sandbox VMs (0 = budgetMiB/2; ≤ budgetMiB)
	TilesEmulated  bool `json:"tilesEmulated"`  // they may also run where VMs are emulated (no usable KVM)
}

const (
	defaultMaxVMs  = 8
	defaultDiskGiB = 20
)

// withDefaults fills the zero fields.
func (p Policy) withDefaults() Policy {
	if p.MemMiB <= 0 {
		p.MemMiB = DefaultMemMiB
	}
	if p.VCPUs <= 0 {
		p.VCPUs = DefaultVCPUs
	}
	if p.MaxVMs <= 0 {
		p.MaxVMs = defaultMaxVMs
	}
	if p.BudgetMiB <= 0 {
		p.BudgetMiB = p.MaxVMs * p.MemMiB
	}
	if p.DiskGiB <= 0 {
		p.DiskGiB = defaultDiskGiB
	}
	if p.TilesBudgetMiB <= 0 {
		p.TilesBudgetMiB = p.BudgetMiB / 2
	}
	if p.TilesBudgetMiB > p.BudgetMiB { // a hand-edited file; Validate refuses it
		p.TilesBudgetMiB = p.BudgetMiB
	}
	return p
}

// Validate refuses nonsense sizes.
func (p Policy) Validate() error {
	switch {
	case p.MemMiB != 0 && (p.MemMiB < 256 || p.MemMiB > 1<<20):
		return fmt.Errorf("memMiB must be between 256 and 1048576")
	case p.VCPUs < 0 || p.VCPUs > 32:
		return fmt.Errorf("vcpus must be between 1 and 32")
	case p.MaxVMs < 0 || p.MaxVMs > 1024:
		return fmt.Errorf("maxVMs must be between 1 and 1024")
	case p.BudgetMiB < 0:
		return fmt.Errorf("budgetMiB must not be negative")
	case p.DiskGiB < 0 || p.DiskGiB > 4096:
		return fmt.Errorf("diskGiB must be between 1 and 4096")
	case p.TilesBudgetMiB < 0:
		return fmt.Errorf("tilesBudgetMiB must not be negative")
	case p.TilesBudgetMiB > p.withDefaults().BudgetMiB:
		return fmt.Errorf("tilesBudgetMiB (%d) must not exceed the VM memory budget (%d MiB)", p.TilesBudgetMiB, p.withDefaults().BudgetMiB)
	}
	return nil
}

func (m *Manager) policyPath() string { return filepath.Join(m.Root, ".xbin", "vm", "policy.json") }

// Policy returns the effective policy (defaults filled).
func (m *Manager) Policy() Policy {
	return m.StoredPolicy().withDefaults()
}

// StoredPolicy is the policy as the admin set it: a zero size means "the
// default", so an editor that saves it back keeps following the defaults.
func (m *Manager) StoredPolicy() Policy {
	if m == nil {
		return Policy{}
	}
	m.pmu.Lock()
	defer m.pmu.Unlock()
	if !m.ploaded {
		if b, err := os.ReadFile(m.policyPath()); err == nil {
			m.policy = decodePolicy(b)
		}
		m.ploaded = true
	}
	return m.policy
}

// decodePolicy reads a stored policy. A file from before tile sandboxes
// (D120) has no "tiles": they follow "backends", as the installer decides
// both for a fresh policy (on exactly where KVM is usable), so an install
// whose policy predates them gets them where it runs VM backends.
func decodePolicy(b []byte) Policy {
	var p Policy
	_ = json.Unmarshal(b, &p)
	var keys map[string]json.RawMessage
	if json.Unmarshal(b, &keys) == nil {
		if _, ok := keys["tiles"]; !ok {
			p.Tiles = p.Backends
		}
	}
	return p
}

// SetPolicy stores p (the zero sizes mean "default").
func (m *Manager) SetPolicy(p Policy) error {
	if err := p.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.policyPath()), 0o755); err != nil {
		return err
	}
	tmp := m.policyPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.policyPath()); err != nil {
		return err
	}
	m.pmu.Lock()
	m.policy, m.ploaded = p, true
	m.pmu.Unlock()
	return nil
}

// Usage is what running VMs hold.
type Usage struct {
	VMs    int `json:"vms"`
	MemMiB int `json:"memMiB"`
}

// Reserve admits one VM of memMiB under the policy's count and budget,
// charged to owner (the tile it runs for: a backend's component, whatever
// its deployment; a session's tile; a manager tile's sandbox); the returned
// release gives it back when the VM ends. A refusal is marked
// sbx.ErrRefused. opts refine admission (reserve.go): a non-primary
// deployment's headroom, a primary's first claim on its tile's non-primary
// guests (D127q), a tile sandbox's VM booking against the tile sub-budget too.
// (A tile's own sandbox quotas are the sandboxes policy's, checked by its
// runtime.)
func (m *Manager) Reserve(owner string, memMiB int, opts ...ReserveOption) (release func(), err error) {
	o := reserveOpts(opts)
	p := m.Policy()
	release, short, err := m.admit(p, owner, memMiB, o)
	if err != nil && o.makeRoom(short) {
		release, _, err = m.admit(p, owner, memMiB, o)
	}
	return release, err
}

// admit books one VM of memMiB to owner, or refuses it and says how far the
// policy's count and budget fall short.
func (m *Manager) admit(p Policy, owner string, memMiB int, o reserveOptions) (release func(), short Usage, err error) {
	m.umu.Lock()
	defer m.umu.Unlock()
	if short = shortfall(p, m.used, memMiB); short.VMs > 0 {
		return nil, short, sbx.Refuse(fmt.Errorf("the workspace's VM limit (%d running) is reached — close a VM terminal or ask an admin to raise it", p.MaxVMs))
	}
	if o.tile && m.usedTiles.MemMiB+memMiB > p.TilesBudgetMiB {
		return nil, Usage{}, sbx.Refuse(fmt.Errorf("the workspace's VM memory budget for tile sandboxes (%d MiB) is spent — stop a tile sandbox or ask an admin to raise it", p.TilesBudgetMiB))
	}
	if short.MemMiB > 0 {
		return nil, short, sbx.Refuse(fmt.Errorf("the workspace's VM memory budget (%d MiB) is spent — close a VM terminal or ask an admin to raise it", p.BudgetMiB))
	}
	if err := o.headroom(p, m.used, memMiB); err != nil {
		return nil, Usage{}, err
	}
	m.used.VMs++
	m.used.MemMiB += memMiB
	if o.tile {
		m.usedTiles.VMs++
		m.usedTiles.MemMiB += memMiB
	}
	if m.byOwner == nil {
		m.byOwner = map[string]Usage{}
	}
	u := m.byOwner[owner]
	u.VMs++
	u.MemMiB += memMiB
	m.byOwner[owner] = u
	var once sync.Once
	return func() {
		once.Do(func() {
			m.umu.Lock()
			m.used.VMs--
			m.used.MemMiB -= memMiB
			if o.tile {
				m.usedTiles.VMs--
				m.usedTiles.MemMiB -= memMiB
			}
			u := m.byOwner[owner]
			u.VMs--
			u.MemMiB -= memMiB
			if u.VMs <= 0 {
				delete(m.byOwner, owner)
			} else {
				m.byOwner[owner] = u
			}
			m.umu.Unlock()
		})
	}, Usage{}, nil
}

// UsedBy is what running VMs hold, by the tile they are charged to; those
// of sessions on several tiles are UsedSeveral's.
func (m *Manager) UsedBy() map[string]Usage {
	out := map[string]Usage{}
	if m == nil {
		return out
	}
	m.umu.Lock()
	defer m.umu.Unlock()
	for k, v := range m.byOwner {
		if k != Several {
			out[k] = v
		}
	}
	return out
}

// Used reports what running VMs hold.
func (m *Manager) Used() Usage {
	if m == nil {
		return Usage{}
	}
	m.umu.Lock()
	defer m.umu.Unlock()
	return m.used
}

// VMOverheadMiB is what a VM's cgroup leaf holds beyond guest memory: the
// shim, Firecracker, the file server's buffers. An emulated VM's QEMU adds
// its translated-code cache (256 MiB) and the vsock backend.
const (
	VMOverheadMiB       = 192
	EmulatedOverheadMiB = 512
)
