package broker

import "github.com/xbin-dev/xbin/internal/util"

// HasPartition reports whether person user has a partition of tile's primary
// that has started before. It makes nothing: a person without one has no
// partition id yet, and gets none here.
func (b *Broker) HasPartition(tile, user string) bool {
	uid := b.storedPartitionUID(user)
	if uid == "" {
		return false
	}
	dir, err := b.partitionRecordDir(tile, b.primaryOf(tile), util.PartitionKey(user, uid))
	if err != nil {
		return false
	}
	rec, ok, err := readPartitionRecordAt(dir)
	return err == nil && ok && rec.State == partStateActive && rec.Tile == tile
}
