//go:build linux && integration

package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// thpProbe is what hugeProbeSrc says of itself.
type thpProbe struct {
	Disable int `json:"disable"` // PR_GET_THP_DISABLE
	HugeKB  int `json:"hugeKB"`  // AnonHugePages after it touched 64 MB
	BackKB  int `json:"backKB"`  // … and after it had asked for them back (PR_SET_THP_DISABLE, 0)
}

// A program started with NoHugePages gets none unasked, whatever the system
// gives everybody, and gets them back with the same call; one without it, and
// the process that started both, are as they were.
func TestNoHugePages(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	mode, err := os.ReadFile(hugePagesFile)
	if err != nil {
		t.Skipf("this kernel has no transparent huge pages: %v", err)
	}
	forAll := strings.Contains(string(mode), "[always]")
	own, err := unix.PrctlRetInt(unix.PR_GET_THP_DISABLE, 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lower := filepath.Join(t.TempDir(), "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "probe"), hugeProbeSrc)
	run := func(off bool) thpProbe {
		t.Helper()
		cmd, h, err := Launch(&Spec{Lower: []string{lower}, Entry: "/probe", Env: []string{"PATH=/"}, NoHugePages: off,
			Unprivileged: true, HostUID: os.Getuid(), HostGID: os.Getgid()})
		if err != nil {
			t.Fatal(err)
		}
		defer h.Cleanup()
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err := h.SetupUserns(); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			if strings.Contains(out.String(), "operation not permitted") {
				t.Skipf("sandbox creation denied by environment:\n%s", out.String())
			}
			t.Fatalf("%v\n%s", err, out.String())
		}
		var p thpProbe
		if err := json.Unmarshal(lastJSONLine([]byte(out.String())), &p); err != nil {
			t.Fatalf("the probe's output: %v\n%s", err, out.String())
		}
		return p
	}

	plain, off := run(false), run(true)
	if plain.Disable != own {
		t.Errorf("without NoHugePages the switch reads %d in the sandbox, %d here", plain.Disable, own)
	}
	if off.HugeKB != 0 {
		t.Errorf("with NoHugePages 64 MB took %d kB of huge pages", off.HugeKB)
	}
	if forAll && off.Disable == 0 {
		t.Error("the system gives huge pages to everybody, and the switch isn't set with NoHugePages")
	}
	if forAll && own == 0 && (plain.HugeKB == 0 || off.BackKB == 0) {
		t.Errorf("huge pages without NoHugePages: %d kB, and once the program asked for them back: %d kB; want some of both", plain.HugeKB, off.BackKB)
	}
	if now, _ := unix.PrctlRetInt(unix.PR_GET_THP_DISABLE, 0, 0, 0, 0); now != own {
		t.Errorf("the switch reads %d in the process that started them, it was %d", now, own)
	}
}

const hugeProbeSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"syscall"
)

func huge() (kb int) {
	b, _ := os.ReadFile("/proc/self/smaps_rollup")
	_, rest, _ := strings.Cut(string(b), "\nAnonHugePages:")
	fmt.Sscan(rest, &kb)
	return kb
}

func touch() int {
	m, err := syscall.Mmap(-1, 0, 64<<20, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		panic(err)
	}
	for i := 0; i < len(m); i += 4096 {
		m[i] = 1
	}
	n := huge()
	_ = syscall.Munmap(m)
	return n
}

func main() {
	const get, set = 42, 41
	d, _, _ := syscall.RawSyscall6(syscall.SYS_PRCTL, get, 0, 0, 0, 0, 0)
	out := map[string]int{"disable": int(d), "hugeKB": touch()}
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, set, 0, 0, 0, 0, 0); e != 0 {
		panic(e)
	}
	out["backKB"] = touch()
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
`
