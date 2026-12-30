//go:build !linux

package sandbox

import (
	"net"
	"os"
	"os/exec"
)

// Launch is unsupported off Linux.
func Launch(*Spec) (*exec.Cmd, *Handle, error) { return nil, &Handle{}, ErrUnsupported }

// SubMode is Src's mode off Linux; a Sub is unsupported (no sandbox
// binds here).
func SubMode(b Bind) (os.FileMode, error) {
	if b.Mount != nil {
		return os.ModeDir | 0o755, nil
	}
	if b.Sub != "" {
		return 0, ErrUnsupported
	}
	fi, err := os.Stat(b.Src)
	if err != nil {
		return 0, err
	}
	return fi.Mode(), nil
}

// FuseOverlayfs is "" off Linux: no sandbox root is mounted here.
func FuseOverlayfs() string { return "" }

// RecvTUN is unsupported off Linux.
func (h *Handle) RecvTUN() (int, error) { return -1, ErrUnsupported }

// RunInit is never reached off Linux (the __sandbox-init subcommand is only
// dispatched when Launch could have created the namespaces).
func RunInit(string) { panic("sandbox: RunInit called on non-linux") }

// Available reports whether OS sandboxing can be used here.
func Available() bool { return false }

// IDMapStatus is unsupported off Linux (no user namespaces).
func IDMapStatus(int, int) (bool, string) { return false, "user namespaces are Linux-only" }

// SurfaceWatchable is unsupported off Linux (nothing is launched here).
func SurfaceWatchable() error { return ErrUnsupported }

// DetectProtections reports no terminal-hardening off Linux.
func DetectProtections() Protections { return Protections{} }

// Factory is a sandbox agent's connection factory; Linux-only.
type Factory struct{}

// NewFactory is unsupported off Linux.
func NewFactory() (*Factory, *os.File, error) { return nil, nil, ErrUnsupported }

// Dial is unsupported off Linux.
func (*Factory) Dial() (net.Conn, error) { return nil, ErrUnsupported }

// Accept is unsupported off Linux.
func (*Factory) Accept() (net.Conn, error) { return nil, ErrUnsupported }

// End is a no-op off Linux (there is no hold).
func (*Hold) End() error { return nil }

// Close is a no-op off Linux.
func (*Factory) Close() error { return nil }

// AcceptFrom is unsupported off Linux.
func AcceptFrom(*os.File) (net.Conn, error) { return nil, ErrUnsupported }

// Hold is one overlay mount held in a namespace of its own; Linux-only.
type Hold struct{}

// StartHold is unsupported off Linux.
func StartHold(HoldSpec, int, int) (*Hold, error) { return nil, ErrUnsupported }

// StartHoldWith is unsupported off Linux.
func StartHoldWith(HoldSpec, HoldOptions) (*Hold, error) { return nil, ErrUnsupported }

// InitVolume is unsupported off Linux.
func InitVolume(HoldVolume, HoldOptions) error { return ErrUnsupported }

// MountOf is unsupported off Linux.
func (*Hold) MountOf(string) (*os.File, error) { return nil, ErrUnsupported }

// Raw is unsupported off Linux.
func (*Hold) Raw() (*os.File, error) { return nil, ErrUnsupported }

// AddOverlay is unsupported off Linux.
func (*Hold) AddOverlay(HoldOverlay) error { return ErrUnsupported }

// DropOverlay is unsupported off Linux.
func (*Hold) DropOverlay(string) error { return ErrUnsupported }

// Pid is 0 off Linux (there is no hold).
func (*Hold) Pid() int { return 0 }

// Flavour is "" off Linux.
func (*Hold) Flavour() string { return "" }

// Done never closes off Linux (there is no hold).
func (*Hold) Done() <-chan struct{} { return nil }

// Mount is unsupported off Linux.
func (*Hold) Mount() (*os.File, error) { return nil, ErrUnsupported }

// Close is a no-op off Linux.
func (*Hold) Close() {}

// AwaitExit is unsupported off Linux (nothing is launched here).
func AwaitExit(*os.Process) error { return ErrUnsupported }

// Wait is cmd.Wait off Linux: backends and terminals run there without a
// sandbox, on a machine somebody works at.
func Wait(cmd *exec.Cmd) error { return cmd.Wait() }
