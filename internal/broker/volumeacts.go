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
// The gate comes before the volumes (haveData), for a write by the API takes
// them in that order too. Who has either and only waits for somebody else, a client or an
// archiver, is cut off after a while (cutoff.go).

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// actWait is how long an act waits for who has a volume, or writes. Those that
// are the act's to stop have ended by then: this is for a download that is nearly
// through.
var actWait = 10 * time.Second

// aSweep is the act of a sweep. It waits for nobody and cuts nobody off: it
// comes again, and the loop that reads saves stands still while it runs.
const aSweep = "the removal of data that nobody claims"

// patience is how long act waits for who is in its way, and whether he is cut
// off then.
func patience(act string) (wait time.Duration, cuts bool) {
	if act == aSweep {
		return 0, false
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
	used := (*resenc.InUseError)(nil)
	for late := time.Now().Add(cutWait); cuts && errors.As(err, &used) && time.Now().Before(late) && b.cutUsers(act, used, folders); {
		end, err = b.resenc.Exclude(folders, act, min(time.Second, time.Until(late))) // (and once more: somebody may have come in between)
	}
	if err == nil {
		return end, nil
	}
	why := b.hostErr(err).Error()
	if errors.As(err, &used) {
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
// one of them, and who wants to write from now on is refused by the act's flag,
// or waits. All of them, or none.
func (b *Broker) gates(act string, ids ...nsID) (release func(), err error) {
	defer b.nsTab().shut(ids)()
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

// nsFolder is the folder of all of id's volumes, as an act names it; "": it can
// have none.
func nsFolder(id nsID) string {
	k, err := nsKeysFor(id.scope, id.dep, id.pkey)
	if err != nil {
		return ""
	}
	return cmp.Or(k.NS, k.DirKey)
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

// haveData has the data of ids for act until done: no write to it by the API is
// under way (gates), and nobody has one of the volumes in folders. Who only wants
// to know that nobody is at it lets go at once: whoever comes afterwards is kept
// away by the act's flag.
func (b *Broker) haveData(act string, ids []nsID, folders ...string) (done func(), err error) {
	written, err := b.gates(act, ids...)
	if err != nil {
		return nil, err
	}
	volumes, err := b.excludeVolumes(act, folders...)
	if err != nil {
		written()
		return nil, err
	}
	return func() { volumes(); written() }, nil
}

// actVolume has k's volume, a resource of scope declared as typ, mounted for
// who, an act of xbind's own ("a backup"), until it is let go. A view that is
// up is taken in the mode it is in. fresh: scope may not be registered yet
// (scopeRefuses).
func (b *Broker) actVolume(who string, k resKeys, scope, typ string, fresh bool) (*resenc.Held, error) {
	if b.resenc == nil {
		return nil, resenc.ErrNoGocryptfs
	}
	v := resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, SingleTenant: b.resSingleTenant(scope, typ), AsMounted: true}
	return b.resenc.Use(v, who, 0, func() error { return b.scopeRefuses(scope, fresh) })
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
		err := errors.Join(os.RemoveAll(b.resenc.CipherDir(k.DirKey, k.Name)), b.removePlain(k.volume()))
		if err == nil { // the volume is gone: its record too (volumetype.go)
			err = b.forgetVolumeType(k)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// removePlain removes what lies unencrypted of the volumes in folder, for an act
// that has them for itself: in their views' folders, which are down, and what was
// moved aside from there before (resenc.LeftPath).
func (b *Broker) removePlain(folder string) error {
	return errors.Join(os.RemoveAll(filepath.Join(b.Reg.Root, ".xbin", "resenc", filepath.FromSlash(folder))), os.RemoveAll(resenc.LeftPath(b.Reg.Root, folder)))
}

// stopScopeSandboxes stops, state kept, the tile sandboxes that have a
// resource of scope mounted, before an act has main's data for itself: a
// sandbox gets main's volumes only. why is what their tiles are told.
func (b *Broker) stopScopeSandboxes(scope, why string) {
	b.stopMountedSandboxes(func(s string) bool { return s == scope }, why+": stopped, state kept")
}

// volumeNS is whose data the volume with directory key dirKey is; ok is false
// where that can't be told, and it may be a person's.
func (b *Broker) volumeNS(dirKey string) (id nsID, ok bool) {
	if scope, dep, pkey, ok := partitionNS(strings.TrimSuffix(dirKey, "/fs")); ok {
		return partNS(scope, dep, pkey), true
	}
	if scope, dep, ok := nsVolume(dirKey); ok {
		return nsOf(scope, dep), true
	}
	scope := b.Reg.ScopeKeyHolder(dirKey)
	return nsOf(scope, util.MainDeployment), scope != "" || dirKey == "workspace"
}

// volumeWords names a volume for people by its key: "apps/crm's db", "db of
// apps/crm's deployment dev", "db of apps/crm's user:ada partition".
func (b *Broker) volumeWords(key string) string {
	i := strings.LastIndexByte(key, '/')
	id, ok := b.volumeNS(key[:max(i, 0)])
	switch {
	case !ok:
		return key
	case id.main():
		return b.whoseData(id) + "'s " + key[i+1:]
	}
	return key[i+1:] + " of " + b.whoseData(id)
}

// whoseData names id for people.
func (b *Broker) whoseData(id nsID) string {
	switch {
	case id.scope == "":
		return "the workspace"
	case id.main():
		return id.scope
	case id.pkey == "":
		return deploymentOf(id.scope, id.dep)
	case id.dep != util.MainDeployment:
		return b.partitionNSLabel(id) + " in deployment " + id.dep
	}
	return b.partitionNSLabel(id)
}

// deploymentOf names a tile's deployment for people.
func deploymentOf(tile, dep string) string { return tile + "'s deployment " + dep }

// alert is a, about id's data.
func (id nsID) alert(a Alert) Alert {
	if a.Tile = id.scope; id.dep != util.MainDeployment {
		a.Deployment = id.dep
	}
	return a
}

// inWorkspace is an error whose words name paths from the workspace's root on,
// not where that lies on the server.
type inWorkspace struct {
	error
	root string
}

func (e inWorkspace) Error() string { return strings.ReplaceAll(e.error.Error(), e.root+"/", "") }
func (e inWorkspace) Unwrap() error { return e.error }

func (b *Broker) hostErr(err error) error { return inWorkspace{err, b.Reg.Root} }
