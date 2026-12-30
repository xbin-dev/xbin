package broker

// capacity.go: what the server's figures (GET /capacity, internal/boot
// capacity.go) ask of the encrypted volumes, which are the broker's.

// OpenVolumes is how many encrypted volumes are mounted now, by xbind's own
// count (resenc.Manager.Count), never a look at the system.
func (b *Broker) OpenVolumes() int {
	if b.resenc == nil {
		return 0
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
