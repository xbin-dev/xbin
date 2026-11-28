//go:build linux

package hometree

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// copy_linux.go — the restartable copier (bx __homecopy).
//
// It copies the tree Src INTO the directory Dst/Name, keeping owners, modes
// (set-uid, set-gid and sticky included), mtimes and atimes, symlinks,
// hard links within the tree, FIFOs, sockets, the holes of sparse files and
// the extended attributes that are the person's (HostOwned are not). It is
// built to be killed at any instant and run again:
//
//   - a file's content is written under a temporary name in its directory,
//     given its owner, mode, attributes and times there, and only then
//     renamed over its name — so a name holds either what an earlier run
//     finished or what this one finished, never half of either;
//   - a regular file whose copy already has the source's size and mtime
//     (to the nanosecond) is not written again — its metadata is made right
//     — unless Full is asked (after a verify that did not match);
//   - what the copy holds and the source does not — a file deleted since an
//     earlier run, the temporary name of a run that was killed — is
//     removed, in the copy, before its directory is filled;
//   - a directory's own mode and times are set once everything in it is.
//
// Where it writes, and nowhere else: every change is a call relative to a
// directory it opened beneath Dst/Name — opened by one name at a time with
// O_NOFOLLOW|O_DIRECTORY, or (a hard link's first name) by openat2 with
// RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS from the copy's root — on a single
// name, with the no-follow flag where the call has one. A symlink in the
// copy where a directory belongs is removed and a directory made in its
// place; it is never followed. The source is opened read-only, the same
// way, and is bound read-only besides.

// refused is a property of the source the copy cannot be given.
type refused struct{ path, why string }

func (r *refused) Error() string { return r.path + ": " + r.why }

// IsRefused reports a refusal (as opposed to an error).
func IsRefused(err error) (path, why string, ok bool) {
	var r *refused
	if errors.As(err, &r) {
		return r.path, r.why, true
	}
	return "", "", false
}

// copier is one run of CopyTree.
type copier struct {
	spec      CopySpec
	srcRoot   int
	srcDev    uint64
	dstRoot   int
	links     map[devKey]string // a source inode with more than one link → the path of its first name
	claimed   map[uint64]string // a copy's inode this run kept for a hard-link group → that group's path
	res       CopyResult
	stopAfter int64
	buf       []byte
	seq       int
	overUID   uint32 // the kernel's overflow ids (overflowIDs)
	overGID   uint32
}

// CopyTree runs spec: the copy, or the probe (spec.Probe).
func CopyTree(spec CopySpec) (CopyResult, error) {
	c := &copier{spec: spec, links: map[devKey]string{}, claimed: map[uint64]string{}, buf: make([]byte, 1<<20)}
	c.overUID, c.overGID = overflowIDs()
	if v := os.Getenv(StopAfterEnv); v != "" && len(spec.Probe) == 0 && len(spec.Times) == 0 {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return c.res, fmt.Errorf("%s=%q", StopAfterEnv, v)
		}
		c.stopAfter = n
	}
	if !validName(spec.Name) {
		return c.res, fmt.Errorf("the copy's name %q is not one path component", spec.Name)
	}
	src, sst, err := openRoot(spec.Src)
	if err != nil {
		return c.res, err
	}
	defer unix.Close(src)
	c.srcRoot, c.srcDev = src, uint64(sst.Dev)
	c.res.RootDev, c.res.RootIno = uint64(sst.Dev), sst.Ino
	parent, _, err := openRoot(spec.Dst)
	if err != nil {
		return c.res, err
	}
	defer func() { unix.Close(parent) }()
	for _, w := range spec.Within {
		if !validName(w) {
			return c.res, fmt.Errorf("the copy's directory %q is not one path component", w)
		}
		if spec.Traces {
			if _, err := lstatAt(parent, w); errors.Is(err, unix.ENOENT) {
				return c.res, nil // (nothing there: no traces)
			}
		} else if err := unix.Mkdirat(parent, w, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
			return c.res, fmt.Errorf("%s: %w", w, err)
		}
		next, err := openDir(parent, w) // (never through a link)
		if err != nil {
			return c.res, fmt.Errorf("%s: %w", w, err)
		}
		unix.Close(parent)
		parent = next
	}
	if spec.Traces {
		return c.res, sessionTraces(parent, spec.Name)
	}
	if len(spec.Probe) == 0 && len(spec.Times) == 0 {
		// A volume that has been a person's home is never this copy's to
		// fill: the first session's hold makes the overlay's work directory
		// beside the home, and the kernel's overlay marks the home's root
		// (user.overlay.*) — either, and nothing is written (the review's F5)
		if err := sessionTraces(parent, spec.Name); err != nil {
			return c.res, err
		}
	}
	// the copy's root: made where it is missing; a link or a file there is
	// not a copy of ours
	dst, err := c.ensureDir(parent, spec.Name, spec.Name)
	if err != nil {
		return c.res, err
	}
	defer unix.Close(dst)
	c.dstRoot = dst
	if len(spec.Probe) > 0 || len(spec.Times) > 0 {
		return c.res, c.probe(dst)
	}
	sxs, err := listXattrs(src, "")
	if err != nil {
		return c.res, fmt.Errorf(".: %w", err)
	}
	if err := c.checkXattrs(".", sxs); err != nil {
		return c.res, err
	}
	c.res.Entries++
	c.res.Dirs++
	if err := c.dir(src, dst, "."); err != nil {
		return c.res, err
	}
	if err := c.metaFD(dst, parent, spec.Name, &sst, personal(sxs), "."); err != nil {
		return c.res, err
	}
	return c.res, nil
}

// step counts a change to the copy — and, for a test that asked
// (StopAfterEnv), dies at the exact one.
func (c *copier) step() {
	c.res.Steps++
	if c.stopAfter > 0 && c.res.Steps >= c.stopAfter {
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {} // (the signal is on its way)
	}
}

// ensureDir opens the directory name in parent, made (0700) where it is
// missing. Something else under that name is an earlier run's? Not at the
// copy's root: that is refused.
func (c *copier) ensureDir(parent int, name, rel string) (int, error) {
	st, err := lstatAt(parent, name)
	switch {
	case errors.Is(err, unix.ENOENT):
		if err := unix.Mkdirat(parent, name, 0o700); err != nil {
			return -1, fmt.Errorf("%s: %w", rel, err)
		}
		c.step()
	case err != nil:
		return -1, fmt.Errorf("%s: %w", rel, err)
	case kindOf(st.Mode) != kDir:
		return -1, fmt.Errorf("%s is not a directory (the copy's root): nothing is copied", rel)
	}
	fd, err := openDir(parent, name)
	if err != nil {
		return -1, fmt.Errorf("%s: %w", rel, err)
	}
	return fd, c.writable(fd, rel)
}

// writable makes a directory of the copy writable by this run while it
// fills it (its own mode is set once it is full).
func (c *copier) writable(fd int, rel string) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if st.Mode&0o700 != 0o700 {
		if err := unix.Fchmod(fd, 0o700); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		c.step()
	}
	return nil
}

// checkXattrs refuses an overlay's own attribute (the preflight refused it
// already; the copy does not carry one into the volume either way).
func (c *copier) checkXattrs(rel string, xs []xattr) error {
	for _, x := range xs {
		if OverlayArtefact(x.name) {
			return &refused{rel, "it carries the extended attribute " + x.name + ": an overlay's own, which the home's overlay would act on"}
		}
	}
	return nil
}

// sessionTraces refuses a volume whose home (parent/name) carries what a
// session's overlay leaves: the work directory beside it, or an overlay's
// attribute on it.
func sessionTraces(parent int, name string) error {
	const why = "the volume has been mounted as a person's home (%s): it is not an unfinished copy of this engine's, and nothing in it is written or removed"
	if _, err := lstatAt(parent, "work"); err == nil {
		return &refused{".", fmt.Sprintf(why, "the overlay's work directory is beside it")}
	} else if !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("the volume: %w", err)
	}
	if _, err := lstatAt(parent, name); err != nil {
		return nil // (no home in it yet)
	}
	xs, err := listXattrs(parent, name)
	if err != nil {
		return fmt.Errorf("the volume's %s: %w", name, err)
	}
	for _, x := range xs {
		if OverlayArtefact(x.name) {
			return &refused{".", fmt.Sprintf(why, "its root carries "+x.name)}
		}
	}
	return nil
}

// dir fills the copy's directory dst from the source's src (at rel).
func (c *copier) dir(src, dst int, rel string) error {
	if depthOf(rel) >= MaxDepth {
		return &refused{rel, limitWhy("depth")}
	}
	want, err := names(src)
	if errors.Is(err, errTooManyEntries) {
		return &refused{rel, limitWhy("entries")}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	have, err := names(dst)
	if err != nil {
		return fmt.Errorf("%s (the copy): %w", rel, err)
	}
	inSrc := make(map[string]bool, len(want))
	for _, n := range want {
		inSrc[n] = true
	}
	// what the source no longer has — and what a killed run left — first
	for _, n := range have {
		if !inSrc[n] {
			if err := c.remove(dst, n, join(rel, n)); err != nil {
				return err
			}
		}
	}
	for _, n := range want {
		if err := c.entry(src, dst, n, join(rel, n), inSrc); err != nil {
			return err
		}
	}
	return nil
}

// entry copies one entry name of src into dst.
func (c *copier) entry(src, dst int, name, rel string, inSrc map[string]bool) error {
	st, err := lstatAt(src, name)
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if uint64(st.Dev) != c.srcDev {
		return &refused{rel, "another filesystem is mounted here — what is beneath a mount is not the home's to copy"}
	}
	if st.Uid == c.overUID || st.Gid == c.overGID {
		return &refused{rel, fmt.Sprintf("its owner or group is %d:%d — the id of an owner this host's sandboxes do not map, and of nobody; it is not copied", st.Uid, st.Gid)}
	}
	k := kindOf(st.Mode)
	xs, err := listXattrs(src, name)
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if err := c.checkXattrs(rel, xs); err != nil {
		return err
	}
	xs = personal(xs)
	dst0, derr := lstatAt(dst, name)
	exists := derr == nil
	if derr != nil && !errors.Is(derr, unix.ENOENT) {
		return fmt.Errorf("%s (the copy): %w", rel, derr)
	}
	c.res.Entries++
	switch k {
	case kDir:
		c.res.Dirs++
		if exists && kindOf(dst0.Mode) != kDir {
			// (a file, or a LINK, where a directory belongs: removed, never followed)
			if err := c.remove(dst, name, rel); err != nil {
				return err
			}
		}
		cd, err := c.ensureDir(dst, name, rel)
		if err != nil {
			return err
		}
		defer unix.Close(cd)
		cs, err := openDir(src, name)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		defer unix.Close(cs)
		var cst unix.Stat_t
		if err := unix.Fstat(cs, &cst); err != nil || !sameInode(&cst, &st) {
			return fmt.Errorf("%s: it changed while it was copied", rel)
		}
		if err := c.dir(cs, cd, rel); err != nil {
			return err
		}
		return c.metaFD(cd, dst, name, &st, xs, rel)
	case kReg:
		c.res.Files++
		key := keyOf(&st)
		if st.Nlink > 1 {
			if first, ok := c.links[key]; ok {
				return c.link(dst, name, rel, first, exists, &dst0, inSrc)
			}
		}
		c.res.Bytes += st.Size
		reuse := !c.spec.Full && exists && kindOf(dst0.Mode) == kReg && dst0.Size == st.Size && dst0.Mtim == st.Mtim
		if reuse {
			if st.Nlink > 1 {
				// a group's first name keeps an inode no other path of this run took
				if owner, taken := c.claimed[dst0.Ino]; taken && owner != rel {
					reuse = false
				}
			} else if dst0.Nlink > 1 {
				// one name in the source, more in the copy: its own inode again,
				// never a change to one another name shares
				reuse = false
			}
		}
		if reuse {
			c.res.Skipped++
			if err := c.metaAt(dst, name, &dst0, &st, xs, rel); err != nil {
				return err
			}
		} else {
			if err := c.writeFile(src, dst, name, rel, &st, xs, exists && kindOf(dst0.Mode) == kDir, inSrc); err != nil {
				return err
			}
			c.res.Copied++
		}
		if st.Nlink > 1 {
			if len(c.links) >= MaxLinkGroups {
				return &refused{rel, limitWhy("links")}
			}
			c.links[key] = rel
			now, err := lstatAt(dst, name)
			if err != nil {
				return fmt.Errorf("%s (the copy): %w", rel, err)
			}
			c.claimed[now.Ino] = rel
		}
		return nil
	case kLink:
		c.res.Symlinks++
		target, err := readlinkAt(src, name)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if exists && kindOf(dst0.Mode) == kLink {
			if t, err := readlinkAt(dst, name); err == nil && t == target {
				return c.metaAt(dst, name, &dst0, &st, xs, rel)
			}
		}
		tmp, err := c.tmpName(dst, inSrc, func(n string) error { return unix.Symlinkat(target, dst, n) })
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := c.metaAt(dst, tmp, nil, &st, xs, rel); err != nil {
			return err
		}
		return c.replace(dst, tmp, name, rel, exists && kindOf(dst0.Mode) == kDir)
	case kFifo, kSock:
		c.res.Special++
		if exists && kindOf(dst0.Mode) == k {
			return c.metaAt(dst, name, &dst0, &st, xs, rel)
		}
		typ := uint32(unix.S_IFIFO)
		if k == kSock {
			typ = unix.S_IFSOCK
		}
		tmp, err := c.tmpName(dst, inSrc, func(n string) error { return unix.Mknodat(dst, n, typ|0o600, 0) })
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := c.metaAt(dst, tmp, nil, &st, xs, rel); err != nil {
			return err
		}
		return c.replace(dst, tmp, name, rel, exists && kindOf(dst0.Mode) == kDir)
	case kChr:
		if st.Rdev == 0 {
			return &refused{rel, "a 0:0 character device — an overlay's whiteout, which the home's overlay would read as a deleted name"}
		}
		return &refused{rel, "a character device: a device node cannot be made in a sandbox, so it cannot be copied"}
	case kBlk:
		return &refused{rel, "a block device: a device node cannot be made in a sandbox, so it cannot be copied"}
	}
	return &refused{rel, fmt.Sprintf("an entry of an unknown kind (mode %o)", st.Mode)}
}

// tmpName makes a new entry under a temporary name in dst — one the source
// does not have there — by make(name), and answers the name.
func (c *copier) tmpName(dst int, inSrc map[string]bool, make func(string) error) (string, error) {
	for try := 0; try < 1000; try++ {
		c.seq++
		n := ".xbin-copy-" + strconv.Itoa(os.Getpid()) + "-" + strconv.Itoa(c.seq)
		if inSrc[n] {
			continue
		}
		err := make(n)
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		if err != nil {
			return "", err
		}
		c.step()
		return n, nil
	}
	return "", errors.New("no free temporary name")
}

// replace renames tmp over name in dst (a directory there is removed
// first: a rename does not replace one with a file).
func (c *copier) replace(dst int, tmp, name, rel string, isDir bool) error {
	if isDir {
		if err := c.remove(dst, name, rel); err != nil {
			return err
		}
	}
	// removes-ok: the copy's own temporary name renamed over its entry, inside the copy (Dst/Name), never the source
	if err := unix.Renameat(dst, tmp, dst, name); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	c.step()
	return nil
}

// writeFile writes a regular file's content and metadata under a
// temporary name and renames it over name.
func (c *copier) writeFile(src, dst int, name, rel string, st *unix.Stat_t, xs []xattr, overDir bool, inSrc map[string]bool) error {
	sfd, err := openRead(src, name)
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	defer unix.Close(sfd)
	var fst unix.Stat_t
	if err := unix.Fstat(sfd, &fst); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if !sameInode(&fst, st) || fst.Size != st.Size || fst.Mtim != st.Mtim {
		return fmt.Errorf("%s: it changed while it was copied", rel)
	}
	dfd := -1
	tmp, err := c.tmpName(dst, inSrc, func(n string) error {
		fd, err := unix.Openat(dst, n, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		dfd = fd
		return err
	})
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	ok := false
	defer func() {
		if dfd >= 0 {
			unix.Close(dfd)
		}
		if !ok {
			// removes-ok: this run's own temporary file, by its name, in the copy (Dst/Name)
			_ = unix.Unlinkat(dst, tmp, 0)
		}
	}()
	// the content: the source's data ranges, at their offsets; its holes
	// are left as holes (and the size set at the end covers a last one)
	err = eachExtent(sfd, st.Size, func(off, n int64, data bool) error {
		if !data {
			return nil
		}
		at := off
		return readRange(sfd, off, n, c.buf, func(b []byte) error {
			for len(b) > 0 {
				w, err := unix.Pwrite(dfd, b, at)
				if errors.Is(err, unix.EINTR) {
					continue
				}
				if err != nil {
					return err
				}
				c.res.Written += int64(w)
				at += int64(w)
				b = b[w:]
				c.step()
			}
			return nil
		})
	})
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if err := unix.Ftruncate(dfd, st.Size); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	c.step()
	if err := unix.Close(dfd); err != nil {
		dfd = -1
		return fmt.Errorf("%s: %w", rel, err)
	}
	dfd = -1
	if err := c.metaAt(dst, tmp, nil, st, xs, rel); err != nil {
		return err
	}
	if err := c.replace(dst, tmp, name, rel, overDir); err != nil {
		return err
	}
	ok = true
	return nil
}

// link makes name in dst another name of the copy of first (a hard link
// within the tree), unless it is one already.
func (c *copier) link(dst int, name, rel, first string, exists bool, dst0 *unix.Stat_t, inSrc map[string]bool) error {
	c.res.HardLinks++
	dir, base := path.Split(first)
	pfd := c.dstRoot
	if dir != "" {
		fd, err := unix.Openat2(c.dstRoot, path.Clean(dir), &unix.OpenHow{
			Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS | unix.RESOLVE_NO_XDEV,
		})
		if err != nil {
			return fmt.Errorf("%s: the copy of its first name %s: %w", rel, first, err)
		}
		defer unix.Close(fd)
		pfd = fd
	}
	fst, err := lstatAt(pfd, base)
	if err != nil || kindOf(fst.Mode) != kReg {
		return fmt.Errorf("%s: the copy of its first name %s is not a file (%v)", rel, first, err)
	}
	if exists && kindOf(dst0.Mode) == kReg && dst0.Ino == fst.Ino {
		return nil // (linked by an earlier run)
	}
	tmp, err := c.tmpName(dst, inSrc, func(n string) error { return unix.Linkat(pfd, base, dst, n, 0) })
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	return c.replace(dst, tmp, name, rel, exists && kindOf(dst0.Mode) == kDir)
}

// remove removes name from the copy's directory dir, and what is in it:
// an entry of the COPY that the source does not have (deleted since an
// earlier run) or a killed run's temporary name. Never followed: a link is
// removed as the link.
func (c *copier) remove(dir int, name, rel string) error {
	st, err := lstatAt(dir, name)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s (the copy): %w", rel, err)
	}
	if kindOf(st.Mode) == kDir {
		fd, err := openDir(dir, name)
		if err != nil {
			return fmt.Errorf("%s (the copy): %w", rel, err)
		}
		if err := c.writable(fd, rel); err != nil {
			unix.Close(fd)
			return err
		}
		ns, err := names(fd)
		if err == nil {
			for _, n := range ns {
				if err = c.remove(fd, n, join(rel, n)); err != nil {
					break
				}
			}
		}
		unix.Close(fd)
		if err != nil {
			return err
		}
		// removes-ok: an emptied directory of the copy (Dst/Name) that the source does not have
		if err := unix.Unlinkat(dir, name, unix.AT_REMOVEDIR); err != nil {
			return fmt.Errorf("%s (the copy): %w", rel, err)
		}
	} else {
		// removes-ok: an entry of the copy (Dst/Name) that the source does not have, or a killed run's temporary name
		if err := unix.Unlinkat(dir, name, 0); err != nil {
			return fmt.Errorf("%s (the copy): %w", rel, err)
		}
	}
	c.res.Removed++
	c.step()
	return nil
}

// metaAt makes name in dst (cur: what it is now, nil for an entry this run
// just made) have the source's owner, attributes, mode and mtime — in that
// order: a chown takes set-uid, set-gid and a file capability away, and an
// attribute is set while the mode still lets this run write it.
func (c *copier) metaAt(dst int, name string, cur, st *unix.Stat_t, xs []xattr, rel string) error {
	k := kindOf(st.Mode)
	chowned := false
	if cur == nil || cur.Uid != st.Uid || cur.Gid != st.Gid {
		if err := unix.Fchownat(dst, name, int(st.Uid), int(st.Gid), unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return fmt.Errorf("%s: owner %d:%d: %w", rel, st.Uid, st.Gid, err)
		}
		c.step()
		chowned = true
	}
	p := entryPath(dst, name)
	if err := c.syncXattrs(rel,
		func() ([]xattr, error) { return listXattrs(dst, name) },
		func(n string, v []byte) error { return unix.Lsetxattr(p, n, v, 0) },
		func(n string) error { return unix.Lremovexattr(p, n) }, xs); err != nil {
		return err
	}
	if k != kLink && (chowned || cur.Mode&0o7777 != st.Mode&0o7777) {
		// The entry is no link — it was looked at without following, and
		// nothing but this run writes the copy
		if err := unix.Fchmodat(dst, name, st.Mode&0o7777, 0); err != nil {
			return fmt.Errorf("%s: mode %o: %w", rel, st.Mode&0o7777, err)
		}
		c.step()
	}
	if cur == nil || cur.Mtim != st.Mtim {
		ts := []unix.Timespec{st.Atim, st.Mtim}
		if err := unix.UtimesNanoAt(dst, name, ts, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return fmt.Errorf("%s: times: %w", rel, err)
		}
		c.step()
	}
	return nil
}

// metaFD is metaAt for a directory of the copy that is open (fd); its
// times are set through its parent, last (every entry made in it moved
// them).
func (c *copier) metaFD(fd, parent int, name string, st *unix.Stat_t, xs []xattr, rel string) error {
	var cur unix.Stat_t
	if err := unix.Fstat(fd, &cur); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	chowned := false
	if cur.Uid != st.Uid || cur.Gid != st.Gid {
		if err := unix.Fchown(fd, int(st.Uid), int(st.Gid)); err != nil {
			return fmt.Errorf("%s: owner %d:%d: %w", rel, st.Uid, st.Gid, err)
		}
		c.step()
		chowned = true
	}
	if err := c.syncXattrs(rel,
		func() ([]xattr, error) { return listXattrs(fd, "") },
		func(n string, v []byte) error { return unix.Fsetxattr(fd, n, v, 0) },
		func(n string) error { return unix.Fremovexattr(fd, n) }, xs); err != nil {
		return err
	}
	if chowned || cur.Mode&0o7777 != st.Mode&0o7777 {
		if err := unix.Fchmod(fd, st.Mode&0o7777); err != nil {
			return fmt.Errorf("%s: mode %o: %w", rel, st.Mode&0o7777, err)
		}
		c.step()
	}
	ts := []unix.Timespec{st.Atim, st.Mtim}
	if err := unix.UtimesNanoAt(parent, name, ts, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("%s: times: %w", rel, err)
	}
	c.step()
	return nil
}

// syncXattrs makes an entry of the copy carry exactly the source's
// attributes (want; the host's own are neither set nor removed).
// The copy's attributes are listed now — after a chown, which takes a file
// capability (security.capability) away.
func (c *copier) syncXattrs(rel string, list func() ([]xattr, error),
	set func(string, []byte) error, del func(string) error, want []xattr) error {
	have, err := list()
	if err != nil {
		return fmt.Errorf("%s (the copy): %w", rel, err)
	}
	cur := map[string][]byte{}
	for _, x := range personal(have) {
		cur[x.name] = x.value
	}
	for _, x := range want {
		if v, ok := cur[x.name]; ok && string(v) == string(x.value) {
			delete(cur, x.name)
			continue
		}
		if err := set(x.name, x.value); err != nil {
			if notTaken(err) {
				return &refused{rel, fmt.Sprintf("the encrypted volume does not take its extended attribute %s (%v)", x.name, err)}
			}
			return fmt.Errorf("%s: xattr %s: %w", rel, x.name, err)
		}
		delete(cur, x.name)
		c.step()
	}
	for n := range cur {
		if err := del(n); err != nil && !errors.Is(err, unix.ENODATA) {
			return fmt.Errorf("%s (the copy): remove xattr %s: %w", rel, n, err)
		}
		c.step()
	}
	return nil
}

// notTaken reports a setxattr the filesystem refused for what it is (the
// attribute's namespace, its size), not for a passing reason.
func notTaken(err error) bool {
	for _, e := range []error{unix.ENOTSUP, unix.EOPNOTSUPP, unix.EPERM, unix.EACCES, unix.E2BIG, unix.ERANGE, unix.EINVAL} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// probe sets each of the spec's attributes — with the value its first
// entry in the source has — on an entry of the same kind made in the
// copy's directory (a throwaway volume's), and refuses at the first one
// the volume does not take.
func (c *copier) probe(dst int) error {
	for i, x := range c.spec.Probe {
		parent, name, closeP, err := c.srcEntry(x.Path)
		if err != nil {
			return err
		}
		var st unix.Stat_t
		var val []byte
		if name == "" {
			err = unix.Fstat(parent, &st)
			if err == nil {
				val, err = getXattr(func(b []byte) (int, error) { return unix.Fgetxattr(parent, x.Name, b) })
			}
		} else {
			st, err = lstatAt(parent, name)
			if err == nil {
				p := entryPath(parent, name)
				val, err = getXattr(func(b []byte) (int, error) { return unix.Lgetxattr(p, x.Name, b) })
			}
		}
		closeP()
		if err != nil {
			return fmt.Errorf("%s: xattr %s: %w", x.Path, x.Name, err)
		}
		n := "p" + strconv.Itoa(i)
		switch kindOf(st.Mode) {
		case kDir:
			err = unix.Mkdirat(dst, n, 0o700)
		case kLink:
			err = unix.Symlinkat("probe", dst, n)
		case kFifo:
			err = unix.Mknodat(dst, n, unix.S_IFIFO|0o600, 0)
		case kSock:
			err = unix.Mknodat(dst, n, unix.S_IFSOCK|0o600, 0)
		default:
			var fd int
			if fd, err = unix.Openat(dst, n, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600); err == nil {
				unix.Close(fd)
			}
		}
		if err != nil {
			return fmt.Errorf("the probe's entry: %w", err)
		}
		if err := unix.Lsetxattr(entryPath(dst, n), x.Name, val, 0); err != nil {
			if notTaken(err) {
				return &refused{x.Path, fmt.Sprintf("the encrypted volume does not take its extended attribute %s (%v)", x.Name, err)}
			}
			return fmt.Errorf("%s: xattr %s on the probe: %w", x.Path, x.Name, err)
		}
		// and gives it back as it was given: a volume can take a set it
		// cannot answer (measured: security.capability through gocryptfs is
		// set, listed, and its read refused)
		p := entryPath(dst, n)
		got, err := getXattr(func(b []byte) (int, error) { return unix.Lgetxattr(p, x.Name, b) })
		if err != nil || string(got) != string(val) {
			why := fmt.Sprintf("the value read back differs (%d bytes, %d were set)", len(got), len(val))
			if err != nil {
				why = err.Error()
			}
			return &refused{x.Path, fmt.Sprintf("the encrypted volume does not keep its extended attribute %s: it is set, and not read back (%s)", x.Name, why)}
		}
		c.res.Probed++
	}
	for i, at := range c.spec.Times {
		// an entry of the kind that has the time, given it, and read back
		parent, name, closeP, err := c.srcEntry(at.Path)
		if err != nil {
			return err
		}
		var st unix.Stat_t
		if name == "" {
			err = unix.Fstat(parent, &st)
		} else {
			st, err = lstatAt(parent, name)
		}
		closeP()
		if err != nil {
			return fmt.Errorf("%s: %w", at.Path, err)
		}
		n := "t" + strconv.Itoa(i)
		switch kindOf(st.Mode) {
		case kDir:
			err = unix.Mkdirat(dst, n, 0o700)
		case kLink:
			err = unix.Symlinkat("probe", dst, n)
		default:
			var fd int
			if fd, err = unix.Openat(dst, n, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600); err == nil {
				unix.Close(fd)
			}
		}
		if err != nil {
			return fmt.Errorf("the probe's entry: %w", err)
		}
		want := unix.Timespec{Sec: at.Sec, Nsec: at.Nsec}
		if err := unix.UtimesNanoAt(dst, n, []unix.Timespec{want, want}, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return &refused{at.Path, fmt.Sprintf("the encrypted volume does not take its modification time %s (%v)", timeWords(want), err)}
		}
		got, err := lstatAt(dst, n)
		if err != nil {
			return fmt.Errorf("the probe's entry: %w", err)
		}
		if got.Mtim != want {
			return &refused{at.Path, fmt.Sprintf("the encrypted volume does not keep its modification time %s: it comes back as %s (a volume keeps the range of a 64-bit count of nanoseconds, 1677-09-21 to 2262-04-11, where its disk does) — in a session, set it to a time inside that (touch)", timeWords(want), timeWords(got.Mtim))}
		}
		c.res.Probed++
	}
	return nil
}

// timeWords is a time as a sentence says it: UTC, to the nanosecond.
func timeWords(t unix.Timespec) string {
	return time.Unix(t.Sec, t.Nsec).UTC().Format("2006-01-02T15:04:05.999999999Z") + fmt.Sprintf(" (%d.%09d s)", t.Sec, t.Nsec)
}

// srcEntry opens the parent directory of rel in the source (beneath its
// root, no link on the way) and answers it with rel's last name ("" for
// the root itself).
func (c *copier) srcEntry(rel string) (parent int, name string, done func(), err error) {
	if rel == "." || rel == "" {
		return c.srcRoot, "", func() {}, nil
	}
	dir, base := path.Split(rel)
	if !validName(base) {
		return -1, "", nil, fmt.Errorf("%q is not a path in the tree", rel)
	}
	if dir == "" {
		return c.srcRoot, base, func() {}, nil
	}
	fd, err := unix.Openat2(c.srcRoot, path.Clean(dir), &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		return -1, "", nil, fmt.Errorf("%s: %w", rel, err)
	}
	return fd, base, func() { unix.Close(fd) }, nil
}

// getXattr reads one attribute's value through get.
func getXattr(get func([]byte) (int, error)) ([]byte, error) {
	for try := 0; try < 8; try++ {
		n, err := get(nil)
		if err != nil {
			return nil, err
		}
		b := make([]byte, n)
		n, err = get(b)
		if errors.Is(err, unix.ERANGE) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return b[:n], nil
	}
	return nil, unix.ERANGE
}
