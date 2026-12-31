package broker

// volumes.go: which volumes a version of a tile gets for its files and
// databases, and how it has them. A volume is mounted while somebody has it
// (internal/resenc), so a version has its own from before it starts until its
// last process has ended.
//
// volumesOf alone says which they are. A version's env names their folders
// (EnvFor), HoldVolumes has them mounted, and what that answers is what the
// runner binds: no version reaches a view that nobody counts as its own, and
// none waits for a volume that it doesn't get. A blob, and another tile's
// file resource, isn't among them: whoever reads one asks xbind, which has the
// volume for that request alone (blobAccess).

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/util"
)

// volumeUse is a file resource that a version of a tile has as a folder.
type volumeUse struct {
	rt   resTarget
	typ  string         // as the version declares it: filesystem or sqlite
	path string         // where its env says the folder is: main's view, in every deployment and for everybody
	ns   nsID           // whose data backs it
	k    resKeys        // the volume there
	bind runner.ResBind // what is bound at path; with Omit nothing is, and the volume isn't mounted for it

	single bool // the mode it was mounted in (resSingleTenant), once a version has it
}

// volumesOf is which volumes version v of deployment dep gets, for person
// pkey's partition ("" is the deployment's own data): those of the file
// resources of its own scope that it uses and holds. A person has their own of
// each, but for what the scope shares. The workspace's are the primary's:
// another deployment and a person's partition get none at the path. main has
// them beside another primary as well. It always had, whatever the docs said,
// and without them it would start on an empty folder of its own and say nothing.
// An error is why v can't start: there is no volume for one of them there. It
// isn't among the answers then.
func (b *Broker) volumesOf(v *registry.Component, dep, pkey string) (out []volumeUse, err error) {
	if b.resenc == nil {
		return nil, nil
	}
	for _, u := range v.Manifest.Uses {
		rt, res, ok := b.envTarget(v, dep, u.Target)
		if !ok || !backendBound(res.Type) || rt.Scope != v.Scope || !b.versionHolds(v, rt) {
			continue
		}
		path := b.fsResPath(rt.Scope, rt.Name, false)
		if path == "" || slices.ContainsFunc(out, func(o volumeUse) bool { return o.path == path }) {
			continue // a refused name: it has no path anywhere; or it is there already
		}
		use := volumeUse{rt: rt, typ: res.Type, path: path, ns: partNS(rt.Scope, dep, pkey)}
		switch {
		case rt.Scope == "":
			use.ns = nsOf("", util.MainDeployment)
			use.bind.Omit = pkey != "" || dep != util.MainDeployment && !b.isPrimary(v.Path, dep)
		case pkey != "" && sharedRes(*res):
			use.ns.pkey = ""
			use.bind.RO = res.Shared == registry.SharedRead
			use.bind.Shared = dep == util.MainDeployment // the runner asks the registry, too, before it binds main's data for a person
		}
		k, bad := b.resKeysIn(rt, use.ns.dep, use.ns.pkey)
		if bad != nil {
			err = errors.Join(err, bad)
			continue
		}
		use.k, use.bind.Src = k, b.resMount(k, false)
		out = append(out, use)
	}
	return out, err
}

// versionHolds reports whether version v holds rt, a resource it uses: by a
// grant, or by its own use where rt is of its own scope.
func (b *Broker) versionHolds(v *registry.Component, rt resTarget) bool {
	_, ok := b.versionRole(v.Path, v.CodeRoot, rt)
	return ok
}

// viewIn is view c as deployment dep's.
func (b *Broker) viewIn(c *registry.Component, dep string) *registry.Component {
	if b.viewDeployment(c) == dep {
		return c
	}
	v := *c
	v.Deployment = dep
	return &v
}

// startPartition is whose data a start of partition part reaches: a person's
// key and identity, or none for the deployment's own ("" and "global").
func (b *Broker) startPartition(part string) (pkey string, who *nsPartition, err error) {
	if part == "" || part == partGlobalKey {
		return "", nil, nil
	}
	user, ok := strings.CutPrefix(part, "user:")
	if !ok || user == "" {
		return "", nil, errors.New(part + " is no partition this xbind knows")
	}
	pkey, uid, err := b.partitionKeyOf(user)
	if err != nil {
		return "", nil, err
	}
	return pkey, &nsPartition{User: user, UID: uid}, nil
}

// HoldVolumes is the runner's hook (runner.VolumeHooks): version v of
// deployment dep has every volume it gets for partition part, mounted, until
// it lets go. Whoever has one in the other mode and was told to go
// (volumemode.go) is waited for whatever wait says.
func (b *Broker) HoldVolumes(v *registry.Component, dep, part, who string, wait time.Duration) (*runner.VolumeHold, error) {
	dep = cmp.Or(dep, util.MainDeployment)
	v = b.viewIn(v, dep)
	pkey, person, err := b.startPartition(part)
	if err != nil {
		return nil, fmt.Errorf("component %s is held: %w", v.Path, err)
	}
	uses, err := b.volumesOf(v, dep, pkey)
	if err != nil {
		return nil, fmt.Errorf("component %s is held: %w", v.Path, err)
	}
	if i := slices.IndexFunc(uses, func(u volumeUse) bool { return u.ns.pkey != "" }); i >= 0 {
		// whose the namespace is, before there is anything in it
		if err := b.notePartitionNS(uses[i].ns, *person); err != nil {
			slog.Error("partitions: whose a data namespace is can't be recorded", "tile", v.Path, "partition", part, "err", err)
			return nil, fmt.Errorf("component %s is held: its partition's data namespace can't be recorded (xbind's log says why)", v.Path)
		}
	}
	held, res, err := b.have(&volumeHolder{tile: v.Path, uses: uses}, who, wait)
	if err != nil {
		return nil, b.heldFor(v.Path, res, err)
	}
	hold := &runner.VolumeHold{Binds: remapOf(uses), Held: held}
	// Counted first, looked at after: an act that has the data by now waits
	// for this version, and one that is over may have left it partial.
	if len(held) > 0 && b.dataHeld(v, dep, pkey) {
		hold.Release()
		return nil, b.heldFor(v.Path, "", errDataHeld)
	}
	return hold, nil
}

// have has all of h's volumes mounted for who, side by side, or none: then it
// answers for which resource not, and why.
func (b *Broker) have(h *volumeHolder, who string, wait time.Duration) (held []*resenc.Held, res string, err error) {
	each, errs := make([]*resenc.Held, len(h.uses)), make([]error, len(h.uses))
	var all sync.WaitGroup
	for i := range h.uses {
		if u := &h.uses[i]; !u.bind.Omit {
			all.Go(func() { each[i], errs[i] = b.haveOne(u, who, wait) })
		}
	}
	all.Wait()
	h.held = slices.DeleteFunc(each, func(one *resenc.Held) bool { return one == nil })
	if at, err := refusalOf(errs); err != nil {
		for _, one := range h.held {
			one.Release()
		}
		return nil, h.uses[at].rt.String(), err
	}
	b.holders.add(h)
	return h.held, "", nil
}

// haveOne has u's volume mounted for who, noted as a backend's: what it is
// handed as is on record before anybody can bind it (volumetype.go).
func (b *Broker) haveOne(u *volumeUse, who string, wait time.Duration) (*resenc.Held, error) {
	u.single = b.resSingleTenant(u.rt.Scope, u.typ)
	v := resenc.Volume{Label: u.k.FSLabel, ScopeKey: u.k.DirKey, Name: u.k.Name, SingleTenant: u.single}
	admit := func() error { return b.volumeAdmits(u.ns) }
	h, err := b.resenc.Use(v, who, 0, admit)
	if in := (*resenc.InUseError)(nil); errors.As(err, &in) {
		if slices.ContainsFunc(in.By, func(by string) bool { return by != who }) {
			b.changeModes(func(o volumeUse) bool { // (its own earlier version is the runner's to stop)
				return o.k == u.k && o.single != b.resSingleTenant(u.rt.Scope, u.typ)
			})
		}
		if b.holders.leave(u.k) {
			wait = max(wait, leaveWait)
		}
		if wait > 0 {
			h, err = b.resenc.Use(v, who, wait, admit)
		}
	}
	if err != nil {
		return nil, err
	}
	if !b.recordHanded(u.k, u.rt.Scope, u.typ) {
		h.Release()
		return nil, errUnrecorded
	}
	return h, nil
}

// volumeAdmits is why a volume of namespace id isn't mounted now for anybody
// but an act on that data; nil when it is. It is asked once the volume is
// counted as somebody's (resenc.Use), and what it looks at is set before an
// act waits for those: one of the two always sees the other.
func (b *Broker) volumeAdmits(id nsID) error {
	switch down := b.volumesDown(); {
	case down != "":
		return errDown(down)
	case b.scopeHeldForDelete(id.scope):
		return errScopeHeldForDelete
	case !b.Reg.HasScope(id.scope):
		return errScopeGone // asked from a view taken before its tile went
	}
	if act := b.busyAct(id); act != "" {
		return nsBusy(id.dep, act)
	}
	return nil
}

// volumesDown is why no volume can be mounted now, whichever; "" when they can.
func (b *Broker) volumesDown() string {
	switch {
	case b.resenc == nil || !b.resenc.Available():
		return "gocryptfs isn't available (make build, or XBIN_GOCRYPTFS)"
	case b.barrier == nil || !b.barrier.Initialized():
		return "the vault isn't set up"
	case b.barrier.Sealed():
		return "the vault is sealed"
	}
	return ""
}

// errDown is volumesDown's word as an error.
type errDown string

func (e errDown) Error() string { return string(e) }

// Why a volume isn't had, beside what resenc and volumeAdmits say.
var (
	errDataHeld   = errors.New("a data operation on its deployment's data namespace is under way or didn't finish")
	errUnrecorded = errors.New("what its volume is handed out as can't be recorded (xbind's log says why)")
)

// refusalOf is why somebody doesn't get his volumes, whose answers are errs,
// and for which of them: nil where he got them all. One that is only mounted
// in the other mode he can have once those who have it are gone, so if nothing
// else is in his way the error is a resenc.InUseError that names all of them.
func refusalOf(errs []error) (at int, err error) {
	at, others := -1, &resenc.InUseError{OtherMode: true}
	for i, err := range errs {
		in := (*resenc.InUseError)(nil)
		if err == nil {
			continue
		} else if !errors.As(err, &in) {
			return i, err
		}
		if at < 0 {
			at = i
		}
		others.Volumes, others.By = append(others.Volumes, in.Volumes...), append(others.By, in.By...)
	}
	if at < 0 {
		return at, nil
	}
	slices.Sort(others.Volumes)
	slices.Sort(others.By)
	others.By = slices.Compact(others.By)
	return at, others
}

// heldError is why a tile's version, or its sandbox, can't have its volumes
// now, as whoever asked for it reads it.
type heldError struct {
	text string
	err  error
}

func (e *heldError) Error() string { return e.text }
func (e *heldError) Unwrap() error { return e.err }

// heldFor is err, why tile didn't get res's volume, in words for a person.
func (b *Broker) heldFor(tile, res string, err error) error {
	text := "component " + tile + " is held: "
	if !underAct(err) {
		text += "it uses the encrypted resource " + res + ", and "
	}
	return &heldError{text + b.volumeWhy(err), err}
}

// underAct reports whether an act on the data is why err says no.
func underAct(err error) bool {
	var act *deployments.Error // nsBusy's
	return errors.Is(err, errDataHeld) || errors.Is(err, resenc.ErrAct) || errors.As(err, &act)
}

// volumeWhy is err, why a volume can't be had, in words for a person. What
// gocryptfs said names folders of this machine: that is for the log.
func (b *Broker) volumeWhy(err error) string {
	down := errDown(b.volumesDown())
	in := (*resenc.InUseError)(nil)
	switch {
	case underAct(err):
		return errDataHeld.Error()
	case down != "" || errors.As(err, &down):
		return string(down)
	case errors.As(err, &in):
		return "it is still mounted as it was before cap:containers was granted or revoked, for " + strings.Join(in.By, ", ")
	case errors.Is(err, resenc.ErrMountLimit):
		return resenc.ErrMountLimit.Error()
	case errors.Is(err, errScopeHeldForDelete), errors.Is(err, errScopeGone), errors.Is(err, errUnrecorded):
		return err.Error()
	case errors.Is(err, resenc.ErrClosed):
		return "xbind is stopping"
	case errors.Is(err, resenc.ErrMeanwhile):
		return "the vault was sealed meanwhile"
	}
	return "its decrypted view isn't mounted (xbind's log says why)"
}

// volumeHolder is a backend, or a tile sandbox, and the volumes it has.
type volumeHolder struct {
	tile    string
	sandbox bool
	uses    []volumeUse
	held    []*resenc.Held
	leaves  bool // it was told to go (changeModes)
}

// volumeHolders are the backends and tile sandboxes that have volumes: whom a
// change of mode concerns (volumemode.go).
type volumeHolders struct {
	mu  sync.Mutex
	all []*volumeHolder
}

func (t *volumeHolders) add(h *volumeHolder) {
	if len(h.held) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.all = append(t.nowLocked(), h)
}

// now are those who haven't let go.
func (t *volumeHolders) now() []*volumeHolder {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.nowLocked())
}

func (t *volumeHolders) nowLocked() []*volumeHolder {
	t.all = slices.DeleteFunc(t.all, func(h *volumeHolder) bool {
		return !slices.ContainsFunc(h.held, func(one *resenc.Held) bool { return !one.Over() })
	})
	return t.all
}

// leaveWait is how long whoever was told to go is waited for.
const leaveWait = 10 * time.Second

// leave reports whether all those who have k's volume were told to go.
func (t *volumeHolders) leave(k resKeys) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	some := false
	for _, h := range t.nowLocked() {
		if slices.ContainsFunc(h.uses, func(u volumeUse) bool { return !u.bind.Omit && u.k == k }) {
			if !h.leaves {
				return false
			}
			some = true
		}
	}
	return some
}

// toGo marks h as told to go; false where it was already.
func (t *volumeHolders) toGo(h *volumeHolder) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := h.leaves
	h.leaves = true
	return !was
}
