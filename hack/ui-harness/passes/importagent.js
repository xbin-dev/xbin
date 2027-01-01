// hack/ui-harness/passes/importagent.js — a person's workspace agent imports a
// tile from a git repository, end to end (D291; docs/workspace-agent.md
// §Imported tiles): the REAL sealed agent xbin/wsagent on the scripted model
// (hack/fakeopenai's "Import <source> for me" phrase), the real routes, and a
// repository this pass serves itself over git:// (git daemon on 127.0.0.1),
// which xbind fetches — as the person — only when they apply the line.
//
// What it asserts, as the admin in the shell with the dock open: one prompt
// gives ONE plan of one tile.import line, in xbind's words, with its CODE:
// note — shown on the line as a note, not a warning — and TICKED (D294: "one
// click is sacred"); nothing else waits. Apply is the one click: xbind
// imports the repository's folder as their tile (GET /imports says what it
// runs and that they installed it), the tile opens on the screen as a
// created one does, its page is the repository's, and the agent's next turn
// reads that the import was applied, with the grant its code asks for still
// waiting. Then a plan of two imports, both ticked: the person unticks the
// second and applies the first — the first is imported, the second is not
// fetched, and the agent is told it was left out (its plan card says so
// per line, from what xbind told it). Screenshots:
// out/import-agent-{review,results,tile,left-out}.png.
//
// The look first (repo_look, through the web read) is not driven here: the
// web read reaches public addresses only, and a harness has no network — so
// the web stays off and the agent proposes the source its person named, as
// it does without the web. The template's tests drive the look against a
// scripted web (ws_eval_imports_test.go); xbind's end-to-end test drives the
// update, settings, attach and detach lines (importline_e2e_test.go).
//
// It needs the real holder — HARNESS_ISOLATE=1 — and git's daemon.
'use strict';
const os = require('os');
const path = require('path');
const net = require('net');
const { spawn, execFileSync } = require('child_process');
const { fs, login, privateHosts, shot, checker, log, openShell, waitFor, tileFrame, sh } = require('../lib');
const W = require('./wsagentpage');

const DLG = 'bx-agent-changes';

/** gitExec: git's exec path when it has a daemon, '' else. */
function gitDaemon() {
  try {
    const dir = execFileSync('git', ['--exec-path'], { encoding: 'utf8' }).trim();
    return fs.existsSync(path.join(dir, 'git-daemon')) ? dir : '';
  } catch { return ''; }
}

const freePort = () => new Promise((resolve, reject) => {
  const s = net.createServer();
  s.once('error', reject);
  s.listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => resolve(port)); });
});

/** serveRepo(folder): a repository acme/tiles.git whose folder holds a tile (and <folder>-two another), served read-only by git daemon. → {url, stop}. */
async function serveRepo(folder) {
  const base = fs.mkdtempSync(path.join(process.env.TMPDIR || os.tmpdir(), 'importagent-'));
  const work = path.join(base, 'work');
  const bare = path.join(base, 'acme', 'tiles.git');
  const git = (cwd, ...args) => execFileSync('git', ['-c', 'user.name=Harness', '-c', 'user.email=harness@xbin.invalid', '-c', 'init.defaultBranch=main', ...args], { cwd, stdio: 'pipe' });
  fs.mkdirSync(path.join(work, folder), { recursive: true });
  fs.writeFileSync(path.join(work, folder, 'xbin.json'), JSON.stringify({ title: 'Agenda', uses: [{ target: 'apps/welcome', role: 'reader' }] }));
  fs.writeFileSync(path.join(work, folder, 'index.html'), '<!doctype html><title>Agenda</title><h1 id="agenda">The agenda, from its repository</h1>\n');
  fs.mkdirSync(path.join(work, `${folder}-two`), { recursive: true });
  fs.writeFileSync(path.join(work, `${folder}-two`, 'xbin.json'), JSON.stringify({ title: 'Agenda two' }));
  fs.writeFileSync(path.join(work, `${folder}-two`, 'index.html'), '<!doctype html><title>Agenda two</title><h1 id="agenda">The second agenda</h1>\n');
  fs.writeFileSync(path.join(work, 'README.md'), 'Tiles of the harness.\n');
  git(work, 'init', '-q');
  git(work, 'add', '-A');
  git(work, 'commit', '-q', '-m', 'The agenda');
  fs.mkdirSync(path.dirname(bare), { recursive: true });
  git(base, 'clone', '-q', '--bare', work, bare);
  const port = await freePort();
  const d = spawn('git', ['daemon', '--reuseaddr', '--export-all', '--listen=127.0.0.1', `--port=${port}`, `--base-path=${base}`, base], { stdio: 'ignore' });
  const url = `git://127.0.0.1:${port}/acme/tiles.git`;
  await W.until(() => { try { execFileSync('git', ['ls-remote', url], { stdio: 'pipe', timeout: 5000 }); return true; } catch { return false; } }, `git daemon answers on ${port}`, 15000, 200);
  return { url, stop: () => { d.kill(); fs.rmSync(base, { recursive: true, force: true }); } };
}

async function importAgent(browser) {
  const { check, skip, done } = checker('import-agent');
  const why = W.noHolder() || (gitDaemon() ? '' : 'git has no daemon here (git-daemon): the repository the agent imports is served by one');
  if (why) { skip(`a workspace agent's import against the real holder: ${why}`); done(); return; }
  const folder = `agenda-${Date.now().toString(36).slice(-5)}`;
  const R = await serveRepo(folder);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  await privateHosts(ctx.request); // the repository is on 127.0.0.1 (D293): an admin allows that first
  const call = W.caller(ctx);
  try {
    const ships = await W.shipped(call);
    if (ships !== W.AGENT) { skip(`a workspace agent's import: this xbind ships no ${W.AGENT} (${JSON.stringify(ships)})`); return; }
    const found = await W.snapshot(call);
    try {
      await drive({ check, page, call, folder, source: `${R.url}/${folder}`, base: R.url });
    } finally {
      await W.putBackChecked(browser, found, check);
    }
  } finally {
    await ctx.close().catch(() => {});
    R.stop();
    done();
  }
}

/** apply(page): presses Apply in the review — one click — and answers a step-up when xbind asks for a recent sign-in; → its results. */
// the plan's review: in the dock's foot, where the input is, once the agent's turn ended (D302) — or xbin's dialog
const reviewOf = (page) => page.evaluateHandle(() => { const f = document.querySelector('bx-shell')?.shadowRoot.querySelector('bx-agent-dock')?.shadowRoot.querySelector('bx-agent-foot');
  return (f && f.shadowRoot.querySelector('bx-agent-changes')) || document.querySelector('bx-agent-changes'); });

async function apply(page) {
  await page.click(`${DLG} button[data-apply][aria-disabled="false"]`, { timeout: 20000 });
  await page.waitForSelector(`${DLG} [role="dialog"]:is([data-view="results"], [data-view="stepup"])`, { timeout: 300000 });
  if ((await page.getAttribute(`${DLG} [role="dialog"]`, 'data-view')) === 'stepup') { // (a sign-in older than ten minutes)
    await page.fill(`${DLG} #pw`, 'admin');
    await page.click(`${DLG} button[data-apply][aria-disabled="false"]`);
    await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`, { timeout: 300000 });
  }
  return (await reviewOf(page)).evaluate((el) => { const r = el.shadowRoot; return { results: [...r.querySelectorAll('.item [data-result]')].map((e) => e.dataset.result).join(' '), text: r.querySelector('[role="dialog"]').innerText.replace(/\s+/g, ' ') }; });
}

async function drive({ check, page, call, folder, source, base }) {
  const tile = `apps/${folder}`;
  const spec = source.replace(/\.git\//, '.git//'); // the canonical spec of an address, the folder after //: what the record keeps
  const shown = `${spec.replace(/^git:\/\//, '')} (over git)`; // …and as the line says it: the host first, how git reaches it after
  await W.connectModel(call);
  await W.agentOn(call);
  await W.nothingWaits(call);
  const web = ((await call('GET', '/delegate/state')).data || {}).web;
  log(`importAgent: the agent's web read is ${JSON.stringify(web)} (a harness has no network: it stays off)`);

  await openShell(page);
  await page.click('bx-shell button.chip.agent');
  await page.waitForSelector('bx-shell bx-agent-dock[open] header');
  const f = await W.agentFrame(page);
  const cards = () => f.$$eval('.wsc-req[data-kind="changeset"]', (els) => els.length);
  const before = await cards();

  // ---- one prompt: one plan of one line ----
  await f.fill(W.TA, `Import ${source} for me`);
  await f.press(W.TA, 'Enter');
  await f.waitForFunction((n) => document.querySelectorAll('.wsc-req[data-kind="changeset"]').length > n, before, { timeout: 180000, polling: 250 });
  const sets = (((await call('GET', '/delegate/changesets')).data || {}).changesets || []).filter((c) => c.state === 'proposed' && c.plan);
  const cs = sets[sets.length - 1] || { items: [] };
  const it = cs.items[0] || {};
  const want = `Import the tile ${tile} from ${shown} — it follows the repository's version tags, or its default branch when it has none`;
  check(sets.length === 1 && cs.items.length === 1 && it.kind === 'tile.import' && it.line === want, `one plan of one tile.import line, in xbind's words (${it.line})`);
  check((it.notes || []).length === 1 && it.notes[0] === "CODE: it runs that repository's code, and its later versions as they are published" && !(it.warnings || []).length && !it.blocked && !it.admin,
    `…its CODE: a note, not a warning, the person's own to apply (${JSON.stringify({ notes: it.notes, warnings: it.warnings })})`);
  const pending = (((await call('GET', '/delegate/requests')).data || {}).requests || []).filter((r) => r.state === 'pending');
  check(pending.length === 0, `nothing else waits: no single request (${pending.length})`);
  check(!fs.existsSync(path.join(process.env.WS || '', tile)) && (await call('GET', `/imports?tile=${encodeURIComponent(tile)}`)).status === 404, 'nothing is fetched or made by the proposal');

  // ---- the review: the line ticked, its CODE: a note; Apply is the one click — where the input is once the turn ended (D302) ----
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"]`, { timeout: 20000 });
  check(await page.evaluate(() => { const f = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return !!(f && f.getAttribute('state') === 'expanded' && f.shadowRoot.querySelector('bx-agent-changes')); }),
    'the plan\'s review is shown in the dock\'s foot by itself once the agent\'s turn ended: no click to open it (D302)');
  const ticks = () => page.$$eval(`${DLG} .item`, (els) => els.map((e) => `${e.dataset.n}${e.querySelector('input').checked ? '+' : '-'}`).join(' '));
  const review = (await page.locator(`${DLG} [role="dialog"]`).innerText()).replace(/\s+/g, ' ');
  const marks = await (await reviewOf(page)).evaluate((el) => { const r = el.shadowRoot; return { said: r.querySelector('.item .pic').dataset.said, notes: [...r.querySelectorAll('.item [data-note]')].map((e) => e.dataset.note), warnings: r.querySelectorAll('.item [data-warning]').length }; });
  check((await ticks()) === '1+' && marks.said === want && review.includes("it runs that repository's code") && marks.notes.join(' ') === 'CODE' && marks.warnings === 0,
    `the review shows xbind's line ticked, its CODE: as a note (${await ticks()}, ${JSON.stringify(marks)})`);
  await shot(page, 'import-agent-review', { fullPage: false });
  const results = await apply(page);
  check(results.results === 'applied' && results.text.includes(`Imported as ${tile}. It asks for apps/welcome as reader, which waits for an approval.`),
    `applied: xbin imported it, and says what its code asks for waits (${results.text.slice(0, 240)})`);
  await shot(page, 'import-agent-results', { fullPage: false });

  // ---- the tile: imported as the person, on the screen, its page the repository's ----
  const item = (((await call('GET', `/imports?tile=${encodeURIComponent(tile)}`)).data || {}).items || [])[0] || {};
  const imp = item.import || {};
  check(imp.spec === spec && (imp.follow || {}).kind === 'branch' && (imp.follow || {}).name === 'main' && (imp.current || {}).by === 'user:admin' && /^[0-9a-f]{40}$/.test((imp.current || {}).commit || ''),
    `xbind imported it as the person, following the default branch (no version tags): ${JSON.stringify({ spec: imp.spec, follow: imp.follow, by: (imp.current || {}).by })}`);
  await page.waitForFunction(() => { const f = document.querySelector('bx-shell')?.shadowRoot.querySelector('bx-agent-dock')?.shadowRoot.querySelector('bx-agent-foot');
    return !document.querySelector('bx-agent-changes') && !(f && f.shadowRoot.querySelector('bx-agent-changes')); }, null, { timeout: 15000 }).catch(() => {});
  await waitFor(page, (t, a) => t.isOpen(a), tile, { timeout: 20000, label: 'the imported tile on the screen' }).catch(() => {});
  check(!!(await sh(page, (t, a) => t.isOpen(a), tile)), `the imported tile opens on the screen as the review closes (${tile})`);
  const tf = await tileFrame(page, tile, { timeout: 60000 }).catch(() => null);
  const heading = tf ? await tf.waitForSelector('#agenda', { timeout: 120000 }).then((h) => h.textContent(), () => '') : '';
  check(heading === 'The agenda, from its repository', `its page is the repository's version (${heading})`);
  await shot(page, 'import-agent-tile', { fullPage: false });

  // ---- the agent reads the outcome: imported, and what waits ----
  const said = await f.waitForFunction(() => { const t = document.querySelector('.wsp-main').innerText; return /It’s imported\. Anything it asks for beyond that waits for an approval of its own\./.test(t) ? t : null; }, null, { timeout: 120000, polling: 250 })
    .then((h) => h.jsonValue(), () => '');
  check(!!said, 'the agent\'s next turn reads that the import was applied, and that what it asks for waits for an approval of its own');

  // ---- two imports, both ticked: the person leaves the second out, and their agent is told ----
  const two = `apps/${folder}-two`, three = `apps/${folder}-three`;
  const before2 = await cards();
  await f.fill(W.TA, `ws: plan_propose {"title":"Two more agendas","changes":[{"kind":"tile.import","args":{"source":"${base}/${folder}-two"},"why":"the second agenda"},{"kind":"tile.import","args":{"source":"${base}/${folder}-three"},"why":"the third agenda"}]}`);
  await f.press(W.TA, 'Enter');
  await f.waitForFunction((n) => document.querySelectorAll('.wsc-req[data-kind="changeset"]').length > n, before2, { timeout: 180000, polling: 250 });
  await f.locator('.wsc-req[data-kind="changeset"] [data-marker]').last().click();
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"]`, { timeout: 20000 });
  check((await ticks()) === '1+ 2+', `a plan of two imports: both start ticked (${await ticks()})`);
  await page.uncheck(`${DLG} .item[data-n="2"] input`);
  check((await ticks()) === '1+ 2-', `the person unticks the second (${await ticks()})`);
  const r2 = await apply(page);
  check(r2.results === 'applied rejected', `the first is imported, the second left out (${r2.results})`);
  const card = await f.waitForFunction(() => {
    const c = [...document.querySelectorAll('.wsc-req[data-kind="changeset"]')].pop();
    const res = c ? [...c.querySelectorAll('li[data-n]')].map((l) => `${l.dataset.n}:${l.dataset.result}`).join(' ') : '';
    return res === '1:applied 2:rejected' ? c.innerText.replace(/\s+/g, ' ') : null;
  }, null, { timeout: 120000, polling: 250 }).then((h) => h.jsonValue(), () => '');
  check(/\bLeft out\b/.test(card || ''), `the agent is told: its plan's card says line 2 was left out by its person (${(card || '').slice(-200)})`);
  check((await call('GET', `/imports?tile=${encodeURIComponent(two)}`)).status === 200 && (await call('GET', `/imports?tile=${encodeURIComponent(three)}`)).status === 404,
    `${two} imported, ${three} not (nothing fetched for a line left out)`);
  await shot(page, 'import-agent-left-out', { fullPage: false });
}

module.exports = { importAgent };
