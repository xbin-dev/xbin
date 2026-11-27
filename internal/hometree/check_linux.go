//go:build linux

package hometree

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// refusedListed is how many refusals a check lists with their paths (it
// counts them all).
const refusedListed = 20

// checker is one preflight (CheckTree).
type checker struct {
	rootDev  uint64
	uids     idMap
	gids     idMap
	overUID  uint32 // the kernel's overflow ids (overflowIDs)
	overGID  uint32
	inodes   map[devKey]bool // regular files with more than one link, met once
	xattrs   map[string]int  // name → its index in out.Xattrs
	tooLinks bool            // MaxLinkGroups was passed (refused once)
	out      Check
}

// CheckTree is the preflight of the tree at root: what is in it, and
// everything the copy could not give the volume — each with its path.
// An error is a tree that cannot be read; a refusal is in the answer.
func CheckTree(root string) (Check, error) {
	fd, st, err := openRoot(root)
	if err != nil {
		return Check{}, err
	}
	defer unix.Close(fd)
	c := &checker{rootDev: uint64(st.Dev), uids: readIDMap("uid_map"), gids: readIDMap("gid_map"), inodes: map[devKey]bool{}, xattrs: map[string]int{}}
	c.overUID, c.overGID = overflowIDs()
	c.out.RootDev, c.out.RootIno = uint64(st.Dev), st.Ino
	xs, err := listXattrs(fd, "")
	if err != nil {
		return Check{}, fmt.Errorf(".: %w", err)
	}
	c.entry(".", &st, xs)
	c.out.Dirs++
	if err := c.dir(fd, "."); err != nil {
		return Check{}, err
	}
	return c.out, nil
}

// refuse notes one thing the volume cannot be given.
func (c *checker) refuse(rel, why string) {
	c.out.RefusedCount++
	if len(c.out.Refused) < refusedListed {
		c.out.Refused = append(c.out.Refused, Refusal{Path: rel, Why: why})
	}
}

// entry counts one entry and judges what it carries.
func (c *checker) entry(rel string, st *unix.Stat_t, xs []xattr) {
	c.out.Entries++
	switch {
	case !c.uids.mapped(st.Uid) || !c.gids.mapped(st.Gid):
		c.refuse(rel, fmt.Sprintf("its owner (%d:%d) is not one this host's sandboxes map — it shows as the overflow id, and a copy could not be given it", st.Uid, st.Gid))
	case st.Uid == c.overUID || st.Gid == c.overGID:
		// Where the sandboxes map a range, the overflow id is inside it: an
		// owner they do NOT map (another host user's file) shows as it, and
		// a copy would give the file to "nobody" — writable, or unreadable,
		// as it never was. A file that really is nobody's looks the same:
		// refused too (the review's F3)
		c.refuse(rel, fmt.Sprintf("its owner or group is %d:%d — the id the kernel shows for an owner this host's sandboxes do not map (a file of another host user), and the id of nobody; xbind cannot tell the two apart, so it does not copy it: in a session, give it to a user of the home (chown), or move it out of the home", st.Uid, st.Gid))
	}
	host := false
	for _, x := range xs {
		switch {
		case OverlayArtefact(x.name):
			c.refuse(rel, "it carries the extended attribute "+x.name+": an overlay's own, which the home's overlay would act on")
		case HostOwned(x.name):
			host = true
		default:
			// each name once, with the entry that has its LARGEST value: the
			// probe asks the volume to take that one
			if i, ok := c.xattrs[x.name]; !ok {
				c.xattrs[x.name] = len(c.out.Xattrs)
				c.out.Xattrs = append(c.out.Xattrs, XattrAt{Name: x.name, Path: rel, Size: len(x.value)})
			} else if len(x.value) > c.out.Xattrs[i].Size {
				c.out.Xattrs[i].Path, c.out.Xattrs[i].Size = rel, len(x.value)
			}
		}
	}
	// the tree's earliest and latest mtimes: the probe asks the volume to
	// keep both
	t := TimeAt{Sec: st.Mtim.Sec, Nsec: st.Mtim.Nsec, Path: rel}
	if c.out.MtimeMin == nil || t.Sec < c.out.MtimeMin.Sec || t.Sec == c.out.MtimeMin.Sec && t.Nsec < c.out.MtimeMin.Nsec {
		tt := t
		c.out.MtimeMin = &tt
	}
	if c.out.MtimeMax == nil || t.Sec > c.out.MtimeMax.Sec || t.Sec == c.out.MtimeMax.Sec && t.Nsec > c.out.MtimeMax.Nsec {
		tt := t
		c.out.MtimeMax = &tt
	}
	if host {
		c.out.HostLabels++
	}
	// the ciphertext's own: a block per directory (its IV file) and per
	// file (its header and last block), and 32 bytes per 4096 of content
	const block = 4096
	switch kindOf(st.Mode) {
	case kDir:
		c.out.Cipher += block
	case kReg:
		alloc := st.Blocks * 512
		c.out.Cipher += block + (alloc+block-1)/block*(block+32)
	default:
		c.out.Cipher += block
	}
}

// dir judges the entries of the open directory fd (at rel), depth first.
func (c *checker) dir(fd int, rel string) error {
	if depthOf(rel) >= MaxDepth {
		c.refuse(rel, limitWhy("depth"))
		return nil // (not walked into)
	}
	ns, err := names(fd)
	if errors.Is(err, errTooManyEntries) {
		c.refuse(rel, limitWhy("entries"))
		return nil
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
		if uint64(st.Dev) != c.rootDev {
			c.out.Entries++
			c.refuse(p, "another filesystem is mounted here — what is beneath a mount is not the home's to copy")
			continue // (not walked into)
		}
		xs, err := listXattrs(fd, name)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		c.entry(p, &st, xs)
		switch kindOf(st.Mode) {
		case kDir:
			c.out.Dirs++
			child, err := openDir(fd, name)
			if err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			err = c.dir(child, p)
			unix.Close(child)
			if err != nil {
				return err
			}
		case kReg:
			c.out.Files++
			if st.Nlink > 1 {
				if c.inodes[keyOf(&st)] {
					c.out.HardLinks++
					continue
				}
				if len(c.inodes) >= MaxLinkGroups {
					if !c.tooLinks {
						c.tooLinks = true
						c.refuse(p, limitWhy("links"))
					}
					continue
				}
				c.inodes[keyOf(&st)] = true
			}
			c.out.Bytes += st.Size
			c.out.Allocated += st.Blocks * 512
		case kLink:
			c.out.Symlinks++
		case kFifo, kSock:
			c.out.Special++
		case kChr:
			if st.Rdev == 0 {
				c.refuse(p, "a 0:0 character device — an overlay's whiteout, which the home's overlay would read as a deleted name")
			} else {
				c.refuse(p, fmt.Sprintf("a character device (%d:%d): a device node cannot be made in a sandbox, so it cannot be copied", unix.Major(st.Rdev), unix.Minor(st.Rdev)))
			}
		case kBlk:
			c.refuse(p, fmt.Sprintf("a block device (%d:%d): a device node cannot be made in a sandbox, so it cannot be copied", unix.Major(st.Rdev), unix.Minor(st.Rdev)))
		default:
			c.refuse(p, fmt.Sprintf("an entry of an unknown kind (mode %o)", st.Mode))
		}
	}
	return nil
}
