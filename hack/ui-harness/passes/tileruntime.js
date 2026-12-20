// hack/ui-harness/passes/tileruntime.js — the tile window's Runtime tool
// (D388) against a real xbind: its routes (docs/protocol/runtime.md §A
// tile's runtime) on tiles the pass makes —
//   apps/rtwin, owned by org:devs: a Go backend (GET /ping, GET /fail);
//   apps/rtcall: a Go backend that calls apps/rtwin through its binding.
// Traffic first — a person's calls and the other tile's — then, read from
// the routes in the same run and compared with what is drawn:
//   - the tool in the strip right above Logs (its gauge), its tab once a
//     window, the bar's state, the charts the answer has series for, one
//     cursor across them (each heading that bucket's values), the requests
//     unit by the rule from the real average, the peers' rows (people, the
//     calling tile by its title, their counts), the process tree (the
//     backend, its first process marked, a number of open files), the
//     limits section;
//   - an admin's End on a `sleep` in a terminal of the tile — ended with the
//     terminal alive where the sandbox has a cgroup leaf (HARNESS_ISOLATE),
//     else xbind's refusal with the stop offered, in the row; Restart (a
//     start mark by `manual`, a new generation), Stop (stopped, a stop mark
//     by `stop`), the next request waking it (a wake by `people`);
//   - dev1 (terminal level through org:devs, no admin): the tab draws, no act
//     in the DOM, the admin's terminal only counted; infra1 (read level on
//     apps/reloady): the one line;
//   - a range kept in the window pref, a reload, the tab's ✕, a phone.
// Screenshots tile-runtime-*-<theme>.png (the whole tab at 1600 and 390 px,
// the cursor on, the tree).
const path = require('path');
const { URL, fs, sleep, login, closeCtx, settle, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shotEl, checker, THEME } = require('../lib');

const T = 'apps/rtwin', C = 'apps/rtcall', R = 'apps/reloady';
const WS = process.env.WS || '';
const ISO = !!process.env.HARNESS_ISOLATE;
const sel = `bx-frame[src="${T}"]`;
const prefOf = (t) => `${URL}/api/xbin/prefs/${encodeURIComponent(`term:${t.replaceAll('/', ':')}`)}`;
const BOX = { x: 160, y: 60, w: 1300, h: 900 };

const WIN = `package main

import (
	"fmt"
	"net/http"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "pong") })
	mux.HandleFunc("GET /fail", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "on purpose", http.StatusInternalServerError) })
	xbin.Serve(mux)
}
`;
const CALL = `package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /call", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		ok := 0
		for i := 0; i < n; i++ {
			resp, err := xbin.Client().Get("http://xbin/api/${T}/ping")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				ok++
			}
		}
		fmt.Fprintf(w, "%d\\n", ok)
	})
	xbin.Serve(mux)
}
`;

// a condition polled until it holds (a route's own answer, the DOM)
async function until(fn, label, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(200);
  }
}
const sum = (vals) => (vals || []).reduce((a, v) => a + (typeof v === 'number' ? v : 0), 0);

async function tileRuntime(browser) {
  const { check, skip, done } = checker(`tile-runtime-${THEME}${ISO ? '-iso' : ''}`);
  if (!WS) { skip('no $WS: the pass writes the tiles\' backends on disk'); done(); return; }
  const M = await import('../../../web/tile-runtime-model.js');
  const W = await import('../../../web/tile-runtime-words.js');
  const { formatValue } = await import('../../../web/bx-chart-model.js');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const get = async (ctx, p) => { const r = await ctx.request.get(`${URL}/api/xbin/${p}`); return { status: r.status(), body: await r.json().catch(() => null) }; };
  const api = async (method, p, data) => { const r = await A.ctx.request.fetch(`${URL}/api/xbin/${p}`, { method, data }); return { status: r.status(), body: await r.json().catch(() => null) }; };
  const hist = () => get(A.ctx, `tiles/runtime?tile=${encodeURIComponent(T)}&range=1h`);
  const peers = () => get(A.ctx, `tiles/runtime/peers?tile=${encodeURIComponent(T)}&range=1h`);
  const procs = () => get(A.ctx, `tiles/runtime/procs?tile=${encodeURIComponent(T)}`);
  const call = async (p) => (await A.ctx.request.get(`${URL}/api/${p}`)).status();
  try {
    // ---- the tiles, their backends, the binding ----
    for (const [t, owner, files] of [[T, 'org:devs', { 'xbin.json': '{\n  "title": "Runtime window",\n  "runtime": "go",\n  "expose": { "roles": { "reader": "Read the ping" } }\n}\n', 'backend/main.go': WIN }],
      [C, 'org:devs', { 'xbin.json': `{\n  "title": "Runtime caller",\n  "runtime": "go",\n  "uses": [{ "target": "${T}", "role": "reader" }]\n}\n`, 'backend/main.go': CALL }]]) {
      const mk = await api('POST', 'create', { path: t, owner, runtime: 'go', title: t === T ? 'Runtime window' : 'Runtime caller' });
      check(mk.status === 200 || mk.status === 409, `${t} exists (${mk.status})`);
      const dir = path.join(WS, t);
      await until(async () => fs.existsSync(path.join(dir, 'xbin.json')), `${t} on disk`, 15000);
      for (const [f, text] of Object.entries(files)) { fs.mkdirSync(path.dirname(path.join(dir, f)), { recursive: true }); fs.writeFileSync(path.join(dir, f), text); }
    }
    await until(async () => { const g = await api('POST', 'grants', { from: C, target: T, role: 'reader' }); return g.status < 300 || g.status === 409 || null; }, 'the binding granted', 30000);
    for (const t of [T, C]) await A.ctx.request.delete(prefOf(t));

    // ---- traffic: a person's calls (two of them refused 500) and the other tile's ----
    await until(async () => (await call(`${T}/ping`)) === 200, `${T}'s backend up`, 180000);
    for (let i = 0; i < 24; i++) await call(`${T}/ping`);
    for (let i = 0; i < 2; i++) await call(`${T}/fail`);
    const fromTile = await until(async () => { const r = await A.ctx.request.get(`${URL}/api/${C}/call?n=15`); return r.status() === 200 && (await r.text()).trim() === '15' ? 15 : null; }, `${C} calls ${T} through its binding`, 180000);
    check(fromTile === 15, `${C} called ${T} 15 times through its binding`);
    // the counts, as the routes come to have them (the proxy meters at once; CPU and memory at the 10 s tick)
    const P0 = await until(async () => {
      const p = (await peers()).body;
      const by = (k) => p?.in?.find((r) => r.peer === k);
      return by('people')?.req >= 27 && by(C)?.req >= 15 ? p : null;
    }, 'the peers counted', 30000);
    const H0 = await until(async () => { const h = (await hist()).body; return sum(h?.series?.req) >= 42 && sum(h?.series?.memAvg) > 0 ? h : null; }, 'the history counted and sampled', 40000);
    const cpRow = P0.in.find((r) => r.peer === C);
    check(cpRow.kind === 'api' && cpRow.name === 'Runtime caller' && !cpRow.hidden, `the calling tile is an edge by its title (${JSON.stringify(cpRow)})`);
    check(sum(H0.series.err) >= 2, `the two 500s are errors (${sum(H0.series.err)})`);

    // ---- the tool and the tab ----
    const { page } = A;
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, T);
    await fr(page, T, (f, t, b) => { f.open('term'); f.setPop(b); }, BOX);
    await waitSel(page, `${sel} .pane .launcher .lcard`);
    const tools = await page.locator(`${sel} .tools button.tool .tl`).allTextContents();
    check(tools.at(-1) === 'Logs' && tools.at(-2) === 'Runtime' && tools.filter((t) => t === 'Runtime').length === 1, `Runtime is in the strip, right above Logs (${tools.join(', ')})`);
    check(await page.locator(`${sel} .tools button.tool[aria-label^="Runtime"] bx-icon`).getAttribute('name') === 'gauge', 'its glyph is the gauge');
    await page.locator(`${sel} .tools button.tool[aria-label^="Runtime"]`).click();
    await waitFor(page, (t, s) => { const r = t.frameFor(s)?.testApi().runtime; return !!r && ['hist', 'procs', 'peers'].every((p) => r.parts[p].loaded); }, T, { timeout: 20000, label: 'the parts drawn' });
    await page.locator(`${sel} .tools button.tool[aria-label^="Runtime"]`).click();
    await settle(page);
    const panes = await fr(page, T, (f) => f.ide.panes);
    check(panes.flatMap((p) => p.tabs).filter((r) => r === 'runtime').length === 1 && (await fr(page, T, (f) => f.layout)) === 'runtime', 'the Runtime tab, once a window');
    const rt = () => page.locator(`${sel} bx-tile-runtime`);

    // ---- what is drawn against what the routes answered (the answers the tab drew from, and a read of ours) ----
    const drawn = await rt().evaluate((el) => {
      const r = el.shadowRoot, t = el.testApi();
      return {
        answers: t.answers, unit: t.unit, range: t.range,
        facts: [...r.querySelectorAll('.bar .state > span')].map((s) => s.textContent.trim()),
        pressed: [...r.querySelectorAll('.bar .seg')].map((g) => g.querySelector('[aria-pressed="true"]')?.dataset.v),
        charts: [...r.querySelectorAll('bx-chart')].map((c) => [c.dataset.chart, c.series.map((s) => s.label)]),
        peers: Object.fromEntries([...r.querySelectorAll('.plist')].map((l) => [l.dataset.dir, [...l.querySelectorAll('tbody tr')].map((tr) => [tr.querySelector('.nt').textContent.trim(), tr.children[1].textContent.trim()])])),
        limits: !!r.querySelector('bx-limits[view="section"]'),
      };
    });
    const h = drawn.answers.hist, pp = drawn.answers.peers, pr = drawn.answers.procs;
    const ours = (await hist()).body;
    check(h.tile === T && h.range === '1h' && h.step === 10 && h.n === 360 && ours.step === h.step && Math.abs(ours.t0 - h.t0) <= 60, `the tab read the tile's 1h history (t0 ${h.t0}, ours ${ours.t0})`);
    const want = W.stateFacts(h.state, h.now, { wakes: M.sumOf(h, 'wakes') ?? undefined, since: h.since, t0: h.t0 }).map((f) => f.text);
    check(drawn.facts.length === want.length && drawn.facts.every((f, i) => (/^last request/.test(want[i]) ? /^last request (just now|\d+ s ago|\d+ min ago)$/.test(f) : f === want[i])),
      `the bar says the state: ${JSON.stringify(drawn.facts)} (from ${JSON.stringify(h.state)}: ${JSON.stringify(want)})`);
    check(h.state.running === true, 'running, after the calls');
    const avg = M.avgPerSecond(h), unit = M.unitFor(h);
    check(drawn.unit === unit && drawn.pressed[1] === unit && drawn.pressed[0] === '1h', `the requests unit by the rule: ${avg.toFixed(4)}/s on average, so ${unit} (${drawn.pressed.join(', ')})`);
    const wantCharts = M.chartsOf(h, unit).map((c) => [c.id, c.series.map((s) => s.label)]);
    check(JSON.stringify(drawn.charts) === JSON.stringify(wantCharts), `the charts the answer has series for: ${JSON.stringify(drawn.charts)}`);
    const bad = ['cpuAvg', 'cpuMax', 'memAvg', 'memMax', 'procsMax', 'ioRead', 'ioWrite', 'netTx', 'netRx', 'req', 'err', 'durMs', 'active', 'wakes'].filter((k) => !Array.isArray(h.series[k]) || h.series[k].length !== h.n);
    check(!bad.length, `every series the protocol page lists, ${h.n} values each (${bad.length ? `not so: ${bad.join(', ')}` : 'all'})`);
    const peerWant = (list) => list.map((r) => [W.peerWords(r).label, r.kind === 'egress' ? `${W.count(r.conns ?? r.req)} conn` : W.count(r.req)]);
    check(JSON.stringify(drawn.peers.in) === JSON.stringify(peerWant(pp.in)) && JSON.stringify(drawn.peers.out) === JSON.stringify(peerWant(pp.out)),
      `the peers' rows: ${JSON.stringify(drawn.peers)} (answered ${JSON.stringify({ in: pp.in.map((r) => [r.peer, r.req, r.conns]), out: pp.out.map((r) => [r.peer, r.req, r.conns]) })})`);
    check(drawn.peers.in.some(([n, c]) => n === 'People' && Number(c) >= 27) && drawn.peers.in.some(([n, c]) => n === 'Runtime caller' && Number(c) >= 15), 'People and the calling tile among the callers, with their counts');
    check(drawn.limits, 'the limits section');
    const back = pr.sandboxes.find((s) => s.kind === 'backend');
    const firstP = back?.procs.find((p) => p.first === true);
    check(!!back && !!firstP && pr.canKill === true, `the listing has the backend, its first process marked (${JSON.stringify(back && { id: back.id, mode: back.mode, usage: back.usage, limit: back.limit, procs: back.procs.map((p) => [p.pid, p.hostPid, p.name, p.first || false, p.fds, p.cpu]) })})`);
    const tree = await rt().evaluate((el, a) => {
      const r = el.shadowRoot, row = r.querySelector(`tr.sb[data-sb="${CSS.escape(a.sb)}"]`);
      const kids = [...r.querySelectorAll('tr.pr')].filter((tr) => tr.dataset.key.startsWith(`${a.sb}:`));
      return { row: !!row, first: kids.find((tr) => tr.dataset.pid === String(a.first))?.querySelector('td.acts')?.textContent.trim(), fds: kids.map((tr) => tr.children[5].textContent.trim()), cores: kids.map((tr) => tr.children[2].textContent.trim()) };
    }, { sb: back.id, first: firstP.pid });
    check(tree.row && tree.first === 'first', `the tree: the backend's row, its first process marked first (${JSON.stringify(tree)})`);
    check(tree.fds.some((v) => /^\d+$/.test(v)) && back.procs.some((p) => typeof p.fds === 'number'), `a count of open files that is a number (${tree.fds.join(' ')})`);
    check(back.procs.every((p) => p.cpu === null || (typeof p.cpu === 'number' && p.cpu >= 0 && p.cpu < 64)) && (back.usage.cpu === null || back.usage.cpu < 64), `CPU in cores (${JSON.stringify(back.procs.map((p) => p.cpu))}, the sandbox ${back.usage.cpu})`);

    // ---- one cursor: a bucket with the calls in it, every chart's heading that bucket's values ----
    await fr(page, T, (f, t, b) => f.setPop(b), { x: 0, y: 40, w: 1600, h: 960 });
    await settle(page);
    const plot = await rt().evaluate((el) => { const p = el.shadowRoot.querySelector('bx-chart[data-chart="req"]').shadowRoot.querySelector('.plot').getBoundingClientRect(); return { x: p.x, y: p.y, w: p.width, h: p.height }; });
    const reqs = h.series.req.map((v) => (typeof v === 'number' ? v : -1));
    const at = reqs.indexOf(Math.max(...reqs.slice(0, -1)));
    await page.mouse.move(plot.x + ((at + 0.5) / h.n) * plot.w, plot.y + plot.h / 2);
    await until(() => rt().evaluate((el) => [...el.shadowRoot.querySelectorAll('bx-chart')].every((c) => c.hasAttribute('data-cursor')) || null), 'the cursor on every chart', 5000);
    const cur = await rt().evaluate((el) => {
      const a = el.testApi().answers.hist;
      return { a, got: [...el.shadowRoot.querySelectorAll('bx-chart')].map((c) => [c.dataset.chart, c.cursor, [...c.shadowRoot.querySelectorAll('.head .v')].map((v) => v.textContent)]) };
    });
    const i = Math.round((cur.got[0][1] - cur.a.t0) / cur.a.step);
    const wantCur = M.chartsOf(cur.a, unit).map((c) => [c.id, cur.a.t0 + i * cur.a.step, c.series.map((s) => formatValue(s.unit, s.values[i]))]);
    check(JSON.stringify(cur.got) === JSON.stringify(wantCur) && cur.a.series.req[i] > 0, `one cursor on a bucket with ${cur.a.series.req[i]} calls: every heading says that bucket (${JSON.stringify(cur.got)})`);
    await shotEl(page, `${sel} .pop`, `tile-runtime-cursor-${THEME}`);
    await page.mouse.move(5, 5);
    await fr(page, T, (f, t, b) => f.setPop(b), BOX);

    // ---- a terminal of the tile with a sleep in it (for End, and for dev1 to see counted) ----
    // (not awaited: where the person's home is asked about first — isolated, D255 — the start waits for the answer: a fresh home)
    await fr(page, T, (f) => { f.startKind('shell'); });
    await until(async () => { await fr(page, T, (f) => { if (f.homeChoice) f.answerHomeChoice('fresh'); }); return fr(page, T, (f) => !!f.tabs[0]?.id) || null; }, 'a shell', 60000);
    const sid = await fr(page, T, (f) => f.tabs[0].id);
    const term = page.locator(`${sel} bx-terminal[session="${sid}"]`);
    const text = () => term.evaluate((el) => el.testApi().text()).catch(() => '');
    const said = await until(async () => { const o = await term.evaluate((el) => el.testApi().open).catch(() => false); const t = await text(); return o && t.trim() ? t : null; }, 'the shell connected and saying something', 30000);
    check(!!said, `a shell of the tile (${JSON.stringify(said.trim().split('\n').slice(-1)[0])})`);
    await term.click();
    await page.keyboard.type('sleep 4242');
    await page.keyboard.press('Enter');
    const withSleep = await until(async () => { const p = (await procs()).body; const sb = p?.sandboxes.find((s) => s.kind === 'terminal' && s.procs.some((x) => x.name === 'sleep')); return sb ? { p, sb } : null; }, 'the sleep listed', 20000);
    const termSb = withSleep.sb, sleepP = termSb.procs.find((x) => x.name === 'sleep');
    check(termSb.mine === true && !sleepP.first && termSb.procs.some((x) => x.first), `the terminal's sandbox lists its sleep, under its first process (${JSON.stringify({ id: termSb.id, mode: termSb.mode, procs: termSb.procs.map((x) => [x.pid, x.hostPid, x.name, x.first || false]) })})`);
    await page.locator(`${sel} .ptab[data-ref="runtime"]`).click();
    await settle(page);

    // ---- dev1: terminal level, not an admin — the tab, no act, the admin's terminal counted ----
    await person(browser, check, 'dev1', 'devpass123', async (page2) => {
      await fr(page2, T, (f) => f.open('runtime'));
      await waitFor(page2, (t, s) => { const r = t.frameFor(s)?.testApi().runtime; return !!r && r.parts.procs.loaded && r.parts.hist.loaded; }, T, { timeout: 20000, label: "dev1's tab" });
      const d = await page2.locator(`${sel} bx-tile-runtime`).evaluate((el) => {
        const r = el.shadowRoot, a = el.testApi().answers.procs;
        return { canKill: a.canKill, others: a.others, kinds: a.sandboxes.map((s) => [s.kind, s.mine]), acts: r.querySelectorAll('button.act, td.acts, tr.ask').length, row: r.querySelector('tr.others')?.textContent.trim() ?? null, charts: r.querySelectorAll('bx-chart').length, denied: !!r.querySelector('.denied') };
      });
      check(!d.denied && d.charts > 0 && d.canKill === false && d.acts === 0, `dev1 sees the tab, no act in the DOM (${JSON.stringify({ canKill: d.canKill, acts: d.acts, charts: d.charts })})`);
      check(d.others.sandboxes >= 1 && !d.kinds.some(([k, mine]) => k === 'terminal' && !mine) && d.row === W.othersWords(d.others.sandboxes), `the admin's terminal is only counted (${JSON.stringify(d)})`);
      // dev1's window is a short one (about 400 px): the strip's eight tools don't fit it, and never lie over the status bar
      const strip = await page2.locator(sel).evaluate((el) => {
        const r = el.shadowRoot, nav = r.querySelector('nav.tools'), st = r.querySelector('.status');
        const box = (x) => { const b = x.getBoundingClientRect(); return { top: Math.round(b.top), bottom: Math.round(b.bottom) }; };
        const last = [...nav.querySelectorAll('.tool')].pop();
        last.scrollIntoView({ block: 'nearest' });
        return { nav: box(nav), status: st ? box(st) : null, last: box(last), tools: nav.querySelectorAll('.tool').length, scrolls: nav.scrollHeight > nav.clientHeight };
      });
      check(strip.tools >= 8 && (!strip.status || strip.nav.bottom <= strip.status.top + 1) && strip.last.bottom <= strip.nav.bottom + 1 && strip.last.top >= strip.nav.top - 1,
        `in a short window the tool strip keeps inside its box and off the status bar, its last tool reachable (${JSON.stringify(strip)})`);
      await shotEl(page2, `${sel} .pop`, `tile-runtime-person-${THEME}`);
    });
    // infra1: read level on apps/reloady — the one line
    await person(browser, check, 'infra1', 'infrapass123', async (page3) => {
      const st = (await get(page3.context(), `tiles/runtime?tile=${encodeURIComponent(R)}`)).status;
      await fr(page3, R, (f) => f.open('runtime'));
      await waitFor(page3, (t, s) => t.frameFor(s)?.testApi().runtime?.denied === true, R, { timeout: 20000, label: "infra1's line" });
      const line = await page3.locator(`bx-frame[src="${R}"] bx-tile-runtime`).evaluate((el) => ({ text: el.shadowRoot.querySelector('.root').textContent.trim(), kids: el.shadowRoot.querySelector('.root').children.length }));
      check(st === 403 && line.text === W.DENIED && line.kids === 1, `infra1 (read level) gets the route's 403 and the one line (${st}, ${JSON.stringify(line)})`);
      await shotEl(page3, `bx-frame[src="${R}"] .pop`, `tile-runtime-denied-${THEME}`);
    }, R);

    // ---- End the sleep from the tree ----
    await rt().evaluate((el) => { el.testApi().refresh('procs'); });
    const sk = `${termSb.id}:${sleepP.pid}:${sleepP.start}`;
    await until(() => rt().evaluate((el, k) => !!el.shadowRoot.querySelector(`tr.pr[data-key="${CSS.escape(k)}"] .act`) || null, sk), 'the sleep in the tree', 10000);
    await rt().evaluate((el, k) => { const b = el.shadowRoot.querySelector(`tr.pr[data-key="${CSS.escape(k)}"] .act`); b.scrollIntoView({ block: 'center' }); b.click(); }, sk);
    const askText = await until(() => rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask .askw > span')?.textContent || null), 'the question', 5000);
    check(askText === W.endAsk(sleepP), `End asks in place: "${askText}"`);
    const killed = page.waitForResponse((r) => r.url().endsWith('/api/xbin/tiles/runtime/kill'));
    await rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask button.go').click());
    const kr = await killed;
    const kb = await kr.json().catch(() => null), sent = JSON.parse(kr.request().postData() || '{}');
    check(JSON.stringify(sent) === JSON.stringify({ tile: T, sandbox: termSb.id, pid: sleepP.hostPid ?? sleepP.pid, start: sleepP.start, signal: 'TERM' }), `the End posted the host's pid and the listing's start (${JSON.stringify(sent)})`);
    if (kr.status() === 200) {
      check(kb.action === 'signal' && kb.signal === 'TERM', `xbind sent TERM (${JSON.stringify(kb)})`);
      const gone = await until(async () => { const p = (await procs()).body; const sb = p?.sandboxes.find((s) => s.id === termSb.id); return sb && !sb.procs.some((x) => x.name === 'sleep') ? sb : null; }, 'the sleep gone', 15000).catch(() => null);
      const alive = await fr(page, T, (f, t, id) => { const s = f.tabs.find((x) => x.id === id); return !!s && !s.ended; }, sid);
      check(!!gone && alive, `a real End: the sleep is gone, the terminal alive (${JSON.stringify(gone && gone.procs.map((x) => x.name))}, ${alive})`);
    } else {
      const words = await until(() => rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask [role="alert"]')?.textContent.trim() || null), 'the refusal in the row', 5000);
      check(kr.status() === 409 && words === W.actFail({ status: 409, said: kb?.error }), `refused: the server's words in the row ("${words}"; ${kr.status()} ${JSON.stringify(kb)})`);
      if (kb?.stop) {
        const offer = await rt().evaluate((el) => ({ words: [...el.shadowRoot.querySelectorAll('tr.ask .askw > span')].map((s) => s.textContent.trim()), buttons: [...el.shadowRoot.querySelectorAll('tr.ask button')].map((b) => b.textContent.trim()) }));
        check(offer.words[1] === W.stopInsteadAsk(termSb) && JSON.stringify(offer.buttons) === JSON.stringify([W.stopInsteadButton(termSb), 'Cancel']) && kb.stop.sandbox === termSb.id,
          `the stop offered in its place (${JSON.stringify(offer)}; ${JSON.stringify(kb.stop)})`);
        await shotEl(page, `${sel} .pop`, `tile-runtime-refusal-${THEME}`);
        // the stop it offers: the terminal's own end (its first process named), the session over
        const stopped0 = page.waitForResponse((r) => r.url().endsWith('/api/xbin/tiles/runtime/kill'));
        await rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask button.go.instead').click());
        const so = await stopped0;
        const sob = await so.json().catch(() => null), soSent = JSON.parse(so.request().postData() || '{}');
        check(JSON.stringify(soSent) === JSON.stringify({ tile: T, ...kb.stop, signal: 'TERM' }) && so.status() === 200 && sob.action === 'stop', `End it posts the offer, and xbind stops the sandbox (${JSON.stringify(soSent)}, ${so.status()} ${JSON.stringify(sob)})`);
        const ended = await until(async () => { const p = (await procs()).body; return p && !p.sandboxes.some((x) => x.id === termSb.id) ? p : null; }, 'the terminal gone from the listing', 20000).catch(() => null);
        const tabEnded = await until(() => fr(page, T, (f, t, id) => { const x = f.tabs.find((y) => y.id === id); return !x || x.ended || null; }, sid), 'the terminal ended', 20000).catch(() => null);
        const noAsk = await rt().evaluate((el) => !el.shadowRoot.querySelector('tr.ask'));
        check(!!ended && !!tabEnded && noAsk, `the terminal ended: gone from the listing, its tab ended, the question closed (${!!ended}, ${!!tabEnded}, ${noAsk})`);
      } else check(false, `a refusal of ${kb?.refusal} offers no stop`);
      // no harness profile gives a sandbox a cgroup leaf of its own (no delegated cgroups):
      // the real signal is limits/TestTileProcsEndAChild's (worker B's integration test)
      check(kb?.refusal === 'no-leaf', `${ISO ? 'isolated' : 'unisolated'}, the terminal has no cgroup leaf here: refused ${kb?.refusal}`);
    }
    await shotEl(page, `${sel} .pop`, `tile-runtime-tree-${THEME}`);
    await fr(page, T, (f, t, id) => { const i = f.tabs.findIndex((x) => x.id === id); if (i >= 0) f.closeTab(i); }, sid).catch(() => { });
    await page.locator(`${sel} .ptab[data-ref="runtime"]`).click().catch(() => { });

    // ---- Restart: a new generation, a start mark by `manual` ----
    const mark = (kind, cause, since, by) => until(async () => { const x = (await hist()).body; return x?.marks?.find((m) => m.kind === kind && m.cause === cause && m.t >= since && (by === undefined || m.by === by)) || null; }, `a ${kind} mark by ${cause}`, 30000);
    const before = (await procs()).body.sandboxes.find((s) => s.kind === 'backend');
    await until(() => rt().evaluate((el, id) => !!el.shadowRoot.querySelector(`tr.sb[data-sb="${CSS.escape(id)}"] .act`) || null, before.id), 'the backend in the tree', 15000);
    const restarted = page.waitForResponse((r) => r.url().endsWith('/api/xbin/tiles/runtime/backend'));
    await rt().evaluate((el, id) => { const b = el.shadowRoot.querySelector(`tr.sb[data-sb="${CSS.escape(id)}"] .act`); b.scrollIntoView({ block: 'center' }); b.click(); }, before.id);
    check(await until(() => rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask .askw > span')?.textContent || null), 'Restart asks', 5000) === W.restartAsk(before), 'Restart asks in place, saying what it does');
    const t1 = Math.floor(Date.now() / 1000) - 1;
    await rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask button.go').click());
    const rr = await restarted;
    const rb = await rr.json().catch(() => null);
    check(rr.status() === 200 && rb.action === 'restart' && typeof rb.gen === 'number' && JSON.parse(rr.request().postData()).action === 'restart', `restarted (${rr.status()} ${JSON.stringify(rb)})`);
    const m1 = await mark('start', 'manual', t1).catch(() => null);
    const after = await until(async () => (await procs()).body.sandboxes.find((s) => s.kind === 'backend' && s.id !== before.id && s.status === 'running') || null, 'the new generation listed', 30000).catch(() => null);
    check(!!m1 && !!after, `a start mark by manual (${JSON.stringify(m1)}), the generation changed (${before.id} to ${after?.id})`);
    // ---- Stop: stopped, a stop mark; the next request wakes it, by people ----
    await until(async () => { await rt().evaluate((el) => { el.testApi().refresh('procs'); }); return rt().evaluate((el, id) => [...el.shadowRoot.querySelectorAll(`tr.sb[data-sb="${CSS.escape(id)}"] .act`)].some((x) => x.textContent.trim() === 'Stop') || null, after.id); }, 'the new generation in the tree', 15000);
    const stopped = page.waitForResponse((r) => r.url().endsWith('/api/xbin/tiles/runtime/backend'));
    await rt().evaluate((el, id) => { const b = [...el.shadowRoot.querySelectorAll(`tr.sb[data-sb="${CSS.escape(id)}"] .act`)].find((x) => x.textContent.trim() === 'Stop'); b.scrollIntoView({ block: 'center' }); b.click(); }, after.id);
    check(await until(() => rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask .askw > span')?.textContent || null), 'Stop asks', 5000) === W.stopAsk(after), 'Stop asks in place, saying what it does');
    const t2 = Math.floor(Date.now() / 1000) - 1;
    await rt().evaluate((el) => el.shadowRoot.querySelector('tr.ask button.go').click());
    const sr = await stopped;
    const sbd = await sr.json().catch(() => null);
    check(sr.status() === 200 && sbd.action === 'stop' && sbd.stopped === true, `stopped (${JSON.stringify(sbd)})`);
    const m2 = await mark('stop', 'stop', t2).catch(() => null);
    const down = await until(async () => { const x = (await hist()).body; return x?.state?.running === false ? x.state : null; }, 'the state stopped', 20000).catch(() => null);
    const tabDown = await until(async () => { await rt().evaluate((el) => { el.testApi().refresh('hist'); }); return rt().evaluate((el) => el.shadowRoot.querySelector('.bar .state > span')?.textContent.trim().startsWith('Stopped') || null); }, 'the bar says stopped', 15000).catch(() => null);
    check(!!m2 && !!down && !!tabDown, `a stop mark by stop (${JSON.stringify(m2)}), the tile stopped (${JSON.stringify(down)}), the bar says so`);
    const t3 = Math.floor(Date.now() / 1000) - 1;
    await until(async () => (await call(`${T}/ping`)) === 200 || null, 'the next request answered', 120000);
    const m3 = await mark('wake', 'request', t3, 'people').catch(() => null);
    check(!!m3, `the next request woke it: a wake by people (${JSON.stringify(m3)})`);
    const onChart = await until(async () => { await rt().evaluate((el) => { el.testApi().refresh('hist'); }); return rt().evaluate((el) => el.shadowRoot.querySelector('bx-chart')?.marks?.some((m) => m.kind === 'wake' && m.label === 'woke by a request from a person') || null); }, 'the wake on the charts', 15000).catch(() => null);
    check(!!onChart, 'the charts mark it: "woke by a request from a person"');

    // ---- the whole tab: 1600 px ----
    // (a viewport wider than the window: the canvas the window sits on has its own left edge)
    await page.setViewportSize({ width: 2100, height: 2600 });
    await fr(page, T, (f, t, b) => f.setPop(b), { x: 300, y: 40, w: 1600, h: 2540 });
    await settle(page);
    await until(async () => { await rt().evaluate((el) => { el.testApi().refresh('procs'); }); return rt().evaluate((el) => el.testApi().answers.procs?.sandboxes?.some((x) => x.kind === 'backend' && x.status === 'running') && !!el.shadowRoot.querySelector('tr.sb') || null); }, 'the woken backend in the tree', 15000);
    await shotEl(page, `${sel} .pop`, `tile-runtime-1600-${THEME}`);
    await page.setViewportSize({ width: 1600, height: 1000 });
    await fr(page, T, (f, t, b) => f.setPop(b), BOX);

    // ---- a range kept in the window pref; a reload; the ✕ ----
    const saved = page.waitForResponse((r) => r.url() === prefOf(T) && r.request().method() === 'PUT' && /"runtime"/.test(r.request().postData() || ''), { timeout: 10000 }).catch(() => null);
    await rt().evaluate((el) => el.shadowRoot.querySelector('.bar .seg button[data-v="24h"]').click());
    await saved;
    const pref = (await get(A.ctx, `prefs/${encodeURIComponent(`term:${T.replaceAll('/', ':')}`)}`)).body;
    check(JSON.stringify(pref?.runtime) === '{"range":"24h"}' && !Object.values(pref?.ide?.panes || {}).some((p) => (p.tabs || []).includes('runtime')), `the pick is the pref's \`runtime\`, the tab never in its tabs (${JSON.stringify(pref && { runtime: pref.runtime, panes: pref.ide?.panes })})`);
    const h24 = await until(() => rt().evaluate((el) => { const a = el.testApi().answers.hist; return a?.range === '24h' ? { step: a.step, n: a.n, chart: el.shadowRoot.querySelector('bx-chart')?.step } : null; }), 'the 24h history drawn', 15000);
    check(h24.step === 300 && h24.n === 288 && h24.chart === 300, `24h: 288 buckets of 5 min, drawn (${JSON.stringify(h24)})`);
    await page.reload();
    await page.waitForSelector('bx-shell', { timeout: 15000 });
    await waitFor(page, (t, s) => JSON.stringify(t?.frameFor(s)?.testApi().ide.runtimePref) === '{"range":"24h"}', T, { timeout: 20000, label: 'the pick restored' });
    await fr(page, T, (f) => f.open('runtime'));
    await waitFor(page, (t, s) => t.frameFor(s)?.testApi().runtime?.range === '24h', T, { label: 'the tab on its range' });
    check(true, 'after a reload the tab opens on the range picked');
    await page.locator(`${sel} .ptab[data-ref="runtime"] .tabx`).click();
    await settle(page);
    check(!(await fr(page, T, (f) => f.ide.panes)).flatMap((p) => p.tabs).includes('runtime'), "the tab's ✕ closes it");
    await phone(browser, check);
  } finally {
    for (const t of [T, C, R]) await A.ctx.request.delete(prefOf(t)).catch(() => { });
    await closeCtx(A.ctx, A.page).catch(() => { });
  }
  done();
}

// person(browser, check, user, pass, fn, tile): signed in as someone else,
// the tile open on their screen
async function person(browser, check, user, pass, fn, tile = T) {
  const P = await login(browser, user, pass, { viewport: { width: 1600, height: 1000 } });
  try {
    await openShell(P.page);
    await usePersonalScreen(P.page);
    await openTile(P.page, tile);
    await fn(P.page);
  } catch (e) {
    check(false, `${user}: ${e.message.split('\n')[0]}`);
  } finally {
    await P.ctx.request.delete(prefOf(tile)).catch(() => { });
    await closeCtx(P.ctx, P.page).catch(() => { });
  }
}

// the phone sheet: the tab inside 390 px, a sandbox's name on a line of its own
async function phone(browser, check) {
  const M = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 2400 }, isMobile: true, hasTouch: true });
  try {
    const { page } = M;
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, T);
    await fr(page, T, (f) => f.open('runtime'));
    await waitFor(page, (t, s) => { const r = t.frameFor(s)?.testApi().runtime; return !!r && r.parts.procs.loaded && r.parts.hist.loaded; }, T, { timeout: 20000, label: 'the Runtime tab on a phone' });
    const w = await page.locator(`${sel} bx-tile-runtime`).evaluate((el) => {
      const r = el.shadowRoot, h = r.querySelector('tr.sbh');
      return { w: Math.round(el.getBoundingClientRect().width), over: el.scrollWidth - el.clientWidth, head: h ? getComputedStyle(h).display : null,
        clipped: h ? h.querySelector('.nt').scrollWidth > h.querySelector('.nt').clientWidth + 1 : null, table: Math.round(r.querySelector('table.procs')?.getBoundingClientRect().width || 0),
        past: [...r.querySelectorAll('*')].filter((e) => e.getBoundingClientRect().right > el.getBoundingClientRect().right + 1 && !e.parentElement?.closest('.wrapx')).slice(0, 6).map((e) => `${e.tagName.toLowerCase()}.${e.className}:${Math.round(e.getBoundingClientRect().width)}`) };
    });
    check(w.w > 0 && w.w <= 390 && w.over <= 0 && w.head === 'table-row' && w.clipped === false && !w.past.length, `on a phone the tab fits (a wide process table scrolls in its own box), a sandbox's name on its own line, whole (${JSON.stringify(w)})`);
    await shotEl(page, `${sel} .pop`, `tile-runtime-390-${THEME}`);
  } finally {
    await closeCtx(M.ctx, M.page).catch(() => { });
  }
}

module.exports = { tileRuntime };
