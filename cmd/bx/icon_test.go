package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// covers D368 — bx icon asks GET /tile-icon/check, says what xbind makes
// of the icon, exits non-zero without a usable one, and --out writes the
// PNG xbind serves (asked for under its tag, so it is the one checked).
// The test xbind listens on a unix socket (XBIN_GATEWAY), as a tile's
// sandbox reaches it.
func TestBxIcon(t *testing.T) {
	served := []byte("\x89PNG\r\n\x1a\nxbind's own bytes")
	var asked []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/xbin/tile-icon/check", func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		switch r.URL.Query().Get("tile") {
		case "apps/ok":
			_, _ = w.Write([]byte(`{"tile":"apps/ok","file":"icon.svg","tag":"t1","sizes":[16,512],"bytes":{"16":90,"512":2048},"ms":31,
				"findings":[{"rule":"text","level":"note","line":3,"message":"text draws nothing"}]}`))
		case "apps/bad":
			_, _ = w.Write([]byte(`{"tile":"apps/bad","file":"icon.png","problem":"icon.png is 255×255: an icon PNG is at least 256×256","sizes":[16]}`))
		case "apps/none":
			_, _ = w.Write([]byte(`{"tile":"apps/none","sizes":[16],"limits":{"svgBytes":65536,"pngBytes":1048576,"pngMin":256,"pngMax":1024,"pngRecommended":512,"svgElements":4096,"svgDepth":64}}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"no such tile"}`))
		}
	})
	mux.HandleFunc("/api/xbin/tile-icon", func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(served)
	})
	dir := t.TempDir()
	sock := filepath.Join(dir, "gw.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	t.Setenv("XBIN_URL", "")
	t.Setenv("XBIN_GATEWAY", sock)
	t.Setenv("XBIN_TOKEN", "tok")
	t.Setenv("XBIN_COMPONENT", "apps/ok")

	out := filepath.Join(dir, "icon.png")
	if err := cmdIcon([]string{"--out", out, "--size", "64", "--ground", "night"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); !bytes.Equal(b, served) {
		t.Fatalf("wrote %q", b)
	}
	if got := strings.Join(asked, " "); got != "/api/xbin/tile-icon/check?tile=apps%2Fok /api/xbin/tile-icon?ground=night&size=64&tile=apps%2Fok&v=t1" {
		t.Fatalf("asked %s", got)
	}
	// a link left at the name is replaced, not written through
	target := filepath.Join(dir, "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Remove(out)
	if err := os.Symlink(target, out); err != nil {
		t.Fatal(err)
	}
	if err := cmdIcon([]string{"apps/ok", "-o", out}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Fatal("written through a link")
	}

	if err := cmdIcon([]string{"apps/bad"}); err == nil || !strings.Contains(err.Error(), "no usable icon") {
		t.Fatalf("bad: %v", err)
	}
	if err := cmdIcon([]string{"apps/none", "--out", filepath.Join(dir, "x.png")}); err == nil {
		t.Fatal("none: no error")
	}
	if _, err := os.Stat(filepath.Join(dir, "x.png")); err == nil {
		t.Fatal("a picture was written for a tile without an icon")
	}
	if err := cmdIcon([]string{"apps/ghost"}); err == nil || !strings.Contains(err.Error(), "no such tile") {
		t.Fatalf("ghost: %v", err)
	}

	var b bytes.Buffer
	printIconCheck(&b, iconCheckAnswer{Tile: "apps/bad", File: "icon.png", Problem: "icon.png is 255×255"})
	if !strings.Contains(b.String(), "apps/bad: icon.png — no icon: icon.png is 255×255") {
		t.Fatal(b.String())
	}
	b.Reset()
	var none iconCheckAnswer
	none.Tile, none.Limits.PNGMin, none.Limits.PNGMax, none.Limits.PNGBest = "apps/none", 256, 1024, 512
	printIconCheck(&b, none)
	if !strings.Contains(b.String(), "has no icon") || !strings.Contains(b.String(), "256 to 1024 px a side (512 recommended)") {
		t.Fatal(b.String())
	}
}

// covers D369 — what bx icon says of an icon under the design profile:
// clean, or each finding with the profile's sentence (exit 3, so a building
// agent loops until 0); and the pictures it writes to look at, the 16 px
// one beside the nearest icons on both themes. An xbind without the design
// system (no profile in the answer) gets neither, as before.
func TestBxIconDesign(t *testing.T) {
	pngOf := func(n int, c color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, n, n))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	const profile = `"profile":{"name":"Section plates","version":1,"guide":"/docs/tile-icons.md","brief":"/docs/tile-icon-brief.md"}`
	mux := http.NewServeMux()
	mux.HandleFunc("/api/xbin/tile-icon/check", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("tile") {
		case "apps/clean":
			_, _ = w.Write([]byte(`{"tile":"apps/clean","file":"icon.svg","tag":"c1","sizes":[16],` + profile + `,"design":[],"plate":"cyan","coverage":34,
				"neighbours":[{"tile":"apps/n1","tag":"n1","pixels":45,"need":40,"plate":"cyan"},{"tile":"apps/n2","tag":"n2","pixels":50,"need":32,"plate":"green"}]}`))
		case "apps/dirty":
			_, _ = w.Write([]byte(`{"tile":"apps/dirty","file":"icon.svg","tag":"d1","sizes":[16],` + profile + `,
				"design":[{"rule":"slants","line":2,"detail":"edge (4, 28) to (10, 6)","message":"Make every slanted edge 45 degrees or 2:1."}]}`))
		case "apps/none":
			_, _ = w.Write([]byte(`{"tile":"apps/none","sizes":[16],` + profile + `,"design":[],"fallback":{"char":"N","tag":"f"}}`))
		}
	})
	mux.HandleFunc("/api/xbin/tile-icon", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("size"))
		c := map[string]color.NRGBA{"apps/clean": {0, 0xc2, 0xf2, 255}, "apps/n1": {0, 0, 0, 255}, "apps/n2": {0, 0xa8, 0x6b, 255}, "apps/dirty": {1, 2, 3, 255}}[r.URL.Query().Get("tile")]
		_, _ = w.Write(pngOf(n, c))
	})
	dir := t.TempDir()
	sock := filepath.Join(dir, "gw.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	t.Setenv("XBIN_URL", "")
	t.Setenv("XBIN_GATEWAY", sock)
	t.Setenv("XBIN_TOKEN", "tok")

	if os.Getenv("BX_ICON_DIRTY") != "" { // the child below: exits 3
		_ = cmdIcon([]string{"apps/dirty", "--look", os.Getenv("BX_ICON_DIRTY")})
		os.Exit(0)
	}
	look := filepath.Join(dir, "look")
	if err := cmdIcon([]string{"apps/clean", "--look", look}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(look, "look-16.png"))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := png.Decode(f)
	f.Close()
	if err != nil || sheet.Bounds().Dx() != 16+3*144 || sheet.Bounds().Dy() != 16+2*144 {
		t.Fatalf("look-16.png: %v %v", err, sheet.Bounds())
	}
	// yours first, hard pixels, on the day ground above and the night ground below
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(sheet.At(x, y)).(color.NRGBA) }
	if at(16+64, 16+64) != (color.NRGBA{0, 0xc2, 0xf2, 255}) || at(16+144+64, 16+64) != (color.NRGBA{0, 0, 0, 255}) ||
		at(4, 4) != (color.NRGBA{255, 255, 255, 255}) || at(4, 16+144+64) != (color.NRGBA{0x1f, 0x20, 0x28, 255}) {
		t.Fatal("the sheet's layout")
	}
	for _, n := range []string{"icon-16.png", "icon-32.png", "icon-512.png"} {
		if _, err := os.Stat(filepath.Join(look, n)); err != nil {
			t.Fatal(err)
		}
	}
	var b bytes.Buffer
	var c iconCheckAnswer
	c.Tile, c.File, c.Tag = "apps/dirty", "icon.svg", "d1"
	c.Profile = &struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
		Guide   string `json:"guide"`
		Brief   string `json:"brief"`
	}{"Section plates", 1, "/docs/tile-icons.md", "/docs/tile-icon-brief.md"}
	c.Design = append(c.Design, struct {
		Rule    string `json:"rule"`
		Line    int    `json:"line"`
		Detail  string `json:"detail"`
		Message string `json:"message"`
	}{"slants", 2, "edge (4, 28) to (10, 6)", "Make every slanted edge 45 degrees or 2:1."})
	printIconCheck(&b, c)
	if !strings.Contains(b.String(), "FAIL [slants] (line 2) edge (4, 28) to (10, 6)\n      Make every slanted edge 45 degrees or 2:1.") {
		t.Fatal(b.String())
	}
	b.Reset()
	c.Tile, c.File, c.Tag, c.Design = "apps/none", "", "", nil
	c.Fallback = &struct {
		Char string `json:"char"`
		Tag  string `json:"tag"`
	}{"N", "f"}
	printIconCheck(&b, c)
	if !strings.Contains(b.String(), "the letter N") || !strings.Contains(b.String(), "/docs/tile-icon-brief.md") || !strings.Contains(b.String(), "sub-agent") {
		t.Fatal(b.String())
	}
	// findings: exit 3, after the pictures are written
	cmd := exec.Command(os.Args[0], "-test.run=^TestBxIconDesign$")
	cmd.Env = append(os.Environ(), "BX_ICON_DIRTY="+filepath.Join(dir, "dirty"))
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != exitIconDesign || !strings.Contains(string(out), "design: 1 finding(s)") {
		t.Fatalf("dirty: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "dirty", "look-16.png")); err != nil {
		t.Fatal(err)
	}
}

// TestBxIconLookDir: the default place for the pictures is this user's
// own directory under the temporary one, and never one someone left there.
func TestBxIconLookDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	d, err := lookDir("apps/x")
	if err != nil || filepath.Dir(d) != tmp {
		t.Fatalf("%s %v", d, err)
	}
	if d2, err := lookDir("apps/x"); err != nil || d2 != d {
		t.Fatalf("again: %s %v", d2, err)
	}
	// a link at the name: refused
	other := t.TempDir()
	link := filepath.Join(tmp, "bx-icon-"+strconv.Itoa(os.Getuid())+"-apps-y")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	if _, err := lookDir("apps/y"); err == nil || !strings.Contains(err.Error(), "--look") {
		t.Fatalf("a link: %v", err)
	}
	// a directory others may write: refused
	open := filepath.Join(tmp, "bx-icon-"+strconv.Itoa(os.Getuid())+"-apps-z")
	if err := os.Mkdir(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := lookDir("apps/z"); err == nil {
		t.Fatal("a directory others may write")
	}
}
