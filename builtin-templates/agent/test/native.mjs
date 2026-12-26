// native.mjs — the native view (native.js) in a real browser, as the app
// runs it: a runtime document with /vendor/xb-native.js, the tile's
// native.js, and the reference renderer playing the app (the preview host,
// /vendor/xb/preview-host.js). Against backend.mjs's fake backend and its
// live stream, it walks what a person does: the conversation list (the
// stack's root, D190), New chat, a conversation pushed and back, a streamed answer, an approval, typing and sending, the
// menu's Files, back, a coding sandbox (the picker by the message box, ⋯ → Sandbox,
// Manage), the list beside a conversation at an iPad's width (D190 B3)
// — and checks that nothing errs and no diagnostic is
// raised. The node tests (hack/agent-template-native.test.mjs) cover the
// semantics screen by screen; this proves the same code in WebKit's shoes
// (real frames, fetch streaming, DOMParser for the render preview).
//
//   node test/native.mjs        (needs playwright + a chromium build, and
//                                the xbin checkout's web/ for /vendor/xb*)
import { readFileSync, existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { HOME } from '../model/home.js';

const here = dirname(fileURLToPath(import.meta.url));
const WEB = process.env.BX_WEB || join(here, '..', '..', '..', 'web');
if (!existsSync(join(WEB, 'xb-native.js'))) {
  console.log('SKIP: /vendor/xb-native.js not found next to the template (set BX_WEB=<xbin checkout>/web)');
  process.exit(0);
}
const { ok, done } = checker();
const now = Math.floor(Date.now() / 1000);
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const msg = (id, role, content, extra = {}) => ({ id, runId: extra.runId || 1, seq: id, role, content, created: now - 60 + id, ...extra });
const SBX = 'apps/coding-sandbox';
const sbx = (id, extra = {}) => ({ ref: `${SBX}|${id}`, provider: SBX, manager: 'Coding sandboxes', id, name: id, state: 'running', egress: 'none',
  visibility: 'private', owner: { user: 'admin' }, mine: true, canUse: true, canManage: true, canEdit: true, workdir: '/work', ...extra });
const box = (id) => ({ ref: `${SBX}|${id}`, name: id, cwd: '/work', manager: 'Coding sandboxes', egress: 'none' });

const seed = {
  me: { kind: 'user', user: 'admin', manager: true, epochMs: 0 },
  needs: [{ reason: 'approval', run: { id: 3, title: 'send the invoices' } }],
  runs: [
    { id: 1, title: 'plan the quarter', status: 'running', parentId: 0, rootId: 1 },
    { id: 3, title: 'send the invoices', status: 'waiting_input', parentId: 0, rootId: 3 },
    { id: 5, title: 'fix the build', status: 'idle', parentId: 0, rootId: 5 },
  ],
  views: {
    1: {
      access: 'owner', files: [{ path: 'q3.html' }],
      run: { id: 1, title: 'plan the quarter', status: 'running', parentId: 0, rootId: 1 },
      messages: [msg(1, 'user', 'plan it'), msg(2, 'assistant', 'On it — **three** things:\n\n1. invoices\n2. vendors\n3. hiring',
        { toolCalls: [call('c1', 'xbin_call', { method: 'GET', path: '/api/apps/books/invoices', summary: 'Look up open invoices' })] }),
      msg(3, 'tool', 'HTTP 200', { toolCallId: 'c1', name: 'xbin_call' })],
    },
    3: {
      access: 'owner',
      run: { id: 3, title: 'send the invoices', status: 'waiting_input', rootId: 3, pendingState: { kind: 'approval', park: 'p3', toolCalls: [{ function: { name: 'mcp:mail:send' } }] } },
      messages: [msg(1, 'user', 'send them', { runId: 3 })],
    },
    // a coding conversation (D115) working in a sandbox
    5: {
      access: 'owner', class: { id: 'coding', name: 'Coding', icon: '▣', toolsets: ['sandbox', 'web'], managers: 'all', sandboxEgress: ['none'] },
      config: { sandbox: box('api'), attached: [box('api')] },
      run: { id: 5, title: 'fix the build', status: 'idle', parentId: 0, rootId: 5 },
      messages: [msg(1, 'user', 'make the tests pass', { runId: 5 }),
        msg(2, 'assistant', '', { runId: 5, toolCalls: [call('b1', 'bash', { command: 'go test ./...', summary: 'Run the tests' })] }),
        msg(3, 'tool', 'FAIL\n[exit 1 · 14s · job 3]', { runId: 5, toolCallId: 'b1', name: 'bash' })],
    },
  },
  sandboxes: [sbx('api', { boundTo: [5] }), sbx('web', { state: 'stopped' })],
};

const PAGE = `<!doctype html><html><head><meta charset="utf-8"><meta name="xbin-sandbox"><meta name="xbin-native-preview" content="1">
<script type="module">
import '/vendor/xb-native.js';
await import('/vendor/xb/preview-host.js');
await import('/native.js');
</script></head><body></body></html>`;

const browser = await launch();
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } });
await serveTile(ctx, { realMarked: true });
await ctx.route('**/vendor/xb-native.js', (r) => r.fulfill({ contentType: 'text/javascript', body: readFileSync(join(WEB, 'xb-native.js'), 'utf8') }));
// the preview host's light/dark switch (D188)
await ctx.route('**/vendor/bx-theme.js', (r) => r.fulfill({ contentType: 'text/javascript', body: readFileSync(join(WEB, 'bx-theme.js'), 'utf8') }));
await ctx.route('**/vendor/xb/**', (r) => {
  const name = new URL(r.request().url()).pathname.replace(/^\/vendor\/xb\//, '');
  const f = join(WEB, 'xb', name);
  if (name.includes('..') || !existsSync(f)) return r.fulfill({ status: 404, body: '' });
  return r.fulfill({ contentType: name.endsWith('.js') ? 'text/javascript' : 'text/html', body: readFileSync(f, 'utf8') });
});
await ctx.route(`${ORIGIN}/native.html`, (r) => r.fulfill({ contentType: 'text/html', body: PAGE }));
await ctx.addInitScript(STUB, seed);
await ctx.addInitScript(() => {
  window.__route('GET', /\/runs\/1\/files$/, () => window.__json([{ path: 'q3.html', mime: 'text/html', bytes: 64, version: 2 }]));
  window.__route('GET', /\/runs\/1\/file\?path=q3\.html$/, () => window.__json({ path: 'q3.html', version: 2,
    content: '<h1>Q3 plan</h1><img src="https://evil.example/beacon.png"><meta http-equiv="refresh" content="0;url=https://evil.example/x">' }));
});
// D249, last (a reload with this flag): a thinking model whose record the Effort picker reads, conversation 1 on it
await ctx.addInitScript(() => {
  if (!localStorage.getItem('effort-check')) return;
  window.__views[1].config = { pick: 'fake-think' };
  window.__route('GET', /\/models$/, () => window.__json({ object: 'list', providers: [{ path: 'xbin:llm', ok: true }], data: [
    { id: 'fake-think', ref: 'fake-think', provider: 'xbin:llm', effort: { supported_levels: ['low', 'high', 'max'], default_level: 'high', can_disable: true } },
    { id: 'plain', ref: 'plain', provider: 'xbin:llm' }] }));
});
const escaped = [];
await ctx.route('**/*evil.example*/**', (r) => { escaped.push(r.request().url()); return r.abort(); });
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
await page.goto(`${ORIGIN}/native.html`);
await page.waitForFunction(() => window.xbnPreview);
ok('the native view draws', (await page.evaluate(() => window.xbnPreview.ready)).ok === true);
const view = page.locator('xb-view');
const shown = (sel) => view.locator(sel).first().waitFor({ state: 'visible', timeout: 5000 }).then(() => true, () => false);
// the screens a person can go back through: the list, then the stack — the
// split of rev 2 (the preview host plays an app with everything, D190 B3:
// the list its primary column, the stack the detail's nav, pushed over the
// list while open — collapsed at a phone's width), a phone's bar of tabs
// (D424: the nav of the one in front), else the one nav (the root, or the
// first node of a root fragment: a sheet laid over it)
const helpers = () => page.evaluate(() => {
  window.stackOf = () => {
    const r = window.xbnPreview.tree().root;
    const kids = r.t === 'fragment' ? r.c : [r];
    const sp = kids.find((c) => c.t === 'split');
    if (sp) return sp.p.detail ? [sp.c[0], ...sp.c[1].c] : [sp.c[0]];
    const tabs = kids.find((c) => c.t === 'tabs');
    if (tabs) return tabs.c.find((t) => t.p.key === tabs.p.selected).c[0].c;
    return kids.find((c) => c.t === 'nav').c;
  };
  window.topTitle = () => { const st = window.stackOf(); return st[st.length - 1].p.title; };
});
await helpers();
const topTitle = () => page.evaluate(() => window.topTitle());
const titled = (t) => page.waitForFunction((x) => window.topTitle() === x, t).then(() => true, () => false);

// the list: the root, what needs you first
const depth = () => page.evaluate(() => window.stackOf().length);
const back = async () => { await view.locator('.back:visible').click(); };
ok('the list is the root', await titled(HOME.title), await topTitle());
ok('the places are a bar of tabs', (await view.locator('.tabbar .tb-item').allTextContents()).map((t) => t.replace(/\d+/g, '').trim()).slice(0, 3).join() === 'Chats,Projects,Automations');
ok('the list: Needs you', await shown('xb-row:has-text("send the invoices")'));
ok('the list: its conversations', await shown('xb-row:has-text("fix the build")'));
// New chat is pushed: the greeting; back returns to the list
await view.locator('button[aria-label="New chat"]:visible').first().click();
ok('New chat is pushed', await titled('New chat'), await topTitle());
ok('…with the greeting', await shown('xb-text:has-text("What do you need?")'));
await back();
ok('back returns to the list', await titled(HOME.title), await topTitle());
// a row pushes its conversation
await view.locator('xb-row:visible:has-text("plan the quarter") .row-main').first().click();
ok('the conversation opens', await titled('plan the quarter'), await topTitle());
ok('…pushed over the list', (await depth()) === 2, String(await depth()));
ok('its work is a line, the newest step under it (D425)', await shown('xb-steps:has-text("Looked up open invoices")'));
ok('its answer is markdown', await shown('xb-message .md li:has-text("vendors")'));

// streaming: a draft and its deltas
await page.evaluate(() => {
  window.__push({ type: 'text', run: 1, root: 1, data: { text: 'Streaming ' } });
  window.__push({ type: 'text.delta', run: 1, root: 1, data: { delta: 'nicely:\n\n- one\n- two\n- three', at: 10 } });
});
ok('a streamed answer grows by deltas', await shown('xb-message .md:has-text("Streaming nicely")') && await shown('xb-message .md li:has-text("three")'));
ok('the stream asked for deltas', await page.evaluate(() => window.__calls.some((c) => c.url.includes('/stream?') && c.url.includes('deltas=1'))));

// typing and sending
await view.locator('xb-composer textarea').fill('also hiring');
await view.locator('xb-composer textarea').press('Enter');
await page.waitForFunction(() => window.__calls.some((c) => c.method === 'POST' && c.url.endsWith('/runs/1/message')));
const sent = await page.evaluate(() => JSON.parse(window.__calls.filter((c) => c.url.endsWith('/runs/1/message')).pop().body));
ok('Send posts the message', sent.text === 'also hiring', JSON.stringify(sent));
ok('…and the composer empties', await page.waitForFunction(() => window.xbnPreview.view.shadowRoot.querySelector('xb-composer textarea').value === '').then(() => true, () => false));

// the menu: Files, then back
await view.locator('xb-menu button[aria-label="More"]:visible').first().click();
await view.locator('.pop button:has-text("Files 1")').click();
ok('Files is pushed', await titled('Files'));
// an HTML file renders as a no-script island that loads nothing external.
// The view listens for its links (canvas rev 2, D208), so the reference
// renderer keeps the frame same-origin to catch a click — sandboxed still,
// and never with scripts: that is what "island" promises here
ok('no ⋯ on a file\'s row', !(await view.locator('xb-row:visible:has-text("q3.html") .row-more').count()));
await view.locator('xb-row:visible:has-text("q3.html") .row-main').click();
ok('the render preview is pushed', await titled('q3.html'));
ok('it draws the file', await page.waitForFunction(() => {
  const f = window.xbnPreview.view.shadowRoot.querySelector('xb-canvas iframe');
  return f && f.hasAttribute('sandbox') && !f.sandbox.contains('allow-scripts') && f.srcdoc.includes('Q3 plan');
}).then(() => true, () => false));
const island = await page.evaluate(() => window.xbnPreview.view.shadowRoot.querySelector('xb-canvas iframe').srcdoc);
// the renderer wraps an island in the app's own document (CanvasDocument.wrap, web/xb canvasDocument): ours is its body
const doc = /^<!doctype html><html><head><meta charset="utf-8">.*?<\/head><body>(<!doctype html>[\s\S]*)<\/body><\/html>$/.exec(island)?.[1] || island;
ok('with the CSP first (DOMParser, as in WebKit)', /^<!doctype html><html><head><meta http-equiv="Content-Security-Policy" content="default-src 'none';/.test(doc), doc.slice(0, 120));
ok('the refresh is gone', !/http-equiv="refresh"/i.test(doc));
ok('it says what it blocked', await shown('xb-notice:has-text("2 things from the web not loaded")'));
await page.waitForTimeout(500);
ok('nothing escaped the island', escaped.length === 0, escaped.join(' '));
await back();
await back();
ok('back pops it', await page.waitForFunction(() => window.stackOf().length === 2).then(() => true, () => false));
await back();
ok('…and back again: the list', await titled(HOME.title), await topTitle());

// an approval: Approve reaches the backend
await view.locator('xb-row:visible:has-text("send the invoices") .row-main').first().click();
ok('the approval, docked over the message box', await shown('xb-dock xb-approval:has-text("Send with mail")'));
const SEEN = 400; // (what has just come up takes no answer yet: native/dock.js)
await page.waitForTimeout(SEEN);
await view.locator('xb-approval button:has-text("Approve")').click();
ok('Approve is sent, naming the ask', await page.waitForFunction(() => window.__calls.some((c) => c.url.endsWith('/runs/3/approve') && JSON.parse(c.body).approve === true && JSON.parse(c.body).park === 'p3')).then(() => true, () => false));
// the ask is gone before its event came: the refusal (409) is a notice, not an error
ok('answered: it leaves at once', await page.waitForFunction(() => !window.xbnPreview.view.shadowRoot.querySelector('xb-dock')).then(() => true, () => false));
// (another ask of the same run, gone by the time it is answered)
await page.evaluate(() => { const r = window.__views[3].run; window.__push({ type: 'run', run: 3, root: 3, data: { ...r, pendingState: { ...r.pendingState, park: 'p5' } } }); r.pendingState = { ...r.pendingState, park: 'p4' }; });
await shown('xb-dock xb-approval');
await page.waitForTimeout(SEEN);
await view.locator('xb-approval button:has-text("Approve")').click();
ok('a refused verdict says why', await shown('xb-notice:has-text("no longer pending")'));

// a coding sandbox (D115): the picker in the composer's own row, the card's outcome, ⋯ → Sandbox, Manage
await back();
await view.locator('xb-row:visible:has-text("fix the build") .row-main').first().click();
ok('a coding conversation opens', await titled('fix the build'));
const boxes = view.locator('xb-composer select[aria-label="Sandbox"]');
const boxIs = (name) => page.waitForFunction(([sel, n]) => { const s = window.xbnPreview.view.shadowRoot.querySelector(sel); return s && s.selectedOptions[0]?.textContent.trim().startsWith(n); }, ['xb-composer select[aria-label="Sandbox"]', name]).then(() => true, () => false);
// what the picker shows and the last calls, for a check that fails
const boxSays = () => page.evaluate((sel) => { const s = window.xbnPreview.view.shadowRoot.querySelector(sel);
  return JSON.stringify({ shows: s && [...s.options].map((o) => (o.selected ? '*' : '') + o.textContent.trim()), last: window.__calls.slice(-6).map((c) => `${c.method || 'GET'} ${c.url} ${c.body || ''}`) }); }, 'xb-composer select[aria-label="Sandbox"]');
ok('its sandbox, by the message box', await boxIs('api'), await boxSays());
ok('the line of the bash call says what it came to', await shown('xb-steps:has-text("Ran the tests"):has-text("exit 1")'));
await boxes.selectOption({ label: 'web (stopped)' });
ok('the picker binds from the next turn', await page.waitForFunction(() => window.__calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/runs/5')
  && JSON.parse(c.body).sandbox?.ref === 'apps/coding-sandbox|web')).then(() => true, () => false));
ok('…and it says so', await boxIs('web'), await boxSays());
await view.locator('xb-menu button[aria-label="More"]:visible').first().click();
await view.locator('.pop button:has-text("Sandbox web")').click();
ok('⋯ → Sandbox is pushed', await titled('web'));
ok('its working directory', await shown('xb-field:has-text("Works in")'));
await view.locator('xb-row:has-text("All sandboxes") .row-main').click();
ok('Manage pushes the Sandboxes', await titled('Sandboxes'));
ok('…listing them', await shown('xb-row:has-text("Stopped, active here")') && await shown('xb-row:has-text("Running, attached here")'));
await view.locator('.back:visible').click();
await view.locator('.back:visible').click();
ok('back to the conversation', await titled('fix the build'));

// an iPad's width (D190 B3), told as the app tells it: the list beside the open conversation, the places atop it
await page.setViewportSize({ width: 1024, height: 1366 });
await page.evaluate(() => window.xbn.width('regular'));
await page.evaluate(() => { location.hash = 'c=1'; });
ok('iPad: a link opens the conversation', await titled('plan the quarter'), await topTitle());
ok('…beside the list', await shown('.split-a xb-row:has-text("fix the build")') && await shown('.split-b xb-steps:has-text("Looked up open invoices")'));
ok('…the places as chips atop the list', await shown('.split-a button:has-text("Automations")') && !(await view.locator('.tabbar').count()));
ok('…its row selected', await shown('.split-a xb-row:has-text("plan the quarter") .row-check'));
ok('no page errors', errors.length === 0, errors.join(' | '));
ok('no runtime errors', (await page.evaluate(() => window.xbnPreview.errors)).length === 0, JSON.stringify(await page.evaluate(() => window.xbnPreview.errors)));
const diags = await page.evaluate(() => window.xbnPreview.diagnostics.filter((d) => d.level !== 'info'));
ok('no diagnostics', diags.length === 0, JSON.stringify(diags));

// the reasoning effort (D249): an Effort picker beside Model in the composer's own row — Default named
// after the model's own, Off where it can be turned off, the model's levels; a pick is the conversation's
await page.evaluate(() => { localStorage.setItem('effort-check', '1'); location.hash = 'c=1'; });
await page.reload();
await page.waitForFunction(() => window.xbnPreview && window.xbnPreview.ready);
await helpers();
ok('a conversation on a thinking model opens', await titled('plan the quarter'), await topTitle());
const effort = view.locator('select[aria-label="Effort"]');
ok('Effort beside Model', await effort.first().waitFor({ state: 'attached', timeout: 5000 }).then(() => true, () => false)
  && await view.locator('select[aria-label="Model"]').count().then((n) => n > 0));
const levels = await effort.first().locator('option').allTextContents();
ok('its choices: Default (High), Off, then the model\'s levels', JSON.stringify(levels.map((t) => t.trim())) === JSON.stringify(['Default (High)', 'Off', 'Low', 'High', 'Max']), JSON.stringify(levels));
await effort.first().selectOption({ label: 'Max' });
ok('a pick is the conversation\'s from its next turn', await page.waitForFunction(() => window.__calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/runs/1')
  && JSON.parse(c.body).effort === 'max')).then(() => true, () => false));
const effortValue = () => page.evaluate(() => {
  const find = (n) => (n && n.t === 'picker' && n.p && n.p.label === 'Effort' ? n : (n && n.c || []).map(find).find(Boolean));
  return (find(window.xbnPreview.tree().root) || { p: {} }).p.value;
});
ok('…and the picker follows', await page.waitForFunction(() => {
  const find = (n) => (n && n.t === 'picker' && n.p && n.p.label === 'Effort' ? n : (n && n.c || []).map(find).find(Boolean));
  return (find(window.xbnPreview.tree().root) || { p: {} }).p.value === 'max';
}, null, { timeout: 5000 }).then(() => true, () => false), String(await effortValue()));
ok('no page errors after it', errors.length === 0, errors.join(' | '));
await page.evaluate(() => localStorage.removeItem('effort-check'));
await browser.close();
done('native');
