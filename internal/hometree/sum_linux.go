//go:build linux

package hometree

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"

	"golang.org/x/sys/unix"
)

// recorder writes the digest's records: every field fixed-size or
// length-prefixed, so no two trees encode to the same bytes.
type recorder struct {
	h   hash.Hash
	buf [8]byte
}

func (r *recorder) u8(v byte) { r.h.Write([]byte{v}) }
func (r *recorder) u32(v uint32) {
	binary.BigEndian.PutUint32(r.buf[:4], v)
	r.h.Write(r.buf[:4])
}
func (r *recorder) u64(v uint64) {
	binary.BigEndian.PutUint64(r.buf[:8], v)
	r.h.Write(r.buf[:8])
}
func (r *recorder) bytes(b []byte) {
	r.u32(uint32(len(b)))
	r.h.Write(b)
}
func (r *recorder) str(s string) { r.bytes([]byte(s)) }

// summer computes a tree's digest (TreeSum).
type summer struct {
	rec      recorder
	man      recorder // the manifest: what each entry's lstat said
	statOnly bool     // the manifest alone: nothing read from an entry
	rootDev  uint64
	first    map[devKey]string // an inode met with more than one link → its first path
	counts   Counts
	buf      []byte
}

// TreeSum is the digest of the tree at root (the package's comment says
// what it covers), and its manifest. It fails — never a digest of part of
// a tree — on an entry it cannot read, on a mount beneath root, on a file
// that changes while it is read, and past a limit (MaxDirEntries,
// MaxDepth, MaxLinkGroups).
func TreeSum(root string) (Sum, error) { return treeSum(root, false) }

// TreeManifest is TreeSum's Manifest alone: a walk of lstats, nothing
// read from a file, its xattrs or its link target — the cheap second look
// that a tree has not changed since its digest (D256 review F1).
func TreeManifest(root string) (Sum, error) { return treeSum(root, true) }

func treeSum(root string, statOnly bool) (Sum, error) {
	fd, st, err := openRoot(root)
	if err != nil {
		return Sum{}, err
	}
	defer unix.Close(fd)
	s := &summer{rec: recorder{h: sha256.New()}, man: recorder{h: sha256.New()}, statOnly: statOnly,
		rootDev: uint64(st.Dev), first: map[devKey]string{}, buf: make([]byte, 1<<20)}
	s.rec.str(Format)
	s.man.str(Format + "/manifest")
	var xs []xattr
	if !statOnly {
		if xs, err = listXattrs(fd, ""); err != nil {
			return Sum{}, fmt.Errorf(".: %w", err)
		}
	}
	s.record(".", &st, xs, nil, "")
	s.counts.Entries++
	s.counts.Dirs++
	if err := s.dir(fd, "."); err != nil {
		return Sum{}, err
	}
	out := Sum{Format: Format, Manifest: hex.EncodeToString(s.man.h.Sum(nil)), Counts: s.counts, RootDev: uint64(st.Dev), RootIno: st.Ino}
	if !statOnly {
		out.Digest = hex.EncodeToString(s.rec.h.Sum(nil))
	}
	return out, nil
}

// manifest records what an entry's lstat says, into the manifest.
func (s *summer) manifest(rel string, st *unix.Stat_t) {
	m := &s.man
	m.str(rel)
	m.u8(kindOf(st.Mode))
	m.u64(st.Ino)
	m.u64(uint64(st.Ctim.Sec))
	m.u64(uint64(st.Ctim.Nsec))
	m.u64(uint64(st.Mtim.Sec))
	m.u64(uint64(st.Mtim.Nsec))
	m.u64(uint64(st.Size))
	m.u32(st.Mode)
	m.u32(st.Uid)
	m.u32(st.Gid)
}

// record hashes one entry. content is a regular file's SHA-256 (nil for a
// later name of a hard-link group, whose first path is in extra instead);
// extra is a symlink's target.
func (s *summer) record(rel string, st *unix.Stat_t, xs []xattr, content []byte, extra string) {
	s.manifest(rel, st)
	if s.statOnly {
		return
	}
	r := &s.rec
	r.str(rel)
	k := kindOf(st.Mode)
	r.u8(k)
	r.u32(st.Mode & 0o7777)
	r.u32(st.Uid)
	r.u32(st.Gid)
	r.u64(uint64(st.Mtim.Sec))
	r.u64(uint64(st.Mtim.Nsec))
	switch k {
	case kReg:
		r.u64(uint64(st.Size))
		r.str(extra) // the first path of its hard-link group, "" for the first
		if extra == "" {
			r.bytes(content)
		}
	case kLink:
		r.str(extra)
	case kChr, kBlk:
		r.u64(uint64(unix.Major(st.Rdev)))
		r.u64(uint64(unix.Minor(st.Rdev)))
	}
	xs = personal(xs)
	r.u32(uint32(len(xs)))
	for _, x := range xs {
		r.str(x.name)
		r.bytes(x.value)
	}
}

// dir hashes the entries of the open directory fd (at rel), depth first.
func (s *summer) dir(fd int, rel string) error {
	if depthOf(rel) >= MaxDepth {
		return fmt.Errorf("%s: %s", rel, limitWhy("depth"))
	}
	ns, err := names(fd)
	if errors.Is(err, errTooManyEntries) {
		return fmt.Errorf("%s: %s", rel, limitWhy("entries"))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	for _, name := range ns {
		p := join(rel, name)
		st, err := lstatAt(fd, name)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if uint64(st.Dev) != s.rootDev {
			return fmt.Errorf("%s: another filesystem is mounted here — a tree with a mount beneath it is not summed", p)
		}
		k := kindOf(st.Mode)
		if k == 0 {
			return fmt.Errorf("%s: an entry of an unknown kind (mode %o)", p, st.Mode)
		}
		var xs []xattr
		if !s.statOnly {
			if xs, err = listXattrs(fd, name); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
		}
		s.counts.Entries++
		switch k {
		case kDir:
			s.counts.Dirs++
			s.record(p, &st, xs, nil, "")
			child, err := openDir(fd, name)
			if err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			var cst unix.Stat_t
			if err := unix.Fstat(child, &cst); err != nil || !sameInode(&cst, &st) {
				unix.Close(child)
				return fmt.Errorf("%s: it changed while it was read", p)
			}
			err = s.dir(child, p)
			unix.Close(child)
			if err != nil {
				return err
			}
		case kReg:
			s.counts.Files++
			if st.Nlink > 1 {
				if first, ok := s.first[keyOf(&st)]; ok {
					s.counts.HardLinks++
					s.record(p, &st, xs, nil, first)
					continue
				}
				if len(s.first) >= MaxLinkGroups {
					return fmt.Errorf("%s: %s", p, limitWhy("links"))
				}
				s.first[keyOf(&st)] = p
			}
			s.counts.Bytes += st.Size
			var sum []byte
			if !s.statOnly {
				if sum, err = s.content(fd, name, &st); err != nil {
					return fmt.Errorf("%s: %w", p, err)
				}
			}
			s.record(p, &st, xs, sum, "")
		case kLink:
			s.counts.Symlinks++
			target := ""
			if !s.statOnly {
				if target, err = readlinkAt(fd, name); err != nil {
					return fmt.Errorf("%s: %w", p, err)
				}
			}
			s.record(p, &st, xs, nil, target)
		default:
			s.counts.Special++
			s.record(p, &st, xs, nil, "")
		}
	}
	return nil
}

// readlinkAt is a symlink's target.
func readlinkAt(dir int, name string) (string, error) {
	for size := 256; ; size *= 2 {
		buf := make([]byte, size)
		n, err := unix.Readlinkat(dir, name, buf)
		if err != nil {
			return "", err
		}
		if n < size {
			return string(buf[:n]), nil
		}
	}
}

// zeros is what a hole reads as.
var zeros = make([]byte, 1<<20)

// content is the SHA-256 of a regular file's logical bytes — its holes as
// zeros, without reading them where the filesystem says where they are
// (SEEK_DATA/SEEK_HOLE; where it does not, every byte is read).
func (s *summer) content(dir int, name string, st *unix.Stat_t) ([]byte, error) {
	fd, err := openRead(dir, name)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	var fst unix.Stat_t
	if err := unix.Fstat(fd, &fst); err != nil {
		return nil, err
	}
	if !sameInode(&fst, st) || fst.Size != st.Size || fst.Mtim != st.Mtim {
		return nil, errors.New("it changed while it was read")
	}
	h := sha256.New()
	if err := eachExtent(fd, st.Size, func(off, n int64, data bool) error {
		if !data {
			for n > 0 {
				k := min(n, int64(len(zeros)))
				h.Write(zeros[:k])
				n -= k
			}
			return nil
		}
		return readRange(fd, off, n, s.buf, func(b []byte) error { _, err := h.Write(b); return err })
	}); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// eachExtent calls fn for the file's ranges in order — data, or a hole —
// up to size: by SEEK_DATA/SEEK_HOLE where the filesystem has them, else
// one range of data.
func eachExtent(fd int, size int64, fn func(off, n int64, data bool) error) error {
	off := int64(0)
	for off < size {
		data, err := unix.Seek(fd, off, unix.SEEK_DATA)
		switch {
		case errors.Is(err, unix.ENXIO):
			return fn(off, size-off, false) // nothing but a hole to the end
		case err != nil:
			// (no SEEK_DATA here: all of it is data)
			return fn(off, size-off, true)
		}
		if data > size {
			data = size
		}
		if data > off {
			if err := fn(off, data-off, false); err != nil {
				return err
			}
		}
		if data >= size {
			return nil
		}
		hole, err := unix.Seek(fd, data, unix.SEEK_HOLE)
		if err != nil || hole > size {
			hole = size
		}
		if hole <= data {
			hole = size
		}
		if err := fn(data, hole-data, true); err != nil {
			return err
		}
		off = hole
	}
	return nil
}

// readRange reads n bytes at off through buf, handing each piece to fn;
// a file shorter than that is an error (it changed while read).
func readRange(fd int, off, n int64, buf []byte, fn func([]byte) error) error {
	for n > 0 {
		k := min(n, int64(len(buf)))
		got, err := unix.Pread(fd, buf[:k], off)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if got == 0 {
			return io.ErrUnexpectedEOF
		}
		if err := fn(buf[:got]); err != nil {
			return err
		}
		off += int64(got)
		n -= int64(got)
	}
	return nil
}
