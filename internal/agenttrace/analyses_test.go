package agenttrace

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// covers D356 (stage B) — the analyses of a captured session: sealed under
// the capture's person's key (no plaintext of what they quote anywhere
// under the store's root), bound to the session and the analysis's id,
// bounded, unreadable while the vault is sealed, and deleted on every path
// the capture is: Drop, Close of a session whose history was not saved,
// and Forget with its caller's removal of the tree.
func TestAnalysesSealedBesideTheCapture(t *testing.T) {
	const quote = "QUOTED-WORDS-OF-THE-REQUEST-7731"
	plain := func(aid string) []byte {
		return []byte(fmt.Sprintf(`{"id":%q,"kind":"why","answer":{"claims":[{"text":"why","cites":[{"quote":%q}]}]}}`, aid, quote))
	}
	noPlain := func(t *testing.T, root string) {
		t.Helper()
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, _ := os.ReadFile(p)
			if bytes.Contains(b, []byte(quote)) || bytes.Contains(b, []byte("claims")) {
				t.Errorf("%s holds an analysis in the clear", p)
			}
			return nil
		})
	}
	live := func(t *testing.T, r *rig) string {
		key := r.session(sessA, "kim", true)
		r.call(key, "/v1/chat/completions", chatReq("main/gpt-5", "BEFORE"))
		r.store.Flush(5e9)
		return r.store.at(sessA).path
	}

	t.Run("kept sealed, read back, bound", func(t *testing.T) {
		r := newRig(t)
		path := live(t, r)
		if err := r.store.PutAnalysis(sessA, "", "b1", 1000, plain("b1")); err != nil {
			t.Fatal(err)
		}
		if err := r.store.PutAnalysis(sessA, "", "b2", 2000, plain("b2")); err != nil {
			t.Fatal(err)
		}
		noPlain(t, r.root)
		got, err := r.store.Analyses(sessA, "")
		if err != nil || len(got) != 2 || !bytes.Contains(got[0], []byte(`"b2"`)) || !bytes.Contains(got[1], []byte(`"b1"`)) {
			t.Fatalf("analyses: %q %v", got, err)
		}
		one, err := r.store.Analysis(sessA, "", "b1")
		if err != nil || !bytes.Contains(one, []byte(quote)) {
			t.Fatalf("analysis b1: %q %v", one, err)
		}
		// a file renamed to another id opens to nothing
		dir := analysesOf(path)
		if err := os.Rename(filepath.Join(dir, "0000000001000-b1.an"), filepath.Join(dir, "0000000001000-b9.an")); err != nil {
			t.Fatal(err)
		}
		if _, err := r.store.Analysis(sessA, "", "b9"); err == nil {
			t.Fatal("an analysis renamed to another id was opened")
		}
		if got, _ := r.store.Analyses(sessA, ""); len(got) != 1 {
			t.Fatalf("a renamed file was listed: %d", len(got))
		}
		// another session's key opens none of them
		r.session(sessB, "kim", true)
		r.call(r.session(sessB, "kim", false), "/v1/chat/completions", chatReq("main/gpt-5", "B"))
		r.store.Flush(5e9)
		bdir := analysesOf(r.store.at(sessB).path)
		_ = os.MkdirAll(bdir, 0o700)
		b, _ := os.ReadFile(filepath.Join(dir, "0000000002000-b2.an"))
		_ = os.WriteFile(filepath.Join(bdir, "0000000002000-b2.an"), b, 0o600)
		if _, err := r.store.Analysis(sessB, "", "b2"); err == nil {
			t.Fatal("another session's analysis was opened under this one's binding")
		}
	})

	t.Run("bounded", func(t *testing.T) {
		r := newRig(t)
		path := live(t, r)
		for i := 0; i < AnalysesKept+3; i++ {
			if err := r.store.PutAnalysis(sessA, "", fmt.Sprintf("b%d", i), int64(1000+i), plain("x")); err != nil {
				t.Fatal(err)
			}
		}
		files := analysisFiles(analysesOf(path))
		if len(files) != AnalysesKept || files[len(files)-1].aid != "b3" {
			t.Fatalf("kept %d, the oldest %v", len(files), files[len(files)-1])
		}
		if err := r.store.PutAnalysis(sessA, "", "big", 9000, bytes.Repeat([]byte("x"), MaxAnalysis+1)); err == nil {
			t.Fatal("an analysis past the bound was kept")
		}
	})

	t.Run("the vault sealed", func(t *testing.T) {
		r := newRig(t)
		live(t, r)
		if err := r.store.PutAnalysis(sessA, "", "b1", 1000, plain("b1")); err != nil {
			t.Fatal(err)
		}
		r.vault.seal(true)
		if err := r.store.PutAnalysis(sessA, "", "b2", 2000, plain("b2")); !errors.Is(err, ErrSealed) {
			t.Fatalf("kept while sealed: %v", err)
		}
		if _, err := r.store.Analyses(sessA, ""); !errors.Is(err, ErrSealed) {
			t.Fatalf("read while sealed: %v", err)
		}
		noPlain(t, r.root)
	})

	t.Run("no capture: nothing kept", func(t *testing.T) {
		r := newRig(t)
		if err := r.store.PutAnalysis(sessA, "", "b1", 1000, plain("b1")); !errors.Is(err, ErrNotKept) {
			t.Fatalf("kept without a capture: %v", err)
		}
		if err := r.store.PutAnalysis(sessA, filepath.Join(r.root, "..", "x", sessA+Ext), "b1", 1000, plain("b1")); !errors.Is(err, ErrNotKept) {
			t.Fatalf("kept outside the root: %v", err)
		}
	})

	t.Run("deleted with the capture: Drop", func(t *testing.T) {
		r := newRig(t)
		path := live(t, r)
		r.store.Close(sessA, "t", true)
		r.store.Flush(5e9)
		if err := r.store.PutAnalysis(sessA, path, "b1", 1000, plain("b1")); err != nil {
			t.Fatal(err)
		}
		r.store.Drop(sessA, path)
		if _, err := os.Stat(analysesOf(path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("its analyses outlived the capture: %v", err)
		}
		if err := r.store.PutAnalysis(sessA, path, "b2", 2000, plain("b2")); !errors.Is(err, ErrNotKept) {
			t.Fatalf("kept after the capture was dropped: %v", err)
		}
	})

	t.Run("deleted with the capture: a session whose history was not saved", func(t *testing.T) {
		r := newRig(t)
		path := live(t, r)
		if err := r.store.PutAnalysis(sessA, "", "b1", 1000, plain("b1")); err != nil {
			t.Fatal(err)
		}
		r.store.Close(sessA, "t", false)
		r.store.Flush(5e9)
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := os.Stat(analysesOf(path)); errors.Is(err, os.ErrNotExist) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("its analyses outlived a capture that was not kept")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	t.Run("deleted with the capture: Forget and the tree's removal", func(t *testing.T) {
		r := newRig(t)
		path := live(t, r)
		if err := r.store.PutAnalysis(sessA, "", "b1", 1000, plain("b1")); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(path)
		if !strings.HasPrefix(analysesOf(path), dir+string(filepath.Separator)) {
			t.Fatalf("the analyses are not inside the capture's directory: %s", analysesOf(path))
		}
		r.store.Forget(dir)
		_ = os.RemoveAll(dir)
		if err := r.store.PutAnalysis(sessA, "", "b2", 2000, plain("b2")); !errors.Is(err, ErrNotKept) {
			t.Fatalf("kept after the tree was removed: %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("written again after the tree was removed: %v", err)
		}
	})
}
