// hack/agent-template-native-why.test.mjs — the agent template's native
// views: "Why?" on an agent message (D355, D356; native/why.js, model/why.js)
// — the item in a message's ⋯, the screen it pushes (the question, the
// model the offer names first and its budget before starting, the working
// mark and Stop, the claims with their verified quotes), the refusals, and
// the words held to the web debugger's. Run through hack/xbn/node.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { runNative } from './xbn/node.mjs';
import { PHONE, FULL as FULLCAPS, OLD } from './agent-template-native-caps.mjs';
import * as W from '../builtin-templates/agent/model/why.js';
import { tok as webTok } from '../web/trace/words.js';
import { marked } from '../web/vendor/marked.esm.js';
import { CONVERSATION, SESSIONS, FULL, EMPTY, CARDS, fresh, now as WSNOW } from '../builtin-templates/agent/test/ws-stub.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 11, 17, 12);
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };

function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const topScreen = (tree) => { const nav = find(tree, { t: 'nav' }); return nav.c[nav.c.length - 1]; };
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));

async function run(seed, steps, { caps = PHONE } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed }, steps, state: { hash: 'c=9' } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}

const msg = (id, role, content, extra = {}) => ({ id, runId: 9, seq: id, role, content, created: Math.floor(NOW / 1000) - 600 + id, ...extra });
const HEAD = { id: '9', kind: 'conversation', source: 'agtt', truth: 'exact', caps: { findings: false, analyse: true, watch: true, exact: true }, totals: { calls: 3 } };
const OFFER = { models: ['gpt-small', 'gpt-big'], model: 'gpt-conv', overview: { calls: 12, tokens: 480000, windows: 0 }, why: { calls: 6, tokens: 120000, windows: 0 }, running: 0, perPerson: 2, perTrajectory: 1, kept: 20 };
const DONE = { id: 'a1', kind: 'why', status: 'done', target: { msg: '2' }, question: 'Why did the agent write this here?', model: 'gpt-small', by: 'admin', at: 1, ms: 900, cost: null, run: '31', error: '',
  answer: { claims: [
    { text: 'The person asked for a plan first.', supported: true, cites: [{ part: 'ab', start: 0, end: 7, quote: 'plan it', ok: true }, { part: 'cd', start: 0, end: 3, quote: 'nowhere', ok: false, why: 'the quote occurs nowhere in the part' }] },
    { text: 'It guessed the deadline.', supported: false, cites: [{ part: 'ef', start: 0, end: 4, quote: 'Friday', ok: false }] },
  ] }, rounds: 1, rejected: [] };

const seed = (routes) => ({ me: ME, runs: [{ id: 9, title: 'ledger', status: 'idle' }],
  views: { 9: { access: 'owner', run: { id: 9, rootId: 9, parentId: 0, title: 'ledger', status: 'idle' },
    messages: [msg(1, 'user', 'plan it'), msg(2, 'assistant', 'Here is the **plan**: three steps by Friday.')] } }, routes });
const WHY_ITEM = { t: 'button', p: { label: 'Why?' }, in: { t: 'message', p: { role: 'assistant' } } };

test('Why? on an agent message: the item in its ⋯, the offer said before starting, then progress with Stop, then the claims', async () => {
  const r = await run(seed([
    ['GET', '/runs/9/trace/head$', HEAD],
    ['GET', '/runs/9/trace/analyses\\?', { from: 0, next: null, items: [], offer: OFFER }],
    ['POST', '/runs/9/trace/analyses$', { id: 'a1', status: 'queued', budget: { calls: 6, tokens: 120000, windows: 0 } }],
    ['GET', '/runs/9/trace/analyses/a1$', { ...DONE, status: 'running', answer: null, progress: 'reading call 2', used: { calls: 2, tokens: 30500, windows: 0 } }],
  ]), [
    { snapshot: 'chat' },
    { tap: WHY_ITEM },
    { wait: 50 },
    { snapshot: 'offer' },
    { tap: { t: 'button', p: { label: 'Ask' } } },
    { wait: 1600 },
    { snapshot: 'asking' },
    { call: ['route', 'GET', '/runs/9/trace/analyses/a1$', DONE] },
    { wait: 1600 },
    { snapshot: 'done' },
  ]);
  // only the agent's message carries it; the person's does not
  assert.ok(find(r.snapshots.chat, WHY_ITEM), 'the agent message offers Why?');
  assert.equal(find(r.snapshots.chat, { t: 'button', p: { label: 'Why?' }, in: { t: 'message', p: { role: 'user' } } }), null);
  assert.equal(find(r.snapshots.chat, WHY_ITEM).p.icon, 'question');

  const offer = topScreen(r.snapshots.offer);
  assert.equal(offer.p.title, 'Why?');
  assert.equal(find(offer, { t: 'text', p: { style: 'footnote', tone: 'muted' } }).p.text, 'Here is the **plan**: three steps by Friday.', 'what it is about');
  assert.equal(find(offer, { t: 'field' }).p.value, 'Why did the agent write this here?');
  assert.equal(find(offer, { t: 'text', p: { mono: true } }).p.text, 'Model: gpt-small', 'the model the offer names first');
  assert.ok(all(offer, { t: 'text' }).some((n) => n.p.text === 'Asking why: up to 6 model calls and 120k prompt tokens. On your quota.'), 'the budget, before starting');
  assert.equal(find(offer, { t: 'button', p: { label: 'Ask' } }).p.role, 'primary');

  const post = called(r, 'POST', /\/api\/apps\/agent\/runs\/9\/trace\/analyses$/);
  assert.equal(post.length, 1);
  assert.deepEqual(JSON.parse(post[0].body), { kind: 'why', target: { msg: '2' }, question: 'Why did the agent write this here?', model: 'gpt-small' });

  const asking = topScreen(r.snapshots.asking);
  const card = find(asking, { t: 'card' });
  assert.equal(card.p.live, 'work', 'the one working mark');
  assert.equal(find(card, { t: 'text' }).p.text, 'Asking: reading call 2, 2 of 6 calls, 31k tokens');
  assert.equal(find(card, { t: 'button', p: { label: 'Stop' } }).p.role, 'destructive');
  assert.equal(find(asking, { t: 'field' }), null, 'no second question while one runs');

  const done = topScreen(r.snapshots.done);
  assert.equal(find(done, { t: 'card' }), null, 'the mark goes when it ends');
  const secs = all(done, { t: 'section' }).filter((s) => all(s, { t: 'text', p: { selectable: true } }).length);
  assert.equal(secs.length, 2, 'a section per claim');
  assert.equal(secs[0].p.title, 'The answer');
  const quote = JSON.stringify(find(secs[0], { t: 'markdown' }).p.tokens || find(secs[0], { t: 'markdown' }).p.source);
  assert.ok(quote.includes('blockquote') && quote.includes('plan it'), `the verified citation, quoted: ${quote}`);
  // every citation, each marked: verified, or not supported (the web debugger's citeView)
  assert.deepEqual(all(secs[0], { t: 'text', p: { style: 'caption' } }).map((n) => [n.p.text, n.p.tone]), [['verified', 'muted'], ['not supported by the request', 'danger']]);
  assert.equal(find(secs[0], { t: 'badge' }), null, 'a claim with a verified citation is supported');
  assert.equal(find(secs[1], { t: 'badge' }).p.text, 'not supported by the request');
});

test('Why? on an iPad\'s split and on an app from before the live mark (a moving status line, no button size)', async () => {
  for (const [caps, mark] of [[FULLCAPS, 'card'], [OLD, 'activity']]) {
    const r = await run(seed([
      ['GET', '/runs/9/trace/head$', HEAD],
      ['GET', '/runs/9/trace/analyses\\?', { from: 0, next: null, items: [], offer: OFFER }],
      ['POST', '/runs/9/trace/analyses$', { id: 'a1', status: 'queued' }],
      ['GET', '/runs/9/trace/analyses/a1$', { ...DONE, status: 'running', answer: null, progress: 'reading' }],
    ]), [{ tap: WHY_ITEM }, { wait: 50 }, { tap: { t: 'button', p: { label: 'Ask' } } }, { wait: 1600 }], { caps });
    const s = find(r.tree, { t: 'screen', p: { title: 'Why?' } });
    assert.ok(s, 'the screen is up');
    const live = find(s, { t: mark });
    assert.ok(live, `the working line as a ${mark}`);
    assert.equal(live.p.live, mark === 'card' ? 'work' : true);
    assert.equal(find(s, { t: 'button', p: { label: 'Stop' } }).p.size, mark === 'card' ? 's' : undefined);
  }
});

test('Diagnose context on a wide screen: the debugger\'s canvas has the whole width, the list comes back after', async () => {
  const r = await run(seed([]), [
    { snapshot: 'before' },
    { tap: { t: 'button', p: { label: 'Diagnose context' } } },
    { wait: 50 },
    { snapshot: 'debugger' },
    // the sidebar's button asks for the list: the debugger goes (the way back where nothing is under it to go Back to)
    { event: [{ t: 'split' }, 'columns', { value: 'all' }] },
    { wait: 50 },
    { snapshot: 'after' },
  ], { caps: { ...FULLCAPS, width: 'regular' } });
  const split = (t) => find(t, { t: 'split' });
  assert.notEqual(split(r.snapshots.before).p.columns, 'detail', 'the list beside the conversation');
  assert.ok(find(r.snapshots.debugger, { t: 'canvas' }), 'the debugger\'s canvas');
  assert.equal(split(r.snapshots.debugger).p.columns, 'detail', 'the detail alone while the debugger is on top');
  assert.equal(find(r.snapshots.after, { t: 'canvas' }), null, 'the list asked for: the debugger left');
  assert.equal(split(r.snapshots.after).p.columns, 'all', 'the list beside again');
  assert.ok(find(r.snapshots.after, { t: 'composer' }), 'the conversation under it is still there');
});

test('Why?: Stop asks the analysis to stop; a stopped one says so in the web\'s words', async () => {
  const r = await run(seed([
    ['GET', '/runs/9/trace/head$', HEAD],
    ['GET', '/runs/9/trace/analyses\\?', { from: 0, next: null, items: [{ ...DONE, status: 'running', answer: null, progress: 'starting' }], offer: OFFER }],
    ['GET', '/runs/9/trace/analyses/a1$', { ...DONE, status: 'running', answer: null, progress: 'reading' }],
    ['POST', '/runs/9/trace/analyses/a1/stop$', { ...DONE, status: 'stopped', answer: null }],
  ]), [
    { tap: WHY_ITEM },
    { wait: 50 },
    { snapshot: 'following' },
    { tap: { t: 'button', p: { label: 'Stop' } } },
    { call: ['route', 'GET', '/runs/9/trace/analyses/a1$', { ...DONE, status: 'stopped', answer: null, error: 'stopped by admin' }] },
    { wait: 1600 },
    { snapshot: 'stopped' },
  ]);
  assert.equal(find(topScreen(r.snapshots.following), { t: 'card' }).p.live, 'work', 'one asked before about this message is followed, not asked again');
  assert.equal(called(r, 'POST', /\/runs\/9\/trace\/analyses$/).length, 0);
  assert.equal(called(r, 'POST', /\/runs\/9\/trace\/analyses\/a1\/stop$/).length, 1);
  const s = topScreen(r.snapshots.stopped);
  assert.equal(find(s, { t: 'notice' }).p.text, 'The answer was stopped: stopped by admin');
  assert.ok(find(s, { t: 'field' }), 'it can be asked again');
});

test('Why?: refusals in their own words — a reader who may not start one, a source that serves none, a backend from before', async () => {
  const cases = [
    [[['GET', '/runs/9/trace/head$', { ...HEAD, caps: { analyse: false } }], ['GET', '/runs/9/trace/analyses\\?', { from: 0, next: null, items: [] }]], W.REFUSED.forbidden],
    [[['GET', '/runs/9/trace/head$', HEAD], ['GET', '/runs/9/trace/analyses\\?', { code: 'unsupported', error: 'no analyst' }, 400]], 'Analyses are not served for this trajectory: no analyst'],
    [[['GET', '/runs/9/trace/head$', { error: 'not found' }, 404]], W.WHY_WORDS.predates],
  ];
  for (const [routes, words] of cases) {
    const r = await run(seed(routes), [{ tap: WHY_ITEM }, { wait: 50 }]);
    const s = topScreen(r.tree);
    assert.ok(all(s, { t: 'text' }).some((n) => n.p.text === words), words);
    assert.equal(find(s, { t: 'button', p: { label: 'Ask' } }), null, 'nothing to start');
  }
});

test('Why? in the workspace agent\'s native view: the agent\'s message carries it and it pushes the screen over the conversation', async () => {
  const caps = { ...PHONE, features: [...(PHONE.features || []), 'agent'] };
  const r = await runNative({ caps, entry: TPL + 'native.js', steps: [{ wait: 300 }, { tap: WHY_ITEM }, { wait: 50 }],
    data: { now: WSNOW, self: 'xbin/wsagent', setup: TPL + 'test/ws-native-stub.mjs',
      seed: { sessions: fresh(SESSIONS), full: fresh(FULL), empty: fresh(EMPTY), cards: { 1: fresh(CARDS) }, views: { 1: fresh(CONVERSATION) } } } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  const calls = (r.extra && r.extra.calls) || [];
  assert.ok(calls.some((c) => c.method === 'GET' && /\/api\/xbin\/wsagent\/runs\/1\/trace\/head$/.test(c.url)), 'it reads its own conversation\'s head');
  const nav = find(r.tree, { t: 'nav' });
  assert.equal(nav.c[nav.c.length - 1].p.title, 'Why?');
});

test('Why? in the workspace agent\'s native view: Ask on its pushed screen starts the analysis on the agent\'s own route', async () => {
  // (the app drew this screen without the tree's context on a stack nested in its own and the tap went nowhere —
  // the renderer's NavView carries it now; this holds the view's half: the tap starts it)
  const caps = { ...PHONE, features: [...(PHONE.features || []), 'agent'] };
  const r = await runNative({ caps, entry: TPL + 'native.js',
    steps: [{ wait: 300 }, { tap: WHY_ITEM }, { wait: 300 }, { tap: { t: 'button', p: { label: 'Ask' } } }, { wait: 300 }],
    data: { now: WSNOW, self: 'xbin/wsagent', setup: new URL('./agent-template-ws-why-stub.mjs', import.meta.url).pathname,
      seed: { sessions: fresh(SESSIONS), full: fresh(FULL), empty: fresh(EMPTY), cards: { 1: fresh(CARDS) }, views: { 1: fresh(CONVERSATION) } } } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  const post = ((r.extra && r.extra.calls) || []).filter((c) => c.method === 'POST' && /\/api\/xbin\/wsagent\/runs\/1\/trace\/analyses$/.test(c.url));
  assert.equal(post.length, 1, 'one start, on the workspace agent\'s own route');
  const body = JSON.parse(post[0].body);
  assert.equal(body.kind, 'why');
  assert.equal(body.model, 'fake/fake-chat', 'the conversation\'s one model');
  assert.equal(body.question, 'Why did the agent write this here?');
});

test('the workspace agent\'s view tells the app the conversation on screen again while the app does not take it (the shield\'s Diagnose context)', async () => {
  const caps = { ...PHONE, features: [...(PHONE.features || []), 'agent'] };
  const seed = () => ({ sessions: fresh(SESSIONS), full: fresh(FULL), empty: fresh(EMPTY), cards: { 1: fresh(CARDS) }, views: { 1: fresh(CONVERSATION) } });
  const waits = async (calls, more = []) => {
    const r = await runNative({ caps, entry: TPL + 'native.js', steps: [{ wait: 300 }, { wait: 2500 }, ...more],
      data: { now: WSNOW, self: 'xbin/wsagent', setup: TPL + 'test/ws-native-stub.mjs', seed: seed(), ...(calls ? { calls } : {}) } });
    assert.equal(r.fatal, null);
    return r.messages.filter((m) => m.op === 'call' && m.what === 'agent' && m.args.msg.type === 'xbin:agent-waits').map((m) => m.args.msg.run);
  };
  assert.deepEqual(await waits({ agent: true }), [1], 'taken: told once');
  assert.deepEqual(await waits({ agent: false }), [1, 1, 1], 'not shown (the chrome not ready yet): told again each second');
  // a kept-warm runtime shown again in a new sheet: its screen's appear tells the new chrome
  assert.deepEqual(await waits({ agent: true }, [{ event: [{ t: 'screen', p: { title: 'Main' } }, 'appear', {}] }, { wait: 50 }]), [1, 1], 'told again when the screen appears');
});

test('Why?\'s words: the web debugger\'s numbers and budget, a verbatim quote, the request', () => {
  for (const v of [0, 999, 1000, 1234, 9999, 10000, 120000, 999999, 1e6, 1234567, 9999999, 12345678, -1, null]) assert.equal(W.tok(v), webTok(v), `tok(${v})`);
  assert.equal(W.budgetWords({ calls: 6, tokens: 120000, windows: 3 }), 'up to 6 model calls and 120k prompt tokens, 3 windows read side by side');
  assert.equal(W.usedWords({ calls: 2, tokens: 1234 }, { calls: 6 }), '2 of 6 calls, 1.2k tokens');
  assert.equal(W.pickModel({ models: [], model: 'conv' }), 'conv');
  assert.equal(W.quoteMd('  1. **x** <b>&amp;\n# h'), '> 1\\. \\*\\*x\\*\\* \\<b\\>\\&amp\\;\n> \\# h');
  // …which the runtime's lexer (the vendored marked) reads back as one block quote of the words as they are
  for (const q of ['plan it', '  1. **x** <b>&amp; `c` [l](u)\n# h\n- item', 'a_b_c ~~s~~ | t |']) {
    const toks = marked.lexer(W.quoteMd(q));
    assert.equal(toks.length, 1);
    assert.equal(toks[0].type, 'blockquote', q);
    const words = (t) => (t.tokens ? t.tokens.map(words).join('') : t.type === 'br' ? '\n' : t.type === 'space' ? '' : t.text || '');
    assert.equal(words(toks[0]).replace(/\n+/g, '\n'), q.split('\n').map((l) => l.replace(/^[ \t]+/, '')).join('\n'), q);
  }
  assert.deepEqual(W.whyRequest({ question: '  why?  ', model: '', msg: '7' }), { kind: 'why', target: { msg: '7' }, question: 'why?' });
  assert.equal(W.msgIdOf({ id: 'm42' }), '42');
  assert.equal(W.msgIdOf({ id: 'draft-text' }), '');
  assert.deepEqual(W.claimsOf({ answer: { claims: [{ text: 'a', cites: [{ quote: 'q', ok: true, fixed: true }] }, { text: 'b', cites: [] }] } }),
    [{ text: 'a', supported: true, cites: [{ quote: 'q', ok: true, mark: 'verified, moved' }] }, { text: 'b', supported: false, cites: [] }]);
  assert.equal(W.refusedWords('unsupported', ''), 'Analyses are not served for this trajectory.');
  assert.equal(W.refusedWords('forbidden', ''), W.REFUSED.forbidden);
  assert.equal(W.refusedWords('too_large', 'two run already'), 'two run already');
  // the web debugger's words, held here for the template's view and for the app (TraceSheet.swift): its analyses view
  // keeps them private, so its source is read
  const web = readFileSync(new URL('../web/trace/views/analyses.js', import.meta.url), 'utf8').replace(/\\'/g, "'");
  const swift = readFileSync(new URL('../native/ios/Packages/XbinCore/Sources/XbinCore/Client/TraceSheet.swift', import.meta.url), 'utf8');
  const xbindNo = 'An analysis can\'t be started here now: this workspace runs one on its LLM connector, with xbin Agent, and one of them isn\'t available to you.';
  for (const w of [W.REFUSED.unsupported, W.REFUSED.forbidden, W.WHY_WORDS.noRequests, W.WHY_WORDS.notSupported, W.WHY_WORDS.rejected, 'verified, moved', xbindNo]) {
    assert.ok(web.includes(w), `the web says: ${w}`);
    assert.ok(swift.includes(`"${w}"`), `the app says: ${w}`);
  }
});
