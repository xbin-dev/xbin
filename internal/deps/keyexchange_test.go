package deps

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A tile's Go program agrees with other servers on a key exchange that a quantum
// computer can't undo later (X25519MLKEM768), however old a Go its go.mod names:
// the go line of the build's go.work decides, which is 1.24 at least, the first
// that has it. A tile that wants it otherwise says so itself (//go:debug).
func TestATilesTLSIsHybrid(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go")
	}
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}} // nothing else is let in
	srv.StartTLS()
	defer srv.Close()
	t.Setenv("SERVER", srv.Listener.Addr().String())
	const program = `package main

import (
	"crypto/tls"
	"fmt"
	"os"
)

func main() {
	c, err := tls.Dial("tcp", os.Getenv("SERVER"), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		fmt.Println("no:", err)
		return
	}
	fmt.Println("in")
	c.Close()
}
`
	root := t.TempDir()
	wsFiles(t, root, map[string]string{
		"apps/old/go.mod":          "module old\n\ngo 1.21\n",
		"apps/old/backend/main.go": program,
		"apps/new/go.mod":          "module new\n\ngo 1.26.0\n",
		"apps/new/backend/main.go": program,
		"apps/not/go.mod":          "module not\n\ngo 1.24\n",
		"apps/not/backend/main.go": "//go:debug tlsmlkem=0\n" + program,
	})
	for tile, in := range map[string]bool{"apps/old": true, "apps/new": true, "apps/not": false} {
		for name, own := range map[string]*RootWork{"xbind's go.work": nil, "a go.work of the workspace's own": {Go: "1.21"}} {
			w := BuildWork(Build{Tile: tile, Own: []Module{wsModule(root, tile)}, Root: own, Std: goStd})
			out, err := goBuildRun(t, gobin, w, filepath.Join(root, tile))
			if err != nil || (out == "in") != in || (!in && !strings.HasPrefix(out, "no: ")) {
				t.Errorf("%s with %s: %q %v\n%s", tile, name, out, err, w.GoWork)
			}
		}
	}
}
