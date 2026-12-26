//go:build integration

package test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/portlease"
)

// counterNative is plans/native.md §18.1 — used when examples/counter-go
// ships no native.js of its own.
const counterNative = `import { html, render } from '/vendor/xb-native.js';
const api = (p, o) => xbin.fetch(` + "`/api/${xbin.self}${p}`" + `, o);
let count = null, busy = false;
async function load() { count = (await (await api('/count')).json()).count; paint(); }
async function inc() {
  busy = true; paint();
  try { await api('/count', { method: 'POST' }); await load(); }
  finally { busy = false; paint(); }
}
const paint = () => render(html` + "`" + `
  <screen title="Counter" style="form">
    <section>
      <row title="Count" detail=${count ?? '…'} mono="detail"/>
      <button role="primary" icon="plus" ?busy=${busy} @tap=${inc}>+1</button>
    </section>
  </screen>` + "`" + `);
load();
`

// snoopNative tries to use the credential bx lends the browser for things
// it must not reach: every raw fetch must come back 401, while xbin.fetch
// (the tile's frame token) is the tile itself.
const snoopNative = `import { html, render } from '/vendor/xb-native.js';
const st = async (p, f = fetch) => { try { return String((await f(p)).status); } catch (e) { return 'ERR'; } };
const rows = [];
const paint = () => render(html` + "`" + `<screen title="Snoop"><section>${rows.map(([k, v]) => html` + "`" + `<row title=${k} detail=${v}/>` + "`" + `)}</section></screen>` + "`" + `);
paint();
rows.push(['raw-whoami', await st('/api/xbin/whoami')]);
rows.push(['raw-counter-api', await st('/api/apps/counter/count')]);
rows.push(['raw-counter-doc', await st('/c/apps/counter/?native=1')]);
console.warn(` + "`snoop raw-counter-doc ${rows[2][1]}`" + `);
rows.push(['framed-whoami', await (await xbin.fetch('/api/xbin/whoami')).json().then((w) => w.id)]);
paint();
`

// TestBxNative runs bx native tree / preview --native / lint --native
// against a real auth-ON xbind with the owner token, the way bx runs on the
// host: headless Chromium through bx's proxy, the live Go backend, and a
// replayed fixture. Skips without node + Playwright's Chromium
// (PLAYWRIGHT_DIR, or a global install).
func TestBxNative(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on PATH")
	}
	dir := t.TempDir()
	bx := filepath.Join(dir, "bx")
	if out, err := exec.Command("go", "build", "-o", bx, filepath.Join(repo, "cmd", "bx")).CombinedOutput(); err != nil {
		t.Fatalf("build bx: %s", out)
	}
	nws := filepath.Join(dir, "ws")
	addr := portlease.Addr(t)
	base := "http://" + addr
	cmd := exec.Command(xbindBin, "--workspace", nws, "--listen", addr, "--insecure-vault")
	cmd.Env = append(os.Environ(), "XBIN_SDK_PATH="+filepath.Join(repo, "sdk"))
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	startDaemon(t, cmd, nws)
	if !waitFor(func() bool {
		r, err := http.Get(base + "/healthz")
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	}, 10*time.Second) {
		t.Fatalf("xbind never healthy: %s", logs.String())
	}

	counter := filepath.Join(nws, "apps", "counter")
	if out, err := exec.Command("cp", "-r", filepath.Join(repo, "examples", "counter-go"), counter).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if _, err := os.Stat(filepath.Join(counter, "native.js")); err != nil {
		if err := os.WriteFile(filepath.Join(counter, "native.js"), []byte(counterNative), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snoop := filepath.Join(nws, "apps", "snoop")
	must(t, os.MkdirAll(snoop, 0o755))
	must(t, os.WriteFile(filepath.Join(snoop, "xbin.json"), []byte("{}"), 0o644))
	must(t, os.WriteFile(filepath.Join(snoop, "native.js"), []byte(snoopNative), 0o644))
	// a tile with a card alone: the starter's, as a new tile from it has it
	lone := filepath.Join(nws, "apps", "lone")
	must(t, os.MkdirAll(lone, 0o755))
	must(t, os.WriteFile(filepath.Join(lone, "xbin.json"), []byte(`{"mobile": {"screen": "./card.js", "card": {"span": 2, "rows": 3}}}`), 0o644))
	must(t, os.WriteFile(filepath.Join(lone, "index.html"), []byte("<!doctype html><p>lone</p>"), 0o644))
	must(t, os.WriteFile(filepath.Join(lone, "card.js"), []byte(mustReadFile(t, filepath.Join(repo, "builtin-templates", "starter", "card.js"))), 0o644))
	tok := strings.TrimSpace(mustReadFile(t, filepath.Join(nws, ".xbin", "token")))

	// the cold Go build: wait until the backend answers before timing bx
	if !waitFor(func() bool {
		rq, _ := http.NewRequest("GET", base+"/api/apps/counter/count", nil)
		rq.Header.Set("Authorization", "Bearer "+tok)
		r, err := http.DefaultClient.Do(rq)
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	}, 120*time.Second) {
		t.Fatalf("counter backend never came up: %s", logs.String())
	}

	run := func(args ...string) (string, string, error) {
		c := exec.Command(bx, args...)
		c.Dir = dir
		env := []string{"XBIN_URL=" + base, "XBIN_WORKSPACE=" + nws}
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "XBIN_") {
				env = append(env, kv)
			}
		}
		c.Env = env
		var so, se bytes.Buffer
		c.Stdout, c.Stderr = &so, &se
		err := c.Run()
		return so.String(), se.String(), err
	}

	out, errOut, err := run("native", "tree", "apps/counter")
	if strings.Contains(errOut, "headless run unavailable") {
		t.Skipf("no headless browser: %s", errOut)
	}
	if err != nil {
		t.Fatalf("bx native tree: %v\n%s%s", err, out, errOut)
	}
	if treeRows(t, out)["Count"] != "0" || !strings.Contains(out, `"label": "+1"`) {
		t.Fatalf("counter tree from the live backend:\n%s", out)
	}

	// a replayed fixture instead of the backend, and a step
	fx := filepath.Join(dir, "fx.json")
	must(t, os.WriteFile(fx, []byte(`{"routes": {"GET /api/apps/tile/stats": [{"json": {"count": 41, "step": 1, "goal": 50, "history": []}}, {"json": {"count": 42, "step": 1, "goal": 50, "history": []}}],
		"POST /api/apps/tile/count": {"status": 204}},
		"steps": [{"tap": {"t": "button", "p": {"label": "+1"}}}]}`), 0o644))
	out, errOut, err = run("native", "tree", "apps/counter", "--data", fx)
	if err != nil || treeRows(t, out)["Count"] != "42" {
		t.Fatalf("fixture tree: %v\n%s%s", err, out, errOut)
	}

	shot := filepath.Join(dir, "shot.png")
	out, errOut, err = run("preview", "--native", "apps/counter", "--dark", "--out", shot)
	if err != nil || !strings.Contains(out, "wrote "+shot) {
		t.Fatalf("bx preview: %v\n%s%s", err, out, errOut)
	}
	png, err := os.ReadFile(shot)
	if err != nil || len(png) < 24 || string(png[1:4]) != "PNG" ||
		binary.BigEndian.Uint32(png[16:20]) != 780 || binary.BigEndian.Uint32(png[20:24]) != 1688 {
		t.Fatalf("preview is not a 780x1688 PNG (%d bytes, %v)", len(png), err)
	}

	// a mobile screen's card (D348, D350): counter-go's card entry, at a box
	// of the phone's grid; the picture is the card's body with a margin
	out, errOut, err = run("native", "tree", "apps/counter", "--card", "2x3")
	if err != nil || !strings.Contains(out, `"t": "stat"`) || !strings.Contains(out, `"call": {`) {
		t.Fatalf("bx native tree --card 2x3: %v\n%s%s", err, out, errOut)
	}
	cardShot := filepath.Join(dir, "card.png")
	out, errOut, err = run("preview", "--native", "apps/counter", "--card", "4x3", "--out", cardShot)
	if err != nil || !strings.Contains(out, "the 4x3 card's body on a 390 pt screen") {
		t.Fatalf("bx preview --card: %v\n%s%s", err, out, errOut)
	}
	png, err = os.ReadFile(cardShot)
	// a 4 × 3 card on a phone: its body 374 × 120 pt under the title bar, 16 pt of page round it, @2x
	if err != nil || len(png) < 24 || string(png[1:4]) != "PNG" ||
		binary.BigEndian.Uint32(png[16:20]) != (374+32)*2 || binary.BigEndian.Uint32(png[20:24]) != (120+32)*2 {
		t.Fatalf("card preview is not an 812x304 PNG (%d bytes, %v)", len(png), err)
	}
	if _, errOut, err = run("native", "tree", "apps/counter", "--card", "2x3", "--widget"); err == nil || !strings.Contains(errOut, "pick one") {
		t.Fatalf("--card with --widget: %v %s", err, errOut)
	}

	// the tile's code never borrows bx's credential
	out, errOut, err = run("native", "tree", "apps/snoop")
	if err != nil {
		t.Fatalf("snoop tree: %v\n%s%s", err, out, errOut)
	}
	got := treeRows(t, out)
	for k, want := range map[string]string{"raw-whoami": "401", "raw-counter-api": "401", "raw-counter-doc": "401", "framed-whoami": "apps/snoop"} {
		if got[k] != want {
			t.Errorf("snoop %s = %q, want %q (tree %s)", k, got[k], want, out)
		}
	}

	// lint the workspace: both native tiles render; coverage names the rest
	out, errOut, err = run("lint", "--native")
	if err != nil {
		t.Fatalf("bx lint --native: %v\n%s%s", err, out, errOut)
	}
	// counter-go declares its card (4xauto, min 2x2): lint draws it at each box, the auto one last
	for _, want := range []string{"apps/counter  (native.js)", "rendered: first tree in", "needs app primitives rev 1: fragment menu meter screen section sheet stack stat; ", "web only: ",
		"card 2x2  ", "card 4xauto  "} {
		if !strings.Contains(out, want) {
			t.Errorf("lint: no %q in\n%s", want, out)
		}
	}
	// the coverage line, exactly: counter, snoop and the scaffold's admin
	// console have a native UI; apps/lone has a card alone (a card entry, no
	// native view: D350's second round) — counted as that, neither a native
	// UI nor web only, and linted for its card at each size it declares
	lines := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		for _, p := range []string{"native coverage: ", "card alone: ", "web only: ", "apps/lone  "} {
			if strings.HasPrefix(l, p) {
				lines[p] = l
			}
		}
	}
	if got, want := lines["native coverage: "], "native coverage: 3 of 7 tiles have a native UI, 1 more a card alone (its web page for the rest) — 3 clean, 1 with warnings, 0 with errors"; got != want {
		t.Errorf("lint coverage line:\n got %q\nwant %q\n%s", got, want, out)
	}
	if lines["card alone: "] != "card alone: apps/lone" || lines["apps/lone  "] != "apps/lone  (card card.js, no native view)" ||
		strings.Contains(lines["web only: "], "apps/lone") {
		t.Errorf("lint: a tile with a card alone: %q %q %q\n%s", lines["card alone: "], lines["apps/lone  "], lines["web only: "], out)
	}
	// no shipped card clips at a size it declares (the admin console's 2x2 did)
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "warn" && f[1] == "card" {
			t.Errorf("lint: a card warning: %s\n%s", l, out)
		}
	}
	// …and while snoop's page runs in that sweep, counter's runtime document
	// (probed in the same run) is not lent bx's credential: each tile has
	// its own proxy (review — with one, snoop lifted counter's frame token)
	if !strings.Contains(out, "snoop raw-counter-doc 401") {
		t.Errorf("lint sweep: snoop reached counter's document with bx's credential:\n%s", out)
	}

	// a broken native UI fails the lint with the runtime's own words
	must(t, os.WriteFile(filepath.Join(snoop, "native.js"), []byte("import { html, render } from '/vendor/xb-native.js';\nrender(html`<screen><blink/></screen>`);\n"), 0o644))
	out, _, err = run("lint", "--native", "apps/snoop")
	if err == nil || !strings.Contains(out, "unknown-tag: <blink>") {
		t.Fatalf("broken lint: %v\n%s", err, out)
	}

	// an entry that throws while loading: the runtime document boots it, so
	// the runtime reports kind "module" (the app's fast web fallback), not
	// just an uncaught page error
	must(t, os.WriteFile(filepath.Join(snoop, "native.js"), []byte("import '/vendor/xb-native.js';\nthrow new Error('no config yet');\n"), 0o644))
	out, _, err = run("lint", "--native", "apps/snoop")
	if err == nil || !strings.Contains(out, "module: ") || !strings.Contains(out, "no config yet") {
		t.Fatalf("throwing entry: %v\n%s", err, out)
	}
}

// treeRows maps each row's title to its detail in a printed tree.
func treeRows(t *testing.T, out string) map[string]string {
	t.Helper()
	type node struct {
		T string         `json:"t"`
		P map[string]any `json:"p"`
		C []node         `json:"c"`
	}
	var tree struct {
		V    int  `json:"v"`
		Root node `json:"root"`
	}
	if err := json.Unmarshal([]byte(out), &tree); err != nil || tree.V != 1 {
		t.Fatalf("tree JSON (%v):\n%s", err, out)
	}
	rows := map[string]string{}
	var walk func(n node)
	walk = func(n node) {
		if n.T == "row" {
			title, _ := n.P["title"].(string)
			detail, _ := n.P["detail"].(string)
			rows[title] = detail
		}
		if n.T == "stat" { // a number that matters: the counter's count
			label, _ := n.P["label"].(string)
			value, _ := n.P["value"].(string)
			rows[label] = value
		}
		for _, c := range n.C {
			walk(c)
		}
	}
	walk(tree.Root)
	return rows
}
