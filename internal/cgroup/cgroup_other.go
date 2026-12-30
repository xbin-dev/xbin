//go:build !linux

package cgroup

import "os"

// Usage is a snapshot of one cgroup's resource accounting.
type Usage struct {
	MemCurrent  int64 `json:"memCurrent"`
	MemMax      int64 `json:"memMax"`
	CPUUsec     int64 `json:"cpuUsec"`
	PidsCurrent int64 `json:"pidsCurrent"`
}

// Limits are per-component caps (no-op off Linux).
type Limits struct {
	MemMax     int64
	PidsMax    int64
	CPUWeight  int64
	MemHigh    int64
	CPUMax     int64
	NoSwap     bool
	NodeWeight int64
}

// The per-tile layout's CPU weights, as on Linux.
const (
	TileWeight       = 100
	PrimaryWeight    = 100
	NonPrimaryWeight = 50
)

// Leaf is one of a tile's leaves (none off Linux).
type Leaf struct {
	Name       string
	Deployment string
}

// TileNode, DeploymentNode and DeploymentLeaf name the per-tile layout's
// nodes, as on Linux.
func TileNode(compKey string) string { return "tile-" + compKey + "/" }

func DeploymentNode(compKey, dep string) string { return "tile-" + compKey + "/d-" + dep }

func DeploymentLeaf(compKey, dep string) string { return DeploymentNode(compKey, dep) + "/backend" }

// DeploymentWeight is a deployment node's cpu.weight, as on Linux.
func DeploymentWeight(primary bool) int64 {
	if primary {
		return PrimaryWeight
	}
	return NonPrimaryWeight
}

// Manager is a no-op off Linux.
type Manager struct{}

func New() *Manager                                         { return &Manager{} }
func (m *Manager) Enabled() bool                            { return false }
func (m *Manager) Why() string                              { return "this system has no cgroups" }
func (m *Manager) SetLimits(Limits) error                   { return nil }
func (m *Manager) Limits() Limits                           { return Limits{} }
func (m *Manager) Add(string, int)                          {}
func (m *Manager) AddLimited(string, int, Limits)           {}
func (m *Manager) AddMem(string, int, int64)                {}
func (m *Manager) AddMemLimited(string, int, Limits, int64) {}
func (m *Manager) Usage(string) (Usage, bool)               { return Usage{}, false }
func (m *Manager) TileUsage(string) (Usage, bool)           { return Usage{}, false }
func (m *Manager) AtLimit(string) (int64, int64, bool)      { return 0, 0, false }
func (m *Manager) Procs(string) ([]int, bool)               { return nil, false }
func (m *Manager) ProcsTree(string) ([]int, bool)           { return nil, false }
func (m *Manager) TileProcs(string) ([]int, bool)           { return nil, false }
func (m *Manager) TileLeaves(string) []Leaf                 { return nil }
func (m *Manager) Remove(string)                            {}
func (m *Manager) Resize(string, Limits) error              { return nil }
func (m *Manager) MaySwap(string) bool                      { return true }

func (m *Manager) AddWith(string, int, Limits) (string, error)      { return "", nil }
func (m *Manager) Prepare(string, Limits) (*os.File, string, error) { return nil, "", nil }
func (m *Manager) Parent(string, Limits) (*Manager, error)          { return &Manager{}, nil }
func (m *Manager) Kill(string) error                                { return nil }
func (m *Manager) Populated(string) bool                            { return false }
func (m *Manager) OOMKills(string) int64                            { return 0 }
func (m *Manager) OOMs(string) int64                                { return 0 }
func (m *Manager) Sweep(string) ([]string, error)                   { return nil, nil }
func (m *Manager) Pids() (int64, bool)                              { return 0, false }

// Caps are a cgroup's limits (none off Linux).
type Caps struct {
	MemMax, PidsMax     int64
	CPUQuota, CPUPeriod int64
}

func (m *Manager) ReadCaps(string) (Caps, bool) { return Caps{}, false }

// ReadUsage reads a cgroup directory's accounting (none off Linux).
func ReadUsage(string) (Usage, bool) { return Usage{}, false }

// ReadHeld: no cgroups here.
func ReadHeld(string) (int64, bool) { return 0, false }

// Held: no cgroups here.
func (m *Manager) Held(string) (int64, bool) { return 0, false }

// Taken: no cgroups here.
func (m *Manager) Taken(string) (int64, bool) { return 0, false }

// ReadTaken: no cgroups here.
func ReadTaken(string) (int64, bool) { return 0, false }

// DirName is the directory a leaf named name would be on cgroupfs.
func DirName(name string) string { return "comp-" + name }
