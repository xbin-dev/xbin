package harness

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// An admin's Update: installed in a sandbox with internet, checked in one
// with none, renamed into the store and activated; what sessions get.
func TestUpdateActivates(t *testing.T) {
	r := newRig(t)
	r.start()
	if m := r.s.Mount(""); !m.Has() || m.Prefix != "" || m.PATH() != sandbox.RootfsPATH || m.Bind.Dst != MountPoint || !m.Bind.RO ||
		m.Bind.Src != filepath.Join(r.dir, "store") {
		t.Fatalf("an empty store: %+v", m)
	} else {
		m.Release()
	}
	if h := r.harness("fake"); h.Active.Source != "builtin" || h.State != "idle" || h.Builtin.Packages[0].Version != "" {
		t.Fatalf("before: %+v", h)
	}
	r.update("fake")
	h := r.harness("fake")
	rel := h.Active.Release
	if h.Active.Source != "managed" || !validRelease(rel) || len(h.Active.Packages) != 1 || h.Active.Packages[0] != (PkgVer{"fakeacp", "1.2.3"}) ||
		h.State != "idle" || h.Error != "" || h.Update || len(h.Releases) != 1 || !h.Releases[0].Active {
		t.Fatalf("after: %+v", h)
	}
	if v := r.s.Version("fake"); v != "1.2.3" {
		t.Fatalf("version %q", v)
	}
	if got := r.releases("fake"); !slices.Equal(got, []string{rel}) {
		t.Fatalf("store: %v", got)
	}
	if fi, err := os.Stat(filepath.Join(r.dir, "store", "fake", rel, "bin", "fakeacp")); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("the release's program: %v", err)
	}
	if s := r.staging(); len(s) != 0 {
		t.Fatalf("staging left: %v", s)
	}
	if fi, err := os.Stat(filepath.Join(r.dir, "state.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("state.json: %v %v", fi, err)
	}
	m := r.s.Mount("")
	if m.Prefix != MountPoint+"/fake/"+rel+"/bin" || m.PATH() != m.Prefix+":"+sandbox.RootfsPATH {
		t.Fatalf("mount: %+v", m)
	}
	m.Release()

	// the install's sandbox: internet, bounded, the staging directory where the release will be
	inst := r.runsWith(dirScript)
	if len(inst) != 1 {
		t.Fatalf("installs: %d", len(inst))
	}
	c := inst[0]
	if c.Net != confine.NetInternet || c.Timeout != installTimeout || c.TmpfsBytes != installTmpfs || c.MaxOutput != installOutput || !c.Truncate ||
		c.Dir != MountPoint+"/fake/"+rel || c.DirFrom != filepath.Join(r.dir, "staging", "fake-"+rel) || c.ReadOnlyDir ||
		len(c.Binds) != 1 || c.Binds[0].Src != filepath.Join(r.fixture, "release") || !c.Binds[0].RO ||
		!slices.Contains(c.Env, "XBIN_RELEASE="+MountPoint+"/fake/"+rel) || !slices.Contains(c.Env, "XBIN_PATH="+sandbox.RootfsPATH) || !strings.Contains(c.Argv[2], `export PATH="$XBIN_PATH"`) {
		t.Fatalf("install run: %+v", c)
	}
	// the check's: no network, read-only, the daemon's bx, the release first on PATH
	chk := r.runsWith("__harness-probe")
	if len(chk) != 1 {
		t.Fatalf("checks: %d", len(chk))
	}
	c = chk[0]
	if c.Net != confine.NetNone || !c.ReadOnlyDir || c.Dir != MountPoint+"/fake/"+rel || c.MaxOutput != checkOutput || c.Truncate ||
		len(c.Binds) != 1 || c.Binds[0].Src != "/opt/test/bx" || !c.Binds[0].RO || c.Argv[0] != "/opt/test/bx" ||
		!slices.Contains(c.Env, "FAKE_KNOB=1") {
		t.Fatalf("check run: %+v", c)
	}
	if want := []string{"/opt/test/bx", "__harness-probe", "--bin-dir", MountPoint + "/fake/" + rel + "/bin", "--path", MountPoint + "/fake/" + rel + "/bin:" + sandbox.RootfsPATH,
		"--bin", "fakeacp", "--", "fakeacp", "--steer"}; !slices.Equal(c.Argv, want) {
		t.Fatalf("check argv %q", c.Argv)
	}

	// the same versions again: nothing to install
	r.update("fake")
	if n := len(r.runsWith(dirScript)); n != 1 {
		t.Fatalf("an update to what runs installed again (%d)", n)
	}
	// it survives a restart
	r.restart()
	if h := r.harness("fake"); h.Active.Release != rel {
		t.Fatalf("after a restart: %+v", h)
	}
}

// A release whose check fails is never activated: removed, its versions
// remembered as failed, the reason kept; an admin's Update has no alert.
func TestCheckFailureDoesNotActivate(t *testing.T) {
	for _, c := range []struct {
		name  string
		says  func(string) string
		proto int
		want  string
	}{
		{"wrong version", func(string) string { return "fakeacp 1.2.2" }, 1, `fakeacp --version said "fakeacp 1.2.2", not 1.2.3`},
		{"version inside a word", func(string) string { return "fakeacp 11.2.3" }, 1, "not 1.2.3"},
		{"silent", func(string) string { return "" }, 1, `said "", not 1.2.3`},
		{"protocol", nil, 2, "answered ACP protocol version 2, not 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.start()
			r.says, r.protocol = c.says, c.proto
			r.update("fake")
			h := r.harness("fake")
			if h.Active.Source != "builtin" || h.State != "failed" || !strings.Contains(h.Error, c.want) || !strings.HasPrefix(h.Error, "fakeacp 1.2.3: ") {
				t.Fatalf("%+v", h)
			}
			if got := r.releases("fake"); len(got) != 0 {
				t.Fatalf("store: %v", got)
			}
			if s := r.staging(); len(s) != 0 {
				t.Fatalf("staging: %v", s)
			}
			if a := r.s.Alerts(); len(a) != 0 {
				t.Fatalf("an admin's update raised an alert: %+v", a)
			}
			if m := r.s.Mount(""); m.Prefix != "" {
				t.Fatalf("PATH: %+v", m)
			}
		})
	}
}

// An install that fails says how long it ran and the end of what it said.
func TestInstallFailure(t *testing.T) {
	r := newRig(t)
	r.start()
	r.installErr = &confine.ExitError{Code: 1, Stderr: "resolving\nfetching\nerror: 404 Not Found fakeacp@1.2.3\x1b[0m"}
	r.update("fake")
	h := r.harness("fake")
	if h.State != "failed" || !strings.Contains(h.Error, "copying fakeacp 1.2.3: it exited 1 after 0 s: resolving / fetching / error: 404 Not Found fakeacp@1.2.3[0m") || strings.ContainsRune(h.Error, 0x1b) {
		t.Fatalf("%+v", h)
	}
	if len(r.runsWith("__harness-probe")) != 0 {
		t.Fatal("a failed install was checked")
	}
	if s := r.staging(); len(s) != 0 {
		t.Fatalf("staging: %v", s)
	}
}

// Auto-update: a failure raises the admins' alert, its versions aren't
// tried again by itself, an admin's Update tries them, a good install
// ends the alert.
func TestAutoUpdateFailureAndAlert(t *testing.T) {
	r := newRig(t)
	r.start()
	r.setAuto(true)
	r.says = func(string) string { return "nope" }
	if err := r.s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.waitFor("the auto-update to fail", func() bool { return r.harness("fake").State == "failed" })
	r.idle()
	a := r.s.Alerts()
	if len(a) != 1 || a[0].Kind != AlertKind || a[0].Dismiss != DismissRoute || a[0].Level != "warn" ||
		!strings.Contains(a[0].Message, "The automatic update of Fake agent failed") || !strings.Contains(a[0].Message, "fakeacp 1.2.3: fakeacp --version said") ||
		strings.Contains(a[0].Message, "·") {
		t.Fatalf("alert: %+v", a)
	}
	n := len(r.runsWith(dirScript))
	if err := r.s.Check(t.Context()); err != nil { // the same versions: not tried again
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	r.idle()
	if len(r.runsWith(dirScript)) != n {
		t.Fatal("auto-update tried the failed versions again")
	}
	// the alert survives a restart, and a dismissal ends it (the failure stays in the view)
	r.setAuto(false)
	r.restart()
	if len(r.s.Alerts()) != 1 || !r.s.DismissAlert() || len(r.s.Alerts()) != 0 || r.s.DismissAlert() || r.harness("fake").State != "failed" {
		t.Fatal("dismissal")
	}
	// an admin's Update tries them again, and works now
	r.says = nil
	r.update("fake")
	if h := r.harness("fake"); h.Active.Source != "managed" || h.State != "idle" || h.Error != "" {
		t.Fatalf("%+v", h)
	}
	// a later auto failure, then a good install of that harness ends its alert
	r.setVersion("1.2.4")
	r.setAuto(true)
	r.says = func(string) string { return "nope" }
	_ = r.s.Check(t.Context())
	r.waitFor("the second failure", func() bool { return len(r.s.Alerts()) == 1 })
	r.idle()
	r.says = nil
	r.update("fake")
	if len(r.s.Alerts()) != 0 {
		t.Fatal("a good install left the alert")
	}
}

// Crash points: whatever a stop cuts short, the next boot finds the old
// state or the new one, and nothing half-made stays.
func TestCrashPoints(t *testing.T) {
	r := newRig(t)
	r.start()
	r.update("fake")
	rel := r.harness("fake").Active.Release

	// a stop mid-install: its staging directory goes at the next boot
	stale := filepath.Join(r.dir, "staging", "fake-r1700000000")
	if err := os.MkdirAll(filepath.Join(stale, "install", "global"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(stale, "install", "link")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(r.dir, "staging", "operator-notes") // not a name xbind makes: left alone
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// a stop between the rename and the state's write: an unnamed release
	orphan := filepath.Join(r.dir, "store", "fake", "r1700000001")
	if err := os.MkdirAll(filepath.Join(orphan, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.waitFor("the boot's clean", func() bool { _, err := os.Lstat(orphan); return os.IsNotExist(err) })
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("staging left: %v", err)
	}
	if _, err := os.Stat("/etc/hostname"); err != nil && !os.IsNotExist(err) {
		t.Fatal("the link was followed")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("an operator's file was removed")
	}
	if h := r.harness("fake"); h.Active.Release != rel {
		t.Fatalf("active: %+v", h)
	}

	// the state can't be written after the rename: the release goes, the old state stands
	r.setVersion("1.2.4")
	r.onCheck = func() { _ = os.Chmod(r.dir, 0o555) }
	t.Cleanup(func() { _ = os.Chmod(r.dir, 0o755) })
	r.update("fake")
	_ = os.Chmod(r.dir, 0o755)
	r.onCheck = nil
	if h := r.harness("fake"); h.Active.Release != rel || len(h.Releases) != 1 {
		t.Fatalf("after a failed record: %+v", h)
	}
	if got := r.releases("fake"); !slices.Equal(got, []string{rel}) {
		t.Fatalf("store: %v", got)
	}
	r.restart()
	if h := r.harness("fake"); h.Active.Release != rel {
		t.Fatalf("after a restart: %+v", h)
	}
}

// An unreadable state.json: unavailable with the reason, never written
// over, and sessions run built in.
func TestUnreadableState(t *testing.T) {
	r := newRig(t)
	r.start()
	r.update("fake")
	r.s.Close()
	for _, body := range []string{"{broken", `{"version":2,"harnesses":{}}`, `{"version":1,"harnesses":{"fake":{"active":"../../etc","releases":{"../../etc":{"packages":[]}}}}}`,
		`{"version":1,"harnesses":{"fake":{"releases":{"r1":{"packages":[{"name":"fakeacp","version":"1;x"}]}}}}}`,
		`{"version":1,"harnesses":{"fake":{"active":"r5"}}}`} {
		if err := os.WriteFile(filepath.Join(r.dir, "state.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		r.open()
		v := r.s.View()
		if v.Available || !strings.Contains(v.Reason, "fix or remove it") || r.s.Mount("").Has() || r.s.Update("fake") == nil {
			t.Fatalf("%q: %+v", body, v)
		}
		if b, _ := os.ReadFile(filepath.Join(r.dir, "state.json")); string(b) != body {
			t.Fatalf("%q: rewritten to %s", body, b)
		}
	}
}

// Without isolation: unavailable with the reason, and nothing changes.
func TestUnavailableWithoutIsolation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "h")
	s := New(Config{Dir: dir, Rootfs: "", Bx: "/x/bx"})
	v := s.View()
	// (xbin Agent's row first: part of xbin, whatever the store is — xbind_test.go)
	if v.Available || !strings.Contains(v.Reason, "need isolation") || len(v.Harnesses) != 5 || v.Harnesses[0].PartOf != PartOfXbin || v.Harnesses[1].Active.Source != "builtin" {
		t.Fatalf("%+v", v)
	}
	if m := s.Mount(""); m.Has() || m.PATH() != sandbox.RootfsPATH {
		t.Fatalf("mount %+v", m)
	}
	if s.NewHold("") != nil || s.Version("claude") != "" || s.Alerts() != nil {
		t.Fatal("not zero")
	}
	if err := s.Update("claude"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := s.Use("claude", "builtin"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("made its directory without isolation")
	}
	s.Start()
	s.Close()
	var nilSvc *Service
	if nilSvc.Mount("").Has() || nilSvc.View().Available || nilSvc.Version("claude") != "" {
		t.Fatal("nil service")
	}
	if s := New(Config{Dir: dir, Rootfs: "/r", Isolated: true}); s.Available() || !strings.Contains(s.View().Reason, "bx") {
		t.Fatalf("no bx: %q", s.View().Reason)
	}
}

// "Use built-in" and "Use previous": one click, no download.
func TestUse(t *testing.T) {
	r := newRig(t)
	r.start()
	r.update("fake")
	r1 := r.harness("fake").Active.Release
	r.advance(time.Second)
	r.setVersion("1.2.4")
	r.update("fake")
	r2 := r.harness("fake").Active.Release
	if r1 == r2 {
		t.Fatal("one id for two releases")
	}
	h := r.harness("fake")
	if len(h.Releases) != 2 || h.Releases[0].ID != r2 || !h.Releases[0].Active || h.Releases[1].ID != r1 || !h.Releases[1].Previous || h.Releases[1].RetiredAt == "" {
		t.Fatalf("%+v", h.Releases)
	}
	if err := r.s.Use("fake", "builtin"); err != nil {
		t.Fatal(err)
	}
	if h := r.harness("fake"); h.Active.Source != "builtin" || h.Active.Packages[0].Version != "" || r.s.Mount("").Prefix != "" {
		t.Fatalf("builtin: %+v", h)
	}
	if err := r.s.Use("fake", r1); err != nil {
		t.Fatal(err)
	}
	if h := r.harness("fake"); h.Active.Release != r1 || r.s.Version("fake") != "1.2.3" {
		t.Fatalf("previous: %+v", h)
	}
	for _, c := range []struct {
		id, rel string
		want    error
	}{{"fake", "r1", ErrNoRelease}, {"fake", "../x", ErrNoRelease}, {"nope", "builtin", ErrUnknown}} {
		if err := r.s.Use(c.id, c.rel); !errors.Is(err, c.want) {
			t.Errorf("use %s %s: %v", c.id, c.rel, err)
		}
	}
	if err := r.s.Update("nope"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	// while an install runs: another is 409, and so is a switch of that harness
	block := make(chan struct{})
	r.onCheck = func() { <-block }
	r.setVersion("1.2.5")
	if err := r.s.Update("fake"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("verifying", func() bool { return r.harness("fake").State == "verifying" })
	if v := r.s.View(); v.Busy != "fake" {
		t.Fatalf("busy %q", v.Busy)
	}
	if err := r.s.Update("fake"); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if err := r.s.Use("fake", "builtin"); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	close(block)
	r.idle()
}

// GC: the active release and the one before it stay; another goes once
// retired for 72 hours and held by no live sandbox.
func TestGC(t *testing.T) {
	r := newRig(t)
	r.start()
	r.update("fake")
	r1 := r.harness("fake").Active.Release
	held := r.s.Mount("") // a session started on r1
	hold := r.s.NewHold("")
	_ = hold.Prefix() // a tile sandbox started on r1
	for _, v := range []string{"1.2.4", "1.2.5"} {
		r.advance(time.Second)
		r.setVersion(v)
		r.update("fake")
	}
	r3 := r.harness("fake").Active.Release
	if got := r.releases("fake"); len(got) != 3 {
		t.Fatalf("store: %v", got)
	}
	r.s.collect(t.Context())
	if got := r.releases("fake"); len(got) != 3 {
		t.Fatalf("taken before 72 h: %v", got)
	}
	r.advance(retireKeep + time.Minute)
	r.s.collect(t.Context())
	if got := r.releases("fake"); len(got) != 3 {
		t.Fatalf("taken while held: %v", got)
	}
	held.Release()
	held.Release() // twice: no harm
	r.s.collect(t.Context())
	if got := r.releases("fake"); len(got) != 3 {
		t.Fatalf("taken while the tile sandbox holds it: %v", got)
	}
	hold.Release()
	r.s.collect(t.Context())
	got := r.releases("fake")
	if len(got) != 2 || slices.Contains(got, r1) || !slices.Contains(got, r3) {
		t.Fatalf("after: %v (r1 %s)", got, r1)
	}
	if h := r.harness("fake"); len(h.Releases) != 2 {
		t.Fatalf("state: %+v", h.Releases)
	}
	// a hold taken after the end of its sandbox holds nothing
	hold.Prefix()
	r.s.mu.Lock()
	n := len(r.s.holds.n)
	r.s.mu.Unlock()
	if n != 0 {
		t.Fatalf("holds %v", r.s.holds.n)
	}
}

// The loop: with auto-update off it sends nothing on its own schedule;
// on, it checks when due (now, then a day after) and installs.
func TestLoop(t *testing.T) {
	r := newRig(t)
	r.start()
	r.s.Kick()
	time.Sleep(50 * time.Millisecond)
	if v := r.s.View(); v.CheckedAt != "" || len(r.runs) != 0 {
		t.Fatalf("auto-update off checked: %+v", v)
	}
	r.setAuto(true)
	r.s.Kick() // never checked: due now
	r.waitFor("the auto-update", func() bool { return r.harness("fake").Active.Source == "managed" })
	if v := r.s.View(); v.CheckedAt != stamp(r.clock().Unix()) {
		t.Fatalf("checkedAt %q", v.CheckedAt)
	}
	select {
	case d := <-r.timers:
		if d != dailyCheck {
			t.Fatalf("next check in %v", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop didn't park")
	}
	// a day later the timer fires: checked again
	r.advance(dailyCheck)
	r.setVersion("1.2.4")
	r.fire <- r.clock()
	r.waitFor("the second auto-update", func() bool { return r.s.Version("fake") == "1.2.4" })
}

// An admin opening the section checks again past 6 hours, not before.
func TestOpenedChecksWhenStale(t *testing.T) {
	r := newRig(t)
	r.start()
	r.s.Opened()
	r.waitFor("the first check", func() bool { return r.s.View().CheckedAt != "" })
	first := r.s.View().CheckedAt
	r.advance(staleCheck - time.Minute)
	r.s.Opened()
	time.Sleep(30 * time.Millisecond)
	if r.s.View().CheckedAt != first {
		t.Fatal("checked within 6 h")
	}
	r.advance(2 * time.Minute)
	r.s.Opened()
	r.waitFor("the second check", func() bool { return r.s.View().CheckedAt != first })
	if h := r.harness("fake"); !h.Update || h.Latest.Packages[0].Version != "1.2.3" {
		t.Fatalf("%+v", h)
	}
	// an unreadable latest: the error, and what was last known
	if err := os.WriteFile(filepath.Join(r.fixture, "version"), []byte("latest\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h := r.harness("fake"); !strings.Contains(h.Latest.Error, "not x.y.z") || h.Latest.Packages[0].Version != "1.2.3" {
		t.Fatalf("%+v", h.Latest)
	}
}

// The adapter a check starts must be one the release holds.
func TestCheckNeedsTheReleasesAdapter(t *testing.T) {
	r := newRig(t)
	r.providerArgv = []string{"/abs/fakeacp"}
	r.s.Close()
	r.open()
	r.start()
	r.update("fake")
	if h := r.harness("fake"); h.State != "failed" || !strings.Contains(h.Error, "runs /abs/fakeacp, which this release doesn't hold") {
		t.Fatalf("%+v", h)
	}
}

// fakeCgroup is a delegated cgroup that records its leaves.
type fakeCgroup struct {
	dir              string
	prepared, killed []string
	removed          []string
	limits           []cgroup.Limits
	oom              int64
}

func (f *fakeCgroup) Prepare(name string, l cgroup.Limits) (*os.File, string, error) {
	f.prepared, f.limits = append(f.prepared, name), append(f.limits, l)
	d, err := os.Open(f.dir)
	return d, name, err
}
func (f *fakeCgroup) Kill(name string) error     { f.killed = append(f.killed, name); return nil }
func (f *fakeCgroup) Remove(name string)         { f.removed = append(f.removed, name) }
func (f *fakeCgroup) OOMKills(name string) int64 { return f.oom }

// An install runs in a capped leaf of its own where xbind's cgroup is
// delegated (memory.max, no memory.high), the leaf gone after; one the
// kernel ended at the cap says so.
func TestInstallMemoryCap(t *testing.T) {
	r := newRig(t)
	cg := &fakeCgroup{dir: t.TempDir()}
	r.s.SetCgroup(cg)
	r.start()
	r.update("fake")
	rel := r.harness("fake").Active.Release
	inst := r.runsWith(dirScript)
	if len(cg.prepared) != 1 || cg.prepared[0] != "harness-fake-"+rel || cg.limits[0].MemMax != installMem || cg.limits[0].MemHigh != -1 ||
		cg.limits[0].PidsMax != installPids || len(inst) != 1 || inst[0].Cgroup == nil {
		t.Fatalf("the cap: %+v %+v (cmd cgroup %v)", cg.prepared, cg.limits, len(inst) == 1 && inst[0].Cgroup != nil)
	}
	if len(cg.killed) != 1 || len(cg.removed) != 1 {
		t.Fatalf("the leaf after: killed %v removed %v", cg.killed, cg.removed)
	}
	if c := r.runsWith("__harness-probe"); len(c) != 1 || c[0].Cgroup != nil {
		t.Fatal("the check ran in the install's leaf")
	}
	cg.oom = 1
	r.installErr = &confine.ExitError{Code: 137}
	r.setVersion("1.2.4")
	r.update("fake")
	if h := r.harness("fake"); h.State != "failed" || !strings.Contains(h.Error, "it needed more than its 1.0 GiB of memory") {
		t.Fatalf("an install ended at the cap: %+v", h)
	}
}
