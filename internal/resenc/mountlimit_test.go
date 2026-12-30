package resenc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withFuseConf stands text in for /etc/fuse.conf ("-": no file), read by a
// user that isn't root.
func withFuseConf(t *testing.T, text string) {
	t.Helper()
	oldConf, oldUID := fuseConf, euid
	t.Cleanup(func() { fuseConf, euid = oldConf, oldUID })
	euid = func() int { return 1000 }
	fuseConf = filepath.Join(t.TempDir(), "fuse.conf")
	if text != "-" {
		if err := os.WriteFile(fuseConf, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The limit is what fusermount3 takes from the file (its read_conf,
// strip_line and parse_line), also where that isn't what a person reads.
func TestMountMax(t *testing.T) {
	for _, c := range []struct {
		name, conf string
		want       int
	}{
		{"no file", "-", 1000},
		{"an empty file", "", 1000},
		{"only comments, as shipped", "# mount_max = n\n#user_allow_other\n#mount_max = 1000\n", 1000},
		{"set", "user_allow_other\nmount_max = 20000\n", 20000},
		{"no blanks, a comment after", "  mount_max=300 # few\n", 300},
		{"the last one counts", "mount_max = 20000\nmount_max = 500\n", 500},
		{"no limit", "mount_max = -1\n", 0},
		{"none at all", "mount_max = 0\n", 0},
		{"C's numbers", "mount_max = 0x100\n", 256},
		{"C's octal", "mount_max = 0200\n", 128},
		{"not a number", "mount_max = lots\n", 1000},
		{"another word", "mount_maximum = 3\n", 1000},
		{"a last line that doesn't end isn't read", "mount_max = 7", 1000},
		{"less than no limit isn't read", "mount_max = 30\nmount_max = -5\n", 30},
		{"a line past its buffer isn't read", "mount_max = 7" + strings.Repeat(" ", 300) + "\nmount_max = 8\n", 8},
	} {
		withFuseConf(t, c.conf)
		if got := MountMax(); got != c.want {
			t.Errorf("%s: MountMax() = %d, want %d", c.name, got, c.want)
		}
	}
	withFuseConf(t, "mount_max = 5\n")
	euid = func() int { return 0 }
	if got := MountMax(); got != 0 {
		t.Errorf("as root: MountMax() = %d, want 0 (fusermount3 asks no root for it)", got)
	}
}

// A server that is at a limit as high as the installer's, or higher, is told
// a higher one still, never one that is lower than what it has.
func TestMountLimitAdvisesAHigherOne(t *testing.T) {
	for conf, want := range map[string]string{"mount_max = 19999\n": "`mount_max = 20000`", "mount_max = 20000\n": "`mount_max = 40000`", "mount_max = 50000\n": "`mount_max = 100000`"} {
		withFuseConf(t, conf)
		err := mountLimitErr(errors.New("fusermount3: too many FUSE filesystems mounted; mount_max=N can be set in /etc/fuse.conf"))
		if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), fmt.Sprintf("(%d, ", MountMax())) {
			t.Errorf("at %q: want %s and the limit in %v", conf, want, err)
		}
	}
}

// Any other failure keeps its own words.
func TestMountLimitOnlyForTheLimit(t *testing.T) {
	withFuseConf(t, "-")
	for _, out := range []string{
		"exit status 19: /usr/bin/fusermount3: mount failed: Permission denied",
		"exit status 12: password incorrect",
		"",
	} {
		if err := mountLimitErr(errors.New(out)); errors.Is(err, ErrMountLimit) {
			t.Errorf("%q is taken for the limit: %v", out, err)
		}
	}
}

// Every other FUSE mount of the machine counts against the same limit:
// fusermount3 counts the types "fuse" and "fuse.<name>", and nothing else.
func TestOtherFuseMounts(t *testing.T) {
	m := New(t.TempDir(), "", nil)
	own := m.MountDir("apps~x", "files")
	table := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(table, []byte(`22 1 0:20 / / rw,relatime shared:1 - ext4 /dev/vda1 rw
30 22 0:44 / /sys/fs/fuse/connections rw - fusectl fusectl rw
31 22 0:45 / /home/a/remote\040files rw,nosuid,nodev shared:9 master:2 - fuse.sshfs a@b: rw,user_id=1000
32 22 0:46 / /mnt/plain rw - fuse /dev/fuse rw,user_id=0
33 22 8:17 / /mnt/disk rw - fuseblk /dev/sdb1 rw
34 22 0:47 / `+strings.ReplaceAll(own, " ", `\040`)+` rw,nosuid,nodev - fuse.gocryptfs /x rw,user_id=1000
35 22 0:48 / /other/.xbin/resenc/apps~y/db rw,nosuid,nodev - fuse.gocryptfs /y rw,user_id=1000
36 22 0:49 / `+filepath.Join(filepath.Dir(filepath.Dir(m.CipherDir("", ""))), "data", "deleted", "1", "views", "0")+` rw,nosuid,nodev - fuse.gocryptfs /z rw,user_id=1000
`), 0o644); err != nil {
		t.Fatal(err)
	}
	old := mountInfo
	t.Cleanup(func() { mountInfo = old })
	mountInfo = table
	if got := m.OtherFuseMounts(); got != 3 { // sshfs, the plain one, another workspace's volume; not a deleted tile's view, which Count has
		t.Errorf("OtherFuseMounts() = %d, want 3", got)
	}
	mountInfo = filepath.Join(t.TempDir(), "none")
	if got := m.OtherFuseMounts(); got != 0 {
		t.Errorf("without a table: %d, want 0", got)
	}
}
