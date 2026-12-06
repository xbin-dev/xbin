package server

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// covers D286 — CodeMirror is vendored as one ESM file a package under
// web/vendor/cm/ (and its stream modes under cm/legacy/), each import
// rewritten to a /vendor/cm/ URL by hack/vendor.sh. /vendor/ serves a
// sub-directory as JavaScript, and the set is closed: every module
// specifier any of its files names is served — a bare one (which only an
// import map could resolve, and the shell's has none for them) would fail
// the editor in the browser, so it fails here.
func TestVendorCodeMirror(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	w.s.WebFS = os.DirFS(filepath.Join("..", "..", "web"))
	root := filepath.Join("..", "..", "web", "vendor", "cm")
	files, err := filepath.Glob(filepath.Join(root, "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	legacy, _ := filepath.Glob(filepath.Join(root, "legacy", "*.js"))
	files = append(files, legacy...)
	if len(files) < 30 {
		t.Fatalf("web/vendor/cm holds %d modules — run hack/vendor.sh", len(files))
	}
	spec := regexp.MustCompile(`(?m)^\s*(?:import|export)\b[^'"\n]*?\bfrom\s*['"]([^'"]+)['"]|^\s*\}\s*from\s*['"]([^'"]+)['"]|^\s*import\s*['"]([^'"]+)['"]`)
	for _, f := range files {
		rel, _ := filepath.Rel(filepath.Join("..", "..", "web", "vendor"), f)
		url := "/vendor/" + filepath.ToSlash(rel)
		rec := w.do(url)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") || rec.Header().Get("ETag") == "" {
			t.Errorf("%s: %d %q ETag %q", url, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("ETag"))
			continue
		}
		for _, m := range spec.FindAllStringSubmatch(rec.Body.String(), -1) {
			s := m[1] + m[2] + m[3]
			var target string
			switch {
			case strings.HasPrefix(s, "/vendor/cm/"):
				target = s
			case strings.HasPrefix(s, "./"), strings.HasPrefix(s, "../"):
				target = path.Join(path.Dir(url), s)
			default:
				t.Errorf("%s imports %q: a bare specifier (hack/vendor.sh rewrites them to /vendor/cm/ URLs)", url, s)
				continue
			}
			if r := w.do(target); r.Code != 200 {
				t.Errorf("%s imports %s: %d", url, target, r.Code)
			}
		}
	}
	if rec := w.do("/vendor/cm/LICENSE-codemirror.txt"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "MIT") {
		t.Errorf("the licence: %d", rec.Code)
	}
}
