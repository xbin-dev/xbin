package main

// Files beside the databases: a tile keeps more than a database in its folder.
// They promise less. A block that was being written when the power went may be
// unreadable (and stays so, that is known). A file that was cut in the middle
// of a block may have lost that block's beginning: gocryptfs cuts the block
// off and writes it anew. But what was synced and not touched since must be
// there, and nothing may ever read as something that was never written.

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
)

// act is one thing done to a file.
type act struct {
	Begin, End int // calls made before it began, and when it was done
	Content    []byte
	Touched    [2]int // the blocks it changed, from and up to
	Sync       bool   // everything before it is on the disk once it is done
}

// plainFile is one file and all that was done to it.
type plainFile struct{ Acts []act }

// naming is when a name began to mean a file; nil: it is gone.
type naming struct {
	Begin, End int
	File       *plainFile
}

// others is all files of a volume that aren't databases.
type others struct{ Names map[string][]naming }

func (o *others) now(name string) *plainFile {
	if ns := o.Names[name]; len(ns) > 0 {
		return ns[len(ns)-1].File
	}
	return nil
}

func (o *others) paths() []string {
	ps := make([]string, 0, len(o.Names))
	for p := range o.Names {
		ps = append(ps, p)
	}
	slices.Sort(ps)
	return ps
}

// fileStep has process 0 do rq and answers when it began and ended.
func (s *session) fileStep(what string, rq request) (begin, end int) {
	rq.Path = filepath.Join(s.view, rq.Path)
	if rq.To != "" {
		rq.To = filepath.Join(s.view, rq.To)
	}
	begin = s.rec.mark()
	s.step(what, -1, func() {
		_, err := s.proc(0).must(rq)
		check(err)
	})
	return begin, s.rec.mark()
}

// put writes data into the file at off, and syncs it if told so.
func (s *session) put(name string, off int64, data []byte, sync bool) {
	f := s.other.now(name)
	begin, end := s.fileStep("other file", request{Do: "write", Path: name, Off: off, Data: data, Sync: sync})
	if f == nil {
		f = &plainFile{Acts: []act{{Begin: begin, End: begin}}}
		s.other.Names[name] = append(s.other.Names[name], naming{begin, end, f})
	}
	old := f.Acts[len(f.Acts)-1].Content
	c := make([]byte, max(int64(len(old)), off+int64(len(data))))
	copy(c, old)
	copy(c[off:], data)
	from := min(int(off), len(old)) / plainBlock // a write behind the end fills what is between
	f.Acts = append(f.Acts, act{Begin: begin, End: end, Content: c, Touched: [2]int{from, (int(off) + len(data) - 1) / plainBlock}, Sync: sync})
}

// shorten truncates the file.
func (s *session) shorten(name string, size int64) {
	f := s.other.now(name)
	begin, end := s.fileStep("other file", request{Do: "truncate", Path: name, Size: size})
	old := f.Acts[len(f.Acts)-1].Content
	f.Acts = append(f.Acts, act{Begin: begin, End: end, Content: slices.Clone(old[:size]), Touched: [2]int{int(size) / plainBlock, len(old) / plainBlock}})
}

// rename gives the file another name; one that had it is gone.
func (s *session) rename(from, to string) {
	f := s.other.now(from)
	begin, end := s.fileStep("other file", request{Do: "rename", Path: from, To: to})
	s.other.Names[to] = append(s.other.Names[to], naming{begin, end, f})
	s.other.Names[from] = append(s.other.Names[from], naming{begin, end, nil})
}

// judge says what is wrong with the file called name as it was read back
// (rp, or gone), when the power may have gone at any moment from first to
// last; "" when nothing is. Only without encryption (plain) can a block be
// old in some of its sectors and new in the others.
func (o *others) judge(name string, rp *reply, gone bool, first, last int, plain bool) string {
	why := ""
	ns := o.Names[name]
	for i := len(ns) - 1; i >= 0; i-- {
		n := ns[i]
		if n.Begin >= first && i > 0 {
			continue // it didn't mean this yet
		}
		switch {
		case n.File == nil && gone, n.Begin >= first && gone:
			return ""
		case n.File == nil:
			why = "is there after it was renamed or removed"
		case gone:
			why = "isn't there"
			if !n.File.synced(last) {
				return ""
			}
		default:
			if why = n.File.judge(rp, first, last, plain); why == "" {
				return ""
			}
		}
		if n.File != nil && i < len(ns)-1 && n.File.synced(last) {
			continue // an older meaning: the rename may not be on the disk yet
		}
	}
	return why
}

// synced: some state of the file was on the disk before last.
func (f *plainFile) synced(last int) bool { return f.sure(last) > 0 }

// sure is the act up to which everything is on the disk.
func (f *plainFile) sure(last int) int {
	for i := len(f.Acts) - 1; i > 0; i-- {
		if f.Acts[i].Sync && f.Acts[i].End <= last {
			return i
		}
	}
	return 0
}

func (f *plainFile) judge(rp *reply, first, last int, plain bool) string {
	lo, hi := f.sure(last), 0
	for i, a := range f.Acts {
		if a.Begin < first {
			hi = i
		}
	}
	hi = max(lo, hi)
	least, most := len(f.Acts[lo].Content), len(f.Acts[lo].Content)
	for i, a := range f.Acts[lo : hi+1] {
		least, most = min(least, len(a.Content)), max(most, len(a.Content))
		if i > 0 && len(a.Content) < len(f.Acts[lo+i-1].Content) {
			least = min(least, a.Touched[0]*plainBlock)
		}
	}
	if rp.Size < int64(least) || rp.Size > int64(most) {
		return fmt.Sprintf("has %d bytes, not %d to %d", rp.Size, least, most)
	}
	for b, got := range rp.Blocks {
		touched := false
		for _, a := range f.Acts[lo+1 : hi+1] {
			touched = touched || a.Touched[0] <= b && b <= a.Touched[1]
		}
		if got.Err != "" {
			if touched {
				continue // it was being written: known to be lost
			}
			return fmt.Sprintf("block %d, which nobody wrote since it was synced: %s", b, got.Err)
		}
		at := func(c []byte) []byte { // the block in content c, zeros behind its end
			var z [plainBlock]byte
			if off := b * plainBlock; off < len(c) {
				copy(z[:], c[off:])
			}
			return z[:len(got.Data)]
		}
		unit := plainBlock
		if plain {
			unit = sector
		}
		for off := 0; off < len(got.Data); off += unit {
			end := min(off+unit, len(got.Data))
			ok := b*plainBlock >= len(f.Acts[lo].Content) && bytes.Equal(got.Data[off:end], make([]byte, end-off))
			for _, a := range f.Acts[lo : hi+1] {
				ok = ok || bytes.Equal(got.Data[off:end], at(a.Content)[off:end])
			}
			if !ok {
				return fmt.Sprintf("block %d reads as something that was never in it", b)
			}
		}
	}
	return ""
}
