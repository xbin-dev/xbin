//go:build !linux

package tileprocs

import (
	"errors"
	"syscall"
)

// HostPidfds has no pidfds off Linux: no sandbox runs there to end a
// process of.
type HostPidfds struct{}

var errNoPidfd = errors.New("no pidfds on this system")

func (HostPidfds) Open(int) (int, error)          { return 0, errNoPidfd }
func (HostPidfds) Names(int) (int, bool)          { return 0, false }
func (HostPidfds) Send(int, syscall.Signal) error { return errNoPidfd }
func (HostPidfds) Close(int)                      {}
