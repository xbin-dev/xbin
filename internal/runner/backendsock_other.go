//go:build !linux

package runner

import (
	"net"
	"os"
)

// listenerOf has no pid namespaces to look at here, and no sandbox pins one
// (pinPidNS is called only for a started sandbox, which needs Linux): a
// generation that somehow has one is refused, never let through unchecked.
func listenerOf(*net.UnixConn, *os.File) error { return errNotThisGeneration }
