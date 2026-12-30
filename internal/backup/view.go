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
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
)

// BlockSize is what of a volume's file can be read or not as a whole.
const BlockSize = 4096

// UnreadableName is the member that lists what an archive lacks, an
// Unreadable. An archive with everything in it has none. Every xbind since
// v0.3.79 passes it over in a restore.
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
// couldn't be read, or a folder that couldn't be listed: what was in it isn't
// in the archive.
type LostPart struct {
	Name   string `json:"name"`             // the member they are in; a folder's name ends with a slash
	Block  int64  `json:"block"`            // the first one, counted from 0
	Blocks int64  `json:"blocks,omitempty"` // 0: a folder, or a file that couldn't be opened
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

// ReadUnreadable reads the member UnreadableName.
func ReadUnreadable(r io.Reader) (u Unreadable, err error) {
	return u, json.NewDecoder(io.LimitReader(r, 16<<20)).Decode(&u)
}

// Unreadable is what View couldn't read so far.
func (w *Writer) Unreadable() Unreadable { return w.lost }

// View writes the files beneath top, the open top folder of an encrypted
// volume's view, under prefix, following nothing (Walk). What can't be read
// of them is left out and noted (Unreadable), unless the whole view is gone,
// which looks the same: alive is asked, and its error is the answer.
func (w *Writer) View(prefix string, top *os.File, alive func() error) error {
	lost := func(name string, block, n int64) error {
		err := alive()
		if err == nil {
			w.lost.add(name, block, n)
		}
		return err
	}
	return walker{
		visit: func(rel string, f *os.File, isDir bool) error {
			if isDir {
				return nil
			}
			return w.file(prefix+rel, f, func(block int64) error { return lost(prefix+rel, block, 1) })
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
