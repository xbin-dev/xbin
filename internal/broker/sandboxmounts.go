package broker

import (
	"fmt"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// SandboxMount is a resource a tile would mount into one of its tile
// sandboxes (D120, plans/tile-sandbox-runtime.md §5), resolved the way
// EnvFor resolves a backend's: the same path, the same grant.
type SandboxMount struct {
	Src       string // the resource's root on the host: its decrypted view, there while a hold of it is (HoldResourceMount)
	Role      string // the tile's effective role on it; a reader's mount is read-only
	Kind      string // the resource's type (only "filesystem" resolves)
	Encrypted bool   // file-backed resources always are
	Ready     bool   // it can be mounted now: the vault is open, and there is a gocryptfs
}

// ResourceMount resolves res for a sandbox of tile. It is refused unless
// res is a filesystem resource of the tile's own scope that the tile holds
// the way EnvFor requires: declared in its uses **and** granted (the policy
// ceiling applied). A grant left over after the manifest dropped its uses
// entry mounts nothing, as it gives a backend no XBIN_RES_ variable. A
// cross-scope resource is never handed out as a path (docs/resources.md),
// and sqlite and every other kind don't mount. Create and start validate
// every mount through it, so a mount the tile no longer holds fails the
// next start.
//
// It only answers, and mounts nothing: it is asked for every sandbox that
// runs at each rescan, grant and change of people. A start has the volume by
// HoldResourceMount.
func (b *Broker) ResourceMount(tile, res string) (SandboxMount, error) {
	m, _, err := b.sandboxVolume(tile, res)
	return m, err
}

// sandboxVolume is ResourceMount with the volume behind it.
func (b *Broker) sandboxVolume(tile, res string) (SandboxMount, volumeUse, error) {
	no := func(format string, a ...any) (SandboxMount, volumeUse, error) {
		return SandboxMount{}, volumeUse{}, fmt.Errorf(format, a...)
	}
	c, ok := b.Reg.Component(tile)
	if !ok {
		return no("no tile %s", tile)
	}
	rt, r, ok := b.parseRes(res)
	if !ok || r == nil {
		return no("%s is not a declared resource", res)
	}
	if r.Type != "filesystem" {
		return no("%s is a %s resource: only filesystem resources mount", res, r.Type)
	}
	if rt.Scope != c.Scope {
		return no("%s belongs to another scope: a tile mounts only its own scope's resources", res)
	}
	if !usesRes(b, c, rt) {
		return no("the tile doesn't hold %s: declare it in uses", rt)
	}
	role, granted := b.grantedRole(tile, rt.String())
	if !granted {
		return no("the tile doesn't hold %s: it is declared in uses but not granted (or the workspace policy refuses it)", rt)
	}
	// main's data namespace: a non-main deployment's sandboxes aren't built
	// yet (tilesbx refuses their key), and its own namespace is theirs
	k, err := b.resKeys(rt, util.MainDeployment)
	if err != nil {
		return no("%w", err)
	}
	return SandboxMount{Src: b.resMount(k, false), Role: role, Kind: r.Type, Encrypted: true, Ready: b.encryptionReady()},
		volumeUse{rt: rt, typ: r.Type, ns: nsOf(rt.Scope, util.MainDeployment), k: k}, nil
}

// HoldResourceMount is ResourceMount for the start of a tile sandbox: the view
// is mounted, and who's, until the hold is released. That is once the
// sandbox's last process has ended, or when it doesn't start. Held.Err is
// asked once the sandbox has made its binds. Somebody who has the view in the
// other mode (volumemode.go) is waited for, wait at most. The error is why it
// can't be mounted, for a person.
func (b *Broker) HoldResourceMount(tile, res, who string, wait time.Duration) (*resenc.Held, error) {
	_, use, err := b.sandboxVolume(tile, res)
	if err != nil {
		return nil, err
	}
	held, _, err := b.have(&volumeHolder{tile: tile, sandbox: true, uses: []volumeUse{use}}, who, wait)
	if err != nil {
		return nil, &heldError{res + " can't be mounted now: " + b.volumeWhy(err), err}
	}
	return held[0], nil
}

// usesRes reports whether main of c uses res, matched the way EnvFor
// matches (the parsed resource, not the spelling).
func usesRes(b *Broker, c *registry.Component, res resTarget) bool {
	for _, u := range b.usedBy(c, util.MainDeployment) {
		if rt, r, ok := b.parseRes(u.Target); ok && r != nil && rt == res {
			return true
		}
	}
	return false
}
