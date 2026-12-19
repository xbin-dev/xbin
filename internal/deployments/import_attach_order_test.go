package deployments

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// covers D292 — a failed attach from the zero state is taken back before its
// end is told: at the moment its deploy reads failed, the tile has neither
// the checkpoint store nor the stage the attach made, so whoever sees it
// failed and attaches again never meets this attempt's undo (which would
// take the new attempt's store, stage or preparation). Before, the undo ran
// after the attempt's done, beside a retry.
func TestFailedAttachTakenBackBeforeItsEnd(t *testing.T) {
	f := newImportFx(t, true)
	f.goTile()
	n := f.repoFor(opAPI, 1, map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n"})
	f.run.set(func(r *fakeRunner) { r.fail = errors.New("go build: exit status 1") })
	tk := util.TileKey(opAPI)
	places := []string{"data/checkpoints/" + tk + ".git", ".xbin/imports/" + tk + ".git"}
	var ended bool
	var left []string
	testEnded = func(a *attempt) { // under the queue's lock: the files only
		if a.tile != opAPI {
			return
		}
		ended = true
		for _, rel := range places {
			if _, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel))); err == nil {
				left = append(left, rel)
			}
		}
	}
	t.Cleanup(func() { testEnded = nil })
	ans, err := f.attach(ownerP, n)
	if err != nil || ans.Deploy == 0 {
		t.Fatalf("the act: %+v, %v", ans, err)
	}
	if e := f.wait(opAPI, ans.Deploy); e.Result != "failed" {
		t.Fatalf("the deploy: %+v", e)
	}
	if !ended {
		t.Fatal("premise: the attempt's end wasn't seen")
	}
	if len(left) > 0 {
		t.Errorf("when the failed attach's end was told, it still held: %v", left)
	}
	if f.rec(opAPI) != nil {
		t.Errorf("a failed attach left a record: %+v", f.rec(opAPI))
	}
}
