package proto

// HostSpec is what xbind (internal/vm) hands the shim through the sandbox
// spec: where the VM's pieces sit inside the namespace sandbox, how big the
// guest is, and what to run in it. Paths are as seen inside the sandbox.
type HostSpec struct {
	Firecracker string `json:"firecracker"`
	// An emulated VM (no usable KVM) runs under QEMU instead, with VsockDev
	// (vhost-device-vsock) serving its vsock and Firmware the directory
	// holding QEMU's boot blobs.
	QEMU      string `json:"qemu,omitempty"`
	VsockDev  string `json:"vsockDev,omitempty"`
	Firmware  string `json:"firmware,omitempty"`
	Kernel    string `json:"kernel"`
	Initrd    string `json:"initrd"`
	Image     string `json:"image"`               // read-only rootfs image
	ImageType string `json:"imageType,omitempty"` // "erofs" (default) | "ext4"
	Disk      string `json:"disk,omitempty"`      // persistent upper disk image ("" = tmpfs upper)
	RunDir    string `json:"runDir"`              // the shim's own sockets (never exported)

	VCPUs  int `json:"vcpus"`
	MemMiB int `json:"memMiB"`

	// Tap is the netns TAP Firecracker attaches the guest NIC to ("" = no
	// network); the sandbox init created and routed it.
	Tap      string `json:"tap,omitempty"`
	GuestMAC string `json:"guestMac,omitempty"`
	Net      *Net   `json:"net,omitempty"`

	Hostname string  `json:"hostname,omitempty"`
	Mounts   []Mount `json:"mounts,omitempty"` // exported to the guest, parents first
	// ExportsByPath (tests) says the jail passes no descriptors of its
	// exports (Mount.FD) and the shim opens each by its path: a jail whose
	// mount points are not walked (no sandbox.Spec.NoFollow) has none to
	// pass. Nothing xbind launches sets it — every spec of its own has
	// NoFollow — and without it the jail's init and the shim both refuse an
	// export that was not passed open, so a spec that lost its NoFollow
	// fails its start instead of going back to paths a guest can redirect
	// (D257).
	ExportsByPath bool     `json:"exportsByPath,omitempty"`
	Local         []string `json:"local,omitempty"` // guest-local dirs (Config.Local)

	// Backends: Listen is the host path the shim serves once the guest
	// process listens on Guest.Listen; Gateway the host socket the guest's
	// Guest.Gateway reaches (vsock GatewayPort).
	Listen  string `json:"listen,omitempty"`
	Gateway string `json:"gateway,omitempty"`
	Guest   Exec   `json:"guest"` // session 1

	// Resident makes the VM a tile sandbox's (plans/tile-sandbox-runtime.md
	// §2.5): the shim runs no session 1 and ignores Guest. Once the guest is
	// configured it routes the connections xbind makes through its
	// connection factory, AgentFD (the fd number the shim inherits it on,
	// written by the sandbox init), to the guest's agent, and the VM lives
	// until xbind hangs up.
	Resident bool `json:"resident,omitempty"`
	AgentFD  int  `json:"agentFd,omitempty"`

	Debug bool `json:"debug,omitempty"`
}

// Emulated reports whether the VM runs under QEMU's software emulation.
func (h *HostSpec) Emulated() bool { return h.QEMU != "" }

// Guest network constants: the guest owns the relay's classic sandbox
// address; the netns routes to it over the TAP.
const (
	GuestAddr = "10.0.2.15"
	GatewayIP = "10.0.2.2"
	GuestDNS  = "10.0.2.3"
	GuestMAC  = "02:78:62:00:00:02"
	TapMAC    = "02:78:62:00:00:01"
	TapName   = "vmtap0"
)
