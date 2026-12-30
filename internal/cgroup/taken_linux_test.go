package cgroup

import (
	"os"
	"path/filepath"
	"testing"
)

// What a leaf's processes took is their own memory, their tmpfs and the
// kernel's for them, never the files they read; and not what memory.current
// says, which has more in it on a server with many processors.
func TestTaken(t *testing.T) {
	m := &Manager{base: t.TempDir(), enabled: true}
	dir := m.leaf("a")
	if n, ok := m.Taken("a"); ok || n != 0 {
		t.Errorf("no leaf: %d, %v", n, ok)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("memory.current", "9000000\n")
	write("memory.stat", `anon 1785856
file 7000000
kernel 540672
kernel_stack 131072
pagetables 155648
percpu 13192
sock 100
shmem 5000
inactive_file 6995000
slab_reclaimable 86384
slab_unreclaimable 150024
slab 236408
`)
	if n, ok := m.Taken("a"); !ok || n != 1785856+5000+100+540672-86384 {
		t.Errorf("taken: %d, %v", n, ok)
	}
	// before Linux 5.18 there is no sum of the kernel's
	write("memory.stat", `anon 1000
file 500
kernel_stack 20
percpu 3
sock 0
shmem 0
slab_reclaimable 400
slab_unreclaimable 7
`)
	if n, ok := m.Taken("a"); !ok || n != 1000+20+3+7 {
		t.Errorf("taken, an older kernel: %d, %v", n, ok)
	}
	if n, ok := (&Manager{}).Taken("a"); ok || n != 0 {
		t.Errorf("without cgroups: %d, %v", n, ok)
	}
	if n, ok := m.Taken("no/such/../name"); ok || n != 0 {
		t.Errorf("a name that is none: %d, %v", n, ok)
	}
}
