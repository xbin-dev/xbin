package runner

// buildreads.go — what a Go build read: the files and directories that a
// start looks at again before it takes the tile's last build to be still good
// (uptodate.go). The go command says which packages the build compiles and
// which files each is made of; what it looks for beside them is added here as
// it finds packages and embedded files (cmd/go/internal/modload dirInModule,
// cmd/go/internal/load resolveEmbed). A file that must stay missing counts as
// much as one that must stay as it is.
//
// Go's own library and the modules it downloaded are left out. The library is
// the toolchain's, whose programs and version are looked at. A downloaded
// module is what the go.sum files say, and those are looked at; the go
// command doesn't look at its files again either once it has unpacked them.
// Whoever could change them there is a build of this very tile (its module
// cache is bound into no other sandbox), and what a build of it can write it
// can compile into its binary as well.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/fsutil"
)

// goListed is what `go list` says of one package of a build.
type goListed struct {
	Dir, ImportPath, Name string
	Standard              bool
	Module                *struct{ Dir string }

	// every list of files the go command makes of a package's directory. A
	// file it leaves out for its build constraints was read for them, and a
	// test's first lines are read too: one that isn't Go fails the build.
	GoFiles, CgoFiles, IgnoredGoFiles, InvalidGoFiles, IgnoredOtherFiles,
	CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles, SysoFiles,
	TestGoFiles, XTestGoFiles, EmbedFiles []string

	EmbedPatterns []string
}

// readsFields are goListed's, for go list's -json.
const readsFields = "Dir,ImportPath,Name,Standard,Module,GoFiles,CgoFiles,IgnoredGoFiles,InvalidGoFiles,IgnoredOtherFiles," +
	"CFiles,CXXFiles,MFiles,HFiles,FFiles,SFiles,SwigFiles,SwigCXXFiles,SysoFiles,TestGoFiles,XTestGoFiles,EmbedFiles,EmbedPatterns"

func (p goListed) files() []string {
	return slices.Concat(p.GoFiles, p.CgoFiles, p.IgnoredGoFiles, p.InvalidGoFiles, p.IgnoredOtherFiles,
		p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.FFiles, p.SFiles, p.SwigFiles, p.SwigCXXFiles, p.SysoFiles,
		p.TestGoFiles, p.XTestGoFiles, p.EmbedFiles)
}

// buildReads are the paths a build read, absolute.
type buildReads struct {
	files map[string]bool // each a file that is there (true), or that may be missing and was looked for (false)
	dirs  map[string]bool // directories whose entries it read, in the same way
}

// readsMax bounds how much is written down of one build. A tile past it
// builds at every start, as all did.
const readsMax = 20000

func (b *buildReads) add(m map[string]bool, there bool, paths ...string) {
	for _, p := range paths {
		m[p] = m[p] || there
	}
}

// readsOf is what a build read, from the go command's list of its packages,
// the modules it takes from directories (deps.Work.Reads) and beyond, which
// says of a package's directory that it is Go's own or a downloaded module's.
func (r *Runner) readsOf(list []byte, mods []deps.ModuleDir, beyond func(dir string) bool) (*buildReads, error) {
	b := &buildReads{files: map[string]bool{}, dirs: map[string]bool{}}
	for _, m := range mods {
		b.add(b.files, false, filepath.Join(m.Dir, "go.mod"), filepath.Join(m.Dir, "go.sum"))
	}
	for d := json.NewDecoder(bytes.NewReader(list)); ; {
		var p goListed
		if err := d.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		if p.Standard {
			continue
		}
		// another module of the workspace could hold the package too, and the
		// go command looked there: the import would be ambiguous
		for _, m := range mods {
			if rest, ok := strings.CutPrefix(p.ImportPath+"/", m.Path+"/"); ok && (p.Module == nil || filepath.Clean(p.Module.Dir) != m.Dir) {
				at := filepath.Join(m.Dir, filepath.FromSlash(rest))
				b.add(b.dirs, false, at)
				b.goModsOnWay(at, m.Dir)
			}
		}
		if !filepath.IsAbs(p.Dir) {
			return nil, fmt.Errorf("go list: package %s is in %q", p.ImportPath, p.Dir)
		}
		if beyond(p.Dir) {
			continue
		}
		b.add(b.dirs, true, p.Dir)
		for _, f := range p.files() {
			b.add(b.files, true, filepath.Join(p.Dir, filepath.FromSlash(f)))
		}
		if p.Name == "main" { // the profile it is compiled with, where there is one
			b.add(b.files, false, filepath.Join(p.Dir, "default.pgo"))
		}
		if p.Module != nil {
			b.goModsOnWay(p.Dir, p.Module.Dir)
		}
		if len(p.EmbedPatterns) > 0 {
			dirs, err := r.embedDirs(p.Dir, p.EmbedPatterns)
			if err != nil {
				return nil, err
			}
			b.add(b.dirs, true, dirs...)
		}
		for _, f := range p.EmbedFiles { // …and what it embeds would be another module's
			b.goModsOnWay(filepath.Join(p.Dir, filepath.FromSlash(path.Dir(f))), p.Dir)
		}
		if len(b.files)+len(b.dirs) > readsMax {
			return nil, fmt.Errorf("it read more than %d files", readsMax)
		}
	}
	return b, nil
}

// goModsOnWay adds the go.mod of each directory from dir up to above, without
// that one: with one there, dir would be of another module than above.
func (b *buildReads) goModsOnWay(dir, above string) {
	above = filepath.Clean(above)
	for d := filepath.Clean(dir); d != above && within(d, above); d = filepath.Dir(d) {
		b.add(b.files, false, filepath.Join(d, "go.mod"))
	}
}

// embedDirs are the directories whose entries decide what the patterns of
// `//go:embed` lines in the package at dir match: a file put into one of them
// is embedded too.
func (r *Runner) embedDirs(dir string, patterns []string) (out []string, err error) {
	seen := 0
	for _, pattern := range patterns {
		pattern, all := strings.CutPrefix(pattern, "all:")
		at := []string{dir}
		for _, elem := range strings.Split(pattern, "/") {
			var next []string
			for _, d := range at {
				if strings.ContainsAny(elem, `*?[\`) {
					out = append(out, d)
				}
				subs, err := r.dirsIn(d, &seen)
				if err != nil {
					return nil, err
				}
				for _, name := range subs {
					if ok, _ := path.Match(elem, name); ok {
						next = append(next, filepath.Join(d, name))
					}
				}
			}
			at = next
		}
		// a directory that matches is embedded whole, but for hidden names
		for len(at) > 0 {
			d := at[len(at)-1]
			at, out = at[:len(at)-1], append(out, d)
			subs, err := r.dirsIn(d, &seen)
			if err != nil {
				return nil, err
			}
			for _, name := range subs {
				if all || !strings.ContainsAny(name[:1], "._") {
					at = append(at, filepath.Join(d, name))
				}
			}
		}
	}
	return out, nil
}

// embedMax is how many entries of directories embedDirs looks through: how
// many there are is the tile's to say.
const embedMax = 500000

// dirsIn are the names of the directories in d, counting all its entries in
// seen. (A file that matches a pattern is among the package's files.)
func (r *Runner) dirsIn(d string, seen *int) (names []string, err error) {
	f, err := r.openRead(d)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for {
		ents, err := f.ReadDir(256)
		for _, e := range ents {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
		if *seen += len(ents); *seen > embedMax {
			return nil, errors.New("it embeds from more files than are looked through")
		}
		if errors.Is(err, io.EOF) {
			return names, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// openRead opens p, a file or a directory that a build read: in the workspace
// or in the SDK, never through a link beneath either, which a tile's writers
// could have made (D257). It is opened rather than asked about: that is when
// a network file system looks whether what it knows of a file is still so.
func (r *Runner) openRead(p string) (*os.File, error) {
	root := r.Root
	if !within(p, root) {
		sdk, err := filepath.Abs(deps.SDKPath())
		if err != nil || !within(p, sdk) {
			return nil, fmt.Errorf("%s is neither in the workspace nor in the SDK", p)
		}
		root = sdk
	}
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return nil, err
	}
	return fsutil.OpenNoSymlinks(root, rel)
}

// paths are all of them, for one look at each.
func (b *buildReads) paths() []string {
	return slices.AppendSeq(slices.Collect(maps.Keys(b.files)), maps.Keys(b.dirs))
}

// there reports whether the go command found something at p.
func (b *buildReads) there(p string) bool { return b.files[p] || b.dirs[p] }
