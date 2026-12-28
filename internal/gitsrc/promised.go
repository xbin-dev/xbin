package gitsrc

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// promised marks every pack of a stage as the promisor's (an empty
// pack-….promisor beside it), as git marks those it fetched with a filter:
// everything in a stage's packs came from the repository it is a partial
// clone of. Asked before each fetch, so a pack a whole fetch brought
// (--no-filter), and one a release before this left, is marked by the time
// it matters.
//
// It matters to index-pack: it takes objects of an unmarked pack that a
// pack fetched with a filter links to for ones made here, and has `git
// pack-objects` pack them again — which walks their history
// without regard to where a shallow fetch ended, meets a parent the stage
// was never given and aborts (BUG: "should_include_obj should only be
// called on existing objects"; seen of git 2.53, the base image's, and 2.98). The
// history asked for came again with every file of it, and the abort waited
// for the host's core dump handler.
func promised(stageDir string) error {
	dir := filepath.Join(stageDir, "objects", "pack")
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	marked := map[string]bool{}
	for _, e := range ents {
		if name, ok := strings.CutSuffix(e.Name(), ".promisor"); ok {
			marked[name] = true
		}
	}
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".pack")
		if !ok || marked[name] {
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, name+".promisor"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}
