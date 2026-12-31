package homestore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// fuseFDFlag is the mode of xbin's gocryptfs that a home needs
// (hack/gocryptfs-patches/0002-xbin-fuse-fd.patch): serve the FUSE fd the
// hold's init mounted, never mount by itself.
const fuseFDFlag = "xbin-fuse-fd"

// ErrNoGocryptfs: there is no gocryptfs binary at all.
var ErrNoGocryptfs = errors.New("there is no gocryptfs binary (make helpers, or point XBIN_GOCRYPTFS at xbin's build)")

// CheckGocryptfs reports why the gocryptfs binary at bin cannot serve a
// home, or nil. It is asked once at boot and before any volume is made or
// mounted: a binary without the mode is REFUSED, with the reason, and the
// refusal is the whole answer — there is no other way to mount a home from
// here (not fusermount on the host, not the plaintext).
//
// Why a stock gocryptfs must never be tried: root in the hold's user
// namespace, given the inherited fd as "/dev/fd/N", it mounts a second
// filesystem of its own over that path and serves it, and the mount the
// hold made never answers (plans/homes/encrypted-homes.md §3.4). The
// patched binary takes -xbin-fuse-fd, which a stock one rejects as an
// unknown flag: xbind passes it on every run, so even a binary swapped
// after this check cannot mount by itself.
func CheckGocryptfs(bin string) error {
	_, err := gocryptfsFlags(bin)
	return err
}

// undoFlag is listed by a gocryptfs that keeps an undo log for SQLite's files
// (hack/gocryptfs-patches/0010), which the flag switches off; on SIGUSR2 it
// takes that log away and ends.
const undoFlag = "xbin-no-undo"

// gocryptfsFlags is the binary's list of its flags, or why it can't serve a
// home (CheckGocryptfs).
func gocryptfsFlags(bin string) (string, error) {
	if bin == "" {
		return "", ErrNoGocryptfs
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// -hh prints every flag and exits; it reads no file. Run as tile
	// data's gocryptfs is (internal/resenc): directly — it is xbind's own
	// helper and is given nothing a sandbox wrote — but with an environment
	// of its own, not xbind's: xbind's may hold the vault's passphrase
	// (auto-unseal), and a program asked for its flags has no use for it.
	cmd := exec.CommandContext(ctx, bin, "-hh") // exec-ok: xbind's own helper asked for its flags — no workspace data, an empty environment
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", fmt.Errorf("gocryptfs (%s) did not answer -hh within 10s", bin)
	}
	if !strings.Contains(string(out), fuseFDFlag) {
		if err != nil && len(out) == 0 {
			return "", fmt.Errorf("gocryptfs (%s) could not be run: %v", bin, err)
		}
		return "", fmt.Errorf("this gocryptfs (%s) cannot serve an encrypted home: it lacks -%s, without which it would mount a filesystem of its own instead of serving the one xbind holds — use xbin's build (make helpers, or hack/build-gocryptfs.sh), or point XBIN_GOCRYPTFS at it", bin, fuseFDFlag)
	}
	return string(out), nil
}

// volume is the volume at cipher for a hold, with its key.
func (s *Store) volume(cipher string, key *os.File) *sandbox.HoldVolume {
	undo := s.undoes.Load()
	return &sandbox.HoldVolume{Cipher: cipher, Bin: s.o.Gocryptfs, Key: key,
		Finishes: undo, NoUndo: undo && os.Getenv("XBIN_VOLUME_UNDO") == "off"} // (docs/isolation.md, Your home and what the host sees)
}
