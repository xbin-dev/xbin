package boot

// Every xbind this package's tests boot runs on the same machine, whatever
// this one is: 64 GiB of RAM with 48 GiB free, a 500 GiB workspace
// partition with 400 GiB free (hostMachine). The tile limits' maxima and
// rooms, the tile-sandbox runtime's total (¾ of the RAM) and the broker's
// disk monitor read it — on a 3 GiB scratch disk a 60 GiB disk limit was
// "past the workspace's maximum of 3 GiB", and a sandbox disk's maximum
// was its whole total (a 10 % reserve of 3 GiB rounds to nothing).
const (
	testMemTotal = 64 << 30
	testMemFree  = 48 << 30
	testDiskFree = 400 << 30
	testDisk     = 500 << 30
)

func init() {
	hostMachine = machine{
		memTotal: func() int64 { return testMemTotal },
		memFree:  func() int64 { return testMemFree },
		statfs:   func(string) (free, total int64) { return testDiskFree, testDisk },
	}
}
