//go:build !linux

package tiledelete

// probeViability: xbind's wipe runs on Linux; elsewhere nothing is known
// of the disk, so nothing is overwritten.
func probeViability(string) (bool, string) {
	return false, "this host's filesystems aren't probed — " + unlinkedOnly
}
