//go:build unix

package fsutil

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// covers H1 (sweep 2026-11-27) — DialUnixIn connects to the socket at
// root/rel only: a link anywhere on rel (its last step, a directory step,
// relative or absolute, dangling or to a live socket) fails as ErrEscapes,
// anything but a socket as ErrNotSocket, and each fails at once with a
// dial *net.OpError naming root/rel; a socket reached through root's own
// link is root's (root is the trust boundary). With openat2 and with the
// walk a kernel without it takes.
func TestDialUnixInNeverFollowsALink(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		name := "openat2"
		if fallback {
			name = "walk"
		}
		t.Run(name, func(t *testing.T) {
			defer SetFallbackForTests(fallback)()
			base, err := os.MkdirTemp("", "du") // short: a socket path holds 108 bytes
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(base) })
			root := filepath.Join(base, "run")
			must(t, os.MkdirAll(filepath.Join(root, "a"), 0o755))
			must(t, os.MkdirAll(filepath.Join(root, "b"), 0o755))
			listen := func(p, answer string) {
				ln, err := net.Listen("unix", p)
				must(t, err)
				t.Cleanup(func() { ln.Close() })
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
			}
			listen(filepath.Join(root, "a", "g1.sock"), "a")
			listen(filepath.Join(root, "b", "g1.sock"), "b")
			outside := filepath.Join(base, "outside.sock")
			listen(outside, "outside")

			dial := func(root, rel string) (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				c, err := DialUnixIn(ctx, root, rel)
				if err != nil {
					return "", err
				}
				defer c.Close()
				b, err := io.ReadAll(c)
				return string(b), err
			}
			if got, err := dial(root, "a/g1.sock"); err != nil || got != "a" {
				t.Fatalf("the socket itself: %q, %v", got, err)
			}
			// root may be reached through a link: it is trusted
			must(t, os.Symlink(root, filepath.Join(base, "run.link")))
			if got, err := dial(filepath.Join(base, "run.link"), "a/g1.sock"); err != nil || got != "a" {
				t.Fatalf("through root's own link: %q, %v", got, err)
			}

			plant := func(rel string, f func(p string) error) {
				t.Helper()
				p := filepath.Join(root, rel)
				must(t, os.RemoveAll(p))
				must(t, f(p))
			}
			for _, tc := range []struct {
				name string
				rel  string
				do   func(p string) error
				want error
			}{
				{"a link to another socket", "a/x.sock", func(p string) error { return os.Symlink(filepath.Join(root, "b", "g1.sock"), p) }, ErrEscapes},
				{"a relative link to it", "a/x.sock", func(p string) error { return os.Symlink("../b/g1.sock", p) }, ErrEscapes},
				{"a link out of root", "a/x.sock", func(p string) error { return os.Symlink(outside, p) }, ErrEscapes},
				{"a dangling link", "a/x.sock", func(p string) error { return os.Symlink(p+".gone", p) }, ErrEscapes},
				{"a directory step that is a link", "c/g1.sock", func(p string) error { return os.Symlink(filepath.Join(root, "b"), filepath.Dir(p)) }, ErrEscapes},
				{"a FIFO", "a/x.sock", func(p string) error { return syscall.Mkfifo(p, 0o644) }, ErrNotSocket},
				{"a regular file", "a/x.sock", func(p string) error { return os.WriteFile(p, nil, 0o644) }, ErrNotSocket},
				{"a directory", "a/x.sock", func(p string) error { return os.Mkdir(p, 0o755) }, ErrNotSocket},
			} {
				t.Run(tc.name, func(t *testing.T) {
					if tc.rel == "c/g1.sock" {
						must(t, os.RemoveAll(filepath.Join(root, "c")))
						must(t, tc.do(filepath.Join(root, tc.rel)))
					} else {
						plant(tc.rel, tc.do)
					}
					start := time.Now()
					got, err := dial(root, tc.rel)
					var oe *net.OpError
					if !errors.Is(err, tc.want) || !errors.As(err, &oe) || oe.Op != "dial" || oe.Addr.String() != filepath.Join(root, tc.rel) {
						t.Fatalf("answered %q, %v; want a dial error naming %s, %v", got, err, filepath.Join(root, tc.rel), tc.want)
					}
					if d := time.Since(start); d > 2*time.Second {
						t.Fatalf("took %s: must fail at once", d)
					}
				})
			}
			for _, rel := range []string{"../outside.sock", "/" + outside, "", "a/../../outside.sock"} {
				if got, err := dial(root, rel); !errors.Is(err, ErrEscapes) {
					t.Errorf("rel %q: %q, %v; want ErrEscapes", rel, got, err)
				}
			}
			// a socket nobody accepts on any more: a dial error, nothing sent
			gone := filepath.Join(root, "a", "gone.sock")
			ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: gone, Net: "unix"})
			must(t, err)
			ln.SetUnlinkOnClose(false)
			ln.Close()
			var oe *net.OpError
			if _, err := dial(root, "a/gone.sock"); !errors.Is(err, syscall.ECONNREFUSED) || !errors.As(err, &oe) || oe.Op != "dial" || oe.Addr.String() != gone {
				t.Fatalf("a dead socket: %v; want a refused dial naming %s", err, gone)
			}
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
