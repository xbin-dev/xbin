package broker

// What a power cut leaves, on the real gocryptfs: a block of a file that
// doesn't decrypt, a folder that can't be listed. The archives go on past it,
// say so, and have everything else byte for byte.

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// realVolumes gives b's volumes the real gocryptfs, or skips.
func realVolumes(t *testing.T, b *Broker, derive func(label string) ([]byte, error)) {
	t.Helper()
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if fi, err := os.Stat(bin); bin == "" || err != nil || fi.Mode()&0o111 == 0 {
		t.Skip("XBIN_GOCRYPTFS names no gocryptfs binary: skipping the FUSE test")
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		t.Skip("/dev/fuse absent: skipping the FUSE test")
	}
	b.resenc = resenc.New(b.Reg.Root, bin, derive)
	t.Cleanup(func() { _ = b.resenc.UnmountAll() })
	k := resKeys{DirKey: "try", Name: "try", FSLabel: "try/try"}
	h, err := b.resenc.Use(resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name}, "the test", 0, nil)
	if err != nil {
		t.Skipf("gocryptfs doesn't mount here: %v", err)
	}
	h.Drop()
	if err := os.RemoveAll(b.resenc.CipherDir(k.DirKey, k.Name)); err != nil {
		t.Fatal(err)
	}
}

// blocks is n blocks of bytes that no two files have in common.
func blocks(n int) []byte {
	b := make([]byte, n*backup.BlockSize)
	r := rand.NewChaCha8([32]byte{byte(n)})
	_, _ = r.Read(b)
	return b
}

// damage makes block of the file of n blocks in cipher, a volume's ciphertext,
// one that doesn't decrypt, and the folder that holds the file of m blocks one
// that can't be listed: a folder of an older release's, whose key is nowhere
// else (hack/gocryptfs-patches/0005 keeps it a second time).
func damage(t *testing.T, cipher string, n, block, m int) {
	t.Helper()
	const head, sealed = 18, backup.BlockSize + 32
	done := 0
	err := filepath.WalkDir(cipher, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		switch fi.Size() {
		case int64(head + n*sealed):
			done++
			f, err := os.OpenFile(p, os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			_, err = f.WriteAt(make([]byte, 512), int64(head+block*sealed+1024)) // a sector of it was written, the rest wasn't
			return errors.Join(err, f.Close())
		case int64(head + m*sealed):
			done++
			dir := filepath.Dir(p)
			_ = unix.Removexattr(dir, "user.xbin.diriv")
			iv := filepath.Join(dir, "gocryptfs.diriv") // (read-only)
			return errors.Join(os.Remove(iv), os.WriteFile(iv, nil, 0o400))
		}
		return nil
	})
	if err != nil || done != 2 {
		t.Fatalf("damaged %d of 2: %v", done, err)
	}
}

// fillAndDamage puts files into volume k and then damages two of them: a block
// of "mail/box", and the folder "shut". It answers what an archive has to hold.
func fillAndDamage(t *testing.T, b *Broker, k resKeys, scope string) map[string]string {
	t.Helper()
	box := blocks(9)
	files := map[string]string{"after": "after", "beside": "beside", "mail/box": string(box), "mail/next": "next", "shut/inside": string(blocks(3))}
	h := has(t, b, "the test", k, scope, "filesystem")
	nsWrite(t, h.Dir, files)
	h.Release()
	b.resenc.CloseIdle(time.Now().Add(24 * time.Hour)) // everything is in the ciphertext
	damage(t, b.resenc.CipherDir(k.DirKey, k.Name), 9, 4, 3)
	clear(box[4*backup.BlockSize : 5*backup.BlockSize])
	files["mail/box"] = string(box)
	delete(files, "shut/inside")
	return files
}

// under is what of members lies under prefix.
func under(members map[string]string, prefix string) map[string]string {
	out := map[string]string{}
	for name, body := range members {
		if rel, ok := strings.CutPrefix(name, prefix); ok {
			out[rel] = body
		}
	}
	return out
}

// TestABackupGoesPastWhatCannotBeRead: the block is zeros, its neighbours are
// what they were (a kernel that lost more of a read than the block it failed
// at would show here), the rest is there. The answer, the log and an alert name
// file and block, a restore says what it puts back damaged, and retention keeps
// the backup from before.
func TestABackupGoesPastWhatCannotBeRead(t *testing.T) {
	quickActs(t)
	f := sealFx(t)
	b := f.b
	realVolumes(t, b, b.barrier.DeriveKey)
	k := f.ns.keys(bkTile, util.MainDeployment, "files")
	want := fillAndDamage(t, b, k, bkTile)
	log := logged(t)
	admin := auth.Principal{Owner: true}

	w := zeroDataCall(t, b.apiBackupNow, "POST", "", `{"component":"`+bkTile+`"}`, admin)
	const lacks = "files/mail/box, block 4; files/shut/"
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"unreadable":["apps/cal: `+lacks+`"]`) {
		t.Fatalf("the backup answers %d %s", w.Code, w.Body)
	}
	_, ms := f.arch.latest(t, dataArchiveKey(bkTile))
	members := dataMembers(ms)
	if got := under(members, "data/fs/files/"); !maps.Equal(got, want) {
		t.Errorf("the archive holds %d files, want %d; the damaged one as it should be: %v", len(got), len(want), got["mail/box"] == want["mail/box"])
	}
	if ms[len(ms)-1].name != backup.UnreadableName || members[backup.KVName] == "" {
		t.Errorf("its last member is %s", ms[len(ms)-1].name)
	}
	if !strings.Contains(log.String(), lacks) {
		t.Errorf("the log: %s", log)
	}
	if data, _, code, err := b.extractMember(bkTile, "latest", backup.UnreadableName); err != nil || code != 200 || !strings.Contains(string(data), `"data/fs/files/mail/box"`) {
		t.Errorf("the list by itself: %d %v %s", code, err, data)
	}

	// one file of it by itself: with which of its blocks are zeros
	for file, want := range map[string]string{"data/fs/files/mail/box": "block 4", "data/fs/files/mail/next": ""} {
		w := zeroDataCall(t, b.apiRestore, "POST", "", `{"component":"`+bkTile+`","file":"`+file+`"}`, admin)
		if got := w.Header().Get("X-XBin-Unreadable"); w.Code != http.StatusOK || got != want {
			t.Errorf("%s by itself: %d, %q, want %q", file, w.Code, got, want)
		}
	}

	if out, err := b.BackupDeploymentData(bkTile, util.MainDeployment, false); err != nil || !slices.Equal(out.Unreadable, []string{"apps/cal: " + lacks}) {
		t.Errorf("a backup of main as a deployment answers %+v %v", out, err)
	}

	w = zeroDataCall(t, b.apiRestore, "POST", "", `{"component":"`+bkTile+`","version":"latest","confirm":"erase data"}`, admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"unreadable":"`+lacks+`"`) {
		t.Errorf("the restore answers %d %s", w.Code, w.Body)
	}
}

// Of a person's volume the admin hears which resource, never which file: in the
// answer and the log. She does, when she restores it.
func TestAPersonsFileIsHersToKnow(t *testing.T) {
	quickActs(t)
	f := newPartBk(t)
	b := f.b
	f.write(map[string]string{"apps/pk/scope.json": `{"resources":{"docs":{"type":"kv"},"board":{"type":"kv","shared":true},"beat":{"type":"cron"},"feed":{"type":"bus"},"files":{"type":"filesystem"}}}`})
	f.rescan()
	realVolumes(t, b, b.barrier.DeriveKey)
	f.fill()
	k, err := b.resKeysIn(resTarget{Scope: pbTile, Name: "files"}, util.MainDeployment, f.pkeyOf("alice"))
	if err != nil {
		t.Fatal(err)
	}
	want := fillAndDamage(t, b, k, pbTile)
	log := logged(t)
	out := f.backup()
	told := fmt.Sprint(out, log)
	if !strings.Contains(fmt.Sprint(out["unreadable"]), "apps/pk's user:alice partition: a file in files; a folder in files") {
		t.Errorf("the backup answers %v", out)
	}
	for _, hers := range []string{"mail", "box", "shut"} {
		if strings.Contains(told, hers) {
			t.Errorf("the admin hears of %q: %s", hers, told)
		}
	}
	if up := b.resenc.Mounts(); len(up) > 0 {
		t.Errorf("mounted for the backup, and left: %v", up)
	}
	const confirm = `"confirm":"apps/pk user:alice"}`
	if code, res := f.restore(personP(t, f.partWS, "alice"), `{"tile":"apps/pk","dryRun":true}`); code != 200 || res["unreadable"] != "files/mail/box, block 4; files/shut/" {
		t.Errorf("before she says yes to it: %d %v", code, res)
	}
	code, res := f.restore(personP(t, f.partWS, "alice"), `{"tile":"apps/pk",`+confirm)
	if code != 200 || res["unreadable"] != "files/mail/box, block 4; files/shut/" {
		t.Errorf("her restore answers %d %v", code, res)
	}
	h := has(t, b, "the test", k, pbTile, "filesystem")
	for name, body := range want {
		if got, err := os.ReadFile(filepath.Join(h.Dir, name)); err != nil || string(got) != body {
			t.Errorf("%s isn't what was backed up (%v)", name, err)
		}
	}
	h.Release()
	code, res = f.restore(auth.Principal{Owner: true}, `{"tile":"apps/pk","user":"alice",`+confirm)
	if code != 200 || res["unreadable"] != "a file in files; a folder in files" {
		t.Errorf("an admin's restore answers %d %v", code, res)
	}
}

// The archive of a deleted tile may be the last that is made of its data. A file
// with a bad block is whole in it but for the block, and links and empty folders
// are there. The last entry says what is missing, and the README names the volume
// that nothing opens any more.
func TestTheArchiveOfADeletedTileGoesPastWhatCannotBeRead(t *testing.T) {
	quickActs(t)
	f := newWipeFx(t)
	realVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	k, err := f.b.resKeys(resTarget{Scope: delTile, Name: "files"}, util.MainDeployment)
	must(t, err)
	dev, err := f.b.resKeys(resTarget{Scope: delTile, Name: "files"}, "dev")
	must(t, err)
	must(t, os.RemoveAll(f.b.resenc.CipherDir(k.DirKey, k.Name))) // the fixture's, which nothing opens
	h := has(t, f.b, "the test", k, delTile, "filesystem")
	if err := unix.Mknod(filepath.Join(h.Dir, "a program's socket"), unix.S_IFSOCK|0o600, 0); err != nil {
		t.Logf("no socket in the volume: %v", err) // (it is passed over)
	}
	links := filepath.Join(h.Dir, "links")
	must(t, errors.Join(os.MkdirAll(filepath.Join(links, "empty"), 0o750), os.WriteFile(filepath.Join(links, "a"), []byte("twice"), 0o640),
		os.Link(filepath.Join(links, "a"), filepath.Join(links, "b")), os.Symlink("../a", filepath.Join(links, "c"))))
	h.Release()
	want := fillAndDamage(t, f.b, k, delTile)
	want["links/a"] = "twice"
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	id := out["id"].(string)
	adm := session(f.admin(), "s.admin")
	download := func() *httptest.ResponseRecorder {
		t.Helper()
		code, link := f.archiveLink(adm, id, `{}`)
		if code != 200 {
			t.Fatal(code, link)
		}
		return f.fetch(adm, link["url"].(string))
	}
	rec, err := f.b.tdel().area.Load(id)
	must(t, err)
	must(t, os.Remove(filepath.Join(f.root, heldPath(rec, "data/resources-enc/"+dev.NS+"/kv.db")))) // the fixture's, no bbolt
	// one whose key is there and doesn't open it: named, and the rest is there
	if _, files := untar(t, download().Body); !strings.Contains(files["README.txt"], "  - deployments/dev/files/files/: it can't be opened: ") ||
		strings.Contains(files["README.txt"], f.root) || !strings.Contains(files["UNREADABLE.txt"], "  deployments/dev/files/files/\n") || len(under(files, "data/files/files/")) != len(want) {
		t.Errorf("with dev's key unreadable: %s\n%s", files["README.txt"], files["UNREADABLE.txt"])
	}
	must(t, os.Remove(filepath.Join(f.root, heldPath(rec, "data/resources-enc/"+dev.volume()), "gocryptfs.conf")))
	w := download()
	if w.Code != http.StatusOK {
		t.Fatalf("the download: %d %s", w.Code, w.Body)
	}
	raw := w.Body.Bytes()
	names, files := untar(t, bytes.NewReader(raw))
	entries := map[string]string{} // name → each time it comes: what it is, its mode, where it leads
	for tr := tar.NewReader(bytes.NewReader(raw)); ; {
		h, err := tr.Next()
		if err != nil {
			break
		}
		entries[h.Name] += fmt.Sprintf("%c%o%s;", h.Typeflag, h.Mode, h.Linkname)
	}
	for name, want := range map[string]string{"": "5700;", "mail/box": "0644;", "links/": "5750;", "links/empty/": "5750;", "links/a": "0640;",
		"links/b": "1640data/files/files/links/a;", "links/c": "2777../a;", "a program's socket": ""} {
		if got := entries["data/files/files/"+name]; got != want {
			t.Errorf("%q is in the archive as %q, want %q", name, got, want)
		}
	}
	if got := under(files, "data/files/files/"); !maps.Equal(got, want) {
		t.Errorf("it unpacks to %d files, want %d; the damaged one as it should be: %v", len(got), len(want), got["mail/box"] == want["mail/box"])
	}
	if last := names[len(names)-1]; last != "UNREADABLE.txt" || !strings.Contains(files[last], "  data/files/files/mail/box, block 4\n  data/files/files/shut/\n  deployments/dev/files/files/\n") {
		t.Errorf("the last entry, %s: %s", last, files[last])
	}
	if !strings.Contains(files["README.txt"], "  - deployments/dev/files/files/: its key is gone") {
		t.Errorf("the README: %s", files["README.txt"])
	}
	// two at once, each with views of its own
	var both [2]map[string]string
	var wg sync.WaitGroup
	for i := range both {
		_, link := f.archiveLink(adm, id, `{}`)
		wg.Go(func() {
			if w := f.fetch(adm, link["url"].(string)); w.Code == http.StatusOK {
				_, both[i] = untar(t, w.Body)
			}
		})
	}
	wg.Wait()
	for i, files := range both {
		if got := under(files, "data/files/files/"); !maps.Equal(got, want) {
			t.Errorf("download %d of two at once unpacks to %d files, want %d", i+1, len(got), len(want))
		}
	}
	if left := f.b.listDir(tiledelete.HoldRel(tiledelete.Dir, id) + "/views"); len(left) > 0 {
		t.Errorf("views left over: %v", left)
	}
}
