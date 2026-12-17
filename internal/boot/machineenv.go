package boot

// machineenv.go — XBIN_TEST_MACHINE: a fixed machine for a test that boots
// the real binary, as machine_test.go stands one in for this package's own
// tests. The tile limits' maxima and rooms, the tile-sandbox runtime's
// caps and the broker's disk monitor read hostMachine; a test of the
// limits' UI asks for an 80 GiB disk above a 50 GiB default, and a grant
// is checked against the partition's real room — so that test wanted 110
// GiB free where its workspace was, though it writes nothing, and ran on
// no machine with less (CI among them). With the knob its xbind reads the
// same machine everywhere.
//
// A test knob, like XBIN_TEST_WIPE_CLOCK: never a setting. xbind warns at
// boot when it is set, because the disk monitor then follows no real disk.

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// testMachineMaxGiB bounds a part's total (1 PiB): a typo is refused, not
// shifted out of an int64.
const testMachineMaxGiB = 1 << 20

// parseTestMachine reads XBIN_TEST_MACHINE's value:
// "mem=<total>/<free>,disk=<total>/<free>", whole GiB, free ≤ total;
// either part alone. A part it does not name reads the host.
func parseTestMachine(v string) (machine, error) {
	var m machine
	bad := func(part string) (machine, error) {
		return machine{}, fmt.Errorf("XBIN_TEST_MACHINE: %q is not mem=<total>/<free> or disk=<total>/<free> in whole GiB, free ≤ total, each named once", part)
	}
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		k, val, ok := strings.Cut(part, "=")
		tot, free, ok2 := strings.Cut(val, "/")
		t, err1 := strconv.ParseInt(tot, 10, 64)
		f, err2 := strconv.ParseInt(free, 10, 64)
		if !ok || !ok2 || err1 != nil || err2 != nil || t <= 0 || t > testMachineMaxGiB || f < 0 || f > t {
			return bad(part)
		}
		switch {
		case k == "mem" && m.memTotal == nil:
			m.memTotal = func() int64 { return t << 30 }
			m.memFree = func() int64 { return f << 30 }
		case k == "disk" && m.statfs == nil:
			m.statfs = func(string) (int64, int64) { return f << 30, t << 30 }
		default:
			return bad(part)
		}
	}
	return m, nil
}

// useTestMachine stands XBIN_TEST_MACHINE's machine in for the host's,
// before anything reads it (the broker's disk monitor is the first).
func useTestMachine() error {
	v := strings.TrimSpace(os.Getenv("XBIN_TEST_MACHINE"))
	if v == "" {
		return nil
	}
	m, err := parseTestMachine(v)
	if err != nil {
		return err
	}
	hostMachine = m
	slog.Warn("limits: xbind reads a fixed machine, not this one (XBIN_TEST_MACHINE) — a test knob; never set it on a workspace with data: the limits' rooms and the disk monitor no longer follow the real memory and disk", "machine", v)
	return nil
}
