package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// damaged is a file whose blocks in bad can't be read: like the kernel it
// answers what is before the first of them, and an I/O error only where
// nothing is.
type damaged struct {
	data []byte
	bad  []int64
}

func (d damaged) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) && off+int64(n) < int64(len(d.data)) {
		at := off + int64(n)
		if slices.Contains(d.bad, at/BlockSize) {
			return n, &os.PathError{Op: "read", Path: "f", Err: syscall.EIO}
		}
		end := min((at/BlockSize+1)*BlockSize, int64(len(d.data)))
		n += copy(p[n:], d.data[at:end])
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// A block that can't be read is zeros, everything around it is what it was,
// and each such block is told once, whatever the size of the reads.
func TestUnreadableBlocksReadAsZeros(t *testing.T) {
	data := make([]byte, 6*BlockSize+100)
	for i := range data {
		data[i] = byte(i/BlockSize) + 1
	}
	bad := []int64{0, 3, 4, 6}
	want := bytes.Clone(data)
	for _, b := range bad {
		clear(want[b*BlockSize : min((b+1)*BlockSize, int64(len(want)))])
	}
	for _, size := range []int{1000, BlockSize, 32 << 10, 1 << 20} {
		var lost Unreadable
		r := &blockReader{f: damaged{data, bad}, size: int64(len(data)), lost: func(b int64) error { lost.add("f", b, 1); return nil }}
		var got bytes.Buffer
		if _, err := io.CopyBuffer(&got, r, make([]byte, size)); err != nil {
			t.Fatalf("reads of %d: %v", size, err)
		}
		if !bytes.Equal(got.Bytes(), want) {
			t.Errorf("reads of %d: the file isn't what it was around the damage", size)
		}
		if parts := []LostPart{{"f", 0, 1}, {"f", 3, 2}, {"f", 6, 1}}; !reflect.DeepEqual(lost.Parts, parts) {
			t.Errorf("reads of %d: told of %v, want %v", size, lost.Parts, parts)
		}
	}
	// nobody is told of it: an error, as for a tile's source. And who is told
	// can say that the whole view is gone, which looks the same.
	gone := errors.New("the view is gone")
	for name, lost := range map[string]func(int64) error{"an I/O error": nil, "the view is gone": func(int64) error { return gone }} {
		_, err := io.Copy(io.Discard, &blockReader{f: damaged{data, bad}, size: int64(len(data)), lost: lost})
		if lost == nil && !errors.Is(err, syscall.EIO) || lost != nil && !errors.Is(err, gone) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// onWrite calls f at the first write that holds mark.
type onWrite struct {
	bytes.Buffer
	mark string
	f    func()
}

func (w *onWrite) Write(p []byte) (int, error) {
	if w.f != nil && bytes.Contains(p, []byte(w.mark)) {
		w.f()
		w.f = nil
	}
	return w.Buffer.Write(p)
}

// A running tile's files grow and are cut while they are archived. The member
// is as long as its header says, or the archive ends with an error there.
func TestAFileChangesWhileItIsRead(t *testing.T) {
	for name, c := range map[string]struct {
		change func(p string) error
		want   string
	}{
		"it grows":   {func(p string) error { return os.WriteFile(p, []byte("a line\nand another"), 0o600) }, "a line\n"},
		"it is cut":  {func(p string) error { return os.Truncate(p, 3) }, "a l\x00\x00\x00\x00"},
		"it is gone": {func(p string) error { return os.Truncate(p, 0) }, strings.Repeat("\x00", 7)},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "log")
			for f, body := range map[string]string{p: "a line\n", filepath.Join(dir, "next"): "whole"} {
				if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			buf := &onWrite{mark: "p/log", f: func() { // its header is written, its content isn't read yet
				if err := c.change(p); err != nil {
					t.Error(err)
				}
			}}
			w := NewWriter(buf)
			if err := errors.Join(w.Tree("p/", dir, nil), w.Close()); err != nil {
				t.Fatal(err)
			}
			tr := tar.NewReader(buf)
			got := map[string]string{}
			for {
				h, err := tr.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				b, _ := io.ReadAll(tr)
				got[h.Name] = string(b)
			}
			if got["p/log"] != c.want || got["p/next"] != "whole" {
				t.Errorf("archived %q, want %q", got, c.want)
			}
		})
	}
}

// What couldn't be read is the archive's last member, and an archive that has
// everything has no such member.
func TestTheListOfWhatCouldNotBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("aa"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := func(tell func(w *Writer)) (raw []byte, names []string, lost Unreadable) {
		t.Helper()
		var buf bytes.Buffer
		w := NewWriter(&buf)
		if err := w.Manifest(Manifest{Component: "apps/x"}); err != nil {
			t.Fatal(err)
		}
		top, err := os.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer top.Close()
		if err := w.View(FSPrefix+"files/", top, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		tell(w)
		if err := errors.Join(w.File(KVName, 0o644, []byte("{}")), w.Close()); err != nil {
			t.Fatal(err)
		}
		raw = bytes.Clone(buf.Bytes())
		r, err := NewReader(&buf)
		if err != nil {
			t.Fatal(err)
		}
		for {
			n, _, err := r.Next()
			if err == io.EOF {
				return raw, names, r.Lost
			}
			if err != nil {
				t.Fatal(err)
			}
			names = append(names, n)
		}
	}
	members := []string{FSPrefix + "files/a", KVName}
	raw, names, lost := archive(func(*Writer) {})
	if !slices.Equal(names, members) || len(lost.Parts) != 0 || bytes.Contains(raw, []byte(UnreadableName)) {
		t.Errorf("a whole archive holds %v and lacks %v", names, lost)
	}
	raw, names, lost = archive(func(w *Writer) {
		w.lost.add(FSPrefix+"files/a", 0, 1)
		w.lost.add(FSPrefix+"files/photos/", 0, 0)
		w.lost.add(FSPrefix+"files/shut/", 0, 0)
	})
	if want := []LostPart{{FSPrefix + "files/a", 0, 1}, {Name: FSPrefix + "files/photos/"}, {Name: FSPrefix + "files/shut/"}}; !slices.Equal(names, members) || !reflect.DeepEqual(lost.Parts, want) || lost.More != 0 {
		t.Errorf("an archive that lacks something holds %v and lacks %+v", names, lost)
	}
	tr, last := tar.NewReader(bytes.NewReader(raw)), ""
	for h, err := tr.Next(); err == nil; h, err = tr.Next() {
		last = h.Name
	}
	if last != UnreadableName {
		t.Errorf("the list isn't the last member: %s is", last)
	}

	// a disk that dies: the list has an end, and says how much it leaves out
	var many Unreadable
	for i := range int64(maxLostParts + 5) {
		many.add("f", 2*i, 1)
	}
	if b, _ := json.Marshal(many); len(many.Parts) != maxLostParts || many.More != 5 || !bytes.Contains(b, []byte(`"more":5`)) {
		t.Errorf("%d parts, %d more", len(many.Parts), many.More)
	}
}

// Of a view with nothing wrong Damaged visits no file, and it ends when it is
// told to. (Files with bad blocks need a real one: volumeacts_linux_test.go in
// internal/broker.)
func TestNothingIsDamaged(t *testing.T) {
	dir := t.TempDir()
	if err := errors.Join(os.Mkdir(filepath.Join(dir, "d"), 0o700), os.WriteFile(filepath.Join(dir, "d", "f"), make([]byte, 3*BlockSize+1), 0o600),
		os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	top, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer top.Close()
	alive := func() error { return nil }
	visit := func(rel string, _ *os.File, _ io.Reader) error { t.Errorf("%s is damaged", rel); return nil }
	var u Unreadable
	if err := u.Damaged(t.Context(), "p/", top, alive, visit); err != nil || len(u.Parts) != 0 {
		t.Errorf("a whole view: %v %v", u, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := top.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := u.Damaged(ctx, "p/", top, alive, visit); !errors.Is(err, context.Canceled) {
		t.Errorf("after its end was asked for: %v", err)
	}
}
