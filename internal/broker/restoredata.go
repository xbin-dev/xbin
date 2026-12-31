package broker

// restoredata.go: main's data while a backup of the whole tile is restored
// (POST /restore, enabling an offloaded tile). It is merged into what is there,
// file by file and value by value, which can take minutes and can be cut short:
// an xbind that is stopped in the middle leaves some of both. So it is marked as
// every other act's is (deployns.go), and goes in the order of an act
// (volumeacts.go). Without the mark nobody was told, and the next backups counted
// as whole: some nights later retention deleted the one that was.

import (
	"cmp"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/util"
)

// comingBack is main's data of a tile during such a restore. nil: the archive
// has none.
type comingBack struct {
	b     *Broker
	id    nsID
	step  string   // the member of the archive that it is at; "": nothing was written yet
	whole bool     // all of it is written
	free  []func() // in the order in which they were taken
}

// dataComesBack has main's data of comp for the restore: from here on requests are
// told to come again, and nobody new gets a volume of it.
func (b *Broker) dataComesBack(comp string) (*comingBack, error) {
	c := &comingBack{b: b, id: nsOf(comp, util.MainDeployment)}
	release, err := b.holdNS(c.id, nsRestoring)
	if err != nil {
		return nil, err
	}
	c.free = append(c.free, release)
	return c, nil
}

// alone waits until nobody else is at the data, once the tile itself is stopped:
// the scope's other tiles and the sandboxes that have it are stopped here, and an
// upload or a backup gets the time that every act gives them. With an error
// nothing was written. Otherwise the data is marked on the disk as well.
func (c *comingBack) alone() error {
	if c == nil {
		return nil
	}
	for _, tile := range c.b.claimants(c.id.scope, c.id.dep) {
		if tile != c.id.scope {
			c.b.StopBackendSafe(tile)
		}
	}
	c.b.stopScopeSandboxes(c.id.scope, "its tile's data was restored from a backup")
	release, err := c.b.gates("a restore", c.id)
	if err != nil {
		return err
	}
	c.free = append(c.free, release)
	if err := c.b.waitForVolumes("a restore", nsFolder(c.id)); err != nil {
		return err
	}
	if c.marks() {
		c.free = append(c.free, c.b.markBusy(c.id, nsRestoring, true))
	}
	return nil
}

// marks: there is a place for the data's metadata. A sealed component has none.
func (c *comingBack) marks() bool { _, err := c.b.nsDir(c.id); return err == nil }

// at notes the member that is written next.
func (c *comingBack) at(member string) {
	if c != nil && strings.HasPrefix(member, backup.DataPrefix) {
		c.step = member
	}
}

func (c *comingBack) through() {
	if c != nil {
		c.whole = true
	}
}

// end lets the data go, once the restore has nothing of it open any more, and
// notes what became of it: restored, or partial where err stopped it at one of its
// members. It answers err, and with it what to do.
func (c *comingBack) end(err error) error {
	defer c.b.wakeBackends() // the always-on ones that it stopped
	for _, free := range c.free {
		defer free()
	}
	if c.step == "" {
		return err // it is as it was
	}
	now := nowStamp(time.Now())
	set := func(m *nsMeta) {
		*m = nsMeta{State: nsRestored, From: util.MainDeployment, At: now, History: append(m.History, nsEvent{Op: "restore", At: now})}
	}
	if !c.whole {
		why := err.Error()
		set = func(m *nsMeta) {
			m.State, m.Failed, m.Step, m.Error, m.At, m.By = nsPartial, "restore", c.step, why, now, ""
			m.History = append(m.History, nsEvent{Op: "partial", At: now, Error: why})
		}
		err = fmt.Errorf("%w. Its data is half restored now: restore it again", err)
	}
	if c.marks() {
		if bad := c.b.updateNS(c.id, true, set); bad != nil {
			slog.Error("restore: what became of the data can't be recorded", "tile", c.id.scope, "err", bad)
			err = cmp.Or(err, bad)
		}
	}
	return err
}

// partialKind is the alert's kind for main's data that an act left partial.
const partialKind = "partial-data"

// notePartial keeps which of main's data that is, by m, its metadata as it was
// written or is found at the boot (sweepOne).
func (b *Broker) notePartial(id nsID, m nsMeta) {
	if !id.main() {
		return // no backend of another deployment, or of a person, starts on such data: whoever wants it is told
	}
	t := b.nsTab()
	t.mu.Lock()
	defer t.mu.Unlock()
	if delete(t.part, id); m.State == nsPartial {
		t.part[id] = true
	}
}

// partialAlerts is what admins see of it: a tile that has main alone runs on what
// is there, so nobody else says it. It goes with the act that puts it right.
func (b *Broker) partialAlerts() (out []Alert) {
	t := b.nsTab()
	t.mu.Lock()
	ids := slices.SortedFunc(maps.Keys(t.part), func(a, b nsID) int { return cmp.Compare(a.scope, b.scope) })
	t.mu.Unlock()
	for _, id := range ids {
		m, ok, err := b.readNS(id)
		if !ok || err != nil || m.State != nsPartial || !b.Reg.HasScope(id.scope) {
			continue // it was removed with its tile
		}
		why := brief(strings.ReplaceAll(cmp.Or(m.Error, "nothing is known of why"), b.Reg.Root+"/", ""))
		again := b.again(id, m)
		out = append(out, Alert{Level: "warn", Kind: partialKind, Tile: id.scope, Message: fmt.Sprintf("The data of %s isn't whole: its %s didn't come to its end (%s). %s.",
			id.scope, cmp.Or(m.Failed, "seed"), why, strings.ToUpper(again[:1])+again[1:])})
	}
	return out
}
