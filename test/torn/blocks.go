package main

// Which blocks of a state can't be read, by the format alone: a block is good
// when all of its bytes come from one write of it.

import (
	"bytes"
	"hash/fnv"
	"slices"
)

func sum(b []byte) uint64 {
	h := fnv.New64a()
	h.Write(b)
	return h.Sum64()
}

// goodBlocks is every header and block that was ever written, by file.
func (r *recording) goodBlocks() map[int]map[uint64]bool {
	good := map[int]map[uint64]bool{}
	for _, l := range [][]op{r.base, r.ops} {
		for i := range l {
			o := &l[i]
			if o.kind != opWrite {
				continue
			}
			m := good[o.file]
			if m == nil {
				m = map[uint64]bool{}
				good[o.file] = m
			}
			off, data := o.off, o.data
			if off == 0 && len(data) >= headerSize {
				m[sum(data[:headerSize])] = true
				off, data = headerSize, data[headerSize:]
			}
			for len(data) > 0 && (off-headerSize)%cipherBlock == 0 {
				n := min(cipherBlock, len(data))
				m[sum(data[:n])] = true
				off, data = off+int64(n), data[n:]
			}
		}
	}
	return good
}

// broken lists what can't be read in the files of a database: "journal,
// first block" and the like.
func (c *cutter) broken(good map[int]map[uint64]bool, files []stateFile) []string {
	var out []string
	say := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	zeros := make([]byte, cipherBlock)
	for i := range files {
		f := &files[i]
		role := c.roles[f.num]
		if role.part == "folder" || role.part == "volume" || f.size == 0 {
			continue
		}
		b := f.bytes(nil)
		m := good[f.num]
		if len(b) < headerSize || !m[sum(b[:headerSize])] {
			say(role.part + ", header")
			continue
		}
		for n := 0; headerSize+n*cipherBlock < len(b); n++ {
			k := b[headerSize+n*cipherBlock:]
			k = k[:min(len(k), cipherBlock)]
			if !m[sum(k)] && !bytes.Equal(k, zeros) {
				if n == 0 {
					say(role.part + ", first block")
				} else {
					say(role.part + ", later block")
				}
			}
		}
	}
	if len(out) == 0 {
		out = []string{"nothing"}
	}
	return out
}
