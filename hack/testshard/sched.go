package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// A local run (`make integration` without SHARD) doesn't use the shards:
// it packs every suite's tests into test processes ("items") and runs as
// many at once as the machine has room for (local.go), longest first. An
// item is one run of a suite's test binary over some of its top-level tests.
// How the tests are grouped follows their costs:
//
//   - a test that takes as long as a chunk (or longer), a test without a
//     measured time, and an alone test are a process each;
//   - the rest of a suite are packed into chunks of about chunk seconds,
//     its startup (TestMain: the test suite's shared daemon) included.
//
// The chunk is a share of the whole run's work per slot: on a machine with
// many slots every process is short and they spread; on a small one fewer,
// longer processes pay the overheads less often. Every unit is in exactly
// one item (checkItems; the tests in plan_test.go hold it for several
// machine sizes).

// item is one test process of a local run.
type item struct {
	id    int
	suite *suite
	tests []string
	cost  float64 // expected seconds: the suite's overhead and the tests' times
	alone bool    // a latency budget's test: CPUs of its own (or after the rest)
}

func (it *item) String() string {
	t := strings.Join(it.tests, ",")
	if len(t) > 60 {
		t = fmt.Sprintf("%s… (%d tests)", t[:57], len(it.tests))
	}
	return fmt.Sprintf("%s[%d] %s", it.suite.Name, it.id, t)
}

// chunkSeconds is the chunk for a run of total expected seconds on slots
// slots: a third of a slot's share, between 3 s and a minute.
func chunkSeconds(total float64, slots int) float64 {
	return math.Min(60, math.Max(3, total/float64(max(1, slots))/3))
}

// unknownWeight is what a test without a measured time is planned at.
const unknownWeight = 5.0

// localItems groups every suite's tests (lists, by suite name) into items
// for a run on slots slots, weights by key (<suite>/<Test>). Deterministic.
// Returned longest first (alone ones before the rest of their cost).
func localItems(p *plan, lists map[string][]string, w map[string]float64, slots int) []*item {
	total := 0.0
	for _, s := range p.Suites {
		for _, n := range lists[s.Name] {
			if v, ok := w[s.Name+"/"+n]; ok {
				total += v
			} else {
				total += unknownWeight
			}
		}
	}
	chunk := chunkSeconds(total, slots)
	var items []*item
	for i := range p.Suites {
		s := &p.Suites[i]
		type tw struct {
			name  string
			w     float64
			known bool
		}
		var ts []tw
		for _, n := range lists[s.Name] {
			v, ok := w[s.Name+"/"+n]
			if !ok {
				v = unknownWeight
			}
			ts = append(ts, tw{n, v, ok})
		}
		sort.SliceStable(ts, func(a, b int) bool {
			if ts[a].w != ts[b].w {
				return ts[a].w > ts[b].w
			}
			return ts[a].name < ts[b].name
		})
		// the bins of this suite's small tests: first fit, decreasing
		capacity := math.Max(chunk-s.startup(), chunk/2)
		var bins []*item
		for _, t := range ts {
			alone := p.alone(s.Name + "/" + t.name)
			if alone || !t.known || t.w >= capacity {
				items = append(items, &item{suite: s, tests: []string{t.name}, cost: s.startup() + t.w, alone: alone})
				continue
			}
			placed := false
			for _, b := range bins {
				if b.cost-s.startup()+t.w <= capacity {
					b.tests = append(b.tests, t.name)
					b.cost += t.w
					placed = true
					break
				}
			}
			if !placed {
				b := &item{suite: s, tests: []string{t.name}, cost: s.startup() + t.w}
				bins = append(bins, b)
				items = append(items, b)
			}
		}
	}
	order := map[string]int{}
	for i, s := range p.Suites {
		order[s.Name] = i
	}
	sort.SliceStable(items, func(a, b int) bool {
		x, y := items[a], items[b]
		if x.alone != y.alone {
			return x.alone
		}
		if x.cost != y.cost {
			return x.cost > y.cost
		}
		if x.suite.Name != y.suite.Name {
			return order[x.suite.Name] < order[y.suite.Name]
		}
		return x.tests[0] < y.tests[0]
	})
	for i, it := range items {
		it.id = i + 1
		sort.Strings(it.tests)
	}
	return items
}

// checkItems: every test of every suite is in exactly one item, an item
// holds only its suite's tests, and the alone tests are each alone.
func checkItems(p *plan, lists map[string][]string, items []*item) error {
	var problems []string
	seen := map[string]int{}
	for _, it := range items {
		if len(it.tests) == 0 {
			problems = append(problems, fmt.Sprintf("item %d of %s runs nothing", it.id, it.suite.Name))
		}
		for _, n := range it.tests {
			k := it.suite.Name + "/" + n
			seen[k]++
			if p.alone(k) && (len(it.tests) != 1 || !it.alone) {
				problems = append(problems, k+" is alone but shares its process or isn't pinned")
			}
		}
	}
	live := map[string]bool{}
	for _, s := range p.Suites {
		for _, n := range lists[s.Name] {
			k := s.Name + "/" + n
			live[k] = true
			if seen[k] != 1 {
				problems = append(problems, fmt.Sprintf("%s runs %d times", k, seen[k]))
			}
		}
	}
	for k := range seen {
		if !live[k] {
			problems = append(problems, k+" is in an item but not in its suite")
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return fmt.Errorf("the local run's processes don't run every test exactly once:\n  %s", strings.Join(problems, "\n  "))
	}
	return nil
}
