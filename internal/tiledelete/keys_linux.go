//go:build linux

package tiledelete

// keys_linux.go — destroying what is xbind's own in a holding area (D352):
// the encrypted volumes' keys, the vault files and kv copies a record
// holds, and finally the record. Each directory is opened from the
// workspace root with no link on the way (openat2 RESOLVE_BENEATH |
// RESOLVE_NO_SYMLINKS), each file acted on through that descriptor by its
// name — never a path resolved again — and a file is overwritten only
// through a descriptor opened without following a link, when it is a
// regular file with one link. Every level listed here is one xbind made
// (validated names); nothing below a volume's own directory is read.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// openDirIn opens the workspace-relative directory rel from root with no
// link on the way; (nil, nil) when it isn't there.
func openDirIn(root, rel string) (*os.File, error) {
	f, err := fsutil.OpenNoSymlinks(root, rel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.IsDir() {
		f.Close()
		return nil, fmt.Errorf("%s isn't a directory", rel)
	}
	return f, nil
}

// destroyIn removes the entry name of the directory d (held open): a
// regular file with one link is first overwritten with zeros through a
// descriptor opened without following a link, and synced, when overwrite;
// anything else is only unlinked. found false: there was nothing.
func destroyIn(d *os.File, name string, overwrite bool) (found, overwritten bool, err error) {
	dfd := int(d.Fd())
	var st unix.Stat_t
	if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return false, false, nil
		}
		return false, false, err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		return true, false, fmt.Errorf("%s is a directory where a file was", name)
	}
	if overwrite && st.Mode&unix.S_IFMT == unix.S_IFREG && st.Nlink == 1 {
		if ok, err := zeroAt(dfd, name); err != nil {
			return true, false, err
		} else {
			overwritten = ok
		}
	}
	if err := unix.Unlinkat(dfd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return true, overwritten, err
	}
	return true, overwritten, nil
}

// zeroAt overwrites the file name of dfd with zeros over its size and
// syncs it: opened without following a link, checked again on the
// descriptor (a regular file, one link). false: it wasn't one to write.
func zeroAt(dfd int, name string) (bool, error) {
	fd, err := unix.Openat(dfd, name, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.EACCES) && chmodNoFollow(dfd, name, 0o600) == nil {
		// xbind's own file, read-only (a gocryptfs.conf is 0400): made
		// writable to its owner first
		fd, err = unix.Openat(dfd, name, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	}
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			return false, nil
		}
		return false, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return false, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return false, nil
	}
	zero := make([]byte, 64<<10)
	for left := st.Size; left > 0; {
		n := min(left, int64(len(zero)))
		if _, err := f.Write(zero[:n]); err != nil {
			return false, err
		}
		left -= n
	}
	return true, f.Sync()
}

// chmodNoFollow changes the mode of the file name of dfd without following
// a link at it: the file opened O_PATH|O_NOFOLLOW (a link is refused), its
// mode changed through that descriptor's /proc entry, which names the
// opened file and nothing else.
func chmodNoFollow(dfd int, name string, mode uint32) error {
	fd, err := unix.Openat(dfd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return fmt.Errorf("%s is no regular file", name)
	}
	return unix.Chmod(fmt.Sprintf("/proc/self/fd/%d", fd), mode)
}

// subdirs lists the directories of d that want (a name, or "*": any plain
// name not starting with "."): what xbind made at a volume level.
func subdirs(d *os.File, want string) ([]string, error) {
	if want != "*" {
		var st unix.Stat_t
		if err := unix.Fstatat(int(d.Fd()), want, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
			return nil, nil
		}
		return []string{want}, nil
	}
	if _, err := d.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	ents, err := d.ReadDir(-1) // walk-ok: one level xbind made (a volume root's resources, deployments, partitions)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.Type()&fs.ModeType == fs.ModeDir && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// VolumeDirs lists the volume directories of r's held encrypted volume
// roots (workspace-relative), each level opened with no link on the way,
// and the namespace directories above them (each holding a namespace's own
// kv file).
func VolumeDirs(root string, r *Record) (vols, nss []string, err error) {
	own := HoldRel(Dir, r.ID)
	for _, v := range r.Volumes {
		shape := volumeShape(v, own)
		if shape == nil {
			return nil, nil, fmt.Errorf("%s is no held volume root", v)
		}
		level := []string{v}
		for i, want := range shape {
			var next []string
			for _, dir := range level {
				d, err := openDirIn(root, dir)
				if err != nil {
					return nil, nil, err
				}
				if d == nil {
					continue
				}
				names, err := subdirs(d, want)
				d.Close()
				if err != nil {
					return nil, nil, err
				}
				for _, n := range names {
					next = append(next, dir+"/"+n)
				}
				if want == "fs" && i > 0 {
					nss = append(nss, dir) // the namespace: <dep> or <dep>/<pkey>
				}
			}
			level = next
		}
		vols = append(vols, level...)
	}
	return vols, nss, nil
}

// DestroyVolumeKeys destroys the key of every volume r holds — each
// volume's gocryptfs.conf and the copies gocryptfs makes of it — overwrite
// first where hold's filesystem makes that mean something, then syncs each
// volume's directory. It answers how many volumes had a key (n) and how
// many key files were overwritten. Run again, it finds none.
func DestroyVolumeKeys(root string, r *Record, overwrite bool) (n, overwritten int, err error) {
	vols, _, err := VolumeDirs(root, r)
	if err != nil {
		return 0, 0, err
	}
	for _, v := range vols {
		d, err := openDirIn(root, v)
		if err != nil {
			return n, overwritten, err
		}
		if d == nil {
			continue
		}
		had := false
		for _, name := range volumeKeyNames {
			found, ow, err := destroyIn(d, name, overwrite)
			if err != nil {
				d.Close()
				return n, overwritten, fmt.Errorf("%s/%s: %w", v, name, err)
			}
			had = had || found
			if ow {
				overwritten++
			}
		}
		err = d.Sync() // the unlink is durable before the step says it is done
		d.Close()
		if err != nil {
			return n, overwritten, err
		}
		if had {
			n++
		}
	}
	return n, overwritten, nil
}

// VolumeKeysLeft lists the volume keys still in r's held volumes (the key
// step's check: none).
func VolumeKeysLeft(root string, r *Record) ([]string, error) {
	vols, _, err := VolumeDirs(root, r)
	if err != nil {
		return nil, err
	}
	var left []string
	for _, v := range vols {
		d, err := openDirIn(root, v)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		for _, name := range volumeKeyNames {
			var st unix.Stat_t
			if unix.Fstatat(int(d.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
				left = append(left, v+"/"+name)
			}
		}
		d.Close()
	}
	return left, nil
}

// sealedTrees are the vault's held files, which hold its values sealed under
// the vault's own key (DEK): under each record's tree.
const sealedTrees = TreeDir + "/data/vault"

// RemoveSealed removes what r holds sealed under the vault's key — the held
// vault files (its tile's, its deployments' and people's partitions', its
// backup keys' files once they are erased), the copy of its kv buckets
// (kv.db beside the record) and each held namespace's kv file — overwritten
// first where overwrite. These stores are xbind's own: no sandbox ever
// wrote under data/vault or into a kv file. It answers how many files it
// removed.
func RemoveSealed(root string, r *Record, overwrite bool) (n int, err error) {
	own := HoldRel(Dir, r.ID)
	if c, err := removeFileIn(root, own, "kv.db", overwrite); err != nil {
		return n, err
	} else {
		n += c
	}
	if c, err := removeTreeIn(root, own+"/"+path.Dir(sealedTrees), path.Base(sealedTrees), overwrite, 0); err != nil {
		return n, err
	} else {
		n += c
	}
	_, nss, err := VolumeDirs(root, r)
	if err != nil {
		return n, err
	}
	for _, ns := range nss {
		c, err := removeFileIn(root, ns, "kv.db", overwrite)
		if err != nil {
			return n, err
		}
		n += c
	}
	return n, nil
}

// DestroyFile destroys the file name of the workspace-relative directory
// dir — xbind's own, in the holding area — overwritten first when
// overwrite (a regular file with one link), its directory synced. found
// false: it wasn't there.
func DestroyFile(root, dir, name string, overwrite bool) (found bool, err error) {
	if !strings.HasPrefix(dir, Dir+"/") && !strings.HasPrefix(dir, XbinDir+"/") {
		return false, fmt.Errorf("%s isn't in the holding area", dir)
	}
	n, err := removeFileIn(root, dir, name, overwrite)
	return n > 0, err
}

// removeFileIn destroys the file name in the workspace-relative directory
// dir (1: it was there).
func removeFileIn(root, dir, name string, overwrite bool) (int, error) {
	d, err := openDirIn(root, dir)
	if err != nil || d == nil {
		return 0, err
	}
	defer d.Close()
	found, _, err := destroyIn(d, name, overwrite)
	if err != nil {
		return 0, fmt.Errorf("%s/%s: %w", dir, name, err)
	}
	if !found {
		return 0, nil
	}
	return 1, d.Sync()
}

// maxSealedDepth bounds removeTreeIn: data/vault's held levels are at most
// .partitions/<TK>/<dep>/<pk>.json.
const maxSealedDepth = 6

// removeTreeIn removes the directory name of the workspace-relative
// directory dir and everything in it — a tree of xbind's own (the held
// vault) — each level opened with no link on the way, files destroyed as
// destroyIn does, a link only unlinked. It answers the files removed.
func removeTreeIn(root, dir, name string, overwrite bool, depth int) (int, error) {
	if depth > maxSealedDepth {
		return 0, fmt.Errorf("%s/%s is deeper than the vault's held files go", dir, name)
	}
	d, err := openDirIn(root, dir+"/"+name)
	if err != nil || d == nil {
		return 0, err
	}
	ents, err := d.ReadDir(-1) // walk-ok: a held vault tree, xbind's own and small
	if err != nil {
		d.Close()
		return 0, err
	}
	n := 0
	for _, e := range ents {
		if e.Type()&fs.ModeType == fs.ModeDir {
			c, err := removeTreeIn(root, dir+"/"+name, e.Name(), overwrite, depth+1)
			n += c
			if err != nil {
				d.Close()
				return n, err
			}
			continue
		}
		if _, _, err := destroyIn(d, e.Name(), overwrite); err != nil {
			d.Close()
			return n, fmt.Errorf("%s/%s/%s: %w", dir, name, e.Name(), err)
		}
		n++
	}
	_ = d.Sync()
	d.Close()
	p, err := openDirIn(root, dir)
	if err != nil || p == nil {
		return n, err
	}
	defer p.Close()
	if err := unix.Unlinkat(int(p.Fd()), name, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
		return n, err
	}
	return n, p.Sync()
}

// HoldLeft lists what the holding root hold still has beside the record
// (Unlink's check: nothing).
func HoldLeft(root, hold string) ([]string, error) {
	d, err := openDirIn(root, hold)
	if err != nil || d == nil {
		return nil, err
	}
	defer d.Close()
	names, err := d.Readdirnames(-1) // walk-ok: one level of a holding root, emptied
	if err != nil {
		return nil, err
	}
	var left []string
	for _, n := range names {
		if n != RecordFile {
			left = append(left, n)
		}
	}
	return left, nil
}

// RemoveHold removes the holding root hold — empty but for its record,
// which goes with it when record — from its parent, opened with no link on
// the way: rmdir, so a holding root that isn't empty stays.
func RemoveHold(root, hold string, record bool) error {
	if _, err := holdAbs(root, hold); err != nil {
		return err
	}
	if record {
		if _, err := removeFileIn(root, hold, RecordFile, false); err != nil {
			return err
		}
	}
	p, err := openDirIn(root, path.Dir(hold))
	if err != nil || p == nil {
		return err
	}
	defer p.Close()
	if err := unix.Unlinkat(int(p.Fd()), path.Base(hold), unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("removing %s: %w", hold, err)
	}
	return p.Sync()
}

// RemoveEmptyDirs removes the workspace-relative directory rel under
// .xbin/resenc/ — a deleted tile's mountpoints, empty once its views went
// down — and the empty directories in it, depth levels at most, each
// opened with no link on the way and removed with rmdir: a directory that
// holds anything, or is mounted on, stays (left lists them). Nothing is
// unlinked but empty directories.
func RemoveEmptyDirs(root, rel string, depth int) (left []string, err error) {
	if err := checkRel(rel); err != nil || !strings.HasPrefix(rel, ".xbin/resenc/") {
		return nil, fmt.Errorf("%s is no mountpoint directory of xbind's", rel)
	}
	return rmEmpty(root, rel, depth)
}

func rmEmpty(root, rel string, depth int) ([]string, error) {
	d, err := openDirIn(root, rel)
	if err != nil || d == nil {
		return nil, err
	}
	ents, err := d.ReadDir(-1) // walk-ok: a deleted tile's mountpoints, xbind's own, a few levels
	d.Close()
	if err != nil {
		return nil, err
	}
	var left []string
	for _, e := range ents {
		sub := rel + "/" + e.Name()
		if e.Type()&fs.ModeType != fs.ModeDir || depth == 0 {
			left = append(left, sub)
			continue
		}
		l, err := rmEmpty(root, sub, depth-1)
		if err != nil {
			return left, err
		}
		left = append(left, l...)
	}
	if len(left) > 0 {
		return left, nil
	}
	p, err := openDirIn(root, path.Dir(rel))
	if err != nil || p == nil {
		return nil, err
	}
	defer p.Close()
	if err := unix.Unlinkat(int(p.Fd()), path.Base(rel), unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
		if errors.Is(err, unix.EBUSY) || errors.Is(err, unix.ENOTEMPTY) {
			return []string{rel}, nil
		}
		return nil, err
	}
	return nil, nil
}
