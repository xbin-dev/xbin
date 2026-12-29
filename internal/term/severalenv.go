package term

// severalenv.go — what the sandbox of a session on several tiles has for
// each of them (several.go): its token, in XBIN_TILES; git's credential for
// that tile's checkpoint repository; the checkpoint remote, in that tile's
// own repository and no other; and room for the work of several in its
// memory cap. A session on one tile has none of this: its environment is
// what it always was.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vm"
)

// gitFilesPath is where a session on several tiles finds the git
// configuration of each of them that has a checkpoint remote.
const gitFilesPath = "/opt/xbin/git"

// severalKit is what sandboxShell adds for a session on several tiles.
type severalKit struct{ dir string }

// drop removes what the kit keeps on the host.
func (k *severalKit) drop() {
	if k.dir != "" {
		_ = os.RemoveAll(k.dir)
	}
}

// allow is where the kit's own files are, for the sandbox's read guard.
func (k *severalKit) allow() []string {
	if k.dir == "" {
		return nil
	}
	return []string{gitFilesPath}
}

// outfit gives a session on several tiles its environment and the binds
// that go with it; both as they are for a session on one. token is the
// first tile's.
func (k *severalKit) outfit(m *Manager, o openOpts, rel, token string, env []string, binds []sandbox.Bind) ([]string, []sandbox.Bind, error) {
	if len(o.others) == 0 {
		return env, binds, nil
	}
	env = append(env, tilesEnv(o, rel, token))
	if m.BxPath != "" { // which tile a command means is bx's to decide (cmd/bx several.go): an older base image's doesn't know
		binds = append(binds, sandbox.Bind{Src: m.BxPath, Dst: "/usr/local/bin/bx", RO: true}) // bind-ok: the daemon's own bx, located at boot beside xbind
	}
	at := slices.IndexFunc(env, func(e string) bool { return strings.HasPrefix(e, "XBIN_URL=") })
	if at < 0 { // nothing of xbind's is reached: no remote, no credential
		return env, binds, nil
	}
	url := strings.TrimPrefix(env[at], "XBIN_URL=")
	env = slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, "GIT_CONFIG_") })
	pairs, files := m.severalGit(o, rel, url, token)
	if len(files) > 0 {
		dir := filepath.Join(m.Root, ".xbin", "term", "view-git-"+util.RandomToken(8)) // (view-*: what a crash leaves, the next boot removes)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		k.dir = dir
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				return nil, nil, err
			}
		}
		// the directory was made above, in xbind's own .xbin/term, and is given to this sandbox read-only
		binds = append(binds, sandbox.Beneath(filepath.Join(m.Root, ".xbin", "term"), dir, gitFilesPath, true))
	}
	if len(pairs) > 0 {
		env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(pairs)))
		for i, p := range pairs {
			env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, p[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, p[1]))
		}
	}
	return env, binds, nil
}

// tilesEnv is XBIN_TILES: a JSON object from each tile to its token, ""
// for one without the tile API.
func tilesEnv(o openOpts, rel, token string) string {
	by := map[string]string{o.onTile(rel): token}
	for _, t := range o.others {
		by[t.tile] = t.token
	}
	b, _ := json.Marshal(by)
	return "XBIN_TILES=" + string(b)
}

// severalGit is git's configuration for o's tiles as pairs of its
// environment, and the files they name in gitFilesPath. xbind's address is
// written http://xbin in every repository, as for one tile, and a fetch of
// one of xbind's own repositories carries a token of the session. What is
// one tile's alone is so only for that tile: its checkpoint repository is
// fetched with its own token (a header set for a longer URL adds to the
// one set for a shorter, so an empty one first clears it), and its
// `xbin-deploy` remote is there in its own repository only — a file git
// includes where the repository is that tile's. In any other, `git fetch
// xbin-deploy` would bring this tile's history into it.
func (m *Manager) severalGit(o openOpts, rel, url, token string) (pairs [][2]string, files map[string]string) {
	files = map[string]string{}
	type held struct{ tile, token string }
	all := []held{{o.onTile(rel), token}}
	for _, t := range o.others {
		all = append(all, held{t.tile, t.token})
	}
	any := slices.IndexFunc(all, func(h held) bool { return h.token != "" })
	if any < 0 {
		return nil, nil
	}
	pairs = append(pairs, [2]string{"url." + url + "/.insteadOf", "http://xbin/"},
		[2]string{"http." + url + "/.extraHeader", "Authorization: Bearer " + all[any].token})
	for i, h := range all {
		if h.token == "" {
			continue
		}
		remote := checkpointRemoteURL(h.tile)
		at := "http." + url + "/" + strings.TrimPrefix(remote, "http://xbin/") + ".extraHeader"
		pairs = append(pairs, [2]string{at, ""}, [2]string{at, "Authorization: Bearer " + h.token})
		if m.HasDeploymentRecord == nil || !m.HasDeploymentRecord(h.tile) {
			continue
		}
		name := strconv.Itoa(i) + ".gitconfig"
		files[name] = "[remote \"xbin-deploy\"]\n\turl = \"" + remote + "\"\n" +
			"\tfetch = +refs/heads/deploy/*:refs/deploy/*\n\tfetch = +refs/heads/import/*:refs/import/*\n"
		git := gitPattern(filepath.Join(m.Root, filepath.FromSlash(h.tile), ".git"))
		for _, dir := range []string{git, git + "/"} { // the repository, and its work trees elsewhere
			pairs = append(pairs, [2]string{"includeIf.gitdir:" + dir + ".path", gitFilesPath + "/" + name})
		}
	}
	return pairs, files
}

// gitPattern is path as git's gitdir: condition matches it, itself alone.
func gitPattern(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

// vmOwner is whose the VM of the session o opens is in the VM budget: its
// directory's, as rel says it, or, on several tiles, no tile's (vm.Several).
func (o openOpts) vmOwner(rel string) string {
	if len(o.others) > 0 {
		return vm.Several
	}
	return rel
}

// maxCapTiles is how many tiles' work a session's memory cap makes room for.
const maxCapTiles = 4

// severalLeaf is a restricted session's cgroup leaf: a tile's caps, with
// the memory of as many tiles as it has, up to maxCapTiles — it builds and
// tests them in one sandbox, where the same work in a session on each had a
// cap for each.
func (m *Manager) severalLeaf(leaf string, pid, tiles int) {
	if c, ok := m.Cgroup.(interface {
		AddTimes(name string, pid, times int)
	}); ok && tiles > 1 {
		c.AddTimes(leaf, pid, min(tiles, maxCapTiles))
		return
	}
	m.Cgroup.Add(leaf, pid)
}
