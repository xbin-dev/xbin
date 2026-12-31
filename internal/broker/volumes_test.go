package broker

// volumes_test.go: who gets which volume, and how a start has them. The
// protocol beneath is internal/resenc's, and tested there; plain folders stand
// in for its gocryptfs here (resenctest), which fails a test as soon as a view
// goes from under somebody who uses it.

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
	"github.com/xbin-dev/xbin/internal/util"
)

// volumeFx is newNSBroker over the stand-in, its vault open.
func volumeFx(t *testing.T) (*Broker, *nsPlane, *resenctest.Kernel) {
	t.Helper()
	b, plane := newNSBroker(t)
	k := fakeVolumes(t, b, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	return b, plane, k
}

// mayUse has tile use targets, granted, as well as what it uses already.
func mayUse(t *testing.T, b *Broker, tile string, targets ...string) {
	t.Helper()
	c, ok := b.Reg.Component(tile)
	if !ok {
		t.Fatalf("no tile %s", tile)
	}
	var uses []string
	for _, u := range c.Manifest.Uses {
		uses = append(uses, `{"target":"`+u.Target+`","role":"`+u.Role+`"}`)
	}
	for _, target := range targets {
		uses = append(uses, `{"target":"`+target+`","role":"writer"}`)
	}
	nsWrite(t, b.Reg.Root, map[string]string{tile + "/xbin.json": `{"runtime":"go","uses":[` + strings.Join(uses, ",") + `]}`})
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		for _, target := range targets {
			ws.Grants = append(ws.Grants, registry.Grant{From: tile, Target: target, Role: "writer"})
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
}

// The one answer to who gets which volume, row by row. What a start's env
// names, what it binds and what is mounted for it are that answer, whoever
// asks; where nothing is bound nothing is mounted.
func TestWhoGetsWhichVolume(t *testing.T) {
	b, plane, k := volumeFx(t)
	nsWrite(t, b.Reg.Root, map[string]string{"apps/calendar/side/xbin.json": `{"runtime":"go"}`,
		"apps/asks/xbin.json": `{"runtime":"go","uses":[{"target":"res:workspace/wsfiles","role":"writer"}]}`})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	mayUse(t, b, "apps/calendar/side", "res:apps/calendar/files", "res:apps/calendar/files", "res:apps/calendar/events")
	mayUse(t, b, fxEmail, "res:apps/calendar/files")
	mayUse(t, b, fxShopAdmin, "res:workspace/wsfiles") // in apps/shop's scope: another scope's
	dev := nsCheckpoint(t, "")
	plane.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": ""})
	plane.set(t, b, fxChat, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": dev, "next": dev})

	const omitted = "nothing is bound"
	view := func(scope, name string) string { return ".xbin/resenc/" + util.ScopeKey(scope) + "/" + name }
	devs := func(name string) string { return ".xbin/resenc/.deployments/apps~calendar/dev/fs/" + name }
	cal := func(name string) string { return view(fxCalendar, name) }
	wsfiles := view("", "wsfiles")
	for _, c := range []struct {
		who, tile, dep string
		primary        string            // of the tile; "": main
		want           map[string]string // the folder in its env → what is behind it
	}{
		{"the tile that roots the scope", fxCalendar, "", "", map[string]string{cal("files"): cal("files"), cal("db"): cal("db")}},
		{"its deployment dev", fxCalendar, "dev", "", map[string]string{cal("files"): devs("files"), cal("db"): devs("db")}},
		{"another tile of the scope, once", "apps/calendar/side", "", "", map[string]string{cal("files"): cal("files")}},
		{"another scope's tile, though granted", fxEmail, "", "", nil},
		{"a tile with a scope of its own, on the workspace's", fxShopAdmin, "", "", nil},
		{"the workspace's, its primary", fxChat, "", "", map[string]string{wsfiles: wsfiles}},
		{"the workspace's, asked for and not granted", "apps/asks", "", "", nil},
		{"the workspace's, beside the primary", fxChat, "dev", "", map[string]string{wsfiles: omitted}},
		{"the workspace's, main beside the primary, as ever", fxChat, util.MainDeployment, "next", map[string]string{wsfiles: wsfiles}},
		{"the workspace's, a primary that isn't main", fxChat, "next", "next", map[string]string{wsfiles: wsfiles}},
	} {
		t.Run(c.who, func(t *testing.T) {
			if c.primary != "" {
				plane.set(t, b, c.tile, c.primary, map[string]string{util.MainDeployment: "", "dev": dev, "next": dev})
				defer plane.set(t, b, c.tile, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": dev, "next": dev})
			}
			tile, ok := b.Reg.Component(c.tile)
			if !ok {
				t.Fatalf("no tile %s", c.tile)
			}
			before := k.Mounts()
			h := startOf(t, b, c.tile, nil, c.dep, "")
			defer h.Release()
			got, bound := map[string]string{}, 0
			rel := func(p string) string { return strings.TrimPrefix(p, b.Reg.Root+"/") }
			for at, rb := range h.Binds {
				if got[rel(at)] = rel(rb.Src); rb.Omit {
					got[rel(at)] = omitted
				} else {
					bound++
				}
			}
			if !maps.Equal(got, c.want) {
				t.Errorf("has %v, want %v", got, c.want)
			}
			if len(h.Held) != bound || k.Mounts()-before > bound {
				t.Errorf("%d volumes held, %d mounted, for %d binds", len(h.Held), k.Mounts()-before, bound)
			}
			for _, one := range h.Held {
				if !b.resenc.Mounted(strings.TrimSuffix(rel(one.Dir)[len(".xbin/resenc/"):], "/"+filepath.Base(one.Dir)), filepath.Base(one.Dir)) {
					t.Errorf("%s isn't mounted", rel(one.Dir))
				}
			}
			env, remap := b.DeploymentEnv(tile, c.dep)
			named := map[string]bool{}
			for _, e := range env {
				if name, v, _ := strings.Cut(e, "="); strings.HasPrefix(name, "XBIN_RES_") && filepath.IsAbs(v) {
					if strings.HasSuffix(v, ".sqlite") {
						v = filepath.Dir(v)
					}
					named[rel(v)] = true
				}
			}
			if !slices.Equal(slices.Sorted(maps.Keys(named)), slices.Sorted(maps.Keys(c.want))) {
				t.Errorf("its env names %v, want the folders of %v", slices.Sorted(maps.Keys(named)), c.want)
			}
			if c.dep != "" && c.dep != util.MainDeployment && !maps.Equal(remap, h.Binds) {
				t.Errorf("its remap %v isn't what it has, %v", remap, h.Binds)
			}
		})
	}
	// a person's instance has nothing of the workspace's either
	if uses, err := b.volumesOf(mustComp(t, b, fxChat), util.MainDeployment, util.PartitionKey("ada", "uid-ada")); err != nil || len(uses) != 1 || !uses[0].bind.Omit {
		t.Errorf("a person's instance on the workspace's files: %+v, %v", uses, err)
	}
	// and a name that makes no folder gets no volume, whatever it leads to
	before := k.Mounts()
	if h, err := b.HoldVolumes(mustComp(t, b, fxCalendar), "../main", "", fxCalendar, 0); err == nil || k.Mounts() != before {
		t.Errorf("a deployment called ../main starts: %v", h)
	}
}

// A start has all its volumes or none: where one can't be mounted the others
// are let go, and the answer names the resource in the words it always had. It
// isn't tried again for a moment; after that the next start has them, and
// nobody had to save anything. Blobs don't count: they are xbind's to mount.
func TestAStartHasAllItsVolumesOrNone(t *testing.T) {
	b, _, k := volumeFx(t)
	now := time.Now()
	b.resenc.SetClock(func() time.Time { return now })
	c, _ := b.Reg.Component(fxCalendar)
	broken := "db"
	k.Fail = func(v resenc.View) error {
		if v.Name == broken {
			return errors.New("exit status 3: /host/path: input/output error")
		}
		return nil
	}
	const want = "component apps/calendar is held: it uses the encrypted resource res:apps/calendar/db, and its decrypted view isn't mounted (xbind's log says why)"
	for range 2 {
		if h, err := b.HoldVolumes(c, "", "", fxCalendar, time.Second); err == nil || err.Error() != want || h != nil {
			t.Fatalf("a start whose database can't be mounted: %v, want %q", err, want)
		}
	}
	if left := b.resenc.Holders(); len(left) != 0 {
		t.Errorf("after a start that didn't happen somebody has %v", left)
	}
	if why := b.EncryptionHoldReason(fxCalendar); why != "" {
		t.Errorf("it may not try again: %q", why)
	}
	broken = "pics"
	now = now.Add(time.Minute)
	h := startOf(t, b, fxCalendar, c, "", "")
	defer h.Release()
	if len(h.Held) != 2 {
		t.Errorf("once the cause was gone it has %d volumes, want 2", len(h.Held))
	}
}

// Whoever has a volume keeps it mounted, however long; when the last has let
// go it is closed. Two versions of a tile have it side by side.
func TestAVersionKeepsItsVolumes(t *testing.T) {
	b, _, k := volumeFx(t)
	old, next := startOf(t, b, fxCalendar, nil, "", ""), startOf(t, b, fxCalendar, nil, "", "")
	if k.Mounts() != 2 {
		t.Errorf("two versions with two volumes each: %d mounts, want 2", k.Mounts())
	}
	week := time.Now().Add(7 * 24 * time.Hour)
	old.Release()
	old.Release()
	if shut := b.resenc.CloseIdle(week); len(shut) != 0 {
		t.Errorf("closed under the new version: %v", shut)
	}
	if err := next.Err(); err != nil {
		t.Errorf("the new version's volumes: %v", err)
	}
	next.Release()
	if shut := b.resenc.CloseIdle(week); len(shut) != 2 || b.OpenVolumes() != 0 {
		t.Errorf("closed %v once nobody had them, and %d stay", shut, b.OpenVolumes())
	}
}

// An act that changes a tile's data keeps every start out that needs it, also
// of a tile that has one deployment only and of another tile of the scope:
// what kept those out was the view that the act had taken down, and a start
// mounts it again now. A person's instance waits for an act on what the tile
// shares, too, and a tile sandbox. Nobody is counted as a user afterwards.
func TestAnActKeepsStartsOut(t *testing.T) {
	const busy = "a data operation on its deployment's data namespace is under way or didn't finish"
	refused := func(t *testing.T, b *Broker, tile, dep, part string) {
		t.Helper()
		c, _ := b.Reg.Component(tile)
		h, err := b.HoldVolumes(c, dep, part, tile, time.Second)
		if err == nil || err.Error() != "component "+tile+" is held: "+busy {
			t.Errorf("%s %s %s starts during the act: %v, %v", tile, dep, part, h, err)
		}
		if left := b.resenc.Holders(); len(left) != 0 {
			t.Errorf("a refused start is counted: %v", left)
		}
	}
	t.Run("tiles", func(t *testing.T) {
		b, _, k := volumeFx(t)
		nsWrite(t, b.Reg.Root, map[string]string{"apps/calendar/side/xbin.json": `{"runtime":"go"}`})
		if err := b.Reg.Rescan(); err != nil {
			t.Fatal(err)
		}
		mayUse(t, b, "apps/calendar/side", "res:apps/calendar/files")
		release, err := b.holdNS(nsOf(fxCalendar, ""), nsSeeding)
		if err != nil {
			t.Fatal(err)
		}
		refused(t, b, fxCalendar, "", "")
		refused(t, b, "apps/calendar/side", "", "")
		if _, err := b.HoldResourceMount(fxCalendar, "res:apps/calendar/files", "sandbox s1", 0); err == nil || err.Error() != "res:apps/calendar/files can't be mounted now: "+busy {
			t.Errorf("a tile sandbox during the act: %v", err)
		}
		if k.Mounts() != 0 {
			t.Errorf("mounted during the act: %v", k.Log())
		}
		startOf(t, b, fxChat, nil, "", "").Release() // another scope's data
		release()
		startOf(t, b, fxCalendar, nil, "", "").Release()
	})
	t.Run("people", func(t *testing.T) {
		w := partFx(t)
		nsFakeVolumes(t, w.b)
		alices, tiles := partNS("apps/docs", util.MainDeployment, util.PartitionKey("alice", "uid-alice")), nsOf("apps/docs", "")
		for _, id := range []nsID{alices, tiles} {
			release, err := w.b.holdNS(id, nsRestoring)
			if err != nil {
				t.Fatal(err)
			}
			refused(t, w.b, "apps/docs", "", "user:alice")
			if id == alices {
				startOf(t, w.b, "apps/docs", nil, "", "user:carol").Release()
			}
			release()
		}
		// one that broke off left her data partial
		if err := w.b.updateNS(alices, true, func(m *nsMeta) { m.State = nsPartial }); err != nil {
			t.Fatal(err)
		}
		refused(t, w.b, "apps/docs", "", "user:alice")
	})
}

// An act that begins while a start is on its way: the start is counted before
// it looks, so either it sees the act, or the act sees it and waits.
func TestAnActThatBeginsDuringAStart(t *testing.T) {
	b, plane, _ := volumeFx(t)
	plane.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": ""})
	var begins sync.Once
	release := func() {}
	b.resenc.OnStep(func(step string) {
		if step == "use: before the mount" {
			begins.Do(func() {
				var err error
				if release, err = b.holdNS(nsOf(fxCalendar, "dev"), nsResetting); err != nil {
					t.Error(err)
				}
			})
		}
	})
	c, _ := b.Reg.Component(fxCalendar)
	if h, err := b.HoldVolumes(c, "dev", "", fxCalendar, 0); err == nil {
		t.Errorf("it starts with data that is being reset: %v", h.Binds)
	}
	if done, err := b.resenc.Exclude([]string{".deployments/apps~calendar/dev"}, "a reset", 0); err != nil {
		t.Errorf("the act can't have the data for itself: %v", err)
	} else {
		done()
	}
	release()
	startOf(t, b, fxCalendar, nil, "dev", "").Release()
}

// A tile that is being deleted, or restored, gets no volume, and neither does
// one that goes while it starts: a volume made then would lie where the
// deleted one was. A blob request is no different.
func TestNoVolumeForATileThatGoes(t *testing.T) {
	b, _, k := volumeFx(t)
	c := mustComp(t, b, fxCalendar)
	done := b.holdScopeForDelete(fxCalendar, fxCalendar)
	const want = "component apps/calendar is held: it uses the encrypted resource res:apps/calendar/files, and its tile is being deleted or restored: its data mounts once that is done"
	if h, err := b.HoldVolumes(c, "", "", fxCalendar, 0); err == nil || err.Error() != want {
		t.Errorf("it starts while it is being deleted: %v, %v; want %q", h, err, want)
	}
	if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/a", "A", calMain); w.Code != 503 {
		t.Errorf("a write to its blobs: %d %s", w.Code, w.Body)
	}
	done()
	uses, err := b.volumesOf(c, util.MainDeployment, "") // a start that has got this far…
	if err != nil || len(uses) != 2 {
		t.Fatal(uses, err)
	}
	if err := errors.Join(os.RemoveAll(filepath.Join(b.Reg.Root, fxCalendar)), b.Reg.Rescan()); err != nil { // …when the tile goes
		t.Fatal(err)
	}
	if held, _, err := b.have(&volumeHolder{tile: fxCalendar, uses: uses}, fxCalendar, 0); !errors.Is(err, errScopeGone) {
		t.Errorf("a tile that is gone has %v, %v", held, err)
	}
	if left := b.resenc.Holders(); len(left) != 0 || k.Mounts() != 0 {
		t.Errorf("who was refused is counted, %v, or something was mounted: %v", left, k.Log())
	}
}

// What a volume is handed out as is written down first, so that a backend's is
// never served as a blob volume afterwards. Where that can't be written nobody
// gets one.
func TestNothingIsHandedOutUnrecorded(t *testing.T) {
	b, _, _ := volumeFx(t)
	records := filepath.Join(b.Reg.Root, volumeTypesDir)
	if err := os.WriteFile(records, nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	const want = "component apps/calendar is held: it uses the encrypted resource res:apps/calendar/files, and what its volume is handed out as can't be recorded (xbind's log says why)"
	if h, err := b.HoldVolumes(mustComp(t, b, fxCalendar), "", "", fxCalendar, 0); err == nil || err.Error() != want {
		t.Errorf("it starts: %v, %v; want %q", h, err, want)
	}
	put := func() int {
		return zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/a", "A", calMain).Code
	}
	if code := put(); code != 503 {
		t.Errorf("a write to a new blob volume: %d, want 503", code)
	}
	if left := b.resenc.Holders(); len(left) != 0 {
		t.Errorf("counted afterwards: %v", left)
	}
	if err := os.Remove(records); err != nil {
		t.Fatal(err)
	}
	startOf(t, b, fxCalendar, nil, "", "").Release()
	if code := put(); code != 200 {
		t.Errorf("a write, once it can be recorded: %d", code)
	}
}

// A mount that takes for ever, on a disk that hangs, holds up nobody but who
// wants that volume: not the question whether the tile may start, which every
// request to it asks, not another tile's start, and not the deletion of a
// third tile, behind which every other start stood before.
func TestOneSlowMountHoldsUpNobodyElse(t *testing.T) {
	b, _, k := volumeFx(t)
	hangs, goOn := make(chan struct{}), make(chan struct{})
	k.Fail = func(v resenc.View) error {
		if v.ScopeKey == "apps~calendar" && v.Name == "files" {
			close(hangs)
			<-goOn
		}
		return nil
	}
	started := make(chan error, 1)
	go func() {
		c, _ := b.Reg.Component(fxCalendar)
		h, err := b.HoldVolumes(c, "", "", fxCalendar, 0)
		h.Release()
		started <- err
	}()
	<-hangs
	others := make(chan struct{})
	go func() {
		defer close(others)
		if why := b.EncryptionHoldReason(fxCalendar); why != "" {
			t.Errorf("while it is being mounted: %q", why)
		}
		b.holdScopeForDelete(fxShop, fxShop)()
		h, err := b.HoldVolumes(mustComp(t, b, fxChat), "", "", fxChat, 0)
		if err != nil {
			t.Errorf("another tile's start: %v", err)
		}
		h.Release()
	}()
	select {
	case <-others:
	case <-time.After(20 * time.Second):
		t.Error("they wait for a mount that isn't theirs")
	}
	close(goOn)
	<-others
	if err := <-started; err != nil {
		t.Errorf("the slow start, once its disk answered: %v", err)
	}
}

// Whether a tile may start is asked at every request, and only answered: it
// mounts nothing and reads no table of mounts, whatever state the volumes are
// in. A save and an unseal mount nothing either.
func TestTheQuestionOnlyAnswers(t *testing.T) {
	b, plane, k := volumeFx(t)
	plane.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": ""})
	reads := resenc.TableReads()
	ask := func() {
		for range 3 {
			if b.EncryptionHold(fxCalendar) || b.DeploymentEncryptionHold(fxCalendar, "dev") || b.EncryptionHoldReason(fxCalendar) != "" {
				t.Error("held with volumes that can be mounted")
			}
			if m, err := b.ResourceMount(fxCalendar, "res:apps/calendar/files"); err != nil || !m.Ready {
				t.Errorf("a tile sandbox may mount them: %+v %v", m, err)
			}
			_, _ = b.DeploymentEnv(mustComp(t, b, fxCalendar), "dev")
		}
	}
	ask()
	b.Provision()
	b.barrier.Seal()
	if !b.EncryptionHold(fxCalendar) || !b.DeploymentEncryptionHold(fxCalendar, "dev") {
		t.Error("not held while the vault is sealed")
	}
	if m, err := b.ResourceMount(fxCalendar, "res:apps/calendar/files"); err != nil || m.Ready {
		t.Errorf("a tile sandbox's mount while the vault is sealed: %+v %v", m, err)
	}
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	ask()
	if k.Mounts() != 0 || resenc.TableReads() != reads {
		t.Errorf("asking mounted %d volumes and read the table of mounts %d times:\n%s", k.Mounts(), resenc.TableReads()-reads, strings.Join(k.Log(), "\n"))
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "data", "resources-enc")); err == nil {
		t.Error("a volume was made for somebody who only asked")
	}
}

// A seal takes the volumes of whoever has them, and he hears of it; one that
// comes in the middle of a start ends that, with the reason.
func TestASealAndAStart(t *testing.T) {
	b, _, k := volumeFx(t)
	h := startOf(t, b, fxCalendar, nil, "", "")
	var seals sync.Once
	b.resenc.OnStep(func(step string) {
		if step == "use: before the mount" {
			seals.Do(func() {
				k.Sealing(true)
				b.barrier.Seal()
				go func() { _ = b.SealResources() }()
				for h.Err() == nil { // until the seal has begun: nobody is told a view after that
					time.Sleep(time.Millisecond)
				}
			})
		}
	})
	_, err := b.HoldVolumes(mustComp(t, b, fxChat), "", "", fxChat, 0)
	if want := "component apps/chat is held: it uses the encrypted resource res:workspace/wsfiles, and the vault is sealed"; err == nil || err.Error() != want {
		t.Errorf("a start the seal came into: %v, want %q", err, want)
	}
	if h.Err() == nil {
		t.Error("who had volumes before the seal doesn't hear that they are gone")
	}
	h.Release()
	if left := b.resenc.Holders(); len(left) != 0 {
		t.Errorf("counted after all let go: %v", left)
	}
	if err := b.SealResources(); err != nil || b.OpenVolumes() != 0 {
		t.Errorf("after the seal %d volumes are mounted: %v", b.OpenVolumes(), err)
	}
}

// Everybody who has one of a start's volumes in the other mode is named, for
// all of them, and once: whoever goes on by "only my own earlier version has
// it" would otherwise stop that one and be refused for the next volume. What
// can't be mounted at all comes first: no stop helps there.
func TestTheRefusalNamesEverybody(t *testing.T) {
	other := func(vol string, by ...string) error {
		return &resenc.InUseError{Volumes: []string{vol}, By: by, OtherMode: true}
	}
	at, err := refusalOf([]error{nil, other("x/b", "apps/x"), nil, other("x/a", "sandbox s1", "apps/x")})
	in := (*resenc.InUseError)(nil)
	if at != 1 || !errors.As(err, &in) || !errors.Is(err, resenc.ErrOtherMode) || !slices.Equal(in.By, []string{"apps/x", "sandbox s1"}) || !slices.Equal(in.Volumes, []string{"x/a", "x/b"}) {
		t.Errorf("%d, %v", at, err)
	}
	dead := errors.New("no")
	if at, err := refusalOf([]error{other("x/b", "apps/x"), dead}); at != 1 || err != dead {
		t.Errorf("a volume in the other mode and one that can't be mounted: %d, %v", at, err)
	}
	if _, err := refusalOf([]error{nil, nil}); err != nil {
		t.Errorf("all had: %v", err)
	}
	b, _, _ := volumeFx(t)
	want := "component apps/x is held: it uses the encrypted resource res:apps/x/b, and it is still mounted as it was before cap:containers was granted or revoked, for apps/x/side, sandbox s1"
	if err := b.heldFor("apps/x", "res:apps/x/b", other("x/b", "apps/x/side", "sandbox s1")); err.Error() != want || !errors.Is(err, resenc.ErrOtherMode) {
		t.Errorf("%q, want %q", err, want)
	}
}
