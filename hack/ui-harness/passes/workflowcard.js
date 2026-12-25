// hack/ui-harness/passes/workflowcard.js — a workflow as people see it
// (D411), and sub-agents side by side (D409, D410), on every surface that
// draws them, over the workflows of the agent template's fixtures
// (builtin-templates/agent/test/workflow-fixtures.mjs: one of six agents,
// one of sixty in four phases with failed, waiting and reused ones, one
// done, one failed, one stopped):
//   tab       the Agent tab's own element (<bx-agent>, a past session whose
//             log is routed here) at 1600, 760 and 320 px, dark and light:
//             each card's line says what the model says of its view, a cell
//             an agent in its state, nothing cut; eight sub-agents at once a
//             line each. Then the person's switch in Settings, and the two
//             figures for a workflow's tokens under it (D418).
//   template  the agent template's page (its stubbed backend, this
//             checkout's files, the real theme): the card follows the
//             stream; an agent opens by pointer and by keyboard; the arrows
//             move among the cells and the agent under the keyboard shows
//             its row; Stop calls the workflow's run's cancel once; done, it
//             is a line and what it came to; an xbind's window at 390 px.
//   dock      the workspace agent's page likewise, 400 px.
//   budget    (alone in --all) sixty agents, and two hundred: the first
//             drawing, and an update of one agent, each with its layout.
// The behaviour over the backends is agent-ui-check's (workflow-card); this
// is what it looks like. Screenshots: OUT/workflowcard/ (copied to
// $WORKFLOW_SHOTS when set): look at them.
const fs = require('fs');
const path = require('path');
const { pathToFileURL } = require('url');
const { URL: BASE, OUT, THEME, login, closeCtx, openShell, settle, sh, sleep, checker, log } = require('../lib');

const REPO = path.join(__dirname, '..', '..', '..');
const TPL = path.join(REPO, 'builtin-templates', 'agent');
const PAGE = '/xbin/devices';
const PART = process.env.HARNESS_PART || '';
const NAMES = ['small', 'big', 'done', 'failed', 'canceled'];
const mod = (...p) => import(pathToFileURL(path.join(REPO, ...p)).href);

let DIR;
async function snap(page, name, o = {}) {
  const f = path.join(DIR, `${name}.png`);
  if (o.el) await o.el.screenshot({ path: f }); else await page.screenshot({ path: f, fullPage: !!o.full });
  if (process.env.WORKFLOW_SHOTS) { fs.mkdirSync(process.env.WORKFLOW_SHOTS, { recursive: true }); fs.copyFileSync(f, path.join(process.env.WORKFLOW_SHOTS, `${name}.png`)); }
  log('wrote', `workflowcard/${name}.png`);
}
async function until(fn, label, timeout = 10000) {
  const end = Date.now() + timeout;
  let err = '';
  for (;;) {
    const v = await Promise.resolve().then(fn).catch((e) => { err = e.message; return null; });
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}${err ? ` (${err})` : ''}`);
    await sleep(40);
  }
}
const frames = (page, n = 2) => page.evaluate((n) => new Promise((r) => { let k = 0; const f = () => (++k >= n ? r() : requestAnimationFrame(f)); requestAnimationFrame(f); }), n);

// what a card draws, read off its element (run in the page): its line, its cells by state, its rows — and what is cut:
// an element past the card's edge, or words that end in "…" where the card promises them whole
function readCard(card) {
  const words = (e) => (e ? e.innerText.replace(/\s+/g, ' ').trim() : '');
  const box = card.getBoundingClientRect(), cut = [];
  for (const e of card.querySelectorAll('*')) {
    if (e.closest('.bxc-wf-vh, .bxc-wf-u, pre, bx-icon')) continue;
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > box.right + 1 || r.left < box.left - 1)) cut.push(`${e.className} is ${Math.round(Math.max(r.right - box.right, box.left - r.left))} px past the card`);
  }
  // (never cut, at any width: the figures and the state words; a name and a last step may end in "…" where the pane is wide enough for a
  // table, and are whole in a narrow one)
  const narrow = box.width <= 560;
  for (const e of card.querySelectorAll(`.bxc-wf-facts > span, .bxc-wf-cnt, .bxc-wf-n${narrow ? ', .bxc-wf-l, .bxc-title' : ''}`)) if (e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== 'none' && e.clientWidth) cut.push(`"${words(e)}" is cut (${e.clientWidth} of ${e.scrollWidth} px)`);
  const by = {};
  for (const c of card.querySelectorAll('.bxc-wf-cells > button')) by[c.dataset.s] = (by[c.dataset.s] || 0) + 1;
  return { state: card.dataset.state, open: card.open, line: words(card.querySelector('summary')), cells: by, cut,
    phases: [...card.querySelectorAll('.bxc-wf-ph')].map((p) => ({ title: words(p.querySelector('.bxc-wf-l')), count: words(p.querySelector('.bxc-wf-cnt')), state: p.dataset.state, open: p.querySelector('[aria-expanded]')?.getAttribute('aria-expanded') || '' })),
    rows: card.querySelectorAll('.bxc-wf-ag').length, live: card.classList.contains('bx-working'), log: words(card.querySelector('.bxc-wf-log')) };
}

// the expectation of a view, from the pure model (web/chat/workflow-model.js)
function expected(W, v) {
  const cells = {};
  for (const p of v.phases) for (const a of p.agents) { const s = W.agentState(a, v); cells[s] = (cells[s] || 0) + 1; }
  return { facts: W.headFacts(v).map((f) => f.text), cells, phases: W.phasesOf(v).map((p) => { const w = W.phaseWords(p, v); return { title: p.title, text: w.text, failed: w.failed }; }) };
}
const same = (a, b) => JSON.stringify(Object.entries(a).sort()) === JSON.stringify(Object.entries(b).sort());

// ---- the Agent tab ---------------------------------------------------------------------------------

async function tab(browser, c, F, W, X) {
  const now = Math.floor(Date.now() / 1000);
  // a session's log: a prompt, then each workflow as the call that started it (its view on the call, as xbin Agent sends it)
  const events = [{ type: 'status', data: { status: 'idle', agent: { name: 'xbin Agent' }, currentMode: 'auto' } }, { type: 'message.delta', data: { role: 'user', text: 'Review the change, then move every handler to the new router.' } },
    ...NAMES.map((n) => ({ type: 'tool.call', data: { id: n, kind: 'other', name: 'workflow', title: `Workflow ${F[n].view.name}`, status: 'completed', rawInput: { script: F[n].script }, workflow: F[n].view } }))]
    .map((e, i) => ({ seq: i + 1, ts: (now - 100 + i) * 1000, ...e }));
  const subs = [{ seq: 1, ts: 1, type: 'status', data: { status: 'running', agent: { name: 'xbin Agent' } } }, { seq: 2, ts: 2, type: 'message.delta', data: { role: 'user', text: 'Look at all of it.' } }, ...X.subagentEvents(8, 3)];
  // one of them asks: its card says so, folded as it is
  subs.push({ seq: 900, ts: 900, type: 'permission.request', data: { pid: 'p1', toolCall: { id: 's4-2', kind: 'read', title: 'Read internal/pool/pool_2.go' }, options: [{ optionId: 'once', name: 'Allow once', kind: 'allow_once' }, { optionId: 'no', name: 'Reject', kind: 'reject_once' }] } });
  const LOGS = { 'wf-flows': events, 'wf-subs': subs };
  for (const scheme of ['dark', 'light']) {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 }, colorScheme: scheme });
    const errs = [];
    page.on('pageerror', (e) => errs.push(e.message));
    await ctx.route('**/api/xbin/agent/history/wf-*/events?**', (r) => {
      const evs = LOGS[/history\/([^/]+)\//.exec(r.request().url())[1]] || [];
      return r.fulfill({ json: { events: evs, hasOlder: false, next: evs.length, state: {}, meta: { provider: 'xbin', title: 'workflows' } } });
    });
    await openShell(page); // (the shell's document: its import map, its theme)
    await page.evaluate(async () => { await import('/vendor/bx-agent.js'); });
    const mount = async (id, w) => {
      await page.setViewportSize({ width: w, height: 1000 });
      await page.evaluate(({ id, w }) => {
        document.body.innerHTML = `<div style="position:fixed;inset:0;background:var(--bx-panel);z-index:50"><bx-agent history="${id}" component="apps/crawler" style="display:flex;width:${w}px;height:100%"></bx-agent></div>`;
      }, { id, w });
      await until(() => page.evaluate(() => { const r = document.querySelector('bx-agent').shadowRoot; return !!r && r.querySelectorAll('.bxc-row').length > 1; }), `${id} drawn`);
      await page.evaluate(() => document.fonts.ready);
      await frames(page, 3);
    };
    for (const w of [1600, 760, 320]) {
      const tag = `the Agent tab, ${w} px, ${scheme}`;
      await mount('wf-flows', w);
      const cards = await page.evaluate((src) => { const read = new Function(`return (${src})`)(); return [...document.querySelector('bx-agent').shadowRoot.querySelectorAll('.bxc-wf')].map(read); }, readCard.toString());
      c.check(cards.length === NAMES.length, `${tag}: every workflow is its card (${cards.length})`);
      NAMES.forEach((n, i) => {
        const got = cards[i], want = expected(W, F[n].view);
        if (!got) return;
        c.check(want.facts.every((f) => got.line.includes(f)), `${tag}: ${n}: its line says ${want.facts.join(', ')} (${got.line})`);
        const shown = got.open;
        c.check(!shown || (same(got.cells, want.cells) && want.phases.every((p, k) => got.phases[k] && got.phases[k].title === p.title && got.phases[k].count.includes(p.text) && got.phases[k].count.includes(p.failed))), `${tag}: ${n}: a cell an agent, in its state; each phase's count (${JSON.stringify(got.cells)})`);
        c.check(got.cut.length === 0, `${tag}: ${n}: nothing is cut (${got.cut.slice(0, 3).join('; ') || 'nothing'})`);
        c.check(got.live === (F[n].view.state === 'running'), `${tag}: ${n}: the live line while it runs, and only then`);
      });
      c.check(cards[1].rows < 20 && cards[1].rows >= 14, `${tag}: sixty agents are rows for those at work and those that failed, not sixty (${cards[1].rows})`);
      c.check(!cards[2].open && cards[2].line.includes(W.resultOf(F.done.view).gist) && cards[3].open && !cards[4].open, `${tag}: done and stopped are folded, the failed one open; done says what it came to`);
      const wide = await page.evaluate(() => { const s = document.querySelector('bx-agent').shadowRoot; return [...s.querySelectorAll('.bxc-row')].every((r) => r.scrollWidth <= r.clientWidth + 1); });
      c.check(wide, `${tag}: no row scrolls sideways`);
      await page.evaluate(() => { const sc = document.querySelector('bx-agent').shadowRoot.querySelector('.bxc-row').parentElement; sc.scrollTop = 0; });
      await page.setViewportSize({ width: w, height: w === 320 ? 3300 : 1700 });
      await frames(page, 3);
      await snap(page, `tab-${w}-${scheme}`);
    }
    // eight sub-agents at once
    for (const w of [1200, 320]) {
      await mount('wf-subs', w);
      const subsNow = await page.evaluate(() => [...document.querySelector('bx-agent').shadowRoot.querySelectorAll('.bxc-tool.bxc-sub')].map((e) => ({ open: e.open, h: Math.round(e.getBoundingClientRect().height), t: e.innerText.replace(/\s+/g, ' '), title: e.querySelector('.bxc-title').getBoundingClientRect().width, needs: e.classList.contains('bx-needs-you'), live: e.classList.contains('bx-working') })));
      const tall = w === 320 ? 98 : 34; // (narrow: its name, what it does now, its figures; a long name or one that waits for you a line more each)
      c.check(subsNow.length === 8 && subsNow.every((s) => !s.open && s.h <= tall), `the Agent tab, ${w} px, ${scheme}: eight sub-agents at once are folded, ${w === 320 ? 'a few short lines' : 'a line'} each (${subsNow.map((s) => s.h).join(', ')} px)`);
      c.check(subsNow.every((s) => s.title >= 120) && /fork Find who calls Settle/.test(subsNow[2].t) && /7 steps/.test(subsNow[2].t) && /24k tokens/.test(subsNow[2].t) && !/fork/.test(subsNow[1].t), `…each with its name, its last step, steps and tokens, the fork marked (${subsNow[2].t})`);
      c.check(subsNow[4].needs && /waiting for you/.test(subsNow[4].t) && subsNow.filter((s) => s.needs).length === 1 && subsNow.filter((s) => s.live).length === 7, `…the one whose call waits on its person says so, with the one needs-you mark (${subsNow[4].t})`);
      await page.setViewportSize({ width: w, height: w === 320 ? 760 : 560 });
      await frames(page, 2);
      await snap(page, `subagents-${w}-${scheme}`);
      await page.setViewportSize({ width: w, height: 1000 });
      if (w === 1200) {
        await page.locator('bx-agent .bxc-tool.bxc-sub > summary').nth(1).click();
        c.check(await until(() => page.evaluate(() => document.querySelector('bx-agent').shadowRoot.querySelectorAll('.bxc-tool.bxc-sub')[1].querySelectorAll('.bxc-children .bxc-tool').length >= 3), 'its steps'), `…${scheme}: pressed, one opens to what it did`);
      }
    }
    c.check(errs.length === 0, `the Agent tab, ${scheme}: no page errors (${errs.join(' | ')})`);
    await closeCtx(ctx, page);
  }

  // the person's switch: Settings, You, Coding agents
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
  const PREFS = `${BASE}/api/xbin/agent/prefs`;
  let prefs = async () => (await ctx.request.get(PREFS)).json();
  if ((await (await ctx.request.put(PREFS, { data: { workflows: 'off' } })).json()).workflows !== 'off') {
    // an xbind that doesn't know the key yet (it refuses one it doesn't know): it is kept here, over the rest of the real answer
    log('STANDIN workflow-card: this xbind keeps no `workflows` preference: the pass keeps it');
    let held = null;
    prefs = async () => ({ workflows: held });
    await ctx.route('**/api/xbin/agent/prefs', async (r) => {
      const q = r.request();
      const mine = q.method() === 'PUT' && 'workflows' in q.postDataJSON();
      if (mine) held = q.postDataJSON().workflows;
      const real = await r.fetch(mine ? { method: 'GET', postData: undefined } : {});
      return r.fulfill({ response: real, json: { ...(await real.json()), ...(held ? { workflows: held } : {}) } });
    });
  }
  await ctx.request.put(PREFS, { data: { workflows: null } });
  await openShell(page);
  await sh(page, (t) => t.openSettings('coding-agents'));
  const box = 'bx-shell bx-settings bx-harness-prefs [data-setting="workflows"]';
  await page.locator(`${box} input[data-workflows]`).waitFor({ timeout: 15000 });
  await settle(page);
  const about = (await page.locator(`${box} [data-wf-about]`).innerText()).trim();
  c.check(await page.locator(`${box} input[data-workflows]`).isChecked() && /200 agents/.test(about) && !/tokens/.test(about), `Settings: workflows are on by default, and say how large one may be (${about})`);
  await page.locator(box).scrollIntoViewIfNeeded();
  await snap(page, `settings-${THEME}`, { el: page.locator(box) });
  await page.locator(`${box} input[data-workflows] + .bxs-track`).click();
  await until(async () => (await prefs()).workflows === 'off', 'off, kept by xbind');
  await until(() => page.locator(`${box} input[data-workflows]`).isEnabled(), 'the switch at rest');
  c.check(!(await page.locator(`${box} input[data-workflows]`).isChecked()), 'Settings: one click is off, read back from xbind');
  await page.locator(`${box} input[data-workflows] + .bxs-track`).click();
  await until(async () => !(await prefs()).workflows || (await prefs()).workflows === 'on', 'on again');
  c.check(true, 'Settings: one click is on again');
  // past how many tokens one is marked as large, and stops starting agents (D418)
  const tok = (k) => page.locator(`${box} input[data-wf-tokens="${k}"]`), kept = async () => (await prefs()).workflowTokens || null;
  await tok('warn').waitFor();
  c.check((await kept()) === null && (await tok('warn').inputValue()) === '' && (await tok('warn').getAttribute('placeholder')) === '3,000,000' && (await tok('max').getAttribute('placeholder')) === 'no limit',
    'Settings: nothing set is a warning at 3,000,000 and no limit');
  await tok('warn').fill('5M'); await tok('warn').press('Enter');
  await until(async () => (await kept())?.warn === 5e6, 'the warning kept by xbind');
  await until(async () => (await tok('warn').inputValue()) === '5,000,000' && tok('max').isEnabled(), 'drawn as it stands');
  await tok('max').fill('20,000,000'); await tok('max').blur();
  await until(async () => (await kept())?.max === 2e7, 'the limit kept by xbind');
  await until(() => tok('warn').isEnabled(), 'the fields at rest');
  await snap(page, `settings-tokens-${THEME}`, { el: page.locator(box) });
  await tok('max').fill('12'); await tok('max').press('Enter');
  const why = page.locator(`${box} .why.bad`);
  await why.waitFor();
  await sleep(900); // (longer than a tip waits: none may lie over the reason)
  await snap(page, `settings-tokens-refused-${THEME}`, { el: page.locator(box) });
  c.check(await why.evaluate((e) => { const r = e.getBoundingClientRect(), at = e.getRootNode().elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return !!at && e.contains(at); }), 'Settings: nothing lies over why it is refused');
  c.check(/Stop past: From 1,000 to 1,000,000,000 tokens/.test(await why.innerText()) && (await tok('max').inputValue()) === '12' && (await kept())?.max === 2e7, 'Settings: what is out of range is said, stays to be put right and changes nothing');
  for (const k of ['max', 'warn']) { await tok(k).fill(''); await tok(k).press('Enter'); await until(async () => !(await kept())?.[k], `${k} taken back`); await until(() => tok(k).isEnabled(), 'at rest'); }
  c.check((await kept()) === null && !(await why.count()), 'Settings: emptied, both are as never set');
  await closeCtx(ctx, page);
}

// ---- the agent template's page ------------------------------------------------------------------------

const sec = () => Math.floor(Date.now() / 1000);
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
function conversation(F, n) {
  const t = sec(), root = { id: 1, title: 'Review my change', status: 'running', parentId: 0, rootId: 1, engine: '' };
  const m = (id, role, content, more = {}) => ({ id, runId: 1, seq: id, role, content, created: t - 400 + id, ...more });
  return { root, view: { run: root, access: 'owner', linkCount: 1,
    messages: [m(1, 'user', 'Review my change, thoroughly.'), m(2, 'assistant', 'I will review each file, then try to refute what comes up.', { toolCalls: [call('w1', 'workflow', { summary: 'Review the change file by file', script: F[n].script })] }), m(3, 'tool', 'Workflow #12 started.', { toolCallId: 'w1', name: 'workflow' }),
      m(4, 'assistant', 'It is running. I will tell you what holds when it is done; you can keep writing meanwhile.')],
    links: [{ id: 1, parentId: 1, childId: 12, toolCallId: 'w1', mode: 'bg', state: 'running', label: '', result: '', created: t - 380, child: { id: 12, title: F[n].view.name, parentId: 1, rootId: 1, status: 'awaiting', engine: 'workflow' } }] } };
}

async function template(browser, c, F, W) {
  const B = await import(pathToFileURL(path.join(TPL, 'test', 'backend.mjs')).href), K = await import(pathToFileURL(path.join(TPL, 'test', 'kit.mjs')).href);
  const web = (f) => fs.readFileSync(path.join(REPO, 'web', f));
  const open = async (n, { width = 1280, height = 900, scheme = 'dark', touch = false } = {}) => {
    const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: scheme, hasTouch: touch });
    await B.serveTile(ctx, { realMarked: true });
    // (the page as an xbind serves it: its own theme and its fonts, which the stub leaves out)
    await ctx.route(`${B.ORIGIN}/`, (r) => r.fulfill({ contentType: 'text/html', body: K.tileHtml(fs.readFileSync(path.join(TPL, 'index.html'), 'utf8')) }));
    await ctx.route(`${B.ORIGIN}/vendor/theme.css`, (r) => r.fulfill({ contentType: 'text/css', body: web('theme.css') }));
    await ctx.route(/\/vendor\/fonts\/[\w.-]+\.woff2/, (r) => r.fulfill({ contentType: 'font/woff2', body: web(path.join('vendor', 'fonts', path.basename(new globalThis.URL(r.request().url()).pathname))) }));
    const { root, view } = conversation(F, n);
    await ctx.addInitScript(B.STUB, { runs: [root], views: { 1: view } });
    await ctx.addInitScript((d) => {
      window.__route('GET', /\/runs\/12\/workflow$/, () => window.__json(d));
      window.__route('POST', /\/runs\/12\/cancel$/, () => window.__json({ cancelled: [12] }));
    }, { ...F[n].detail, id: 12 });
    const page = await ctx.newPage();
    const errs = [];
    page.on('pageerror', (e) => errs.push(e.message));
    await page.goto(`${B.ORIGIN}/#c=1`);
    await page.waitForSelector('#timeline .bxc-wf');
    await page.waitForFunction(() => window.__streams() > 0);
    await page.evaluate(() => document.fonts.ready);
    await frames(page, 3);
    const read = () => page.$eval('#timeline .bxc-wf', (e, src) => new Function(`return (${src})`)()(e), readCard.toString());
    return { ctx, page, errs, read };
  };
  const CARD = '#timeline .bxc-wf';

  for (const scheme of ['dark', 'light']) {
    for (const n of NAMES) {
      const t = await open(n, { scheme });
      const got = await t.read(), want = expected(W, F[n].view);
      c.check(want.facts.every((f) => got.line.includes(f)) && got.cut.length === 0, `the template's page, ${scheme}: ${n}: its line, nothing cut (${got.cut.slice(0, 2).join('; ') || got.line})`);
      await snap(t.page, `template-${n}-${scheme}`);
      c.check(t.errs.length === 0, `the template's page, ${n}: no page errors (${t.errs.join(' | ')})`);
      await unroute(t.ctx);
    }
  }

  // the pointer, the keyboard, the stream, Stop
  const { ctx, page, errs, read } = await open('big');
  const cells = page.locator(`${CARD} .bxc-wf-ph[data-phase="1"] .bxc-wf-cells > button`);
  await cells.nth(6).click();
  c.check(await until(async () => (await page.locator(`${CARD} .bxc-wf-ap`).innerText()).includes('Moved'), 'the answer'), 'a cell pressed opens its agent: what it answered');
  await cells.nth(6).click();
  await page.locator(`${CARD} .bxc-wf-ph[data-phase="1"] button.bxc-wf-b`).focus();
  await page.keyboard.press('Tab');
  const at = () => page.evaluate(() => document.activeElement.getAttribute('data-a') || '');
  const first = await at();
  await page.keyboard.press('ArrowRight');
  const second = await at();
  await until(() => page.locator(`${CARD} .bxc-wf-ag[data-agent="${second}"]`).count(), 'its row');
  c.check(first && second && first !== second, `the arrows move among the cells (${first} → ${second})`);
  await page.keyboard.press('Home');
  const home = await at();
  c.check(home === await cells.nth(0).getAttribute('data-a') && await until(() => page.locator(`${CARD} .bxc-wf-ag[data-agent="${home}"]`).count(), 'the first one\'s row') === 1, 'Home is the first, and the agent under the keyboard shows its row');
  const said = await cells.nth(0).getAttribute('aria-label');
  c.check(/internal\/accounts\/handler\.go: reused/.test(said), `a cell says its agent to a screen reader (${said})`);
  c.check(await page.locator(`${CARD} .bxc-wf-ph[data-phase="1"] .bxc-wf-cells > button[tabindex="0"]`).count() === 1, 'one cell of a phase is in the tab order');
  await page.keyboard.press('Enter');
  await until(() => page.locator(`${CARD} .bxc-wf-ap`).count(), 'Enter opens it');
  await snap(page, 'template-big-keyboard-dark');
  await page.keyboard.press('Enter');

  // an agent ends and another starts: the others keep their rows
  const rowsAt = () => page.$$eval(`${CARD} .bxc-wf-ag[data-s="running"]`, (els) => els.map((e) => [e.dataset.agent, Math.round(e.getBoundingClientRect().top)]));
  await page.evaluate(() => document.activeElement.blur());
  await frames(page, 3);
  const before = new Map(await rowsAt());
  const next = JSON.parse(JSON.stringify({ ...F.big.view, id: 12 }));
  const move = next.phases[1].agents, gone = move.find((a) => a.state === 'running'), waits = move.find((a) => a.state === 'queued');
  Object.assign(gone, { state: 'done', ended: sec() });
  Object.assign(waits, { state: 'running', run: 990, started: sec(), last: 'read handler.go' });
  await page.evaluate((v) => window.__push({ type: 'workflow', run: 12, root: 1, data: { run: 12, view: v } }), next);
  await until(async () => (await read()).line.includes('35 of 60 agents'), 'the event drawn');
  const after = new Map(await rowsAt());
  c.check([...before].filter(([k]) => k !== 'r' + gone.run).every(([k, y]) => after.get(k) === y) && after.get('r990') === before.get('r' + gone.run), 'an agent that ends gives its row to the next; no other moves');

  await page.locator(`${CARD} .bxc-wf-stop`).click();
  await until(() => page.evaluate(() => window.__calls.some((x) => x.method === 'POST' && /\/runs\/12\/cancel$/.test(x.url))), 'Stop');
  const posts = await page.evaluate(() => window.__calls.filter((x) => x.method === 'POST' && !/\/read$/.test(x.url)).map((x) => `${x.url.replace(/^.*\/runs/, '/runs')} ${x.body}`));
  c.check(posts.length === 1 && posts[0] === '/runs/12/cancel {"scope":"subtree","reason":"stopped from the tile"}', `Stop is one call: the workflow's run, and all below it (${posts.join(' | ')})`);
  await page.evaluate((v) => window.__push({ type: 'workflow', run: 12, root: 1, data: { run: 12, view: v } }), { ...F.canceled.view, id: 12 });
  c.check(await until(async () => (await read()).state === 'canceled', 'stopped'), 'stopped, it says so');
  c.check(errs.length === 0, `the template's page: no page errors (${errs.join(' | ')})`);
  await unroute(ctx);

  // reduced motion: the live line stands still
  const still = await open('small');
  await still.page.emulateMedia({ reducedMotion: 'reduce' });
  c.check(await still.page.$eval(CARD, (e) => getComputedStyle(e, '::before').animationName) === 'none', 'reduced motion: the live line stands still');
  await unroute(still.ctx);

  // a phone's width, by touch
  const ph = await open('big', { width: 390, height: 844, touch: true });
  const small = await ph.read();
  c.check(small.cut.length === 0, `390 px by touch: nothing is cut (${small.cut.slice(0, 3).join('; ')})`);
  const hit = await ph.page.$eval(`${CARD} .bxc-wf-ph[data-phase="1"] .bxc-wf-cells > button`, (e) => { const r = getComputedStyle(e, '::after'), b = e.getBoundingClientRect(); return b.width - 2 * parseFloat(r.top); });
  c.check(hit >= 20, `390 px by touch: a cell is ${Math.round(hit)} px to a finger`);
  await snap(ph.page, 'template-big-390');
  await unroute(ph.ctx);
}

async function unroute(ctx) { await ctx.unrouteAll({ behavior: 'ignoreErrors' }); await ctx.close(); }

// ---- the workspace agent's dock ---------------------------------------------------------------------------

async function dock(browser, c, F, W) {
  const S = await import(pathToFileURL(path.join(TPL, 'test', 'ws-stub.mjs')).href);
  for (const scheme of ['dark', 'light']) for (const n of ['small', 'big', 'done']) {
    const conv = { messages: [S.msg(1, 'user', 'Which of my tiles keep customer data, and is any of it readable by everyone?'), S.msg(2, 'assistant', 'I will look at each tile, then check what I find.', { toolCalls: [S.call('w1', 'workflow', { script: F[n].script })] }), S.msg(3, 'tool', 'Workflow #12 started.', { toolCallId: 'w1', name: 'workflow' })],
      links: [{ id: 1, parentId: 1, childId: 12, toolCallId: 'w1', mode: 'bg', state: 'running', created: sec() - 300, child: { id: 12, parentId: 1, rootId: 1, status: 'awaiting', engine: 'workflow' } }], run: { status: 'running' } };
    const { ctx, page, errors } = await S.openWs(browser, { sessions: S.fresh(S.SESSIONS).slice(0, 1), full: S.FULL, empty: S.EMPTY, views: { 1: conv } }, { width: 400, height: 900, scheme, marked: true });
    await page.evaluate((v) => window.__push({ type: 'workflow', run: 12, root: 1, data: { run: 12, view: v } }), { ...F[n].view, id: 12 });
    await page.waitForSelector('.wsp-main .bxc-wf');
    await page.evaluate(() => document.fonts.ready);
    await frames(page, 3);
    const got = await page.$eval('.wsp-main .bxc-wf', (e, src) => new Function(`return (${src})`)()(e), readCard.toString()), want = expected(W, F[n].view);
    c.check(want.facts.every((f) => got.line.includes(f)) && got.cut.length === 0 && (!got.open || same(got.cells, want.cells)), `the dock, 400 px, ${scheme}: ${n}: its line, its cells, nothing cut (${got.cut.slice(0, 2).join('; ') || got.line})`);
    c.check(errors.length === 0, `the dock, ${n}: no page errors (${errors.join(' | ')})`);
    if (n === 'big') {
      // longer than the pane: its line stays in sight at the conversation's end
      const top = await page.evaluate(() => { const s = document.querySelector('.wsp-main .bxc-wf > summary').getBoundingClientRect(), m = document.querySelector('.wsp-main').getBoundingClientRect(); return { at: Math.round(s.top - m.top), h: Math.round(document.querySelector('.wsp-main .bxc-wf').getBoundingClientRect().height), m: Math.round(m.height) }; });
      c.check(top.h > top.m && top.at === 0, `the dock: a card longer than the pane keeps its line in sight (${JSON.stringify(top)})`);
    }
    await snap(page, `dock-${n}-${scheme}`);
    await unroute(ctx);
  }
}

// ---- how long it takes ---------------------------------------------------------------------------------

async function budget(browser, c, F) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1200, height: 900 } });
  await page.goto(`${BASE}${PAGE}`);
  const many = JSON.parse(JSON.stringify(F.big.view));
  const more = (p, n) => { const a = p.agents; for (let i = a.length; i < n; i++) p.agents.push({ ...a[i % a.length], run: 5000 + i, label: `${a[i % a.length].label} ${i}`, state: i % 9 ? 'done' : 'failed' }); };
  more(many.phases[1], 120); more(many.phases[2], 79);
  for (const [name, view, first, update] of [['sixty', F.big.view, 30, 8], ['two hundred', many, 40, 8]]) {
    const r = await page.evaluate(async ({ view }) => {
      const { render } = await import('/vendor/lit-all.min.js');
      const { rowsView } = await import('/vendor/chat/views.js');
      const { chatCssText } = await import('/vendor/chat/css.js');
      const st = document.createElement('style'); st.textContent = chatCssText; document.head.append(st);
      document.body.innerHTML = '<div id="wf" style="position:fixed;inset:0;overflow:auto"></div>';
      const el = document.getElementById('wf'), bags = new Map(); let rev = 0;
      const ctx = { running: true, ended: false, agentName: 'x', isOpen: (b, s, d) => !!d, setOpen() {}, rev: () => rev, state: (b) => { if (!bags.has(b.k)) bags.set(b.k, {}); return bags.get(b.k); }, repaint() {}, stopWorkflow() {} };
      const block = (v, i) => ({ k: 'w', v: i, kind: 'tool', state: 'done', children: null, workflow: v, rec: { id: 'w', kind: 'other', name: 'workflow', title: '', status: 'completed' } });
      const time = (f) => { const t = performance.now(); f(); el.getBoundingClientRect(); void el.scrollHeight; return performance.now() - t; };
      const agents = view.phases.reduce((n, p) => n + p.agents.length, 0);
      const warm = JSON.parse(JSON.stringify(view));
      render(rowsView([block(warm, -1)], ctx), el); render([], el); // the modules' first use, the styles
      const firsts = [], updates = [];
      for (let k = 0; k < 7; k++) { render([], el); firsts.push(time(() => render(rowsView([block(view, 1)], ctx), el))); }
      let v = view;
      for (let i = 2; i < 62; i++) { // one agent's step and tokens move, as they do twice a second
        v = { ...v, tokens: v.tokens + 900, phases: v.phases.map((p, k) => (k === 1 ? { ...p, agents: p.agents.map((a, j) => (j === 30 + i % 4 ? { ...a, steps: a.steps + 1, last: `step ${i}` } : a)) } : p)) };
        const b = block(v, i);
        updates.push(time(() => render(rowsView([b], ctx), el)));
        if (i % 10 === 0) await new Promise((r) => requestAnimationFrame(r));
      }
      const at = (a, q) => [...a].sort((x, y) => x - y)[Math.floor(q * (a.length - 1))];
      return { agents, first: at(firsts, 0.5), mid: at(updates, 0.5), p95: at(updates, 0.95), cells: el.querySelectorAll('.bxc-wf-cells > button').length };
    }, { view });
    c.check(r.cells === r.agents, `${name}: ${r.agents} agents, a cell each (${r.cells})`);
    c.check(r.first <= first, `${name} agents: drawn with its layout in ${r.first.toFixed(1)} ms (≤ ${first} ms)`);
    c.check(r.p95 <= update, `${name} agents: an update of one, with its layout, ${r.mid.toFixed(1)} ms, 95th ${r.p95.toFixed(1)} ms (≤ ${update} ms)`);
  }
  await closeCtx(ctx, page);
}

async function workflowCard(browser) {
  const c = checker(`workflow-card${PART ? '-' + PART : ''}`);
  DIR = path.join(OUT, 'workflowcard');
  fs.mkdirSync(DIR, { recursive: true });
  const X = await mod('builtin-templates', 'agent', 'test', 'workflow-fixtures.mjs'), W = await mod('web', 'chat', 'workflow-model.js');
  const F = X.fixtures();
  if (!PART || PART === 'tab') await tab(browser, c, F, W, X);
  if (!PART || PART === 'template') await template(browser, c, F, W);
  if (!PART || PART === 'dock') await dock(browser, c, F, W);
  if (!PART || PART === 'budget') await budget(browser, c, F);
  return c.done();
}

module.exports = { workflowCard };
