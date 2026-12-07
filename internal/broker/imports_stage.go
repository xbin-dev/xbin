package broker

// imports_stage.go — what a fetched version holds, read out of its stage
// (D288): the tile's manifest and pages as resolve and the import's plan
// show them, why a folder isn't a tile, and the targets its manifest uses
// that this workspace doesn't have. Split from imports.go for its size.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/jsonc"
	"github.com/xbin-dev/xbin/internal/registry"
)

// stageTile is what the folder a fetch left in a stage declares, read with
// confined git (D78) from the stage's own commit: nothing of it is trusted
// beyond being shown, and the import itself reads the checkpoint again.
type stageTile struct {
	hasManifest, hasIndex bool
	hasNative             bool // a native.js at its top
	manifest              registry.Manifest
	manifestErr           string
	scope                 *registry.ScopeManifest
	notes                 []string
}

const stageFileMax = 1 << 20

// readStage reads xbin.json, index.html and scope.json at the top of the
// tree at gitsrc.RefNext in st: which are there (one ls-tree), and the two
// manifests' content (cat-file of a regular file's blob; a link there is
// named and left for the import to read).
func (b *Broker) readStage(ctx context.Context, st gitsrc.Stage) (stageTile, error) {
	var out stageTile
	git := func(max int, args ...string) ([]byte, error) {
		return confine.GitBytes(ctx, confine.Cmd{Root: b.Reg.Root, Dir: st.Dir, ReadOnlyDir: true, Timeout: time.Minute,
			MaxOutput: max + 1, Truncate: true, Env: []string{"GIT_NO_LAZY_FETCH=1"}}, args...)
	}
	listing, err := git(64<<10, "ls-tree", "-z", gitsrc.RefNext, "--", "xbin.json", "index.html", "scope.json", "native.js")
	if err != nil {
		return out, fmt.Errorf("reading the fetched version: %s", firstLine(err.Error()))
	}
	mode := map[string]string{}
	for _, rec := range strings.Split(string(listing), "\x00") {
		head, name, ok := strings.Cut(rec, "\t")
		if f := strings.Fields(head); ok && len(f) == 3 && f[1] == "blob" {
			mode[name] = f[0]
		}
	}
	regular := func(name string) bool { return mode[name] == "100644" || mode[name] == "100755" }
	read := func(name string, into any) string {
		blob, err := git(stageFileMax, "cat-file", "blob", gitsrc.RefNext+":"+name)
		switch {
		case err != nil:
			return name + " can't be read"
		case len(blob) > stageFileMax:
			return fmt.Sprintf("%s is larger than %d bytes", name, stageFileMax)
		}
		if err := jsonc.Unmarshal(blob, into); err != nil {
			return name + " doesn't parse"
		}
		return ""
	}
	out.hasManifest, out.hasIndex, out.hasNative = mode["xbin.json"] != "", mode["index.html"] != "", mode["native.js"] != ""
	switch {
	case regular("xbin.json"):
		if out.manifestErr = read("xbin.json", &out.manifest); out.manifestErr != "" {
			out.manifest = registry.Manifest{}
		}
	case out.hasManifest:
		// what runs a tile follows the link to another file of the tree: the
		// tile shown here must be the one that runs, so it is no tile to
		// import (the checkpoint store refuses it too, admit_trees.go)
		out.manifestErr = "xbin.json is a symbolic link, and a tile's xbin.json must be a file"
	}
	for _, name := range []string{"scope.json", "native.js"} {
		if mode[name] != "" && !regular(name) && out.manifestErr == "" {
			out.manifestErr = name + " is a symbolic link, and a tile's " + name + " must be a file"
		}
	}
	if regular("scope.json") {
		sm := &registry.ScopeManifest{}
		if read("scope.json", sm) == "" {
			out.scope = sm
		}
	}
	return out, nil
}

// notATile says why what a stage holds can't be imported as a tile, with
// its refusal word; "" when it can. where names the place for people:
// "calendar in github.com/acme/tiles", or the repository alone.
func (b *Broker) notATile(t stageTile, where string) (refusal, msg string) {
	switch {
	case !t.hasManifest && !t.hasIndex:
		return "not-a-tile", where + " isn't a tile: it has no xbin.json or index.html."
	case t.manifestErr != "":
		return "not-a-tile", where + " can't be imported: its " + t.manifestErr + "."
	case (&registry.Component{Manifest: t.manifest}).HasBackend() && !confine.Isolated():
		return "isolation", deployments.ImportIsolationMsg
	}
	return "", ""
}

// sourcePlace names a source's place for people: the folder in the
// repository, or the repository.
func sourcePlace(src gitsrc.Source) string {
	repo := strings.TrimSuffix(src.Spec, "/"+src.Folder)
	if src.Folder == "" || repo == src.Spec {
		return src.Spec
	}
	return src.Folder + " in " + repo
}

// missingTargets are the uses of code about to become tile that exist
// nowhere in the workspace (missingUse), by target.
func (b *Broker) missingTargets(tile string, uses []registry.Use, own *registry.ScopeManifest) []string {
	var out []string
	for _, u := range uses {
		if b.missingUse(u.Target, tile, own) != "" && !slices.Contains(out, u.Target) {
			out = append(out, u.Target)
		}
	}
	return out
}

// MissingImportUses is the deployments plane's question before it installs
// a version by itself (deployments.ImportHooks.MissingUses): the targets it
// uses that exist nowhere in the workspace.
func (b *Broker) MissingImportUses(tile string, uses []registry.Use, own *registry.ScopeManifest) []string {
	return b.missingTargets(tile, uses, own)
}

func missingUsesMsg(targets []string) string {
	lines := make([]string, len(targets))
	for i, t := range targets {
		lines[i] = "It can't be imported: it uses " + t + ", which doesn't exist in this workspace."
	}
	return strings.Join(lines, "\n")
}
