//go:build linux && integration

package limits

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// gomemSrc keeps ?live= MB, makes ?garbage= MB of garbage, lets go of it all
// but ?keep= MB, and says what the program holds then.
const gomemSrc = `package main

import (
	"encoding/json"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

var (
	mu   sync.Mutex
	kept [][]byte
	sink []byte
	run  = strconv.FormatInt(time.Now().UnixNano(), 36) // this process, another one after a kill
)

func take(mb int) (l [][]byte) {
	for range mb * 16 {
		b := make([]byte, 64<<10)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		l = append(l, b)
	}
	return l
}

func held() int {
	b, _ := os.ReadFile("/proc/self/status")
	_, r, _ := strings.Cut(string(b), "RssAnon:")
	kb, _ := strconv.Atoi(strings.Fields(r)[0])
	return kb >> 10
}

func main() {
	http.HandleFunc("GET /mem", func(w http.ResponseWriter, r *http.Request) {
		n := func(k string) int { v, _ := strconv.Atoi(r.FormValue(k)); return v }
		mu.Lock()
		defer mu.Unlock()
		if live := n("live"); live > 0 {
			kept = nil
			l := take(live)
			for range n("garbage") {
				sink = take(1)[0]
			}
			kept = slices.Clone(l[:n("keep")*16])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"target": debug.SetMemoryLimit(-1), "held": held(), "run": run})
	})
	xbin.Serve(nil)
}
`

// A Go backend with half of its limit in use isn't ended for garbage, and one
// that has needed much for a moment gives it back once it is idle.
func TestGoBackendKeepsToItsMemory(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Cgroup: xbindCgroup(t), Env: []string{"XBIN_LIMIT_MEM=256M"}})
	const tile = "apps/gomem"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime":"go"}` + "\n", "backend/main.go": gomemSrc,
		"go.mod": "module limits/gomem\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n"})
	type mem struct {
		Target int64
		Run    string
		Held   int
	}
	ask := func(q string) (m mem) {
		t.Helper()
		if err := json.Unmarshal(d.Must(t, "GET", "/api/"+tile+"/mem"+q, nil, 200).Body, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	first := ask("")
	if first.Target != 256<<20/10*8 {
		t.Fatalf("the collector's target is %d, want 80 %% of 256 MiB", first.Target)
	}
	busy := ask("?live=140&garbage=3000&keep=140")
	if busy.Run != first.Run || busy.Held < 140 {
		t.Fatalf("with 140 MB in use of 256: %+v, before it %+v", busy, first)
	}
	if after := ask("?live=150&keep=5"); after.Held < 100 {
		t.Fatalf("the moment is over, and it holds %d MB already: this shows nothing", after.Held)
	}
	xbindtest.Eventually(t, time.Minute, "the idle backend to give its memory back", func() (bool, string) {
		m := ask("")
		return m.Run == first.Run && m.Held < 30, d.URL
	})
}
