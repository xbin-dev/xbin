//go:build linux

package relay

import (
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// Splicer bidirectionally pumps raw IP packets between two TUN fds held by
// xbind — the L3 backplane that links a spliced client's egress TUN to a
// provider tile's per-client TUN (plans/interfaces.md). Both fds are packet-
// framed (IFF_NO_PI), so each read/write is exactly one IP packet.
//
// It counts what it pumps (D385, Counts): the bytes each way and the TCP
// connections the client opens (its SYNs). Counting reads the packet's
// header and adds to atomics; what is pumped, and when, is as before.
type Splicer struct {
	a, b  int
	tx    atomic.Int64 // bytes a → b: the client's egress
	rx    atomic.Int64 // bytes b → a
	conns atomic.Int64 // TCP SYNs (without ACK) a → b
}

// Splice starts pumping between a and b and returns a handle; Close stops it and
// closes both fds.
func Splice(a, b int) *Splicer {
	s := &Splicer{a: a, b: b}
	go pump(a, b, &s.tx, &s.conns)
	go pump(b, a, &s.rx, nil)
	return s
}

// Counts is what the splice pumped so far: bytes out of the client, bytes
// into it, and the TCP connections it opened. Cumulative.
func (s *Splicer) Counts() (tx, rx, conns int64) {
	if s == nil {
		return 0, 0, 0
	}
	return s.tx.Load(), s.rx.Load(), s.conns.Load()
}

func pump(from, to int, bytes, syns *atomic.Int64) {
	buf := make([]byte, 65536)
	for {
		n, err := unix.Read(from, buf)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return // fd closed / error → this direction ends
		}
		if n <= 0 {
			return
		}
		// counted before the write, so whoever reads the packet sees it
		// counted; taken back if the write fails
		syn := syns != nil && isTCPOpen(buf[:n])
		bytes.Add(int64(n))
		if syn {
			syns.Add(1)
		}
		if _, err := unix.Write(to, buf[:n]); err != nil && err != unix.EINTR {
			bytes.Add(-int64(n))
			if syn {
				syns.Add(-1)
			}
			return
		}
	}
}

// isTCPOpen reports an IPv4 or IPv6 packet carrying a TCP segment with SYN set
// and ACK clear: a connection opened. An IPv6 packet whose TCP header
// follows extension headers isn't counted.
func isTCPOpen(p []byte) bool {
	if len(p) < 1 {
		return false
	}
	off := 0
	switch p[0] >> 4 {
	case 4:
		if len(p) < 20 || p[9] != unix.IPPROTO_TCP || p[6]&0x1f != 0 || p[7] != 0 {
			return false // not TCP, or a fragment past the first
		}
		off = int(p[0]&0x0f) * 4
	case 6:
		if len(p) < 40 || p[6] != unix.IPPROTO_TCP {
			return false
		}
		off = 40
	default:
		return false
	}
	if len(p) < off+14 {
		return false
	}
	flags := p[off+13]
	return flags&0x02 != 0 && flags&0x10 == 0
}

// Close stops the splice by closing the client-side fd (a). The provider-side fd
// (b) is left open — xbind's netMux owns it and reuses it if the client
// restarts and re-splices; it's closed when the provider itself tears down.
func (s *Splicer) Close() {
	if s == nil {
		return
	}
	unix.Close(s.a)
}
