// panel.mjs — This conversation (D413, conv-panel.js): the open
// conversation's files (list, edit with the version loaded, a conflict said
// with the way on, download, one zip, one Delete — D207; conv-files.js) and
// its memory (a value is saved when it is left, add, delete), in a panel at
// the page's right edge — beside the transcript on a wide page, never over
// Send or an approval; over it on a narrow one; all of a phone's page — that
// follows the open conversation and closes with it. And who shares the room
// with it: the render pane, the runs view, the Coding agents dock.
//
//   node test/panel.mjs     (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker, headAct } from './backend.mjs';
import { kidsSeed } from './harness-fixtures.mjs';

const { ok, done } = checker();
const now = Math.floor(Date.now() / 1000);
const msg = (id, runId, role, content, x = {}) => ({ id, runId, seq: id, role, content, created: now - 60 + id, ...x });
const call = { id: 'c1', type: 'function', function: { name: 'xbin_call', arguments: '{}' } };
const seed = {
  runs: [
    { id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1, activityMs: 3000 },
    { id: 2, title: 'send the invoices', status: 'waiting_input', parentId: 0, rootId: 2, activityMs: 2000 },
    { id: 3, title: 'what bob found', status: 'idle', parentId: 0, rootId: 3, activityMs: 1000, access: 'viewer', owner: 'bob', mine: false },
  ],
  views: {
    1: { access: 'owner', run: { id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1 }, memory: { goal: 'ship it' }, files: [{ path: 'notes.md' }],
      messages: [msg(1, 1, 'user', 'plan it\n\n[attached: notes.md (text/markdown, 5 B)]')], messageFiles: { 1: ['notes.md'] } },
    2: { access: 'owner', run: { id: 2, title: 'send the invoices', status: 'waiting_input', parentId: 0, rootId: 2, pendingState: { kind: 'approval', toolCalls: [call] } }, memory: {}, files: [],
      messages: [...Array.from({ length: 30 }, (_, i) => msg(i + 1, 2, i % 2 ? 'assistant' : 'user', `line ${i}, long enough to wrap once the panel stands beside it, and enough of them that it scrolls: the reader is at the end`)), msg(31, 2, 'assistant', '', { toolCalls: [call] })] },
    3: { access: 'viewer', run: { id: 3, title: 'what bob found', status: 'idle', parentId: 0, rootId: 3, owner: 'bob' }, memory: { a: 'b' }, files: [{ path: 'found.md' }], messages: [msg(1, 3, 'user', 'look')] },
  },
  me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, epochMs: 0 },
};

const browser = await launch();
async function open(viewport = { width: 1280, height: 800 }, s = seed, hash = '#c=1') {
  const ctx = await browser.newContext({ viewport });
  await serveTile(ctx);
  await ctx.addInitScript(STUB, s);
  await ctx.addInitScript(() => {
    const S = window.__store = {
      memory: { 1: { goal: 'ship it', notes: 'one\ntwo' }, 2: {}, 3: { a: 'b' } },
      files: { 1: { 'notes.md': { content: 'hello', version: 3 }, 'out/r.html': { content: '<p id="r">the report</p>', version: 1 }, 'data.csv': { content: 'a,b', version: 1 } }, 2: {}, 3: { 'found.md': { content: 'here', version: 1 } } },
    };
    const j = window.__json, at = (id) => S.files[id] || (S.files[id] = {});
    // (its newest page of one message: what the panel reads the memory from, and the head its counts)
    window.__route('GET', /\/runs\/(\d+)\/view\?limit=1$/, (m) => j({ run: { id: +m[1] }, messages: [], steps: [], links: [], memory: S.memory[m[1]] || {}, files: Object.keys(at(m[1])).map((path) => ({ path })) }));
    window.__route('PUT', /\/runs\/(\d+)\/memory$/, (m, o) => { const b = JSON.parse(o.body); S.memory[m[1]][b.key] = b.value; return j({ ok: 'true' }); });
    window.__route('DELETE', /\/runs\/(\d+)\/memory\?key=(.*)$/, (m) => { delete S.memory[m[1]][decodeURIComponent(m[2])]; return j({ ok: 'true' }); });
    window.__route('GET', /\/runs\/(\d+)\/files$/, (m) => j(Object.entries(at(m[1])).map(([path, f]) => ({ path, bytes: f.content.length, version: f.version, mime: 'text/markdown' }))));
    window.__route('GET', /\/runs\/(\d+)\/file\?path=(.*)$/, (m) => { const p = decodeURIComponent(m[2]); return j({ path: p, ...at(m[1])[p] }); });
    window.__route('PUT', /\/runs\/(\d+)\/file$/, (m, o) => {
      const b = JSON.parse(o.body), F = at(m[1]), cur = F[b.path];
      if (cur && b.version && b.version !== cur.version) return j({ error: 'it changed since you read it' }, 409);
      F[b.path] = { content: b.content, version: (cur ? cur.version : 0) + 1 };
      return j({ path: b.path, version: F[b.path].version, bytes: b.content.length });
    });
    window.__route('DELETE', /\/runs\/(\d+)\/file\?path=(.*)$/, (m) => { delete at(m[1])[decodeURIComponent(m[2])]; return j({ ok: 'true' }); });
    window.__route('GET', /\/runs\/(\d+)\/raw\?path=(.*)$/, (m) => new Response(at(m[1])[decodeURIComponent(m[2])].content));
    window.__route('GET', /\/runs\/(\d+)\/zip(\?.*)?$/, () => new Response('PK', { headers: { 'Content-Type': 'application/zip' } }));
    window.__downloads = [];
    window.xbin.download = (name) => { window.__downloads.push(name); };
    window.__confirms = [];
    window.confirm = (m) => { window.__confirms.push(m); return true; };
    window.alert = (m) => { window.__alerted = m; };
  });
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/${hash}`);
  await page.waitForSelector('#head-more');
  return { ctx, page, errors };
}
const box = (page, sel) => page.$eval(sel, (e) => { const r = e.getBoundingClientRect(); return { l: Math.round(r.left), r: Math.round(r.right), t: Math.round(r.top), b: Math.round(r.bottom), w: Math.round(r.width) }; });
const shown = (page) => page.$eval('#conv', (e) => !e.hidden);
const paths = (page) => page.$$eval('#conv .frow', (els) => els.map((e) => e.dataset.path).join());
const rowOf = (p) => `#conv .frow[data-path="${p}"]`;

{ // --- files, on a wide page
  const { ctx, page, errors } = await open();
  const S = () => page.evaluate(() => window.__store);
  ok('closed until asked for', !(await shown(page)));
  await page.click('#top [data-key=files]');
  await page.waitForSelector(rowOf('notes.md'));
  ok('Files opens it, titled with the conversation, on Files; the button is pressed', (await page.textContent('#conv .cvt')) === 'plan the quarter'
    && (await page.getAttribute('#conv .cvtab[aria-selected=true]', 'data-conv')) === 'files' && (await page.getAttribute('#top [data-key=files]', 'aria-pressed')) === 'true');
  ok('its tabs have icons and counts', (await page.$$eval('#conv .cvtab', (els) => els.map((e) => `${e.querySelector('bx-icon').getAttribute('name')} ${e.textContent.replace(/\s+/g, ' ').trim()}`).join('|'))) === 'file Files 3|database Memory 1',
    await page.$$eval('#conv .cvtab', (els) => els.map((e) => e.textContent).join('|')));
  ok('…and the head\'s count is the list\'s', (await page.textContent('#top [data-key=files] .n')).trim() === '3');
  // the tree: directories first, open
  const tree = () => page.$$eval('#conv .frow', (els) => els.map((e) => (e.dataset.dir ? `${e.querySelector('[aria-expanded]').getAttribute('aria-expanded') === 'true' ? 'v' : '>'}${e.dataset.dir}` : e.dataset.path)).join());
  const left = (sel) => page.$eval(`${sel} .fn`, (e) => Math.round(e.getBoundingClientRect().left)), dirOf = (d) => `#conv .frow[data-dir="${d}"]`;
  ok('its files are a tree, directories first and open', (await tree()) === 'vout/,out/r.html,data.csv,notes.md', await tree());
  ok('…a file steps in under its directory; the boxes stay one column', (await left(rowOf('out/r.html'))) > (await left(dirOf('out/'))) && (await left(rowOf('notes.md'))) === (await left(dirOf('out/')))
    && new Set(await page.$$eval('#conv .frow input', (els) => els.map((e) => Math.round(e.getBoundingClientRect().left)))).size === 1, JSON.stringify([await left(rowOf('out/r.html')), await left(dirOf('out/')), await left(rowOf('notes.md'))]));
  await page.click(`${dirOf('out/')} [data-fd]`);
  ok('a directory closes, and says how many it holds', (await tree()) === '>out/,data.csv,notes.md' && (await page.textContent(`${dirOf('out/')} .fdir`)) === '1', await tree());
  await page.keyboard.press('ArrowRight');
  ok('→ opens it', (await tree()) === 'vout/,out/r.html,data.csv,notes.md');
  await page.keyboard.press('ArrowDown');
  const on = () => page.evaluate(() => { const r = document.activeElement.closest('.frow'); return r && (r.dataset.dir || r.dataset.path); });
  ok('↓ goes to the next row', (await on()) === 'out/r.html', await on());
  await page.keyboard.press('ArrowLeft');
  ok('← goes to the directory it is in', (await on()) === 'out/', await on());
  await page.check(`${dirOf('out/')} [data-fp]`);
  ok('a directory\'s box picks what it holds', (await page.textContent('#fl-n')) === '1 of 3 selected' && await page.isChecked(`${rowOf('out/r.html')} [data-fp]`));
  await page.uncheck(`${dirOf('out/')} [data-fp]`);
  await page.click(`${dirOf('out/')} [data-fm]`);
  ok('its ⋯: a zip, and Delete apart', (await page.$$eval('.rowmenu > *', (els) => els.map((e) => e.dataset.action || 'sep').join())) === 'zip,sep,delete');
  await page.keyboard.press('Escape');
  await page.click(`${dirOf('out/')} [data-fdl]`);
  await page.waitForFunction(() => window.__downloads.length === 1);
  ok('…its download is one zip of what it holds', (await page.evaluate(() => window.__calls.filter((c) => /\/runs\/1\/zip/.test(c.url)).map((c) => c.url.replace(/^.*\/runs\/1/, '')).join())) === '/zip?path=out%2Fr.html');
  await page.evaluate(() => { window.__downloads.length = 0; window.__calls = window.__calls.filter((c) => !/\/zip/.test(c.url)); });
  await page.click('#fl-flat');
  ok('one list instead: a name, its directory', (await paths(page)) === 'notes.md,out/r.html,data.csv' && (await page.textContent(`${rowOf('out/r.html')} .fdir`)) === 'out/');
  ok('…kept as your pick', (await page.evaluate(() => window.__calls.filter((c) => c.method === 'PUT' && c.url.endsWith('/prefs/files-flat')).map((c) => c.body).join())) === 'true');
  await page.click('#fl-flat');
  ok('…and back', (await tree()) === 'vout/,out/r.html,data.csv,notes.md');

  await page.click(`${rowOf('notes.md')} [data-fe]`);
  await page.waitForFunction(() => document.getElementById('fl-body')?.value === 'hello');
  ok('a file opens in place of the list; Save waits for a change', (await page.$$('#conv .frow')).length === 0 && await page.$eval('#fl-save', (b) => b.disabled));
  await page.fill('#fl-body', 'hello world');
  await page.click('#fl-save');
  await page.waitForFunction(() => window.__store.files[1]['notes.md'].content === 'hello world');
  const put = (await page.evaluate(() => window.__calls.filter((c) => c.method === 'PUT' && /\/runs\/1\/file$/.test(c.url)).map((c) => JSON.parse(c.body))))[0];
  ok('Save sends the version it loaded', put.version === 3 && put.path === 'notes.md', JSON.stringify(put));
  await page.waitForFunction(() => document.getElementById('fl-save')?.disabled && document.getElementById('fl-save').textContent === 'Save');
  // the agent wrote it meanwhile
  await page.fill('#fl-body', 'mine');
  await page.evaluate(() => { window.__store.files[1]['notes.md'] = { content: 'the agent\'s', version: 9 }; });
  await page.click('#fl-save');
  await page.waitForSelector('#fl-theirs');
  ok('a conflict is said, with the way on, and what was typed stays', (await page.textContent('#fl-err')).includes('It changed since you read it') && (await page.inputValue('#fl-body')) === 'mine');
  await page.click('#fl-back');
  await page.click(`${rowOf('notes.md')} [data-fe]`);
  await page.waitForSelector('#fl-body');
  ok('…also when it is left and opened again', (await page.inputValue('#fl-body')) === 'mine');
  await page.click('#fl-save');
  await page.waitForSelector('#fl-theirs');
  ok('…and is still over the version it was typed on: never saved over the agent\'s unseen', (await S()).files[1]['notes.md'].content === 'the agent\'s');
  await page.click('#fl-theirs');
  ok('Load the new version: the agent\'s, what was typed is let go', await page.waitForFunction(() => document.getElementById('fl-body')?.value === 'the agent\'s', null, { timeout: 5000 }).then(() => true, () => false));
  await page.click('#fl-back');

  await page.click('[data-fdl][aria-label="Download data.csv"]');
  await page.waitForFunction(() => window.__downloads.length === 1);
  ok('a text file downloads from its row', (await page.evaluate(() => window.__downloads[0])) === 'data.csv');
  ok('nothing picked: no bulk action, New file in its place', !(await page.$('#fl-zip')) && !!(await page.$('#fl-new')));
  await page.click('[data-fp][aria-label="Select data.csv"]');
  await page.click('[data-fp][aria-label="Select out/r.html"]');
  ok('two picked, said', (await page.textContent('#fl-n')) === '2 of 3 selected' && await page.$eval('#fl-all', (c) => c.indeterminate && !c.checked));
  await page.click('#fl-zip');
  await page.waitForFunction(() => window.__downloads.length === 2);
  const zips = () => page.evaluate(() => window.__calls.filter((c) => /\/runs\/1\/zip/.test(c.url)).map((c) => c.url.replace(/^.*\/runs\/1/, '')));
  ok('the picked ones download as one zip', (await page.evaluate(() => window.__downloads[1])) === 'run-1-files.zip' && (await zips())[0] === '/zip?path=data.csv&path=out%2Fr.html', JSON.stringify(await zips()));
  await page.click('#fl-all');
  await page.click('#fl-zip');
  await page.waitForFunction(() => window.__downloads.length === 3);
  ok('all of them is the backend\'s every file (a short URL)', (await zips())[1] === '/zip' && (await page.textContent('#fl-n')) === '3 of 3 selected', JSON.stringify(await zips()));
  await page.click('#fl-all');
  ok('select all again picks none', (await page.textContent('#fl-n')) === '3 files');

  // the render pane shares the transcript's column, never the panel's
  await page.click(`${rowOf('out/r.html')} [data-fm]`);
  ok('a row\'s ⋯: in groups, Delete apart', (await page.$$eval('.rowmenu > *', (els) => els.map((e) => e.dataset.action || 'sep').join())) === 'open,render,download,sep,delete');
  await page.click('.rowmenu [data-action=render]');
  await page.waitForFunction(() => !document.getElementById('preview').hidden && document.getElementById('prev-path').textContent === 'out/r.html');
  const [pv, pn, tl] = [await box(page, '#preview'), await box(page, '#conv'), await box(page, '#timeline')];
  ok('Render: the report under the transcript, the panel beside both', await shown(page) && pv.r <= pn.l + 1 && tl.r <= pn.l + 1 && pv.t >= tl.b - 1, JSON.stringify({ pv, pn, tl }));
  await page.click('[data-fp][aria-label="Select data.csv"]');
  await page.click('[data-fp][aria-label="Select out/r.html"]');
  await page.evaluate(() => { window.__confirms = []; });
  await page.click('#fl-bdel');
  await page.waitForFunction(() => document.querySelectorAll('#conv .frow').length === 1);
  const conf = await page.evaluate(() => window.__confirms);
  ok('one confirmation names them', conf.length === 1 && conf[0].startsWith('Delete 2 files?') && conf[0].includes('out/r.html'), JSON.stringify(conf));
  ok('both deleted, the rest stays, the report\'s preview closed', JSON.stringify(Object.keys((await S()).files[1])) === '["notes.md"]' && await page.isHidden('#preview'));

  await page.click('#fl-new');
  await page.fill('#fl-path', 'todo.md');
  await page.fill('#fl-body', '- one');
  await page.click('#fl-save');
  await page.waitForFunction(() => window.__store.files[1]['todo.md']);
  ok('New file: named and saved', (await S()).files[1]['todo.md'].content === '- one');
  for (const [was, want] of [['one\r\ntwo\r\n', 'one\r\n2\r\n'], ['one\ntwo\r\n', 'one\n2\n']]) {
    await page.evaluate((content) => { window.__store.files[1]['todo.md'] = { content, version: 5 }; }, was);
    await page.click('#fl-back'); await page.click(`${rowOf('todo.md')} [data-fe]`);
    await page.waitForFunction(() => document.getElementById('fl-body')?.value === 'one\ntwo\n');
    await page.fill('#fl-body', 'one\n2\n'); await page.click('#fl-save');
    await page.waitForFunction(() => window.__store.files[1]['todo.md'].version === 6);
    ok(`a text from Windows is saved with its own line ends, where all are: ${JSON.stringify(was)}`, (await S()).files[1]['todo.md'].content === want, JSON.stringify((await S()).files[1]['todo.md'].content));
  }

  // --- memory
  await page.click('#conv .cvtab[data-conv=memory]');
  await page.waitForSelector('#conv .mrow[data-key=goal]');
  ok('memory: every line of a value', (await page.inputValue('.mrow[data-key=notes] [data-v]')) === 'one\ntwo');
  await page.fill('.mrow[data-key=goal] [data-v]', 'ship it today');
  await page.focus('#mk');
  await page.waitForFunction(() => window.__store.memory[1].goal === 'ship it today');
  ok('memory: a value is saved when it is left, with a mark where it was made', await page.waitForSelector('.mrow[data-key=goal] .msaved', { timeout: 3000 }).then(() => true, () => false));
  await page.fill('#mk', 'owner');
  await page.fill('#mv', 'alice');
  await page.press('#mv', 'Enter');
  await page.waitForSelector('.mrow[data-key=owner]');
  ok('memory: added; the ⋯ counts them', (await S()).memory[1].owner === 'alice' && (await page.textContent('#conv .cvtab[data-conv=memory] .n')).trim() === '3');
  await page.click('.mrow[data-key=goal] [data-del]');
  await page.waitForFunction(() => !('goal' in window.__store.memory[1]));
  ok('memory: deleted', JSON.stringify((await S()).memory[1]) === '{"notes":"one\\ntwo","owner":"alice"}', JSON.stringify((await S()).memory[1]));

  // --- follows, closes
  await page.click('#runs .run[data-id="2"]');
  await page.waitForFunction(() => document.querySelector('#conv .cvt')?.textContent === 'send the invoices');
  ok('it follows the open conversation', await shown(page) && await page.waitForFunction(() => document.querySelector('#conv .cvbd:not([hidden]) .empty')?.textContent === 'No memory yet', null, { timeout: 5000 }).then(() => true, () => false));
  const send = await box(page, '#send'), ask = await box(page, '#timeline .ask'), at = await box(page, '#conv');
  ok('beside, it covers neither Send nor an approval', send.r <= at.l && ask.r <= at.l, JSON.stringify({ send, ask, at }));
  await page.click('#home');
  await page.waitForSelector('.home');
  ok('…and closes with it: home has none', !(await shown(page)));

  // opening it beside the transcript narrows that: a reader at its end stays there
  await page.click('#runs .run[data-id="2"]');
  await page.waitForSelector('#timeline .ask');
  const gap = () => page.$eval('#timeline', (e) => Math.round(e.scrollHeight - e.scrollTop - e.clientHeight));
  const was = await gap();
  await page.click('#top [data-key=files]');
  await page.waitForSelector('#conv .empty');
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  ok('a reader at the end of the chat stays there when it opens', was <= 1 && await gap() <= 1, `${was} → ${await gap()}`);
  await page.click('#conv-close');

  // a file named in the chat opens it there
  await page.click('#runs .run[data-id="1"]');
  await page.waitForSelector('.bxc-att-file[data-path="notes.md"]');
  await page.click('.bxc-att-file[data-path="notes.md"]');
  await page.waitForSelector('#fl-name');
  ok('a file named in the chat opens in it', await shown(page) && (await page.textContent('#fl-name')) === 'notes.md');
  await page.keyboard.press('Escape');
  ok('Escape closes it, the settings never opened', !(await shown(page)) && await page.isHidden('#settings'));

  // what the agent writes while it works is read again
  await page.click('#top [data-key=files]');
  if (await page.$('#fl-back')) await page.click('#fl-back');
  await page.waitForSelector(rowOf('notes.md'));
  await page.evaluate(() => { window.__store.files[1]['from-the-agent.md'] = { content: 'x', version: 1 }; window.__push({ type: 'message', run: 1, root: 1, data: { id: 50, runId: 1, seq: 50, role: 'assistant', content: 'written', created: 1 } }); });
  ok('a file the agent writes meanwhile shows', await page.waitForSelector(rowOf('from-the-agent.md'), { timeout: 5000 }).then(() => true, () => false));

  // someone it was shared with to read
  await page.click('#runs .run[data-id="3"]');
  await page.waitForSelector(rowOf('found.md'));
  ok('a viewer: no New file', !(await page.$('#fl-new')));
  await page.click(`${rowOf('found.md')} [data-fe]`);
  await page.waitForFunction(() => document.getElementById('fl-body')?.value === 'here');
  ok('…reads and downloads, saves and deletes nothing', await page.$eval('#fl-body', (e) => e.readOnly) && !(await page.$('#fl-save')) && !(await page.$('#fl-del')) && !!(await page.$('#fl-dl')));
  await page.click('#conv .cvtab[data-conv=memory]');
  await page.waitForSelector('.mrow[data-key=a]');
  ok('…its memory too', await page.$eval('.mrow [data-v]', (e) => e.readOnly) && !(await page.$('#madd')) && !(await page.$('.mrow [data-del]')));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  ok('nothing alerted', !(await page.evaluate(() => window.__alerted)));
  await ctx.close();
}

{ // --- the room, by the page's width
  const { ctx, page, errors } = await open({ width: 800, height: 700 });
  await page.click('#top [data-key=files]');
  await page.waitForSelector(rowOf('out/r.html'));
  const [pn, tl] = [await box(page, '#conv'), await box(page, '#timeline')];
  ok('800 px: over the transcript, at the right edge, under the head', pn.r === 800 && pn.l < tl.r && tl.r === 800 && pn.t >= (await box(page, '#top')).b - 1, JSON.stringify({ pn, tl }));
  await page.click(`${rowOf('out/r.html')} [data-fm]`);
  await page.click('.rowmenu [data-action=render]');
  await page.waitForFunction(() => !document.getElementById('preview').hidden);
  ok('…so it goes when the report is shown', !(await shown(page)));
  await page.click('#prev-src');
  await page.waitForSelector('#fl-name');
  ok('Source opens the file in it', (await page.textContent('#fl-name')) === 'out/r.html');
  await page.focus('#msg');
  await page.keyboard.press('Escape');
  ok('Escape anywhere closes it first, the report stays', !(await shown(page)) && await page.isVisible('#preview'));
  ok('800: no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
{
  const { ctx, page, errors } = await open({ width: 360, height: 700 });
  await headAct(page, 'files');
  await page.waitForSelector(rowOf('out/r.html'));
  const pn = await box(page, '#conv');
  ok('a phone: all of the page\'s width, under the head, which stays', pn.l === 0 && pn.w === 360 && pn.b === 700 && await page.isVisible('#head-more'), JSON.stringify(pn));
  ok('…nothing sideways', await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth && document.querySelector('#conv .cvbd').scrollWidth <= 360));
  await page.click('#conv-close');
  ok('✕ closes it', !(await shown(page)));
  ok('360: no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

{ // --- the Coding agents dock is the same side of the page: one at a time
  const s = kidsSeed();
  const { ctx, page, errors } = await open({ width: 1400, height: 800 }, s, '#c=25');
  await page.click('#hbchip');
  await page.waitForSelector('#hboard:not([hidden])');
  await page.click('#top [data-key=files]');
  ok('opening the panel closes the dock', await shown(page) && await page.isHidden('#hboard'));
  await page.click('#hbchip');
  await page.waitForSelector('#hboard:not([hidden])');
  ok('opening the dock closes the panel', !(await shown(page)));
  ok('dock: no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
await browser.close();
done('panel');
