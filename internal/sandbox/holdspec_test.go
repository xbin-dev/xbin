package sandbox

import (
	"os"
	"strings"
	"testing"
)

// A hold's spec is one overlay over host paths or a stack, never a mix,
// and a stack's names and paths are plain.
func TestHoldSpecCheck(t *testing.T) {
	key, _ := os.Open(os.DevNull)
	defer key.Close()
	vol := func() *HoldVolume {
		return &HoldVolume{Cipher: "/ws/homes/.enc/u/vol", Bin: "/opt/xbin/bin/gocryptfs", Key: key}
	}
	own := HoldOverlay{Name: "own", Upper: "home", Work: "work"}
	for _, c := range []struct {
		name string
		spec HoldSpec
		want string // "" = fine
	}{
		{"one overlay (D245)", HoldSpec{Lower: "/h", Upper: "/l/upper", Work: "/l/work"}, ""},
		{"one overlay, fuse", HoldSpec{Lower: "/h", Upper: "/l/upper", Work: "/l/work", Fuse: "/bin/fuse-overlayfs"}, ""},
		{"overlays without a volume", HoldSpec{Lower: "/h", Upper: "/u", Work: "/w", Overlays: []HoldOverlay{own}}, "need a volume"},
		{"a stack", HoldSpec{Volume: vol(), Overlays: []HoldOverlay{own}}, ""},
		{"a stack with a copy", HoldSpec{Volume: vol(), Overlays: []HoldOverlay{own, {Name: "copy-hc_1", Lower: "home", Upper: "copies/hc_1/upper", Work: "copies/hc_1/work", Mode: 0o700}}}, ""},
		{"a stack and host paths", HoldSpec{Volume: vol(), Upper: "/u"}, "named overlays only"},
		{"a stack served by fuse-overlayfs", HoldSpec{Volume: vol(), Fuse: "/bin/fuse-overlayfs"}, "named overlays only"},
		{"a relative cipher directory", HoldSpec{Volume: &HoldVolume{Cipher: "vol", Bin: "/b", Key: key}}, "absolute"},
		{"a relative binary", HoldSpec{Volume: &HoldVolume{Cipher: "/vol", Bin: "gocryptfs", Key: key}}, "absolute"},
		{"no key", HoldSpec{Volume: &HoldVolume{Cipher: "/vol", Bin: "/b"}}, "no key"},
		{"a creating run with overlays", HoldSpec{Volume: &HoldVolume{Cipher: "/vol", Bin: "/b", Key: key, Init: true}, Overlays: []HoldOverlay{own}}, "mounts nothing"},
		{"a name twice", HoldSpec{Volume: vol(), Overlays: []HoldOverlay{own, {Name: "own", Upper: "h2", Work: "w2"}}}, "named twice"},
	} {
		err := c.spec.Check()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	for _, c := range []struct {
		o    HoldOverlay
		want string
	}{
		{HoldOverlay{Name: "", Upper: "home", Work: "work"}, "not a plain name"},
		{HoldOverlay{Name: "a/b", Upper: "home", Work: "work"}, "not a plain name"},
		{HoldOverlay{Name: "..", Upper: "home", Work: "work"}, "not a plain name"},
		{HoldOverlay{Name: ".hidden", Upper: "home", Work: "work"}, "not a plain name"},
		{HoldOverlay{Name: "a,b", Upper: "home", Work: "work"}, "not a plain name"},
		{HoldOverlay{Name: "x", Upper: "/home", Work: "work"}, "not plain paths"},
		{HoldOverlay{Name: "x", Upper: "home/../../etc", Work: "work"}, "not plain paths"},
		{HoldOverlay{Name: "x", Upper: "ho:me", Work: "work"}, "not plain paths"},
		{HoldOverlay{Name: "x", Upper: "ho,me", Work: "work"}, "not plain paths"},
		{HoldOverlay{Name: "x", Upper: "home", Work: ""}, "not plain paths"},
		{HoldOverlay{Name: "x", Upper: "home", Work: "home"}, "lie in one another"},
		{HoldOverlay{Name: "x", Upper: "home", Work: "home/work"}, "lie in one another"},
		{HoldOverlay{Name: "x", Lower: "home", Upper: "home/up", Work: "w"}, "its lower lies"},
		{HoldOverlay{Name: "x", Lower: "a/b", Upper: "a", Work: "w"}, "its lower lies"},
		{HoldOverlay{Name: "x", Upper: "home", Work: "work", Mode: 0o4755}, "mode"},
	} {
		if err := c.o.Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.o, err, c.want)
		}
	}
	if !within("a/b", "a") || within("ab", "a") || !within("a", "a") {
		t.Error("within")
	}
}

// A bind that carries a mount is a directory, whatever its Src says — for
// an encrypted home there is no host directory to look at.
func TestSubModeOfAMountBind(t *testing.T) {
	f, _ := os.Open(os.DevNull)
	defer f.Close()
	mode, err := SubMode(Bind{Src: "/nonexistent/home", Dst: "/ws/homes/u", Mount: f})
	if err != nil || !mode.IsDir() {
		t.Fatalf("mode %v, err %v", mode, err)
	}
	if _, err := SubMode(Bind{Src: "/nonexistent/home", Dst: "/ws/homes/u"}); err == nil {
		t.Fatal("a plain bind of a missing source has a mode")
	}
}
