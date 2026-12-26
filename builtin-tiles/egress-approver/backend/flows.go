package main

// flows.go — what a packet on a client's link says beyond its addresses: the
// port that was asked for, whether it opens a new connection, and the names
// behind addresses, read off the DNS answers that pass through. The name a
// tile looked up is what a person knows a destination by; the address's own
// reverse name is whatever its owner wrote there.

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
)

const (
	protoTCP = 6
	protoUDP = 17
)

// flow is one packet, as the client's side of it: port is the remote's.
type flow struct {
	proto  byte
	port   uint16 // the remote port (0: neither TCP nor UDP, or a later fragment)
	local  uint16 // the client's port: a new one is a new attempt
	opens  bool   // the first packet of a connection (TCP SYN), or any UDP one
	answer []byte // a DNS answer from a resolver we believe: its message
}

// resolvers whose answers name addresses: the ones a client's sandbox is
// given (1.1.1.1) and the other well-known public ones. Any allowed address
// could send something shaped like an answer; these are the ones whose word
// is worth showing.
var resolvers = map[string]bool{"1.1.1.1": true, "1.0.0.1": true, "8.8.8.8": true, "8.8.4.4": true, "9.9.9.9": true, "149.112.112.112": true}

// parseFlow reads the transport header of a raw IPv4 packet (parseIPv4 has
// accepted it). inbound: from the internet to the client.
func parseFlow(b []byte, inbound bool) flow {
	f := flow{proto: b[9]}
	ihl := int(b[0]&0x0f) * 4
	if binary.BigEndian.Uint16(b[6:8])&0x1fff != 0 {
		return f // a later fragment has no ports
	}
	t := b[ihl:]
	if f.proto != protoTCP && f.proto != protoUDP || len(t) < 8 {
		return f
	}
	src, dst := binary.BigEndian.Uint16(t[0:2]), binary.BigEndian.Uint16(t[2:4])
	f.port, f.local = dst, src
	if inbound {
		f.port, f.local = src, dst
	}
	switch f.proto {
	case protoTCP:
		f.opens = len(t) >= 14 && t[13]&0x12 == 0x02 // SYN without ACK
	case protoUDP:
		f.opens = !inbound
		if inbound && src == 53 && resolvers[net.IP(b[12:16]).String()] {
			f.answer = t[8:]
		}
	}
	return f
}

// service is a port with its protocol ("tcp/443"); the views have the words.
func service(proto byte, port uint16) string {
	p := "tcp"
	if proto == protoUDP {
		p = "udp"
	}
	return fmt.Sprintf("%s/%d", p, port)
}

// dnsNames reads a DNS answer: the name that was asked for, and the IPv4
// addresses it was answered with. Nothing for anything malformed, refused or
// not an answer. The name is only ever shown, so it must be a plain one.
func dnsNames(m []byte) (name string, ips []string) {
	if len(m) < 12 || m[2]&0x80 == 0 || m[3]&0x0f != 0 || binary.BigEndian.Uint16(m[4:6]) != 1 {
		return "", nil
	}
	name, off, ok := dnsName(m, 12)
	if !ok || off+4 > len(m) || !plainName(name) {
		return "", nil
	}
	off += 4 // the question's type and class
	for n := int(binary.BigEndian.Uint16(m[6:8])); n > 0 && len(ips) < 32; n-- {
		_, next, ok := dnsName(m, off)
		if !ok || next+10 > len(m) {
			return name, ips
		}
		typ, size := binary.BigEndian.Uint16(m[next:next+2]), int(binary.BigEndian.Uint16(m[next+8:next+10]))
		off = next + 10 + size
		if off > len(m) {
			return name, ips
		}
		if typ == 1 && size == 4 { // A
			ips = append(ips, net.IP(m[next+10:next+14]).String())
		}
	}
	return name, ips
}

// dnsName reads a (compressed) name at off: the name and where it ends.
func dnsName(m []byte, off int) (string, int, bool) {
	var labels []string
	end, jumps := -1, 0
	for {
		if off >= len(m) {
			return "", 0, false
		}
		n := int(m[off])
		switch {
		case n == 0:
			if end < 0 {
				end = off + 1
			}
			return strings.Join(labels, "."), end, true
		case n&0xc0 == 0xc0: // a pointer to a name written before
			if off+1 >= len(m) || jumps > 10 {
				return "", 0, false
			}
			if end < 0 {
				end = off + 2
			}
			off, jumps = (n&0x3f)<<8|int(m[off+1]), jumps+1
		case n&0xc0 != 0 || off+1+n > len(m) || len(labels) > 60:
			return "", 0, false
		default:
			labels = append(labels, string(m[off+1:off+1+n]))
			off += 1 + n
		}
	}
}

// plainName reports whether s is a host name of letters, digits, - and _.
func plainName(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}
