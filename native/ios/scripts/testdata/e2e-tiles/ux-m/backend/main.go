// The backend of the UI tests' media tile (native/ios/UITests/
// XbinUxMTests.swift, D419).
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// tone: a WAV of a quiet note, `seconds` long at 16 kHz.
func tone(seconds int) []byte {
	const rate = 16000
	n := seconds * rate
	b := &bytes.Buffer{}
	le := func(v any) { _ = binary.Write(b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	le(uint32(36 + n))
	b.WriteString("WAVEfmt ")
	le(uint32(16))
	le(uint16(1))
	le(uint16(1))
	le(uint32(rate))
	le(uint32(rate))
	le(uint16(1))
	le(uint16(8))
	b.WriteString("data")
	le(uint32(n))
	for i := range n {
		b.WriteByte(byte(128 + 8*math.Sin(2*math.Pi*330*float64(i)/rate)))
	}
	return b.Bytes()
}

// letter: a PDF of one page that says `words`.
func letter(words string) []byte {
	b := &bytes.Buffer{}
	b.WriteString("%PDF-1.4\n")
	var at []int
	obj := func(s string) {
		at = append(at, b.Len())
		fmt.Fprintf(b, "%d 0 obj\n%s\nendobj\n", len(at), s)
	}
	text := "BT /F1 32 Tf 72 700 Td (" + words + ") Tj ET"
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>")
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	start := b.Len()
	fmt.Fprintf(b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(b, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return b.Bytes()
}

type file struct {
	mime string
	data []byte
	// what the server calls it (Content-Disposition), where that isn't its path
	name string
}

func main() {
	files := map[string]file{
		"offer":     {"application/pdf", letter("The offer"), "offer-2026.pdf"},
		"page.html": {"text/html", []byte("<!doctype html><title>x</title><h1>Never drawn</h1><script>document.title='ran'</script><img src=\"https://example.invalid/pixel.png\">"), ""},
		"notes.txt": {"text/plain; charset=utf-8", []byte("Zażółć gęślą jaźń\n"), ""},
		"core.bin":  {"application/octet-stream", []byte{0x7f, 'E', 'L', 'F', 0, 0, 1, 2, 3, 0, 0}, ""},
		"ada.vcf":   {"text/vcard", []byte("BEGIN:VCARD\r\nVERSION:3.0\r\nN:Lovelace;Ada;;;\r\nFN:Ada Lovelace\r\nTEL:+44 20 7946 0958\r\nEND:VCARD\r\n"), ""},
		"bell.wav":  {"audio/wav", tone(2), ""},
		"long.wav":  {"audio/wav", tone(90), ""},
	}
	var mu sync.Mutex
	asked := map[string]int{} // "whole long.wav", "part long.wav"

	mux := http.NewServeMux()
	mux.HandleFunc("GET /files/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		mu.Lock()
		f, ok := files[name]
		if r.Header.Get("Range") != "" {
			asked["part "+name]++
		} else {
			asked["whole "+name]++
		}
		mu.Unlock()
		if !ok {
			http.Error(w, "gone", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", f.mime)
		if f.name != "" {
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", f.name))
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.data))
	})
	// a server that knows no parts, and sends the file slowly
	mux.HandleFunc("GET /whole/{name}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		f, ok := files[r.PathValue("name")]
		mu.Unlock()
		if !ok {
			http.Error(w, "gone", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", f.mime)
		w.Header().Set("Content-Length", fmt.Sprint(len(f.data)))
		for b := f.data; len(b) > 0; {
			n := min(len(b), len(f.data)/20+1)
			if _, err := w.Write(b[:n]); err != nil {
				return
			}
			b = b[n:]
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	})
	// half a file, and the rest once the test says so: a page of the viewer on its way
	rest := make(chan struct{})
	var once sync.Once
	mux.HandleFunc("GET /half/half.txt", func(w http.ResponseWriter, r *http.Request) {
		// (long enough to be handed on: the system holds back a text's first 512 bytes)
		words := []byte(strings.Repeat("The first half.\n", 100) + strings.Repeat("The other half.\n", 100))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprint(len(words)))
		_, _ = w.Write(words[:len(words)/2])
		w.(http.Flusher).Flush()
		select {
		case <-rest:
			_, _ = w.Write(words[len(words)/2:])
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("POST /rest", func(w http.ResponseWriter, _ *http.Request) { once.Do(func() { close(rest) }) })
	mux.HandleFunc("PUT /up/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		name := path.Base(r.PathValue("name"))
		mu.Lock()
		files[name] = file{r.Header.Get("Content-Type"), b, ""}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"id": name, "name": name, "mime": r.Header.Get("Content-Type"), "size": len(b), "src": "/api/apps/ux-m/files/" + name})
	})
	mux.HandleFunc("GET /asked", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(asked)
	})
	xbin.Serve(mux)
}
