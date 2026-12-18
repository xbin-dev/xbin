package tileicon

import (
	"bytes"
	"fmt"
	"image/color"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestConcurrentIcons: many sizes of many tiles at once, while one tile's
// icon.svg is replaced again and again (a new file renamed over it, as an
// editor saves) — mid-render, some of the time. Every answer is a whole
// icon of one version, at the size asked, and the tag it comes with is
// that version's: never a mix, never another tile's. The renders never
// exceed Concurrency at once. Run under -race -count=20 (heavy lock).
func TestConcurrentIcons(t *testing.T) {
	r := NewRenderer()
	versions := map[string][][]byte{} // tile → the files it may have
	for i := 0; i < 3; i++ {
		versions[fmt.Sprintf("apps/svg%d", i)] = [][]byte{svgDoc(fmt.Sprintf(`<circle cx="8" cy="8" r="%d" fill="#%02x0000"/>`, 3+i, 80*i+40))}
	}
	for i := 0; i < 2; i++ {
		versions[fmt.Sprintf("apps/png%d", i)] = [][]byte{encode(t, solid(256+256*i, color.NRGBA{0, uint8(100 + 50*i), 0, 255}))}
	}
	const flip = "apps/flip"
	versions[flip] = [][]byte{
		svgDoc(`<rect width="16" height="16" fill="#ff0000"/>`),
		svgDoc(`<path d="M0 0L16 16H0z" fill="#0000ff"/>`),
	}
	nameOf := func(b []byte) string {
		if bytes.HasPrefix(b, pngSignature) {
			return PNGName
		}
		return SVGName
	}
	// what each version must give, made by a service of its own
	want := map[string]*Icon{}
	ref := NewService(r)
	for tile, vs := range versions {
		for _, v := range vs {
			icon, st := ref.Make(Key{Tile: tile}, mem(map[string][]byte{nameOf(v): v}), Day)
			if icon == nil {
				t.Fatalf("%s: %s", tile, st.Problem)
			}
			want[tile+"\x00"+icon.Tag] = icon
		}
	}
	root := t.TempDir()
	dirs := map[string]string{}
	var tiles []string
	for tile, vs := range versions {
		d := filepath.Join(root, filepath.FromSlash(tile))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, nameOf(vs[0])), vs[0], 0o644); err != nil {
			t.Fatal(err)
		}
		dirs[tile] = d
		tiles = append(tiles, tile)
	}

	s := NewService(r)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // the editor
		defer wg.Done()
		for i := 1; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			tmp := filepath.Join(dirs[flip], fmt.Sprintf(".icon-%d.tmp", i))
			if err := os.WriteFile(tmp, versions[flip][i%2], 0o644); err != nil {
				t.Error(err)
				return
			}
			if err := os.Rename(tmp, filepath.Join(dirs[flip], SVGName)); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	var readers sync.WaitGroup
	for g := 0; g < 16; g++ {
		readers.Add(1)
		go func(seed uint64) {
			defer readers.Done()
			rnd := rand.New(rand.NewPCG(seed, 7))
			for i := 0; i < 30; i++ {
				tile := tiles[rnd.IntN(len(tiles))]
				size := Sizes[rnd.IntN(len(Sizes))]
				b, st := s.Get(Key{Tile: tile, Root: root}, dirSource(dirs[tile]), size, Day)
				if b == nil {
					t.Errorf("%s at %d: no icon: %s", tile, size, st.Problem)
					return
				}
				w := want[tile+"\x00"+st.Tag]
				if w == nil {
					t.Errorf("%s: tag %s is none of the tile's versions", tile, st.Tag)
					return
				}
				if !bytes.Equal(b, w.PNG[size]) {
					t.Errorf("%s at %d: the bytes aren't the tag's icon", tile, size)
					return
				}
			}
		}(uint64(g))
	}
	readers.Wait()
	close(stop)
	wg.Wait()
	if p := r.peak.Load(); p > Concurrency {
		t.Fatalf("%d renders at once, bound %d", p, Concurrency)
	}
	if r.live.Load() != 0 {
		t.Fatal("an instance is still open")
	}
}
