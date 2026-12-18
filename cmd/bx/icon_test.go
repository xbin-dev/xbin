package main

import (
	"bytes"
	"net"
	"net/http"
	"os"
	"path/filepath"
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
