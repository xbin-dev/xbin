//go:build !linux

package resenc

import (
	"os"
	"time"
)

// daemon is a gocryptfs that serves a volume. Only Linux finds them and holds
// on to them (daemon_linux.go).
type daemon struct{}

var killGrace = 10 * time.Second

func daemonAfter(int, string) *daemon                      { return &daemon{} }
func daemonsOn(string) []*daemon                           { return nil }
func outputFile() (*os.File, error)                        { return os.CreateTemp("", "gocryptfs-") }
func (g *gocryptfs) Serving(...string) map[string][]Server { return nil }

func (*daemon) noteView(string)         {}
func (*daemon) Alive() bool             { return true }
func (*daemon) Wait(time.Duration) bool { return true }
func (*daemon) End() error              { return nil }
func (*daemon) Used() bool              { return false }
func (*daemon) Users() []string         { return nil }
func (*daemon) Forget()                 {}
