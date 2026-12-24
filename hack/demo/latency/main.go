// Command latency is a TCP proxy that delays every byte by a fixed time in
// each direction, so a browser on this machine sees xbind as if it were far
// away (hack/demo/measurements.md, "Predictive echo"). A round trip through
// it gains twice -delay. Order and bandwidth are kept: each chunk read is
// written -delay after it was read, in the order it was read.
//
//	go run ./hack/demo/latency -listen 127.0.0.1:9343 -to 127.0.0.1:9341 -delay 150ms
//
// With -kbit it is a slow link too: each direction carries that many
// thousand bits a second, all connections together, first come first served,
// as a phone's does. A phone on 1.5 Mbit/s with a round trip of 120 ms:
//
//	… -delay 60ms -kbit 1500
//
// Then open http://127.0.0.1:9343/ instead of xbind's own address.
package main

import (
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:9343", "address to listen on")
	to := flag.String("to", "127.0.0.1:9341", "address to forward to")
	delay := flag.Duration("delay", 150*time.Millisecond, "delay added in each direction (the round trip gains twice it)")
	kbit := flag.Int("kbit", 0, "thousand bits a second in each direction, all connections together (0: no limit)")
	flag.Parse()
	down, up := &link{kbit: *kbit}, &link{kbit: *kbit}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("latency: %s → %s, +%s each way (+%s round trip), %d kbit/s (0: no limit)", ln.Addr(), *to, *delay, 2**delay, *kbit)
	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ln.Close()
	}()
	var conns atomic.Int64
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				log.Printf("latency: stopped after %d connections, %d bytes down, %d up", conns.Load(), down.bytes.Load(), up.bytes.Load())
				return
			}
			log.Print(err)
			continue
		}
		conns.Add(1)
		go serve(c, *to, *delay, down, up)
	}
}

// link is one direction of the slow link: when it is free again.
type link struct {
	kbit  int
	bytes atomic.Int64
	mu    sync.Mutex
	free  time.Time
}

// sent books n bytes and says when the last of them has left.
func (l *link) sent(n int) time.Time {
	l.bytes.Add(int64(n))
	now := time.Now()
	if l.kbit <= 0 {
		return now
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.free.Before(now) {
		l.free = now
	}
	l.free = l.free.Add(time.Duration(n) * 8 * time.Millisecond / time.Duration(l.kbit))
	return l.free
}

func serve(c net.Conn, to string, delay time.Duration, down, up *link) {
	dst, err := net.Dial("tcp", to)
	if err != nil {
		log.Printf("latency: dial %s: %v", to, err)
		c.Close()
		return
	}
	for _, x := range []net.Conn{c, dst} {
		if tc, ok := x.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
	}
	done := make(chan struct{}, 2)
	go func() { pipe(dst, c, delay, up); done <- struct{}{} }()
	go func() { pipe(c, dst, delay, down); done <- struct{}{} }()
	<-done
	<-done
	c.Close()
	dst.Close()
}

type chunk struct {
	b   []byte
	due time.Time
}

// pipe copies src to dst, each chunk delay after it was read; at src's EOF
// it half-closes dst once the chunks before it are out.
func pipe(dst, src net.Conn, delay time.Duration, l *link) {
	size, depth := 32<<10, 4096
	if l.kbit > 0 {
		size, depth = 1400, 64 // packets, and a short queue: one download does not hold the others off
	}
	q := make(chan chunk, depth)
	go func() {
		defer close(q)
		for {
			buf := make([]byte, size)
			n, err := src.Read(buf)
			if n > 0 {
				q <- chunk{buf[:n], l.sent(n).Add(delay)}
			}
			if err != nil {
				if err != io.EOF && !errors.Is(err, net.ErrClosed) {
					log.Printf("latency: read: %v", err)
				}
				return
			}
		}
	}()
	for ch := range q {
		time.Sleep(time.Until(ch.due))
		if _, err := dst.Write(ch.b); err != nil {
			src.Close() // the reader ends; drain what it queued
			for range q {
			}
			return
		}
	}
	if tc, ok := dst.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}
