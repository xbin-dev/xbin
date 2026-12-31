package tilesbx

// standin.go: STAND-IN until step0/vol-run is merged, whose internal/tilesbx
// takes the place of this. A start has the volumes of its resource mounts
// until its processes are gone.

import (
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

type standInHolder interface {
	HoldMount(tile, res, who string, wait time.Duration) (*resenc.Held, error)
}

func (m *Manager) standInHold(k Key, d *Def) (release func(), err error) {
	h, ok := m.deps.Mounts.(standInHolder)
	if !ok {
		return func() {}, nil
	}
	var held []*resenc.Held
	release = sync.OnceFunc(func() {
		for _, one := range held {
			one.Release()
		}
	})
	for _, mt := range d.Mounts {
		if mt.Res == "" {
			continue
		}
		if ms, err := m.ResourceMount(k, mt.Res); err != nil || !ms.Ready {
			continue // binds says why
		}
		one, err := h.HoldMount(k.Tile, mt.Res, "sandbox "+d.Name+" of "+k.Tile, 10*time.Second)
		if err != nil {
			release()
			return nil, &Error{Refusal: RefUnavailable, Msg: err.Error(), RetryAfter: 5 * time.Second}
		}
		held = append(held, one)
	}
	return release, nil
}
