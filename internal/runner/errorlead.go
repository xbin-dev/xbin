package runner

// errorlead.go — what goes out right before a failure is published. A
// `reload` of a tile ends its failure for whoever shows one, so it has to
// come before the `build-error`. A save's comes before its build even
// begins; tiles that go live together reload only at the end, and whoever
// drives them (internal/boot/turnhold_several.go) asks here to be called
// before the failure of one is said.

import (
	"slices"
	"sync"
)

// errorLeads is a Runner's part of it.
type errorLeads struct {
	leadMu sync.Mutex
	leads  map[[2]string][]*func() // by tile and deployment
}

// BeforeError calls do once, right before the next build-error of deployment
// dep of tile is published, unless cancel was called before that.
func (r *Runner) BeforeError(tile, dep string, do func()) (cancel func()) {
	k, p := [2]string{tile, dep}, &do
	r.leadMu.Lock()
	defer r.leadMu.Unlock()
	if r.leads == nil {
		r.leads = map[[2]string][]*func(){}
	}
	r.leads[k] = append(r.leads[k], p)
	return func() {
		r.leadMu.Lock()
		defer r.leadMu.Unlock()
		if r.leads[k] = slices.DeleteFunc(r.leads[k], func(q *func()) bool { return q == p }); len(r.leads[k]) == 0 {
			delete(r.leads, k)
		}
	}
}

// leadError is called before a build-error of deployment dep of tile.
func (r *Runner) leadError(tile, dep string) {
	k := [2]string{tile, dep}
	r.leadMu.Lock()
	ps := r.leads[k]
	delete(r.leads, k)
	r.leadMu.Unlock()
	for _, p := range ps {
		(*p)()
	}
}
