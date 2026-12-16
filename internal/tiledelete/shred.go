package tiledelete

// shred.go — what overwriting a file before unlinking it means on a
// holding root's filesystem (D352; the study's §8). An overwrite reaches
// the blocks a file had only on a filesystem that writes a file in place,
// on a disk that writes a block where it was told to: ext2/3/4 or xfs on a
// local spinning disk. Everywhere else it is not done, and the record says
// why — never "shredded" where it isn't:
//
//   - btrfs, bcachefs, zfs, f2fs, nilfs: copy-on-write or log-structured,
//     the old blocks (and every snapshot's, every reflink's) stay;
//   - cephfs, nfs, smb and other network filesystems: the server decides
//     where a write lands (ceph's BlueStore writes new blobs, replicas and
//     snapshots keep the old ones);
//   - an overlay's upper, FUSE: the filesystem beneath decides;
//   - tmpfs: memory, freed on unlink, gone at a reboot;
//   - a solid-state disk: its controller remaps blocks (wear levelling,
//     TRIM), so an overwrite lands elsewhere;
//   - a loop device: the file it lives in decides.
//
// xfs keeps one caveat in its words: a file that shares blocks with a copy
// (a reflink) is copied on write, so those blocks are not reached.

import (
	"fmt"
	"path/filepath"
)

// Filesystem magic numbers (statfs f_type) the decision names.
const (
	magicExt      = 0xEF53
	magicXFS      = 0x58465342
	magicBtrfs    = 0x9123683E
	magicBcachefs = 0xCA451A4E
	magicZFS      = 0x2FC12FC1
	magicF2FS     = 0xF2F52010
	magicNilfs    = 0x3434
	magicTmpfs    = 0x01021994
	magicRamfs    = 0x858458F6
	magicOverlay  = 0x794C7630
	magicFUSE     = 0x65735546
	magicCeph     = 0x00C36400
	magicNFS      = 0x6969
	magicSMB2     = 0xFE534D42
	magicCIFS     = 0xFF534D42
)

// fsWords names a filesystem by its magic number.
func fsWords(magic int64) string {
	switch magic {
	case magicExt:
		return "ext4"
	case magicXFS:
		return "xfs"
	case magicBtrfs:
		return "btrfs"
	case magicBcachefs:
		return "bcachefs"
	case magicZFS:
		return "zfs"
	case magicF2FS:
		return "f2fs"
	case magicNilfs:
		return "nilfs"
	case magicTmpfs, magicRamfs:
		return "tmpfs"
	case magicOverlay:
		return "an overlay"
	case magicFUSE:
		return "a FUSE filesystem"
	case magicCeph:
		return "cephfs"
	case magicNFS:
		return "nfs"
	case magicSMB2, magicCIFS:
		return "smb"
	}
	return fmt.Sprintf("a filesystem of type %#x", magic)
}

// unlinkedOnly is what the record says of files only unlinked.
const unlinkedOnly = "files unlinked, not overwritten"

// viability decides from a filesystem's magic number and, for ext4 and
// xfs, whether its disk spins (rotational: nil when it couldn't be told)
// and whether it is a loop device.
func viability(magic int64, rotational *bool, loop bool) (bool, string) {
	name := fsWords(magic)
	switch magic {
	case magicExt, magicXFS:
	case magicBtrfs, magicBcachefs, magicZFS:
		return false, name + " is copy-on-write: an overwrite lands in new blocks and the old ones (and any snapshot's or reflink's) stay — " + unlinkedOnly
	case magicF2FS, magicNilfs:
		return false, name + " is log-structured: an overwrite lands in new blocks — " + unlinkedOnly
	case magicTmpfs, magicRamfs:
		return false, name + " is memory: unlinking frees it, and nothing of it outlives a reboot — " + unlinkedOnly
	case magicOverlay, magicFUSE:
		return false, name + ": the filesystem beneath decides where a write lands — " + unlinkedOnly
	case magicCeph, magicNFS, magicSMB2, magicCIFS:
		return false, name + " is a network filesystem: its servers decide where a write lands, and replicas or snapshots keep the old data — " + unlinkedOnly
	default:
		return false, name + ": not one where an overwrite is known to reach a file's blocks — " + unlinkedOnly
	}
	switch {
	case loop:
		return false, name + " on a loop device: the file it lives in decides where a write lands — " + unlinkedOnly
	case rotational == nil:
		return false, name + " on a disk xbind can't tell spins: an overwrite on a solid-state disk lands elsewhere — " + unlinkedOnly
	case !*rotational:
		return false, name + " on a solid-state disk: its controller remaps blocks, so an overwrite lands elsewhere — " + unlinkedOnly
	}
	why := name + " on a local spinning disk: every file with no other link overwritten once with zeros before it is unlinked"
	if magic == magicXFS {
		why += "; blocks a file shared with a copy (a reflink) are copied on write and not reached"
	}
	return true, why
}

// testViability, in tests, decides for every holding root.
var testViability func(abs string) (bool, string)

// SetTestViability makes every holding root's decision viable, with why,
// for tests of the overwrite (nil: as the filesystem says). It returns the
// restore.
func SetTestViability(f func(abs string) (bool, string)) (restore func()) {
	was := testViability
	testViability = f
	return func() { testViability = was }
}

// Viability is what overwriting means on hold's filesystem (hold
// workspace-relative, a record's holding root).
func Viability(root, hold string) Shred {
	abs := filepath.Join(root, filepath.FromSlash(hold))
	if testViability != nil {
		ok, why := testViability(abs)
		return Shred{Hold: hold, Viable: ok, Why: why}
	}
	ok, why := probeViability(abs)
	return Shred{Hold: hold, Viable: ok, Why: why}
}

// Combined is the record's holding roots' decisions in one: viable only
// when every root's is (never more claimed than was done), why each
// root's own words.
func Combined(sh []Shred) (bool, string) {
	if len(sh) == 0 {
		return false, ""
	}
	ok, why := true, ""
	for i, s := range sh {
		ok = ok && s.Viable
		if len(sh) == 1 {
			return s.Viable, s.Why
		}
		if i > 0 {
			why += "; "
		}
		why += s.Hold + ": " + s.Why
	}
	return ok, why
}
