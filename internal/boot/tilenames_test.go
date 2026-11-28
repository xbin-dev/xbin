package boot

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// The upgrade's first boot claims the storage names of a workspace built
// from what this repo ships — the scaffold, the examples, every builtin
// tile and template — with no refusal, and renames nothing: every file
// kept under today's names (vault, resources, build, terminal layers) is
// where it was, and the claims table is the one file added. A second open
// changes nothing.
func TestUpgradeClaimsShippedTreesRenamingNothing(t *testing.T) {
	quiet(t)
	ws := filepath.Join(t.TempDir(), "ws")
	if err := InitWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for src, dst := range map[string]string{"examples": "apps", "builtin-tiles": "apps", "builtin-templates": "templates"} {
		ents, err := os.ReadDir(filepath.Join(repo, src))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if e.IsDir() {
				copyDir(t, filepath.Join(repo, src, e.Name()), filepath.Join(ws, dst, e.Name()))
			}
		}
	}
	// the state a workspace keeps under today's names, before the upgrade
	pre, err := registry.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	comps := pre.Components()
	if len(comps) < 15 {
		t.Fatalf("fixture: %d components", len(comps))
	}
	for _, c := range comps {
		if c.Sealed {
			continue
		}
		ck := util.CompKey(c.Path)
		for _, rel := range []string{"data/vault/" + ck + ".json", ".xbin/build/" + ck + "/bin", ".xbin/term/" + ck + "/upper/etc/x", "data/prefs/" + util.CompKey("alice") + "/" + ck + ".json"} {
			writeFile(t, filepath.Join(ws, filepath.FromSlash(rel)), "{}")
		}
	}
	for s := range pre.Scopes() {
		writeFile(t, filepath.Join(ws, "data", "resources", util.ScopeKey(s), "db", "x"), "x")
	}
	// a terminal layer of a directory inside each tile, as sessions there
	// made them before (named CompKey(directory)): kept on disk, never
	// mounted again
	var subdirs []string
	for _, c := range comps {
		ents, _ := os.ReadDir(c.Dir)
		for _, e := range ents {
			sub := c.Path + "/" + e.Name()
			if _, isComp := pre.Component(sub); e.IsDir() && !isComp && util.ComponentPathOK(sub) && !c.Sealed {
				subdirs = append(subdirs, sub)
				writeFile(t, filepath.Join(ws, ".xbin", "term", util.CompKey(sub), "upper", "etc", "x"), "x")
				break
			}
		}
	}
	if len(subdirs) < 5 {
		t.Fatalf("fixture: %d sub-directories", len(subdirs))
	}
	tableFile := filepath.Join(ws, "data", "tile-names.json")
	if err := os.Remove(tableFile); err != nil { // as it was before the upgrade
		t.Fatal(err)
	}
	before := names(t, ws)

	r, err := registry.Open(ws) // the upgrade's first scan
	if err != nil {
		t.Fatal(err)
	}
	if nr := r.NameRefusals(); len(nr) != 0 {
		t.Fatalf("a shipped workspace has refusals: %+v", nr)
	}
	if got := len(r.Components()); got != len(comps) {
		t.Fatalf("%d components registered, %d before", got, len(comps))
	}
	for _, c := range r.Components() {
		if _, elsewhere := r.NameHolder(c.Path); elsewhere {
			t.Errorf("%s doesn't own its name", c.Path)
		}
	}
	for _, sub := range subdirs { // a sub-directory's terminal starts on a layer of its own, once (fourth review A2)
		if k, ok := r.LayerKey(sub); !ok || k == util.CompKey(sub) {
			t.Errorf("%s mounts its old layer: %q %v", sub, k, ok)
		}
	}
	if _, n := r.UnexplainedLayers(); n != len(subdirs) {
		t.Errorf("%d old layers counted, want %d", n, len(subdirs))
	}
	if u := r.UnexplainedState(); len(u) != len(subdirs) {
		t.Errorf("a shipped workspace has unexplained state beyond the old layers: %v", u)
	}
	after := names(t, ws)
	for _, n := range before {
		if !slices.Contains(after, n) {
			t.Errorf("%s is gone after the upgrade's first scan", n)
		}
	}
	var added []string
	for _, n := range after {
		if !slices.Contains(before, n) {
			added = append(added, n)
		}
	}
	if !slices.Equal(added, []string{"data/tile-names.json"}) {
		t.Errorf("the first scan added %v; only the claims table may be new", added)
	}
	table, _ := os.ReadFile(tableFile)
	if _, err := registry.Open(ws); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(tableFile); string(again) != string(table) {
		t.Error("a second open rewrote the table")
	}
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == ".git" {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// names lists every file under data/ and .xbin/, sorted.
func names(t *testing.T, ws string) []string {
	t.Helper()
	var out []string
	for _, top := range []string{"data", ".xbin"} {
		_ = filepath.WalkDir(filepath.Join(ws, top), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(ws, p)
				if !strings.HasSuffix(rel, ".tmp") {
					out = append(out, filepath.ToSlash(rel))
				}
			}
			return nil
		})
	}
	slices.Sort(out)
	return out
}
