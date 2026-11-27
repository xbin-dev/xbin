//go:build unix

package boot

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// One xbind per workspace (review L6): two would each keep a tile-names
// table, registry and runtime of their own and overwrite each other's
// state. The lock is an flock on .xbin/xbind.lock, which the kernel drops
// when the process ends; within one process a workspace is locked once
// (tests boot one workspace again and again).
var wsLocks struct {
	sync.Mutex
	held map[string]*os.File
}

func lockWorkspace(ws string) error {
	wsLocks.Lock()
	defer wsLocks.Unlock()
	abs, err := filepath.Abs(ws)
	if err != nil {
		return err
	}
	if wsLocks.held[abs] != nil {
		return nil
	}
	p := filepath.Join(abs, ".xbin", "xbind.lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600) // xbind-owned: .xbin is masked from every sandbox
	if err != nil {
		return fmt.Errorf("workspace lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return fmt.Errorf("another xbind is serving %s (%s is locked): two would overwrite each other's state — stop it first", abs, p)
	}
	if wsLocks.held == nil {
		wsLocks.held = map[string]*os.File{}
	}
	wsLocks.held[abs] = f
	return nil
}
