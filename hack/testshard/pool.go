package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// The machine's test slots, shared by every local run of this user at once
// (two `make integration`s, or one beside another agent's): a token pool in
// $XDG_RUNTIME_DIR/xbin-testshard (else the temp dir), one file per token,
// held by an exclusive flock on an open descriptor. A process that dies
// lets go of what it held — the kernel drops its locks — so the pool never
// leaks.
//
//   - slot.NNN: the tokens, one per CPU of the machine (a test process holds
//     its suite's cpu of them, local.go);
//   - proc.NNN: one per test process the machine runs at once (the plan's
//     local.max_procs), each process holding one;
//   - run.NN: one per local run, held while it lives: how many share the
//     machine. A run holds at most an equal share of the tokens while
//     another run wants more (want.NN, held while a run has work it can't
//     start), and any free token otherwise;
//   - block.<cpus>: the CPU blocks the alone tests run pinned to (whole
//     cores, siblings together, from the top of the machine): a test
//     process of any run is pinned off every block held when it starts.
type pool struct {
	dir    string
	procs  int // proc.NNN slots: the processes all runs may run at once (0: unbounded)
	size   int // tokens
	run    int // our run.NN
	runF   *os.File
	wantF  *os.File // held while we want more than we may take
	blocks [][]int  // the alone CPU blocks, CPU numbers
}

func poolDir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "xbin-testshard")
	}
	return filepath.Join(os.TempDir(), "xbin-testshard-"+strconv.Itoa(os.Getuid()))
}

const maxRuns = 32

// openPool joins the pool (size tokens) as a run of its own.
func openPool(dir string, size, procs int, blocks [][]int) (*pool, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := &pool{dir: dir, size: size, procs: procs, blocks: blocks}
	for i := 0; i < maxRuns; i++ {
		if f := tryLock(filepath.Join(dir, fmt.Sprintf("run.%02d", i))); f != nil {
			p.run, p.runF = i, f
			return p, nil
		}
	}
	return nil, fmt.Errorf("%s: %d local runs already share this machine", dir, maxRuns)
}

func (p *pool) close() {
	p.setWant(false)
	if p.runF != nil {
		_ = p.runF.Close()
	}
}

// tryLock opens path and takes an exclusive flock without waiting: the
// open file holds the lock (nil when someone else holds it).
func tryLock(path string) *os.File {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		_ = f.Close()
		return nil
	}
	return f
}

// held reports whether someone (this process too, through another
// descriptor) holds path's lock.
func held(path string) bool {
	f := tryLock(path)
	if f == nil {
		_, err := os.Stat(path)
		return err == nil
	}
	_ = f.Close()
	return false
}

// runs is how many local runs share the machine now (us included), and
// whether another one wants more than it may take.
func (p *pool) runs() (n int, othersWant bool) {
	for i := 0; i < maxRuns; i++ {
		if i == p.run {
			n++
			continue
		}
		if held(filepath.Join(p.dir, fmt.Sprintf("run.%02d", i))) {
			n++
			if held(filepath.Join(p.dir, fmt.Sprintf("want.%02d", i))) {
				othersWant = true
			}
		}
	}
	return n, othersWant
}

// setWant says whether we have work we can't start for want of tokens.
func (p *pool) setWant(want bool) {
	switch {
	case want && p.wantF == nil:
		p.wantF = tryLock(filepath.Join(p.dir, fmt.Sprintf("want.%02d", p.run)))
	case !want && p.wantF != nil:
		_ = p.wantF.Close()
		p.wantF = nil
	}
}

// tokens are held slot files.
type tokens []*os.File

func (t tokens) release() {
	for _, f := range t {
		_ = f.Close()
	}
}

// take takes n tokens and a process slot, or none (nil) when the pool
// hasn't them free.
func (p *pool) take(n int) tokens {
	var got tokens
	if p.procs > 0 {
		start := rand.IntN(p.procs)
		for i := 0; i < p.procs; i++ {
			if f := tryLock(filepath.Join(p.dir, fmt.Sprintf("proc.%03d", (start+i)%p.procs))); f != nil {
				got = append(got, f)
				break
			}
		}
		if len(got) == 0 {
			return nil
		}
	}
	start := rand.IntN(p.size)
	took := 0
	for i := 0; i < p.size && took < n; i++ {
		if f := tryLock(filepath.Join(p.dir, fmt.Sprintf("slot.%03d", (start+i)%p.size))); f != nil {
			got = append(got, f)
			took++
		}
	}
	if took < n {
		got.release()
		return nil
	}
	return got
}

// procsHeld is how many process slots every run holds now (this one's too).
func (p *pool) procsHeld() int {
	n := 0
	for i := 0; i < p.procs; i++ {
		if held(filepath.Join(p.dir, fmt.Sprintf("proc.%03d", i))) {
			n++
		}
	}
	return n
}

func blockName(cpus []int) string { return "block." + cpuList(cpus) }

// takeBlock takes a free alone block: its CPUs and its lock (nil, nil when
// every block is held).
func (p *pool) takeBlock() ([]int, *os.File) {
	for _, b := range p.blocks {
		if f := tryLock(filepath.Join(p.dir, blockName(b))); f != nil {
			return b, f
		}
	}
	return nil, nil
}

// heldCPUs is every CPU of a block someone holds now.
func (p *pool) heldCPUs() map[int]bool {
	out := map[int]bool{}
	for _, b := range p.blocks {
		if held(filepath.Join(p.dir, blockName(b))) {
			for _, c := range b {
				out[c] = true
			}
		}
	}
	return out
}

// cpuList is cpus as a kernel cpu list ("0-3,8,10-11"), sorted.
func cpuList(cpus []int) string {
	s := append([]int(nil), cpus...)
	sort.Ints(s)
	var parts []string
	for i := 0; i < len(s); {
		j := i
		for j+1 < len(s) && s[j+1] == s[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(s[i]))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", s[i], s[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// parseCPUList reads a kernel cpu list.
func parseCPUList(s string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		if part == "" {
			continue
		}
		a, b, isRange := strings.Cut(part, "-")
		lo, err := strconv.Atoi(a)
		if err != nil {
			return nil, fmt.Errorf("cpu list %q: %v", s, err)
		}
		hi := lo
		if isRange {
			if hi, err = strconv.Atoi(b); err != nil {
				return nil, fmt.Errorf("cpu list %q: %v", s, err)
			}
		}
		for c := lo; c <= hi; c++ {
			out = append(out, c)
		}
	}
	return out, nil
}

// aloneBlocks carves blocks of about per CPUs out of allowed for the alone
// tests: whole cores (a CPU with its SMT siblings, as the kernel's topology
// says), from the highest CPUs down, at most a quarter of allowed.
func aloneBlocks(allowed []int, per, count int) [][]int {
	if per <= 0 || count <= 0 {
		return nil
	}
	in := map[int]bool{}
	for _, c := range allowed {
		in[c] = true
	}
	// the cores, each its CPUs that are allowed, highest first
	seen := map[int]bool{}
	var cores [][]int
	desc := append([]int(nil), allowed...)
	sort.Sort(sort.Reverse(sort.IntSlice(desc)))
	for _, c := range desc {
		if seen[c] {
			continue
		}
		sib := []int{c}
		if b, err := os.ReadFile(fmt.Sprintf("/sys/devices/system/cpu/cpu%d/topology/thread_siblings_list", c)); err == nil {
			if l, err := parseCPUList(string(b)); err == nil && len(l) > 0 {
				sib = nil
				for _, s := range l {
					if in[s] && !seen[s] {
						sib = append(sib, s)
					}
				}
			}
		}
		for _, s := range sib {
			seen[s] = true
		}
		if len(sib) > 0 {
			cores = append(cores, sib)
		}
	}
	limit := len(allowed) / 4
	var blocks [][]int
	var cur []int
	used := 0
	for _, core := range cores {
		if len(blocks) == count || used+len(core) > limit {
			break
		}
		cur = append(cur, core...)
		used += len(core)
		if len(cur) >= per {
			blocks = append(blocks, cur)
			cur = nil
		}
	}
	return blocks
}
