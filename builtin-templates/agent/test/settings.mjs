// settings.mjs — a conversation's Memory (set, add, delete its blocks) and
// Files (edit and save a text file with its version; every row downloads,
// picked ones download as one zip or delete with one confirmation — D207):
// the calls model/actions.js makes for both views. The agent's settings are
// settings-dialog.mjs.
//
//   node test/settings.mjs     (needs playwright + a chromium build)
//   SHOTS=<dir> node test/settings.mjs   also screenshots each tab
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
const seed = {
  runs: [{ id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1, activityMs: 1000 }],
  views: { 1: { access: 'owner', run: { id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1 },
    memory: { goal: 'ship it' }, files: [{ path: 'notes.md', bytes: 5, version: 3, mime: 'text/markdown' }] } },
  me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, epochMs: 0 },
};

const browser = await launch();
const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 } });
await serveTile(ctx);
await ctx.addInitScript(STUB, seed);
await ctx.addInitScript(() => {
  const S = window.__settings = {
    memory: { goal: 'ship it' },
    files: { 'notes.md': { content: 'hello', version: 3 }, 'out/r.html': { content: '<p id="r">the report</p>', version: 1 }, 'data.csv': { content: 'a,b', version: 1 } },
  };
  const j = window.__json;
  window.__route('GET', /\/runs\/1$/, () => j({ run: { id: 1 }, memory: S.memory }));
  window.__route('PUT', /\/runs\/1\/memory$/, (m, o) => { const b = JSON.parse(o.body); S.memory[b.key] = b.value; return j({ ok: 'true' }); });
  window.__route('DELETE', /\/runs\/1\/memory\?key=(.*)$/, (m) => { delete S.memory[decodeURIComponent(m[1])]; return j({ ok: 'true' }); });
  window.__route('GET', /\/runs\/1\/files$/, () => j(Object.entries(S.files).map(([path, f]) => ({ path, bytes: f.content.length, version: f.version, mime: 'text/markdown' }))));
  window.__route('GET', /\/runs\/1\/file\?path=(.*)$/, (m) => { const p = decodeURIComponent(m[1]); return j({ path: p, ...S.files[p] }); });
  window.__route('PUT', /\/runs\/1\/file$/, (m, o) => {
    const b = JSON.parse(o.body);
    const cur = S.files[b.path];
    if (cur && b.version && b.version !== cur.version) return j({ error: 'version conflict' }, 409);
    S.files[b.path] = { content: b.content, version: (cur ? cur.version : 0) + 1 };
    return j({ path: b.path, version: S.files[b.path].version, bytes: b.content.length });
  });
  window.__route('DELETE', /\/runs\/1\/file\?path=(.*)$/, (m) => { delete S.files[decodeURIComponent(m[1])]; return j({ ok: 'true' }); });
  window.__route('GET', /\/runs\/1\/raw\?path=(.*)$/, (m) => new Response(S.files[decodeURIComponent(m[1])].content));
  window.__route('GET', /\/runs\/1\/zip(\?.*)?$/, () => new Response('PK', { headers: { 'Content-Type': 'application/zip' } }));
  window.__downloads = [];
  window.xbin.download = (name) => { window.__downloads.push(name); };
  window.alert = (msg) => { window.__alerted = msg; };
  window.__confirms = [];
  window.confirm = (msg) => { window.__confirms.push(msg); return window.__confirmAnswer ?? true; };
});
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
await page.goto(`${ORIGIN}/#c=1`);
await page.waitForFunction(() => document.querySelector('#top .title')?.textContent === 'plan the quarter');
const S = () => page.evaluate(() => window.__settings);
const shot = async (name) => { if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/settings-${name}.png` }); };
// redrawn: do something that re-renders the tab, and wait until it has
const redrawn = async (fn) => {
  await page.evaluate(() => { document.querySelector('#sbd > .tabbox').firstElementChild.dataset.old = '1'; });
  await fn();
  await page.waitForFunction(() => { const e = document.querySelector('#sbd > .tabbox')?.firstElementChild; return e && !e.dataset.old && !e.classList.contains('empty'); });
};
// from the conversation's top bar
const tab = async (name, sel) => {
  if (await page.isVisible('#settings')) await page.click(`#tabs .tab[data-tab="${name}"]`);
  else await page.click(`#top button:has-text("${name === 'files' ? 'Files' : 'Memory'}")`);
  await page.waitForSelector(sel);
};

// Memory: set, add, delete
await tab('memory', '#madd');
await shot('memory');
await page.fill('[data-v="0"]', 'ship it today');
await redrawn(() => page.click('[data-set="0"]'));
ok('memory: set', (await S()).memory.goal === 'ship it today');
await page.fill('#mk', 'owner');
await page.fill('#mv', 'alice');
await redrawn(() => page.click('#madd'));
ok('memory: added', (await page.$$('[data-del]')).length === 2);
await page.click('[data-del="0"]');
await page.waitForFunction(() => !('goal' in window.__settings.memory));
ok('memory: set, add and delete reach the run', JSON.stringify((await S()).memory) === '{"owner":"alice"}', JSON.stringify((await S()).memory));

// Files: edit a text file; the version loaded goes back
await tab('files', '[data-fe="0"]');
await page.click('[data-fe="0"]');
await page.waitForFunction(() => document.getElementById('fl-body')?.value === 'hello');
await shot('files');
await page.fill('#fl-body', 'hello world');
await redrawn(() => page.click('#fl-save'));
ok('files: saved', (await S()).files['notes.md'].content === 'hello world');
const put = (await page.evaluate(() => window.__calls.filter((c) => c.method === 'PUT' && /\/runs\/1\/file$/.test(c.url)).map((c) => JSON.parse(c.body))))[0];
ok('files: Save sends the version it loaded', put && put.version === 3 && put.path === 'notes.md', JSON.stringify(put));

// Files (D207): every row downloads, text too; picked ones — or all — as one zip; one Delete for the picked
const pick = (p) => page.click(`[data-fp][aria-label="Select ${p}"]`);
await page.click('[data-fdl][aria-label="Download data.csv"]');
await page.waitForFunction(() => window.__downloads.length === 1);
ok('files: a text file downloads from its row', (await page.evaluate(() => window.__downloads[0])) === 'data.csv'
  && await page.evaluate(() => window.__calls.some((c) => c.url.endsWith('/runs/1/raw?path=data.csv'))));
ok('files: nothing picked, no bulk action', await page.$eval('#fl-zip', (b) => b.disabled) && await page.$eval('#fl-bdel', (b) => b.disabled));
await pick('data.csv');
await pick('out/r.html');
ok('files: two picked, said', (await page.textContent('#fl-n')) === '2 of 3 selected' && await page.$eval('#fl-all', (c) => c.indeterminate && !c.checked));
await page.click('#fl-zip');
await page.waitForFunction(() => window.__downloads.length === 2);
const zips = () => page.evaluate(() => window.__calls.filter((c) => /\/runs\/1\/zip/.test(c.url)).map((c) => c.url.replace(/^.*\/runs\/1/, '')));
ok('files: the picked ones download as one zip', (await page.evaluate(() => window.__downloads[1])) === 'run-1-files.zip'
  && (await zips())[0] === '/zip?path=data.csv&path=out%2Fr.html', JSON.stringify(await zips()));
await page.click('#fl-all');
await page.click('#fl-zip');
await page.waitForFunction(() => window.__downloads.length === 3);
ok('files: all of them is the backend\'s every file (a short URL)', (await zips())[1] === '/zip' && (await page.textContent('#fl-n')) === '3 of 3 selected', JSON.stringify(await zips()));
await page.click('#fl-all');
ok('files: select all again picks none', (await page.textContent('#fl-n')).startsWith('select files'));
// a picked file open in the preview closes with it
await page.click('[data-fr]');
await page.waitForFunction(() => !document.getElementById('preview').hidden && document.getElementById('prev-path').textContent === 'out/r.html');
await tab('files', '[data-fp]');
await pick('data.csv');
await pick('out/r.html');
await page.evaluate(() => { window.__confirms = []; });
await redrawn(() => page.click('#fl-bdel'));
const conf = await page.evaluate(() => window.__confirms);
ok('files: one confirmation names them', conf.length === 1 && conf[0].startsWith('Delete 2 files?') && conf[0].includes('out/r.html'), JSON.stringify(conf));
ok('files: both deleted, the rest stays', JSON.stringify(Object.keys((await S()).files)) === '["notes.md"]', JSON.stringify(Object.keys((await S()).files)));
ok('files: the deleted report\'s preview closed', await page.isHidden('#preview'));
ok('files: the list lost them, nothing picked', (await page.$$('[data-fp]')).length === 1 && (await page.textContent('#fl-n')).startsWith('select files'));

ok('no page errors', errors.length === 0, errors.join('; '));
ok('nothing alerted', !(await page.evaluate(() => window.__alerted)), await page.evaluate(() => window.__alerted));
await browser.close();
done('settings');
