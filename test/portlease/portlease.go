//go:build unix

// Package portlease reserves loopback ports among the test harnesses of one
// machine.
//
// A test that starts a program on a port of its choosing (xbind's --listen,
// a fake upstream, a relay) picks the port first and the program binds it
// later — for xbind seconds later, after it initialized its workspace. A
// port found free by binding :0 and closing is the kernel's to hand out
// again in that window, and with suites running side by side it handed the
// same one to two harnesses: one program failed to bind, or — worse — a
// test went on talking to another test's daemon.
//
// A lease closes the window among everyone who takes one: a port is held by
// an flock'ed file, one per port, in a directory all harnesses of this user
// share, from the moment it is picked until its holder lets go (the test's
// end). The kernel doesn't know about leases, so the ports are picked below
// its ephemeral range, which it never hands out itself (to a :0 bind, or an
// outgoing connection's source): only a program binding a fixed port there
// can still take one; xbindtest's daemons survive that too (a first boot
// that loses its port picks another).
package portlease

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// dir is where the leases live: one lock file per port. Not under TMPDIR,
// which tests and runs set for themselves — every harness of this user must
// meet in one place. The name is the one test/xbindtest used when the lease
// was its own, so a checkout from before this package honours the same
// leases.
func dir() string { return fmt.Sprintf("/tmp/xbindtest-ports-%d", os.Getuid()) }

// lease takes port's lease: nil when another holder has it.
func lease(port int) (*os.File, error) {
	if err := os.MkdirAll(dir(), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir(), strconv.Itoa(port)+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

// Reserve picks a port on 127.0.0.1 that is free now and that no other
// holder of a lease has or is about to bind, and answers it as host:port.
// The port is the caller's until release, which may be called more than
// once; a process that ends without it has let go too.
//
// It is picked below the kernel's ephemeral range
// (net.ipv4.ip_local_port_range), which the kernel never hands out by
// itself: a port from :0 is the kernel's to give again — to any program's
// :0 bind and as any outgoing connection's source — while its holder's
// program starts, and a local run's hundreds of test processes made that
// happen ("bind: address already in use" on a leased port). Only a program
// that binds a fixed port of that range can still take one.
func Reserve() (addr string, release func(), err error) {
	lo, hi := belowEphemeral()
	for range 1000 {
		port := lo + rand.IntN(hi-lo)
		f, err := lease(port)
		if err != nil {
			return "", nil, err
		}
		if f == nil {
			continue // another harness holds it
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil { // bound by something else now
			f.Close()
			continue
		}
		ln.Close() // the lease holds it among the harnesses; the kernel won't give it out
		return ln.Addr().String(), func() { f.Close() }, nil
	}
	return "", nil, errors.New("portlease: no free port below the ephemeral range that another harness doesn't hold")
}

// belowEphemeral is the range Reserve picks from: the 12000 ports under
// the kernel's ephemeral range (32768–60999 by default: 20768–32767),
// never under 10000.
func belowEphemeral() (lo, hi int) {
	hi = 32768
	if b, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range"); err == nil {
		if f := strings.Fields(string(b)); len(f) == 2 {
			if n, err := strconv.Atoi(f[0]); err == nil && n > 11000 {
				hi = n
			}
		}
	}
	return max(10000, hi-12000), hi
}

// Addr is Reserve for a test: host:port, held until the test and its
// cleanups are over.
func Addr(t testing.TB) string {
	t.Helper()
	addr, release, err := Reserve()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return addr
}

// Port is Addr's port.
func Port(t testing.TB) int {
	t.Helper()
	_, p, _ := net.SplitHostPort(Addr(t))
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
