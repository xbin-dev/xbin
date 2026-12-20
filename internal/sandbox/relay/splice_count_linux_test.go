//go:build linux

package relay

import (
	"testing"

	"golang.org/x/sys/unix"
)

func tcp4(flags byte) []byte {
	p := make([]byte, 40)
	p[0], p[9] = 0x45, unix.IPPROTO_TCP
	p[20+13] = flags
	return p
}

func TestIsTCPOpen(t *testing.T) {
	v6 := make([]byte, 60)
	v6[0], v6[6], v6[40+13] = 0x60, unix.IPPROTO_TCP, 0x02
	udp := tcp4(0x02)
	udp[9] = unix.IPPROTO_UDP
	frag := tcp4(0x02)
	frag[7] = 1 // a fragment past the first
	for _, c := range []struct {
		name string
		p    []byte
		want bool
	}{
		{"v4 syn", tcp4(0x02), true}, {"v4 syn-ack", tcp4(0x12), false}, {"v4 ack", tcp4(0x10), false},
		{"v6 syn", v6, true}, {"udp", udp, false}, {"fragment", frag, false}, {"short", []byte{0x45, 0}, false}, {"empty", nil, false},
	} {
		if got := isTCPOpen(c.p); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// A splice counts what it pumps each way, and the client's SYNs, without
// changing what arrives.
func TestSpliceCounts(t *testing.T) {
	pair := func() (int, int) {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET, 0)
		if err != nil {
			t.Fatal(err)
		}
		return fds[0], fds[1]
	}
	client, a := pair()   // the client writes client → a
	provider, b := pair() // the provider reads b → provider
	s := Splice(a, b)
	defer func() {
		s.Close()
		unix.Close(b)
		unix.Close(client)
		unix.Close(provider)
	}()
	syn, data := tcp4(0x02), tcp4(0x18)
	for _, p := range [][]byte{syn, data} {
		if _, err := unix.Write(client, p); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 100)
		n, err := unix.Read(provider, buf)
		if err != nil || n != len(p) || buf[33] != p[33] {
			t.Fatalf("pumped: %d %v", n, err)
		}
	}
	if _, err := unix.Write(provider, make([]byte, 7)); err != nil {
		t.Fatal(err)
	}
	if n, err := unix.Read(client, make([]byte, 100)); err != nil || n != 7 {
		t.Fatalf("back: %d %v", n, err)
	}
	// counted before each write, so the reads above saw them counted
	if tx, rx, conns := s.Counts(); tx != 80 || rx != 7 || conns != 1 {
		t.Fatalf("counts: tx %d rx %d conns %d", tx, rx, conns)
	}
}
