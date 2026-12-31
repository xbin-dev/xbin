package backup

// view.go: the files of an encrypted volume in an archive.
//
// gocryptfs encrypts a file in blocks of 4,096 bytes. One whose write was cut
// short, by a power cut for example, doesn't decrypt: whoever reads it gets an
// I/O error, for good, while everything around it can be read. An archive
// goes on without such a block, or the tile would have no backup any more: it
// has zeros in its place, and its last member says where
// (data/unreadable.json; the manifest is written before anything is read).

import (
	"context"
	"errors"
	"io"
	"os"
	"syscall"
)

// BlockSize is what of a volume's file can be read or not as a whole.
const BlockSize = 4096

// UnreadableName is the member that lists what an archive lacks, an
// Unreadable: Reader.Lost. An archive with everything in it has none. Older
// xbinds pass it over in a restore, as any member they don't know.
const UnreadableName = DataPrefix + "unreadable.json"

// maxLostParts bounds an Unreadable's list: a disk that dies has no end of
// them.
const maxLostParts = 1000

// Unreadable is what of an archive's volumes couldn't be read.
type Unreadable struct {
	Parts []LostPart `json:"unreadable"`
	More  int        `json:"more,omitempty"` // how many parts the list has no room for
}

// LostPart is a run of blocks that are zeros in the archive because they
// couldn't be read, or something that isn't in it at all: a folder that
// couldn't be listed, with what was in it, a file that couldn't be opened, a kv
// value that doesn't decrypt, or a part of all of it, of which nobody can say
// which (DataPrefix): an act on the data had failed.
type LostPart struct {
	Name   string `json:"name"`             // the member; a folder's name ends with a slash, a kv value's is KVPrefix<resource>/<key>
	Block  int64  `json:"block"`            // the first one, counted from 0
	Blocks int64  `json:"blocks,omitempty"` // 0: it isn't there at all
}

// add notes n blocks of name from block on: with the last part, if they
// follow it.
func (u *Unreadable) add(name string, block, n int64) {
	if k := len(u.Parts) - 1; k >= 0 && u.Parts[k].Name == name && n > 0 {
		if last := &u.Parts[k]; block <= last.Block+last.Blocks {
			last.Blocks = max(last.Blocks, block+n-last.Block)
			return
		}
	}
	if len(u.Parts) == maxLostParts {
		u.More++
		return
	}
	u.Parts = append(u.Parts, LostPart{Name: name, Block: block, Blocks: n})
}

// Lacks notes that name, which couldn't be read, isn't in the archive.
func (u *Unreadable) Lacks(name string) { u.add(name, 0, 0) }

// Lacks is Unreadable's, of this archive.
func (w *Writer) Lacks(name string) { w.lost.Lacks(name) }

// Unreadable is what couldn't be read so far (View, Lacks).
func (w *Writer) Unreadable() Unreadable { return w.lost }

// View writes the files beneath top, the open top folder of an encrypted
// volume's view, under prefix, following nothing (Walk). What can't be read
// of them is left out and noted (Unreadable), unless the whole view is gone,
// which looks the same: alive is asked, and its error is the answer.
func (w *Writer) View(prefix string, top *os.File, alive func() error) error {
	return w.lost.walk(prefix, top, alive, func(rel string, f *os.File, lost func(int64) error) error {
		return w.file(prefix+rel, f, lost)
	})
}

// Damaged visits the files of such a view that have blocks which can't be
// read, noted in u as View does; r reads one with zeros in their place. It
// reads every file of the view to its end, to find them.
func (u *Unreadable) Damaged(ctx context.Context, prefix string, top *os.File, alive func() error, visit func(rel string, f *os.File, r io.Reader) error) error {
	buf := make([]byte, 1<<20)
	return u.walk(prefix, top, alive, func(rel string, f *os.File, lost func(int64) error) error {
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		damaged := false
		r := &blockReader{f: f, size: fi.Size(), lost: func(block int64) error { damaged = true; return lost(block) }}
		for err == nil {
			if err = ctx.Err(); err == nil {
				_, err = r.Read(buf)
			}
		}
		if err != io.EOF {
			return err
		}
		if !damaged {
			return nil
		}
		return visit(rel, f, &blockReader{f: f, size: fi.Size(), lost: func(int64) error { return alive() }})
	})
}

// walk visits the files beneath top. What can't be read of them is noted in u
// under prefix: a folder or a file here, a block of one by who reads it, who
// calls lost.
func (u *Unreadable) walk(prefix string, top *os.File, alive func() error, visit func(rel string, f *os.File, lost func(block int64) error) error) error {
	lost := func(name string, block, n int64) error {
		err := alive()
		if err == nil {
			u.add(name, block, n)
		}
		return err
	}
	return walker{
		visit: func(rel string, f *os.File, isDir bool) error {
			if isDir {
				return nil
			}
			return visit(rel, f, func(block int64) error { return lost(prefix+rel, block, 1) })
		},
		failed: func(rel string, isDir bool, err error) error {
			if !errors.Is(err, syscall.EIO) {
				return err
			}
			name := prefix + rel
			if isDir && rel != "" {
				name += "/"
			}
			return lost(name, 0, 0)
		},
	}.walk(top, "")
}

// file writes f as the member name, as long as it is now, whatever becomes of
// it meanwhile: a running tile's files grow and are cut. lost is told of each
// block that can't be read (nil: that is an error).
func (w *Writer) file(name string, f *os.File, lost func(block int64) error) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	return w.Stream(name, int64(fi.Mode().Perm()), fi.Size(), &blockReader{f: f, size: fi.Size(), lost: lost})
}

// blockReader reads the first size bytes of f: zeros where a block of them
// can't be read, which lost is told, and where f ends before.
type blockReader struct {
	f         io.ReaderAt
	off, size int64
	lost      func(block int64) error
}

func (r *blockReader) Read(p []byte) (int, error) {
	if r.off == r.size {
		return 0, io.EOF
	}
	p = p[:min(int64(len(p)), r.size-r.off)]
	n, err := r.f.ReadAt(p, r.off)
	if n == 0 && errors.Is(err, syscall.EIO) && r.lost != nil {
		// The kernel reads up to the block it fails at. That one is asked for
		// once more, alone.
		block := r.off / BlockSize
		p = p[:min(int64(len(p)), (block+1)*BlockSize-r.off)]
		if n, err = r.f.ReadAt(p, r.off); n == 0 && err != io.EOF {
			err = r.lost(block)
		}
	}
	if n == 0 {
		if err != nil && err != io.EOF {
			return 0, err
		}
		clear(p) // a block that is lost, or f was cut since
		n = len(p)
	}
	r.off += int64(n)
	return n, nil
}
