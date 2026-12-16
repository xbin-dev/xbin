package tiledelete

// wipe.go — the acts a wipe is made of (D352), each on one record's own
// holding roots and nothing else:
//
//   - CheckWipeTargets refuses a record whose holding roots, volumes or
//     backup keys name anything but its own, before anything is done;
//   - DestroyVolumeKeys and RemoveSealed (keys_linux.go) destroy what is
//     xbind's own in the area — each encrypted volume's gocryptfs.conf, the
//     vault files and kv copies the record holds — through descriptors
//     opened from the workspace root with no link on the way, overwriting a
//     file with one link first where that means something (shred.go);
//   - Overwrite and Unlink run on a holding root's tree — written by
//     sandboxes — in internal/confine: a throwaway sandbox with only that
//     holding root bound (writable, reached from the workspace root with no
//     link on the way), no network, the file capabilities a tree of other
//     sub-uids needs; fixed tools whose argv no tree content steers, working
//     in the directory that was opened, never at a path resolved again.
//
// A hard link a tree holds to a file elsewhere is never overwritten (one
// link only: find -links 1, and the overwrite checks the count again on
// the file it opened); unlinking it leaves the other name and its content.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

// backupKeyIDRE is a backup key's id (the broker's backupkeys.go).
var backupKeyIDRE = regexp.MustCompile(`^bk-[0-9a-f]{32}$`)

// VolumesBase is where a record's held encrypted volumes lie in a holding
// root's tree.
const VolumesBase = TreeDir + "/data/resources-enc/"

// CheckWipeTargets refuses r unless everything a wipe of it acts on is its
// own: its first holding root is data/deleted/<id>, a second one only
// .xbin/deleted/<id>, nothing else; every volume lies in a holding root's
// tree under data/resources-enc/; every backup key is a key id.
func (r *Record) CheckWipeTargets() error {
	if err := r.Check(); err != nil {
		return err
	}
	own, xown := HoldRel(Dir, r.ID), HoldRel(XbinDir, r.ID)
	switch {
	case len(r.Holds) == 0 || r.Holds[0] != own:
		return fmt.Errorf("record %s doesn't name its own holding root %s first: nothing of it is wiped", r.ID, own)
	case len(r.Holds) > 2 || len(r.Holds) == 2 && r.Holds[1] != xown:
		return fmt.Errorf("record %s names holding roots %v, not only its own: nothing of it is wiped", r.ID, r.Holds)
	}
	for _, v := range r.Volumes {
		if checkRel(v) != nil || !strings.HasPrefix(v, own+"/"+VolumesBase) || volumeShape(v, own) == nil {
			return fmt.Errorf("record %s names a volume %q outside its own holding root: nothing of it is wiped", r.ID, v)
		}
	}
	for _, k := range r.BackupKeys {
		if !backupKeyIDRE.MatchString(k) {
			return fmt.Errorf("record %s names a backup key %q that is no key id: nothing of it is wiped", r.ID, k)
		}
	}
	return nil
}

// volumeShape is the levels from a held volume root down to its volumes'
// directories ("*" any plain name, else that name), by what the root is:
// main's (data/resources-enc/<ScopeKey>: <name>), a deployment level's
// (.deployments/<escS>: <dep>/fs/<name>), a partitions level's
// (.partitions/<escS>: <dep>/<pkey>/fs/<name>). nil: none of them.
func volumeShape(v, hold string) []string {
	rest := strings.TrimPrefix(v, hold+"/"+VolumesBase)
	segs := strings.Split(rest, "/")
	switch {
	case len(segs) == 1 && !strings.HasPrefix(segs[0], "."):
		return []string{"*"}
	case len(segs) == 2 && segs[0] == ".deployments":
		return []string{"*", "fs", "*"}
	case len(segs) == 2 && segs[0] == ".partitions":
		return []string{"*", "*", "fs", "*"}
	}
	return nil
}

// volumeKeyNames are the names of a gocryptfs volume's config — its master
// key, wrapped — and the copies gocryptfs makes of it while it rewrites it.
// A volume's own entries are encrypted names, never one of these.
var volumeKeyNames = []string{"gocryptfs.conf", "gocryptfs.conf.bak", "gocryptfs.conf.tmp"}

// ---- the confined tree acts ----

// treeTimeout bounds one confined run over a holding root; a removal cut
// short by it is run again (Unlink), each run going on where the last one
// stopped.
var treeTimeout = 30 * time.Minute

// maxUnlinkRuns bounds Unlink's runs: a day of them.
const maxUnlinkRuns = 48

// testBeforeConfined, when set, runs before each confined run, after the
// checks (a test's place to plant or swap something).
var testBeforeConfined func(abs string)

// SetTestBeforeConfined installs f (tests); the answer restores.
func SetTestBeforeConfined(f func(abs string)) (restore func()) {
	was := testBeforeConfined
	testBeforeConfined = f
	return func() { testBeforeConfined = was }
}

// overwriteScript overwrites each file it is given, in the directory find
// changed into: one link only (checked again here), never through a link
// (dd's oflag=nofollow), written with zeros over its whole size and synced,
// made writable first when it isn't (a direct run is xbind, no capability).
// It prints one "o" for each file it overwrote.
const overwriteScript = `for f do
  [ "$(stat -c %h -- "$f")" = 1 ] || { printf s; continue; }
  n=$(stat -c %s -- "$f") || exit 1
  [ -w "$f" ] || chmod u+w -- "$f" || exit 1
  if [ "$n" -gt 0 ]; then
    dd if=/dev/zero of="$f" bs=65536 count="$n" iflag=count_bytes oflag=nofollow conv=notrunc,fsync status=none || exit 1
  fi
  printf o
done`

// Overwrite overwrites, once with zeros, every regular file with one link
// in the holding root hold's tree (one filesystem: -xdev), except the
// encrypted volumes' ciphertext — their keys are gone, an overwrite adds
// nothing — and the record. Files with other links are counted, never
// written. Run only where Viability says it means something.
func Overwrite(ctx context.Context, root, hold string) (overwritten, skipped int, err error) {
	abs, err := holdAbs(root, hold)
	if err != nil {
		return 0, 0, err
	}
	argv := []string{"find", ".", "-xdev",
		"(", "-path", "./" + strings.TrimSuffix(VolumesBase, "/"), "-o", "-path", "./" + RecordFile, ")", "-prune",
		"-o", "-type", "f", "-links", "+1", "-printf", "s",
		"-o", "-type", "f", "-execdir", "sh", "-c", overwriteScript, "sh", "{}", "+"}
	res, err := runIn(ctx, root, abs, argv, false)
	for _, c := range string(res) {
		switch c {
		case 'o':
			overwritten++
		case 's':
			skipped++
		}
	}
	return overwritten, skipped, err
}

// Unlink removes everything in the holding root hold but its record (a
// confined find -delete, one filesystem, never following a link), its
// directories made writable first. A run cut short by its timeout is run
// again; each goes on where the last stopped.
func Unlink(ctx context.Context, root, hold string) error {
	abs, err := holdAbs(root, hold)
	if err != nil {
		return err
	}
	chmod := []string{"find", ".", "-xdev", "-type", "d", "!", "-perm", "-700", "-execdir", "chmod", "u+rwx", "--", "{}", "+"}
	del := []string{"find", ".", "-xdev", "-mindepth", "1", "!", "-path", "./" + RecordFile, "-delete"}
	for run := 0; ; run++ {
		if _, err = runIn(ctx, root, abs, chmod, true); err == nil {
			_, err = runIn(ctx, root, abs, del, true)
		}
		if err == nil || !errors.Is(err, errTimedOut) || run+1 >= maxUnlinkRuns || ctx.Err() != nil {
			return err
		}
	}
}

var errTimedOut = errors.New("timed out")

// holdAbs is hold (one of a record's holding roots, checked by the
// caller's CheckWipeTargets) as the absolute path a confined run names.
func holdAbs(root, hold string) (string, error) {
	if err := checkRel(hold); err != nil {
		return "", err
	}
	if !strings.HasPrefix(hold, Dir+"/") && !strings.HasPrefix(hold, XbinDir+"/") || strings.Count(hold, "/") != 2 {
		return "", fmt.Errorf("%s is no holding root", hold)
	}
	return filepath.Join(root, filepath.FromSlash(hold)), nil
}

// runIn runs argv in the holding root abs, confined: abs is the working
// directory, bound read-write and reached from root with no link on the
// way (Cmd.Root), and the only thing of the workspace the run sees. trunc:
// only the exit status matters.
func runIn(ctx context.Context, root, abs string, argv []string, trunc bool) ([]byte, error) {
	if testBeforeConfined != nil {
		testBeforeConfined(abs)
	}
	res, err := confine.Run(ctx, confine.Cmd{Argv: argv, Dir: abs, Root: root, Env: []string{"LC_ALL=C"},
		FSCaps: true, Timeout: treeTimeout, MaxOutput: 64 << 20, Truncate: trunc})
	if err != nil {
		if strings.Contains(err.Error(), "timed out after") {
			return res.Stdout, fmt.Errorf("%s in %s: %w (%v)", argv[0], abs, errTimedOut, err)
		}
		return res.Stdout, fmt.Errorf("%s in %s: %w", argv[0], abs, err)
	}
	return res.Stdout, nil
}
