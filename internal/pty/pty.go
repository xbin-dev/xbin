// Package pty opens pseudo-terminals for the programs xbind starts on one:
// a terminal session's shell, a confined tool, an agent's terminal, an
// exec in a sandbox.
//
// It is the only way to one (TestOnlyThisPackageOpensTerminals). The
// library the daemon used before, github.com/creack/pty, asks the kernel
// for a pair's number through a uintptr to a variable on the goroutine's
// stack, and passes that through ordinary calls before the ioctl is made.
// When the runtime moves the stack in between (the collector halves a stack
// that is mostly unused), the kernel writes the number to where the
// variable was, the library reads 0, and opens /dev/pts/0: whoever's
// terminal that is. The program then starts on somebody else's terminal, or
// — where the kernel refuses to hand a session's terminal to a second
// session — does not start: "fork/exec …: operation not permitted". Here
// the slave is not looked up by a name at all: the master hands it out
// (TIOCGPTPEER), and every ioctl goes through a pointer the runtime knows.
package pty

import (
	"os"
	"os/exec"
	"syscall"
)

// Winsize is a terminal's size: rows and columns in characters, X and Y in
// pixels (0 when unknown).
type Winsize struct {
	Rows, Cols, X, Y uint16
}

// Start starts cmd on a new pseudo-terminal and returns its master. cmd
// leads a new session, the terminal is its controlling terminal, and its
// standard streams are the terminal unless cmd names others.
func Start(cmd *exec.Cmd) (*os.File, error) { return StartWithSize(cmd, nil) }

// StartWithSize is Start on a terminal of the given size (nil: the
// kernel's default).
func StartWithSize(cmd *exec.Cmd, ws *Winsize) (*os.File, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	master, slave, err := Open()
	if err != nil {
		return nil, err
	}
	defer slave.Close() // the child has its own
	if ws != nil {
		if err := Setsize(master, ws); err != nil {
			master.Close()
			return nil, err
		}
	}
	if cmd.Stdin == nil {
		cmd.Stdin = slave
	}
	if cmd.Stdout == nil {
		cmd.Stdout = slave
	}
	if cmd.Stderr == nil {
		cmd.Stderr = slave
	}
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, err
	}
	return master, nil
}
