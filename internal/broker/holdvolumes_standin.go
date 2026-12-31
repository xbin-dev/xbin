package broker

// holdvolumes_standin.go: a STAND-IN. Which volumes a version of a backend
// or a tile sandbox gets, and when it may have them, is the broker's answer,
// and its real one is made beside this (package vol-gets of step 0). Until the
// two are joined these let a whole xbind run whose runner and tile sandboxes
// hold their volumes. Whoever joins them deletes this file, and boot's two
// lines that name it.

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/util"
)

// StandInHoldVolumes is runner.VolumeHooks' HoldVolumes: what DeploymentEnv
// and PartitionEnv bind behind c's env, had for who.
func (b *Broker) StandInHoldVolumes(c *registry.Component, dep, part, who string, wait time.Duration) (*runner.VolumeHold, error) {
	dep = cmp.Or(dep, util.MainDeployment)
	if b.viewDeployment(c) != dep {
		v := *c
		v.Deployment = dep
		c = &v
	}
	user, person := strings.CutPrefix(part, "user:")
	pkey, uid := "", ""
	if person {
		var err error
		if pkey, uid, err = b.partitionKeyOf(user); err != nil {
			return nil, fmt.Errorf("component %s is held: %w", c.Path, err)
		}
	}
	handed := map[string]bool{}
	for _, e := range b.EnvFor(c) {
		if k, v, ok := strings.Cut(e, "="); ok && strings.HasPrefix(k, "XBIN_RES_") {
			handed[v] = true
		}
	}
	h := &runner.VolumeHold{Binds: map[string]runner.ResBind{}}
	var others *resenc.InUseError // everybody who has one of them in the other mode
	var target string             // …the first of those
	for _, u := range c.Manifest.Uses {
		rt, res, ok := b.envTarget(c, dep, u.Target)
		if !ok || rt.Scope != c.Scope || !backendBound(res.Type) {
			continue
		}
		canon := b.fsResPath(rt.Scope, rt.Name, false)
		if _, done := h.Binds[canon]; done || canon == "" || !handed[b.fsResPath(rt.Scope, rt.Name, res.Type == "sqlite")] {
			continue
		}
		ns, pk, bind := dep, pkey, runner.ResBind{}
		switch shared := res.Shared == registry.SharedAll || res.Shared == registry.SharedRead; {
		case rt.Scope == "" && (person || dep != util.MainDeployment && !b.isPrimary(c.Path, dep)):
			h.Binds[canon] = runner.ResBind{Omit: true}
			continue
		case rt.Scope == "":
			ns, pk = util.MainDeployment, ""
		case shared && person:
			pk, bind.Shared, bind.RO = "", dep == util.MainDeployment, res.Shared == registry.SharedRead
		}
		held, err := b.standInUse(rt, res.Type, ns, pk, nsPartition{User: user, UID: uid}, who, wait)
		if in := (*resenc.InUseError)(nil); errors.As(err, &in) && in.OtherMode {
			if others == nil {
				others, target = &resenc.InUseError{OtherMode: true}, u.Target
			}
			others.Volumes, others.By = append(others.Volumes, in.Volumes...), append(others.By, in.By...)
			continue
		}
		if err != nil {
			h.Release()
			return nil, fmt.Errorf("component %s is held: it uses the encrypted resource %s, and %w", c.Path, u.Target, err)
		}
		bind.Src = held.Dir
		h.Binds[canon], h.Held = bind, append(h.Held, held)
	}
	if others != nil {
		h.Release()
		return nil, fmt.Errorf("component %s is held: it uses the encrypted resource %s, and %w", c.Path, target, others)
	}
	return h, nil
}

// StandInHoldMount is tilesbx.Mounts' HoldMount: the view of res, which tile
// may mount into one of its sandboxes, had for who.
func (b *Broker) StandInHoldMount(tile, res, who string, wait time.Duration) (*resenc.Held, error) {
	if _, err := b.ResourceMount(tile, res); err != nil {
		return nil, err
	}
	rt, r, ok := b.parseRes(res)
	if !ok || r == nil {
		return nil, fmt.Errorf("%s is not a declared resource", res)
	}
	held, err := b.standInUse(rt, r.Type, util.MainDeployment, "", nsPartition{}, who, wait)
	if err != nil {
		return nil, fmt.Errorf("%s can't be mounted now: %w", res, err)
	}
	return held, nil
}

func (b *Broker) standInUse(rt resTarget, typ, dep, pkey string, person nsPartition, who string, wait time.Duration) (*resenc.Held, error) {
	k, err := b.resKeysIn(rt, dep, pkey)
	if err != nil {
		return nil, err
	}
	if pkey != "" {
		if err := b.notePartitionNS(partNS(rt.Scope, dep, pkey), person); err != nil {
			return nil, err
		}
	}
	if b.resenc == nil {
		return nil, resenc.ErrNoGocryptfs
	}
	v := resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, SingleTenant: b.resSingleTenant(rt.Scope, typ)}
	held, err := b.resenc.Use(v, who, wait, func() error {
		release, err := b.volumeGate(rt.Scope)
		release()
		return err
	})
	if err != nil {
		return nil, err
	}
	if !b.recordHanded(k, rt.Scope, typ) {
		held.Release()
		return nil, errors.New("what its volume is mounted as can't be recorded (xbind's log says why)")
	}
	return held, nil
}
