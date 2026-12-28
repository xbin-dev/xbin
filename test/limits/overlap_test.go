//go:build linux && integration

package limits

// overlap_test.go — two versions of a tile that uses most of its memory
// limit (D440), on a real isolated xbind whose cgroup has no swap: the tile is
// saved while its old version still answers, so both live for as long as the
// test wants.

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// keepSource holds 60 MiB from its start on. POST /hold answers with its
// process's name once the body has ended; GET /holding is how many it holds.
const keepSource = `package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const version = %d

var nonce = strconv.FormatInt(time.Now().UnixNano(), 36)

func main() {
	if _, err := syscall.Mmap(-1, 0, 60<<20, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE|syscall.MAP_POPULATE); err != nil {
		panic(err)
	}
	var holding atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /nonce", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, nonce) })
	mux.HandleFunc("GET /holding", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, holding.Load()) })
	mux.HandleFunc("POST /hold", func(w http.ResponseWriter, r *http.Request) {
		holding.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, nonce)
	})
	xbin.Serve(mux)
}
`

// saveOverHalf: neither version is killed, the leaf holds more than one
// version's limit while both live and exactly the tile's own afterwards, the
// request the old one held is answered, nobody is told another limit and no
// alert appears.
func saveOverHalf(t *testing.T, d *xbindtest.Daemon, base string) {
	const tile = "apps/keep"
	write := func(version int) {
		d.WriteTile(t, tile, map[string]string{
			"go.mod":          "module keep\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
			"backend/main.go": fmt.Sprintf(keepSource, version),
			"xbin.json":       `{"runtime":"go"}`,
		})
	}
	write(1)
	first := nonce(t, d, tile)
	leaf := leafDir(t, d, base, tile)
	limit := strconv.Itoa(96 << 20)
	if got := readStr(filepath.Join(leaf, "memory.max")); got != limit {
		t.Fatalf("alone: memory.max %s, want 96 MiB", got)
	}

	body, finish := io.Pipe()
	held := make(chan string, 1)
	go func() { held <- d.Call(t, http.MethodPost, "/api/"+tile+"/hold", body).String() }()
	defer finish.Close()
	_, _ = finish.Write([]byte("x")) // the request is under way
	xbindtest.Eventually(t, time.Minute, "the request held", func() (bool, string) {
		r := d.Call(t, http.MethodGet, "/api/"+tile+"/holding", nil)
		return r.String() == "1", r.String()
	})

	write(2)
	xbindtest.Eventually(t, 3*time.Minute, "the new version", func() (bool, string) {
		r := d.Call(t, http.MethodGet, "/api/"+tile+"/nonce", nil)
		if r.Status != 200 {
			t.Errorf("a request during the save: %d %s", r.Status, r)
		}
		return r.Status == 200 && r.String() != first, r.String()
	})
	if got := readStr(filepath.Join(leaf, "memory.max")); got != strconv.Itoa(192<<20) {
		t.Errorf("both live: memory.max %s, want twice 96 MiB", got)
	}
	if n, _ := strconv.Atoi(readStr(filepath.Join(leaf, "memory.current"))); n <= 96<<20 {
		t.Errorf("both live in %d MiB: this test means to need more than 96", n>>20)
	}
	var procs struct {
		Sandboxes []struct {
			ID, Kind, Status string
			Limit            struct{ Mem int64 }
		}
	}
	d.Must(t, http.MethodGet, "/api/xbin/tiles/runtime/procs?tile="+tile, nil, 200).Decode(t, &procs)
	if len(procs.Sandboxes) != 2 {
		t.Errorf("both live: the runtime lists %+v", procs.Sandboxes)
	}
	for _, s := range procs.Sandboxes {
		if s.Limit.Mem != 96<<20 {
			t.Errorf("both live: %s (%s) says a limit of %d MiB, want the tile's 96", s.ID, s.Status, s.Limit.Mem>>20)
		}
	}
	var lim struct{ Tile row }
	d.Must(t, http.MethodGet, "/api/xbin/limits?tile="+tile, nil, 200).Decode(t, &lim)
	if m := lim.Tile.Limits["memMiB"]; m.Effective != 96 || m.Applied != 0 {
		t.Errorf("both live: the tile's row says %+v, want 96 and nothing that waits", m)
	}

	finish.Close()
	if got := <-held; got != first {
		t.Errorf("the held request answered %q, want the old version's %q", got, first)
	}
	xbindtest.Eventually(t, 30*time.Second, "the tile's own limit again", func() (bool, string) {
		got := readStr(filepath.Join(leaf, "memory.max"))
		return got == limit, got
	})
	if r := d.Call(t, http.MethodGet, "/api/"+tile+"/nonce", nil); r.Status != 200 || r.String() == first {
		t.Errorf("after the old one went: %d %s", r.Status, r)
	}
	if a := findAlert(alerts(t, d), "oom", tile); a != nil {
		t.Errorf("an alert: %+v", *a)
	}
	b, _ := os.ReadFile(filepath.Join(d.WS, ".xbin", "log", util.CompKey(tile)+".log"))
	if strings.Contains(string(b), "OOM-killed") {
		t.Errorf("the backend log tells of a kill:\n%s", b)
	}
}
