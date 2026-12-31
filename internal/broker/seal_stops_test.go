package broker

import (
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
	"github.com/xbin-dev/xbin/internal/util"
)

// A seal stops the backends that have files all at once. One may take five
// seconds to end, and one that the kernel doesn't let go some more: a workspace
// with fifty of them waited for each after the other, while the vault was
// sealed already and their files still open.
func TestASealStopsAllAtOnce(t *testing.T) {
	b, _ := newNSBroker(t)
	b.resenc, _ = resenctest.New(t, b.Reg.Root, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	nsWrite(t, b.Reg.Root, map[string]string{
		"apps/one/scope.json": `{"resources":{"db":{"type":"sqlite"}}}`, "apps/one/xbin.json": `{"runtime":"go","uses":[{"target":"res:apps/one/db","role":"writer"}]}`,
		"apps/two/scope.json": `{"resources":{"db":{"type":"sqlite"}}}`, "apps/two/xbin.json": `{"runtime":"go","uses":[{"target":"res:apps/two/db","role":"writer"}]}`,
	})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	one, two := make(chan struct{}), make(chan struct{})
	meet := map[string][2]chan struct{}{"apps/one": {one, two}, "apps/two": {two, one}}
	b.StopBackend = func(tile string) {
		m, ok := meet[tile]
		if !ok {
			return
		}
		close(m[0])
		select {
		case <-m[1]:
		case <-time.After(5 * time.Second):
			t.Errorf("while %s ends, the other one isn't stopped yet", tile)
		}
	}
	if err := b.SealResources(); err != nil {
		t.Fatal(err)
	}
	if !closedNow(one) || !closedNow(two) {
		t.Error("one of them wasn't stopped")
	}
}

func closedNow(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// One that doesn't end, for its start waits for a drive that hangs, doesn't keep
// everybody's files readable: they are taken from it.
func TestASealWaitsForNoStuckStop(t *testing.T) {
	defer func(d time.Duration) { sealStops = d }(sealStops)
	sealStops = 20 * time.Millisecond
	f := newActFx(t)
	h := f.has("a backend that doesn't end", util.MainDeployment, "files")
	defer h.Release()
	never := make(chan struct{})
	defer close(never)
	f.b.StopBackend = func(string) { <-never }
	f.b.SetTileSandboxes(&fakeTileSbx{})
	f.b.barrier.Seal()
	sealed := make(chan error, 1)
	go func() { sealed <- f.b.SealResources() }()
	select {
	case err := <-sealed:
		if err != nil || f.b.OpenVolumes() != 0 {
			t.Errorf("the seal: %v, and %d volumes are mounted", err, f.b.OpenVolumes())
		}
	case <-time.After(time.Minute):
		t.Fatal("the seal waits for it")
	}
}
