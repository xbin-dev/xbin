package confine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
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
// and CLI code (internal/, cmd/) to that. It fails for every place that
// names a bind source or a confined directory by a plain path:
//
//   - a sandbox.Bind literal with a Src and no Sub (or without keys);
//   - an assignment to a Bind's Src;
//   - a confine.Cmd literal with a Dir or DirFrom and no Root (or without
//     keys), and an assignment to a Cmd's Dir or DirFrom;
//   - any use of confine.RO, RW, At, Git, GitRead, DiskUsage, RemoveAll or
//     CopyTree — a call, or the function taken as a value
//
// unless it says why EVERY component of the path is xbind's or the host's
// own — never one a sandbox can write or replace — in a comment on its
// lines or the two above: `// bind-ok: <why>`. A reviewer of a new bind-ok
// asks one question of each directory on the path: who can rename an entry
// in it? (A sandbox may write INSIDE what is bound; the path to it is what
// counts.)
//
// It reads syntax, not types: a Bind or a Cmd built field by field through
// another type's value, or a root chosen wrongly for Beneath or Cmd.Root,
// is not seen here. The sandbox's init is the other line: it opens every
// source once and mounts what it opened (sandbox.bindSource).
func TestNoPlainBind(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	files := 0
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			found, perr := plainBinds(p)
			if perr != nil {
				return perr
			}
			files++
			for _, f := range found {
				bad = append(bad, filepath.ToSlash(rel)+":"+f)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 300 {
		t.Fatalf("read %d Go files under internal/ and cmd/: the walk is broken", files)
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
	sandboxPkg = "github.com/xbin-dev/xbin/internal/sandbox"
	confinePkg = "github.com/xbin-dev/xbin/internal/confine"
)

// plainHelpers are confine's functions that take a plain path.
var plainHelpers = map[string]bool{"RO": true, "RW": true, "At": true, "Git": true, "GitRead": true,
	"DiskUsage": true, "RemoveAll": true, "CopyTree": true}

// plainBinds lists the places in the Go file at path that name a bind
// source or a confined directory by a plain path without a bind-ok, each as
// "<line>: <what>".
func plainBinds(path string) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	return plainBindsIn(fset, f), nil
}

func plainBindsIn(fset *token.FileSet, f *ast.File) []string {
	// the names the two packages go by in this file ("" = this package)
	sbx, cfn := "\x00", "\x00"
	switch f.Name.Name {
	case "sandbox":
		sbx = ""
	case "confine":
		cfn = ""
	}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		name := filepath.Base(p)
		if im.Name != nil {
			name = im.Name.Name
		}
		switch p {
		case sandboxPkg:
			sbx = name
		case confinePkg:
			cfn = name
		}
	}
	if sbx == "\x00" && cfn == "\x00" {
		return nil
	}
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
	var out []string
	flag := func(n ast.Node, what string) {
		from, to := fset.Position(n.Pos()).Line, fset.Position(n.End()).Line
		for l := from - 2; l <= to; l++ {
			if ok[l] {
				return
			}
		}
		out = append(out, strconv.Itoa(from)+": "+what)
	}
	// is reports whether e names type typ of the package known here as pkg
	is := func(e ast.Expr, pkg, typ string) bool {
		if star, isStar := e.(*ast.StarExpr); isStar {
			e = star.X
		}
		switch x := e.(type) {
		case *ast.Ident:
			return pkg == "" && x.Name == typ
		case *ast.SelectorExpr:
			id, isID := x.X.(*ast.Ident)
			return isID && pkg != "" && id.Name == pkg && x.Sel.Name == typ
		}
		return false
	}
	isBind := func(e ast.Expr) bool { return e != nil && is(e, sbx, "Bind") }
	isCmd := func(e ast.Expr) bool { return e != nil && is(e, cfn, "Cmd") }
	keys := func(lit *ast.CompositeLit) (map[string]bool, bool) {
		ks := map[string]bool{}
		for _, el := range lit.Elts {
			kv, isKV := el.(*ast.KeyValueExpr)
			if !isKV {
				return ks, false
			}
			if id, isID := kv.Key.(*ast.Ident); isID {
				ks[id.Name] = true
			}
		}
		return ks, true
	}
	checkBind := func(lit *ast.CompositeLit) {
		ks, keyed := keys(lit)
		switch {
		case len(lit.Elts) == 0:
		case !keyed:
			flag(lit, "a sandbox.Bind literal without keys")
		case ks["Src"] && !ks["Sub"]:
			flag(lit, "a sandbox.Bind with a Src and no Sub")
		}
	}
	checkCmd := func(lit *ast.CompositeLit) {
		ks, keyed := keys(lit)
		switch {
		case len(lit.Elts) == 0:
		case !keyed:
			flag(lit, "a confine.Cmd literal without keys")
		case (ks["Dir"] || ks["DirFrom"]) && !ks["Root"]:
			flag(lit, "a confine.Cmd with a Dir and no Root")
		}
	}
	// elem is the element type of a slice, array or map type expression
	elem := func(e ast.Expr) ast.Expr {
		switch x := e.(type) {
		case *ast.ArrayType:
			return x.Elt
		case *ast.MapType:
			return x.Value
		}
		return nil
	}
	// cmds are the names declared as a confine.Cmd in the function being
	// walked, for assignments to their Dir
	var cmds map[string]bool
	declare := func(name *ast.Ident, typ, val ast.Expr) {
		if name == nil || cmds == nil {
			return
		}
		if typ != nil && isCmd(typ) {
			cmds[name.Name] = true
		}
		if u, isU := val.(*ast.UnaryExpr); isU {
			val = u.X
		}
		if lit, isLit := val.(*ast.CompositeLit); isLit && isCmd(lit.Type) {
			cmds[name.Name] = true
		}
	}
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			outer := cmds
			cmds = map[string]bool{}
			if x.Type.Params != nil {
				for _, p := range x.Type.Params.List {
					for _, name := range p.Names {
						declare(name, p.Type, nil)
					}
				}
			}
			if x.Recv != nil {
				for _, p := range x.Recv.List {
					for _, name := range p.Names {
						declare(name, p.Type, nil)
					}
				}
			}
			if x.Body != nil {
				ast.Inspect(x.Body, walk)
			}
			cmds = outer
			return false
		case *ast.ValueSpec:
			for i, name := range x.Names {
				var val ast.Expr
				if i < len(x.Values) {
					val = x.Values[i]
				}
				declare(name, x.Type, val)
			}
		case *ast.CompositeLit:
			switch {
			case isBind(x.Type):
				checkBind(x)
			case isCmd(x.Type):
				checkCmd(x)
			default:
				if el := elem(x.Type); el != nil && (isBind(el) || isCmd(el)) {
					for _, e := range x.Elts {
						if kv, isKV := e.(*ast.KeyValueExpr); isKV {
							e = kv.Value
						}
						if lit, isLit := e.(*ast.CompositeLit); isLit && lit.Type == nil { // the element type elided
							if isBind(el) {
								checkBind(lit)
							} else {
								checkCmd(lit)
							}
						}
					}
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range x.Lhs {
				if id, isID := lhs.(*ast.Ident); isID && x.Tok == token.DEFINE && i < len(x.Rhs) {
					declare(id, nil, x.Rhs[i])
				}
				sel, isSel := lhs.(*ast.SelectorExpr)
				if !isSel {
					continue
				}
				switch sel.Sel.Name {
				case "Src":
					flag(x, "an assignment to a bind's Src")
				case "DirFrom":
					flag(x, "an assignment to a confined run's DirFrom")
				case "Dir":
					if id, isID := sel.X.(*ast.Ident); isID && cmds[id.Name] {
						flag(x, "an assignment to a confined run's Dir")
					}
				}
			}
		case *ast.SelectorExpr:
			if id, isID := x.X.(*ast.Ident); isID && cfn != "" && id.Name == cfn && plainHelpers[x.Sel.Name] {
				flag(x, "confine."+x.Sel.Name+" takes a plain path")
			}
		case *ast.CallExpr:
			if id, isID := x.Fun.(*ast.Ident); isID && cfn == "" && plainHelpers[id.Name] && id.Obj != nil && id.Obj.Kind == ast.Fun {
				flag(x, id.Name+" takes a plain path")
			}
		}
		return true
	}
	ast.Inspect(f, walk)
	return out
}

// The guard sees each form it is for, takes a bind-ok on the lines or the
// two above — with a reason — and leaves the root-relative forms alone.
func TestNoPlainBindSeesEachForm(t *testing.T) {
	src := `package x

import (
	"github.com/xbin-dev/xbin/internal/confine"
	sb "github.com/xbin-dev/xbin/internal/sandbox"
)

func f(root, p string, c confine.Cmd) {
	_ = sb.Bind{Src: p, Dst: p}                         // 9: flagged
	_ = sb.Bind{Src: root, Sub: "apps/x", Dst: p}       // fine
	_ = sb.Bind{Dst: p, Mask: true}                     // fine
	_ = []sb.Bind{{Src: p, Dst: p}, {Dst: p, Mask: true}} // 12: flagged
	_ = map[string]sb.Bind{"a": {Src: p}}               // 13: flagged
	_ = &sb.Bind{Src: p}                                // 14: flagged
	_ = sb.Bind{p, "", p, false, false, false, nil, 0}  // 15: flagged
	_ = sb.Bind{Src: p} // bind-ok: the path is xbind's own
	// bind-ok: the path is xbind's own, said two lines above
	//
	_ = sb.Bind{Src: p}
	_ = sb.Bind{Src: p} // bind-ok: no
	_ = sb.Beneath(root, p, p, true)                    // fine
	_ = confine.Cmd{Dir: p}                             // 22: flagged
	_ = confine.Cmd{Root: root, Dir: p}                 // fine
	_ = confine.Cmd{DirFrom: p}                         // 24: flagged
	_ = confine.Cmd{Argv: []string{"true"}}             // fine
	_ = confine.RO(p)                                   // 26: flagged
	_ = confine.ROIn(root, p)                           // fine
	rm := confine.RemoveAll                             // 28: flagged
	_ = rm
	c.Dir = p                                           // 30: flagged
	d := confine.Cmd{}
	d.Dir = p                                           // 32: flagged
	d.DirFrom = p                                       // 33: flagged
	var b sb.Bind
	b.Src = p                                           // 35: flagged
	_, _ = confine.Git(nil, p, nil)                     // 36: flagged
	_, _ = confine.GitIn(nil, root, p, nil)             // fine
	_ = confine.Cmd{
		Argv: []string{"true"},
		Dir:  p, // bind-ok: the path is xbind's own, inside the literal
	}
	_ = b
	_ = d
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, found := range plainBindsIn(fset, f) {
		line, _, _ := strings.Cut(found, ":")
		lines = append(lines, line)
	}
	if got, want := strings.Join(lines, " "), "9 12 13 14 15 20 22 24 26 28 30 32 33 35 36"; got != want {
		t.Errorf("flagged lines %s, want %s:\n%s", got, want, strings.Join(plainBindsIn(fset, f), "\n"))
	}
}
