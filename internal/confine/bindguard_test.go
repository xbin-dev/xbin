package confine

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The class the audit of 2026-11-27 found (D257): a sandbox's bind, or a
// confined run's working directory, named by a host path that a sandbox
// can write a component of — a tile's directory, a directory in one, a
// nested tile, a file inside a resource. mount(2) follows a link in every
// component, so whatever checked the path earlier, a link put there before
// the init mounts shows another host path in the sandbox: xbind's data/,
// everyone's homes/, the owner token.
//
// Such a path is named with the root it lies in — sandbox.Bind's Sub
// (sandbox.Beneath), confine's Cmd.Root, ROIn, RWIn, AtIn, GitIn, GitReadIn
// — and walked from it without following a link. This test keeps daemon
// and CLI code (internal/, cmd/) to that. It type-checks every package
// (go/types over `go list -export`'s export data), so what a value IS
// decides, whatever it is called. It fails for every place that names a
// bind source or a confined directory by a plain path:
//
//   - a sandbox.Bind literal with a Src and no Sub (or without keys) — by
//     any name: an alias of the type, a dot-import, an element of a slice
//     or a map whose type is elided;
//   - a Bind that follows its last link (Follow), in a literal or set later;
//   - a write to a Bind's Src or Sub and to a Cmd's Dir, DirFrom or Root,
//     wherever the value sits (a variable, a field of a field, through a
//     pointer, a struct that embeds one), and the address of one taken;
//   - a confine.Cmd literal with a Dir or DirFrom and no Root (or without
//     keys);
//   - a conversion to sandbox.Bind or confine.Cmd (a twin type's value);
//   - any use of a wrapper (bindWrappers): a function, or a field that
//     holds one, that takes a plain path from its caller — confine.RO, RW,
//     At, Git, GitRead, DiskUsage, RemoveAll and CopyTree, and the daemon's
//     own helpers over them
//
// unless it says why EVERY component of the path is xbind's or the host's
// own — never one a sandbox can write or replace — in a comment on its
// lines or the two above: `// bind-ok: <why>`. A reviewer of a new bind-ok
// asks one question of each directory on the path: who can rename an entry
// in it? (A sandbox may write INSIDE what is bound; the path to it is what
// counts.)
//
// A bind-ok vouches for a path where the path is chosen. One that sits in a
// function and vouches for that function's own string parameter says "my
// caller's word" — so the function must be a listed wrapper, and then each
// of its callers is checked in its turn. The test fails for an exemption
// of a parameter in a function that is not listed.
//
// What it does not see: a root chosen wrongly for Beneath or Cmd.Root; a
// Bind that reaches a Spec by reflection, unsafe or a JSON round trip; a
// path that flows through a local variable from a parameter (the rule
// above reads the expression at the site). The sandbox's init is the other
// line: it opens every source once and mounts what it opened
// (sandbox.bindSource).
func TestNoPlainBind(t *testing.T) {
	w := guardWorld(t)
	var bad []string
	declared := map[string]bool{} // the functions and fields that exist, for a listed wrapper that no longer does
	for _, p := range w.pkgs {
		var files []*ast.File
		for _, name := range append(append([]string{}, p.GoFiles...), p.CgoFiles...) {
			f, err := parser.ParseFile(w.fset, filepath.Join(p.Dir, name), nil, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		pkg, info, err := w.check(p.ImportPath, files)
		if err != nil {
			t.Fatalf("type-check %s: %v", p.ImportPath, err)
		}
		declare(pkg, info, declared)
		for _, f := range plainBindsIn(w.fset, files, info) {
			rel, _ := filepath.Rel(w.root, f)
			bad = append(bad, filepath.ToSlash(rel))
		}
	}
	if len(w.pkgs) < 60 {
		t.Fatalf("checked %d packages under internal/ and cmd/: the listing is broken", len(w.pkgs))
	}
	for name := range bindWrappers {
		if !declared[name] {
			bad = append(bad, "bindWrappers lists "+name+", which is not declared any more: its uses are not checked")
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		t.Fatalf("a bind source or a confined directory is named by a plain path (D257). A path in a tile, or anywhere a "+
			"sandbox writes, takes the root it lies in — sandbox.Beneath / Bind.Sub, confine's Cmd.Root, ROIn, RWIn, AtIn, "+
			"GitIn — and a path whose every component is xbind's or the host's own says so: `// bind-ok: <why>`:\n  %s",
			strings.Join(bad, "\n  "))
	}
}

const (
	modulePath = "github.com/xbin-dev/xbin"
	sandboxPkg = modulePath + "/internal/sandbox"
	confinePkg = modulePath + "/internal/confine"
)

// bindWrappers are the functions, and the fields that hold one, that take
// a plain path from their caller and bind it or run in it: each has one
// bind-ok of its own that says "the caller's word", so every use of one is
// checked as a plain bind is. A function is named as types.Func.FullName
// has it; a field as <package path>.<type>.<field>.
var bindWrappers = wrapperSet(
	// confine's own
	"confine.RO", "confine.RW", "confine.At", "confine.Git", "confine.GitRead",
	"confine.DiskUsage", "confine.RemoveAll", "confine.CopyTree",
	// the daemon's helpers over them
	"(*broker.Broker).removeTree",
	"(*broker.Broker).sweepRestoreLeftovers",
	"broker.checkArchivedRefs",
	"(*term.Manager).removeLayer",
	"(*term.Manager).moveLayer",
	"tilesbx.Manager.copyTree",
	"tilesbx.trashQueue.remove",
	"tilesbx.usageState.du",
	"(*tilesbx.Manager).copyLayer",
	"(*tilesbx.Manager).stagedBytes",
	"boot.InitWorkspace",
	"preview.run",
	"sandbox.bindNode",
	"(*vm.Manager).image",
	"(*harness.Service).remove",
)

// rootTakers are the functions whose own bind-ok vouches for a parameter
// that is, by their contract, a root: sandbox.Beneath binds the root itself
// when the path is the root. Whether a caller's root is one whose every
// component is xbind's own is what this test cannot see.
var rootTakers = wrapperSet("sandbox.Beneath")

// notAPath names the string parameters of a wrapper that are not a path it
// binds or runs in, as <wrapper>#<index>: where a mount lands, not what is
// mounted.
var notAPath = map[string]bool{
	sandboxPkg + ".bindNode#0": true, // bindNode(newroot, p)
	confinePkg + ".At#1":       true, // At(src, dst, ro)
}

// wrapperSet expands names written from internal/ — "pkg.Func",
// "(*pkg.Type).method", "pkg.Type.field" — to the full names the checker
// has.
func wrapperSet(names ...string) map[string]bool {
	set := map[string]bool{}
	for _, n := range names {
		at := strings.LastIndex(n[:strings.Index(n, ".")], "(*") + 1
		if at > 0 {
			at++
		} else if strings.HasPrefix(n, "(") {
			at = 1
		}
		set[n[:at]+modulePath+"/internal/"+n[at:]] = true
	}
	return set
}

// listedPkg is a package as `go list -export -deps -json` prints it.
type listedPkg struct {
	ImportPath, Dir, Export string
	GoFiles, CgoFiles       []string
	DepOnly                 bool
	Error                   *struct{ Err string }
}

// world is the repository's packages and the export data of everything
// they import, listed once for the test binary.
type world struct {
	root    string
	fset    *token.FileSet
	pkgs    []listedPkg // internal/... and cmd/..., to be checked from source
	exports map[string]string
	imp     types.Importer
}

var loadWorld = sync.OnceValues(func() (*world, error) {
	root, err := filepath.Abs("../..")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Dir,GoFiles,CgoFiles,Export,DepOnly,Error", "./internal/...", "./cmd/...")
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -export: %v\n%s", err, stderr.String())
	}
	w := &world{root: root, fset: token.NewFileSet(), exports: map[string]string{}}
	for dec := json.NewDecoder(strings.NewReader(string(out))); ; {
		var p listedPkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if p.Error != nil {
			return nil, fmt.Errorf("go list: %s: %s", p.ImportPath, p.Error.Err)
		}
		w.exports[p.ImportPath] = p.Export
		if !p.DepOnly {
			w.pkgs = append(w.pkgs, p)
		}
	}
	w.imp = importer.ForCompiler(w.fset, "gc", func(path string) (io.ReadCloser, error) {
		if f := w.exports[path]; f != "" {
			return os.Open(f)
		}
		return nil, fmt.Errorf("no export data for %s", path)
	})
	return w, nil
})

func guardWorld(t *testing.T) *world {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go to list the packages with")
	}
	w, err := loadWorld()
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// check type-checks the files of package path against the export data of
// what they import.
func (w *world) check(path string, files []*ast.File) (*types.Package, *types.Info, error) {
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	var errs []error
	conf := types.Config{Importer: w.imp, FakeImportC: true, Error: func(err error) { errs = append(errs, err) }}
	pkg, _ := conf.Check(path, w.fset, files, info)
	if len(errs) > 3 {
		errs = errs[:3]
	}
	return pkg, info, errors.Join(errs...)
}

// declare notes every function, method and struct field package pkg
// declares, as bindWrappers names them.
func declare(pkg *types.Package, info *types.Info, into map[string]bool) {
	for _, obj := range info.Defs {
		if fn, isFn := obj.(*types.Func); isFn {
			into[fn.FullName()] = true
		}
	}
	for _, name := range pkg.Scope().Names() {
		tn, isType := pkg.Scope().Lookup(name).(*types.TypeName)
		if !isType {
			continue
		}
		if st, isStruct := tn.Type().Underlying().(*types.Struct); isStruct {
			for i := range st.NumFields() {
				into[pkg.Path()+"."+name+"."+st.Field(i).Name()] = true
			}
		}
	}
}

// named reports whether t, or what it points to, is the type pkg.name.
func named(t types.Type, pkg, name string) bool {
	if t == nil {
		return false
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == pkg && n.Obj().Name() == name
}

func isBindType(t types.Type) bool { return named(t, sandboxPkg, "Bind") }
func isCmdType(t types.Type) bool  { return named(t, confinePkg, "Cmd") }

// plainBindsIn lists the places in a type-checked package's files that name
// a bind source or a confined directory by a plain path without a bind-ok,
// or exempt a parameter outside a listed wrapper, each as
// "<file>:<line>: <what>".
func plainBindsIn(fset *token.FileSet, files []*ast.File, info *types.Info) []string {
	var out []string
	for _, f := range files {
		ok := map[int]bool{} // lines holding a bind-ok with a reason
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if _, why, found := strings.Cut(c.Text, "bind-ok:"); found && len(strings.TrimSpace(strings.TrimSuffix(why, "*/"))) >= 12 {
					for l := fset.Position(c.Pos()).Line; l <= fset.Position(c.End()).Line; l++ {
						ok[l] = true
					}
				}
			}
		}
		for _, d := range f.Decls {
			g := &declGuard{fset: fset, info: info, ok: ok, params: map[types.Object]bool{},
				called: map[*ast.Ident]bool{}, lhs: map[ast.Expr]bool{}}
			if fd, isFunc := d.(*ast.FuncDecl); isFunc {
				if fn, _ := info.Defs[fd.Name].(*types.Func); fn != nil {
					g.fn = fn.FullName()
				}
				g.addParams(fd.Type)
			}
			ast.Inspect(d, g.visit)
			out = append(out, g.out...)
		}
	}
	return out
}

// declGuard walks one declaration.
type declGuard struct {
	fset   *token.FileSet
	info   *types.Info
	ok     map[int]bool
	fn     string                // the enclosing function's full name ("" outside one)
	params map[types.Object]bool // its string parameters, and its function literals'
	called map[*ast.Ident]bool   // wrapper names already reported
	lhs    map[ast.Expr]bool     // selectors being assigned to
	out    []string
}

func (g *declGuard) addParams(ft *ast.FuncType) {
	if ft.Params == nil {
		return
	}
	for _, p := range ft.Params.List {
		for _, name := range p.Names {
			if obj := g.info.Defs[name]; obj != nil && types.Identical(obj.Type(), types.Typ[types.String]) {
				g.params[obj] = true
			}
		}
	}
}

// param names the string parameter that one of the path expressions
// mentions ("" when none does).
func (g *declGuard) param(paths []ast.Expr) string {
	found := ""
	for _, e := range paths {
		if e == nil {
			continue
		}
		ast.Inspect(e, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				if g.params[g.info.Uses[x]] {
					found = x.Name
				}
			case *ast.CallExpr:
				// a path joined or cleaned is still the parameter's; what
				// another function makes of a parameter (a key's directory)
				// is that function's
				sel, isSel := x.Fun.(*ast.SelectorExpr)
				if !isSel {
					return false
				}
				pkg, isPkg := g.info.Uses[baseIdent(sel.X)].(*types.PkgName)
				if !isPkg || pkg.Imported().Path() != "path/filepath" && pkg.Imported().Path() != "path" {
					return false
				}
			}
			return found == ""
		})
	}
	return found
}

func baseIdent(e ast.Expr) *ast.Ident {
	id, _ := e.(*ast.Ident)
	return id
}

// flag reports n as what, unless a bind-ok is on its lines or the two
// above; with one, the paths it vouches for must not be a parameter of a
// function that is not a listed wrapper.
func (g *declGuard) flag(n ast.Node, what string, paths ...ast.Expr) {
	pos := g.fset.Position(n.Pos())
	at := pos.Filename + ":" + strconv.Itoa(pos.Line) + ": "
	exempt := false
	for l := pos.Line - 2; l <= g.fset.Position(n.End()).Line; l++ {
		exempt = exempt || g.ok[l]
	}
	if !exempt {
		g.out = append(g.out, at+what)
		return
	}
	if p := g.param(paths); p != "" && !bindWrappers[g.fn] && !rootTakers[g.fn] {
		who := g.fn
		if who == "" {
			who = "a function literal"
		}
		g.out = append(g.out, at+"this bind-ok vouches for "+p+", a parameter: "+who+" takes the path from its caller, so list it in bindWrappers "+
			"(every caller is then checked) or name the path from a root")
	}
}

// field is the struct field a selector expression selects and the type that
// declares it (through embedded structs), nil when it selects none.
func (g *declGuard) field(sel *ast.SelectorExpr) (owner types.Type, f *types.Var) {
	s := g.info.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal {
		return nil, nil
	}
	owner = s.Recv()
	for _, i := range s.Index()[:len(s.Index())-1] {
		owner = fieldAt(owner, i).Type()
	}
	return owner, s.Obj().(*types.Var)
}

func fieldAt(t types.Type, i int) *types.Var {
	if p, ok := types.Unalias(t).Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	return t.Underlying().(*types.Struct).Field(i)
}

// pathField reports whether sel selects one of the fields that name a
// bind's source or a confined run's directory.
func (g *declGuard) pathField(sel *ast.SelectorExpr) (what string, ok bool) {
	owner, f := g.field(sel)
	switch {
	case f == nil:
	case isBindType(owner) && (f.Name() == "Src" || f.Name() == "Sub" || f.Name() == "Follow"):
		return "a bind's " + f.Name(), true
	case isCmdType(owner) && (f.Name() == "Dir" || f.Name() == "DirFrom" || f.Name() == "Root"):
		return "a confined run's " + f.Name(), true
	}
	return "", false
}

// wrapper names the listed wrapper an identifier or a selector uses.
func (g *declGuard) wrapper(e ast.Expr) (string, bool) {
	_, name, ok := g.wrapperKey(e)
	return name, ok
}

// wrapperKey is wrapper, with the wrapper's name in bindWrappers.
func (g *declGuard) wrapperKey(e ast.Expr) (key, name string, ok bool) {
	switch x := e.(type) {
	case *ast.Ident:
		if fn, isFn := g.info.Uses[x].(*types.Func); isFn && bindWrappers[fn.FullName()] {
			return fn.FullName(), fn.Name(), true
		}
	case *ast.SelectorExpr:
		if fn, isFn := g.info.Uses[x.Sel].(*types.Func); isFn && bindWrappers[fn.FullName()] {
			return fn.FullName(), fn.Name(), true
		}
		if owner, f := g.field(x); f != nil {
			if p, isPtr := types.Unalias(owner).(*types.Pointer); isPtr {
				owner = p.Elem()
			}
			if n, isNamed := types.Unalias(owner).(*types.Named); isNamed && n.Obj().Pkg() != nil {
				if k := n.Obj().Pkg().Path() + "." + n.Obj().Name() + "." + f.Name(); bindWrappers[k] {
					return k, f.Name(), true
				}
			}
		}
	}
	return "", "", false
}

func (g *declGuard) visit(n ast.Node) bool {
	switch x := n.(type) {
	case *ast.CompositeLit:
		t := g.info.TypeOf(x)
		if !isBindType(t) && !isCmdType(t) || len(x.Elts) == 0 {
			break
		}
		vals, keyed := map[string]ast.Expr{}, true
		for _, el := range x.Elts {
			kv, isKV := el.(*ast.KeyValueExpr)
			if !isKV {
				keyed = false
				break
			}
			if id, isID := kv.Key.(*ast.Ident); isID {
				vals[id.Name] = kv.Value
			}
		}
		switch {
		case !keyed && isBindType(t):
			g.flag(x, "a sandbox.Bind literal without keys", x.Elts...)
		case !keyed:
			g.flag(x, "a confine.Cmd literal without keys", x.Elts...)
		case isBindType(t) && vals["Src"] != nil && vals["Sub"] == nil:
			g.flag(x, "a sandbox.Bind with a Src and no Sub", vals["Src"])
		case isBindType(t) && vals["Follow"] != nil:
			g.flag(x, "a sandbox.Bind that follows its last link", vals["Src"], vals["Sub"])
		case isCmdType(t) && (vals["Dir"] != nil || vals["DirFrom"] != nil) && vals["Root"] == nil:
			g.flag(x, "a confine.Cmd with a Dir and no Root", vals["Dir"], vals["DirFrom"])
		}
	case *ast.AssignStmt:
		for i, lhs := range x.Lhs {
			sel, isSel := ast.Unparen(lhs).(*ast.SelectorExpr)
			if !isSel {
				continue
			}
			g.lhs[sel] = true
			if what, isPath := g.pathField(sel); isPath {
				rhs := x.Rhs
				if len(x.Rhs) == len(x.Lhs) {
					rhs = x.Rhs[i : i+1]
				}
				g.flag(x, "a write to "+what, rhs...)
			}
		}
	case *ast.UnaryExpr:
		if sel, isSel := ast.Unparen(x.X).(*ast.SelectorExpr); isSel && x.Op == token.AND {
			if what, isPath := g.pathField(sel); isPath {
				g.flag(x, "the address of "+what)
			}
		}
	case *ast.CallExpr:
		if tv, isType := g.info.Types[x.Fun]; isType && tv.IsType() && (isBindType(tv.Type) || isCmdType(tv.Type)) {
			g.flag(x, "a conversion to "+types.TypeString(tv.Type, func(p *types.Package) string { return p.Name() }), x.Args...)
			break
		}
		if key, name, isWrapper := g.wrapperKey(ast.Unparen(x.Fun)); isWrapper {
			// the paths are its string parameters (never its variadic tail:
			// a git's arguments)
			var paths []ast.Expr
			if sig, isSig := g.info.TypeOf(x.Fun).Underlying().(*types.Signature); isSig {
				n := sig.Params().Len()
				if sig.Variadic() {
					n--
				}
				for i, a := range x.Args {
					if i < n && types.Identical(sig.Params().At(i).Type(), types.Typ[types.String]) && !notAPath[key+"#"+strconv.Itoa(i)] {
						paths = append(paths, a)
					}
				}
			}
			g.flag(x, name+" takes a plain path", paths...)
			switch fun := ast.Unparen(x.Fun).(type) {
			case *ast.Ident:
				g.called[fun] = true
			case *ast.SelectorExpr:
				g.called[fun.Sel] = true
			}
		}
	case *ast.SelectorExpr: // a wrapper taken as a value (a field being given its function is not a use)
		if name, isWrapper := g.wrapper(x); isWrapper && !g.called[x.Sel] {
			if !g.lhs[x] {
				g.flag(x, name+" takes a plain path")
			}
			g.called[x.Sel] = true
		}
	case *ast.Ident:
		if name, isWrapper := g.wrapper(x); isWrapper && !g.called[x] {
			g.flag(x, name+" takes a plain path")
		}
	}
	return true
}

// guardForms is a package that holds every form the guard is for — each
// line it must report carries /*want*/ — beside the root-relative forms and
// the exemptions it must leave alone.
const guardForms = `package x

import (
	"context"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/confine"
	sb "github.com/xbin-dev/xbin/internal/sandbox"
	. "github.com/xbin-dev/xbin/internal/sandbox"
)

type alias = sb.Bind
type twin sb.Bind
type holder struct {
	c  confine.Cmd
	b  sb.Bind
	rm func(dir string) error
}
type embeds struct{ sb.Bind }

func mk() confine.Cmd { return confine.Cmd{} }

// a listed wrapper: its own bind-ok says "the caller's word"
func wrap(dir string) sb.Bind {
	return sb.Bind{Src: dir, Dst: dir} // bind-ok: the caller's word, checked at each call
}

// not listed: the same words vouch for nothing
func unlisted(dir string) sb.Bind {
	return sb.Bind{Src: dir, Dst: dir} /*want*/ // bind-ok: the caller's word, and nobody checks the caller
}

func derived(root, key string) sb.Bind {
	return sb.Bind{Src: filepath.Join(root, key)} /*want*/ // bind-ok: joined from two parameters, still the caller's
}

func keyed(h *holder, key string) sb.Bind {
	return sb.Bind{Src: dirOf(key)} // bind-ok: dirOf's own directory for a key, xbind's
}

func dirOf(key string) string { return "/own/" + key }

func f(ctx context.Context, root, p string, c confine.Cmd, s *holder, e embeds) {
	own := os.TempDir()
	_ = sb.Bind{Src: own, Dst: p} /*want*/
	_ = sb.Bind{Src: root, Sub: "apps/x", Dst: p}
	_ = sb.Bind{Dst: p, Mask: true}
	_ = []sb.Bind{{Src: own, Dst: p}, {Dst: p, Mask: true}} /*want*/
	_ = map[string]sb.Bind{"a": {Src: own}} /*want*/
	_ = &sb.Bind{Src: own} /*want*/
	_ = sb.Bind{own, "", p, false, false, false, false, false, 0, nil, 0} /*want*/
	_ = sb.Bind{Src: root, Sub: "homes/k", Dst: p, Follow: true} /*want*/
	_ = alias{Src: own} /*want*/
	_ = Bind{Src: own} /*want*/
	_ = sb.Bind(twin{Src: own}) /*want*/
	_ = sb.Bind{Src: own} // bind-ok: xbind's own temp directory
	// bind-ok: xbind's own temp directory, said two lines above
	//
	_ = sb.Bind{Src: own}
	_ = sb.Bind{Src: own} /*want*/ // bind-ok: no
	_ = sb.Beneath(root, p, p, true)
	_ = confine.Cmd{Dir: own} /*want*/
	_ = confine.Cmd{Root: root, Dir: p}
	_ = confine.Cmd{DirFrom: own} /*want*/
	_ = confine.Cmd{Argv: []string{"true"}}
	_ = confine.RO(own) /*want*/
	_ = confine.ROIn(root, p)
	rm := confine.RemoveAll /*want*/
	_ = rm
	_, _ = confine.Git(ctx, own, nil) /*want*/
	_, _ = confine.GitIn(ctx, root, p, nil)
	_ = confine.At(own, p, true) // bind-ok: xbind's own temp directory, shown at the caller's place
	_, _ = 0, 0                  // (a bind-ok covers the two lines after it)
	_, _ = 0, 0
	c.Dir = own /*want*/
	c.Root = "" /*want*/
	d := mk()
	d.Dir = own /*want*/
	d.DirFrom = own /*want*/
	s.c.Dir = own /*want*/
	s.b.Sub = "" /*want*/
	b := sb.Beneath(root, p, p, true)
	b.Sub = "" /*want*/
	b.Follow = true /*want*/
	b.Src = own /*want*/
	b.RO, b.Dst = true, p
	e.Src = own /*want*/
	q := &b.Src /*want*/
	_ = q
	_ = wrap(own) /*want*/
	s.rm = nil
	_ = s.rm(own) /*want*/
	_ = unlisted(own)
	_ = wrap(p) /*want*/ // bind-ok: a parameter again: f is no wrapper
	_ = wrap(own)        // bind-ok: xbind's own temp directory
	_ = confine.Cmd{
		Argv: []string{"true"},
		Dir:  own, // bind-ok: xbind's own temp directory, inside the literal
	}
	_, _, _ = derived, keyed, d
}
`

// The guard sees each form it is for — by type, whatever the value is
// called and wherever it sits — takes a bind-ok on the lines or the two
// above, with a reason, checks the uses of a listed wrapper, refuses an
// exemption of a parameter outside one, and leaves the root-relative forms
// alone.
func TestNoPlainBindSeesEachForm(t *testing.T) {
	w := guardWorld(t)
	for _, name := range []string{"x.wrap", "x.holder.rm"} {
		for k := range wrapperSet(name) {
			bindWrappers[k] = true
			defer delete(bindWrappers, k)
		}
	}
	f, err := parser.ParseFile(w.fset, "forms.go", guardForms, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	_, info, err := w.check(modulePath+"/internal/x", []*ast.File{f})
	if err != nil {
		t.Fatalf("the forms don't type-check: %v", err)
	}
	var want, got []string
	for i, line := range strings.Split(guardForms, "\n") {
		if strings.Contains(line, "/*want*/") {
			want = append(want, strconv.Itoa(i+1))
		}
	}
	found := plainBindsIn(w.fset, []*ast.File{f}, info)
	seen := map[string]bool{}
	for _, at := range found {
		line := strings.SplitN(strings.TrimPrefix(at, "forms.go:"), ":", 2)[0]
		if !seen[line] {
			seen[line] = true
			got = append(got, line)
		}
	}
	sort.Slice(got, func(i, j int) bool { a, _ := strconv.Atoi(got[i]); b, _ := strconv.Atoi(got[j]); return a < b })
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("reported lines %s\nwant           %s\n%s", strings.Join(got, " "), strings.Join(want, " "), strings.Join(found, "\n"))
	}
}
