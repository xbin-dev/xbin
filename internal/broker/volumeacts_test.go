package broker

// Acts that need a tile's volumes for themselves, and archives (volumeacts.go,
// backup_data.go), over resenctest's stand-in for gocryptfs. It fails the test
// itself when something happens to a volume that never may: a view taken from
// under who has it, a ciphertext taken away under its view, plain files where
// a view was. The same on the real program: volumeacts_linux_test.go.

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// quickActs has acts wait for who has a volume for a moment only.
func quickActs(t *testing.T) {
	t.Helper()
	was, cut := actWait, cutWait
	actWait = 20 * time.Millisecond
	t.Cleanup(func() { actWait, cutWait = was, cut })
}

// noRemount leaves main's volumes as an act leaves them (remountMain).
func noRemount(t *testing.T) {
	t.Helper()
	was := remountMain
	remountMain = func(*Broker) {}
	t.Cleanup(func() { remountMain = was })
}

// has has k's volume, a resource of scope of type typ, mounted for who, until
// it is let go: a backend, a sandbox, a download.
func has(t *testing.T, b *Broker, who string, k resKeys, scope, typ string) *resenc.Held {
	t.Helper()
	h, err := b.resenc.Use(resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, SingleTenant: b.resSingleTenant(scope, typ), AsMounted: true}, who, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// actFx is a seedFx whose apps/calendar has an archiver, dev beside main, and
// a file in each volume of both; every volume is closed.
type actFx struct {
	*seedFx
	k    *resenctest.Kernel
	arch *memArchiver
}

var calVolumes = map[string]string{"files": "filesystem", "db": "sqlite", "pics": "blob"}

func newActFx(t *testing.T) *actFx {
	t.Helper()
	quickActs(t)
	noRemount(t)
	b, plane := newNSBroker(t)
	f := &actFx{seedFx: &seedFx{nsFx: &nsFx{t: t, b: b, root: b.Reg.Root}, plane: plane}, arch: &memArchiver{keys: map[string][]memVersion{}, unseal: unsealWith(b)}}
	f.k = fakeVolumes(t, b, b.barrier.DeriveKey)
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	b.ProxyHandler = f.arch
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Bindings = map[string]map[string]registry.Binding{"*": {archiveSlot: {{Ref: "apps/archiver"}}}}
	}); err != nil {
		t.Fatal(err)
	}
	plane.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": nsCheckpoint(t, calDevScope)})
	prevFree, prevRun, prevWrap := seedDiskFree, seedRun, seedRewrap
	seedDiskFree = func(string) (int64, int64) { return 900 << 30, 1000 << 30 }
	seedRewrap = func(_ *Broker, cipher, _, _ string) error { // the stand-in's conf opens with any password then
		return os.WriteFile(filepath.Join(cipher, "gocryptfs.conf"), []byte(`{"Creator":"resenctest"}`), 0o600)
	}
	t.Cleanup(func() { seedDiskFree, seedRun, seedRewrap = prevFree, prevRun, prevWrap })
	for _, dep := range []string{util.MainDeployment, "dev"} {
		for name := range calVolumes {
			f.put(dep, name, map[string]string{"a.txt": dep + "'s " + name, "sub/b.txt": "more of " + dep + "'s " + name})
		}
	}
	f.closeAll()
	t.Cleanup(func() {
		if left := b.resenc.Holders(); len(left) > 0 {
			t.Errorf("volumes nobody let go: %v", left)
		}
	})
	return f
}

func (f *actFx) key(dep, name string) resKeys { return f.keys(fxCalendar, dep, name) }

// has is has for a volume of apps/calendar.
func (f *actFx) has(who, dep, name string) *resenc.Held {
	f.t.Helper()
	return has(f.t, f.b, who, f.key(dep, name), fxCalendar, calVolumes[name])
}

// put writes files into a volume, as its backend does.
func (f *actFx) put(dep, name string, files map[string]string) {
	f.t.Helper()
	h := f.has("the test", dep, name)
	defer h.Release()
	nsWrite(f.t, h.Dir, files)
}

// files is what a volume holds ("" for one that was never made).
func (f *actFx) files(dep, name string) string {
	f.t.Helper()
	if made, err := f.b.resenc.Made(f.key(dep, name).DirKey, name); err != nil || !made {
		return ""
	}
	h := f.has("the test", dep, name)
	defer h.Release()
	return filesIn(f.t, h.Dir)
}

// filesIn lists the files beneath dir with what is in them.
func filesIn(t *testing.T, dir string) string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, rerr := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			got[rel], err = string(b), rerr
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(got)) {
		out = append(out, rel+"="+got[rel])
	}
	return strings.Join(out, ", ")
}

// full is what newActFx puts into a volume.
func full(dep, name string) string {
	return fmt.Sprintf("a.txt=%s's %s, sub/b.txt=more of %s's %s", dep, name, dep, name)
}

// closeAll closes every volume nobody has.
func (f *actFx) closeAll() { f.b.resenc.CloseIdle(time.Now().Add(24 * time.Hour)) }

// inArchive is what the newest archive under key holds of resource name, as
// files says it.
func (f *actFx) inArchive(key, name string) string {
	f.t.Helper()
	_, ms := f.arch.latest(f.t, key)
	prefix := map[string]string{"filesystem": "data/fs/", "sqlite": "data/sqlite/", "blob": "data/blob/"}[calVolumes[name]] + name + "/"
	var out []string
	for _, m := range ms {
		if rel, ok := strings.CutPrefix(m.name, prefix); ok {
			out = append(out, rel+"="+string(m.body))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// covers "a backup of a tile whose volumes are closed holds its files": main's,
// sealed and plain, and a deployment's. What was mounted for the archive alone
// is closed at once; what somebody has stays with him.
func TestAnArchiveHoldsClosedVolumes(t *testing.T) {
	f := newActFx(t)
	mainKey, devKey := dataArchiveKey(fxCalendar), archiveKey(fxCalendar, "dev")
	if _, err := f.b.doBackup(fxCalendar); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
		t.Fatal(err)
	}
	for name := range calVolumes {
		for dep, key := range map[string]string{"main": mainKey, "dev": devKey} {
			if got := f.inArchive(key, name); got != full(dep, name) {
				t.Errorf("the archive of %s's %s holds %q, want %q", dep, name, got, full(dep, name))
			}
		}
	}
	if up := f.b.resenc.Mounts(); len(up) > 0 {
		t.Errorf("left mounted for nobody: %v", up)
	}
	backend := f.has("apps/calendar", "main", "files")
	defer backend.Release()
	bind, err := f.k.Bind(backend.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer bind.Close()
	if _, err := f.b.doBackup(fxCalendar); err != nil {
		t.Fatal(err)
	}
	if up := f.b.resenc.Mounts(); len(up) != 1 || up[0].Name != "files" || bind.Write() != nil {
		t.Errorf("after a backup beside its backend %v are mounted, and it writes: %v", up, bind.Write())
	}
}

// covers "one that can't be mounted is an error, and nothing is sent": whatever
// the archive, and also where it can't be told whether there is a volume at
// all. The words name the tile and the resource, and no path of the server.
func TestAnArchiveNeedsAllItsVolumes(t *testing.T) {
	for _, why := range []string{"it can't be mounted", "its key is gone", "its folder can't be read"} {
		for _, dep := range []string{"main", "dev"} {
			t.Run(why+", "+dep, func(t *testing.T) {
				f := newActFx(t)
				k := f.key(dep, "db")
				cipher := f.b.resenc.CipherDir(k.DirKey, k.Name)
				says := "can't be mounted to be archived: "
				switch why {
				case "it can't be mounted":
					f.k.Fail = func(v resenc.View) error {
						if v.Cipher == cipher {
							return errors.New("fusermount3: no permission: " + cipher)
						}
						return nil
					}
					says += "gocryptfs mount " + k.FSLabel + ": fusermount3: no permission: data/resources-enc/"
				case "its key is gone":
					if err := os.Rename(filepath.Join(cipher, "gocryptfs.conf"), filepath.Join(f.root, "kept.conf")); err != nil {
						t.Fatal(err)
					}
					says += "data/resources-enc/" + k.volume() + " holds files but no gocryptfs.conf"
				case "its folder can't be read":
					if os.Getuid() == 0 {
						t.Skip("root reads every folder")
					}
					if err := os.Chmod(cipher, 0); err != nil {
						t.Fatal(err)
					}
					defer os.Chmod(cipher, 0o700)
				}
				var err error
				whose := "apps/calendar's db "
				if dep == "main" {
					_, err = f.b.doBackup(fxCalendar)
				} else {
					whose = "db of apps/calendar's deployment dev "
					_, err = f.b.BackupDeploymentData(fxCalendar, dep, false)
				}
				if err == nil || !strings.HasPrefix(err.Error(), whose+says) || strings.Contains(err.Error(), f.root) {
					t.Errorf("the backup says %v, want %q", err, whose+says)
				}
				if len(f.arch.puts) > 0 {
					t.Errorf("sent all the same: %v", f.arch.puts)
				}
			})
		}
	}
}

// An act that begins while a backup gets its volumes has them for itself before
// the backup is counted, and is at its work when the backup goes on: what it
// would archive is half emptied, half written. The backup looks once more.
func TestABackupLooksForAnActAfterItsVolumes(t *testing.T) {
	f := newActFx(t)
	var release func()
	f.b.resenc.OnStep(func(step string) {
		if release == nil {
			var err error
			if release, err = f.b.holdNS(nsOf(fxCalendar, "dev"), nsRestoring); err != nil {
				t.Error(err)
			}
		}
	})
	_, err := f.b.BackupDeploymentData(fxCalendar, "dev", false)
	if err == nil || err.Error() != "dev's data is being restored" || len(f.arch.puts) > 0 {
		t.Errorf("a backup in the middle of a restore: %v, and the archiver got %v", err, f.arch.puts)
	}
	release()
	if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
		t.Errorf("the next one: %v", err)
	}
}

// One that came and went meanwhile leaves no flag, but the backup looked for a
// volume while it was away: it would be left out as one that was never made.
func TestABackupBeginsAgainAfterAnAct(t *testing.T) {
	f := newActFx(t)
	files := f.key("dev", "files")
	cipher, away := f.b.resenc.CipherDir(files.DirKey, files.Name), filepath.Join(f.root, "away")
	var release func()
	uses := 0
	f.b.resenc.OnStep(func(step string) {
		if step != "use: counted" {
			return
		}
		var err error
		switch uses++; uses { // db is asked for, then files is looked for, then pics is asked for
		case 1:
			if release, err = f.b.holdNS(nsOf(fxCalendar, "dev"), nsRestoring); err == nil {
				err = os.Rename(cipher, away)
			}
		case 2:
			err = os.Rename(away, cipher)
			release()
		}
		if err != nil {
			t.Error(err)
		}
	})
	if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
		t.Fatal(err)
	}
	for name := range calVolumes {
		if got := f.inArchive(archiveKey(fxCalendar, "dev"), name); got != full("dev", name) {
			t.Errorf("the archive holds %q of %s", got, name)
		}
	}
}

// slowArchiver is an archiver that has read n bytes of an upload when it calls
// at, and goes on when that returns.
type slowArchiver struct {
	*memArchiver
	n  int64
	at func()
}

func (a *slowArchiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut && a.at != nil {
		var head bytes.Buffer
		_, _ = io.CopyN(&head, r.Body, a.n)
		a.at()
		a.at = nil
		r.Body = io.NopCloser(io.MultiReader(&head, r.Body))
	}
	a.memArchiver.ServeHTTP(w, r)
}

// covers "the walk counts only if the same mount is there after it": a view
// that goes away in the middle ends the walk of it early, and without an
// error. The archiver here doesn't notice that its upload was cut: what it
// keeps of it is deleted again.
func TestAnArchiveWhoseViewGoesAway(t *testing.T) {
	for how, gone := range map[string]func(f *actFx){
		"the vault is sealed": func(f *actFx) {
			f.k.Sealing(true)
			if err := f.b.resenc.UnmountAll(); err != nil {
				f.t.Error(err)
			}
		},
		"its gocryptfs dies": func(f *actFx) { f.k.Die(f.b.resMount(f.key("dev", "files"), false)) },
	} {
		t.Run(how, func(t *testing.T) {
			f := newActFx(t)
			f.put("dev", "files", map[string]string{"0-large": strings.Repeat("x", 1<<20)})
			f.b.ProxyHandler = &slowArchiver{f.arch, 300 << 10, func() { gone(f) }} // in the middle of it
			v, err := f.b.BackupDeploymentData(fxCalendar, "dev", false)
			if err == nil || !strings.Contains(err.Error(), "files of apps/calendar's deployment dev: ") {
				t.Errorf("the backup answers %+v, %v", v, err)
			}
			if kept := f.arch.versions(archiveKey(fxCalendar, "dev")); len(kept) > 0 {
				t.Errorf("the archiver keeps a cut archive: %v", kept)
			}
		})
	}
}

// covers "a seed with a request that comes after the stop": a stopped copy of a
// container store has both volumes for itself. Who was let in between the stop
// and the copy keeps his view, and the seed says who it is before it touches
// anything; who comes during the copy is refused.
func TestAStoppedSeedIsAlone(t *testing.T) {
	containers := func(f *actFx) {
		if err := f.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			ws.Grants = append(ws.Grants, registry.Grant{From: fxCalendar, Target: ContainersCap, Role: "use"})
		}); err != nil {
			f.t.Fatal(err)
		}
	}
	seed := func(f *actFx, stop func(tile, dep string)) nsMeta {
		f.t.Helper()
		req := seedReq(fxCalendar, "dev")
		req.Stop = true
		facts, err := f.b.SeedDeploymentData(deployPerson(f.t, f.b, fxAdmin), req, allow, stop)
		if err != nil {
			f.t.Fatal(err)
		}
		<-facts.Done
		return f.meta(fxCalendar, "dev")
	}
	t.Run("during the copy", func(t *testing.T) {
		needTools(t)
		f := newActFx(t)
		containers(f)
		var late []string
		run := seedRun
		seedRun = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
			if c.Argv[0] == "cp" {
				for _, dep := range []string{"main", "dev"} {
					_, err := f.b.mountVolume(f.key(dep, "files"), fxCalendar, "filesystem") // another tile of the scope starts
					late = append(late, fmt.Sprint(dep, " ", errors.Is(err, resenc.ErrAct)))
				}
			}
			return run(ctx, c)
		}
		if m := seed(f, f.stop); m.State != nsSeeded || m.Consistency != "stopped" {
			t.Fatalf("the seed: %+v", m)
		}
		if want := []string{"main true", "dev true"}; !slices.Equal(late, want) {
			t.Errorf("a start during the copy was refused: %v, want %v", late, want)
		}
		if got := f.files("dev", "files"); got != full("main", "files") {
			t.Errorf("dev's copy holds %q", got)
		}
		if got := f.files("main", "files"); got != full("main", "files") {
			t.Errorf("main's files after it: %q", got)
		}
	})
	t.Run("between the stop and the copy", func(t *testing.T) {
		f := newActFx(t)
		containers(f)
		var nested *resenc.Held
		var bind *resenctest.Bind
		m := seed(f, func(tile, dep string) {
			if dep == "main" && nested == nil {
				nested = f.has("apps/calendar/nested", "main", "files")
				var err error
				if bind, err = f.k.Bind(nested.Dir); err != nil {
					t.Error(err)
				}
			}
		})
		if m.State != nsPartial || m.Step != "stopping main" || !strings.Contains(m.Error, "apps/calendar's files is in use by apps/calendar/nested, so nothing was changed") {
			t.Errorf("the seed: %+v", m)
		}
		if err := bind.Write(); err != nil {
			t.Errorf("the tile that came between lost its view: %v", err)
		}
		bind.Close()
		nested.Release()
		if got := f.files("dev", "files"); got != full("dev", "files") {
			t.Errorf("dev's files after a seed that touched nothing: %q", got)
		}
	})
}

// An online copy holds nobody off its source: a restore into it that began as
// the seed asked for a volume is half written when the seed reads it. The seed
// ends there, and says so.
func TestAnOnlineSeedLooksForAnActOnItsSource(t *testing.T) {
	needTools(t)
	f := newActFx(t)
	var release func()
	f.b.resenc.OnStep(func(step string) {
		if release == nil && len(f.b.resenc.Holders()) > 0 {
			var err error
			if release, err = f.b.holdNS(nsOf(fxCalendar, "main"), nsRestoring); err != nil {
				t.Error(err)
			}
		}
	})
	facts, err := f.b.SeedDeploymentData(deployPerson(t, f.b, fxAdmin), seedReq(fxCalendar, "dev"), allow, f.stop)
	if err != nil {
		t.Fatal(err)
	}
	<-facts.Done
	release()
	if m := f.meta(fxCalendar, "dev"); m.State != nsPartial || !strings.Contains(m.Error, "main's data is being restored") {
		t.Errorf("a seed from data that is being restored: %+v", m)
	}
}

// sandboxes is a stand-in for tile sandboxes with a volume mounted: a stop ends
// those that listen to it.
type sandboxes struct {
	fakeTileSbx
	ends map[string]func() // by name
}

func (s *sandboxes) StopWhere(pred func(TileSandbox) bool, why string) {
	s.fakeTileSbx.StopWhere(pred, why)
	for _, sb := range s.running {
		if end := s.ends[sb.Name]; end != nil && pred(sb) {
			end()
		}
	}
}

// covers "a reset under a tile sandbox": those that have main's data mounted
// are stopped, state kept, before it goes. One that doesn't end is named, and
// nothing is removed under it. The same for a restore into main.
func TestMainsDataGoesUnderNoSandbox(t *testing.T) {
	for act, do := range map[string]func(f *actFx) error{
		"reset": func(f *actFx) error {
			_, err := f.b.ResetDeploymentData(fxCalendar, "main", "user:ana", false, false, allow, f.stop)
			return err
		},
		"restore": func(f *actFx) error {
			replace := true
			_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", deployments.RestoreRequest{Tile: fxCalendar, Deployment: "main", Into: "main",
				Replace: &replace, Confirm: deployments.ConfirmEraseData}, allow, f.stop)
			return err
		},
	} {
		t.Run(act, func(t *testing.T) {
			f := newActFx(t)
			f.plane.set(t, f.b, fxCalendar, "dev", map[string]string{util.MainDeployment: "", "dev": nsCheckpoint(t, calDevScope)})
			if _, err := f.b.doBackup(fxCalendar); err != nil {
				t.Fatal(err)
			}
			f.put("main", "files", map[string]string{"since": "the backup"})
			before := f.files("main", "files")
			held := f.has("sandbox s1", "main", "files")
			bind, err := f.k.Bind(held.Dir)
			if err != nil {
				t.Fatal(err)
			}
			end := func() { bind.Close(); held.Release() }
			sbx := &sandboxes{fakeTileSbx: fakeTileSbx{running: []TileSandbox{{Tile: fxCalendar, Name: "s1", Res: []string{"res:apps/calendar/files"}},
				{Tile: fxShop, Name: "s2", Res: []string{"res:apps/shop/orders"}}}}, ends: map[string]func(){}}
			f.b.SetTileSandboxes(sbx)

			wantErr(t, do(f), http.StatusConflict, "apps/calendar's files is in use by sandbox s1, so nothing was changed. Stop it, or try again when it is done")
			if err := bind.Write(); err != nil {
				t.Errorf("the sandbox that didn't end lost its view: %v", err)
			}
			if m := f.meta(fxCalendar, "main"); m.State == nsPartial || m.Busy != "" {
				t.Errorf("main's data after the refusal: %+v", m)
			}
			if got := f.files("main", "files"); got != before {
				t.Errorf("main's files after the refusal: %q", got)
			}

			sbx.ends["s1"] = end
			if err := do(f); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"reset": "", "restore": full("main", "files")}[act]
			if got := f.files("main", "files"); got != want {
				t.Errorf("main's files after the %s: %q, want %q", act, got, want)
			}
			if log := sbx.events(); len(log) != 2 || !strings.HasPrefix(log[1], "stopWhere [s1]: its tile's data was "+act) || !strings.HasSuffix(log[1], ": stopped, state kept") {
				t.Errorf("the sandboxes heard %q", log)
			}
		})
	}
}

// covers "restore with replace": all of the archive's volumes are emptied, or
// none while somebody has one, and the data isn't partial then.
func TestARestoreReplacesAllOrNothing(t *testing.T) {
	f := newActFx(t)
	cutWait = 20 * time.Millisecond // (this download can't be cut off)
	if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
		t.Fatal(err)
	}
	for name := range calVolumes {
		f.put("dev", name, map[string]string{"since": "the backup"})
	}
	restore := func() error {
		_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", restoreReqOf(fxCalendar, "dev"), allow, f.stop)
		return err
	}
	download := f.has("a download", "dev", "pics")
	wantErr(t, restore(), http.StatusConflict, "pics of apps/calendar's deployment dev is in use by a download, so nothing was changed. Stop it, or try again when it is done")
	for name := range calVolumes {
		if got := f.files("dev", name); got != full("dev", name)+", since=the backup" && !strings.HasPrefix(got, "a.txt=dev's "+name+", since=") {
			t.Errorf("dev's %s after the refusal: %q", name, got)
		}
	}
	if m := f.meta(fxCalendar, "dev"); m.State != "" || m.Busy != "" {
		t.Errorf("dev's data after the refusal: %+v", m)
	}
	download.Release()
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	for name := range calVolumes {
		if got := f.files("dev", name); got != full("dev", name) {
			t.Errorf("dev's %s after the restore: %q", name, got)
		}
	}
	if m := f.meta(fxCalendar, "dev"); m.State != nsRestored {
		t.Errorf("dev's data after the restore: %+v", m)
	}
}

// A plain archive, one from before backups were sealed, can be cut short, and
// nothing says so before its end is read. That is done before what it replaces is
// emptied: all volumes are emptied together now, and the ones it hadn't come to
// kept their files before.
func TestACutPlainArchiveReplacesNothing(t *testing.T) {
	f := newActFx(t)
	var tar bytes.Buffer
	w := backup.NewWriter(&tar)
	must(t, w.Manifest(backup.Manifest{Schema: backup.SchemaDeployment, Component: fxCalendar, Deployment: "dev", Scope: fxCalendar, ScopeRoot: true, Resources: calVolumes, Includes: []string{"data"}}))
	must(t, w.File("data/fs/files/a.txt", 0o644, []byte("an old one")))
	must(t, w.File("data/sqlite/db/a.txt", 0o644, bytes.Repeat([]byte("x"), 10000)))
	f.arch.keys[archiveKey(fxCalendar, "dev")] = []memVersion{{"v900", tar.Bytes()[:tar.Len()-5000]}}
	_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", restoreReqOf(fxCalendar, "dev"), allow, f.stop)
	wantErr(t, err, http.StatusConflict, "the archive can't be restored: unexpected EOF; nothing was restored")
	for name := range calVolumes {
		if got := f.files("dev", name); got != full("dev", name) {
			t.Errorf("dev's %s afterwards: %q", name, got)
		}
	}
}

// An upload that doesn't end even when it is cut off (cutoff.go), because the
// disk that it writes to hangs, keeps the write gate. An act doesn't wait for
// that: it ends as with a sandbox that stays, and nothing was touched.
func TestAnActUnderAnUploadThatStalls(t *testing.T) {
	f := newActFx(t)
	cutWait = 20 * time.Millisecond
	if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
		t.Fatal(err)
	}
	const still = "somebody is still writing to the data of apps/calendar's deployment dev, so nothing was changed. Try again when it is done"
	for name, act := range map[string]func() error{
		"a reset": func() error {
			_, err := f.b.ResetDeploymentData(fxCalendar, "dev", "user:ana", false, false, allow, f.stop)
			return err
		},
		"a restore": func() error {
			_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", restoreReqOf(fxCalendar, "dev"), allow, f.stop)
			return err
		},
		"a seed": func() error {
			facts, err := f.b.SeedDeploymentData(deployPerson(t, f.b, fxAdmin), seedReq(fxCalendar, "dev"), allow, f.stop)
			if err != nil {
				return err
			}
			<-facts.Done
			m := f.meta(fxCalendar, "dev")
			return nsErr(http.StatusConflict, m.State+" at "+m.Step, m.Error)
		},
	} {
		upload := f.b.nsTab().gate(nsOf(fxCalendar, "dev"))
		upload.RLock()
		wantErr(t, act(), http.StatusConflict, still)
		upload.RUnlock()
		if got := f.files("dev", "files"); got != full("dev", "files") {
			t.Errorf("after %s that was refused dev's files are %q", name, got)
		}
	}
}

func restoreReqOf(tile, dep string) deployments.RestoreRequest {
	return deployments.RestoreRequest{Tile: tile, Deployment: dep, Into: dep, Confirm: deployments.ConfirmEraseData}
}

// covers "a delete while somebody downloads": under one that doesn't even end
// when it is cut off (cutoff_test.go has those that do) it is refused, names
// what it waits for, and everything stands as before; when the download is
// through the delete goes, and nothing serves the volumes it moved.
func TestADeleteUnderADownload(t *testing.T) {
	quickActs(t)
	cutWait = 20 * time.Millisecond
	noRemount(t)
	f := newDelFx(t)
	k := fakeVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	key, err := f.b.resKeys(resTarget{Scope: delTile, Name: "files"}, util.MainDeployment)
	must(t, err)
	download := has(t, f.b, "a download", key, delTile, "filesystem")
	nsWrite(t, download.Dir, map[string]string{"report.pdf": "a report"})
	body := `{"tile":"` + delTile + `","confirm":"` + delTile + `"}`
	code, out := f.delete(f.admin(), body)
	if want := "apps/x's files is in use by a download, so nothing was changed. Stop it, or try again when it is done"; code != http.StatusConflict || out["error"] != want {
		t.Fatalf("a delete under a download: %d %v, want 409 %q", code, out, want)
	}
	if got := filesIn(t, download.Dir); got != "report.pdf=a report" {
		t.Errorf("the volume after the refusal: %q", got)
	}
	for rel, content := range f.planted {
		if f.read(rel) != content {
			t.Errorf("%s isn't what it was", rel)
		}
	}
	if st := f.b.Reg.LifecycleState(delTile); st != registry.StateEnabled {
		t.Errorf("the tile is %s after a refused delete", st)
	}
	download.Release()
	if code, out = f.delete(f.admin(), body); code != http.StatusOK {
		t.Fatalf("the delete afterwards: %d %v", code, out)
	}
	if k.Serves(f.b.resenc.CipherDir(key.DirKey, key.Name)) || len(f.b.resenc.Mounts()) > 0 {
		t.Error("the deleted tile's volume is still served")
	}
	if h, err := f.b.resenc.Use(resenc.Volume{Label: "x", ScopeKey: key.DirKey, Name: key.Name}, "a new tile", 0, nil); err != nil {
		t.Errorf("the path isn't free for a new tile: %v", err) // the act's hold went with the act
	} else {
		h.Release()
	}
}

// stalled is the answer to a client that stops reading where mark comes: the
// write of it waits, until its deadline or until the client reads on.
type stalled struct {
	*httptest.ResponseRecorder
	mark                 string
	waits, ended, readOn chan struct{}
}

func newStalled(mark string) *stalled {
	return &stalled{httptest.NewRecorder(), mark, make(chan struct{}), make(chan struct{}), make(chan struct{})}
}

func (s *stalled) Write(p []byte) (int, error) {
	if s.mark != "" && bytes.Contains(p, []byte(s.mark)) {
		s.mark = ""
		close(s.waits)
		select {
		case <-s.ended:
			return 0, os.ErrDeadlineExceeded
		case <-s.readOn:
		}
	}
	return s.ResponseRecorder.Write(p)
}

func (s *stalled) SetWriteDeadline(time.Time) error { close(s.ended); return nil }

// downloadHeld deletes delTile, whose files resource has a report in it, and
// begins to download its archive, whose client stops at mark. ended says how the
// download ended.
func downloadHeld(t *testing.T, f *delFx, mark string) (id string, key resKeys, w *stalled, ended chan any) {
	t.Helper()
	key, err := f.b.resKeys(resTarget{Scope: delTile, Name: "files"}, util.MainDeployment)
	must(t, err)
	h := has(t, f.b, "the test", key, delTile, "filesystem")
	nsWrite(t, h.Dir, map[string]string{"report.pdf": "a report"})
	h.Release()
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	id = out["id"].(string)
	adm := session(f.admin(), "s.admin")
	_, link := f.archiveLink(adm, id, `{}`)
	w, ended = newStalled(mark), make(chan any, 1)
	r := httptest.NewRequest("GET", link["url"].(string), nil)
	r.SetPathValue("id", id)
	r.SetPathValue("ticket", path.Base(link["url"].(string)))
	go func() {
		defer func() { ended <- recover() }()
		f.b.apiTileArchive(w, r.WithContext(auth.WithPrincipal(r.Context(), adm)))
	}()
	<-w.waits
	return id, key, w, ended
}

// A seal after a deleted tile's volumes were mounted for its archive, and before
// tar comes to them: the download ends short, never like a whole one.
func TestASealUnderTheArchiveOfADeletedTile(t *testing.T) {
	quickActs(t)
	noRemount(t)
	f := newWipeFx(t)
	k := fakeVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	_, _, w, ended := downloadHeld(t, f, "Recovery archive of the deleted tile")
	k.Sealing(true)
	if err := f.b.resenc.UnmountAll(); err != nil {
		t.Fatal(err)
	}
	close(w.readOn)
	if why := <-ended; why != http.ErrAbortHandler {
		t.Errorf("the download ended with %v, like a whole one, and has %d bytes", why, w.Body.Len())
	}
}

// A volume of a deleted tile that nothing opens doesn't keep an admin from the
// rest of its archive, which may be the last that is made: it is named there.
// Where no volume can be mounted now, the download says so before it starts.
func TestTheArchiveGoesWithoutAVolumeThatNothingOpens(t *testing.T) {
	quickActs(t)
	noRemount(t)
	f := newWipeFx(t)
	k := fakeVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	key, err := f.b.resKeys(resTarget{Scope: delTile, Name: "files"}, util.MainDeployment)
	must(t, err)
	h := has(t, f.b, "the test", key, delTile, "filesystem")
	nsWrite(t, h.Dir, map[string]string{"report.pdf": "a report"})
	h.Release()
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	id := out["id"].(string)
	adm := session(f.admin(), "s.admin")
	download := func(fails string) *httptest.ResponseRecorder {
		k.Fail = func(v resenc.View) error {
			if strings.Contains(v.Cipher, fails) {
				return errors.New("Password incorrect")
			}
			return nil
		}
		_, link := f.archiveLink(adm, id, `{}`)
		return f.fetch(adm, link["url"].(string))
	}
	w := download("/dev/fs/files")
	if w.Code != http.StatusOK {
		t.Fatalf("a download without dev's: %d %s", w.Code, w.Body)
	}
	_, files := untar(t, w.Body)
	if files["data/files/files/report.pdf"] != "a report" || !strings.Contains(files["UNREADABLE.txt"], "  deployments/dev/kv/\n") || // (the fixture's is no bbolt)
		!strings.Contains(files["README.txt"], "  - deployments/dev/files/files/: it can't be opened: ") || !strings.Contains(files["UNREADABLE.txt"], "  deployments/dev/files/files/\n") {
		t.Errorf("the archive holds %v\n%s\n%s", slices.Sorted(maps.Keys(files)), files["README.txt"], files["UNREADABLE.txt"])
	}
	if w := download(""); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "can't be mounted to be archived: ") {
		t.Errorf("where nothing can be mounted: %d %s", w.Code, w.Body)
	}
}

// A restore out of the bin ends the downloads of the tile's archive: their views
// stand on the ciphertext that it moves back, inside the record that goes. Also
// one whose client has stopped reading.
func TestARestoreEndsTheDownloadsOfTheArchive(t *testing.T) {
	quickActs(t)
	noRemount(t)
	f := newWipeFx(t)
	k := fakeVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	id, key, _, ended := downloadHeld(t, f, "a report")
	area := filepath.Join(f.root, "data", "deleted")
	if len(k.MountedUnder(area)) == 0 {
		t.Fatal("premise: the download has no view")
	}
	if code, out := f.restore(f.admin(), id); code != 200 {
		t.Fatalf("the restore: %d %v", code, out)
	}
	if left := k.MountedUnder(area); len(left) > 0 || exists(filepath.Join(area, id)) {
		t.Errorf("after the restore: mounted %v, the record's folder is there: %v", left, exists(filepath.Join(area, id)))
	}
	if why := <-ended; why != http.ErrAbortHandler {
		t.Errorf("the download that was cut ended with %v, like a whole one", why)
	}
	h := has(t, f.b, "the test", key, delTile, "filesystem")
	defer h.Release()
	if got := filesIn(t, h.Dir); got != "report.pdf=a report" {
		t.Errorf("the restored volume holds %q", got)
	}
}

// A switch of the partition mode looks before the first store goes: with a
// download under way it is refused, and the tile has everything it had.
func TestASwitchUnderADownload(t *testing.T) {
	quickActs(t)
	cutWait = 20 * time.Millisecond // (this download can't be cut off)
	noRemount(t)
	manifest := func(partition string) string {
		return `{"runtime":"go"` + partition + `,"uses":[{"target":"res:apps/docs/db","role":"writer"},{"target":"res:apps/docs/files","role":"writer"}]}`
	}
	f := newSwitchFxWith(t, map[string]string{"apps/docs/xbin.json": manifest("")})
	b := f.b
	k := fakeVolumes(t, b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	key, err := b.resKeys(resTarget{Scope: "apps/docs", Name: "files"}, util.MainDeployment)
	must(t, err)
	f.kvPut("apps/docs", "db")
	must(t, b.vaultWrite("apps/docs", map[string]string{"token": "x"}))
	download := has(t, b, "a download", key, "apps/docs", "filesystem")
	nsWrite(t, download.Dir, map[string]string{"note.txt": "a note"})
	bind, err := k.Bind(download.Dir)
	must(t, err)
	f.write(map[string]string{"apps/docs/xbin.json": manifest(`,"partition":["user","global"]`)})
	f.rescan()
	const body = `{"tile":"apps/docs","act":"switch","from":null,"to":{"user":true,"global":true},"confirm":"apps/docs"}`
	code, out := f.act(auth.Principal{Owner: true}, body)
	if want := "apps/docs wasn't switched: apps/docs's files is in use by a download, so nothing was changed. Stop it, or try again when it is done"; code != http.StatusConflict || out["error"] != want {
		t.Errorf("a switch under a download: %d %v, want 409 %q", code, out, want)
	}
	if v, err := b.vaultRead("apps/docs"); err != nil || v["token"] != "x" || !f.bucketHas("res:apps/docs/db") || bind.Write() != nil {
		t.Errorf("after the refusal: vault %v %v, kv %v, the download writes: %v", v, err, f.bucketHas("res:apps/docs/db"), bind.Write())
	}
	if st, _, req := f.state("apps/docs"); st != registry.PartitionPending || req == nil {
		t.Errorf("the request: %v %+v, want it open", st, req)
	}
	bind.Close()
	download.Release()
	if code, out = f.act(auth.Principal{Owner: true}, body); code != http.StatusOK {
		t.Fatalf("the switch afterwards: %d %v", code, out)
	}
	if made, err := b.resenc.Made(key.DirKey, key.Name); made || err != nil || f.bucketHas("res:apps/docs/db") {
		t.Errorf("after the switch: files are there %v (%v), kv %v", made, err, f.bucketHas("res:apps/docs/db"))
	}
}

// A person's reset of her own data under a download of hers, in another tab: it
// is refused before anything goes, her vault and her records as well.
func TestAPartitionsResetUnderADownload(t *testing.T) {
	quickActs(t)
	cutWait = 20 * time.Millisecond // (this download can't be cut off)
	f := newPartBk(t)
	b := f.b
	f.write(map[string]string{"apps/pk/scope.json": `{"resources":{"docs":{"type":"kv"},"board":{"type":"kv","shared":true},"beat":{"type":"cron"},"feed":{"type":"bus"},"files":{"type":"filesystem"}}}`})
	f.rescan()
	k := fakeVolumes(t, b, b.barrier.DeriveKey)
	f.fill()
	key, err := b.resKeysIn(resTarget{Scope: pbTile, Name: "files"}, util.MainDeployment, f.pkeyOf("alice"))
	must(t, err)
	download := has(t, b, "a download", key, pbTile, "filesystem")
	bind, err := k.Bind(download.Dir)
	must(t, err)
	reset := func() (int, string) {
		w := call(t, b.apiPartitionReset, personP(t, f.partWS, "alice"), "POST", "/partitions/reset", `{"tile":"apps/pk","partition":"user:alice","confirm":"apps/pk user:alice"}`, nil)
		return w.Code, w.Body.String()
	}
	code, said := reset()
	if code != http.StatusConflict || !strings.Contains(said, "apps/pk's user:alice partition wasn't reset: files of apps/pk's user:alice partition is in use by a download, so nothing was changed. ") {
		t.Errorf("a reset under a download: %d %s", code, said)
	}
	if got := f.get(partInst(pbTile, "alice"), "k"); got != "alice-"+pbMarker || bind.Write() != nil {
		t.Errorf("after the refusal her value is %q, and the download writes: %v", got, bind.Write())
	}
	if code, body := f.vault(partInst(pbTile, "alice"), "GET", "token", ""); code != 200 || !strings.Contains(body, "alice-secret") {
		t.Errorf("after the refusal her vault answers %d %s", code, body)
	}
	bind.Close()
	download.Release()
	if code, said = reset(); code != http.StatusOK || f.get(partInst(pbTile, "alice"), "k") != "" {
		t.Errorf("the reset afterwards: %d %s, her value %q", code, said, f.get(partInst(pbTile, "alice"), "k"))
	}
}

// A backup has one person's volumes mounted at a time, however many there are,
// and leaves none. Everybody's were up by its end, and stayed until the disk
// monitor's next round.
func TestABackupMountsOnePersonAtATime(t *testing.T) {
	quickActs(t)
	f := newPartBk(t)
	b := f.b
	f.write(map[string]string{"apps/pk/scope.json": `{"resources":{"docs":{"type":"kv"},"board":{"type":"kv","shared":true},"beat":{"type":"cron"},"feed":{"type":"bus"},"files":{"type":"filesystem"},"pics":{"type":"blob"}}}`})
	f.rescan()
	k := fakeVolumes(t, b, b.barrier.DeriveKey)
	f.fill()
	people := []string{"alice", "bob"}
	for i := range 6 {
		id := fmt.Sprintf("p%d", i)
		if _, err := b.Users.Upsert(users.User{ID: id, Role: users.RoleUser, Tiles: map[string]string{"apps/*": users.LevelRead}}, "password1"); err != nil {
			t.Fatal(err)
		}
		people = append(people, id)
		f.kv(partInst(pbTile, id), "docs", "k", id)
	}
	for _, id := range people {
		for name, typ := range map[string]string{"files": "filesystem", "pics": "blob"} {
			key, err := b.resKeysIn(resTarget{Scope: pbTile, Name: name}, util.MainDeployment, f.pkeyOf(id))
			must(t, err)
			h := has(t, b, "the test", key, pbTile, typ)
			nsWrite(t, h.Dir, map[string]string{"whose": id})
			h.Release()
		}
	}
	b.resenc.CloseIdle(time.Now().Add(24 * time.Hour))
	from := len(k.Log())
	if out := f.backup(); fmt.Sprint(out["partitions"]) != fmt.Sprintf("map[archived:%d]", len(people)) {
		t.Fatalf("the backup answers %v", out)
	}
	up, most := 0, 0
	for _, l := range k.Log()[from:] {
		switch what, _, _ := strings.Cut(l, " "); what {
		case "mount":
			up++
			most = max(most, up)
		case "unmount":
			up--
		}
	}
	if up != 0 || most != 2 {
		t.Errorf("%d views were up at once, and %d were left: want one person's 2, and none", most, up)
	}
	for _, id := range people {
		tr := tar.NewReader(bytes.NewReader(f.plain(partitionArchiveKey(pbTile, "main", f.pkeyOf(id)))))
		got := 0
		for h, err := tr.Next(); err == nil; h, err = tr.Next() {
			if strings.HasSuffix(h.Name, "/whose") {
				if body, _ := io.ReadAll(tr); string(body) == id {
					got++
				}
			}
		}
		if got != 2 {
			t.Errorf("%s's archive has %d of her 2 files", id, got)
		}
	}
}

// A tile whose folder is away for a moment keeps the volumes its backends
// have: the sweep marks the data and takes nothing from anybody.
func TestASweepLeavesAVolumeSomebodyHas(t *testing.T) {
	f := newActFx(t)
	backend := f.has("apps/calendar of dev", "dev", "files")
	defer backend.Release()
	bind, err := f.k.Bind(backend.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer bind.Close()
	f.plane.set(t, f.b, fxCalendar, "main", map[string]string{util.MainDeployment: ""}) // dev isn't claimed any more
	f.b.SweepNamespaces()
	if m := f.meta(fxCalendar, "dev"); m.Orphaned == "" {
		t.Fatalf("premise: dev's data isn't marked: %+v", m)
	}
	if err := bind.Write(); err != nil || !f.k.Mounted(backend.Dir) {
		t.Errorf("the sweep took dev's view from its backend (%v)", err)
	}
	// past the grace: nothing is deleted under who has it, and nobody waits
	f.setMeta(fxCalendar, "dev", func(m *nsMeta) { m.Orphaned = nowStamp(time.Now().Add(-2 * nsOrphanGrace)) })
	actWait = time.Hour
	f.b.SweepNamespaces()
	if !exists(f.nsRoot(fxCalendar, "dev")) || bind.Write() != nil {
		t.Error("the sweep deleted data that somebody has")
	}
}

// A seal in the middle of a blob seed: the copy ends with an error, and not one
// file lands in plain on the disk where the view was.
func TestASealUnderABlobSeed(t *testing.T) {
	f := newActFx(t)
	r := seedRes{name: "pics", typ: "blob", from: f.key("main", "pics"), to: f.key("dev", "pics")}
	view, walk, copied := f.b.resMount(r.to, false), seedWalk, 0
	t.Cleanup(func() { seedWalk = walk })
	seedWalk = func(top *os.File, skip func(string) bool, visit func(string, *os.File, bool) error) error {
		return walk(top, skip, func(rel string, file *os.File, isDir bool) error {
			if copied++; copied == 2 { // a.txt is copied, sub/ and what is in it isn't
				f.k.Sealing(true)
				if err := f.b.resenc.UnmountAll(); err != nil {
					t.Error(err)
				}
			}
			return visit(rel, file, isDir)
		})
	}
	if n, err := f.b.seedBlob(context.Background(), fxCalendar, r); err == nil {
		t.Errorf("a copy whose views were sealed away in the middle answers %d bytes and no error", n)
	}
	if exists(view) {
		t.Errorf("where the view was lies in plain: %q", filesIn(t, view))
	}
}
