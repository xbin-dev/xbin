package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const aPreview = `{"ok":true,"url":"http://127.0.0.1:1/c/apps/orders/","width":1280,"height":800,"browser":"chromium 1","png":"iVBORw0KGgo="}`

// The picture goes where --out says. Without it, a run from inside the
// workspace leaves nothing there — the directory is a tile's, and a picture
// in it would be a change of the tile — and says the whole path of the file
// in the temp directory; elsewhere it lies in the current directory.
func TestPreviewPicturePlace(t *testing.T) {
	rig := newSeveralRig(t, func(*http.Request, string) (int, string) { return 200, aPreview })
	tmp, away := t.TempDir(), t.TempDir()
	rig.env = append(rig.env, "TMPDIR="+tmp)
	files := func(dir string) (out []string) {
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
			if !d.IsDir() {
				out = append(out, p)
			}
			return nil
		})
		return out
	}
	inTmp := func(name string) string {
		return regexp.QuoteMeta(filepath.Join(tmp, "bx-preview-"+name+"-")) + `\d+\.png`
	}
	linked := filepath.Join(away, "link") // the workspace by another name
	if err := os.Symlink(rig.ws, linked); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir  string // below the workspace, or absolute
		args []string
		want string // the file, as printed
	}{
		{"apps/orders", nil, inTmp("apps-orders")},
		{"apps/orders/web", []string{"apps/orders?order=17"}, inTmp("apps-orders")},
		{"homes/alice", []string{"--screen", "My screen/2"}, inTmp("My-screen-2")},
		{"", nil, inTmp("apps-orders")},
		{linked + "/apps/orders", nil, inTmp("apps-orders")},
		{away, []string{"apps/orders"}, `preview-apps-orders\.png`},
		{"apps/orders", []string{"--out", "shot.png"}, `shot\.png`},
		{"apps/orders", []string{"--out", filepath.Join(away, "shot.png")}, regexp.QuoteMeta(filepath.Join(away, "shot.png"))},
	} {
		for _, asJSON := range []bool{false, true} {
			dir := c.dir
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(rig.ws, dir)
			}
			before := files(rig.ws)
			args := append([]string{"preview"}, c.args...)
			if asJSON {
				args = append(args, "--json")
			}
			out, errOut, code := dlExec(t, dir, rig.env, args...)
			said, _, _ := strings.Cut(out, "  ")
			if asJSON {
				var ans struct {
					PNG string `json:"png"`
				}
				_ = json.Unmarshal([]byte(out), &ans)
				said = ans.PNG
			}
			if code != 0 || !regexp.MustCompile("^"+c.want+"$").MatchString(said) {
				t.Errorf("in %s, bx %q: %d %q %s, want %s", c.dir, args, code, said, errOut, c.want)
				continue
			}
			at := said
			if !filepath.IsAbs(at) {
				at = filepath.Join(dir, at)
			}
			if fi, err := os.Stat(at); err != nil || fi.Mode().Perm() != 0o600 || fi.Size() != 8 {
				t.Errorf("in %s, bx %q: %v %v", c.dir, args, fi, err)
			}
			if after := files(rig.ws); !slices.Contains(c.args, "shot.png") && !slices.Equal(before, after) {
				t.Errorf("in %s, bx %q left %q in the workspace", c.dir, args, after)
			}
			_ = os.Remove(at)
		}
	}
	// a picture that can't be written there is an error, not a file elsewhere
	rig.env = append(rig.env, "TMPDIR="+filepath.Join(tmp, "gone"))
	if out, errOut, code := dlExec(t, filepath.Join(rig.ws, "apps/orders"), rig.env, "preview"); code != 1 || out != "" || !strings.Contains(errOut, "no place for the picture (name one with --out)") {
		t.Errorf("no temp directory: %d %q %q", code, out, errOut)
	}
}

// A link to a tile's page is opened as it is: the tile, its ?query, its
// fragment. In a session on several tiles it names the tile bx acts as.
func TestPreviewLink(t *testing.T) {
	rig := newSeveralRig(t, func(*http.Request, string) (int, string) { return 200, aPreview })
	rig.env = append(rig.env, "TMPDIR="+t.TempDir())
	for _, c := range []struct {
		several bool
		args    []string
		want    string
	}{
		{false, []string{}, `t-orders {"tile":"apps/orders"}`},
		{false, []string{"apps/orders/"}, `t-orders {"tile":"apps/orders"}`},
		{false, []string{"apps/orders?order=17"}, `t-orders {"query":"order=17","tile":"apps/orders"}`},
		{false, []string{"apps/orders/?order=17&x=a%20b#top/2"}, `t-orders {"at":"top/2","query":"order=17\u0026x=a%20b","tile":"apps/orders"}`},
		{false, []string{"/c/apps/orders/?order=17"}, `t-orders {"query":"order=17","tile":"apps/orders"}`},
		{false, []string{rig.url + "/c/apps/orders/?order=17"}, `t-orders {"query":"order=17","tile":"apps/orders"}`},
		{false, []string{"?order=17"}, `t-orders {"query":"order=17","tile":"apps/orders"}`},
		{false, []string{"apps/orders?to=/c/apps/shop/?x"}, `t-orders {"query":"to=/c/apps/shop/?x","tile":"apps/orders"}`},
		{false, []string{"--shell", "--tile", "apps/orders?order=17"}, `t-orders {"query":"order=17","shell":true,"tile":"apps/orders"}`},
		{true, []string{"apps/shop?track=7"}, `t-shop {"query":"track=7","tile":"apps/shop"}`},
		{true, []string{"/c/tools/stock/?a=1", "--text"}, `t-stock {"query":"a=1","tile":"tools/stock"}`},
		{true, []string{"-t", "apps/shop", "?track=7"}, `t-shop {"query":"track=7","tile":"apps/shop"}`},
	} {
		args := append([]string{"preview"}, c.args...)
		if len(c.args) > 1 && c.args[0] == "-t" {
			args = append(slices.Clone(c.args[:2]), append([]string{"preview"}, c.args[2:]...)...)
		}
		_, errOut, code, reqs := rig.run("apps/orders", c.several, args...)
		if code != 0 || len(reqs) != 1 || strings.Replace(reqs[0], "POST /preview ", "", 1) != c.want {
			t.Errorf("several %v, bx %q: %d %q %s\nwant %q", c.several, args, code, reqs, errOut, c.want)
		}
	}

	// an xbind from before the member refuses it, and bx says why
	old := newSeveralRig(t, func(_ *http.Request, body string) (int, string) {
		if strings.Contains(body, `"query"`) {
			return 400, `{"error":"json: unknown field \"query\""}`
		}
		return 200, aPreview
	})
	old.env = append(old.env, "TMPDIR="+t.TempDir())
	if _, errOut, code, _ := old.run("apps/orders", false, "preview", "apps/orders?order=17"); code != 1 || errOut != "bx: bx preview: this xbind is older than bx and can't open a page with a ?query: name the tile alone\n" {
		t.Errorf("an older xbind: %d %q", code, errOut)
	}
	if out, _, code, reqs := old.run("apps/orders", false, "preview", "apps/orders"); code != 0 || out == "" || reqs[0] != `t-orders POST /preview {"tile":"apps/orders"}` {
		t.Errorf("an older xbind, no query: %d %q %q", code, out, reqs)
	}
}
