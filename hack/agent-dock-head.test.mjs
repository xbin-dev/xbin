// hack/agent-dock-head.test.mjs — the one row at the top of the workspace
// agent's dock (D412, D414), run by `make js-test`: what the chrome and the
// agent's page say to each other about it, read strictly on both sides
// (web/agent-page-words.js, builtin-templates/agent/ws/dock.js), what the
// page's controls say (ws/head-words.js), and that nothing of the old head
// is left. The row itself, at every width: hack/ui-harness/passes/dockhead.js.
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';

registerHooks({ resolve: (s, c, n) => (s.startsWith('/vendor/') ? { url: new URL(`../web/${s.slice(8)}`, import.meta.url).href, shortCircuit: true } : n(s, c)) });
const chrome = await import('../web/agent-page-words.js');
const page = await import('../builtin-templates/agent/ws/dock.js');
const H = await import('../builtin-templates/agent/ws/head-words.js');
const W = await import('../builtin-templates/agent/ws/words.js');
const START = await import('../web/agent-start-words.js');
const src = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8');

test('xbin:agent-chrome: whole px, said by the chrome, read strictly by the page', () => {
  assert.deepEqual(chrome.chromeMessage(32, 126.4), { type: 'xbin:agent-chrome', left: 32, right: 127 });
  assert.deepEqual(chrome.chromeMessage(-4, 99999), { type: 'xbin:agent-chrome', left: 0, right: chrome.ROOM_MAX });
  assert.deepEqual(page.chromeOf(chrome.chromeMessage(32, 126.4)), { left: 32, right: 127 }, 'what one says the other reads');
  assert.deepEqual(page.chromeOf(chrome.chromeMessage(-4, 99999)), { left: 0, right: chrome.ROOM_MAX });
  for (const bad of [null, 'x', {}, { type: 'xbin:agent-chrome' }, { type: 'xbin:agent-chrome', left: 1 }, { type: 'xbin:agent-chrome', left: '32', right: 100 }, { type: 'xbin:agent-chrome', left: 1.5, right: 100 },
    { type: 'xbin:agent-chrome', left: -1, right: 100 }, { type: 'xbin:agent-chrome', left: 1, right: 1201 }, { type: 'xbin:agent-chrome', left: NaN, right: 1 }, { type: 'xbin:agent-chrome', left: 1, right: Infinity }]) assert.equal(page.chromeOf(bad), null, JSON.stringify(bad));
  // …and the page never says it to the chrome: a message of that name from the page is nothing
  assert.equal(chrome.pageMessage({ type: 'xbin:agent-chrome', left: 1, right: 1 }), null);
  // before it was told: a safe room, and the stylesheet's own fallbacks are the same numbers
  const css = src('builtin-templates/agent/ws/css.js');
  assert.ok(css.includes(`var(--wsp-right, ${page.ROOM.right}px)`) && css.includes(`var(--wsp-left, ${page.ROOM.left}px)`));
  const set = {};
  page.makeRoom({ left: 32, right: 127 }, { documentElement: { style: { setProperty: (k, v) => { set[k] = v; } } } });
  assert.deepEqual(set, { '--wsp-left': '32px', '--wsp-right': '127px' });
  page.makeRoom(null, { documentElement: { style: { setProperty: () => assert.fail('nothing said, nothing moved') } } });
});

test('xbin:agent-show: ⋯ asks the page for its notebook and what it can do, and for nothing else', () => {
  for (const v of chrome.SHOWS) assert.equal(page.showOf(chrome.showMessage(v)), v);
  assert.deepEqual([...chrome.SHOWS], ['notebook', 'can']);
  for (const v of ['chat', 'scope', '', undefined, 'approvals']) { assert.equal(chrome.showMessage(v), null); assert.equal(page.showOf({ type: 'xbin:agent-show', view: v }), ''); }
  assert.equal(chrome.pageMessage({ type: 'xbin:agent-show', view: 'notebook' }), null);
});

test('xbin:agent-open-docs: a page of xbin\'s docs and its section — no other address', () => {
  for (const href of [...Object.values(H.DOCS), '/docs/protocol/delegation.md', '/docs/workspace-agent.md']) {
    assert.deepEqual(page.docsMessage(href), { type: 'xbin:agent-open-docs', href });
    assert.deepEqual(chrome.pageMessage(page.docsMessage(href)), { type: 'docs', href });
  }
  for (const href of ['https://evil.example/docs/x.md', '//evil.example/docs/x.md', '/docs/../api/xbin/x.md', '/docs/x.md?to=1', '/docs/x.html', '/docs/x.md#a"b', 'javascript:alert(1)', '/docs/', '/xbin/agent', '\\docs\\x.md', '/docs/x.md\n', 7, null]) {
    assert.equal(page.docsMessage(href), null, String(href));
    assert.equal(chrome.pageMessage({ type: 'xbin:agent-open-docs', href }), null, String(href));
  }
});

test('listen: the room and the view, from the framing window alone; what came before it listened is kept', () => {
  const parent = {}, hs = [];
  const win = { parent, addEventListener: (t, h) => hs.push(h), removeEventListener: () => {}, wsEarlyChrome: chrome.chromeMessage(32, 200) };
  const got = [];
  page.listen(() => got.push('context'), win, null, null, null, { onChrome: (r) => got.push([r.left, r.right]), onShow: (v) => got.push(v) });
  assert.deepEqual(got, [[32, 200]]);
  hs[0]({ source: {}, data: chrome.chromeMessage(1, 1) });
  hs[0]({ source: parent, data: chrome.chromeMessage(32, 127) });
  hs[0]({ source: parent, data: chrome.showMessage('notebook') });
  assert.deepEqual(got, [[32, 200], [32, 127], 'notebook']);
  // boot.js keeps the chrome's word until then
  assert.match(src('builtin-templates/agent/boot.js'), /'xbin:agent-chrome'\) globalThis\.wsEarlyChrome = e\.data/);
});

test('the scope: how many, a mark for what is left out, the rest in the tip', () => {
  const s = H.scopeSaid({ tiles: 95, orgs: 3, notConnected: 6, hidden: 4, blocked: 2, noAccess: 0 });
  assert.deepEqual([s.n, s.mark, s.title, s.tip, s.label], [95, true, '95 tiles in 3 orgs', '2 blocked, 4 hidden by you', 'Scope: 95 tiles in 3 orgs connected, 6 not connected']);
  const none = H.scopeSaid({ tiles: 1, orgs: 0 });
  assert.deepEqual([none.mark, none.title, none.label], [false, '1 tile', 'Scope: 1 tile connected']);
  assert.deepEqual(H.scopeSaid(null).n, 0);
  assert.deepEqual(H.reachFacts({ web: { state: 'asks' }, mcp: { state: 'on', listed: 2 } }).map((x) => `${x.name}: ${x.value}`), ['Web: asks you each time', 'MCP tools: on, 2 outside servers']);
  assert.deepEqual(H.reachFacts({ web: { state: 'off' } }), []);
  assert.deepEqual(H.reachFacts(null), []);
});

test('the model: its short name, the whole reference and what private means on demand', () => {
  const ref = 'default/deepseek/deepseek-v4.1-flash-1214';
  const m = H.modelSaid(ref, [{ id: ref }, { id: 'local/llama' }], true);
  assert.deepEqual([m.name, m.title, m.private, m.label], ['deepseek-v4.1-flash', ref, true, 'Model: deepseek-v4.1-flash, private']);
  assert.equal(H.modelSaid(ref, [{ id: ref }, { id: 'default/deepseek/deepseek-v4.1-flash-0901' }]).name, 'deepseek-v4.1-flash-1214', 'two that would read the same keep what tells them apart');
  assert.equal(H.modelSaid('').name, 'No model');
});

test('the context: figures and values, never a sentence; what isn\'t known is a state', () => {
  const c = H.contextSaid({ tokens: 984576, window: 1048576, windowFrom: 'listed', setting: 1000000, inUse: 16200, overheadTokens: 12100 });
  assert.equal(c.tip, '16k / 985k');
  assert.deepEqual([c.gauge.used, c.gauge.of, c.gauge.marks, c.state], [16200, 984576, [{ at: 12100, label: 'Your agent’s instructions and tools: 12k' }], '']);
  assert.deepEqual(c.rows.map((r) => `${r.name} ${r.value}`), ['Instructions and tools 12k', 'Conversation 4.1k', 'Window 1.05M']);
  // the workspace's own limit is a row where it is what ends the bar
  const lim = H.contextSaid({ tokens: 200000, window: 1048576, windowFrom: 'admin', setting: 200000, inUse: 1000 });
  assert.deepEqual(lim.rows.map((r) => `${r.name} ${r.value}`), ['Window 1.05M', 'Workspace limit 200k']);
  assert.equal(lim.rows[0].tip, 'Set by an admin.');
  const unknown = H.contextSaid({ tokens: 0, window: 0, windowFrom: 'unknown', known: false, inUse: 40100 });
  assert.deepEqual([unknown.gauge.of, unknown.tip, unknown.state, unknown.rows[0].value], [0, '40k', 'unknown', 'not known yet']);
  const assumed = H.contextSaid({ tokens: 55000, window: 0, windowFrom: 'assumed', assumed: true, inUse: 31000 });
  assert.deepEqual([assumed.gauge.of, assumed.state, assumed.rows[0].value], [55000, 'assumed', 'not listed']);
  assert.equal(H.contextSaid({ tokens: 198144, window: 262144 }), null, 'a backend that doesn\'t say what is in use: no control');
  assert.equal(H.contextSaid(null), null);
});

test('tips: at most two short sentences, and the docs behind them are the workspace agent\'s', () => {
  for (const [k, t] of Object.entries(H.TIPS)) {
    assert.ok((t.match(/[.](\s|$)/g) || []).length <= 2, `${k}: ${t}`);
    assert.ok(!/[·—!]/.test(t), `${k}: no middot, no aside, no exclamation`);
  }
  const md = src('docs/workspace-agent.md');
  for (const d of [...Object.values(H.DOCS), START.APPROVALS_DOC]) {
    const m = /^\/docs\/workspace-agent\.md#([a-z]+)$/.exec(d);
    assert.ok(m && md.includes(`<a id="${m[1]}"></a>`), `${d} is a place in the docs`);
  }
  for (const t of [START.PENDING_TIP, START.STANDING_TIP]) assert.ok((t.match(/[.](\s|$)/g) || []).length <= 2, t);
});

test('nothing of the old head is left: one ⋯, Diagnose once, no Pause, no title= on the page', () => {
  const ws = readdirSync(new URL('../builtin-templates/agent/ws/', import.meta.url)).filter((f) => f.endsWith('.js')).map((f) => [f, src(`builtin-templates/agent/ws/${f}`)]);
  for (const [f, s] of ws) {
    assert.ok(!/['"`]ellipsis['"`]|wsp-menu/.test(s), `${f}: the page has no ⋯`);
    assert.ok(!/<[a-z-]+[^>]*\stitle=/.test(s), `${f}: a tip, not a title`);
  }
  assert.doesNotMatch(src('builtin-templates/agent/ws/panels.js'), /[Dd]iagnose/, 'the session list has none');
  for (const f of ['web/bx-agent-dock.js', 'web/agent-dock-head.js']) assert.ok(!/data-pause|>Pause<|setPaused\(true/.test(src(f)), `${f}: no Pause`);
  assert.equal([...src('web/agent-dock-head.js').matchAll(/name="ellipsis"/g)].length, 1);
  assert.match(src('web/bx-agent-panels.js'), /setPaused\(false\)/, 'what is paused can be resumed');
  // the list of approvals is called Approvals wherever something names it
  for (const [f, s] of [...ws, ['agent-start-words.js', src('web/agent-start-words.js')], ['bx-agent-panels.js', src('web/bx-agent-panels.js')], ['bx-agent-dock.js', src('web/bx-agent-dock.js')]]) assert.ok(!/Waiting for you\b(?!r)/.test(s), f);
  assert.equal(W.W.retryMarker, 'Try again in Approvals');
});
