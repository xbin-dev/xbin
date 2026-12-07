// hack/ui-harness/import-fake.js — the imports API (docs/protocol/imports.md,
// D290) answered in the browser, for the passes that draw imported tiles
// before xbind serves them (importCreate, importSource, importReadonly,
// importAdmin). Every interception is here, in one route handler over
// /api/xbin/**, so moving the passes onto the real backend means deleting
// the routes it now serves — the rest of each pass is unchanged:
//
//   GET  /imports/resolve?source=&ref=  resolve(text, ref) → {status, body, delay?}
//   GET  /imports[?tile=]               {defaults, items}: the items set here
//   POST /imports                       creates the tile for real (POST /create, as
//                                       the person), answers after createDelay ms
//                                       with the spec's shape, and marks it imported
//   POST /imports/{check,update,fetch,settings,detach}   what the spec says each
//                                       answers, moving the item as xbind would
//   GET  /components, /components/<t>   the real answer, an imported tile's row
//                                       gaining `import` and the pinned summary
//   GET  /deployments?tile=, /log, /diff; POST /deployments/add   an imported
//                                       tile's: main pinned to the import, a dev
//                                       added on the add route's confirmed call
//   GET  /code/tree, /code/file, /git/diff, /git/log, /code/prs   an imported
//                                       tile whose work tree was never filled:
//                                       the version main runs, writable false,
//                                       readonly "imported"
//   GET/PUT /workspace-settings         the real answer with the `imports` key;
//                                       a PUT of it kept here
//
// Everything else goes to the harness xbind. fake.calls records every faked
// request as [method, path, body|query] for the passes' checks.
'use strict';
const path = require('path');
const { OUT, log } = require('./lib');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
// the fixtures the node tests use (hack/import-fixtures.mjs), loaded once
let F = null;
const fixtures = async () => (F ??= await import(path.join(__dirname, '..', 'import-fixtures.mjs')));

// a screenshot into IMPORT_SHOTS (the run's notes keep them) or the harness's out/
const SHOTS = process.env.IMPORT_SHOTS || OUT;
async function ishot(target, name, opts = {}) {
  require('fs').mkdirSync(SHOTS, { recursive: true });
  await target.screenshot({ path: path.join(SHOTS, `${name}.png`), ...opts });
  log('wrote', path.join(SHOTS, `${name}.png`));
}

const PATCH = `diff --git a/index.html b/index.html
--- a/index.html
+++ b/index.html
@@ -10,6 +10,9 @@
   <main id="week"></main>
+  <section id="recurring">
+    <h2>Recurring events</h2>
+  </section>
   <script type="module" src="./app.js"></script>
diff --git a/app.js b/app.js
--- a/app.js
+++ b/app.js
@@ -1,4 +1,5 @@
 import { week } from './week.js';
+import { recurring } from './recurring.js';
-week(document.getElementById('week'));
+week(document.getElementById('week'), { recurring });
`;
const FILES = {
  'index.html': '<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>Calendar</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>Calendar</h1>\n  <main id="week"></main>\n  <script type="module" src="./app.js"></script>\n</body>\n</html>\n',
  'app.js': "import { week } from './week.js';\n\nweek(document.getElementById('week'));\n",
  'week.js': "// the week view: seven columns, one a day\nexport function week(el) {\n  el.textContent = 'Mon Tue Wed Thu Fri Sat Sun';\n}\n",
  'xbin.json': '{\n  "title": "Calendar",\n  "uses": ["apps/contacts"]\n}\n',
};

class ImportFake {
  constructor(page, o = {}) {
    this.page = page;
    this.items = new Map();   // tile → GET /imports item
    this.devs = new Set();    // tiles with an editable deployment
    this.calls = [];
    this.defaults = { mode: 'auto', wait: '24h', every: '24h' };
    this.settings = o.settings !== false; // the imports key on /workspace-settings
    this.resolve = o.resolve || (async (text) => ({ status: 200, body: F.resolveFolder({ source: { ...F.resolveFolder().source, spec: text.replace(/@.*$/, '') } }) }));
    this.createDelay = o.createDelay || 0;
    this.createAnswer = o.createAnswer || null; // (body) → {status, body} | null: a refusal of POST /imports
    this.deploying = new Set();
    this.seq = 7;
  }

  async install() {
    await fixtures();
    this.defaults = { ...F.defaults };
    await this.page.route('**/api/xbin/**', (route) => this.handle(route).catch((e) => { log('import-fake:', e.message); return route.continue().catch(() => { }); }));
    return this;
  }

  // set(tile, item): the tile is imported, as the item says (from STATES, or one's own)
  set(tile, it) { this.items.set(tile, { ...it, tile }); }
  item(tile) { return this.items.get(tile) || null; }
  row(it) {
    const c = it.import.current || {};
    return { spec: it.import.spec, version: c.tag || String(c.commit || '').slice(0, 7), ...(it.next?.commit ? { update: true } : {}), ...(it.import.hold ? { held: true } : {}) };
  }

  depState(tile) {
    const it = this.items.get(tile), yes = { ok: true }, no = (why) => ({ ok: false, why, kind: 'state' });
    const at = it.import.current.at || new Date().toISOString(), cp = `c:${String(it.import.current.commit).slice(0, 7)}`;
    const refused = no(`${tile} runs ${it.import.spec}: its code changes by updating the import. To change it, get your change into the repository, or stop following it.`);
    const main = { name: 'main', primary: true, liveReload: false, checkpoint: { id: cp, hash: String(it.import.current.commit).slice(0, 8), feed: 'import', at, by: it.import.current.by || 'xbind' },
      status: { state: 'static', gen: 2, serving: cp, ...(this.deploying.has(tile) ? { deploying: { checkpoint: 'c:8c1d2aa', phase: 'building' } } : {}) }, url: `/c/${tile}/`,
      lastDeploy: { id: 2, how: 'import', at, by: it.import.current.by || 'xbind', result: 'ok' },
      can: { open: yes, deploy: refused, restart: yes, promoteTo: refused, rollback: refused, attach: refused, remove: no('main can\'t be removed') } };
    const dev = { name: 'dev', primary: false, liveReload: true, checkpoint: null, status: { state: 'static', gen: 1, serving: 'work-tree' }, url: `/c/${tile}+dev/`,
      can: { open: yes, deploy: yes, restart: yes, promoteTo: yes, rollback: yes, attach: yes, remove: yes } };
    const manager = !!(it.can?.settings === true || it.can?.settings?.ok);
    return { tile, record: true, schema: 1, seq: this.seq, features: ['live-reload/1'], owner: 'user:admin', view: 'full', primary: 'main',
      liveReload: this.devs.has(tile) ? 'dev' : '', lastLiveReload: this.devs.has(tile) ? 'dev' : 'main', protectedPrimary: false,
      allowed: { pause: yes, deployments: yes }, deployments: this.devs.has(tile) ? [main, dev] : [main], edges: [],
      caller: { level: manager ? 'admin' : 'terminal', manager, humanSession: true, readOnly: false,
        can: { pause: yes, resume: yes, reloadNow: yes, add: yes, edges: manager ? yes : no('tile managers only'), protect: manager ? yes : no('tile managers only') } } };
  }

  log(tile) {
    const it = this.items.get(tile), t = (min) => new Date(Date.now() - min * 60000).toISOString();
    return [
      { id: 3, deployment: 'main', how: 'import', result: 'ok', checkpoint: `c:${String(it.import.current.commit).slice(0, 7)}`, feed: 'import', by: 'xbind', requestedAt: t(2 * 1440), finishedAt: t(2 * 1440), import: { commit: it.import.current.commit, tag: it.import.current.tag || '' } },
      { id: 2, deployment: 'main', how: 'import', result: 'failed', error: 'the backend didn\'t build', checkpoint: 'c:9d2e3bb', feed: 'import', by: 'xbind', requestedAt: t(3 * 1440), finishedAt: t(3 * 1440), import: { commit: F.C.newer } },
      { id: 1, deployment: 'main', how: 'import', result: 'ok', checkpoint: 'c:1e9d0aa', feed: 'import', by: 'user:admin', requestedAt: t(9 * 1440), finishedAt: t(9 * 1440), import: { commit: F.C.prev } },
    ];
  }

  // an imported tile whose work tree was never filled reads the version main runs
  readonly(tile) { const it = this.items.get(tile); return !!it && !it.import.seeded; }

  async handle(route) {
    const req = route.request(), u = new URL(req.url()), p = u.pathname.replace(/^\/api\/xbin/, ''), m = req.method();
    const q = (k) => u.searchParams.get(k) || '';
    const body = () => { try { return JSON.parse(req.postData() || '{}'); } catch { return {}; } };
    const json = (status, b, headers) => route.fulfill({ status, contentType: 'application/json', headers, body: JSON.stringify(b) });
    const rec = (b) => this.calls.push([m, p, b ?? Object.fromEntries(u.searchParams)]);

    if (p === '/imports/resolve' && m === 'GET') {
      rec();
      if (!q('source')) return json(400, { error: 'Enter a repository address: github.com/owner/repo, or github.com/owner/repo/folder.' });
      const r = await this.resolve(q('source'), q('ref'));
      if (r.delay) await sleep(r.delay);
      return json(r.status ?? 200, r.body);
    }
    if (p === '/imports' && m === 'GET') {
      rec();
      const t = q('tile');
      return json(200, { defaults: this.defaults, items: [...this.items.values()].filter((it) => !t || it.tile === t) });
    }
    if (p === '/imports' && m === 'POST') return this.create(route, body(), json, rec);
    if (p.startsWith('/imports/') && m === 'POST') { const b = body(); rec(b); return this.op(p.slice(9), b, json); }

    if ((p === '/components' || p.startsWith('/components/')) && m === 'GET') {
      const r = await route.fetch();
      let d = await r.json().catch(() => null);
      const mark = (c) => { const it = c && this.items.get(c.path); if (it) { c.import = this.row(it); c.deployments = c.deployments || { primary: 'main', pinned: true, protected: false }; } };
      if (Array.isArray(d)) d.forEach(mark); else if (d?.component) mark(d.component);
      return route.fulfill({ response: r, json: d });
    }
    const tile = q('tile') || q('component') || q('target');
    if (p === '/deployments' && m === 'GET' && this.items.has(tile)) return json(200, this.depState(tile));
    if (p === '/deployments/log' && m === 'GET' && this.items.has(tile)) return json(200, { entries: q('deployment') === 'main' ? this.log(tile) : [] });
    if (p === '/deployments/diff' && m === 'GET' && this.items.has(tile)) {
      rec();
      return route.fulfill({ status: 200, contentType: 'text/plain', headers: { 'X-XBin-Checkpoint-From': `c:${String(this.items.get(tile).import.current.commit).slice(0, 7)}`, 'X-XBin-Checkpoint-To': q('to') }, body: PATCH });
    }
    if (p === '/deployments/add' && m === 'POST') {
      const b = body();
      if (!this.items.has(b.tile)) return route.continue();
      rec(b);
      if (b.dryRun) return json(200, { state: this.depState(b.tile), impact: { code: { deployment: b.deployment, to: 'c:3f2a1c9' } } });
      this.devs.add(b.tile);
      this.seq++;
      const it = this.items.get(b.tile);
      it.import = { ...it.import, seeded: { commit: it.import.current.commit, at: new Date().toISOString(), by: 'user:admin' } };
      return json(200, { state: this.depState(b.tile) });
    }
    if (this.readonly(tile)) {
      const it = this.items.get(tile);
      if (p === '/code/tree') return json(200, { component: tile, files: Object.entries(FILES).map(([f, c]) => ({ path: f, size: c.length })), writable: false, readonly: 'imported' });
      if (p === '/code/file' && m === 'GET') {
        const f = q('file'), c = FILES[f];
        if (c == null) return json(404, { error: `no ${f}` });
        return json(200, { path: f, content: c, rev: `${String(it.import.current.commit).slice(0, 12)}:${f}`, writable: false, readonly: 'imported' });
      }
      if (p === '/code/file' && m === 'PUT') return json(409, { error: `${tile} runs ${it.import.spec}: its code changes by updating the import.`, refusal: 'imported' });
      if (p === '/git/diff') return json(200, { repo: false, diff: '' });
      if (p === '/git/log') return json(200, { commits: [] });
      if (p === '/code/prs') return json(200, { prs: [] });
    }
    if (p === '/workspace-settings' && this.settings) {
      if (m === 'GET') {
        const r = await route.fetch();
        const d = await r.json().catch(() => ({}));
        return route.fulfill({ response: r, json: { ...d, imports: { ...this.defaults } } });
      }
      if (m === 'PUT') {
        const b = body();
        if (b.imports) { rec(b); this.defaults = { ...this.defaults, ...b.imports }; return json(200, { ok: true }); }
      }
    }
    return route.continue();
  }

  async create(route, b, json, rec) {
    rec(b);
    if (this.createDelay) await sleep(this.createDelay);
    const refused = this.createAnswer?.(b);
    if (refused) return json(refused.status, refused.body);
    // the tile, made for real as the person (the shell then finds it on /components)
    const name = String(b.path || '').split('/').pop();
    const made = await this.page.request.post(new URL('/api/xbin/create', this.page.url()).toString(), { data: { path: b.path, title: name, ...(b.owner ? { owner: b.owner } : {}) } });
    if (!made.ok()) { const e = await made.json().catch(() => ({})); return json(made.status(), { error: e.error || `error ${made.status()}` }); }
    const it = F.item({ import: { spec: b.source, follow: b.follow || { kind: 'branch', name: 'main' }, current: { ...F.record().current, at: new Date().toISOString(), by: 'user:admin' } } });
    it.state.check = { last: new Date().toISOString(), next: new Date(Date.now() + 20 * 3600000).toISOString(), error: '', failures: 0 };
    this.set(b.path, it);
    return json(200, { path: b.path, import: it.import, pendingGrants: [], notes: [] });
  }

  async op(op, b, json) {
    const it = this.items.get(b.tile);
    if (!it) return json(404, { error: `${b.tile} isn't an imported tile.` });
    const now = new Date().toISOString();
    switch (op) {
      case 'check':
        it.state = { ...it.state, check: { ...it.state.check, last: now, error: '', failures: 0 } };
        return json(200, it);
      case 'update': {
        this.deploying.add(b.tile);
        const to = b.to || it.next?.commit;
        const back = to === F.C.prev;
        if (back) it.import = { ...it.import, hold: { commit: to, by: 'user:admin', at: now, why: 'rolled back' } };
        it.state = { ...it.state, failed: undefined, review: undefined };
        return json(200, { deploy: 13, item: it });
      }
      case 'fetch': return json(200, { checkpoint: `c:${String(b.commit).slice(0, 7)}` });
      case 'settings':
        if (b.hold === true) it.import = { ...it.import, hold: { commit: it.import.current.commit, by: 'user:admin', at: now, why: '' } };
        if (b.hold === false) { const { hold, ...rest } = it.import; it.import = rest; }
        if (b.policy) {
          it.import = { ...it.import, policy: b.policy };
          // as xbind reads a tile's policy: each field it leaves empty is the workspace's
          it.effective = { ...it.effective, mode: b.policy.mode || this.defaults.mode, wait: b.policy.wait || this.defaults.wait };
        }
        if (b.follow) it.import = { ...it.import, follow: b.follow };
        return json(200, it);
      case 'detach':
        this.items.delete(b.tile);
        return json(200, { tile: b.tile });
      default: return json(404, { error: `no route ${op}` });
    }
  }
}

// importFake(page, opts) → the fake, its routes installed on the page
async function importFake(page, opts) { return new ImportFake(page, opts).install(); }

module.exports = { importFake, fixtures, ishot, FILES };
