package tileicon

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// --- bounds ---

// bounded runs f and asserts xbind stayed within bounds while it did: every
// module instance closed, no goroutine left behind, and at most maxAlloc
// bytes allocated by the whole process (Go's heap holds the module's
// linear memory too, so this bounds what a render can take).
func bounded(t *testing.T, maxAlloc uint64, f func()) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	g0 := runtime.NumGoroutine()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > maxAlloc {
		t.Errorf("allocated %d MiB, bound %d MiB", got>>20, maxAlloc>>20)
	}
	if n := shared.live.Load(); n != 0 {
		t.Errorf("%d module instances still open", n)
	}
	// wazero's watcher of a call's context ends just after the call: wait
	// for it (a leak fails by the test's own timeout).
	for runtime.NumGoroutine() > g0 {
		time.Sleep(time.Millisecond)
	}
}

// renderBound is what one render may allocate in all: its memory cap
// grown by doubling (each growth a copy), plus the pictures.
const renderBound = 3*MemoryLimit + 32<<20

// --- sources ---

// memSource is a tile whose files are in memory.
type memSource struct {
	files map[string][]byte
	errs  map[string]error
	opens atomic.Int64
}

func mem(files map[string][]byte) *memSource { return &memSource{files: files} }

func (m *memSource) Open(name string) (io.ReadCloser, fs.FileInfo, error) {
	m.opens.Add(1)
	if err := m.errs[name]; err != nil {
		return nil, nil, err
	}
	b, ok := m.files[name]
	if !ok {
		return nil, nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), memInfo{name, int64(len(b)), int64(crc32.ChecksumIEEE(b))}, nil
}

// memInfo's modification time is its content's checksum: another content
// is another identity, as a write would make it.
type memInfo struct {
	name  string
	size  int64
	mtime int64
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0o644 }
func (i memInfo) ModTime() time.Time { return time.Unix(0, i.mtime) }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }

// dirSource is a tile in a directory (os.Open: the tests' own files).
type dirSource string

func (d dirSource) Open(name string) (io.ReadCloser, fs.FileInfo, error) {
	f, err := os.Open(filepath.Join(string(d), name))
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// make1 makes an icon of one file's bytes the way a tile's would be.
func make1(t *testing.T, s *Service, name string, data []byte) (*Icon, State) {
	t.Helper()
	return s.Make(Key{Tile: "apps/t"}, mem(map[string][]byte{name: data}), Day)
}

// --- pictures ---

func solid(side int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return img
}

// gradient is a picture with something in every pixel.
func gradient(side int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x ^ y), uint8(128 + x%128)})
		}
	}
	return img
}

func encode(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func decode(t testing.TB, b []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("the served bytes don't decode: %v", err)
	}
	return img
}

// chunk is one PNG chunk with its checksum.
func chunk(typ string, data []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
	b.WriteString(typ)
	b.Write(data)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(typ), data...)))
	return b.Bytes()
}

func ihdr(w, h uint32, depth, colorType, interlace byte) []byte {
	d := make([]byte, 13)
	binary.BigEndian.PutUint32(d, w)
	binary.BigEndian.PutUint32(d[4:], h)
	d[8], d[9], d[12] = depth, colorType, interlace
	return chunk("IHDR", d)
}

func zlibOf(t testing.TB, raw []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	return b.Bytes()
}

// zlibZeros is the zlib stream of n zero bytes, made without holding them.
func zlibZeros(t testing.TB, n int) []byte {
	t.Helper()
	var b bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
	block := make([]byte, 1<<20)
	for n > 0 {
		k := min(n, len(block))
		if _, err := zw.Write(block[:k]); err != nil {
			t.Fatal(err)
		}
		n -= k
	}
	zw.Close()
	return b.Bytes()
}

// pngOf assembles a PNG from chunks.
func pngOf(chunks ...[]byte) []byte {
	out := append([]byte{}, pngSignature...)
	for _, c := range chunks {
		out = append(out, c...)
	}
	return out
}

// adam7 is img's raw scanlines for an interlaced 8-bit RGBA PNG.
func adam7(img *image.NRGBA) []byte {
	passes := [7][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}}
	side := img.Bounds().Dx()
	var raw []byte
	for _, p := range passes {
		for y := p[1]; y < side; y += p[3] {
			if p[0] >= side {
				break
			}
			raw = append(raw, 0)
			for x := p[0]; x < side; x += p[2] {
				o := img.PixOffset(x, y)
				raw = append(raw, img.Pix[o:o+4]...)
			}
		}
	}
	return raw
}

func svgDoc(body string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 16 16">` + body + `</svg>`)
}

// at is img's pixel at x, y, unpremultiplied.
func at(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// allClear reports a picture with nothing drawn.
func allClear(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				return false
			}
		}
	}
	return true
}

func hasFinding(fs []Finding, rule string) bool {
	for _, f := range fs {
		if f.Rule == rule {
			return true
		}
	}
	return false
}

func wantProblem(t *testing.T, st State, contains string) {
	t.Helper()
	if st.Has() {
		t.Fatalf("an icon was made (tag %s); want the problem %q", st.Tag, contains)
	}
	if !strings.Contains(st.Problem, contains) {
		t.Fatalf("problem %q, want it to say %q", st.Problem, contains)
	}
}
