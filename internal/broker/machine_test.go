package broker

// Every broker this package's tests build reads the same workspace
// partition, whatever disk the test runs on: 500 GiB with 400 GiB free.
// The disk monitor's verdicts — the low-disk reserve, a scope's quota
// against the partition, a disk raise's maximum (diskMax: 450 GiB here) —
// derive from it, and a test that pokes the monitor's figures sees them
// stay put when a raise kicks a rescan; on a 3 GiB scratch disk that
// rescan said "past the workspace's maximum of 3 GiB". A test of a low
// disk stands its own reading in (d.free).
func init() {
	monitorDiskFree = func(string) (free, total int64) { return 400 << 30, 500 << 30 }
}
