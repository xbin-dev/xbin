//go:build linux

package hometree

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// diff_linux.go — bx __treediff <a> <b>: where two trees first differ, in
// the digest's own order and by its own fields (D256 review F2). A
// migration whose two digests do not match runs it, so that the person and
// an admin are told WHICH entry and WHAT about it — never an unexplained
// "does not match" on every run.

// differ walks two trees in step.
type differ struct {
	devA, devB     uint64
	firstA, firstB map[devKey]string // hard-link groups, as the digest has them
	bufA, bufB     []byte
}

// FirstDifference is the first entry, in the digest's order, where the
// trees at a and b differ, and what about it (the zero Difference: none).
func FirstDifference(a, b string) (Difference, error) {
	fa, sa, err := openRoot(a)
	if err != nil {
		return Difference{}, err
	}
	defer unix.Close(fa)
	fb, sb, err := openRoot(b)
	if err != nil {
		return Difference{}, err
	}
	defer unix.Close(fb)
	d := &differ{devA: uint64(sa.Dev), devB: uint64(sb.Dev), firstA: map[devKey]string{}, firstB: map[devKey]string{},
		bufA: make([]byte, 1<<20), bufB: make([]byte, 1<<20)}
	if diff, err := d.entry(".", fa, "", &sa, fb, "", &sb); err != nil || diff.Field != "" {
		return diff, err
	}
	return d.dir(".", fa, fb)
}

func differs(path, field string, a, b any) Difference {
	return Difference{Path: path, Field: field, A: fmt.Sprint(a), B: fmt.Sprint(b)}
}

// dir compares the entries of two open directories.
func (d *differ) dir(rel string, fa, fb int) (Difference, error) {
	if depthOf(rel) >= MaxDepth {
		return Difference{}, fmt.Errorf("%s: %s", rel, limitWhy("depth"))
	}
	na, err := names(fa)
	if err != nil {
		return Difference{}, fmt.Errorf("%s: %w", rel, err)
	}
	nb, err := names(fb)
	if err != nil {
		return Difference{}, fmt.Errorf("%s (the copy): %w", rel, err)
	}
	i, j := 0, 0
	for i < len(na) || j < len(nb) {
		switch {
		case j >= len(nb) || i < len(na) && na[i] < nb[j]:
			return Difference{Path: join(rel, na[i]), Field: "missing", A: "there", B: "not there"}, nil
		case i >= len(na) || nb[j] < na[i]:
			return Difference{Path: join(rel, nb[j]), Field: "extra", A: "not there", B: "there"}, nil
		}
		name, p := na[i], join(rel, na[i])
		i, j = i+1, j+1
		sa, err := lstatAt(fa, name)
		if err != nil {
			return Difference{}, fmt.Errorf("%s: %w", p, err)
		}
		sb, err := lstatAt(fb, name)
		if err != nil {
			return Difference{}, fmt.Errorf("%s (the copy): %w", p, err)
		}
		if diff, err := d.entry(p, fa, name, &sa, fb, name, &sb); err != nil || diff.Field != "" {
			return diff, err
		}
		if kindOf(sa.Mode) != kDir {
			continue
		}
		ca, err := openDir(fa, name)
		if err != nil {
			return Difference{}, fmt.Errorf("%s: %w", p, err)
		}
		cb, err := openDir(fb, name)
		if err != nil {
			unix.Close(ca)
			return Difference{}, fmt.Errorf("%s (the copy): %w", p, err)
		}
		diff, err := d.dir(p, ca, cb)
		unix.Close(ca)
		unix.Close(cb)
		if err != nil || diff.Field != "" {
			return diff, err
		}
	}
	return Difference{}, nil
}

// entry compares one entry of each tree (name "" — the open fd itself).
func (d *differ) entry(p string, fa int, na string, sa *unix.Stat_t, fb int, nb string, sb *unix.Stat_t) (Difference, error) {
	ka, kb := kindOf(sa.Mode), kindOf(sb.Mode)
	switch {
	case ka != kb:
		return differs(p, "type", string(ka), string(kb)), nil
	case sa.Mode&0o7777 != sb.Mode&0o7777:
		return differs(p, "mode", fmt.Sprintf("%04o", sa.Mode&0o7777), fmt.Sprintf("%04o", sb.Mode&0o7777)), nil
	case sa.Uid != sb.Uid:
		return differs(p, "owner", sa.Uid, sb.Uid), nil
	case sa.Gid != sb.Gid:
		return differs(p, "group", sa.Gid, sb.Gid), nil
	case sa.Mtim != sb.Mtim:
		return differs(p, "mtime", timeWords(sa.Mtim), timeWords(sb.Mtim)), nil
	}
	switch ka {
	case kReg:
		fa1, fb1 := "", ""
		if sa.Nlink > 1 {
			if f, ok := d.firstA[keyOf(sa)]; ok {
				fa1 = f
			} else if len(d.firstA) < MaxLinkGroups {
				d.firstA[keyOf(sa)] = p
			}
		}
		if sb.Nlink > 1 {
			if f, ok := d.firstB[keyOf(sb)]; ok {
				fb1 = f
			} else if len(d.firstB) < MaxLinkGroups {
				d.firstB[keyOf(sb)] = p
			}
		}
		if fa1 != fb1 {
			return differs(p, "hard links", "first name "+orNone(fa1), "first name "+orNone(fb1)), nil
		}
		if sa.Size != sb.Size {
			return differs(p, "size", sa.Size, sb.Size), nil
		}
		if fa1 == "" && na != "" {
			ha, err := d.hash(fa, na, sa, d.bufA)
			if err != nil {
				return Difference{}, fmt.Errorf("%s: %w", p, err)
			}
			hb, err := d.hash(fb, nb, sb, d.bufB)
			if err != nil {
				return Difference{}, fmt.Errorf("%s (the copy): %w", p, err)
			}
			if !bytes.Equal(ha, hb) {
				return differs(p, "content", fmt.Sprintf("sha256 %x", ha[:8]), fmt.Sprintf("sha256 %x", hb[:8])), nil
			}
		}
	case kLink:
		ta, err := readlinkAt(fa, na)
		if err != nil {
			return Difference{}, fmt.Errorf("%s: %w", p, err)
		}
		tb, err := readlinkAt(fb, nb)
		if err != nil {
			return Difference{}, fmt.Errorf("%s (the copy): %w", p, err)
		}
		if ta != tb {
			return differs(p, "target", ta, tb), nil
		}
	case kChr, kBlk:
		if sa.Rdev != sb.Rdev {
			return differs(p, "device", sa.Rdev, sb.Rdev), nil
		}
	}
	xa, err := listXattrs(fa, na)
	if err != nil {
		return Difference{}, fmt.Errorf("%s: %w", p, err)
	}
	xb, err := listXattrs(fb, nb)
	if err != nil {
		return Difference{}, fmt.Errorf("%s (the copy): %w", p, err)
	}
	xa, xb = personal(xa), personal(xb)
	ma := map[string][]byte{}
	for _, x := range xa {
		ma[x.name] = x.value
	}
	for _, x := range xb {
		if v, ok := ma[x.name]; !ok {
			return differs(p, "xattr "+x.name, "not there", fmt.Sprintf("%d bytes", len(x.value))), nil
		} else if !bytes.Equal(v, x.value) {
			return differs(p, "xattr "+x.name, fmt.Sprintf("%d bytes", len(v)), fmt.Sprintf("%d bytes, other", len(x.value))), nil
		}
		delete(ma, x.name)
	}
	for n, v := range ma {
		return differs(p, "xattr "+n, fmt.Sprintf("%d bytes", len(v)), "not there"), nil
	}
	return Difference{}, nil
}

func orNone(s string) string {
	if s == "" {
		return "(itself)"
	}
	return s
}

// hash is a regular file's content SHA-256 (as the digest takes it).
func (d *differ) hash(dir int, name string, st *unix.Stat_t, buf []byte) ([]byte, error) {
	s := &summer{buf: buf}
	sum, err := s.content(dir, name, st)
	if err != nil {
		return nil, err
	}
	if len(sum) != sha256.Size {
		return nil, errors.New("no digest")
	}
	return sum, nil
}
