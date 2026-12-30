package deps

// workreads.go — which go.mod files of the workspace a build reads, and which
// published modules those ask for: what the runner looks at again before it
// takes a build to be still good, and what tells whether the server's shared
// modules are all that a build needs (internal/runner, uptodate.go and
// gocaches.go).

import (
	"path"
	"path/filepath"
	"slices"
)

// ModuleDir is a module that a build takes from a directory.
type ModuleDir struct {
	Path string // its module path
	Dir  string // absolute
}

// Reads answers the modules w's build takes from directories: those its
// go.work uses, and those that a replace line of the go.work or of a used
// go.mod puts in a module's place (the SDK is one). published are the others
// that the used go.mod files require, as "path version", sorted.
func (w Work) Reads() (dirs []ModuleDir, published []string) {
	var replaces []replaceDirective // with absolute directories
	for _, l := range parseModLines(w.GoWork) {
		if r, ok := parseReplace(l.args); ok && l.verb == "replace" {
			replaces = append(replaces, r)
		}
	}
	mods := make([]goMod, len(w.Uses))
	used := map[string]bool{}
	for i, m := range w.Uses {
		mods[i], _ = readGoModIn(m)
		used[mods[i].Path] = true
		dirs = append(dirs, ModuleDir{Path: mods[i].Path, Dir: filepath.Clean(m.Dir)})
		for _, r := range mods[i].Replaces {
			if r.dir() && !filepath.IsAbs(filepath.FromSlash(r.New)) {
				r.New = path.Join(filepath.ToSlash(m.Dir), r.New)
			}
			replaces = append(replaces, r)
		}
	}
	for _, r := range replaces {
		if d := (ModuleDir{Path: r.Old, Dir: filepath.Clean(filepath.FromSlash(r.New))}); r.dir() && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	for _, m := range mods {
		for p, v := range m.Requires {
			if used[p] {
				continue
			}
			for _, only := range []string{v, ""} { // a replace of this version comes before one of every version
				if i := slices.IndexFunc(replaces, func(r replaceDirective) bool { return r.Old == p && r.OldVersion == only }); i >= 0 {
					p, v = replaces[i].New, replaces[i].NewVersion // no version: a directory's
					break
				}
			}
			if v != "" {
				published = append(published, p+" "+v)
			}
		}
	}
	slices.Sort(published)
	return dirs, slices.Compact(published)
}

// RequireLines are the modules a go.mod requires, as Reads names them.
func RequireLines(gomod []byte) []string {
	var out []string
	for p, v := range parseGoMod(gomod).Requires {
		out = append(out, p+" "+v)
	}
	slices.Sort(out)
	return out
}
