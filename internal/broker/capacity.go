package broker

// capacity.go: what the server's figures (GET /capacity, internal/boot
// capacity.go) ask of the encrypted volumes, which are the broker's.

import "github.com/xbin-dev/xbin/internal/resenc"

// OpenVolumes is how many encrypted volumes are mounted now, and the most at
// once since the last call (resenc.Manager.Count: xbind's own count, never a
// look at the system).
func (b *Broker) OpenVolumes() (now int, most resenc.Most) {
	if b.resenc == nil {
		return 0, resenc.Most{}
	}
	return b.resenc.Count()
}

// OtherFuseMounts is how many FUSE mounts the server has beside those
// volumes: the ones of other programs, which count against the same limit.
// It reads the system's table of mounts (a slow clock's).
func (b *Broker) OtherFuseMounts() int {
	if b.resenc == nil {
		return 0
	}
	return b.resenc.OtherFuseMounts()
}
