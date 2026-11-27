//go:build linux

package fsutil

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

// covers F4 (review of the sweep fixes) — what the dial connects to is the
// socket the walk found, by its fd: unlinked after the walk, it is still
// reached while its listener listens, and a socket bound under the name
// meanwhile is not the one connected to.
func TestDialUnixInConnectsToTheSocketTheWalkFound(t *testing.T) {
	dir, err := os.MkdirTemp("", "dl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "g1.sock")
	serve := func(answer string) net.Listener {
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		ln.(*net.UnixListener).SetUnlinkOnClose(false)
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				io.WriteString(c, answer)
				c.Close()
			}
		}()
		return ln
	}
	first := serve("first")
	defer first.Close()
	fd, err := openSocket(dir, "g1.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := os.Remove(sock); err != nil {
		t.Fatal(err)
	}
	second := serve("second") // another socket under the name now
	defer second.Close()
	c, err := (&net.Dialer{}).DialContext(context.Background(), "unix", "/proc/self/fd/"+strconv.Itoa(fd))
	if err != nil {
		t.Fatalf("the unlinked socket the walk found: %v", err)
	}
	defer c.Close()
	if b, _ := io.ReadAll(c); string(b) != "first" {
		t.Fatalf("connected to %q, want the socket the walk found", b)
	}
}
