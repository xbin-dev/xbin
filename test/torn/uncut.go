package main

// Ordinary file work without any cut. A file that is emptied or shortened by
// its name (open with O_TRUNC, truncate by path) takes another way through the
// program than one that is cut through an open file, and somebody else may be
// reading it just then. Every file must read as it was written.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// uncut does it on a new volume, so many times and with so many pairs of a
// writer and a reader. It answers what was wrong.
func (o *options) uncut(times, pairs int) (faults []string, err error) {
	dir := filepath.Join(o.dir, "uncut")
	cipher, view := filepath.Join(dir, "cipher"), filepath.Join(dir, "view")
	for _, d := range []string{dir, cipher, view} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return nil, err
		}
	}
	defer os.RemoveAll(dir)
	if err := o.prog.ensureInit(cipher, nil); err != nil {
		return nil, err
	}
	m, err := o.prog.mount(cipher, view, nil)
	if err != nil {
		return nil, err
	}
	var hs []*helper
	helper := func() (*helper, error) {
		h, err := startHelper("go")
		if err == nil {
			hs = append(hs, h)
			h.serves(func() *mounted { return m })
		}
		return h, err
	}
	defer func() {
		for _, h := range hs {
			h.stop()
		}
		err = errors.Join(err, m.unmount())
	}()
	h, err := helper()
	if err != nil {
		return nil, err
	}
	rp, err := h.ask(request{Do: "write on", Path: filepath.Join(view, "one")})
	if err != nil {
		return nil, err
	}
	if rp.Err != "" {
		faults = append(faults, "a file that is shortened by its name and then written on through an open file: "+rp.Err)
	}
	for range 2 * pairs {
		if _, err := helper(); err != nil {
			return nil, err
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	lost, sum, first := 0, 0, ""
	for i := range pairs {
		w, r := hs[1+2*i], hs[2+2*i]
		p := filepath.Join(view, fmt.Sprintf("shared%d", i))
		wg.Go(func() {
			_, e := r.ask(request{Do: "read on", Path: p})
			mu.Lock()
			defer mu.Unlock()
			err = errors.Join(err, e)
		})
		wg.Go(func() {
			rp, e := w.ask(request{Do: "rewrite", Path: p, Size: int64(times)})
			mu.Lock()
			defer mu.Unlock()
			err = errors.Join(err, e)
			if rp.Err != "" {
				err = errors.Join(err, errors.New(rp.Err))
			}
			lost, sum = lost+len(rp.Names), sum+times
			if first == "" && len(rp.Names) > 0 {
				first = rp.Names[0]
			}
		})
	}
	wg.Wait()
	if err == nil && lost > 0 {
		faults = append(faults, fmt.Sprintf("a file that is emptied by its name and written anew while somebody reads it: lost %d times of %d (%s)", lost, sum, first))
	}
	return faults, err
}
