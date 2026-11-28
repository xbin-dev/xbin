// Package scaffold creates new components: manifest, view, backend skeleton
// for the chosen runtime, and the API.md contract when exposing. Shared by
// `bx new` and the component-creation API (POST /api/xbin/create) that
// tiles like tiles/manager build on. Never overwrites existing files.
package scaffold

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

type Options struct {
	Path    string // workspace-relative component path, e.g. "apps/thing"
	Runtime string // static (default) | go | node | python
	Expose  bool   // roles block + API.md skeleton
	Title   string // pretty name for the view; defaults to the path basename
}

// Create scaffolds the component under root. Returns the files it wrote.
func Create(root string, o Options) ([]string, error) {
	o.Path = strings.Trim(strings.TrimSpace(o.Path), "/")
	if o.Runtime == "" {
		o.Runtime = "static"
	}
	if err := registry.ValidateRuntime(registry.Manifest{Runtime: o.Runtime}); err != nil {
		return nil, err // "cgi" (D117): say it was removed, not "unknown"
	}
	switch o.Runtime {
	case "static", "go", "node", "python":
	default:
		return nil, fmt.Errorf("unknown runtime %q (static|go|node|python)", o.Runtime)
	}
	if !util.ComponentPathOK(o.Path) {
		return nil, fmt.Errorf("invalid component path %q (relative, no reserved names, no dot-dirs)", o.Path)
	}
	if why := util.PlusNameRefusal(o.Path); why != "" { // bx new's local write too, not only /create (D127j)
		return nil, errors.New(why)
	}
	if _, _, err := util.SafeJoin(root, o.Path); err != nil {
		return nil, err
	}
	// The directory may sit in a tree a sandbox writes (a nested path in a
	// former tile's directory, whose sessions keep it bound), and this runs
	// as xbind (or as the operator, for bx new): it is made or found beneath
	// root with no link on the way, and every file is one exclusive create
	// inside an os.Root of it that follows no link. A name that is there — a
	// file, a link, whatever it points at — is left as it is ("never
	// overwrites"); with a look first and a write after (as up to v0.3.85), a
	// link put there between the two was written through (the sweep of
	// 2026-11-27, H2).
	if err := fsutil.MkdirAllIn(root, filepath.FromSlash(o.Path), 0o755); err != nil {
		return nil, pathErr(o.Path, err)
	}
	dir, err := fsutil.OpenRootIn(root, filepath.FromSlash(o.Path))
	if err != nil {
		return nil, pathErr(o.Path, err)
	}
	defer dir.Close()
	if _, err := dir.Lstat("xbin.json"); err == nil {
		return nil, fmt.Errorf("%s already has a xbin.json", o.Path)
	}

	name := filepath.Base(o.Path)
	title := o.Title
	if strings.TrimSpace(title) == "" {
		title = name
	}

	var written []string
	write := func(rel, content string) error {
		if d := path.Dir(rel); d != "." {
			switch fi, err := dir.Lstat(d); {
			case err == nil && !fi.IsDir():
				return nil // a name that is there (a link, a file): left as it is, and nothing beneath it
			case errors.Is(err, fs.ErrNotExist):
				if err := dir.Mkdir(d, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
					return err
				}
			case err != nil:
				return err
			}
		}
		f, err := dir.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
		if errors.Is(err, fs.ErrExist) && rel == "xbin.json" {
			// written first, by one exclusive create: a creator racing this
			// one made it since the look above, and is the tile's
			return fmt.Errorf("%s already has a xbin.json", o.Path)
		}
		if errors.Is(err, fs.ErrExist) {
			return nil // never overwrite
		}
		if err != nil {
			return fmt.Errorf("%s/%s: %w", o.Path, rel, err)
		}
		_, werr := f.WriteString(content)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return werr
		}
		written = append(written, o.Path+"/"+rel)
		return nil
	}

	var fields []string
	if o.Runtime != "static" {
		fields = append(fields, fmt.Sprintf("  \"runtime\": %q", o.Runtime))
	}
	if o.Expose {
		fields = append(fields, `  "expose": {
    "roles": {
      // Describe each role — descriptions show in the grants UI and bx api.
      "reader": "Read `+name+` data",
      "writer": "Modify `+name+` data"
    }
  }`)
	}
	manifest := "{}\n"
	if len(fields) > 0 {
		manifest = "{\n" + strings.Join(fields, ",\n") + "\n}\n"
	}
	if err := write("xbin.json", manifest); err != nil {
		return written, err
	}
	if err := write("index.html", fmt.Sprintf(indexTpl, htmlEscape(title))); err != nil {
		return written, err
	}

	switch o.Runtime {
	case "go":
		if err := write("go.mod", fmt.Sprintf(goModTpl, name)); err != nil {
			return written, err
		}
		if err := write("backend/main.go", goMainTpl); err != nil {
			return written, err
		}
	case "node":
		if err := write("backend/server.js", nodeTpl); err != nil {
			return written, err
		}
	case "python":
		if err := write("backend/server.py", pythonTpl); err != nil {
			return written, err
		}
	}
	if o.Expose {
		if err := write("API.md", fmt.Sprintf(apiMDTpl, o.Path, name)); err != nil {
			return written, err
		}
	}
	return written, nil
}

// pathErr words a refusal on the way to the component's directory: a link
// (or a file) where a directory belongs is never followed.
func pathErr(p string, err error) error {
	if errors.Is(err, fsutil.ErrEscapes) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return fmt.Errorf("%s: a symbolic link or a file is on the way to it — nothing is created through it", p)
	}
	return err
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
