package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// olderBase makes a kept older image beside the rig's current one —
// <rootfs>-<version>, a base-version stamp and, when manifest isn't "", its
// harness manifest — as an install upgrade preserves it.
func (r *rig) olderBase(version, manifest string) string {
	r.t.Helper()
	dir := r.rootfs + "-" + version
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "xbin-base-version"), []byte(version+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(dir, ManifestPath), []byte(manifest), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	return dir
}

// covers D339 (amended) — the rule per base: a launch runs the active
// release unless its own base carries it at least as new; a base without a
// manifest carries nothing; each base's manifest is read once.
func TestPerBaseRule(t *testing.T) {
	r := newRig(t)
	r.start()
	r.update("fake") // release 1.2.3, current base without a manifest
	rel := r.harness("fake").Active.Release
	bin := MountPoint + "/fake/" + rel + "/bin"
	same := r.olderBase("same", "fakeacp 1.2.3\n")
	newer := r.olderBase("newer", "fakeacp 1.3.0\n")
	older := r.olderBase("older", "fakeacp 1.2.2\n")
	bare := r.olderBase("bare", "")
	pre := r.olderBase("pre", "fakeacp 1.2.3-rc.1\n") // a pre-release is older than its release
	for base, want := range map[string]string{"": bin, r.rootfs: bin, same: "", newer: "", older: bin, bare: bin, pre: bin, "/no/such/base": bin} {
		m := r.s.Mount(base)
		if m.Prefix != want || !m.Has() {
			t.Errorf("base %q: prefix %q, want %q", base, m.Prefix, want)
		}
		if want == "" && m.PATH() != sandbox.RootfsPATH {
			t.Errorf("base %q: PATH %q", base, m.PATH())
		}
		m.Release()
		h := r.s.NewHold(base)
		if got := h.Prefix(); got != want {
			t.Errorf("hold on %q: %q, want %q", base, got, want)
		}
		h.Release()
	}
	// a base's manifest is read once: a change on disk (which never happens to an image) isn't seen
	if err := os.WriteFile(filepath.Join(older, ManifestPath), []byte("fakeacp 9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m := r.s.Mount(older); m.Prefix != bin {
		t.Errorf("the manifest was read again: %q", m.Prefix)
	} else {
		m.Release()
	}
	// nothing is held for a base that carries the release
	r.s.mu.Lock()
	n := len(r.s.holds.n)
	r.s.mu.Unlock()
	if n != 0 {
		t.Fatalf("holds left: %v", r.s.holds.n)
	}
	m := r.s.Mount(same)
	if r.s.holds.held("fake/" + rel) {
		t.Fatal("a base that carries the release holds it")
	}
	m.Release()
}

// covers D339 (amended) — retirement waits for every image in use: kept
// back while a kept older image doesn't carry the release (the view then
// says builtin for the current image), done once that image is gone.
func TestRetireWaitsForOlderImages(t *testing.T) {
	r := newRig(t)
	r.start()
	r.update("fake")
	rel := r.harness("fake").Active.Release
	// an upgrade: the current image carries 1.2.3, the old one (no manifest) is kept for a pinned sandbox
	old := r.olderBase("b1", "")
	r.setBase("b2", "fakeacp 1.2.3\n")
	r.restart()
	h := r.harness("fake")
	if h.Active.Source != "builtin" || h.Active.Packages[0].Version != "1.2.3" || len(h.Releases) != 1 || !h.Releases[0].Active {
		t.Fatalf("kept back: %+v", h)
	}
	r.s.mu.Lock()
	active := r.s.st.get("fake").Active
	r.s.mu.Unlock()
	if active != rel {
		t.Fatalf("retired while an older image needs it: %q", active)
	}
	if m := r.s.Mount(old); m.Prefix != MountPoint+"/fake/"+rel+"/bin" {
		t.Fatalf("the older image's launch: %+v", m)
	}
	if m := r.s.Mount(""); m.Prefix != "" {
		t.Fatalf("the current image's launch: %+v", m)
	}
	if v := r.s.Version("fake"); v != "1.2.3" {
		t.Fatalf("version %q", v)
	}
	if h.OlderImages != 0 || h.UpdateScope != ScopeNone || h.Update {
		t.Fatalf("scope: %+v", h)
	}
	// the old image is released (nothing pins it at the next boot's GC): the release retires
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.s.mu.Lock()
	active = r.s.st.get("fake").Active
	r.s.mu.Unlock()
	if h := r.harness("fake"); active != "" || h.Active.Source != "builtin" || len(h.Releases) != 1 || !h.Releases[0].Previous || h.Releases[0].RetiredAt == "" {
		t.Fatalf("not retired once the old image went: %q %+v", active, h)
	}
	// one the current image doesn't carry stays, whatever else
	r.setVersion("1.2.4")
	r.update("fake")
	r.restart()
	if h := r.harness("fake"); h.Active.Source != "managed" || h.Active.Packages[0].Version != "1.2.4" {
		t.Fatalf("a newer release retired: %+v", h)
	}
}

// covers D339 (amended) — the view's update scopes and olderImages.
func TestUpdateScopes(t *testing.T) {
	r := newRig(t)
	r.start()
	// no latest known: no update
	if h := r.harness("fake"); h.Update || h.UpdateScope != ScopeNone || h.OlderImages != 0 {
		t.Fatalf("before a check: %+v", h)
	}
	// the current image says 1.2.0, latest 1.2.3: all
	r.setBase("b2", "fakeacp 1.2.0\n")
	r.restart()
	if err := r.s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h := r.harness("fake"); !h.Update || h.UpdateScope != ScopeAll {
		t.Fatalf("all: %+v", h)
	}
	// the current image runs the latest; an older kept image says 1.1.0: olderImages, one behind
	r.setBase("b3", "fakeacp 1.2.3\n")
	r.olderBase("b2", "fakeacp 1.1.0\n")
	r.olderBase("b1", "fakeacp 1.2.3\n") // one that carries it: not behind
	r.restart()
	h := r.harness("fake")
	if !h.Update || h.UpdateScope != ScopeOlder || h.OlderImages != 1 || h.Active.Source != "builtin" {
		t.Fatalf("olderImages: %+v", h)
	}
	// auto-update installs for the older image; the current image keeps its own
	r.setAuto(true)
	if err := r.s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.waitFor("the auto-update for the older image", func() bool {
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		return r.s.st.get("fake").Active != ""
	})
	r.idle()
	h = r.harness("fake")
	if h.Active.Source != "builtin" || h.Update || h.UpdateScope != ScopeNone || h.OlderImages != 0 || len(h.Releases) != 1 {
		t.Fatalf("after the install: %+v", h)
	}
	if m := r.s.Mount(r.rootfs + "-b2"); !strings.HasPrefix(m.Prefix, MountPoint+"/fake/") {
		t.Fatalf("the older image doesn't get the release: %+v", m)
	}
	if m := r.s.Mount(""); m.Prefix != "" {
		t.Fatalf("the current image gets the release it carries: %+v", m)
	}
	// an admin's Update when every image runs it: nothing installed
	n := len(r.runsWith(dirScript))
	r.update("fake")
	if len(r.runsWith(dirScript)) != n {
		t.Fatal("an update installed what every image runs")
	}
}

// covers D339 (amended) — auto-update installs only what the workspace
// shows; a harness switched off is checked, and an admin's Update still
// installs it.
func TestAutoUpdateOnlyShown(t *testing.T) {
	r := newRig(t)
	r.s.shown = func(string) bool { return false }
	r.start()
	if err := r.s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	// the automatic install itself, to its end: with auto-update on, Check
	// starts it in the background, and "no install runs" is true before it
	// has looked as well
	r.setAuto(true)
	r.s.autoInstall(t.Context())
	if h := r.harness("fake"); h.Shown || !h.Update || h.Active.Source != "builtin" || len(r.runsWith(dirScript)) != 0 {
		t.Fatalf("auto-update installed a harness the workspace doesn't show: %+v", h)
	}
	r.update("fake")
	if h := r.harness("fake"); h.Active.Source != "managed" {
		t.Fatalf("an admin's Update: %+v", h)
	}
}
