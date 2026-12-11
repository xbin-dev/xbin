package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/httpgz"
)

// D303: the console answers compressed to a client that asks for gzip
// (internal/httpgz holds the rules and their tests). Here: it is mounted on
// the workspace's own handler — a tile's file, its document, xbind's API
// description — what a client decodes is the plain answer, the validator is
// the plain answer's and still answers 304, a refusal stays a refusal, and
// the gateway socket is left alone.

func gunzip(t *testing.T, rec *httptest.ResponseRecorder) []byte {
	t.Helper()
	if ce := rec.Header().Get("Content-Encoding"); ce != "gzip" {
		t.Fatalf("Content-Encoding %q, want gzip (%d, %d bytes, %s)", ce, rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}
	zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAnswersCompressed(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	ana := w.session("ana")
	asks := hdr("Accept-Encoding", "gzip, deflate, br, zstd")
	long := "export const words = [" + strings.Repeat(`"one", "two", "three", `, 400) + "];\n"
	writeWS(t, w.root, map[string]string{"apps/a/long.js": long})

	for _, url := range []string{"/c/apps/a/long.js", "/api/xbin/openapi.json"} {
		plain := w.do(url, ana)
		zip := w.do(url, ana, asks)
		if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || plain.Body.Len() < httpgz.MinSize {
			t.Fatalf("%s unasked: %d, encoding %q, %d bytes", url, plain.Code, plain.Header().Get("Content-Encoding"), plain.Body.Len())
		}
		got := gunzip(t, zip)
		if !bytes.Equal(got, plain.Body.Bytes()) {
			t.Errorf("%s: the decoded answer is not the plain one", url)
		}
		if zip.Body.Len()*2 > plain.Body.Len() {
			t.Errorf("%s: %d bytes sent for %d", url, zip.Body.Len(), plain.Body.Len())
		}
		et := zip.Header().Get("ETag")
		if et == "" || et != plain.Header().Get("ETag") || et != contentETag(got) {
			t.Errorf("%s: ETag %q, the plain answer's %q", url, et, plain.Header().Get("ETag"))
		}
		for _, k := range []string{"Content-Type", "Cache-Control", "X-Content-Type-Options", "Content-Security-Policy"} {
			if zip.Header().Get(k) != plain.Header().Get(k) {
				t.Errorf("%s: %s %q, the plain answer's %q", url, k, zip.Header().Get(k), plain.Header().Get(k))
			}
		}
		if v := strings.Join(zip.Header().Values("Vary"), ", "); !strings.Contains(v, "Accept-Encoding") || strings.Contains(strings.Join(plain.Header().Values("Vary"), ", "), "Accept-Encoding") {
			t.Errorf("%s: Vary %q", url, v)
		}
		if zip.Header().Get("Accept-Ranges") != "" {
			t.Errorf("%s: a compressed answer offers ranges", url)
		}
		// the validator a browser kept from the compressed answer is a 304
		nm := w.do(url, ana, asks, hdr("If-None-Match", et))
		if nm.Code != http.StatusNotModified || nm.Body.Len() != 0 || nm.Header().Get("Content-Encoding") != "" || nm.Header().Get("ETag") != et {
			t.Errorf("%s revalidated: %d, %d bytes, encoding %q", url, nm.Code, nm.Body.Len(), nm.Header().Get("Content-Encoding"))
		}
		// a range comes from the plain bytes
		part := w.do(url, ana, asks, hdr("Range", "bytes=0-9"))
		if part.Code != http.StatusPartialContent || part.Header().Get("Content-Encoding") != "" || part.Body.String() != plain.Body.String()[:10] {
			t.Errorf("%s ranged: %d, encoding %q, %q", url, part.Code, part.Header().Get("Content-Encoding"), part.Body.String())
		}
		// nobody's answer but the reader's: signed out it is the refusal, uncompressed
		if out := w.do(url, asks); out.Code == 200 || out.Header().Get("Content-Encoding") != "" || out.Header().Get("ETag") != "" {
			t.Errorf("%s signed out: %d, encoding %q", url, out.Code, out.Header().Get("Content-Encoding"))
		}
		// a tile's backend on this host (the gateway socket) gets it as before
		local := w.do(url, ana, asks, func(r *http.Request) { *r = *r.WithContext(auth.WithGateway(r.Context())) })
		if local.Code != 200 || local.Header().Get("Content-Encoding") != "" || !bytes.Equal(local.Body.Bytes(), plain.Body.Bytes()) {
			t.Errorf("%s on the gateway: %d, encoding %q", url, local.Code, local.Header().Get("Content-Encoding"))
		}
	}

	// a tile's document: compressed, still no-store, and each one's own —
	// two loads are two frame tokens, so never the same bytes
	doc := w.do("/c/apps/a/", ana, asks)
	if doc.Code != 200 || doc.Header().Get("Cache-Control") != "no-store" || doc.Header().Get("ETag") != "" {
		t.Fatalf("the document: %d, %q, ETag %q", doc.Code, doc.Header().Get("Cache-Control"), doc.Header().Get("ETag"))
	}
	if plain := w.do("/c/apps/a/", ana); plain.Body.Len() >= httpgz.MinSize {
		html := string(gunzip(t, doc))
		if !strings.Contains(html, "importmap") || !strings.Contains(html, "xbin-frame-token") {
			t.Errorf("the document's decoded bytes are not the document")
		}
	}

	// short answers keep their length and their bytes
	writeWS(t, w.root, map[string]string{"apps/a/short.js": "export const x = 1;\n"})
	if short := w.do("/c/apps/a/short.js", ana, asks); short.Header().Get("Content-Encoding") != "" || short.Body.String() != "export const x = 1;\n" || short.Header().Get("Content-Length") != "20" {
		t.Errorf("a short file: encoding %q, length %q", short.Header().Get("Content-Encoding"), short.Header().Get("Content-Length"))
	}
}
