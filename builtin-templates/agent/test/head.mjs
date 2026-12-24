// head.mjs — the page's head (D413, head.js): one row whatever the
// conversation and at every width, the title the first to give way; at most
// one more for what is pinned; no control without a name, no state that is
// a button, no sentence in the open, nothing in upper case but a label;
// what the row has no room for is in the ⋯ and nowhere twice.
//
//   node test/head.mjs     (needs playwright + a chromium build)
//   SHOTS=<dir> node test/head.mjs   also screenshots each
import { ORIGIN, STUB, serveTile, launch, checker, headMenu, headClose } from './backend.mjs';
import { harnessSeed, kidsSeed } from './harness-fixtures.mjs';
import { PROJ_STUB, projSeed, task as projTask } from './projects-stub.mjs';
import { PROJ_MORE_STUB, moreSeed, coordMsgs } from './projects-more-stub.mjs';

const { ok, done } = checker();
const B = 2 ** 40; // a person's own partition numbers its conversations from here (model/homes.js)
const TEAM = 2 ** 39 + 1; // a hosted one's
const later = Date.now() + 3600e3;
const LONG = 'Plan the quarter: the open invoices, the vendors to renegotiate, hiring for the platform team and the office move, with whatever blocks each of them';
const internal = { id: 'internal', name: 'Internal', icon: '', builtin: true, description: 'Your workspace\'s systems and data, no web.', toolsets: ['internal'], lane: 'private' };
const mixed = { id: 'bridge', name: 'Bridge', icon: '', mixed: true, description: 'Both.', toolsets: ['internal', 'web'], egress: true, lane: 'private' };
const run = (id, x = {}) => ({ id, title: LONG, status: 'idle', parentId: 0, rootId: id, ...x });
const view = (r, x = {}) => ({ access: 'owner', class: internal, config: {}, memory: { goal: 'x' }, files: [{ path: 'a.md' }, { path: 'b.md' }], links: [], run: r, ...x });
const task = (count) => ({ count, first: { seq: 1, source: 'human', who: 'admin', text: 'plan it' }, ...(count > 1 ? { latest: { seq: 9, source: 'human', who: 'admin', text: 'and the hiring budget, and say what blocks each' } } : {}) });
const views = {
  1: view(run(1, { task: task(1) })),
  2: view(run(2, { status: 'running', visibility: 'team', teamRole: 'participant', task: task(4), grants: [{ cap: 'threads', expiresMs: later, chip: 'reads your threads', ask: 'read your threads', grantedBy: 'admin' }] }),
    { class: mixed, links: [{ parentId: 2, childId: 21, state: 'running', child: run(21, { status: 'running', parentId: 2, rootId: 2 }) }] }),
  3: view(run(3, { status: 'error', origin: 'schedule', originId: 7 })),
  4: view(run(4, { title: 'the coordinator of the storefront', status: 'waiting_input', pendingState: { kind: 'question' }, result: 'Which one?' }), { project: { id: 7, name: 'Storefront and its checkout service', role: 'coordinator' } }),
  5: view(run(5, { owner: 'mira', visibility: 'team' }), { access: 'viewer' }),
  6: view(run(6, { title: 'Hi' })),
};
const rows = Object.values(views).map((v) => ({ ...v.run, access: v.access, members: v.run.id === 2 ? 3 : 0, activityMs: v.run.id * 1000, mine: v.access === 'owner' }));
const seed = { runs: rows, views, me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, epochMs: 0 }, automations: [{ kind: 'schedule', id: 7, name: 'nightly', access: 'owner' }] };
// a partitioned agent's: one of her own, and a hosted one
const own = view(run(B + 1, { owner: 'admin' })), hosted = view(run(TEAM, { owner: 'admin', visibility: 'team', teamRole: 'participant', status: 'running',
  hosted: { host: 'admin', state: 'active', resources: ['sandboxes', 'vault'] } }), { acl: { owner: 'admin', visibility: 'team', members: [] } });
const partSeed = { runs: [own.run, { ...hosted.run, hosted: hosted.run.hosted }], views: { [B + 1]: own, [TEAM]: hosted }, me: seed.me };

// a project's tasks, with everything a second row can hold
const pr = { repo: 'acme/web', number: 42, state: 'open', url: 'https://github.com/acme/web/pull/42', checks: 'failure' };
const tasks = [projTask(7, 1, { title: LONG, column: 'working', state: 'working', runStatus: 'running', prs: [pr, { ...pr, number: 43 }] }),
  projTask(7, 4, { title: LONG, column: 'done', state: 'done', phase: 'done', runStatus: 'idle', settle: { state: 'done', note: 'make test passed: 412 tests in 3m10s, and the flaky one is gone', by: 'coordinator' } }),
  projTask(7, 5, { title: LONG, column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'idle', prs: [pr], settle: { state: 'you', note: 'REST or RPC? It compared both; the choice is yours', by: 'coordinator' } })];
const taskSeed = projSeed({ tasks: { 7: tasks, 8: [] } });
taskSeed.runs = tasks.map((t) => run(t.run, { status: t.runStatus, origin: 'project', originId: 7 }));
taskSeed.views = Object.fromEntries(tasks.map((t) => [t.run, view(run(t.run, { status: t.runStatus, origin: 'project', originId: 7, task: task(3) }), { project: { id: 7, name: 'Storefront and its checkout service', n: t.n, role: 'task' }, projectTask: t })]));
const pageSeed = { ...moreSeed(), coordinator: { 7: { status: 'running', messages: coordMsgs(900, [['user', 'Triage the open bugs']]), hasOlder: false } } };

const CASES = [
  ['a plain one', seed, 1], ['shared, working, mixed, a grant, four requests', seed, 2], ['an automation\'s, failed', seed, 3], ['a project\'s coordinator, waiting', seed, 4],
  ['someone else\'s, view only', seed, 5], ['a short title', seed, 6], ['her own, partitioned', partSeed, B + 1, 'user:admin'], ['a hosted one', partSeed, TEAM, 'user:admin'],
  ['a coding agent\'s', harnessSeed(), 21], ['with coding agents below', kidsSeed(), 25], ['home', kidsSeed(), 0],
  ['a project\'s task at work', taskSeed, 101, '', [PROJ_STUB]], ['…done', taskSeed, 104, '', [PROJ_STUB]], ['…handed to its person', taskSeed, 105, '', [PROJ_STUB]],
  ['a project\'s page', pageSeed, 0, '', [PROJ_STUB, PROJ_MORE_STUB], '#proj=7'],
];
const WIDTHS = [800, 360, 560];

const browser = await launch();
const errors = [];
async function open(s, id, w, part = '', stubs = [], hash = '') {
  const ctx = await browser.newContext({ viewport: { width: w, height: 760 } });
  await serveTile(ctx);
  await ctx.addInitScript(STUB, s);
  for (const x of stubs) await ctx.addInitScript(x, s);
  await ctx.addInitScript((p) => { if (p) window.xbin.partition = p; window.xbin.window = () => ({ close() {} }); }, part);
  const page = await ctx.newPage();
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/${hash || (id ? '#c=' + id : '')}`);
  await page.waitForSelector(hash ? '#pov-fold' : id ? '#head-more' : '#top .headrow .title');
  if (stubs.length && id) await page.waitForSelector('#ptchips');
  await page.waitForFunction(() => customElements.get('bx-icon'));
  if (id === TEAM) { await page.waitForSelector('#hostdlg[open] #host-anyway'); await page.click('#host-anyway'); } // its warning, read
  await page.waitForTimeout(80); // (what the modules ask for on opening: the tree, the kit's gauge)
  return { ctx, page };
}

// read(page): the head as it is drawn
const read = (page) => page.evaluate(() => {
  const top = document.getElementById('top'), row = top.querySelector('.headrow'), pins = top.querySelector('.pins');
  const seen = (e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== 'hidden'; };
  const box = (e) => { const r = e.getBoundingClientRect(); return { l: r.left, r: r.right, t: r.top, b: r.bottom, h: r.height }; };
  const name = (e) => (e.getAttribute('aria-label') || e.textContent || '').trim();
  const kids = [...row.children].filter((e) => seen(e) && !e.classList.contains('hsp'));
  const controls = [...top.querySelectorAll('button, a, [role=button], select, input')].filter(seen);
  const texts = [];
  const walk = document.createTreeWalker(top, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) { const n = walk.currentNode, t = n.textContent.trim(); if (t && seen(n.parentElement)) texts.push([t, n.parentElement.closest('[class]')?.className || '', getComputedStyle(n.parentElement).textTransform]); }
  return {
    row: box(row), pins: pins ? box(pins) : null, page: innerWidth, doc: document.documentElement.scrollWidth, fold: row.dataset.fold, over: row.scrollWidth - row.clientWidth, pinsOver: pins ? pins.scrollWidth - pins.clientWidth : 0,
    kids: kids.map((e) => ({ ...box(e), what: e.className })),
    // (cut: words past a chip's or a button's own frame; a line that ends in … is none, nor a branch's long name)
    pinKids: pins ? [...pins.children].flatMap((e) => (e.matches('.ptchips') ? [...e.children] : [e])).filter(seen).map((e) => ({ l: Math.round(box(e).l), r: Math.round(box(e).r), b: box(e).b, what: e.id || e.className,
      cut: e.matches('.taskpin, .ptline, [data-kind=branch]') ? 0 : e.scrollWidth - e.clientWidth })) : [],
    pinSaid: !!pins && [...pins.querySelectorAll('*')].some((e) => !e.closest('.tasktoggle') && !e.children.length && e.textContent.trim() && seen(e)),
    title: (() => { const e = row.querySelector('.title'); return { w: Math.round(e.getBoundingClientRect().width), cut: e.scrollWidth > e.clientWidth, tip: e.dataset.tip || '' }; })(),
    nameless: controls.filter((e) => !name(e)).map((e) => e.outerHTML.slice(0, 120)),
    keys: controls.filter((e) => row.contains(e)).map((e) => e.dataset.key || e.id).filter(Boolean),
    // a state or a mark is none of: a button, a link, something to tab to
    stateButtons: [...top.querySelectorAll('.hstate, .hmark')].filter((e) => e.matches('button, a, [role=button], [tabindex]') || e.closest('button, a, [role=button]')).map((e) => e.outerHTML.slice(0, 120)),
    // …and no button is called by a state
    stateNames: controls.map(name).filter((t) => /^(private|idle|done|running|working|failed|shared|not private|view only|team can)\b/i.test(t)),
    texts, state: row.querySelector('.hstate')?.textContent.trim() || '',
    native: [...top.querySelectorAll('[data-tip][title]')].length,
  };
});
// a sentence: five words and more, or a full stop at the end; what a person wrote is no text of ours
const THEIRS = /\b(title|prepos|taskline|ptline|cw|asktext|pt|crumb)\b/;
const ALLOWED = new Set(['can move internal data out']);
const sentence = (t) => (t.split(/\s+/).length >= 5 || /[.!]$/.test(t)) && !ALLOWED.has(t) && !/^reads your threads until/.test(t);

// each at every width, on one page that is resized: it folds and unfolds as it goes
await Promise.all(CASES.map(async ([what, s, id, part, stubs, hash]) => {
  const { ctx, page } = await open(s, id, 1400, part, stubs, hash);
  for (const w of [...WIDTHS, 1400]) {
    await page.setViewportSize({ width: w, height: 760 });
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    const h = await read(page), tag = `${what}, ${w} px`;
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/head-${what.replace(/[^a-z]+/gi, '-')}-${w}.png`, clip: { x: 0, y: 0, width: w, height: 120 } });
    ok(`${tag}: one row`, h.row.h <= 44 && h.kids.every((k) => k.t >= h.row.t - 1 && k.b <= h.row.b + 1), JSON.stringify([h.row.h, h.kids]));
    ok(`${tag}: inside the page, nothing over another`, h.over <= 0 && h.doc <= h.page && h.kids.every((k, i) => k.r <= h.page + 1 && (!i || k.l >= h.kids[i - 1].r - 1)), JSON.stringify({ over: h.over, kids: h.kids.map((k) => [k.what, Math.round(k.l), Math.round(k.r)]) }));
    ok(`${tag}: the second row is one line, nothing over another`, !h.pins || (h.pins.h <= 40 && h.pinsOver <= 0 && h.pinKids.every((k, i) => k.cut <= 1 && k.b <= h.pins.b + 1 && (!i || k.l >= h.pinKids[i - 1].r - 1))), JSON.stringify([h.pins, h.pinsOver, h.pinKids]));
    ok(`${tag}: the second row says something beside its pin`, !h.pins || h.pinSaid, 'the pin alone');
    ok(`${tag}: a title cut short says it whole in its tip`, h.title.cut === !!h.title.tip && h.title.w >= 16, JSON.stringify(h.title));
    ok(`${tag}: every control has a name`, h.nameless.length === 0, h.nameless.join(' | '));
    ok(`${tag}: no state is a button`, h.stateButtons.length === 0 && h.stateNames.length === 0, [...h.stateButtons, ...h.stateNames].join(' | '));
    const words = h.texts.filter(([t, cls]) => !THEIRS.test(cls) && sentence(t));
    ok(`${tag}: no sentence in the open`, words.length === 0, JSON.stringify(words));
    ok(`${tag}: nothing in upper case`, h.texts.every(([t, , tr]) => tr !== 'uppercase'), JSON.stringify(h.texts.filter((x) => x[2] === 'uppercase')));
    ok(`${tag}: no title beside a tip`, h.native === 0);
    ok(`${tag}: no "·"`, h.texts.every(([t]) => !t.includes('·')), JSON.stringify(h.texts));
    if (id) {
      const m = await headMenu(page), acts = m.map((x) => x.action);
      const twice = acts.filter((a) => h.keys.includes(a));
      ok(`${tag}: nothing is in the row and in the ⋯`, twice.length === 0, twice.join());
      ok(`${tag}: Files is one of them`, h.keys.includes('files') || acts.includes('files'), JSON.stringify([h.keys, acts]));
      ok(`${tag}: every item has an icon`, m.every((x) => x.icon), JSON.stringify(m));
      const groups = await page.$$eval('.rowmenu > *', (els) => els.map((e) => e.dataset.action || (e.matches('.msep') ? '|' : '-')).join(' '));
      if (acts.includes('delete')) ok(`${tag}: Delete is apart, in the danger tone`, / \| delete$/.test(' ' + groups) && !!(await page.$('.rowmenu [data-action=delete].rm')), groups);
      ok(`${tag}: the menu is inside the page`, await page.$eval('.rowmenu', (e) => { const r = e.getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth && r.bottom <= innerHeight; }));
      await headClose(page);
      if (w === 360) ok(`${tag}: a phone's row is the menu, the title, its marks and state, Share and the ⋯`, h.keys.every((k) => ['head-share', 'head-more', 'head-retry', 'projcrumb'].includes(k)), h.keys.join());
    }
  }
  await ctx.close();
}));

{ // what the states say, and the task
  const { ctx, page } = await open(seed, 1, 1400);
  const go = async (id) => {
    await page.evaluate((x) => { location.hash = '#c=' + x; }, id);
    await page.waitForFunction((x) => window.__calls.some((c) => c.url.includes(`/runs/${x}/view`)), id);
    await page.waitForTimeout(60);
    return read(page);
  };
  let h = await go(6);
  ok('at rest: no state', h.state === '');
  h = await go(1);
  ok('one request, on screen: no second row', !h.pins);
  h = await go(2);
  ok('several: the task is pinned', !!h.pins && (await page.textContent('.taskpin .taskline')).startsWith('and the hiring budget'));
  ok('working: the live mark and its word', h.state === 'working' && !!(await page.$('#top .hstate.bx-working')));
  h = await go(3);
  ok('failed: said, with Retry beside it', h.state === 'failed' && (await page.textContent('#head-retry')) === 'Retry');
  await page.click('#head-retry');
  ok('…which drives it again', await page.waitForFunction(() => window.__calls.some((c) => c.method === 'POST' && c.url.endsWith('/runs/3/resume')), null, { timeout: 5000 }).then(() => true, () => false));
  h = await go(4);
  ok('waiting: said, and for what in its tip', h.state === 'waiting' && (await page.getAttribute('#top .hstate', 'data-tip')) === 'Waiting for your answer.');
  ok('the model is not in the head', !/default model|deepseek|gpt/i.test(await page.textContent('#top')));
  // the title's right-click is the ⋯, at the pointer; keys walk it
  await page.click('#top .title', { button: 'right' });
  await page.waitForSelector('.rowmenu');
  const first = await page.evaluate(() => document.querySelector('.rowmenu [role=menuitem]').dataset.action);
  await page.keyboard.press('ArrowDown');
  ok('the title\'s right-click opens the same menu; arrows walk it', await page.evaluate((a) => document.activeElement.dataset.action === a, first), first);
  await page.keyboard.press('End');
  ok('End: the last, Delete', await page.evaluate(() => document.activeElement.dataset.action === 'delete'));
  await page.keyboard.press('Escape');
  ok('Escape closes it, the focus is back on the ⋯', !(await page.$('.rowmenu')) && await page.evaluate(() => document.activeElement.id === 'head-more'));
  await ctx.close();
}
{ // on a phone the ⋯ has what the row left out, and says the class
  const { ctx, page } = await open(seed, 2, 360);
  const m = await headMenu(page);
  ok('a phone\'s ⋯: Files, Runs, the grant\'s Revoke', ['files', 'runs', 'memory', 'compact', 'learn', 'revoke', 'delete'].every((a) => m.some((x) => x.action === a)), JSON.stringify(m.map((x) => x.action)));
  ok('…with their counts', m.find((x) => x.action === 'files').count === '2' && m.find((x) => x.action === 'runs').count === '1');
  ok('…and the class as a fact, no action', (await page.textContent('.rowmenu [data-fact]')).trim() === 'Bridge' && (await page.getAttribute('.rowmenu [data-fact]', 'role')) == null);
  await ctx.close();
}
{ // an xbind from before the kit's tips, gauges and model names (revision 14): the same words, the browser's own way
  const ctx = await browser.newContext({ viewport: { width: 1400, height: 760 } });
  await serveTile(ctx);
  await ctx.route(/\/vendor\/chat\/(tip|gauge|gauge-model|gauge-css|model-name)\.js$/, (r) => (/gauge-(model|css)/.test(r.request().url()) ? r.fallback() : r.fulfill({ status: 404, body: '' })));
  await ctx.addInitScript(STUB, { ...harnessSeed(), models: { object: 'list', data: [{ id: 'default/qwen/qwen4-coder-1214', ref: 'apps/llm|default/qwen/qwen4-coder-1214', provider: 'apps/llm' }] } });
  const page = await ctx.newPage();
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  await page.goto(`${ORIGIN}/#c=21`);
  await page.waitForSelector('#top .husage');
  ok('an older xbind: the context as a share, in figures', (await page.textContent('#top .husage')).replace(/\s+/g, ' ').trim().startsWith('ctx 26%'), await page.textContent('#top .husage'));
  await page.hover('#head-share');
  ok('…a tip is the browser\'s own', await page.waitForFunction(() => document.getElementById('head-share').title === 'Only you can see it.', null, { timeout: 5000 }).then(() => true, () => false));
  ok('…a model by the end of its path', await page.waitForFunction(() => [...document.querySelectorAll('#msel option')].some((o) => o.textContent.trim() === 'qwen4-coder-1214'), null, { timeout: 5000 }).then(() => true, () => false));
  ok('…no page errors', errs.length === 0, errs.join(' | '));
  await ctx.close();
}
ok('no page errors', errors.length === 0, errors.join(' | '));
await browser.close();
done('head');
