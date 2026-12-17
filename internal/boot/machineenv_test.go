package boot

import "testing"

// covers XBIN_TEST_MACHINE's value: what it reads, and that a part it does
// not name still reads the host (nil).
func TestParseTestMachine(t *testing.T) {
	m, err := parseTestMachine("mem=64/48, disk=500/400")
	if err != nil {
		t.Fatal(err)
	}
	if m.memory() != 64<<30 || m.available() != 48<<30 {
		t.Fatalf("memory %d, free %d", m.memory(), m.available())
	}
	if free, total := m.statfs("/anywhere"); free != 400<<30 || total != 500<<30 {
		t.Fatalf("disk free %d of %d", free, total)
	}
	if free, total := m.diskGiB("/anywhere"); free != 400 || total != 500 {
		t.Fatalf("diskGiB %d of %d", free, total)
	}
	only, err := parseTestMachine("disk=20/20")
	if err != nil || only.memTotal != nil || only.memFree != nil || only.statfs == nil {
		t.Fatalf("disk alone: %v, mem stand-ins %v %v", err, only.memTotal != nil, only.memFree != nil)
	}
	for _, bad := range []string{"", "disk", "disk=500", "disk=400/500", "disk=0/0", "disk=-1/5", "disk=5/x", "disk=5.5/1",
		"cpu=4/2", "mem=64/48,mem=32/1", "disk=500/400,", "disk=9999999999/1", "DISK=5/1", "disk=5/1;mem=2/1"} {
		if _, err := parseTestMachine(bad); err == nil {
			t.Errorf("%q was taken for a machine", bad)
		}
	}
}

// covers the stand-in itself: set, it replaces the machine boot reads; a
// value that is not one stops the boot instead of reading the host quietly.
func TestUseTestMachine(t *testing.T) {
	was := hostMachine
	t.Cleanup(func() { hostMachine = was })
	t.Setenv("XBIN_TEST_MACHINE", "disk=30/7")
	if err := useTestMachine(); err != nil {
		t.Fatal(err)
	}
	if free, total := hostMachine.diskGiB("/x"); free != 7 || total != 30 {
		t.Fatalf("the machine in use: %d of %d", free, total)
	}
	hostMachine = was
	t.Setenv("XBIN_TEST_MACHINE", "disk=lots")
	if err := useTestMachine(); err == nil {
		t.Fatal("a value that is no machine did not stop the boot")
	}
	if free, total := hostMachine.diskGiB("/x"); free != 400 || total != 500 {
		t.Fatalf("a refused value changed the machine: %d of %d", free, total)
	}
	t.Setenv("XBIN_TEST_MACHINE", "")
	if err := useTestMachine(); err != nil {
		t.Fatal(err)
	}
}
