package broker

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// Everything at once, over the stand-in: backends that come and go, archives,
// resets, seeds, restores, the sweep, the close of what nobody uses. A volume
// holds a whole set of files or nothing (only acts change it), so whoever may
// use one and sees a part of a set, and an archive that has a part, was let in
// where he mustn't be. The stand-in fails the test when a view goes from under
// who has it.
func TestEverythingAtOnce(t *testing.T) {
	f := newActFx(t)
	b := f.b
	actWait = 2 * time.Millisecond
	const files = 12
	set := func(dir string) string { // "", "whole", or what is wrong with it
		got := map[string]int{}
		for i := range files {
			body, err := os.ReadFile(filepath.Join(dir, "set", fmt.Sprint(i)))
			if err == nil {
				got[string(body)]++
			}
		}
		switch len(got) {
		case 0:
			return ""
		case 1:
			for _, n := range got {
				if n == files {
					return "whole"
				}
			}
		}
		return fmt.Sprint("a part: ", got)
	}
	for name := range calVolumes {
		of := map[string]string{}
		for i := range files {
			of[fmt.Sprintf("set/%d", i)] = "main's " + name
		}
		f.put("main", name, of)
	}
	seedRun = func(_ context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Argv[0] == "rsync" {
			from, to := c.Argv[len(c.Argv)-2], c.Argv[len(c.Argv)-1]
			return confine.Result{}, os.CopyFS(filepath.Join(to, "set"), os.DirFS(filepath.Join(from, "set")))
		}
		return confine.Result{}, nil
	}
	ana := deployPerson(t, b, fxAdmin)
	if _, err := b.doBackup(fxCalendar); err != nil { // for the first restores
		t.Fatal(err)
	}

	var done [9]atomic.Int64
	refused := func(err error) bool { // what an act may be told while another is under way
		var no *deployments.Error
		return errors.As(err, &no) && no.Status == 409 || errors.Is(err, resenc.ErrAct) || errors.Is(err, resenc.ErrInUse)
	}
	use := func(r *rand.Rand) {
		dep := []string{util.MainDeployment, "dev"}[r.IntN(2)]
		name := []string{"files", "db", "pics"}[r.IntN(3)]
		k := f.key(dep, name)
		h, err := b.resenc.Use(resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, SingleTenant: b.resSingleTenant(fxCalendar, calVolumes[name]), AsMounted: true},
			"apps/calendar", 0, func() error {
				if b.busyAct(nsOf(fxCalendar, dep)) != "" || b.nsStartBlocked(fxCalendar, dep) != nil {
					return resenc.ErrAct
				}
				return nil
			})
		if err != nil {
			if !refused(err) {
				t.Errorf("a start: %v", err)
			}
			return
		}
		defer h.Release()
		bind, err := f.k.Bind(h.Dir)
		if err != nil {
			t.Error(err)
			return
		}
		defer bind.Close()
		before := set(h.Dir)
		for range r.IntN(20) {
			if err := bind.Write(); err != nil {
				t.Errorf("a backend lost its view: %v", err)
			}
		}
		if after := set(h.Dir); after != before || after != "" && after != "whole" {
			t.Errorf("a backend saw its volume change: %q, then %q", before, after)
		}
		done[0].Add(1)
	}
	act := func(i int, err error) {
		if err == nil {
			done[i].Add(1)
		} else if !refused(err) {
			t.Errorf("act %d: %v", i, err)
		}
	}
	seed := func(stop bool) error {
		req := seedReq(fxCalendar, "dev")
		req.Stop = stop
		facts, err := b.SeedDeploymentData(ana, req, allow, func(string, string) {})
		if err == nil {
			<-facts.Done
		}
		return err
	}
	restore := func(dep string) error {
		replace := true
		_, _, err := b.RestoreDeploymentData(fxCalendar, "user:ana", deployments.RestoreRequest{Tile: fxCalendar, Deployment: "main", Into: dep,
			Replace: &replace, Confirm: deployments.ConfirmEraseData}, allow, func(string, string) {})
		return err
	}
	var wg sync.WaitGroup
	for g := range 8 {
		r := rand.New(rand.NewPCG(uint64(g), 7))
		wg.Go(func() {
			for range 80 {
				switch n := r.IntN(100); {
				case n < 50:
					use(r)
				case n < 58:
					_, err := b.doBackup(fxCalendar)
					act(1, err)
				case n < 66:
					_, err := b.BackupDeploymentData(fxCalendar, "dev", false)
					act(2, err)
				case n < 74:
					_, err := b.ResetDeploymentData(fxCalendar, "dev", "user:ana", false, false, allow, func(string, string) {})
					act(3, err)
				case n < 82:
					act(4, seed(false))
				case n < 86:
					act(5, seed(true))
				case n < 92:
					act(6, restore("dev"))
				case n < 95:
					act(7, restore(util.MainDeployment))
				case n < 97:
					b.SweepNamespaces()
				default:
					b.resenc.CloseIdle(time.Now().Add(24 * time.Hour))
				}
			}
		})
	}
	wg.Wait()
	counts := make([]int64, len(done))
	for i := range done {
		counts[i] = done[i].Load()
	}
	t.Logf("got through: uses %d, archives %d + %d, resets %d, seeds %d + %d, restores %d + %d", counts[0], counts[1], counts[2], counts[3], counts[4], counts[5], counts[6], counts[7])
	refs := b.loadBackupRefs(b.archiveProvider(fxCalendar), fxCalendar)
	for _, key := range []string{dataArchiveKey(fxCalendar), archiveKey(fxCalendar, "dev")} {
		for _, v := range f.arch.keys[key] {
			for name, n := range setsIn(t, f, v.body) {
				if n != files && refs.whole(fxCalendar, key, v.v) { // (one of what a seed that was cut off had left says so)
					t.Errorf("archive %s of %s has %d of the %d files of %s", v.v, key, n, files, name)
				}
			}
		}
	}
	if m := f.meta(fxCalendar, "dev"); m.State == nsPartial && !strings.Contains(m.Error, " in use by ") && !strings.Contains(m.Error, " is being ") && !strings.Contains(m.Error, " under way") && !strings.Contains(m.Error, " was cut off") {
		t.Errorf("dev's data: %+v", m)
	}
	if err := seed(true); err != nil || f.meta(fxCalendar, "dev").State != nsSeeded { // nothing is left in the way
		t.Errorf("a stopped seed afterwards: %v %+v", err, f.meta(fxCalendar, "dev"))
	}
	for name := range calVolumes {
		if got := f.files("dev", name); strings.Count(got, "set/") != files {
			t.Errorf("dev's %s afterwards: %s", name, got)
		}
	}
}

// setsIn counts the files of the sets in an archive, by volume.
func setsIn(t *testing.T, f *actFx, body []byte) map[string]int {
	t.Helper()
	out := map[string]int{}
	tr := tar.NewReader(bytes.NewReader(unsealWith(f.b)(t, body)))
	for {
		h, err := tr.Next()
		if err != nil {
			return out // (its end: an archive that is cut doesn't unseal)
		}
		if vol, _, ok := strings.Cut(h.Name, "/set/"); ok {
			out[vol]++
		}
	}
}
