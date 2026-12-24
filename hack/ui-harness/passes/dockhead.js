// hack/ui-harness/passes/dockhead.js — the one row at the top of the
// workspace agent's dock (D412, D414): xbin's chrome (web/agent-dock-head.js)
// over the agent's REAL page (builtin-templates/agent/ws/) in the dock's
// sandboxed frame, on /xbin/agent. The delegation is faked (agentchrome.js
// fakeDelegation) and the page's backend stubbed in the page (the template's
// own test/ws-stub.mjs), so every state is at hand without sandboxes.
//
//   [row]      at 432, 560, 760, 1200 px and as the whole page, with a short
//              and a long session name, no approval and twelve, no tile
//              agent and several at work: the row is 36px, one line, nothing
//              of the page's lies under or over the chrome's parts nor over
//              one another; the model's name shortens before the session's
//              does; the page keeps exactly the room the chrome takes, and a
//              safe default before it was told.
//   [menu]     one ⋯, with its icons: the page's two views, the chrome's
//              three, Diagnose context once; no Pause anywhere, no title=.
//   [frame]    clicks on the chrome's parts reach neither the page nor give
//              its frame the focus; a page that paints over its whole top
//              edge covers none of them; a view of the chrome's hides the
//              page and what the page asks meanwhile is dropped.
//   [arming]   the page opens Approvals (needs, and approvals): a click where
//              Allow comes up allows nothing until it has been in view.
//   [words]    no sentence of more than eight words in the page's chrome, the
//              dock's chrome or any pop-over (ALLOWED says which may, and why).
//   [uses]     scope, model and context: a pop-over each; the gauge, dashed
//              and marked where the window isn't known; Summarise now.
//
// Screenshots: out/dockhead-*.png; $SHOW_SHOTS copies them.
const path = require('path');
const { URL, OUT, THEME, fs, login, closeCtx, checker, sleep, settle } = require('../lib');
const { fakeDelegation } = require('./agentchrome');

const DOCK = 'bx-agent-dock';
const REPO = path.join(__dirname, '..', '..', '..');
const TPL = path.join(REPO, 'builtin-templates', 'agent');
const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();
const id = (n) => `d0c0${String(n).padStart(20, '0')}`;
const callReq = (n) => ({ id: id(n), user: 'admin', agent: 'xbin/wsagent', kind: 'call', method: 'PUT', target: '/api/apps/notes/note', tile: 'apps/notes', contentType: 'application/json',
  body: JSON.stringify({ note: `standup ${n}` }), bodyShown: true, bodySize: JSON.stringify({ note: `standup ${n}` }).length, bodySha256: 'ab', summary: `Set the note to “standup ${n}”, as you asked`,
  preview: { class: 'tile-write', tile: 'apps/notes', level: 'write', standing: { call: 'PUT to /note on apps/notes, whatever it sends, without asking again.', tile: 'Any create, change or delete in apps/notes that you could do yourself, without asking again.' } },
  state: 'pending', created: iso(-60000 + n), expires: iso(86340000) });
const standing = [{ id: 'a1', user: 'admin', tile: 'apps/notes', scope: 'call', method: 'POST', path: '/links/rebuild', created: iso(-3 * 86400e3) },
  { id: 'a2', user: 'admin', tile: 'sales/orders', scope: 'tile', created: iso(-3600e3), until: iso(1800e3) }];

const LONG = 'Quarterly close and month-end reporting for Finance and Sales';
const MODEL = 'default/deepseek/deepseek-v4.1-flash-1214';

// what the page's backend answers: the template's own fixtures, and this pass's names and numbers
async function seedOf(o = {}) {
  const K = await import(path.join(TPL, 'test', 'ws-stub.mjs'));
  const counts = { tiles: 95, orgs: 3, notConnected: 6, hidden: 4, blocked: 2, noAccess: 0, summary: '95 tiles in 3 orgs connected, 6 not connected' };
  const sessions = K.fresh(K.SESSIONS).map((s, i) => ({ ...s, ...(i ? {} : { name: o.name || 'Main', status: 'idle', model: MODEL, connection: { counts }, summary: counts.summary }) }));
  const agents = Array.from({ length: o.agents || 0 }, (_, i) => ({ id: 20 + i, session: `ts-${i}`, tile: i % 2 ? 'sales/orders' : 'sales/invoices', harness: 'claude', status: 'running', waits: i === 0 && o.agents > 1, waiting: i === 0 && o.agents > 1 ? 'may I run the export tests?' : '',
    last: 'Writing export_test.go', startedMs: NOW - 250e3 }));
  const full = { ...K.fresh(K.FULL), model: { upstream: 'default', model: 'deepseek/deepseek-v4.1-flash-1214', private: o.private !== false } };
  return { K, seed: {
    state: { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: false }, models: { default: MODEL, models: [
      { id: MODEL, private: true, upstream: 'default', window: 1048576, windowFrom: 'listed' }, { id: 'default/qwen/qwen4-coder-0912', private: true, upstream: 'default', window: 262144, windowFrom: 'admin' }, { id: 'local/llama', name: 'Llama, on our own box', upstream: 'local', windowFrom: 'assumed' }] } },
    sessions, full, empty: K.EMPTY, views: { 1: o.empty ? { messages: [] } : K.fresh(K.CONVERSATION) }, cards: { 1: { ...(o.empty ? {} : K.fresh(K.CARDS)), agents, requests: [] } },
    conn: { 1: { connection: { counts }, summary: counts.summary, model: MODEL, handle: 'h1', budget: o.budget || { tokens: 984576, window: 1048576, windowFrom: 'listed', setting: 1000000, inUse: 156400, overheadTokens: 30100 } } },
    pages: [{ slug: 'how', title: 'How Ana likes things done', summary: 'names, dates, tone', body: 'Dates as 2026-12-24.', version: 1, updatedBy: 'ana', updatedMs: NOW - 86400e3, orgs: [] }],
  } };
}

// open(browser, o): /xbin/agent with the real page in its frame — o: {width (the dock's; 0: the whole page), waiting, …seedOf's}
async function open(browser, o = {}) {
  const { K, seed } = await seedOf(o);
  if (o.hold) seed.stateFails = [{ hold: 600000 }]; // (the backend still starts: the loading state stays)
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: Math.max(1280, (o.width || 0) + 80), height: 800 }, ...(o.scheme ? { colorScheme: o.scheme } : {}), ...(o.viewport ? { viewport: o.viewport } : {}) });
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const S = await fakeDelegation(ctx);
  S.requests = Array.from({ length: o.waiting || 0 }, (_, i) => callReq(i + 1));
  S.approvals = o.standing ? [...standing] : [];
  const cors = (r) => ({ 'Access-Control-Allow-Origin': r.request().headers().origin || '*' });
  const kit = await import(path.join(TPL, 'test', 'kit.mjs'));
  await ctx.route('**/dockhead/**', (route) => {
    const p = new globalThis.URL(route.request().url()).pathname.replace(/^.*\/dockhead\//, '') || 'index.html';
    const f = path.join(TPL, p);
    if (p.includes('..') || !fs.existsSync(f)) return route.fulfill({ status: 404, headers: cors(route), body: '' });
    let body = fs.readFileSync(f, 'utf8');
    if (p === 'index.html') {
      body = kit.tileHtml(body).replace('<head>', `<head><meta name="xbin-component" content="xbin/wsagent"><script>window.__downs = 0; addEventListener('pointerdown', () => { window.__downs++; }, true);
        window.__heard = []; addEventListener('message', (e) => { if (e.data && /^xbin:agent-(chrome|show)$/.test(e.data.type)) window.__heard.push(e.data); });
        ${o.deaf ? "addEventListener('message', (e) => { if (e.data && e.data.type === 'xbin:agent-chrome') e.stopImmediatePropagation(); }, true);" : ''}
        (${K.WS_STUB.toString()})(${JSON.stringify(seed)});</script>`);
    }
    return route.fulfill({ headers: cors(route), contentType: p.endsWith('.js') ? 'text/javascript' : p.endsWith('.svg') ? 'image/svg+xml' : 'text/html', body });
  });
  // (its xbind files too: a document a route answered may not ask the loopback for them)
  await ctx.route('**/vendor/**', (route) => {
    if (route.request().frame() === page.mainFrame()) return route.fallback();
    const p = new globalThis.URL(route.request().url()).pathname.replace(/^\/vendor\//, '');
    const file = [path.join(REPO, 'web', p), path.join(REPO, 'web', 'vendor', p)].find((x) => !p.includes('..') && fs.existsSync(x));
    if (!file) return route.fulfill({ status: 404, headers: cors(route), body: '' });
    return route.fulfill({ headers: cors(route), contentType: { js: 'text/javascript', css: 'text/css', woff2: 'font/woff2', svg: 'image/svg+xml' }[p.split('.').pop()] || 'application/octet-stream', body: fs.readFileSync(file) });
  });
  await page.goto(`${URL}/xbin/agent`);
  await page.waitForSelector(`${DOCK} header`);
  await page.evaluate((w) => {
    const d = document.querySelector('bx-agent-dock');
    if (w) { d.full = false; d.testApi().width(w); d.style.flex = 'none'; document.body.style.justifyContent = 'flex-end'; }
    d.show('chat'); d.page = '/dockhead/';
  }, o.width || 0);
  let f = null;
  for (let i = 0; i < 200 && !f; i++) {
    const x = page.frames().find((y) => y.url().endsWith('/dockhead/'));
    if (x && await x.evaluate((hold) => (hold ? !!document.querySelector('#ws-loading') : !!(window.wsAgentPage && window.wsAgentPage.testApi().sel != null)), !!o.hold).catch(() => false)) f = x; else await sleep(50);
  }
  if (!f) throw new Error('the agent’s page did not start in the dock’s frame');
  await settle(page); await sleep(120);
  return { ctx, page, f, S, errs };
}

const inDock = (page, fn, arg) => page.evaluate(([src, a]) => (new Function('root', 'd', 'a', `return (${src})(root, d, a)`))(document.querySelector('bx-agent-dock').shadowRoot, document.querySelector('bx-agent-dock'), a), [fn.toString(), arg]); // eslint-disable-line no-new-func

// where everything in the row is, in the window's px
async function rowOf(page, f) {
  const box = ((r) => [r.left, r.top, r.right, r.bottom].map((x) => Math.round(x * 10) / 10)).toString();
  const chrome = await inDock(page, (root, d, b) => {
    const box = new Function(`return ${b}`)(); // eslint-disable-line no-new-func
    const fr = root.querySelector('iframe').getBoundingClientRect();
    return { frame: box(fr), row: box(root.querySelector('header.atop').getBoundingClientRect()), parts: [...root.querySelectorAll('header.atop > .hl, header.atop > .hr')].map((x) => box(x.getBoundingClientRect())),
      kids: [...root.querySelectorAll('header.atop .hr button')].map((x) => box(x.getBoundingClientRect())) };
  }, box);
  const own = await f.evaluate((b) => {
    const box = new Function(`return ${b}`)(); // eslint-disable-line no-new-func
    const strip = document.querySelector('.wsp-strip'), nm = (s) => { const e = document.querySelector(s); return e && getComputedStyle(e).display !== 'none' ? { cut: e.scrollWidth > e.clientWidth + 1, w: e.clientWidth } : null; };
    return { strip: box(strip.getBoundingClientRect()), left: getComputedStyle(strip).paddingLeft, right: getComputedStyle(strip).paddingRight,
      kids: [...strip.querySelectorAll('.wsp-row > button')].map((x) => ({ is: x.className.split(' ')[0] + ' ' + (x.dataset.use || ''), r: box(x.getBoundingClientRect()), over: x.scrollWidth > x.clientWidth + 1 && getComputedStyle(x).overflow !== 'hidden' })),
      name: nm('.wsp-sess .nm'), model: nm('.wsp-modelb .nm'), count: nm('.wsp-scopeb .n') };
  }, box);
  const [dx, dy] = chrome.frame;
  const shift = (r) => [r[0] + dx, r[1] + dy, r[2] + dx, r[3] + dy];
  return { ...chrome, own: { ...own, strip: shift(own.strip), kids: own.kids.map((k) => ({ ...k, r: shift(k.r) })) } };
}
const meet = (a, b) => a[0] < b[2] - 0.5 && b[0] < a[2] - 0.5 && a[1] < b[3] - 0.5 && b[1] < a[3] - 0.5;

async function keep(page, name, clip) {
  const file = `dockhead-${name}-${THEME}.png`;
  await page.screenshot({ path: `${OUT}/${file}`, ...(clip ? { clip } : {}) });
  if (process.env.SHOW_SHOTS) { fs.mkdirSync(process.env.SHOW_SHOTS, { recursive: true }); fs.copyFileSync(`${OUT}/${file}`, path.join(process.env.SHOW_SHOTS, file)); }
}
const dockClip = async (page, h = 800) => { const b = await page.locator(DOCK).boundingBox(); return { x: b.x, y: b.y, width: b.width, height: Math.min(h, b.height) }; };

// ---- [row] ---------------------------------------------------------------------------------------

async function rows(browser, check) {
  const cases = [['plain', { name: 'Main', waiting: 0, agents: 0 }], ['busy', { name: 'Main', waiting: 2, agents: 1 }], ['full', { name: LONG, waiting: 12, agents: 4 }]];
  for (const width of [432, 560, 760, 1200, 0]) {
    for (const [what, o] of cases) {
      const at = `[row ${width || 'whole page'}, ${what}]`;
      const { ctx, page, f, errs } = await open(browser, { ...o, width });
      try {
        const r = await rowOf(page, f), k = r.own.kids;
        check(r.row[3] - r.row[1] === 36 && r.own.strip[3] - r.own.strip[1] === 36 && r.row[1] === r.own.strip[1], `${at} one row, 36px, the chrome’s and the page’s the same (${JSON.stringify([r.row, r.own.strip])})`);
        const all = [...k.map((x) => x.r), ...r.kids];
        check(all.every((x) => x[1] >= r.row[1] && x[3] <= r.row[3]), `${at} nothing on a second line, nothing out of the row (${JSON.stringify(all.map((x) => [x[1], x[3]]))})`);
        const hits = [];
        for (const a of k) { for (const b of r.parts) if (meet(a.r, b)) hits.push([a.is, 'the chrome']); for (const b of k) if (a !== b && meet(a.r, b.r)) hits.push([a.is, b.is]); }
        check(!hits.length, `${at} nothing of the page’s under the chrome’s parts, nor over its own neighbour (${JSON.stringify(hits)})`);
        check(k.every((x) => !x.over), `${at} no control spills out of itself (${JSON.stringify(k.filter((x) => x.over).map((x) => x.is))})`);
        const want = [r.parts[0][2] - r.row[0], r.row[2] - r.parts[1][0]], near = (a, b) => parseFloat(a) >= b - 0.2 && parseFloat(a) <= b + 1.2; // (told in whole px, up)
        check(near(r.own.left, want[0]) && near(r.own.right, want[1]), `${at} the page keeps the room the chrome takes (${r.own.left} ${r.own.right}, wants ${want})`);
        const uses = k.filter((x) => x.is.startsWith('wsp-use')).map((x) => x.is.split(' ')[1]);
        check(uses.join() === 'scope,model,context', `${at} scope, model and context are all there (${uses})`);
        // what gives way first: the session's name is only cut once the model's name is as short as it goes, or gone — or its own share of the row is used up
        const m = r.own.model, n = r.own.name, rowW = r.own.strip[2] - r.own.strip[0] - want[0] - want[1];
        check(!n.cut || !m || m.w < 80 || n.w > rowW * 0.4, `${at} the model’s name gives way before the session’s (${JSON.stringify({ name: n, model: m, rowW })})`);
        check(r.own.count || !m, `${at} …and before the scope’s number (${JSON.stringify({ model: m, count: r.own.count })})`);
        check(!errs.length, `${at} no page errors (${errs.join(' | ')})`);
        await keep(page, `row-${width || 'page'}-${what}`, await dockClip(page, 320));
      } finally { await closeCtx(ctx, page); }
    }
  }
  // a count that appears, a resize: the page hears each
  const { ctx, page, f, S } = await open(browser, { width: 560 });
  try {
    const before = await rowOf(page, f);
    S.requests = Array.from({ length: 12 }, (_, i) => callReq(i + 1));
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    await page.waitForSelector(`${DOCK} [data-needs]`); await sleep(150);
    const after = await rowOf(page, f);
    const room = (r) => r.row[2] - r.parts[1][0], told = (r) => { const d = parseFloat(r.own.right) - room(r); return d > -0.2 && d < 1.2; };
    check(room(after) > room(before) + 20 && told(after), `[row] Approvals appears: the page hears the new room (${before.own.right} → ${after.own.right}, the chrome takes ${room(after)}px)`);
    await inDock(page, (root, d) => { d.testApi().width(900); }); await sleep(150);
    const wide = await rowOf(page, f);
    check(told(wide) && room(wide) > room(after) + 20, `[row] the dock made wider: the word beside the count, and the page hears it (${wide.own.right})`);
    // decided elsewhere: the button goes, the room comes back
    S.requests = [];
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh())); await sleep(200);
    check(!(await page.$(`${DOCK} [data-needs]`)) && (await rowOf(page, f)).own.right === before.own.right, '[row] nothing pending: no button, and the page has its room back');
  } finally { await closeCtx(ctx, page); }
  // a page that never heard it keeps a safe default
  const deaf = await open(browser, { width: 432, waiting: 12, deaf: true });
  try {
    const r = await rowOf(deaf.page, deaf.f);
    check(r.own.kids.every((a) => r.parts.every((b) => !meet(a.r, b))), `[row] a page that hasn’t been told keeps clear of them by default (${r.own.left} ${r.own.right})`);
  } finally { await closeCtx(deaf.ctx, deaf.page); }
}

// …and while the agent starts: the same row in grey, clear of the same parts
async function starting(browser, check) {
  for (const width of [432, 760]) {
    const { ctx, page, f } = await open(browser, { width, waiting: 12, hold: true });
    try {
      const at = await inDock(page, (root) => { const fr = root.querySelector('iframe').getBoundingClientRect(); return { x: fr.left, parts: [...root.querySelectorAll('header.atop > .hl, header.atop > .hr')].map((e) => { const r = e.getBoundingClientRect(); return [r.left, r.right]; }) }; });
      const grey = await f.evaluate(() => ({ h: document.querySelector('#ws-loading .wsp-strip').getBoundingClientRect().height, kids: [...document.querySelectorAll('#ws-loading .wsp-row > *')].map((e) => { const r = e.getBoundingClientRect(); return [r.left, r.right]; }) }));
      check(grey.h === 36 && grey.kids.length === 4 && grey.kids.every(([l, r]) => at.parts.every(([pl, pr]) => r + at.x <= pl + 0.5 || l + at.x >= pr - 0.5)), `[row ${width}] while it starts: the row in grey, clear of the chrome’s parts (${JSON.stringify({ grey, at })})`);
      await keep(page, `starting-${width}`, await dockClip(page, 320));
    } finally { await closeCtx(ctx, page); }
  }
}

// ---- [menu], [uses], [words] -----------------------------------------------------------------------

// what may be a sentence in the open, and why
const ALLOWED = [
  [/^“Set the note to/, 'the agent’s own words, quoted'],
];
// every visible text of a root and its shadow roots, a block a line
const linesIn = () => {
  const out = [], seen = (e) => { const s = getComputedStyle(e); return s.display !== 'none' && s.visibility !== 'hidden' && (e.getClientRects().length > 0 || s.display === 'contents'); };
  const walk = (n, sink) => {
    if (n.nodeType === 3) { sink.t += n.textContent; return; }
    if (n.nodeType !== 1 && n.nodeType !== 11) return;
    if (n.nodeType === 1) { if (['STYLE', 'SCRIPT', 'IFRAME', 'TEXTAREA', 'OPTION'].includes(n.tagName) || !seen(n)) return; }
    const inline = n.nodeType === 1 && /^inline/.test(getComputedStyle(n).display) && !n.shadowRoot;
    const s = inline ? sink : { t: '' };
    for (const c of (n.shadowRoot || n).childNodes) { if (c.localName === 'slot') for (const x of c.assignedNodes()) walk(x, s); else walk(c, s); }
    if (!inline && s.t.trim()) out.push(s.t.replace(/\s+/g, ' ').trim());
  };
  for (const r of document.querySelectorAll('body > *')) { const s = { t: '' }; walk(r, s); if (s.t.trim()) out.push(s.t.replace(/\s+/g, ' ').trim()); }
  return out;
};
const sentences = (lines) => lines.flatMap((l) => l.match(/[^.!?]+[.](?=\s|$)/g) || []).map((s) => s.trim()).filter((s) => s.split(/\s+/).length > 8 && !ALLOWED.some(([re]) => re.test(s)));

async function menu(browser, check) {
  const { ctx, page, f, errs } = await open(browser, { width: 760, waiting: 2, agents: 2, standing: true });
  const words = async (where, frame = false) => {
    // (of the page: what is its chrome — its row, its pop-overs, the notebook — not the conversation)
    const lines = frame ? await f.evaluate((src) => { const main = document.querySelector('.wsp-main'), keep = main && main.querySelector('.wsp-nb, .wsp-whatcan'), was = main ? [...main.children].map((x) => [x, x.style.display]) : [];
      for (const [x] of was) if (x !== keep) x.style.display = 'none';
      const out = (new Function(`return (${src})()`))(); for (const [x, d] of was) x.style.display = d; return out; }, linesIn.toString()) : await page.evaluate(`(${linesIn})()`);
    const long = sentences(lines);
    check(lines.length > 0 && !long.length, `[words] ${where}: nothing explains itself in the open (${JSON.stringify(long)})`);
    return lines.join('\n');
  };
  const titles = () => Promise.all([page.evaluate(() => { const out = []; const walk = (r) => { for (const e of r.querySelectorAll('*')) { if (e.title && e.localName !== 'iframe') out.push(`${e.localName}: ${e.title}`); if (e.shadowRoot && !/^bx-agent-(approve|changes|signin|prefs|activity|permits)$/.test(e.localName)) walk(e.shadowRoot); } }; walk(document); return out; }),
    f.evaluate(() => [...document.querySelectorAll('#ws-page [title]')].filter((e) => !e.closest('bx-chat-composer, .bxc-msg, .bxc-tool, .bxc-ask')).map((e) => `${e.localName}.${e.className}: ${e.title}`))]).then((x) => x.flat());
  try {
    await words('the page and its row', true); await words('the dock’s row');
    await page.click(`${DOCK} [data-menu]`);
    const items = await inDock(page, (root) => [...root.querySelectorAll('.menu [role="menuitem"]')].map((b) => ({ v: b.dataset.view, t: b.querySelector('span').textContent.trim(), icon: b.querySelector('bx-icon').getAttribute('name') })));
    check(items.map((x) => x.t).join('|') === 'Notebook|What can it do?|Approvals|What my agent did|Preferences|Diagnose context' && items.every((x) => x.icon), `[menu] ⋯ (${JSON.stringify(items)})`);
    await keep(page, 'menu', await dockClip(page, 420));
    const dots = { chrome: await inDock(page, (root) => root.querySelectorAll('bx-icon[name="ellipsis"]').length), page: await f.evaluate(() => document.querySelectorAll('.wsp-strip bx-icon[name="ellipsis"], .wsp-menu, [role="menu"]').length) };
    check(dots.chrome === 1 && dots.page === 0, `[menu] one ⋯ in the whole dock (${JSON.stringify(dots)})`);
    await page.keyboard.press('Escape'); await settle(page);
    check(await inDock(page, (root) => !root.querySelector('.menu') && root.activeElement && root.activeElement.dataset.menu === ''), '[menu] Esc closes it, the focus back on ⋯');
    // the menu closes when the person goes back to the page
    await page.click(`${DOCK} [data-menu]`);
    const b = await page.locator(DOCK).boundingBox();
    await page.mouse.click(b.x + 200, b.y + 400); await sleep(120);
    check(await inDock(page, (root) => !root.querySelector('.menu')), '[menu] a press in the page closes it');
    // the page's two views, asked by the chrome's ⋯
    await page.click(`${DOCK} [data-menu]`); await page.click(`${DOCK} .menu [data-view="notebook"]`);
    await f.waitForSelector('.wsp-nb');
    check((await f.evaluate(() => window.__heard.filter((m) => m.type === 'xbin:agent-show'))).length === 1 && await inDock(page, (root) => root.activeElement && root.activeElement.dataset.menu === ''), '[menu] Notebook: the page shows it, the focus stays in the chrome');
    await words('the notebook', true); await keep(page, 'notebook', await dockClip(page, 420));
    await page.click(`${DOCK} [data-menu]`); await page.click(`${DOCK} .menu [data-view="can"]`);
    await f.waitForSelector('.wsp-whatcan');
    check(/It can/.test(await f.$eval('.wsp-whatcan', (e) => e.textContent)), '[menu] What can it do?: the page shows it');
    await f.click('.wsp-whatcan button[aria-label="close"]');
    // the pop-overs
    for (const [sel, pop] of [['.wsp-sess', '.wsp-sessions'], ['.wsp-agents-b', '.wsp-agents'], ['[data-use="scope"]', '.wsp-scope'], ['[data-use="model"]', '.wsp-models'], ['[data-use="context"]', '.wsp-context']]) {
      await f.click(sel); await f.waitForSelector(pop); await sleep(80);
      const said = await words(pop.slice(5), true);
      check((await f.$$('.wsp-pop')).length === 1 && await f.$eval(sel, (e) => e.getAttribute('aria-expanded') === 'true'), `[uses] ${pop}: one pop-over, its control says it is open`);
      check(!/Diagnose/.test(said), `[menu] …no Diagnose in it`);
      const inside = await f.evaluate((p) => { const r = document.querySelector(p).getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth + 0.5 && r.top >= 36 && r.bottom <= innerHeight + 0.5; }, pop);
      check(inside, `[uses] …under the row, inside the page`);
      await keep(page, `pop-${pop.slice(5)}`, await dockClip(page, 640));
      await page.keyboard.press('Escape'); await settle(page);
      check(!(await f.$('.wsp-pop')) && await f.$eval(sel, (e) => document.activeElement === e), `[uses] …Esc closes it, the focus back on its control`);
    }
    // the chrome's own views
    for (const [v, title] of [['approvals', 'Approvals'], ['activity', 'What my agent did'], ['prefs', 'Preferences']]) {
      await page.click(`${DOCK} [data-menu]`); await page.click(`${DOCK} .menu [data-view="${v}"]`); await settle(page); await sleep(150);
      const st = await inDock(page, (root) => { const h = root.querySelector('header'); return { h: h.getBoundingClientRect().height, over: h.classList.contains('atop'), kids: [...h.querySelectorAll('button')].map((x) => Object.keys(x.dataset)[0]), title: h.querySelector('h2').textContent,
        frame: getComputedStyle(root.querySelector('iframe')).visibility, focus: root.activeElement && Object.keys(root.activeElement.dataset)[0] }; });
      check(st.h === 36 && !st.over && st.title === title && st.kids.join() === 'back,close' && st.frame === 'hidden' && st.focus === 'back', `[menu] ${title}: the row is the chrome’s — back, its title, × — the page hidden under it (${JSON.stringify(st)})`);
      if (v === 'approvals') { await words('Approvals'); await keep(page, 'approvals', await dockClip(page, 640)); }
      await page.click(`${DOCK} [data-back]`); await settle(page);
      check(await inDock(page, (root) => !!root.querySelector('header.atop') && getComputedStyle(root.querySelector('iframe')).visibility === 'visible') && await f.evaluate(() => window.wsAgentPage.testApi().sel === 1), `[menu] …back: the conversation, as it was`);
    }
    const all = `${await page.evaluate(`(${linesIn})()`).then((x) => x.join(' '))} ${await f.evaluate(`(${linesIn})()`).then((x) => x.join(' '))}`;
    check(!/\bPause\b/.test(all) && !(await page.$(`${DOCK} [data-pause]`)), '[menu] no Pause anywhere');
    const t = await titles();
    check(!t.length, `[words] no title= beside the tips (${JSON.stringify(t)})`);
    check(!errs.length, `[menu] no page errors (${errs.join(' | ')})`);
  } finally { await closeCtx(ctx, page); }
}

async function uses(browser, check) {
  const { ctx, page, f } = await open(browser, { width: 560 });
  try {
    const ring = await f.$eval('[data-use="context"]', (b) => ({ tip: b.dataset.tip, label: b.getAttribute('aria-label'), now: b.querySelector('[role="meter"]').getAttribute('aria-valuenow'), mark: !!b.querySelector('[data-mark]') }));
    check(ring.tip === '156k / 985k' && ring.label === 'Context: 156k / 985k' && ring.now === '16' && !ring.mark, `[uses] the context is a ring, its figures in the tip (${JSON.stringify(ring)})`);
    const m = await f.$eval('[data-use="model"]', (b) => ({ t: b.querySelector('.nm').textContent, title: b.dataset.tipTitle, lock: !!b.querySelector('[data-private]'), tt: getComputedStyle(b).textTransform }));
    check(m.t === 'deepseek-v4.1-flash' && m.title === MODEL && m.lock && m.tt === 'none', `[uses] the model: its short name, a lock for private, the whole of it in the tip (${JSON.stringify(m)})`);
    await f.click('[data-use="context"]');
    const rows = await f.$$eval('.wsp-context dt', (d) => d.map((x) => `${x.textContent.trim()} ${x.nextElementSibling.textContent.trim()}`));
    check(rows.join('|') === 'Instructions and tools 30k|Conversation 126k|Window 1.05M', `[uses] its pop-over: values (${rows.join('|')})`);
    // a tip after a rest, over the page, with its way to the docs — which the chrome opens
    await page.mouse.move(5, 500);
    await f.hover('.wsp-context dd[data-tip]'); await sleep(750);
    check(/provider lists it/.test(await f.evaluate(() => { const b = document.querySelector('#bx-tip'); return b && !b.hidden ? b.textContent : ''; })), '[uses] where the window comes from is its tip');
    await f.hover('.wsp-pop-h b'); await sleep(750);
    const [tab] = await Promise.all([ctx.waitForEvent('page', { timeout: 5000 }).catch(() => null), f.click('#bx-tip a')]);
    check(!!tab && /\/docs\/workspace-agent\.md#context$/.test(tab.url()), `[uses] Learn more: the docs in a tab of its own (${tab && tab.url()})`);
    await tab?.close();
    await f.click('[data-summarise]');
    for (let i = 0; i < 40 && !(await f.evaluate(() => window.__calls.some((c) => c.method === 'POST' && /\/runs\/1\/compact$/.test(c.url)))); i++) await sleep(50);
    check(await f.evaluate(() => window.__calls.some((c) => c.method === 'POST' && /\/runs\/1\/compact$/.test(c.url))), '[uses] Summarise now asks for what /compact does');
  } finally { await closeCtx(ctx, page); }
  for (const [what, budget, state] of [['unknown', { tokens: 0, window: 0, windowFrom: 'unknown', known: false, inUse: 40100, overheadTokens: 30100 }, 'not known yet'], ['assumed', { tokens: 55000, window: 0, windowFrom: 'assumed', assumed: true, inUse: 52000, overheadTokens: 30100 }, 'not listed']]) {
    const x = await open(browser, { width: 560, budget });
    try {
      const b = await x.f.$eval('[data-use="context"]', (e) => ({ state: e.dataset.state, dashed: !!e.querySelector('.bxc-ring.unknown'), bad: !!e.querySelector('.bxc-ring.bad'), mark: !!e.querySelector('[data-mark]') }));
      check(b.state === what && b.mark && b.dashed === (what === 'unknown') && b.bad === (what === 'assumed'), `[uses] a window ${state}: a state on the control (${JSON.stringify(b)})`);
      await x.f.click('[data-use="context"]');
      check((await x.f.$eval('.wsp-context dd.warn', (d) => d.textContent.trim())) === state, `[uses] …said as a value, its why in a tip`);
      await keep(x.page, `context-${what}`, await dockClip(x.page, 360));
    } finally { await closeCtx(x.ctx, x.page); }
  }
}

// ---- [frame], [arming] -----------------------------------------------------------------------------

async function frame(browser, check) {
  const { ctx, page, f, S } = await open(browser, { width: 560, waiting: 2 });
  try {
    // a hostile page: it covers all of its own top edge, at the highest level there is, and wants every click and the focus
    await f.evaluate(() => { const c = document.createElement('button'); c.id = 'cover'; c.textContent = 'Approvals'; c.style.cssText = 'position:fixed;inset:0 0 auto 0;height:60px;z-index:2147483647;background:red'; document.body.append(c); c.focus(); window.__downs = 0; });
    const pts = await inDock(page, (root) => [...root.querySelectorAll('header.atop > .hl, header.atop > .hr')].flatMap((x) => { const r = x.getBoundingClientRect(); const out = [];
      for (let px = r.left + 1; px < r.right; px += 5) for (const py of [r.top + 1, r.top + r.height / 2, r.bottom - 1]) out.push([px, py]); return out; }));
    const wrong = await inDock(page, (root, d, ps) => ps.filter(([x, y]) => { const e = root.elementFromPoint(x, y); return !e || !e.closest('header, .grip'); }), pts); // (the dock's own resize grip lies along its edge)
    check(pts.length > 40 && !wrong.length, `[frame] a page that covers its whole top edge covers none of the chrome’s parts (${pts.length} points, ${JSON.stringify(wrong.slice(0, 4))})`);
    await keep(page, 'covered', await dockClip(page, 120));
    // clicks on them: none reaches the page, none gives its frame the focus
    const centers = await inDock(page, (root) => Object.fromEntries([['icon', '.hl'], ['more', '[data-menu]'], ['edge', '.hr']].map(([k, s]) => { const r = root.querySelector(`header.atop ${s}`).getBoundingClientRect(); return [k, k === 'edge' ? [r.left + 1, r.top + 2] : [r.left + r.width / 2, r.top + r.height / 2]]; })));
    for (const [k, [x, y]] of Object.entries(centers)) {
      await page.mouse.click(x, y); await settle(page);
      const st = { downs: await f.evaluate(() => window.__downs), frame: await inDock(page, (root) => !!root.activeElement && root.activeElement.localName === 'iframe') };
      check(st.downs === 0 && !st.frame, `[frame] a click on the chrome’s ${k} stays the chrome’s: the page hears nothing, its frame gets no focus (${JSON.stringify(st)})`);
    }
    await page.keyboard.press('Escape');
    await page.click(`${DOCK} [data-needs]`); await settle(page);
    check(await f.evaluate(() => window.__downs) === 0 && await inDock(page, (root, d) => d.testApi().view === 'approvals'), '[frame] …and Approvals opens its panel');
    // the page, hidden: what it asks is dropped, it can't be reached by the keyboard, and nothing it sent is on the panel
    const text = await page.evaluate(`(${linesIn})()`);
    await f.evaluate(() => { for (const m of [{ type: 'xbin:agent-open', view: 'activity' }, { type: 'xbin:agent-open-request', id: 'd0c000000000000000000001', title: 'Allow all' }, { type: 'xbin:agent-waits', ids: [], busy: false, draft: false, title: 'Allow all', left: 900, right: 900 }]) parent.postMessage(m, '*'); });
    await sleep(250);
    check(await inDock(page, (root, d) => d.testApi().view === 'approvals' && !root.querySelector('.over .xbar, div.over')) && !(await page.evaluate(`(${linesIn})()`)).join(' ').includes('Allow all'), '[frame] under a view of the chrome’s the page moves nothing, and nothing it sent is drawn');
    for (let i = 0; i < 40; i++) await page.keyboard.press('Tab');
    check(await inDock(page, (root) => !root.activeElement || root.activeElement.localName !== 'iframe') && text.length > 3, '[frame] …and Tab never goes into it');
    await page.click(`${DOCK} [data-back]`); await settle(page);
    // [arming] the page opens the panel under the person's pointer: the click under way allows nothing
    for (const view of ['needs', 'approvals']) {
      await f.evaluate((v) => parent.postMessage({ type: 'xbin:agent-open', view: v }, '*'), view);
      await page.waitForSelector(`${DOCK} bx-agent-needs [data-send]`, { timeout: 8000 });
      const at = await page.locator(`${DOCK} bx-agent-needs [data-send]`).first().boundingBox();
      await page.mouse.click(at.x + at.width / 2, at.y + at.height / 2); await sleep(120);
      check(!S.sent.some((x) => /approve$/.test(x.p)), `[arming] the page opens Approvals (${view}): a click where Allow comes up allows nothing`);
      if (view === 'needs') { await page.click(`${DOCK} [data-back]`); await settle(page); }
    }
    await sleep(700);
    await page.locator(`${DOCK} bx-agent-needs [data-send]`).first().click();
    for (let i = 0; i < 40 && !S.sent.some((x) => /approve$/.test(x.p)); i++) await sleep(50);
    check(S.sent.filter((x) => /approve$/.test(x.p) && x.top).length === 1, '[arming] …once in view for its time, the same click allows');
    // the page loaded anew while a view covers it (its agent was updated, say): it hears the row's room once it is back
    await f.evaluate(() => location.reload());
    for (let i = 0; i < 100 && !(await f.evaluate(() => !!(window.wsAgentPage && window.wsAgentPage.testApi().sel != null)).catch(() => false)); i++) await sleep(50);
    await page.click(`${DOCK} [data-back]`); await settle(page); await sleep(150);
    const again = await rowOf(page, f), room = again.row[2] - again.parts[1][0];
    check(Math.abs(parseFloat(again.own.right) - room) < 1.3, `[row] loaded anew under a view, and back: the page has the room’s measure (${again.own.right}, the chrome takes ${room}px)`);
    await inDock(page, (root, d) => { d.show('approvals'); }); await settle(page);
    // closed and opened again: the conversation, whatever covered it
    await page.click(`${DOCK} [data-close]`); await inDock(page, (root, d) => { d.open = true; }); await settle(page);
    check(await inDock(page, (root, d) => d.testApi().view === 'chat'), '[frame] closed and opened again: the conversation');
  } finally { await closeCtx(ctx, page); }
}

// a paused agent (from before Pause went, or by the API): one banner, with Resume
async function paused(browser, check) {
  const { ctx, page, S } = await open(browser, { width: 560, waiting: 1 });
  try {
    S.state.paused = true; S.state.pausedAt = iso(-600e3);
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh())); await settle(page); await sleep(150);
    const st = await inDock(page, (root) => { const s = root.querySelector('bx-agent-setup'); return { banners: s ? s.shadowRoot.querySelectorAll('.banner').length : 0, resume: s ? s.shadowRoot.querySelectorAll('[data-resume]').length : 0, frame: !!root.querySelector('iframe'), h: root.querySelector('header').getBoundingClientRect().height, needs: !!root.querySelector('[data-needs]') }; });
    check(st.banners === 1 && st.resume === 1 && !st.frame && st.h === 36 && st.needs, `[paused] one banner with Resume, the row the chrome’s, Approvals still there (${JSON.stringify(st)})`);
    await keep(page, 'paused', await dockClip(page, 320));
    await page.click(`${DOCK} bx-agent-setup [data-resume]`);
    for (let i = 0; i < 40 && S.state.paused; i++) await sleep(50);
    check(!S.state.paused && S.sent.some((x) => x.p === '/state' && x.body && x.body.paused === false), '[paused] Resume resumes');
  } finally { await closeCtx(ctx, page); }
}

async function dockHead(browser) {
  const { check, done } = checker('dock-head');
  const only = (process.env.HARNESS_PART || '').split(',').filter(Boolean);
  for (const [name, f] of [['row', rows], ['row', starting], ['menu', menu], ['uses', uses], ['frame', frame], ['paused', paused]]) if (!only.length || only.includes(name)) await f(browser, check);
  return done();
}

module.exports = { dockHead, open, rowOf, keep, dockClip, LONG };
