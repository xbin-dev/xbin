package xbin

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
)

// A preview is asked for at a place as a link names one: its query only
// where it has one, which an xbind from before it doesn't know.
func TestPreviewPlace(t *testing.T) {
	sock := sockPath(t, "gw.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var asked []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.URL.Path+" "+string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"Orders"}`))
	})}
	go srv.Serve(ln)
	defer srv.Close()
	t.Setenv("XBIN_GATEWAY", sock)
	t.Setenv("XBIN_TOKEN", "tok")
	clientOnce, personOnce = sync.Once{}, sync.Once{}
	defer func() { clientOnce, personOnce = sync.Once{}, sync.Once{} }()
	if res, err := PreviewTile(context.Background(), "apps/orders", "top"); err != nil || res.Title != "Orders" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := PreviewPlace(context.Background(), TilePlace{Tile: "apps/orders", Query: "order=17", At: "top"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{`/api/xbin/preview {"at":"top","tile":"apps/orders"}`, `/api/xbin/preview {"at":"top","query":"order=17","tile":"apps/orders"}`}
	for i := range want {
		if i >= len(asked) || asked[i] != want[i] {
			t.Fatalf("asked %q, want %q", asked, want)
		}
	}
}
