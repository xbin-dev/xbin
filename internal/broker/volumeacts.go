package broker

// volumeacts.go: xbind's own work on a tile's volumes. An act that removes,
// moves or copies their ciphertext has them for itself (excludeVolumes); one
// that reads or writes what is in them uses them like a backend does
// (actVolume). resenc's package comment says why there are these two.
//
// An act that needs volumes for itself goes in this order, and each step is
// there for the one after it:
//
//	flag    holdNS, holdScopeForDelete: who comes from here on is refused
//	stop    the backends and the sandboxes that are its to stop
//	gate    the namespace's write gate: no write by the API is under way
//	exclude nobody has the volumes, or the act ends here, with nothing touched
//	work    on the ciphertext, then on the records of the volumes' types
//
// The gate comes before the volumes, for a write by the API takes them in that
// order too. Who has either and only waits for somebody else, a client or an
// archiver, is cut off after a while (cutoff.go).

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/resenc"
)

// actWait is how long an act waits for who has a volume, or writes. Those that
// are the act's to stop have ended by then: this is for a download that is nearly
// through.
var actWait = 10 * time.Second

// Two acts that cut nobody off. A sweep doesn't even wait: it comes again, and
// the loop that reads saves stands still while it runs. An online seed takes
// nothing from the primary's people, not for a copy that can be asked for again.
const (
	aSweep       = "the removal of data that nobody claims"
	anOnlineSeed = "an online seed"
)

// patience is how long act waits for who is in its way, and whether he is cut
// off then.
func patience(act string) (wait time.Duration, cuts bool) {
	switch act {
	case aSweep:
		return 0, false
	case anOnlineSeed:
		return 6 * actWait, false
	}
	return actWait, true
}

// volume is k's volume as resenc names it: its place in both trees.
func (k resKeys) volume() string { return k.DirKey + "/" + k.Name }

// excludeVolumes has the volumes in folders (keys under data/resources-enc
// and .xbin/resenc: a volume's, a namespace's, a scope's) for act until done.
// While somebody has one of them it is a 409 that names him, and nothing was
// touched. act is what others are told who want one meanwhile: "a reset".
func (b *Broker) excludeVolumes(act string, folders ...string) (done func(), err error) {
	if b.resenc == nil || len(folders) == 0 {
		return func() {}, nil
	}
	wait, cuts := patience(act)
	end, err := b.resenc.Exclude(folders, act, wait)
	if used := (*resenc.InUseError)(nil); cuts && errors.As(err, &used) && b.cutUsers(act, used, folders) {
		end, err = b.resenc.Exclude(folders, act, cutWait)
	}
	if err == nil {
		return sync.OnceFunc(func() { end(); remountMain(b) }), nil
	}
	remountMain(b)
	why := b.hostErr(err).Error()
	if used := (*resenc.InUseError)(nil); errors.As(err, &used) {
		is := "is"
		if len(used.Volumes) > 1 {
			is = "are"
		}
		for i, key := range used.Volumes {
			used.Volumes[i] = b.volumeWords(key)
		}
		why = fmt.Sprintf("%s %s in use by %s, so nothing was changed. Stop it, or try again when it is done", strings.Join(used.Volumes, ", "), is, strings.Join(used.By, ", "))
	}
	return nil, nsErr(http.StatusConflict, deployments.KindState, why)
}

// gates has the write gates of ids for act: no write by the API is under way in
// one of them, and who wants to write from now on is refused by the act's flag.
// All of them, or none.
func (b *Broker) gates(act string, ids ...nsID) (release func(), err error) {
	var held []*sync.RWMutex
	release = func() {
		for _, g := range held {
			g.Unlock()
		}
	}
	left := slices.Clone(ids)
	wait, cuts := patience(act)
	for end := time.Now().Add(wait); ; time.Sleep(10 * time.Millisecond) {
		left = slices.DeleteFunc(left, func(id nsID) bool {
			g := b.nsTab().gate(id)
			if !g.TryLock() {
				return false
			}
			held = append(held, g)
			return true
		})
		switch late := !time.Now().Before(end); {
		case len(left) == 0:
			return release, nil
		case late && cuts:
			b.cutOff(act, func(id nsID, who string) bool { return who == anUpload && slices.Contains(left, id) })
			cuts, end = false, time.Now().Add(cutWait)
		case late:
			release()
			return nil, nsErr(http.StatusConflict, deployments.KindState, "somebody is still writing to the data of "+b.whoseData(left[0])+", so nothing was changed. Try again when it is done")
		}
	}
}

// waitForVolumes waits until nobody has the volumes in folders: they are
// excluded for a moment. Whoever comes afterwards is kept away by the act's
// flag.
func (b *Broker) waitForVolumes(act string, folders ...string) error {
	done, err := b.excludeVolumes(act, folders...)
	if err == nil {
		done()
	}
	return err
}

// remountMain has main's volumes mounted again after an act that took them
// down. FOR THE TIME IN BETWEEN: a start of main's still refuses a volume that
// isn't mounted (fsReady). It goes, with its two calls above, once a start
// mounts what it uses. (A variable: tests of what an act leaves switch it off.)
var remountMain = (*Broker).MountEncrypted

// actVolume has k's volume, a resource of scope declared as typ, mounted for
// who, an act of xbind's own ("a backup"), until it is let go. A view that is
// up is taken in the mode it is in. fresh: scope may not be registered yet
// (actVolumeGate), for a restore of the tile that roots it.
func (b *Broker) actVolume(who string, k resKeys, scope, typ string, fresh bool) (*resenc.Held, error) {
	if b.resenc == nil {
		return nil, resenc.ErrNoGocryptfs
	}
	v := resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, SingleTenant: b.resSingleTenant(scope, typ), AsMounted: true}
	return b.resenc.Use(v, who, 0, func() error {
		done, err := b.volumeGateFor(scope, fresh) // a look is enough: a delete sets its flag, then waits for who was counted before
		done()
		return err
	})
}

// openTop opens the top folder of a view that is had, for a walk of it.
func openTop(h *resenc.Held) (*os.File, error) {
	root, err := h.Root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(".")
}

// removeVolumes removes the volumes of keys: ciphertext, mount point and what
// is known of their types. act has them for itself meanwhile: all of them, or
// none is touched.
func (b *Broker) removeVolumes(act string, keys []resKeys) error {
	var folders []string
	for _, k := range keys {
		folders = append(folders, k.volume())
	}
	done, err := b.excludeVolumes(act, folders...)
	if err != nil {
		return err
	}
	defer done()
	var errs []error
	for _, k := range keys {
		err := errors.Join(os.RemoveAll(b.resenc.CipherDir(k.DirKey, k.Name)), os.RemoveAll(b.resenc.MountDir(k.DirKey, k.Name)))
		if err == nil { // the volume is gone: its record too (volumetype.go)
			err = b.forgetVolumeType(k)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// stopScopeSandboxes stops, state kept, the tile sandboxes that have a
// resource of scope mounted, before an act has main's data for itself: a
// sandbox gets main's volumes only. why is what their tiles are told.
func (b *Broker) stopScopeSandboxes(scope, why string) {
	b.stopMountedSandboxes(func(s string) bool { return s == scope }, why+": stopped, state kept")
}

// volumeWords names a volume for people by its key: "apps/crm's db", "db of
// apps/crm's deployment dev", "db of apps/crm's user:ada partition".
func (b *Broker) volumeWords(key string) string {
	i := strings.LastIndexByte(key, '/')
	dirKey, name := key[:max(i, 0)], key[i+1:]
	if scope, dep, pkey, ok := partitionNS(strings.TrimSuffix(dirKey, "/fs")); ok {
		return name + " of " + b.partitionNSLabel(partNS(scope, dep, pkey))
	}
	if scope, dep, ok := nsVolume(dirKey); ok {
		return name + " of " + deploymentOf(scope, dep)
	}
	if scope := b.Reg.ScopeKeyHolder(dirKey); scope != "" {
		return scope + "'s " + name
	}
	return key
}

// deploymentOf names a tile's deployment for people.
func deploymentOf(tile, dep string) string { return tile + "'s deployment " + dep }

// inWorkspace is an error whose words name paths from the workspace's root on,
// not where that lies on the server.
type inWorkspace struct {
	error
	root string
}

func (e inWorkspace) Error() string { return strings.ReplaceAll(e.error.Error(), e.root+"/", "") }
func (e inWorkspace) Unwrap() error { return e.error }

func (b *Broker) hostErr(err error) error { return inWorkspace{err, b.Reg.Root} }
