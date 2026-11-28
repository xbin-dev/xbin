// Package hometree is what a home's migration into its encrypted volume
// runs INSIDE its confined runs (D256, plans/homes/encrypted-homes.md
// §3.14): three tools of the daemon's own bx, each over a tree that a
// sandbox wrote, each in a throwaway sandbox with the file capabilities and
// only the trees it needs bound in (internal/confine; D78 — xbind's own
// process never walks a person's home).
//
//   - Sum (bx __treesum <dir>): one SHA-256 over every entry beneath dir,
//     dir itself included — the digest two trees are compared by. xbind
//     compares two hex strings and nothing else.
//   - Check (bx __homecheck <dir>): the preflight — what is there (counts,
//     bytes, an estimate of the ciphertext), and what the volume cannot be
//     given: a mount beneath, an overlay's artefacts, a device node, an
//     owner the sandboxes do not map. Each with its path.
//   - Copy (bx __homecopy): the restartable copier, tree A → a named
//     directory inside the volume — or, in its probe mode, a check that
//     the volume takes each extended attribute the source carries.
//
// # The digest (format "xbin-treesum/1")
//
// Entries in a fixed order — the root first, then each directory's
// entries sorted by the bytes of their names, depth first — each as one
// length-prefixed record, all of it streamed into one SHA-256 (no tree is
// held in memory: a directory's names at a time). A record holds:
//
//   - the path, relative to the root ("." for the root itself);
//   - the type (directory, regular file, symlink, FIFO, socket, character
//     or block device);
//   - the mode's permission bits with set-uid, set-gid and sticky;
//   - the owner and group, as numbers, as the run's user namespace sees
//     them (the sandboxes' mapping: a session sees the same);
//   - the mtime, seconds and nanoseconds;
//   - a regular file: its size, and either the SHA-256 of its content
//     (read as its logical bytes: a hole is zeros) or — for the second and
//     later names of one inode within the tree — the path of its first
//     name: hard-link groups are part of the digest;
//   - a symlink: its target; a device: its major and minor numbers;
//   - its extended attributes, by name, with their values — but for those
//     that are the host's and not the person's (HostOwned).
//
// NOT in the digest, and why:
//
//   - atime and ctime: atime changes when a file is read (on a read-write
//     mount), ctime with any change of metadata — a copy can set neither to
//     the source's (ctime is the kernel's own). They say nothing of the
//     content a person has;
//   - inode and device numbers: another filesystem, other numbers. What
//     they say within the tree — which names share an inode — is in the
//     digest as the hard-link groups;
//   - the link count: a link to a file OUTSIDE the tree raises it and
//     cannot be copied; the groups within the tree are what is kept;
//   - a directory's size and every entry's allocated blocks: the
//     filesystem's bookkeeping (a sparse file's holes are in the digest as
//     zeros, not as an allocation);
//   - a symlink's mode (always 0777 on Linux; in the digest all the same,
//     constant);
//   - extended attributes that are the host's (HostOwned): an LSM's label
//     (security.selinux, security.apparmor, security.SMACK64*, IMA/EVM),
//     a btrfs property (btrfs.*) — set by the host's policy on whatever
//     disk a file is on, never by a session, and not copied;
//   - extended attributes a sandbox cannot read (trusted.*: they need
//     CAP_SYS_ADMIN of the host) — not listed to the run, so neither copied
//     nor compared. No session can write one.
package hometree

import "strings"

// Format names the digest's encoding; it is the first thing hashed.
const Format = "xbin-treesum/1"

// HostOwned reports an extended attribute that is the host's and not the
// person's: never copied, not in the digest (the package's comment).
func HostOwned(name string) bool {
	switch name {
	case "security.selinux", "security.apparmor", "security.ima", "security.evm":
		return true
	}
	return strings.HasPrefix(name, "security.SMACK64") || strings.HasPrefix(name, "btrfs.")
}

// OverlayArtefact reports an extended attribute a kernel overlay reads as
// its own (opaque directories, redirects, origins, metacopy): in a home it
// is a leftover of an overlay, and in the volume — the upper of a person's
// overlay — the kernel would act on it. A home that carries one is not
// migrated.
func OverlayArtefact(name string) bool {
	return strings.HasPrefix(name, "user.overlay.") || strings.HasPrefix(name, "trusted.overlay.")
}

// Sum is what bx __treesum prints: the digest and what it covered.
type Sum struct {
	Format string `json:"format"`
	Digest string `json:"digest"` // hex SHA-256
	Counts
	// Manifest is a second digest, of what every entry's lstat said when
	// the walk met it — path, type, inode, ctime, mtime, size, mode, owner
	// — and nothing read from it. A change of any kind moves a ctime, so a
	// stat-only walk later (`bx __treesum --stat`, which prints only this)
	// that finds another manifest says the tree changed after this digest
	// was taken (D256 review F1).
	Manifest string `json:"manifest"`
	// RootDev and RootIno are the root directory's device and inode as the
	// run saw them: the caller checks that the run walked the directory it
	// meant (a bind follows a link that is swapped in its place).
	RootDev uint64 `json:"rootDev"`
	RootIno uint64 `json:"rootIno"`
}

// Counts is how many entries of each kind a walk met.
type Counts struct {
	Entries  int64 `json:"entries"`
	Dirs     int64 `json:"dirs"`
	Files    int64 `json:"files"`
	Symlinks int64 `json:"symlinks"`
	Special  int64 `json:"special"` // FIFOs, sockets (devices are refused)
	// HardLinks: names that are a second or later name of an inode
	HardLinks int64 `json:"hardLinks"`
	// Bytes: the logical size of the regular files, each inode once
	Bytes int64 `json:"bytes"`
}

// Check is what bx __homecheck prints: the preflight of a home.
type Check struct {
	Counts
	// Allocated: the bytes the regular files take on disk (st_blocks), each
	// inode once
	Allocated int64 `json:"allocated"`
	// Cipher: an estimate of what the tree takes in a gocryptfs volume — a
	// 4 KiB block per directory (its IV file) and per file header, each
	// 4096-byte block of content 32 bytes more (its MAC and nonce). Holes
	// stay holes.
	Cipher int64 `json:"cipher"`
	// Refused: why the tree cannot be migrated, each with its path (the
	// first ones; RefusedCount is how many there were in all).
	Refused      []Refusal `json:"refused,omitempty"`
	RefusedCount int64     `json:"refusedCount,omitempty"`
	// Xattrs: each extended attribute the copy would carry, once, with the
	// entry that has its LARGEST value — what the volume is asked to take
	// (the probe) before anything is copied
	Xattrs []XattrAt `json:"xattrs,omitempty"`
	// MtimeMin and MtimeMax are the tree's earliest and latest mtimes and
	// an entry that has each: the probe asks the volume to keep both (it
	// keeps the int64-nanosecond range, measured, and not one second past
	// it — D256 review F2)
	MtimeMin *TimeAt `json:"mtimeMin,omitempty"`
	MtimeMax *TimeAt `json:"mtimeMax,omitempty"`
	// HostLabels: how many entries carry an attribute that is the host's
	// (HostOwned): not copied
	HostLabels int64  `json:"hostLabels,omitempty"`
	RootDev    uint64 `json:"rootDev"`
	RootIno    uint64 `json:"rootIno"`
}

// Refusal is one thing the volume cannot be given.
type Refusal struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// XattrAt is an extended attribute's name and an entry that has it (the
// one with its largest value).
type XattrAt struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int    `json:"size,omitempty"`
}

// TimeAt is a modification time and an entry that has it.
type TimeAt struct {
	Sec  int64  `json:"sec"`
	Nsec int64  `json:"nsec"`
	Path string `json:"path"`
}

// Difference is the first place two trees differ (bx __treediff): the
// entry's path and what about it — "missing" (in b), "extra" (only in
// b), "type", "mode", "owner", "group", "mtime", "size", "content",
// "target", "device", "xattr <name>", "hard links" — with each side's
// value as words. The zero Difference: the trees are the same.
type Difference struct {
	Path  string `json:"path,omitempty"`
	Field string `json:"field,omitempty"`
	A     string `json:"a,omitempty"`
	B     string `json:"b,omitempty"`
}

// CopySpec is what bx __homecopy is asked to do (its stdin, JSON).
type CopySpec struct {
	// Src is the tree to copy (bound read-only).
	Src string `json:"src"`
	// Dst is the directory the copy is made IN (the volume's root): Name
	// is made there, or completed — and nothing outside Dst/Name is
	// written, but for the probe's own directory.
	Dst  string `json:"dst"`
	Name string `json:"name"`
	// Within: directories under Dst — each one path component, made (mode
	// 0700) where missing and never followed through a link — that Name is
	// in: a tile home's copy is Dst/tiles/<id>/home (the home's: none).
	// With Traces nothing is made: a missing one has no traces.
	Within []string `json:"within,omitempty"`
	// Full: no file is skipped because its size and mtime already match
	// (after a verify that did not match: a file changed in place with its
	// mtime set back is copied again).
	Full bool `json:"full,omitempty"`
	// Probe: instead of copying, set each of these attributes — the value
	// the named entry of the source has — on an entry of the same kind in
	// Dst/Name, read it back, and say which the volume does not keep; and
	// the same with each of Times, as a modification time. Dst is a
	// throwaway volume.
	Probe []XattrAt `json:"probe,omitempty"`
	Times []TimeAt  `json:"times,omitempty"`
	// Traces: only look whether Dst/Name carries what a session's overlay
	// leaves (refused if it does); nothing is written.
	Traces bool `json:"traces,omitempty"`
}

// CopyResult is what bx __homecopy prints.
type CopyResult struct {
	Counts
	Copied  int64  `json:"copied"`  // regular files whose content was written
	Skipped int64  `json:"skipped"` // …whose size and mtime already matched
	Removed int64  `json:"removed"` // entries of the copy that the source no longer has
	Steps   int64  `json:"steps"`   // the operations that changed the copy
	Written int64  `json:"written"` // bytes of content written
	RootDev uint64 `json:"rootDev"` // the source's
	RootIno uint64 `json:"rootIno"`
	Probed  int    `json:"probed,omitempty"`
}

// Failure is what a tool prints when it does not succeed (exit 3: refused —
// the tree has something the volume cannot be given; exit 2: an error).
type Failure struct {
	Refused string `json:"refused,omitempty"`
	Error   string `json:"error,omitempty"`
	Path    string `json:"path,omitempty"`
}

// Exit codes of the tools.
const (
	ExitOK      = 0
	ExitError   = 2
	ExitRefused = 3
)

// StopAfterEnv makes bx __homecopy kill itself (SIGKILL) once it has made
// that many changes to the copy — a test's crash at an exact point. xbind
// sets it only when a test asks (homestore's copy hook); nothing else
// does.
const StopAfterEnv = "XBIN_HOMECOPY_TEST_STOP_AFTER"
