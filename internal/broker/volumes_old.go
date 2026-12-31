package broker

// volumes_old.go: how the acts on a tile's data (its seeds, restores, wipes,
// archives) mount its volumes until they have them as everybody else does
// (volumes.go): mounted, and nobody's. A view that is mounted so goes once
// nobody else has had it for a while. Nobody new calls these; each goes with
// its last caller.
//
//	ensureVolume, mountVolume, restoreMountVolume → resenc.Use
//	volumeMounted, holdPartitionVolume            → the hold it answers
//	MountEncrypted                                → nothing: who uses a volume mounts it

import (
	"log/slog"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// volumeMounted reports whether k's decrypted view is mounted.
var volumeMounted = func(m *resenc.Manager, k resKeys) bool { return m.Mounted(k.DirKey, k.Name) }

// MountEncrypted did mount every volume of main's again after a wipe.
func (b *Broker) MountEncrypted() {}

// ensureVolume mounts k's volume, of scope, if it isn't, and records it as a
// resource of type rtype (volumetype.go). true only once it is both.
func (b *Broker) ensureVolume(k resKeys, scope, rtype string) bool {
	if !b.encryptionReady() {
		return false
	}
	if volumeMounted(b.resenc, k) && b.resenc.Touch(k.DirKey, k.Name) {
		return b.recordHanded(k, scope, rtype)
	}
	if _, err := b.mountVolume(k, scope, rtype); err != nil {
		slog.Error("resource encryption: mount failed", "res", k.FSLabel, "err", err)
		return false
	}
	return volumeMounted(b.resenc, k) && b.recordHanded(k, scope, rtype)
}

// mountVolume mounts k's volume, a resource declared as typ, and records what
// it is mounted as. It is refused while a delete or a restore moves scope's
// data, and once scope is gone (volumeGate).
func (b *Broker) mountVolume(k resKeys, scope, typ string) (string, error) {
	release, err := b.volumeGate(scope)
	defer release()
	if err != nil {
		return "", err
	}
	return b.mountVolumeGated(k, scope, typ)
}

// restoreMountVolume is mountVolume for a backup's restore of scope's own
// archive (actVolumeGate): its scope may not be registered yet, in a fresh
// workspace or for a tile removed long ago, and only a hold refuses it.
func (b *Broker) restoreMountVolume(k resKeys, scope, typ string) (string, error) {
	release, err := b.actVolumeGate(scope)
	defer release()
	if err != nil {
		return "", err
	}
	return b.mountVolumeGated(k, scope, typ)
}

// mountVolumeGated is mountVolume inside a gate the caller holds.
func (b *Broker) mountVolumeGated(k resKeys, scope, typ string) (string, error) {
	dir, err := b.resenc.Ensure(k.FSLabel, k.DirKey, k.Name, b.resSingleTenant(scope, typ))
	if err != nil {
		return "", err
	}
	if err := b.noteVolumeTypeGated(k, typ); err != nil {
		slog.Error("resource volume: what it is mounted as isn't recorded", "res", k.FSLabel, "type", typ, "err", err)
	}
	return dir, nil
}

// holdPartitionVolume holds k's volume, a user partition's, while it is read
// (resenc.Hold); a no-op for any other volume.
func (b *Broker) holdPartitionVolume(k resKeys) (release func()) {
	if b.resenc == nil || !resenc.PartitionVolume(k.DirKey) {
		return func() {}
	}
	return b.resenc.Hold(k.DirKey, k.Name)
}
