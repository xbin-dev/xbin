//go:build linux && integration

package preview

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// What a render reports of a page is the page's own: every error it throws,
// and none that the browser's driver made. A tile's document is sandboxed
// (its origin opaque), where merely reading navigator.serviceWorker throws,
// so nothing of ours may read it there. Service workers stay shut out
// everywhere, also where a page could have one.
func TestPageErrorsAreThePagesOwn(t *testing.T) {
	fs := testRootfs(t)
	const sandboxed = "sandbox allow-scripts allow-forms"
	// registers a worker every way a page has, and says what became of it (the
	// render waits for a page's frames: its frame says when it is drawn)
	const registers = `<!doctype html><title>worker</title><p id=o></p><iframe id=f></iframe><script type=module>
const drawn = f.contentDocument.documentElement.dataset, settled = [];
drawn.xbinReady = 'pending';
const ask = (what, p) => Promise.resolve(p).then(() => settled.push(what + ' registered'), (e) => settled.push(what + ' ' + e));
const own = Object.getPrototypeOf(navigator.serviceWorker).register;
ask('plain', navigator.serviceWorker.register('/sw.js'));
ask('the prototype', own.call(navigator.serviceWorker, '/sw.js?2'));
ask('a frame', f.contentWindow.navigator.serviceWorker.register('/sw.js?3'));
await new Promise((r) => setTimeout(r, 1000));
o.textContent = 'secure:' + isSecureContext + ' settled:' + settled.join() + ' have:' + (await navigator.serviceWorker.getRegistrations()).length;
drawn.xbinReady = '1';
</script>`
	pages := map[string]struct {
		csp, body string
		errors    []string // each named once, no other
		says      string
	}{
		"/plain": {csp: sandboxed, body: `<!doctype html><title>plain</title><p>nothing wrong</p>`, says: "nothing wrong"},
		"/own": {csp: sandboxed, body: `<!doctype html><title>own</title><p>two of its own</p>
<script>navigator.serviceWorker.register('/sw.js')</script><script>throw new Error('the page broke')</script>`,
			errors: []string{"Failed to read the 'serviceWorker' property from 'Navigator'", "the page broke"}, says: "two of its own"},
		"/framed": {body: `<!doctype html><title>framed</title><p>a shell</p><iframe src="/plain" sandbox="allow-scripts"></iframe>`, says: "a shell"},
		"/worker": {body: registers, says: "secure:true settled: have:0"},
	}
	var mu sync.Mutex
	var workers []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/sw.js") {
			mu.Lock()
			workers = append(workers, r.URL.String())
			mu.Unlock()
			w.Header().Set("Content-Type", "text/javascript")
			return
		}
		page, ok := pages[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNoContent) // (the icon)
			return
		}
		if page.csp != "" {
			w.Header().Set("Content-Security-Policy", page.csp)
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, page.body)
	})
	svc := &Service{Host: fixedHost{mux}, Rootfs: fs, Uncapped: true, PerUser: 4, Total: 4}
	for path, page := range pages {
		t.Run(path[1:], func(t *testing.T) {
			t.Parallel()
			res, err := svc.Render(context.Background(), Request{UserID: path, URL: "http://127.0.0.1:19044" + path})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(res.Snapshot, page.says) {
				t.Errorf("it shows %q, want %q", res.Snapshot, page.says)
			}
			var got []string
			for _, e := range res.PageErrors {
				got = append(got, fmt.Sprint(e["message"]))
			}
			if len(got) != len(page.errors) || slices.ContainsFunc(page.errors, func(want string) bool {
				return !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, want) })
			}) {
				t.Errorf("page errors %q, want one of each of %q", got, page.errors)
			}
			if len(res.Console) != 0 {
				t.Errorf("console lines nobody wrote: %v", res.Console)
			}
		})
	}
	t.Cleanup(func() {
		if len(workers) != 0 {
			t.Errorf("a service worker's script was asked for: %q", workers)
		}
	})
}
