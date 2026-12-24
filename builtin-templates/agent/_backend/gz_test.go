package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// gzGet asks h for gzip and answers what came, undone.
func gzGet(t *testing.T, h http.Handler, hdr map[string]string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	r := httptest.NewRequest("GET", "/x", nil)
	r.Header.Set("Accept-Encoding", "gzip, deflate, br")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	gzipped(h).ServeHTTP(w, r)
	if w.Header().Get("Content-Encoding") != "gzip" {
		return w, w.Body.String()
	}
	if got := w.Header().Get("Content-Length"); got != fmt.Sprint(w.Body.Len()) {
		t.Errorf("Content-Length %s of %d bytes", got, w.Body.Len())
	}
	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return w, string(b)
}

var gzRows = func() []string {
	out := make([]string, 400)
	for i := range out {
		out[i] = fmt.Sprintf("row %d of the board", i)
	}
	return out
}()

// Whole JSON answers of this backend's own, to a client that asks: status,
// type and body are what they were, a third of the bytes.
func TestGzipOwnJSON(t *testing.T) {
	answer := func(status int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { xbin.WriteJSON(w, status, gzRows) })
	}
	want, _ := json.Marshal(gzRows)
	w, got := gzGet(t, answer(201), nil)
	if w.Code != 201 || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Vary") != "Accept-Encoding" || got != string(want)+"\n" {
		t.Fatalf("%d %v, %d bytes", w.Code, w.Header(), len(got))
	}
	if n := w.Body.Len(); n*3 > len(want) {
		t.Errorf("%d bytes of %d", n, len(want))
	}
	if gzInHand.Load() != 0 {
		t.Errorf("%d bytes still counted as in hand", gzInHand.Load())
	}
	// the same answer is as long each time (a filler drawn anew would fall to
	// its shortest); another one's length isn't told by its content alone
	again, _ := gzGet(t, answer(201), nil)
	if again.Body.Len() != w.Body.Len() {
		t.Errorf("the same answer: %d and %d bytes", w.Body.Len(), again.Body.Len())
	}
	for _, hdr := range []map[string]string{{"Accept-Encoding": "identity"}, {"Accept-Encoding": "gzip;q=0"}, {"Range": "bytes=0-9"}, {"Upgrade": "websocket"}} {
		if w, got := gzGet(t, answer(200), hdr); w.Header().Get("Content-Encoding") != "" || got != string(want)+"\n" {
			t.Errorf("%v: %v", hdr, w.Header())
		}
	}
}

// Everything else goes out as the handler wrote it.
func TestGzipLeavesAlone(t *testing.T) {
	long := `{"a":"` + strings.Repeat("a line of a file ", 200) + `"}`
	for name, h := range map[string]http.HandlerFunc{
		"short":        func(w http.ResponseWriter, _ *http.Request) { xbin.WriteJSON(w, 200, map[string]int{"ok": 1}) },
		"another type": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, long) },
		"a declared length": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", fmt.Sprint(len(long)))
			_, _ = io.WriteString(w, long)
		},
		"encoded already": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "br")
			_, _ = io.WriteString(w, long)
		},
		"nothing to say": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(204)
		},
		"longer than is held": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			for range gzMax/len(long) + 2 {
				_, _ = io.WriteString(w, long)
			}
		},
	} {
		plain := httptest.NewRecorder()
		h(plain, httptest.NewRequest("GET", "/x", nil))
		w, got := gzGet(t, h, nil)
		if w.Header().Get("Content-Encoding") == "gzip" || w.Code != plain.Code || got != plain.Body.String() {
			t.Errorf("%s: %d, %d bytes, %v", name, w.Code, len(got), w.Header())
		}
	}
	if gzInHand.Load() != 0 {
		t.Errorf("%d bytes still counted as in hand", gzInHand.Load())
	}
}

// A flush means flush: what a handler wrote is with its client before the
// handler goes on, and the answer stays plain (an event stream, whatever its
// type says).
func TestGzipNeverHoldsAStream(t *testing.T) {
	step := make(chan struct{})
	srv := httptest.NewServer(gzipped(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for i := range 3 {
			fmt.Fprintf(w, "{\"n\":%d}\n", i)
			w.(http.Flusher).Flush()
			<-step
		}
	})))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("a stream was compressed")
	}
	rd := bufio.NewReader(resp.Body)
	for i := range 3 { // (each line read while the handler waits)
		if line, err := rd.ReadString('\n'); err != nil || line != fmt.Sprintf("{\"n\":%d}\n", i) {
			t.Fatalf("line %d: %q %v", i, line, err)
		}
		step <- struct{}{}
	}
}

// A handler that dies half-way has sent nothing: the client sees a cut
// connection, never a short answer that reads as whole.
func TestGzipPanic(t *testing.T) {
	srv := httptest.NewUnstartedServer(gzipped(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.Repeat("[1]", 1000))
		panic(http.ErrAbortHandler)
	})))
	srv.Start()
	defer srv.Close()
	if resp, err := http.Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Fatalf("answered %s", resp.Status)
	}
	if gzInHand.Load() != 0 {
		t.Errorf("%d bytes still counted as in hand", gzInHand.Load())
	}
}

// Past the budget an answer goes out as before, whole.
func TestGzipBudget(t *testing.T) {
	was := gzBudget
	gzBudget = 2 << 10
	defer func() { gzBudget = was }()
	want, _ := json.Marshal(gzRows)
	w, got := gzGet(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { xbin.WriteJSON(w, 200, gzRows) }), nil)
	if w.Header().Get("Content-Encoding") != "" || got != string(want)+"\n" {
		t.Errorf("%v, %d bytes", w.Header(), len(got))
	}
}

// Who reads this backend from inside: a Go program's client asks for gzip
// by itself and reads the plain answer — a partition relaying the global
// instance's (gwcall.go), a hosted agent, another tile's backend.
func TestGzipIsUndoneByGoClients(t *testing.T) {
	inner := httptest.NewUnstartedServer(gzipped(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !takesGzip(r.Header) {
			t.Error("the client asked for no gzip: this test shows nothing")
		}
		xbin.WriteJSON(w, 200, gzRows)
	})))
	sock := t.TempDir() + "/gw"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	inner.Listener.Close()
	inner.Listener = ln
	inner.Start()
	defer inner.Close()
	t.Setenv("XBIN_GATEWAY", sock)
	r, err := gwDo(t.Context(), "GET", "http://xbin/api/x", nil, "")
	var rows []string
	if err != nil || r.Status != 200 || r.Type != "application/json" || json.Unmarshal(r.Body, &rows) != nil || len(rows) != len(gzRows) {
		t.Fatalf("%v: %d %s, %d rows", err, r.Status, r.Type, len(rows))
	}
}
