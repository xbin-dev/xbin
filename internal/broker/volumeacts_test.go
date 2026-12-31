package broker

import (
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// quickActs has acts wait for who has a volume for a moment only.
func quickActs(t *testing.T) {
	t.Helper()
	was := actWait
	actWait = 20 * time.Millisecond
	t.Cleanup(func() { actWait = was })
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
