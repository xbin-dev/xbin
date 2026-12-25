// The UI tests' tile whose notifications have buttons
// (XbinNoticeActionsTests, D423): it keeps what it heard (GET /heard), so a
// test reads what a press sent; /fail answers 500 with words of its own, and
// /slow answers once POST /release comes.
package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
)

type call struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Body   string `json:"body"`
	User   string `json:"user"`
}

func main() {
	var mu sync.Mutex
	heard := []call{}
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		mu.Lock()
		held := release
		switch r.URL.Path {
		case "/heard":
			_ = json.NewEncoder(w).Encode(heard)
			mu.Unlock()
			return
		case "/release":
			close(release)
			release = make(chan struct{})
			mu.Unlock()
			return
		}
		heard = append(heard, call{r.Method, r.URL.RequestURI(), string(body), r.Header.Get("X-XBin-User")})
		mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/fail"):
			http.Error(w, "the tile's own words", http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/slow"):
			select {
			case <-held:
			case <-r.Context().Done():
			}
		}
	})
	ln, err := net.Listen("unix", os.Getenv("XBIN_SOCKET"))
	if err != nil {
		panic(err)
	}
	panic(http.Serve(ln, h))
}
