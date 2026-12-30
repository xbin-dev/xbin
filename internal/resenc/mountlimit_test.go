package resenc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withFuseConf stands text in for /etc/fuse.conf ("-": no file), read by a
// user that isn't root.
func withFuseConf(t *testing.T, text string) {
	t.Helper()
	oldConf, oldUID := FuseConf, euid
	t.Cleanup(func() { FuseConf, euid = oldConf, oldUID })
	euid = func() int { return 1000 }
	FuseConf = filepath.Join(t.TempDir(), "fuse.conf")
	if text != "-" {
		if err := os.WriteFile(FuseConf, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The limit is what fusermount3 takes from the file.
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
		{"not a number", "mount_max = lots\n", 1000},
		{"another word", "mount_maximum = 3\n", 1000},
		{"a last line that doesn't end isn't read", "mount_max = 7", 1000},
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

// openSUSE's fusermount3 reads /etc/fuse3.conf, which its package brings, also
// where fuse 2 has left an /etc/fuse.conf.
func TestFuseConf(t *testing.T) {
	etc := t.TempDir()
	for _, name := range []string{"fuse.conf", "fuse3.conf"} {
		if err := os.WriteFile(filepath.Join(etc, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, want := fuseConfIn(etc), filepath.Join(etc, name); got != want {
			t.Errorf("fuseConfIn = %s, want %s", got, want)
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

// What root is told to do about the limit: never the installer (as root that
// is a system-wide install), always a number above what it has.
func TestRaiseMountMax(t *testing.T) {
	withFuseConf(t, "-")
	for is, want := range map[int]string{40: "mount_max = 20000", 19999: "mount_max = 39998", 20000: "mount_max = 40000", 50000: "mount_max = 100000"} {
		if got := RaiseMountMax(is); !strings.Contains(got, want) || strings.Contains(got, "installer") {
			t.Errorf("at %d: %q, want %q and no installer", is, got, want)
		}
	}
}

// Every other FUSE mount of the machine counts against the same limit:
// fusermount3 counts the types "fuse" and "fuse.<name>", and nothing else.
// This workspace's own volumes and a deleted tile's views (which Count has)
// don't.
func TestOtherFuseMounts(t *testing.T) {
	m := New(t.TempDir(), "", nil)
	own := m.MountDir("apps~x", "files")
	deleted := filepath.Join(filepath.Dir(filepath.Dir(m.CipherDir("", ""))), "data", "deleted", "1", "views", "0")
	table := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(table, []byte(`22 1 0:20 / / rw,relatime shared:1 - ext4 /dev/vda1 rw
30 22 0:44 / /sys/fs/fuse/connections rw - fusectl fusectl rw
31 22 0:45 / /home/a/remote\040files rw,nosuid,nodev shared:9 master:2 - fuse.sshfs a@b: rw,user_id=1000
32 22 0:46 / /mnt/plain rw - fuse /dev/fuse rw,user_id=0
33 22 8:17 / /mnt/disk rw - fuseblk /dev/sdb1 rw
34 22 0:47 / `+strings.ReplaceAll(own, " ", `\040`)+` rw,nosuid,nodev - fuse.gocryptfs /x rw,user_id=1000
35 22 0:48 / /other/.xbin/resenc/apps~y/db rw,nosuid,nodev - fuse.gocryptfs /y rw,user_id=1000
36 22 0:49 / `+deleted+` rw,nosuid,nodev - fuse.gocryptfs /z rw,user_id=1000
`), 0o644); err != nil {
		t.Fatal(err)
	}
	old := mountInfo
	t.Cleanup(func() { mountInfo = old })
	mountInfo = table
	if got := m.OtherFuseMounts(); got != 3 { // sshfs, the plain one, another workspace's volume
		t.Errorf("OtherFuseMounts() = %d, want 3", got)
	}
	mountInfo = filepath.Join(t.TempDir(), "none")
	if got := m.OtherFuseMounts(); got != 0 {
		t.Errorf("without a table: %d, want 0", got)
	}
}
