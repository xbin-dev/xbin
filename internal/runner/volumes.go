package runner

// volumes.go: a version of a backend has its volumes for as long as it runs.
//
// STAND-IN: the two types are step0/vol-run's, word for word, and what uses
// them here (startFor) is only for the time until that is merged. Its
// internal/runner takes the place of all of it.

import (
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// VolumeHold is what one version of a backend has of its tile's file
// resources. nil is a version without any.
type VolumeHold struct {
	// Binds says what is behind each folder that the version's env names, by
	// that folder: a filesystem's own value, or the folder of a sqlite file.
	// Every deployment and every person is told the same folder, and has a
	// volume of their own behind it. A resource that is left out has an entry
	// as well (ResBind.Omit).
	Binds map[string]ResBind
	// Held are the volumes behind them, mounted. A bind of anything else is
	// refused.
	Held []*resenc.Held
}

// Release lets the volumes go. Once is enough, more do no harm.
func (h *VolumeHold) Release() {
	if h != nil {
		for _, v := range h.Held {
			v.Release()
		}
	}
}

// Err says why a volume isn't there any more; nil while all are.
func (h *VolumeHold) Err() error {
	if h != nil {
		for _, v := range h.Held {
			if err := v.Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

// VolumeHooks are installed by the data plane.
type VolumeHooks struct {
	// HoldVolumes has the volumes of the file resources that a version of view
	// v gets, deployment dep's or those of partition part, mounted for who
	// until the answer is released. It is called with none of the runner's
	// locks held, and may take a while: each mount takes its time and its turn.
	//
	// Where a view is up in the mode that v doesn't want and somebody has it,
	// that is waited for, for wait at most. If nothing else is in the way
	// then, the error wraps one resenc.InUseError that names everybody.
	//
	// The error is for people and complete: "component apps/x is held: it uses
	// the encrypted resource …, and …". It leaves nothing held. nil: no version
	// has a file resource, and one whose env names one doesn't start.
	HoldVolumes func(v *registry.Component, dep, part, who string, wait time.Duration) (*VolumeHold, error)
}

// holder names a version among those who have a volume, for whoever waits for
// it or is refused: apps/x, apps/x (dev), apps/x of ada.
func holder(c *registry.Component, dep string) string {
	who := c.Path
	if dep != util.MainDeployment {
		who += " (" + dep + ")"
	}
	if person, ok := strings.CutPrefix(c.Partition, "user:"); ok {
		who += " of " + person
	}
	return who
}
