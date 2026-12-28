package deployments

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// The imported tile of the fixture and its source.
const (
	calTile = "apps/cal"
	calSpec = "example.com/acme/tiles/calendar"
)

// newImportFx is a workspace with a booted plane over the real checkpoint
// store (confined git, run directly: no isolation here) and a fake runner:
// what an import needs end to end — a stage's commit recorded, materialized,
// read and deployed — without a broker. isolated is what the plane is told
// of the host (D119h).
func newImportFx(t *testing.T, isolated bool) *opsFx {
	t.Helper()
	needGit(t)
	root := filepath.Join(t.TempDir(), "ws")
	f := &opsFx{t: t, root: root, iso: isolated, run: &fakeRunner{}, st: newFakeStore(root)}
	f.write(opSite+"/xbin.json", `{}`)
	f.write(opSite+"/index.html", "<h1>site</h1>")
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	f.reg, f.hub = reg, events.NewHub()
	f.bootReal()
	return f
}

// bootReal builds and boots a new plane over the same workspace and the real
// store: xbind restarting.
func (f *opsFx) bootReal() *Plane {
	f.t.Helper()
	p := &Plane{Root: f.root, Reg: f.reg, Hub: f.hub, Run: f.run, isolated: func() bool { return f.iso }}
	f.reg.PinnedPrimary, f.reg.NextScopes = p.PinnedPrimary, p.NextScopes
	f.evs = tapeOf(f.hub)
	if err := p.Boot(); err != nil {
		f.t.Fatalf("Boot: %v", err)
	}
	f.p = p
	return p
}

// git runs host git in dir (a test's own repositories, never a tile's).
func (f *opsFx) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// fetch is what a fetch of the source leaves in tile's stage: files (path →
// content) are committed on top of the source's repository — a directory of
// the test's own, made on the first call — and the commit's folder ("" is
// the root) becomes a parentless carrier commit at refs/xbin/import/next.
func (f *opsFx) fetch(tile string, files map[string]string, folder string) (gitsrc.Fetched, gitsrc.Stage) {
	f.t.Helper()
	up := filepath.Join(filepath.Dir(f.root), "upstream-"+util.TileKey(tile))
	fresh := false
	if _, err := os.Stat(up); err != nil {
		fresh = true
	}
	for rel, body := range files {
		p := filepath.Join(up, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
	if fresh {
		f.git(up, "init", "-q", "-b", "main")
	}
	f.git(up, "add", "-A")
	f.git(up, "-c", "user.email=a@example.com", "-c", "user.name=Ana", "commit", "-q", "--allow-empty", "-m", "Fix the week view")
	st := ImportStage(f.root, tile)
	if _, err := os.Stat(st.Dir); err != nil {
		if err := os.MkdirAll(st.Dir, 0o755); err != nil {
			f.t.Fatal(err)
		}
		f.git(st.Dir, "init", "-q", "--bare")
	}
	f.git(st.Dir, "fetch", "-q", up, "HEAD")
	spec := "FETCH_HEAD^{tree}"
	if folder != "" {
		spec = "FETCH_HEAD:" + folder
	}
	out := gitsrc.Fetched{Ref: gitsrc.RefNext}
	out.Commit = f.git(up, "rev-parse", "HEAD")
	out.Subject, out.Committed = "Fix the week view", "2026-12-05T10:00:00Z"
	out.Tree = f.git(st.Dir, "rev-parse", spec)
	carrier := f.git(st.Dir, "-c", "user.email=import@xbin.invalid", "-c", "user.name=xbin import", "commit-tree", out.Tree, "-m", "Import "+calSpec+"@"+out.Commit[:7])
	f.git(st.Dir, "update-ref", gitsrc.RefNext, carrier)
	return out, st
}

func impSource(folder string) gitsrc.Source {
	return gitsrc.Source{Spec: calSpec, URL: "https://example.com/acme/tiles", Folder: folder,
		Follow: gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}}
}

// mkTile makes tile's empty directory, as the creation route does.
func (f *opsFx) mkTile(tile string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Join(f.root, filepath.FromSlash(tile)), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

// create imports files as tile and starts it, waiting for its first deploy.
func (f *opsFx) create(tile string, files map[string]string) *CreatedImport {
	f.t.Helper()
	f.mkTile(tile)
	fetched, st := f.fetch(tile, files, "")
	c, err := f.p.CreateImport(context.Background(), NewImport{Tile: tile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana", Via: "session"})
	if err != nil {
		f.t.Fatalf("CreateImport(%s): %v", tile, err)
	}
	c.Start()
	f.wait(tile, c.Deploy)
	return c
}

// install fetches files as tile's next version and installs it, waiting for
// the deploy; it answers the version and InstallImport's error.
func (f *opsFx) install(tile string, files map[string]string, o ImportInstall) (gitsrc.Fetched, int64, error) {
	f.t.Helper()
	fetched, st := f.fetch(tile, files, "")
	id, err := f.p.InstallImport(context.Background(), tile, fetched, st, o)
	if err == nil && id != 0 {
		f.wait(tile, id)
	}
	return fetched, id, err
}

// mainTree is the checkpoint tile's main is pinned to.
func (f *opsFx) mainTree(tile string) string {
	f.t.Helper()
	rec := f.rec(tile)
	if rec == nil || rec.Deployments[util.MainDeployment].Checkpoint == nil {
		f.t.Fatalf("%s has no pinned main", tile)
	}
	return *rec.Deployments[util.MainDeployment].Checkpoint
}

// served reads rel from the tree tile's main serves.
func (f *opsFx) served(tile, rel string) string {
	f.t.Helper()
	c, ok := f.reg.Component(tile)
	if !ok {
		f.t.Fatalf("%s isn't registered", tile)
	}
	root, pinned, err := f.p.CodeRoot(c, "")
	if err != nil || !pinned {
		f.t.Fatalf("CodeRoot(%s): %q pinned %v, %v", tile, root, pinned, err)
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

// wsFiles lists every file and directory under the workspace root, for
// "nothing was left behind".
func wsFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel, _ := filepath.Rel(root, p); rel != "." {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func importLog(f *opsFx, tile string) []checkpoint.LogEntry {
	f.t.Helper()
	les, _, err := checkpoint.New(f.root).Log(context.Background(), tile, checkpoint.LogQuery{})
	if err != nil {
		f.t.Fatal(err)
	}
	return les
}
