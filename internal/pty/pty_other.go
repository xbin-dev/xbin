//go:build !linux

package pty

import (
	"os"

	cpty "github.com/creack/pty"
)

// Open opens a pseudo-terminal pair. Off Linux, where xbind is only built
// for development, this is still the library's (the package comment).
func Open() (master, slave *os.File, err error) { return cpty.Open() }

// Setsize sets the size of the terminal f.
func Setsize(f *os.File, ws *Winsize) error {
	return cpty.Setsize(f, &cpty.Winsize{Rows: ws.Rows, Cols: ws.Cols, X: ws.X, Y: ws.Y})
}
