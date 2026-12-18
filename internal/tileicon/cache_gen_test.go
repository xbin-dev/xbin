package tileicon

import (
	"bytes"
	"io"
	"io/fs"
	"sync/atomic"
	"testing"
)

// readCounting is a memSource that counts the bytes read of its files.
type readCounting struct {
	*memSource
	read atomic.Int64
}

type countedReader struct {
	io.ReadCloser
	n *atomic.Int64
}

func (c countedReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func (r *readCounting) Open(name string) (io.ReadCloser, fs.FileInfo, error) {
	rc, fi, err := r.memSource.Open(name)
	if err != nil {
		return nil, nil, err
	}
	return countedReader{rc, &r.read}, fi, nil
}

// TestListingAfterASaveReadsNoIconAgain: a save somewhere in the tile bumps
// its save generation (an agent at work does that many times a second, and
// every listing asks about every tile) — the icon file is opened and its
// identity looked at, but read again only when it is another file.
func TestListingAfterASaveReadsNoIconAgain(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#3350FF"/></svg>`)
	src := &readCounting{memSource: mem(map[string][]byte{SVGName: svg})}
	s := NewService(nil)
	first := s.Lookup(Key{Tile: "apps/x", Root: "/r", Gen: 1}, src)
	if !first.Has() {
		t.Fatalf("no icon: %+v", first)
	}
	read := src.read.Load()
	if read == 0 {
		t.Fatal("the first lookup read nothing")
	}
	for gen := uint64(2); gen < 50; gen++ {
		if st := s.Lookup(Key{Tile: "apps/x", Root: "/r", Gen: gen}, src); st.Tag != first.Tag {
			t.Fatalf("generation %d: tag %q, want %q", gen, st.Tag, first.Tag)
		}
	}
	if got := src.read.Load(); got != read {
		t.Errorf("%d more bytes of the icon were read over 48 saves elsewhere in the tile, want none", got-read)
	}
	// the same generation again: not even an open
	opens := src.opens.Load()
	s.Lookup(Key{Tile: "apps/x", Root: "/r", Gen: 49}, src)
	if src.opens.Load() != opens {
		t.Error("a lookup under the kept key opened the tile's files")
	}
	// another file under the name: read, and its tag shown
	src.files[SVGName] = bytes.Replace(svg, []byte("#3350FF"), []byte("#00A86B"), 1)
	if st := s.Lookup(Key{Tile: "apps/x", Root: "/r", Gen: 50}, src); !st.Has() || st.Tag == first.Tag {
		t.Errorf("a changed icon kept the old tag: %+v", st)
	}
	// another code root (a pinned checkpoint): nothing kept is trusted
	read = src.read.Load()
	s.Lookup(Key{Tile: "apps/x", Root: "/other", Gen: 50}, src)
	if src.read.Load() == read {
		t.Error("a lookup under another code root trusted the kept state without reading")
	}
}
