// hack/agent-template-ws-page.test.mjs — the pure parts of the workspace
// agent's page (builtin-templates/agent/ws/; D235), run by `make js-test`:
// the message contract with xbin's chrome (ws/dock.js), the words and
// readings of the backend's shapes (ws/words.js), the scope panel's model
// (ws/scope-model.js), where the agent's cards sit in its transcript
// (ws/place.js), boot.js's choice of page — and that what the page reads
// is what the backend writes: every field it reads is a JSON name in the
// backend's workspace routes, and every refusal it recognises is a phrase
// the backend says. The page itself is driven in a browser:
// builtin-templates/agent/test/ws-page.mjs, ws-scope.mjs, ws-states.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';

const T = new URL('../builtin-templates/agent/', import.meta.url);
const dock = await import(new URL('ws/dock.js', T));
const W = await import(new URL('ws/words.js', T));
const SM = await import(new URL('ws/scope-model.js', T));
const { compose, askBlock, UPDATES, host } = await import(new URL('ws/place.js', T));
const { pageMode, NEEDS, sealedSelf } = await import(new URL('boot.js', T));
const { modeDelay } = await import(new URL('model/mode.js', T));
const L = await import(new URL('ws/loading.js', T));
const src = (f) => readFileSync(new URL(f, T), 'utf8');
const backend = readdirSync(new URL('_backend/', T)).filter((f) => /^ws_.*\.go$/.test(f) && !f.endsWith('_test.go')).map((f) => src('_backend/' + f)).join('\n')
  + src('_backend/coord_workspace.go') + src('_backend/inbox.go') // inbox.go: the message route's `context`
  + src('_backend/compact.go') // compact.go: a compaction step's reason and idleMs (D317)
  + src('_backend/view_page.go'); // view_page.go: a page's summaries with compacted=1 (D322)

// ---- the contract with the chrome --------------------------------------------------------------

test('dock: the messages out carry ids only, and only ids that are ids', () => {
  assert.deepEqual(dock.openRequest('rq-12'), { type: 'xbin:agent-open-request', id: 'rq-12' });
  assert.deepEqual(dock.openChangeset('cs_1'), { type: 'xbin:agent-open-changeset', id: 'cs_1' });
  assert.deepEqual(dock.openSession('ts-7', '/sales/orders/'), { type: 'xbin:open-session', session: 'ts-7', tile: 'sales/orders' });
  assert.deepEqual(dock.openSession('new', 'sales/orders', 'change line 40'), { type: 'xbin:open-session', session: 'new', tile: 'sales/orders', draft: 'change line 40' }, 'a redirect: the person\'s words as a draft');
  assert.deepEqual(dock.openSession('ts-7', 'sales/orders', 'x'), { type: 'xbin:open-session', session: 'ts-7', tile: 'sales/orders' }, 'a draft rides only on a new session');
  assert.equal(dock.openSession('new', 'sales/orders', 'y'.repeat(9000)).draft.length, dock.DRAFT_MAX);
  for (const bad of ['', 'a b', '<x>', 'x'.repeat(81), null, 7]) assert.equal(dock.openRequest(bad), null, String(bad));
  assert.equal(dock.openSession('ts 7', 'a/b'), null);
  assert.equal(dock.openSession('ts-7', 'a/../b'), null);
  // a coding agent's sign-in (D230): its id out, and nothing of a sign-in ever in
  assert.deepEqual(dock.openSignin('claude'), { type: 'xbin:agent-open-signin', harness: 'claude' });
  for (const bad of ['', 'Claude Code', '../x', null]) assert.equal(dock.openSignin(bad), null, String(bad));
  assert.deepEqual(Object.values(dock.MSG).sort(), ['xbin:agent-context', 'xbin:agent-conversation', 'xbin:agent-docked', 'xbin:agent-open-changeset', 'xbin:agent-open-request', 'xbin:agent-open-signin', 'xbin:agent-signins', 'xbin:agent-trace', 'xbin:agent-waits', 'xbin:open-session']);
  // the context debugger (D355): a run, or a tile agent's session — a node and a view that are ids, nothing else
  assert.deepEqual(dock.traceMessage({ run: 12, at: 'msg:40', view: 'inspector', title: 'x' }), { type: 'xbin:agent-trace', run: 12, at: 'msg:40', view: 'inspector' });
  assert.deepEqual(dock.traceMessage({ session: 'a1b2', at: '../x', view: 'Graph!' }), { type: 'xbin:agent-trace', session: 'a1b2' });
  for (const bad of [{}, { run: 0 }, { run: '12' }, { session: 'new/x' }, { run: 1.5 }]) assert.equal(dock.traceMessage(bad), null, JSON.stringify(bad));
  assert.deepEqual(dock.waitsMessage({ ids: [], run: 7 }), { type: 'xbin:agent-waits', ids: [], busy: false, draft: false, turn: [], run: 7 }, 'the conversation on screen, for the dock\'s Diagnose context');
});

test('dock: the conversation the chrome names (a notification\'s #c=<id>, D347) is read strictly, from the chrome alone, and kept when it came early', () => {
  assert.equal(dock.conversationOf({ type: 'xbin:agent-conversation', id: '1099511627790' }), 1099511627790);
  assert.equal(dock.conversationOf({ type: 'xbin:agent-conversation', id: 42 }), 42);
  for (const bad of [null, 'x', { type: 'xbin:agent-conversation' }, { type: 'xbin:agent-conversation', id: 'k9' }, { type: 'xbin:agent-conversation', id: '-1' },
    { type: 'xbin:agent-conversation', id: '1234567890123456' }, { type: 'xbin:agent-conversation', id: 1.5 }, { type: 'xbin:agent-context', id: '7' }]) assert.equal(dock.conversationOf(bad), null, JSON.stringify(bad));
  const handlers = [], parent = {}, got = [];
  const win = { parent, wsEarlyConversation: { type: 'xbin:agent-conversation', id: '9' }, addEventListener: (t, h) => handlers.push(h), removeEventListener: () => {} };
  dock.listen((c) => got.push(['context', c]), win, null, null, (id) => got.push(['conversation', id]));
  assert.deepEqual(got, [['conversation', 9]], 'what boot.js kept before the page listened is taken first');
  assert.equal(win.wsEarlyConversation, null, '…once');
  handlers[0]({ source: {}, data: { type: 'xbin:agent-conversation', id: '7' } });
  handlers[0]({ source: parent, data: { type: 'xbin:agent-conversation', id: '7' } });
  assert.deepEqual(got, [['conversation', 9], ['conversation', 7]], 'from the framing window alone, and never read as a context');
});

test('dock: what waits here is told as xbind\'s ids and two booleans; what the chrome shows is read strictly (D302)', () => {
  const A = '0123456789abcdef01234567', B = 'fedcba9876543210fedcba98';
  assert.deepEqual(dock.waitsMessage({ ids: [A, B], busy: true, draft: false }), { type: 'xbin:agent-waits', ids: [A, B], busy: true, draft: false, turn: [] });
  // the ids the turn running now filed (D381): only ids of the message's own, always said (empty: none)
  assert.deepEqual(dock.waitsMessage({ ids: [A, B], busy: true, draft: false, turn: [B, 'rq-1', A.toUpperCase(), 'ffffffffffffffffffffffff'] }).turn, [B]);
  // only xbind's ids (24 hex digits), each once, at most 16; anything but true is false
  assert.deepEqual(dock.waitsMessage({ ids: [A, 'rq-12', 'brief:4', A, 7, null, '../x'], busy: 'yes', draft: 1 }), { type: 'xbin:agent-waits', ids: [A], busy: false, draft: false, turn: [] });
  assert.equal(dock.waitsMessage({ ids: Array.from({ length: 20 }, (_, i) => i.toString(16).padStart(24, '0')) }).ids.length, dock.WAITS_MAX);
  assert.deepEqual(dock.waitsMessage(), { type: 'xbin:agent-waits', ids: [], busy: false, draft: false, turn: [] });
  assert.deepEqual(Object.keys(dock.waitsMessage({ ids: [A], busy: true, draft: true, title: 'x', html: '<b>' })).sort(), ['busy', 'draft', 'ids', 'turn', 'type'], 'nothing else rides on it');
  assert.deepEqual(dock.dockedOf({ type: 'xbin:agent-docked', expanded: true }), { expanded: true, focus: false, instead: false });
  assert.deepEqual(dock.dockedOf({ type: 'xbin:agent-docked', expanded: false, focus: true, text: 'x' }), { expanded: false, focus: true, instead: false });
  // D335: "tell your agent what to do instead" — only with the caret's hand-over, never over an expanded approval
  assert.deepEqual(dock.dockedOf({ type: 'xbin:agent-docked', expanded: false, focus: true, instead: true }), { expanded: false, focus: true, instead: true });
  assert.deepEqual(dock.dockedOf({ type: 'xbin:agent-docked', expanded: false, instead: true }), { expanded: false, focus: false, instead: false });
  assert.deepEqual(dock.dockedOf({ type: 'xbin:agent-docked', expanded: true, focus: true, instead: true }), { expanded: true, focus: true, instead: false });
  assert.deepEqual(dock.dockedOf({ type: 'xbin:agent-docked', expanded: false, focus: true, instead: 'true' }), { expanded: false, focus: true, instead: false });
  for (const bad of [null, 'x', { type: 'xbin:agent-docked' }, { type: 'xbin:agent-docked', expanded: 'true' }, { type: 'xbin:agent-waits', expanded: true }]) assert.equal(dock.dockedOf(bad), null, JSON.stringify(bad));
  // listen: the chrome's word, only from the framing window
  const handlers = [], parent = {}, got = [];
  const win = { parent, addEventListener: (t, h) => handlers.push(h), removeEventListener: () => {} };
  dock.listen(() => got.push('context'), win, null, (d) => got.push(d));
  handlers[0]({ source: {}, data: { type: 'xbin:agent-docked', expanded: true } });
  handlers[0]({ source: parent, data: { type: 'xbin:agent-docked', expanded: true } });
  assert.deepEqual(got, [{ expanded: true, focus: false, instead: false }], 'from the chrome that frames the page alone, and not read as a context');
});

test('dock: a context message read strictly — a tile path or a screen, nothing else', () => {
  assert.deepEqual(dock.contextOf({ type: 'xbin:agent-context', tile: 'sales/orders', name: '<b>x</b>', grant: true }), { tile: 'sales/orders' });
  assert.deepEqual(dock.contextOf({ type: 'xbin:agent-context', screen: ' Sales desk ' }), { screen: 'Sales desk' });
  assert.deepEqual(dock.contextOf({ type: 'xbin:agent-context' }), { none: true });
  assert.deepEqual(dock.contextOf({ type: 'xbin:agent-context', tile: '../etc' }), { none: true });
  assert.equal(dock.contextOf({ type: 'xbin:agent-open-request', id: 'x' }), null);
  assert.equal(dock.contextOf('xbin:agent-context'), null);
});

test('dock: post and listen — out to the framing window, in only from it', () => {
  const sent = [];
  const handlers = [];
  const parent = { postMessage: (m, o) => sent.push([m, o]) };
  const win = { parent, document: { querySelector: () => null }, addEventListener: (t, h) => handlers.push(h), removeEventListener: () => {} };
  assert.equal(dock.post(dock.openRequest('rq-1'), win), true);
  assert.deepEqual(sent, [[{ type: 'xbin:agent-open-request', id: 'rq-1' }, '*']]);
  assert.equal(dock.post(null, win), false);
  const got = [];
  dock.listen((c) => got.push(c), win);
  handlers[0]({ source: {}, data: { type: 'xbin:agent-context', tile: 'evil/x' } });
  handlers[0]({ source: parent, data: { type: 'xbin:agent-context', tile: 'sales/orders' } });
  assert.deepEqual(got, [{ tile: 'sales/orders' }]);
});

// ---- the words ---------------------------------------------------------------------------------

test('a tile agent\'s card: status as glyph and word, Answer only when it waits for the person', () => {
  const t0 = 1_000_000;
  const card = (a) => W.agentCard({ tile: 'sales/orders', harness: 'claude', startedMs: t0, ...a }, t0 + 250_000, () => 'Orders');
  assert.deepEqual([card({ status: 'running' }).word, card({ status: 'running' }).button], ['working 4:10', 'Open']);
  const w = card({ status: 'running', waits: true, waiting: 'may I run the tests?' });
  assert.deepEqual([w.word, w.button, w.line, w.note, w.tone], ['waiting for you', 'Answer', 'Asks: may I run the tests?', 'Only you can answer.', 'warn']);
  // signed out (D267): its person's sign-in, in words — never the backend's marker as what it "asks"
  const so = card({ status: 'idle', waits: true, waiting: 'xbin:sign-in' });
  assert.deepEqual([so.word, so.button, so.note, so.tone], ['waiting for your sign-in', 'Sign in…', 'Only you can sign it in.', 'warn']);
  assert.ok(so.line.startsWith('Claude Code isn’t signed in here.') && !so.line.includes('xbin:sign-in'), so.line);
  assert.equal(card({ status: 'ended', waits: true }).button, 'Open', 'an ended session waits for nobody');
  assert.equal(card({ status: 'idle' }).word, 'finished');
  assert.equal(card({ status: 'failed' }).tone, 'bad');
  assert.equal(card({ status: 'stopped' }).word, 'stopped for the update');
  assert.equal(card({ status: 'lost' }).word, 'couldn’t continue');
  assert.equal(card({ status: 'starting' }).harness, 'Claude Code');
  assert.equal(W.running(3_723_000), '1:02:03');
  // ended by the workspace agent itself (session_end, D321): quiet, with its time — and no longer at work for the strip
  const ended = card({ status: 'ended', endedBy: 'agent', endedMs: t0 });
  assert.deepEqual([ended.word, ended.tone, ended.glyph, ended.waits, ended.live], [`ended by your agent at ${W.clock(t0)}`, '', 'minus', false, false]);
  assert.equal(card({ status: 'ended' }).word, 'finished', 'one that ended by itself, as before');
});

test('live marks (D313): a card says its live state on its host block — at work, waiting for the person, or neither', () => {
  const live = (type, data) => host(type, 'k', data).live || '';
  assert.deepEqual(['starting', 'running', 'idle', 'ended', 'failed', 'stopped', 'lost'].map((status) => live('wsession', { status })), ['agent', 'agent', '', '', '', '', '']);
  assert.equal(live('wsession', { status: 'running', waits: true }), 'needs', 'one that asks waits for the person: not "at work"');
  assert.equal(live('wsession', { status: 'idle', waits: true, waiting: 'xbin:sign-in' }), 'needs');
  assert.equal(live('wsession', { status: 'ended', waits: true }), '', 'an ended session waits for nobody');
  assert.deepEqual(['pending', 'proposed', 'retry', 'used', 'denied', 'expired', 'withdrawn', 'running'].map((state) => live('request', { state, ref: 'r1' })), ['needs', 'needs', 'needs', '', '', '', '', '']);
  assert.deepEqual(['draft', 'asked', 'started', 'denied', 'replaced'].map((state) => live('brief', { state })), ['needs', 'needs', '', '', '']);
  assert.deepEqual([live('redirect', { waits: true }), live('redirect', { waits: false }), live('cant', { waits: true }), live('refusal', {}), live('replies', {})], ['needs', '', 'needs', '', '']);
  assert.ok(!('live' in host('notice', 'k', {})), 'a card with no live state carries no field');
  assert.notEqual(host('wsession', 'k', { status: 'running' }).v, host('wsession', 'k', { status: 'idle' }).v, 'its version moves with it');
});

test('a request\'s card from its fields: waiting with Review… and its expiry; settled — who, how wide, where, what ran; never an Allow', () => {
  const t0 = 10_000_000;
  const r = (q) => W.requestCard({ id: 1, kind: 'call', ref: 'rq-1', tile: 'sales/invoices', method: 'POST', path: '/x', createdMs: t0, expiresMs: t0 + 86_400_000, decidedMs: t0, ...q }, t0 + 120_000, () => 'Invoices');
  const p = r({ state: 'pending' });
  assert.equal(p.button, 'Review…');
  assert.match(p.line, /expires in 23 h 58 min/);
  assert.equal(r({ state: 'pending', expiresMs: t0 + 3_600_000 }).parts[1], 'expires in 58 min', 'the expiry is the field, not 24 h from asking');
  assert.deepEqual(p.parts, ['asked ' + W.clock(t0), 'expires in 23 h 58 min'], 'each fact its own element (D250): no "·"');
  assert.equal(r({ state: 'proposed', kind: 'changeset', title: '5 admin changes proposed' }).button, 'Review…');
  const used = r({ state: 'used', by: 'person', grant: 'once', via: 'app', resultStatus: 200, result: 'POST /x → 200', outcome: 'never drawn' });
  assert.deepEqual([used.head, used.result], ['Allowed once by you', 'POST /x → 200']);
  assert.match(used.line, / · in the app · POST \/x · 200$/);
  assert.equal(r({ state: 'used', grant: 'call' }).head, 'Allowed always, this exact action, by you');
  assert.equal(r({ state: 'used', grant: 'tile', grantUntilMs: 0 }).head, 'Allowed every change to Invoices, by you');
  assert.match(r({ state: 'used', grant: 'tile', grantUntilMs: t0 + 3_600_000 }).head, /^Allowed every change to Invoices until \d\d:\d\d, by you$/);
  assert.equal(r({ state: 'failed', grant: 'once', result: 'the tile answered 500' }).head, 'Allowed once by you — it failed');
  assert.equal(r({ state: 'denied', by: 'person' }).head, 'Denied by you');
  assert.equal(r({ state: 'expired', by: 'xbin' }).head, 'Expired — not approved within 24 hours.');
  assert.equal(r({ state: 'expired' }).button, 'Ask again');
  assert.equal(r({ state: 'withdrawn', by: 'agent' }).head, 'Withdrawn by the agent');
  // the agent changed what waited (D265): the old card says it was replaced, the new one that it replaces
  assert.equal(r({ state: 'withdrawn', by: 'agent', replacedBy: 5 }).head, 'Replaced by the agent with a newer request');
  assert.ok(r({ state: 'pending', replaces: 4, createdMs: 1, expiresMs: Date.now() + 3600e3 }).parts.includes('replaces an earlier request'));
  assert.ok(!r({ state: 'pending', createdMs: 1 }).parts.includes('replaces an earlier request'));
  assert.equal(r({ state: 'applied', kind: 'changeset', result: '2 of 3 changes applied' }).head, '2 of 3 changes applied');
  assert.equal(r({ state: 'pending', ref: 'brief:1:4' }).button, '', 'a start the brief confirms has no Review…');
  for (const st of ['pending', 'proposed', 'approved', 'running', 'used', 'failed', 'denied', 'expired', 'withdrawn', 'applied']) {
    assert.doesNotMatch(r({ state: st }).button, /allow|approve|deny/i, st);
  }
});

test('a decided plan\'s card keeps each line\'s outcome, stays open on a failure and opens xbin\'s results', () => {
  const plan = (lines, o = {}) => W.requestCard({ id: 3, kind: 'changeset', ref: 'cs-1', plan: true, state: 'applied', result: '4 of 4 changes applied', decidedMs: 10_000_000, lines, ...o }, 10_000_000);
  const ok = plan([{ n: 1, kind: 'tile.create', line: 'Create the tile apps/dice', result: 'applied' }, { n: 2, kind: 'binding.set', line: 'Bind llm', result: 'rejected' },
    { n: 3, kind: 'binding.set', line: 'Bind mcp', result: 'asked' }, { n: 4, kind: 'grant.add', line: 'Let a read b', needsAdmin: true }]);
  assert.deepEqual(ok.lines.map((l) => [l.n, l.word, l.tone]), [[1, 'applied', 'ok'], [2, 'left out', ''], [3, 'sent to an admin', ''], [4, 'needs an admin', 'warn']]);
  assert.deepEqual([ok.head, ok.button, ok.settled, ok.todo], ['4 of 4 changes applied', 'Open', true, undefined]);
  const bad = plan([{ n: 1, kind: 'tile.create', line: 'Create the tile apps/dice', result: 'applied' }, { n: 2, kind: 'tile.create', line: 'Create apps/a', result: 'failed', error: 'a tile is there' },
    { n: 3, kind: 'binding.set', line: 'Bind mcp', result: 'skipped', error: 'never shown' }, { n: 4, kind: 'agent.start', line: 'Start', result: 'stale', error: 'it changed' }], { state: 'partial', result: '1 of 4 changes applied' });
  assert.deepEqual(bad.lines.map((l) => [l.word, l.tone, l.note, l.open]), [['applied', 'ok', '', false], ['failed', 'bad', 'a tile is there', true], ['skipped', 'warn', '', true], ['not applied — it changed after you saw it', 'bad', 'it changed', true]]);
  assert.deepEqual([bad.settled, bad.tone, bad.button], [false, 'bad', 'Open']);
  assert.match(bad.todo, /Open it to read why in xbin’s words/);
  assert.deepEqual([bad.dismiss, bad.dismissed], [true, undefined], 'a failure mark the person can dismiss');
  assert.equal(ok.dismiss, undefined, 'nothing to dismiss where every line came to an end');
  // dismissed (the backend's dismissedMs): the quiet record — the head, the time, every line's outcome, Open — no todo, no red, no Dismiss
  const quiet = plan(bad.lines.map((l) => ({ n: l.n, kind: 'x', line: l.text, result: l.result, error: l.note })), { state: 'partial', result: '1 of 4 changes applied', dismissedMs: 10_060_000 });
  assert.deepEqual([quiet.head, quiet.button, quiet.settled, quiet.tone, quiet.glyph, quiet.todo, quiet.dismiss, quiet.dismissed, quiet.dismissedAt],
    ['1 of 4 changes applied', 'Open', true, '', 'shield', undefined, undefined, 'Dismissed', W.clock(10_060_000)]);
  assert.deepEqual(quiet.lines.map((l) => [l.word, l.note]), bad.lines.map((l) => [l.word, l.note]), 'each line\'s outcome stays readable');
  assert.equal(plan(ok.lines.map((l) => ({ n: l.n, line: l.text, result: l.result })), { dismissedMs: 1 }).dismissed, undefined, 'a dismiss of a card with no failure mark changes nothing');
  // a line that waits for xbin, and how a wait ends
  const waits = plan([{ n: 1, kind: 'tile.create', line: 'Create the tile apps/dice', result: 'applied' }, { n: 2, kind: 'binding.set', line: 'Bind mcp', result: 'waiting', waits: 'apps/dice to provide mcp', untilMs: 10_000_000 + 86_400_000 }],
    { state: 'waiting', result: '1 of 2 changes applied' });
  assert.deepEqual(waits.lines.map((l) => [l.word, l.tone, l.open]), [['applied', 'ok', false], ['waits for apps/dice to provide mcp', 'warn', false]]);
  assert.deepEqual([waits.head, waits.button, waits.settled, waits.todo], ['1 of 2 changes applied', 'Open', true, undefined]);
  assert.deepEqual(W.planLines({ lines: [{ n: 1, line: 'Bind mcp', result: 'lapsed', error: 'apps/dice did not provide mcp within 24 hours' }, { n: 2, line: 'b', result: 'cancelled', error: 'you cancelled it' }] }).map((l) => [l.word, l.note]),
    [['lapsed — never applied', 'apps/dice did not provide mcp within 24 hours'], ['cancelled — never applied', 'you cancelled it']]);
  // a line whose provider the person changed on the review (D280): its text the binding as applied, marked
  assert.deepEqual(W.planLines({ lines: [{ n: 3, line: 'Bind apps/bot\'s crm to apps/crm2', result: 'waiting', waits: 'apps/bot to declare its crm slot', picked: true }, { n: 4, line: 'b', result: 'applied' }] }).map((l) => [l.text, l.picked]),
    [['Bind apps/bot\'s crm to apps/crm2', 'changed by your person'], ['b', '']]);
  // a row that is no decided plan: as before
  assert.deepEqual(W.planLines({ state: 'applied', kind: 'changeset' }), []);
  assert.equal(plan(undefined).button, '');
  assert.equal(W.requestCard({ id: 1, kind: 'changeset', ref: 'cs', plan: true, state: 'proposed', title: 'A plan' }, 0).button, 'Review…');
});

test('refusals from their fields: each kind its words and ways forward; the two phrases still read are the backend\'s', () => {
  const card = (kind, reason = '') => W.refusalCard({ callId: 'c', tool: 'tile_call', kind, reason, tile: 'finance/ledger' }, () => 'Ledger');
  assert.deepEqual([card('policy', 'Finance allows private models only').title, card('policy', 'Finance allows private models only').text, card('policy').ways], ['Ledger is blocked by a rule', 'Finance allows private models only.', ['model', 'scope']]);
  assert.deepEqual([card('cannot', 'deleting a tile is its person\'s').title, card('cannot').ways], ['Can’t do this', ['whatCan']]);
  assert.match(card('hidden').text, /You left Ledger out of this session’s scope/);
  assert.equal(card('not-connected').title, 'Ledger isn’t connected in this session');
  assert.deepEqual(card('taint').ways, ['model']);
  // what xbind refuses the agent tells tile agents: what happened and what to do instead, in plain words
  assert.match(card('brief-taint', 'this conversation holds data of finance').title, /Ledger’s agent can’t be told this/);
  assert.match(card('brief-taint').note, /Start the tile agent on the workspace’s connector, on a model the org allows — or ask from a new session/);
  assert.match(card('mode').note, /only you can drive it now/);
  assert.match(card('command').text, /begins with “\/”.*yours to give/);
  assert.ok(card('no-agent').quiet && /an admin chooses who has one/.test(card('no-agent').text));
  for (const k of ['paused', 'off', 'slow']) assert.equal(card(k).quiet, true, k);
  assert.equal(card('something-new').title, 'xbin refused this');
  // a request's and a brief's place is their callId: the page reads nothing of the tool's answer to find it
  assert.doesNotMatch(src('ws/place.js'), /Pending — request|Filed as request|Brief \(|\^Request \(/);
  assert.equal([...src('_backend/ws_store.go').matchAll(/CallID +string +`json:"callId,omitempty"`/g)].length, 4, 'wsReq, wsAgentRow, wsBrief and wsRefused carry callId');
  // a tile agent's place is the request that started it: the words of an outcome are read only for a row that names none
  assert.match(src('_backend/ws_store.go'), /Request +int64 +`json:"request,omitempty"`/, 'a tile agent carries the request that started it');
  assert.match(src('_backend/ws_notify.go'), /Request: r\.ID, CallID: r\.CallID/, 'a tile agent records the request that started it and its call');
  assert.match(src('_backend/ws_tools_agents.go'), /CallID: toolCallOf\(ctx\)/, 'a brief records the call that wrote it');
  assert.match(src('_backend/ws_tools_act.go'), /req\.CallID = toolCallOf\(ctx\)/, 'a request records the call that filed it');
  // the context of a sent message comes back on the run view's message (stream.go messageView)
  assert.match(src('_backend/stream.go'), /v\["context"\] = meta\.Context/);
  assert.ok(backend.includes(`wsUpdatesHead = "${UPDATES}xbin and tile agents reporting, not your person]"`));
});

test('every field the page reads is a JSON name the backend writes', () => {
  // a struct's json tag, a map literal's key, a key set on a map, a request body's field (decoded by name)
  const names = new Set([...backend.matchAll(/json:"([A-Za-z]+)/g), ...backend.matchAll(/"([A-Za-z]+)":/g), ...backend.matchAll(/\["([A-Za-z]+)"\]/g)].map((m) => m[1])
    .concat([...backend.matchAll(/^\s+([A-Z]\w*)(?:, \w+)*\s+\*?(?:int64|bool|string)\b/gm)].map((m) => m[1][0].toLowerCase() + m[1].slice(1))));
  const read = ['user', 'mode', 'delegation', 'workspace', 'paused', 'pausedAt', 'models', 'default', 'upstream', 'private', 'where', 'quota', 'stopped', 'resets', 'limitWords', 'raise',
    'sessions', 'name', 'main', 'model', 'handle', 'connection', 'summary', 'status', 'waiting', 'ask',
    'archivedAt', 'agents', 'requests', 'activityMs', 'held', 'atMs', 'counts', 'tiles', 'orgs', 'notConnected', 'hidden', 'blocked', 'noAccess', 'whatIf', 'connects', 'disconnects', 'allowed', 'taintedOrgs',
    'code', 'reason', 'offer', 'kind', 'ref', 'tile', 'title', 'method', 'path', 'brief', 'state', 'createdMs', 'decidedMs', 'expiresMs', 'grant', 'grantUntilMs', 'by', 'via', 'resultStatus', 'result', 'dismissedMs',
    'refusals', 'callId', 'tool', 'question', 'choices', 'context', 'connected', 'screen',
    'session', 'harness', 'asks', 'waits', 'last', 'startedMs', 'request',
    'goal', 'doneWhen', 'leaveAlone', 'checkBy', 'edited', 'updatedMs', 'plan', 'text', 'started', 'heading', 'line', 'can', 'cant', 'hint', 'startersTitle', 'starters', 'blank',
    'pages', 'slug', 'version', 'updatedBy', 'rev', 'locked', 'lockedWhy', 'body', 'base', 'page', 'lastSession', 'defaults', 'harnesses', 'ticket', 'harnessName', 'needsTicket', 'scope', 'archived',
    'idleMs', 'summaries', 'step'];
  const missing = read.filter((n) => !names.has(n));
  assert.deepEqual(missing, [], 'fields the page reads that no workspace route writes');
});

test('the brief: the backend\'s button, what it runs on, the coding agents to pick from', () => {
  const b = { id: 4, tile: 'sales/orders', goal: 'g', doneWhen: 'd', state: 'draft' };
  const sd = { harness: 'claude', ticket: true, asks: true, line: 'Claude Code · asks before acting', defaults: { harnesses: [{ id: 'claude', name: 'Claude Code' }, { id: 'codex', name: 'Codex' }] } };
  const w = W.briefCard(b, () => 'Orders', sd);
  assert.equal(w.title, 'Brief for Orders’ agent');
  assert.equal(w.button, 'Review and start…');
  assert.equal(w.runsOn, 'Claude Code · asks before acting');
  assert.deepEqual(w.harnesses.map((h) => h.id), ['claude', 'codex']);
  // xbind's noSignIn: the picker names the coding agents that run on the workspace's model with no sign-in
  const sd2 = { ...sd, defaults: { harnesses: [{ id: 'claude', name: 'Claude Code' }, { id: 'codex', name: 'Codex', noSignIn: true }] } };
  assert.deepEqual(W.briefCard(b, undefined, sd2).harnesses.map((h) => h.name), ['Claude Code', 'Codex — no sign-in']);
  // xbind's signIn (D230): a saved sign-in is named; one that is needed is said, with the harness to sign in to
  const sd3 = { ...sd, needsSignIn: true, defaults: { harnesses: [{ id: 'claude', name: 'Claude Code', signIn: 'needed' }, { id: 'codex', name: 'Codex', noSignIn: true, signIn: 'connector' }] } };
  const needs = W.briefCard(b, undefined, sd3);
  assert.deepEqual(needs.harnesses.map((h) => h.name), ['Claude Code — needs your sign-in', 'Codex — no sign-in']);
  assert.deepEqual([needs.signin.harness, needs.signin.name, needs.signin.button], ['claude', 'Claude Code', 'Sign in to Claude Code…']);
  assert.match(needs.signin.elsewhere, /Needs your Claude Code sign-in — set it up on the web/, 'the app\'s native view has no sign-in card: it says where to go');
  const sd4 = { ...sd, defaults: { harnesses: [{ id: 'claude', name: 'Claude Code', signIn: 'saved' }] } };
  assert.deepEqual(W.briefCard(b, undefined, sd4).harnesses.map((h) => h.name), ['Claude Code — your saved sign-in']);
  assert.equal(W.briefCard(b, undefined, sd4).signin, null);
  assert.equal(w.signin, null, 'nothing said about a sign-in: no button');
  assert.equal(W.briefCard({ ...b, state: 'started' }, undefined, sd3).signin, null, 'a started brief asks for nothing');
  assert.match(w.note, /told first/);
  // "asks before acting" only where xbind says the mode asks (ask or plan); not before it said
  assert.match(w.note, /It asks you before it acts, so what your agent sends it later goes straight to it/);
  assert.match(W.briefCard(b, undefined, null).note, /Whether it asks you before it acts shows once xbin says/);
  assert.doesNotMatch(W.briefCard(b, undefined, null).note, /It asks you before it acts/);
  assert.equal(W.briefCard(b, undefined, { ...sd, ticket: false }).button, 'Start', 'the person\'s preference lets it through: the click is the confirmation');
  assert.match(W.briefCard(b, undefined, { ...sd, asks: false }).note, /It acts without asking you, in this tile’s sandbox\. What your agent sends it later comes to you first\./);
  assert.equal(W.briefCard(b, undefined, null).button, 'Review and start…', 'before the defaults are read: the asking button');
  assert.equal(W.briefCard({ ...b, state: 'asked' }).button, 'Review…');
  assert.equal(W.briefCard({ ...b, state: 'started' }).button, '');
  assert.equal(W.briefCard({ ...b, state: 'started' }).editable, false);
  assert.deepEqual(W.briefCard(b).fields.map((f) => f.label), ['Goal', 'Done when', 'Leave alone', 'Check by']);
});

test('the plan: numbered, each step tagged, the go-ahead\'s meaning said once', () => {
  const p = W.planBlock([{ text: 'a', kind: 'reads', state: 'todo' }, { text: 'b', kind: 'asks', state: 'todo' }, { text: 'c', kind: 'asks', state: 'todo' }]);
  assert.equal(p.waitsForGo, true);
  assert.deepEqual(p.block.entries.map((e) => e.tag.text), ['reads only', 'asks you', 'asks you']);
  assert.equal(p.block.note, 'Saying go ahead starts step 1. It does not approve steps 2, 3: each asks when it is reached.');
  const q = W.planBlock([{ text: 'a', kind: 'reads', state: 'done' }, { text: 'b', kind: 'asks', state: 'waiting' }, { text: 'c', kind: 'reads', state: 'working' }]);
  assert.equal(q.waitsForGo, false);
  assert.deepEqual(q.block.entries.map((e) => [e.status, e.tag.text]), [['completed', 'done'], ['in_progress', 'needs your OK'], ['in_progress', 'working']]);
  assert.equal(q.block.note, '');
});

test('the context chip: sent as a field, drawn from the one the backend answers back', () => {
  assert.deepEqual(W.aboutOf({ tile: 'sales/orders', name: 'Orders', connected: true }), { tile: 'sales/orders', name: 'Orders', connected: true });
  assert.deepEqual(W.aboutOf({ tile: 'sales/orders' }), { tile: 'sales/orders', name: 'sales/orders', connected: undefined });
  assert.deepEqual(W.aboutOf({ screen: 'Sales desk' }), { screen: 'Sales desk' });
  assert.equal(W.aboutOf(null), null);
  assert.equal(W.aboutOf({}), null);
  assert.deepEqual(W.blankAt('Add ___ to Invoices'), [4, 7]);
  assert.equal(W.blankAt('no blank'), null);
});

test('sessions, the chip, the notebook, the states', () => {
  assert.deepEqual(W.sessionRow({ main: true, name: 'Main', model: 'hosted/big', status: 'running', agents: 2, connection: { counts: { tiles: 14, orgs: 3 } } }),
    { name: 'Main', scope: '14 tiles · 3 orgs · big', status: { glyph: 'clock', word: 'working · 2 tile agents', tone: '' }, main: true, archived: false });
  assert.equal(W.sessionRow({ status: 'idle', requests: 1 }).status.word, 'waiting for you');
  const c = W.chipWords({ tiles: 14, orgs: 3, notConnected: 6 }, 'hosted/big');
  assert.deepEqual([c.conn, c.not, c.model], ['14 tiles · 3 orgs', '6 not connected', 'big']);
  assert.equal(c.label, 'Scope: 14 tiles in 3 orgs connected, 6 not connected. Model big.');
  assert.deepEqual([W.chipWords({ tiles: 14, orgs: 3, notConnected: 6 }, 'x/big', true).conn, W.chipWords({ tiles: 14, orgs: 3, notConnected: 6 }, 'x/big', true).not], ['14 connected', '6 not']);
  assert.equal(W.chipWords({ tiles: 2, orgs: 1, notConnected: 0 }, 'm').not, '');
  assert.equal(W.slug('How Ana likes things done!'), 'how-ana-likes-things-done');
  assert.deepEqual(W.pageClosed({ locked: true, lockedWhy: 'Not available in this session: Finance isn’t connected' }), { closed: true, why: 'Not available in this session: Finance isn’t connected' });
  assert.deepEqual(W.pageClosed({ readable: false, reason: 'r' }), { closed: true, why: 'r' });
  assert.equal(W.pageTag({ orgs: [] }), 'yours');
  // quota: the state's fields
  const q = W.quotaOf({ quota: { stopped: true, resets: '2030-01-02T01:00:00Z', limitWords: 'your 2M tokens for today', raise: 'an admin of sales, or a workspace admin' } });
  assert.ok(q.until.startsWith('Sending resumes at '));
  assert.match(q.words, /^You've used your 2M tokens for today\. It resets at /);
  assert.equal(q.raise, 'An admin of sales, or a workspace admin can raise your limit.');
  assert.equal(W.quotaOf({}), null);
  assert.equal(W.quotaOf({ quota: { stopped: false } }), null);
  // the composer: paused before a quota before the connection; offline keeps the draft
  assert.deepEqual(W.composerState({ paused: true, quota: { until: 'x' } }), { placeholder: 'Resume to send a message', disabled: true, note: '' });
  assert.equal(W.composerState({ quota: { until: 'Sending resumes at 01:00' } }).placeholder, 'Sending resumes at 01:00');
  assert.equal(W.composerState({ updating: true }).placeholder, 'Reconnecting…');
  assert.deepEqual(W.composerState({ offline: true, conn: 'reconnecting', empty: false }), { placeholder: 'Reply, or ask for something else…', disabled: false, hold: true, note: W.W.keptOffline });
  assert.equal(W.composerState({ asking: true, empty: false }).placeholder, 'Or type your answer…');
  assert.equal(W.composerState({}).placeholder, 'Ask for an outcome…');
  assert.equal(W.CHOICES.starterSends, false);
  assert.equal(W.CHOICES.typeWhilePaused, false);
});

// ---- the scope panel's model ---------------------------------------------------------------------

const VIEW = {
  orgs: [{ id: 'sales', name: 'Sales' }, { id: 'finance', name: 'Finance', state: 'blocked', reason: 'Finance allows private models only', rule: 'models' }],
  tiles: [{ tile: 's/o', name: 'Orders', org: 'sales', state: 'connected' }, { tile: 's/p', name: 'Prices', org: 'sales', state: 'hidden' },
    { tile: 'f/l', name: 'Ledger', org: 'finance', state: 'blocked', reason: 'Finance allows private models only' }, { tile: 'w/c', name: 'Calendar', state: 'connected' }],
};

test('scope: the tree, ticks staged, the scope they are', () => {
  let ticks = SM.initialTicks(VIEW);
  const rows = SM.tree(VIEW, ticks);
  assert.deepEqual(rows.map((o) => [o.id, o.box, `${o.ticked}/${o.of}`, o.state]), [['sales', 'mixed', '1/2', ''], ['finance', 'disabled', '0/1', 'blocked'], ['workspace', 'on', '1/1', 'connected']]);
  assert.equal(rows[1].reason, 'Finance allows private models only');
  assert.deepEqual(SM.toggleTile(ticks, VIEW, 'f/l'), ticks, 'a blocked tile can\'t be ticked');
  assert.deepEqual(SM.staged(VIEW, ticks), { connect: 0, disconnect: 0, any: false });
  ticks = SM.toggleOrg(ticks, VIEW, 'sales');
  assert.deepEqual([...ticks].sort(), ['s/o', 's/p', 'w/c']);
  assert.equal(SM.scopeOf(VIEW, ticks), null, 'everything allowed: null');
  ticks = SM.toggleTile(ticks, VIEW, 'w/c');
  assert.deepEqual(SM.scopeOf(VIEW, ticks), { orgs: ['sales'], tiles: [] });
  ticks = SM.toggleTile(ticks, VIEW, 's/p');
  assert.deepEqual(SM.scopeOf(VIEW, ticks), { orgs: [], tiles: ['s/o'] });
  assert.deepEqual(SM.staged(VIEW, ticks), { connect: 0, disconnect: 1, any: true });
  assert.deepEqual(SM.toggleOrg(new Set(['s/o', 's/p']), VIEW, 'sales'), new Set(), 'a whole org\'s box takes them all off');
  assert.deepEqual(SM.tree(VIEW, SM.initialTicks(VIEW), 'not').map((o) => o.tiles.map((t) => t.tile)), [['s/p'], ['f/l']]);
});

test('scope: a model change\'s what-if in words, and a refused one', () => {
  const w = SM.whatIf({ whatIf: { model: 'local/llama', connects: 2, disconnects: 0, allowed: true, summary: '5 tiles' } },
    { whatIf: { model: { model: 'llama', private: true }, connect: [{ tile: 'f/l', name: 'Ledger' }, { tile: 'f/s', name: 'Supplier' }] } }, 'hosted/big');
  assert.deepEqual([w.connectsWords, w.disconnectsWords, w.connects.join(), w.button, w.private, w.summary, w.refused], ['Connects 2 tiles', 'Disconnects none', 'Ledger,Supplier', 'Switch model', true, '5 tiles', null]);
  assert.equal(SM.whatIf({ whatIf: { model: 'm', disconnects: 3, allowed: true } }, null).button, 'Switch and disconnect 3');
  const r = SM.whatIf({ whatIf: { model: 'hosted/small', allowed: false, taintedOrgs: ['Finance'] } }, null, 'local/llama').refused;
  assert.equal(r.title, 'This session can’t move to small');
  assert.equal(r.start, 'Start a new session on small');
  assert.equal(r.stay, 'Stay on llama');
  assert.match(r.after, /starts empty/);
  assert.match(SM.refusedWords({ model: 'x/big', orgs: ['Finance'], reason: 'Finance allows private models only' }).body, /holds data from Finance, and Finance allows private models only/);
});

// ---- the cards in the transcript ----------------------------------------------------------------

const tool = (id, name, result, extra = {}) => ({ k: 'tool', id: 'c' + id, callId: id, name, result, args: '{}', created: 100 + Number(String(id).replace(/\D/g, '') || 0), state: 'done', ...extra });
test('compose: each card where the conversation made it; nothing lost; the redundant rows hidden', () => {
  const blocks = [
    { k: 'user', id: 'm1', text: 'hi' },
    tool('p1', 'plan', 'The plan is in front of your person.'),
    { k: 'user', id: 'm4', text: 'Go ahead' },
    tool('b1', 'tile_agent_brief', 'Brief 4 for sales/orders is in front of your person, who can edit it.'),
    tool('c1', 'tile_call', 'Pending — request 12 (rebuild) waits for your person\'s decision'),
    tool('p2', 'plan', 'The plan is updated.'),
    tool('a1', 'ask_user', '(asked the user; awaiting their reply)', { args: JSON.stringify({ question: 'Which?', choices: ['A', 'B'] }) }),
    { k: 'step', id: 's1', kind: 'ask', detail: { kind: 'ask_user', question: 'Which?' } },
  ];
  const cards = {
    plan: [{ text: 'x', kind: 'asks', state: 'todo' }],
    briefs: [{ id: 4, callId: 'b1', tile: 'sales/orders', state: 'started', createdMs: 0 }],
    requests: [{ id: 12, kind: 'call', ref: 'rq-12', callId: 'c1', state: 'pending', createdMs: 0 }, { id: 11, kind: 'session', ref: 'rq-11', brief: 4, state: 'used', outcome: 'approved by your person — tile agent #7 started in sales/orders', createdMs: 0 }],
    refusals: [{ id: 3, callId: 'c1', tool: 'tile_call', kind: 'slow', reason: '', tile: '' }, { id: 2, callId: 'zz', tool: 'tile_call', kind: 'policy', reason: 'r', tile: 'f/l', createdMs: 0 }],
    agents: [{ id: 7, tile: 'sales/orders', brief: 4, status: 'running', startedMs: 0 }, { id: 9, tile: 'x/y', status: 'running', startedMs: 999_999_999 }],
  };
  const L = compose(blocks, cards, { status: 'idle' }, { words: W.W });
  const at = (id) => L.at.get(id) || { replace: null, after: [], hide: false };
  assert.deepEqual(at('cp1').replace.map((b) => b.kind + ':' + (b.type || '')), ['plan:', 'host:replies'], 'the plan in place of its first call, with Go ahead while nothing started');
  assert.match(at('cp1').replace[0].meta, /^you said go ahead/);
  assert.equal(at('cp2').hide, true, 'a later plan call is hidden');
  // D302: a brief and a request sit at the END of the turn that filed them (here after s1, its last line), in the order
  // the turn filed them; the calls that filed them are not drawn
  const end = at('s1').after.map((b) => b.k);
  assert.deepEqual(end.filter((k) => k !== 'ws:agent:9'), ['ws:brief:4', 'ws:agent:7', 'ws:req:12'], `the end of the turn: ${end}`);
  assert.equal(at('cb1').hide, true, 'the brief\'s call is not drawn');
  assert.equal(at('cc1').hide, true, 'the request\'s call is not drawn');
  assert.equal(at('cb1').replace, null, 'nothing in place of the call');
  // ONE card a start (D250): the brief's card carries its request — no request card beside it — and the tile agent it started follows
  const brief = at('s1').after.find((b) => b.k === 'ws:brief:4');
  assert.equal(brief.data.request.id, 11, 'the brief carries its start request');
  assert.equal(at('ca1').replace[0].kind, 'ask');
  assert.equal(at('ca1').replace[0].action, null, 'the newest question waits');
  assert.equal(at('s1').hide, true, 'the journal\'s "asked: …" is hidden');
  assert.equal(L.live.ask.k, 'ws:ask:a1');
  // the agent started by request 11 sits with the brief's group; one of no request or brief, by time (the end)
  const placed = [...L.at.values()].flatMap((e) => [...(e.replace || []), ...e.after]).concat(L.tail, L.head).map((b) => b.k);
  assert.ok(placed.includes('ws:agent:7') && placed.includes('ws:agent:9'));
  for (const k of ['ws:brief:4', 'ws:req:12', 'ws:agent:7', 'ws:agent:9', 'ws:ref:3', 'ws:ref:2']) assert.equal(placed.filter((x) => x === k).length, 1, `${k} once`);
  assert.equal(placed.filter((x) => x === 'ws:req:11').length, 0, 'a brief\'s start is never a second card');
  assert.deepEqual(at('cc1').after.map((b) => b.k), ['ws:ref:3'], 'a refusal after the call it answers (its callId)');
  // a host block's version moves with what it shows — and a decided one stays where it waited (D302)
  const v1 = at('s1').after.find((b) => b.k === 'ws:req:12').v;
  cards.requests[0].state = 'used';
  const decided = compose(blocks, cards, {}, { words: W.W }).at.get('s1').after.find((b) => b.k === 'ws:req:12');
  assert.notEqual(decided.v, v1);
  // a tile agent sits after the request that started it, by that request's id (its `request`) — whatever the
  // request's outcome says, and whichever brief it names; one whose request is off the list sits after the
  // tile_agent_start call that filed it (its `callId`); only a row from before those fields is matched by words
  const byId = {
    briefs: [{ id: 4, callId: 'b1', tile: 'sales/orders', state: 'started', createdMs: 0 }],
    requests: [{ id: 12, kind: 'call', ref: 'rq-12', callId: 'c1', state: 'used', outcome: 'approved — tile agent #7 started in sales/orders', createdMs: 0 },
      { id: 11, kind: 'session', ref: 'rq-11', callId: 'p2', brief: 4, state: 'used', outcome: 'approved', createdMs: 0 }],
    agents: [{ id: 7, tile: 'sales/orders', brief: 4, request: 11, callId: 'p2', status: 'running', startedMs: 0 },
      { id: 8, tile: 'sales/orders', request: 99, callId: 'a1', status: 'running', startedMs: 0 },
      { id: 9, tile: 'sales/orders', status: 'idle', startedMs: 0 }],
  };
  const B = compose(blocks, byId, { status: 'idle' }, { words: W.W });
  const where = (k) => [...B.at.entries()].filter(([, e]) => [...(e.replace || []), ...e.after].some((b) => b.k === k)).map(([id]) => id).join();
  assert.equal(where('ws:req:11'), '', 'the start\'s request is its brief\'s card (D250): no card of its own');
  const next = (L2, k) => { const e = [...L2.at.values()].find((x) => x.after.some((b) => b.k === k)); const i = e ? e.after.findIndex((b) => b.k === k) : -1; return i >= 0 ? e.after[i + 1]?.k : undefined; };
  assert.equal(next(B, 'ws:brief:4'), 'ws:agent:7', 'a tile agent right after the request that started it — its brief\'s card —, by the request\'s id — not after the request whose outcome names "#7"');
  assert.equal(where('ws:agent:8'), 'ca1', 'its request not on the list: after the call that filed it');
  assert.notEqual(where('ws:agent:9'), where('ws:req:12'), 'a row with neither field is not agent #7: the words of request 12 name another');
  byId.agents[2].id = 7; byId.agents.shift();
  assert.equal(next(compose(blocks, byId, {}, { words: W.W }), 'ws:req:12'), 'ws:agent:7', 'a row from before the fields: by the outcome\'s words, as before');
  // without a callId a card is not placed by the tool's words: by its brief, else by time
  const noIds = { briefs: [{ id: 4, tile: 'sales/orders', state: 'draft', createdMs: 0 }], requests: [{ id: 12, kind: 'call', ref: 'rq-12', state: 'pending', createdMs: 0 }] };
  const N = compose(blocks, noIds, { status: 'idle' }, { words: W.W });
  assert.equal(N.at.get('cb1'), undefined, 'a brief without a callId is not matched by "Brief 4 for"');
  assert.ok(!(N.at.get('cc1') || { replace: null }).replace, 'a request without a callId is not matched by "Pending — request 12"');
  // a callId of a call not in view (an older page of the transcript): by time — at the end of the turn it follows (m1's: cp1)
  // (m1 has no time of its own here, as a fold's message block had none before it carried its message's time: it takes the first time after it, 101 s)
  const far = compose(blocks, { requests: [{ id: 12, kind: 'call', ref: 'rq-12', callId: 'gone', state: 'pending', createdMs: 101_500 }] }, {}, { words: W.W });
  assert.deepEqual([far.at.get('s1').after.map((b) => b.k), far.at.get('m1'), far.at.get('cc1'), far.tail], [['ws:req:12'], undefined, undefined, []]);
  // …one older than every line held is an earlier card — never after the first line, at the end of its turn; it waits: the tail
  const before = compose(blocks, { requests: [{ id: 12, kind: 'call', ref: 'rq-12', callId: 'gone', state: 'pending', createdMs: 0 }] }, {}, { words: W.W });
  assert.deepEqual([before.tail.map((b) => b.k), before.head, [...before.at.values()].flatMap((e) => e.after)], [['ws:req:12'], [], []]);
  // no transcript yet: the plan at work at the tail, every other card (request 12 was decided above) an earlier one
  const E = compose([], cards, {}, { words: W.W });
  assert.deepEqual(E.tail.map((b) => b.k), ['ws:plan', 'ws:go']);
  assert.equal(E.tail.length + E.head.length, 8, '(the start\'s request rides its brief\'s card)');
  // a redirect: a card of its own, carrying the tile and the person's own words before it
  const red = [{ k: 'user', id: 'm1', text: 'change line 40 in export.go' }, tool('r1', 'ask_user', '', { args: JSON.stringify({ question: 'Q', kind: 'redirect', tile: 'sales/orders/' }) })];
  const R = compose(red, { ask: null }, {}, { words: W.W }).at.get('cr1').replace[0];
  assert.deepEqual([R.type, R.data.tile, R.data.draft, R.data.waits], ['redirect', 'sales/orders', 'change line 40 in export.go', true]);
  const C = compose(red, { ask: { callId: 'r1', kind: 'cant', question: 'Q', choices: ['nearest'] } }, {}, { words: W.W }).at.get('cr1').replace[0];
  assert.deepEqual([C.type, C.data.choices], ['cant', ['nearest']], 'the cards\' ask wins over the call\'s arguments');
});

test('compose: a request waits at the end of the turn that filed it — the tail while it runs, after its last line once it ended, there when decided; what waits, oldest first (D302)', () => {
  const A = '0123456789abcdef01234567', B = 'fedcba9876543210fedcba98', C = '00000000000000000000000c';
  const blocks = [
    { k: 'user', id: 'm1', text: 'set the note' },
    tool('c1', 'tile_call', 'Pending — request 1 waits for your person\'s decision'),
    { k: 'assistant', id: 'x1', text: 'That needs your approval. Nothing has run yet.' },
  ];
  const req = (x) => ({ id: 1, kind: 'call', ref: A, callId: 'c1', state: 'pending', createdMs: 0, ...x });
  // the turn still runs: below whatever the agent writes next — the tail; the call's own row is not drawn
  let L = compose(blocks, { requests: [req()] }, { status: 'running' }, { words: W.W });
  assert.deepEqual([L.tail.map((b) => b.k), L.at.get('cc1').hide, L.at.get('x1')], [['ws:req:1'], true, undefined]);
  // a line in flight (the model still writing) is no line yet: still the tail
  L = compose([...blocks, { k: 'draft', id: 'draft-text', text: 'and…' }], { requests: [req()] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(L.tail.map((b) => b.k), ['ws:req:1']);
  // ended: after its last line — the agent's summary — not in place of the call
  L = compose(blocks, { requests: [req()] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([L.tail.length, L.at.get('x1').after.map((b) => b.k), L.at.get('cc1').replace], [0, ['ws:req:1'], null]);
  // xbin's word that it was decided starts a new turn: the card stays where it waited, the record of what came of it
  const later = [...blocks, { k: 'user', id: 'u2', text: '[workspace updates — 10:02]\nrequest 1 was allowed' }, { k: 'assistant', id: 'x2', text: 'Done.' }];
  for (const run of [{ status: 'running' }, { status: 'idle' }]) {
    L = compose(later, { requests: [req({ state: 'used' })] }, run, { words: W.W });
    assert.deepEqual([L.at.get('x1').after.map((b) => b.k), L.tail.length, L.at.get('x2')], [['ws:req:1'], 0, undefined], `decided, the next turn ${run.status}`);
  }
  // …and the person's next message ends a turn the same way
  L = compose([...blocks, { k: 'user', id: 'u3', text: 'and the other one' }], { requests: [req()] }, { status: 'running' }, { words: W.W });
  assert.deepEqual([L.at.get('x1').after.map((b) => b.k), L.tail.length], [['ws:req:1'], 0]);
  // two filed in one turn: in the order the turn filed them; a plan of admin changes is placed the same way
  const two = [...blocks.slice(0, 2), tool('c2', 'change_admin', 'Pending — plan 2'), blocks[2]];
  L = compose(two, { requests: [req({ createdMs: 5 }), { id: 2, kind: 'changeset', ref: B, callId: 'c2', state: 'proposed', createdMs: 4 }] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([L.at.get('x1').after.map((b) => b.k), L.at.get('cc2').hide], [['ws:req:1', 'ws:req:2'], true]);
  // what waits here, oldest first: xbind's ids of the pending requests and proposed plans — a brief's start among
  // them, not one the brief's own button confirms, nothing decided
  L = compose(two, { briefs: [{ id: 9, tile: 'a/b', state: 'asked', createdMs: 1 }],
    requests: [req({ createdMs: 5 }), { id: 2, kind: 'changeset', ref: B, callId: 'c2', state: 'proposed', createdMs: 4 }, { id: 3, kind: 'session', ref: C, brief: 9, state: 'pending', createdMs: 2 },
      { id: 4, kind: 'session', ref: 'brief:9', brief: 9, state: 'pending', createdMs: 3 }, { id: 5, kind: 'call', ref: 'ffffffffffffffffffffffff', state: 'used', createdMs: 6 }] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual(L.waits, [{ kind: 'request', id: C }, { kind: 'changeset', id: B }, { kind: 'request', id: A }]);
  assert.deepEqual(compose([], {}, {}, { words: W.W }).waits, []);
});

test('compose: what the turn running now filed is marked turn — never an earlier turn\'s, whatever runs (D381)', () => {
  const A = '0123456789abcdef01234567', B = 'fedcba9876543210fedcba98';
  const first = [
    { k: 'user', id: 'm1', text: 'propose the plan' },
    tool('c1', 'plan_propose', 'Change set ' + B + ' — "P": proposed.'),
    { k: 'assistant', id: 'x1', text: 'One plan waits for you.' },
  ];
  const plan = { id: 1, kind: 'changeset', ref: B, callId: 'c1', state: 'proposed', createdMs: 0 };
  const call = { id: 2, kind: 'call', ref: A, callId: 'c2', state: 'pending', createdMs: 5 };
  const marks = (L) => L.waits.map((w) => `${w.id === A ? 'A' : 'B'}${w.turn ? '*' : ''}`);
  // filed by the turn running now: marked; its card says so (busy: no "Show it")
  let L = compose(first, { requests: [plan] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(marks(L), ['B*']);
  assert.equal(L.tail[0].data.busy, true);
  // that turn ended: nothing marked
  L = compose(first, { requests: [plan] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual(marks(L), ['B']);
  assert.equal(L.at.get('x1').after[0].data.busy, undefined);
  // a later turn runs — xbin's update, a turn that files nothing: the earlier plan is not this turn's
  const update = [...first, { k: 'user', id: 'u2', text: '[workspace updates — 10:02]\na tile agent finished' }, { k: 'assistant', id: 'x2', text: 'Noted.' }];
  L = compose(update, { requests: [plan] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(marks(L), ['B'], 'an earlier turn\'s plan while a later turn runs: never marked');
  assert.equal(L.at.get('x1').after[0].data.busy, undefined, '…and its card keeps its "Show it"');
  // the later turn files a call: only that one is marked
  const files = [...update.slice(0, 4), tool('c2', 'tile_call', 'Pending — request 2 waits'), update[4]];
  L = compose(files, { requests: [plan, call] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(marks(L), ['B', 'A*']);
});

test('compose: a card whose line is on an earlier page is an earlier card — at the head, never at the tail; what waits keeps the tail', () => {
  const A = '0123456789abcdef01234567', B = 'fedcba9876543210fedcba98', C = '00000000000000000000000c';
  // the plan's turn (its call cp2), xbin's word of the decision, the person's next turn — times in seconds, the cards' in ms
  const older = [
    { k: 'user', id: 'u1', text: 'make me a bookkeeping tile', created: 1100 },
    tool('p1', 'plan_propose', 'Proposed as one plan', { created: 1101 }),
    tool('p2', 'plan_propose', 'Proposed as one plan', { created: 1102 }),
    { k: 'assistant', id: 'x1', text: 'Two plans wait for you.', created: 1103 },
    { k: 'user', id: 'u2', text: `${UPDATES}10:02]\nplan 1 applied, plan 2 partly`, created: 1200 },
    { k: 'assistant', id: 'x2', text: 'One line failed.', created: 1201 },
  ];
  // the newest page after a reload: only the latest turn, the plans' calls on the page before it
  const page = [
    { k: 'user', id: 'u3', text: 'status?', created: 5000 },
    tool('t1', 'tile_agents', 'Bookkeeping: idle', { created: 5001 }),
    { k: 'assistant', id: 'x3', text: 'It is built.', created: 5002 },
  ];
  const lines = (...r) => r.map((result, i) => ({ n: i + 1, kind: 'tile.create', line: `line ${i + 1}`, result }));
  const decided = [
    { id: 1, kind: 'changeset', ref: A, callId: 'p1', plan: true, state: 'applied', result: '1 of 1 changes applied', createdMs: 1_101_000, decidedMs: 1_150_000, lines: lines('applied') },
    { id: 2, kind: 'changeset', ref: B, callId: 'p2', plan: true, state: 'partial', result: '1 of 2 changes applied', createdMs: 1_102_000, decidedMs: 1_150_000, lines: lines('applied', 'failed') },
  ];
  const agents = [{ id: 7, tile: 'apps/books', harness: 'codex', status: 'idle', request: 2, callId: 'p2', startedMs: 1_160_000 }];
  const keys = (list) => (list || []).map((b) => b.k);
  const placed = (L) => [...L.at.values()].flatMap((e) => [...(e.replace || []), ...e.after]).map((b) => b.k);

  // paged (older lines exist, not held): decided plans, a partly applied one, a finished tile agent — the head, not the tail
  let L = compose(page, { requests: decided, agents }, { status: 'idle' }, { words: W.W });
  assert.deepEqual(keys(L.tail), [], 'nothing decided at the tail');
  assert.deepEqual(keys(L.head), ['ws:req:1', 'ws:req:2', 'ws:agent:7'], 'the earlier cards, in the order of their turn; the tile agent after the request that started it');
  assert.deepEqual(placed(L), [], 'and set into no line of this page');
  assert.deepEqual(L.waits, [], 'nothing decided waits');
  // …the same while the page's own turn runs: its cards are the tail, the earlier ones still the head
  L = compose(page, { requests: decided, agents }, { status: 'running' }, { words: W.W });
  assert.deepEqual([keys(L.tail), keys(L.head)], [[], ['ws:req:1', 'ws:req:2', 'ws:agent:7']]);
  // the owner's report: the page as a fold whose person's and agent's lines carry no time gave it — the first line read
  // as earlier than everything, so the cards were set after it, at the end of the newest turn, under the latest answer
  const bare = page.map((b) => (b.k === 'tool' ? b : { ...b, created: undefined }));
  L = compose(bare, { requests: decided, agents }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.head), keys(L.tail), placed(L)], [['ws:req:1', 'ws:req:2', 'ws:agent:7'], [], []], 'never at the end of the newest turn');

  // what still waits for the person stays in view whatever its age: a pending request, a proposed plan, a brief
  // asked for, a tile agent that waits for its person — the tail; a started brief, a denied request, a refusal — the head
  const waiting = { requests: [...decided, { id: 3, kind: 'call', ref: C, callId: 'c9', state: 'pending', createdMs: 1_103_000 },
    { id: 4, kind: 'changeset', ref: 'abcdefabcdefabcdefabcdef', callId: 'c8', plan: true, state: 'proposed', createdMs: 1_103_500 },
    { id: 5, kind: 'call', ref: 'bbbbbbbbbbbbbbbbbbbbbbbb', callId: 'c7', state: 'denied', createdMs: 1_000_000 }],
  briefs: [{ id: 8, tile: 'apps/a', callId: 'b8', state: 'asked', createdMs: 1_000_500 }, { id: 9, tile: 'apps/b', callId: 'b9', state: 'started', createdMs: 1_000_600 }],
  agents: [...agents, { id: 10, tile: 'apps/c', harness: 'claude', status: 'running', waits: true, waiting: 'may I?', startedMs: 1_170_000 }],
  refusals: [{ id: 6, callId: 'r6', tool: 'tile_call', kind: 'policy', reason: 'no', tile: 'f/l', createdMs: 1_180_000 }] };
  L = compose(page, waiting, { status: 'idle' }, { words: W.W });
  assert.deepEqual(keys(L.tail).sort(), ['ws:agent:10', 'ws:brief:8', 'ws:req:3', 'ws:req:4'], `what waits keeps the tail: ${keys(L.tail)}`);
  assert.deepEqual(keys(L.head), ['ws:req:5', 'ws:brief:9', 'ws:req:1', 'ws:req:2', 'ws:agent:7', 'ws:ref:6'], `the rest is earlier, in time order: ${keys(L.head)}`);
  assert.deepEqual(L.waits, [{ kind: 'request', id: C }, { kind: 'changeset', id: 'abcdefabcdefabcdefabcdef' }], 'what waits is the requests\', not where they are drawn');
  assert.ok(L.live.brief, 'a brief that waits is still said to wait');

  // the earlier page loaded: each card at the end of the turn that filed it, the tile agent after its request — no head
  L = compose([...older, ...page], { requests: decided, agents }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.head), keys(L.tail), keys(L.at.get('x1').after)], [[], [], ['ws:req:1', 'ws:req:2', 'ws:agent:7']]);
  assert.deepEqual([L.at.get('cp1').hide, L.at.get('cp2').hide], [true, true], 'the calls that filed them are not drawn');

  // a compaction: the turn that filed it is never shown again (nothing older to load) — the head, drawn at the top
  const compacted = [{ k: 'step', id: 's9', step: 'compaction', created: 4000 }, ...page];
  L = compose(compacted, { requests: decided, agents }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.head), keys(L.tail)], [['ws:req:1', 'ws:req:2', 'ws:agent:7'], []]);
  // …and a request that still waits from there keeps the tail
  L = compose(compacted, { requests: [{ ...decided[1], state: 'proposed', lines: undefined }] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.head), keys(L.tail)], [[], ['ws:req:2']]);

  // the session's plan of steps: at the tail while it is live, at the head once every step is done
  const steps = [{ text: 'Read', kind: 'reads', state: 'done' }, { text: 'Set', kind: 'asks', state: 'done' }];
  L = compose(page, { plan: steps }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.head), keys(L.tail)], [['ws:plan'], []]);
  L = compose(page, { plan: [{ ...steps[0] }, { ...steps[1], state: 'working' }] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.head), keys(L.tail)], [[], ['ws:plan']]);
});

test('compose: summarised lines (D322) hold what is decided, dimmed with their turn; what waits keeps the tail; a question there takes no answer', () => {
  const A = '0123456789abcdef01234567', C = '00000000000000000000000c';
  const sum = (b) => ({ ...b, summarised: true });
  // the summarised turn (its blocks flagged by the fold), the compaction's line, the turn kept, the person's return
  const old = [
    { k: 'user', id: 'u1', text: 'make me a bookkeeping tile', created: 1100 },
    tool('p1', 'plan', 'The plan is in front of your person.', { created: 1101 }),
    { k: 'user', id: 'u2', text: 'Go ahead', created: 1102 },
    tool('s1', 'tile_agent_start', 'Pending — request 1', { created: 1103 }),
    tool('c9', 'tile_call', 'Pending — request 3', { created: 1104 }),
    tool('pp1', 'plan_propose', 'Proposed as one plan', { created: 1105 }),
    { k: 'assistant', id: 'x1', text: 'Started; the name and a plan wait for you.', created: 1106 },
  ].map(sum);
  const kept = [{ k: 'user', id: 'u3', text: 'status?', created: 3000 }, tool('t1', 'tile_agents', 'idle', { created: 3001 }), { k: 'assistant', id: 'x3', text: 'Built.', created: 3002 }];
  const back = [{ k: 'step', id: 's9', kind: 'compaction', created: 4000 }, { k: 'user', id: 'u4', text: 'where were we?', created: 5000 }, { k: 'assistant', id: 'x4', text: 'On it.', created: 5001 }];
  const blocks = [...old, ...kept, ...back];
  const keys = (list) => (list || []).map((b) => b.k);
  const after = (L, id) => keys((L.at.get(id) || { after: [] }).after);
  const cards = {
    plan: [{ text: 'Create', kind: 'asks', state: 'done' }, { text: 'Name it', kind: 'asks', state: 'done' }],
    requests: [
      { id: 1, kind: 'session', ref: 'rq-1', callId: 's1', state: 'used', createdMs: 1_103_000, decidedMs: 1_200_000 },
      { id: 3, kind: 'call', ref: C, callId: 'c9', state: 'pending', createdMs: 1_104_000 },
      { id: 4, kind: 'changeset', ref: A, callId: 'pp1', plan: true, state: 'proposed', createdMs: 1_105_000 },
    ],
    agents: [{ id: 7, tile: 'apps/books', harness: 'codex', status: 'idle', request: 1, callId: 's1', startedMs: 1_200_000 },
      { id: 8, tile: 'apps/crm', harness: 'claude', status: 'running', waits: true, waiting: 'may I?', request: 1, startedMs: 1_210_000 }],
  };
  let L = compose(blocks, cards, { status: 'idle' }, { words: W.W });
  assert.deepEqual(keys(L.at.get('cp1').replace), ['ws:plan'], 'a finished plan in place of its call, summarised as it is');
  assert.deepEqual(after(L, 'x1'), ['ws:req:1', 'ws:agent:7'], 'the decided start and its tile agent at the end of their turn — a summarised line');
  assert.deepEqual(keys(L.tail).sort(), ['ws:agent:8', 'ws:req:3', 'ws:req:4'], `what waits keeps the tail: ${keys(L.tail)}`);
  assert.deepEqual(keys(L.head), [], 'nothing above the first row: the turns are back');
  assert.deepEqual([L.at.get('cc9').hide, L.at.get('cpp1').hide, L.at.get('cs1').hide], [true, true, true], 'the calls that filed them draw nothing where they were');
  assert.deepEqual(L.waits, [{ kind: 'request', id: C }, { kind: 'changeset', id: A }], 'what waits, as ever');
  // the same cards on the turns the agent still holds verbatim: each at its turn's end, as ever
  const plain = old.map(({ summarised, ...b }) => b);
  L = compose([...plain, ...kept, ...back], cards, { status: 'idle' }, { words: W.W });
  assert.deepEqual(after(L, 'x1'), ['ws:req:1', 'ws:agent:7', 'ws:agent:8', 'ws:req:3', 'ws:req:4'], 'not summarised: what waits sits at its turn\'s end too');

  // the plan at work, or one that waits for a go: never set in a summarised line — the first call held verbatim, else the tail
  const atWork = { plan: [{ text: 'Create', kind: 'asks', state: 'done' }, { text: 'Name it', kind: 'asks', state: 'working' }] };
  L = compose(blocks, atWork, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.tail), L.at.get('cp1').hide], [['ws:plan'], true], 'its only call summarised: the tail, the call hidden');
  L = compose([...blocks.slice(0, -1), tool('p2', 'plan', 'The plan is updated.', { created: 5002 })], { plan: [{ text: 'Create', kind: 'asks', state: 'todo' }] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual([keys(L.at.get('cp2').replace), L.at.get('cp1').hide, keys(L.tail)], [['ws:plan', 'ws:go'], true, []], 'a call held verbatim takes it, with Go ahead');

  // a question asked in a summarised line, never answered (only xbin's updates since): drawn as asked, waiting for nothing
  const q = sum(tool('a1', 'ask_user', '(asked the user; awaiting their reply)', { created: 1107, args: JSON.stringify({ question: 'Which name?', choices: ['Acme', 'Acme Ltd'] }) }));
  const upd = [{ k: 'user', id: 'u5', text: `${UPDATES}03:10]\ntests pass`, created: 3500 }, { k: 'assistant', id: 'x5', text: 'Noted.', created: 3501 }];
  L = compose([...old, q, ...upd], {}, { status: 'idle' }, { words: W.W });
  const form = L.at.get('ca1').replace[0];
  assert.equal(L.live.ask, null, 'nothing waits on it: the composer takes no answer for it');
  assert.deepEqual([form.kind, form.mode, form.action], ['ask', 'form', null], 'its form drawn as asked — the page draws it inert');
  assert.deepEqual(form.schema.properties.answer.enum, ['Acme', 'Acme Ltd']);
  // …the same question not summarised waits, as ever
  L = compose([...plain, { ...q, summarised: false }, ...upd], {}, { status: 'idle' }, { words: W.W });
  assert.ok(L.live.ask, 'not summarised: it waits');
  // a redirect there says it was not answered, offers no way forward
  const r = sum(tool('r1', 'ask_user', '(asked)', { created: 1107, args: JSON.stringify({ question: 'Its own agent?', kind: 'redirect', tile: 'apps/books' }) }));
  L = compose([...old, r, ...upd], {}, { status: 'idle' }, { words: W.W });
  const rd = L.at.get('cr1').replace[0];
  assert.deepEqual([rd.type, rd.data.waits, rd.data.stale, L.live.ask], ['redirect', false, true, null]);
  // an answered one in a summarised line is settled, as ever
  L = compose([...old, q, { k: 'user', id: 'u6', text: 'Acme Ltd', created: 1108, summarised: true }], {}, { status: 'idle' }, { words: W.W });
  assert.deepEqual([L.at.get('ca1').replace[0].action, L.at.get('ca1').replace[0].by, L.live.ask], ['accept', 'you', null]);
});

test('composer: while xbin\'s chrome docks an approval, the box asks for something else (D302)', () => {
  assert.equal(W.composerState({ empty: false, waits: true }).placeholder, 'Or ask for something else…');
  assert.equal(W.composerState({ empty: false, waits: true, asking: true }).placeholder, W.W.placeholderQuestion, 'the agent\'s question is answered here first');
  assert.equal(W.composerState({ empty: false, waits: true, paused: true }).placeholder, W.W.paused);
  assert.equal(W.composerState({ empty: false }).placeholder, W.W.placeholderLater);
});

test('written instead of deciding (D335): the box says what sending does; the cards say what became of it', () => {
  assert.equal(W.composerState({ empty: false, waits: true, instead: true }).placeholder, 'Say what to do instead — sending withdraws what waits');
  assert.equal(W.composerState({ empty: false, waits: true, instead: true, asking: true }).placeholder, W.W.placeholderInstead, 'the person chose to write: that, over the question');
  assert.equal(W.composerState({ empty: false, instead: true, paused: true }).placeholder, W.W.paused, 'paused: nothing sends');
  assert.ok(!/·/.test(W.W.placeholderInstead + W.W.insteadWithdrawn + W.W.insteadNotStarted), 'no middot in new UI words');
  const r = (q) => W.requestCard({ id: 1, kind: 'call', ref: 'rq-1', title: 'Set the note', createdMs: 1, ...q }, 2);
  assert.equal(r({ state: 'withdrawn', by: 'person' }).head, 'Withdrawn: you told your agent what to do instead');
  assert.equal(r({ state: 'withdrawn', by: 'person' }).waits, false);
  assert.equal(r({ state: 'withdrawn', by: 'agent' }).head, 'Withdrawn by the agent', 'the agent\'s own withdrawal as before (D265)');
  assert.equal(W.requestCard({ id: 2, kind: 'changeset', ref: 'cs-1', plan: true, state: 'withdrawn', by: 'person', title: 'A plan' }, 2).head, W.W.insteadWithdrawn, 'a plan the same');
  const b = { id: 1, tile: 'sales/orders', goal: 'g', state: 'aside' };
  const w = W.briefCard(b, () => 'Orders', null);
  assert.deepEqual([w.status, w.editable, w.button], ['Not started: you told your agent what to do instead', false, '']);
  assert.equal(host('brief', 'k', b).live, undefined, 'a brief set aside no longer waits for the person');
});

test('a question: choices with something else, answered by the next message', () => {
  const b = tool('a1', 'ask_user', '', { args: JSON.stringify({ question: 'Which?', choices: ['A', 'B'] }) });
  const live = askBlock(b, null, true, W.W);
  assert.deepEqual([live.mode, live.submit, live.skip, live.schema.properties.answer.enum, live.schema.properties.other._meta._askUserQuestionCustomAnswer.questionId], ['form', 'Answer', 'Skip — let the agent look around first', ['A', 'B'], 'answer']);
  assert.deepEqual([askBlock(b, 'A', false, W.W).action, askBlock(b, 'A', false, W.W).content], ['accept', { answer: 'A' }]);
  assert.deepEqual(askBlock(b, 'something else', false, W.W).content, { other: 'something else' });
  assert.equal(askBlock(tool('a2', 'ask_user', '', { args: JSON.stringify({ question: 'Why?' }) }), null, true, W.W).mode, 'text');
});

// ---- boot.js: which page ----------------------------------------------------------------------------

test('boot: the workspace page only when the backend says so; the normal page otherwise', async () => {
  const answer = (status, body) => async () => ({ status, ok: status >= 200 && status < 300, text: async () => (typeof body === 'string' ? body : JSON.stringify(body)) });
  const nowait = async () => {};
  const asked = [];
  assert.equal(await pageMode(async (u) => { asked.push(u); return answer(200, { mode: 'workspace' })(); }, 'apps/agent', nowait), 'normal', 'a tile\'s page: not a sealed component');
  assert.deepEqual(asked, [], '…and its backend is asked nothing more than before');
  assert.equal(await pageMode(answer(404, 'not found'), 'xbin/other', nowait), 'normal');
  assert.equal(await pageMode(answer(200, { mode: 'workspace' }), 'xbin/wsagent', nowait), 'workspace');
  assert.equal(await pageMode(answer(200, {}), 'xbin/wsagent', nowait), 'normal');
  assert.equal(await pageMode(answer(200, 'not json'), 'xbin/wsagent', nowait), 'normal');
  let n = 0;
  const flaky = async () => (++n < 3 ? { status: 502, ok: false, text: async () => '' } : { status: 200, ok: true, text: async () => '{"mode":"workspace"}' });
  assert.equal(await pageMode(flaky, 'xbin/wsagent', nowait), 'workspace', 'a backend that is starting is asked again');
  assert.equal(await pageMode(async () => { throw new Error('down'); }, 'xbin/wsagent', nowait), 'normal');
  const urls = [];
  await pageMode(async (u) => { urls.push(u); return { status: 404, ok: false, text: async () => '' }; }, 'xbin/wsagent', nowait);
  assert.deepEqual(urls, ['/api/xbin/wsagent/ws/state']);
  assert.equal(NEEDS.kit, 4, 'the normal page needs no newer kit');
  assert.equal(NEEDS.ws, 7, 'the workspace agent\'s page draws a message\'s Copy as Markdown itself (views.js copyView)');
  // by default (a caller that asks nothing more) the asking is bounded: four tries, then the normal page
  const waits = [];
  assert.equal(await pageMode(async () => { throw new Error('down'); }, 'xbin/wsagent', async (ms) => { waits.push(ms); }), 'normal');
  assert.deepEqual(waits, [250, 750, 2250, 6750], 'by default: the old four waits, then the normal page');
  // …and the app's native view asks patiently on a sealed path, as the page does (D324): never its normal view because a
  // first start is slow (hack/agent-template-native-ws.test.mjs drives it)
  assert.match(src('native.js'), /pageMode\([^;]*\{ patient: true/, 'native.js asks patiently');
});

test('boot: on a sealed path the page keeps asking while the backend starts, and only an answer decides', async () => {
  const W8 = [];
  const wait = async (ms) => { W8.push(ms); };
  const told = [];
  // no connection three times, then three refusals (xbind's JSON error), then the answer: more tries than the old four
  let n = 0;
  const starting = async () => {
    n++;
    if (n <= 3) throw new TypeError('Failed to fetch');
    if (n <= 6) return { status: 503, ok: false, text: async () => JSON.stringify({ error: 'partition caps reached' }) };
    return { status: 200, ok: true, text: async () => '{"mode":"workspace"}' };
  };
  assert.equal(await pageMode(starting, 'xbin/wsagent', wait, { patient: true, onWait: (w) => told.push(w) }), 'workspace', 'slow is not normal: the answer decides');
  assert.equal(n, 7);
  assert.deepEqual(W8, [250, 750, 2250, 4000, 4000, 4000], 'backing off, at most 4 s between tries');
  assert.deepEqual(told.map((t) => [t.kind, t.attempt, t.status ?? null, t.error]), [
    ['offline', 1, null, 'Failed to fetch'], ['offline', 2, null, 'Failed to fetch'], ['offline', 3, null, 'Failed to fetch'],
    ['refused', 4, 503, 'partition caps reached'], ['refused', 5, 503, 'partition caps reached'], ['refused', 6, 503, 'partition caps reached'],
  ], 'each try that decided nothing is told: what it met');
  // the definite answers still decide at once
  const once = (status, body) => async () => ({ status, ok: status >= 200 && status < 300, text: async () => JSON.stringify(body) });
  assert.equal(await pageMode(once(404, { error: 'not found' }), 'xbin/wsagent', wait, { patient: true }), 'normal', 'a 404: the normal page');
  assert.equal(await pageMode(once(200, { mode: 'x' }), 'xbin/wsagent', wait, { patient: true }), 'normal', 'a 200 without the mode: the normal page');
  assert.equal(await pageMode(once(200, { mode: 'workspace' }), 'apps/agent', wait, { patient: true }), 'normal', 'a tile\'s path: nothing asked');
  // a 502 without a JSON body: refused, no words of xbind's
  let k = 0;
  const told2 = [];
  assert.equal(await pageMode(async () => (++k < 2 ? { status: 502, ok: false, text: async () => '<html>' } : { status: 200, ok: true, text: async () => '{"mode":"workspace"}' }), 'xbin/wsagent', wait, { patient: true, onWait: (w) => told2.push(w) }), 'workspace');
  assert.deepEqual(told2, [{ kind: 'refused', status: 502, error: '', attempt: 1 }]);
  // a long start: thirty tries, and still asking
  let m = 0;
  assert.equal(await pageMode(async () => { if (++m <= 30) throw new Error('down'); return { status: 200, ok: true, text: async () => '{"mode":"workspace"}' }; }, 'xbin/wsagent', wait, { patient: true }), 'workspace');
  assert.equal(modeDelay(0), 250);
  assert.equal(modeDelay(9), 4000);
  // a caller's onWait that throws never decides
  let j = 0;
  assert.equal(await pageMode(async () => (++j < 2 ? { status: 503, ok: false, text: async () => '' } : { status: 200, ok: true, text: async () => '{"mode":"workspace"}' }), 'xbin/wsagent', wait, { patient: true, onWait: () => { throw new Error('words'); } }), 'workspace');
});

test('boot: what is known before anything paints says a sealed path — xbin.self, else the meta xbind injects', () => {
  const doc = (content) => ({ querySelector: (s) => (s === 'meta[name="xbin-component"]' && content != null ? { content } : null) });
  assert.equal(globalThis.xbin, undefined);
  assert.equal(sealedSelf(doc('xbin/wsagent')), 'xbin/wsagent');
  assert.equal(sealedSelf(doc('apps/agent')), '');
  assert.equal(sealedSelf(doc('xbin/a/b')), '', 'one name under xbin/: a component, not a path in one');
  assert.equal(sealedSelf(doc(null)), '');
  globalThis.xbin = { self: 'xbin/wsagent' };
  try { assert.equal(sealedSelf(doc(null)), 'xbin/wsagent', 'the injected client\'s word first'); } finally { delete globalThis.xbin; }
  // index.html hides the normal shell only where the injection names a system component, until boot.js says normal
  const page = src('index.html');
  assert.match(page, /html:has\(> head > meta\[name="xbin-component"\]\[content\^="xbin\/"\]\):not\(\[data-agent-page="normal"\]\) body > \.wrap \{ display: none; \}/);
  assert.match(src('boot.js'), /dataset\.agentPage = 'normal'/);
});

test('the loading state: its words, the page\'s own where they show the same thing, the kit\'s box rule for rule', () => {
  assert.equal(L.WORDS.placeholder, W.W.placeholder);
  assert.equal(L.WORDS.title, W.W.title);
  assert.equal(L.WORDS.room, W.W.hint, 'the room kept under the box is the line the page shows there first');
  assert.equal(L.WORDS.label, 'Message to your workspace agent');
  const s = (state, error) => L.statusOf({ state, error });
  assert.deepEqual(s('starting'), { text: 'Starting your workspace agent…', tone: '', working: true, action: '' });
  assert.equal(s('slow').working, true);
  assert.match(s('slow').text, /^Still starting your workspace agent\. .*compile.*This page keeps trying\.$/);
  assert.deepEqual(s('offline'), { text: 'No connection to xbind. What you type stays here; this page keeps trying.', tone: 'warn', working: false, action: 'retry' });
  assert.equal(s('refused', 'partition caps reached.').text, 'xbind could not start your workspace agent: partition caps reached. What you type stays here; this page keeps trying.');
  assert.equal(s('refused', '').text, 'xbind could not start your workspace agent. What you type stays here; this page keeps trying.');
  assert.deepEqual(s('broken', 'Failed to fetch dynamically imported module'), { text: 'The workspace agent’s page did not load: Failed to fetch dynamically imported module. Reload to try again.', tone: 'bad', working: false, action: 'reload' });
  for (const st of ['starting', 'slow', 'offline', 'refused', 'broken']) {
    const t = s(st, 'x').text;
    assert.ok(!t.includes('·') && !t.includes('!'), `${st}: no middot, no exclamation`);
  }
  assert.ok(L.LOADING.slowAfterMs === 20000 && L.LOADING.backAfterMs === 2000);
  // the box: the kit's composer rules, copied because this module loads before the kit
  const norm = (x) => x.replace(/\s+/g, ' ').trim();
  const kit = norm(readFileSync(new URL('../web/chat/css.js', import.meta.url), 'utf8'));
  for (const rule of L.KIT_COMPOSER_CSS) assert.ok(kit.includes(norm(rule)), `the kit draws it the same: ${norm(rule).slice(0, 60)}…`);
  // no lit, nothing of the kit: it draws before them
  // (its words are a pure module of their own, which the app's starting screen says too: native/ws-start.js, D324)
  assert.deepEqual([...src('ws/loading.js').matchAll(/^(?:import|export)[^'"]*from ['"]([^'"]+)['"]/gm)].map((m) => m[1]), ['./css.js', './loading-words.js', './loading-words.js']);
});

test('the page is its own tree: the normal app never imports ws/, ws/ never imports the normal app\'s views', () => {
  const ws = readdirSync(new URL('ws/', T)).filter((f) => f.endsWith('.js'));
  for (const f of ws) {
    const s = src('ws/' + f);
    for (const m of s.matchAll(/^import[^'"]*['"]([^'"]+)['"]/gm)) {
      assert.ok(m[1].startsWith('/vendor/') || m[1].startsWith('./') || /^\.\.\/(model\/|chat-window\.js|chat-copy\.js|chat-md\.js|pretty-open\.js)/.test(m[1]), `ws/${f} imports ${m[1]}`);
    }
    assert.ok(s.split('\n').length <= 1000, `ws/${f} is under the 1000-line cap`);
  }
  for (const f of readdirSync(T).filter((x) => x.endsWith('.js') && x !== 'boot.js')) assert.doesNotMatch(src(f), /['"]\.\/ws\//, `${f} does not load the workspace page`);
});

// D317: a compaction's line says after how long when idleness did it; any other is today's line
test('a compaction\'s line: after how long idle, rounded to hours or days; else as it was', () => {
  const idle = (ms) => W.compactedLine({ messages: 40, reason: 'idle', idleMs: ms });
  assert.equal(W.compactedLine({ messages: 40, budget: 32000 }), 'Earlier turns were summarised');
  assert.equal(W.compactedLine(null), 'Earlier turns were summarised');
  assert.equal(W.compactedLine({ reason: 'idle' }), 'Earlier turns were summarised', 'no idleMs: nothing to say of it');
  assert.equal(idle(9 * 3600e3 + 20 * 60e3), 'Earlier turns were summarised after 9 hours without activity');
  assert.equal(idle(6 * 3600e3), 'Earlier turns were summarised after 6 hours without activity');
  assert.equal(idle(47 * 3600e3), 'Earlier turns were summarised after 47 hours without activity');
  assert.equal(idle(3 * 86400e3 + 5 * 3600e3), 'Earlier turns were summarised after 3 days without activity');
  assert.equal(idle(3600e3), 'Earlier turns were summarised after 1 hour without activity');
  assert.equal(idle(90 * 60e3), 'Earlier turns were summarised after 2 hours without activity');
  assert.equal(idle(30 * 60e3), 'Earlier turns were summarised after 30 minutes without activity');
  assert.ok(!W.compactedLine({ reason: 'idle', idleMs: 9 * 3600e3 }).includes('·'));
});

// D332: the line says why — the budget (with what was in use of it and the budget, each its own element), a budget
// that leaves no room, a person's request, a rest and where its time is set; a step from before D332 reads as it did
test('a compaction\'s line says why, with the numbers; an old step reads as it did', async () => {
  const { installHooks } = await import('./xbn/hooks.mjs');
  installHooks(); // model/rules.js reaches the kit through /vendor/ (xbind's path for web/)
  const R = await import(new URL('model/rules.js', T));
  const budget = { reason: 'budget', budget: 984576, promptTokens: 985210, budgetFrom: 'the workspace\'s setting (1000000), under flash\'s 1048576-token window less 64000', messages: 30, window: 1048576, windowFrom: 'listed', overheadTokens: 31000 };
  assert.equal(W.compactedLine(budget), 'Earlier turns were summarised when the conversation reached its context budget');
  assert.deepEqual(W.compactedFigures(budget), ['985k in use', 'budget 985k']);
  assert.equal(W.compactedFrom(budget), 'Budget: the workspace\'s setting (1000000), under flash\'s 1048576-token window less 64000.');
  assert.equal(W.summarisedLine(budget), 'Earlier turns were summarised when the conversation reached its context budget. Your agent now works from a summary of the dimmed turns above.');
  assert.equal(W.summarisedLine(budget, { figures: true }), 'Earlier turns were summarised when the conversation reached its context budget (985k in use, budget 985k). Your agent now works from a summary of the dimmed turns above.');
  assert.equal(W.summarisedLine(budget, { figures: true, note: false }), 'Earlier turns were summarised when the conversation reached its context budget (985k in use, budget 985k)');
  const tight = { ...budget, tight: true, budget: 26214, promptTokens: 33027, window: 32768 };
  assert.equal(W.summarisedLine(tight), 'Earlier turns were summarised: this model’s window leaves no room beyond your agent’s own instructions, so nearly every turn is. Switch this session to a model with a larger window. Your agent now works from a summary of the dimmed turns above.');
  assert.match(W.summarisedLine({ ...tight, windowFrom: 'admin' }), /larger window, or ask an admin to correct this model’s window in the LLM connector\./);
  assert.deepEqual(W.compactedFigures(tight), ['33k in use', 'budget 26k']);
  const asked = { reason: 'asked', budget: 0, messages: 12 };
  assert.equal(W.summarisedLine(asked), 'Earlier turns were summarised because you asked. Your agent now works from a summary of the dimmed turns above.');
  assert.deepEqual(W.compactedFigures(asked), [], 'a person\'s request shows no budget');
  assert.equal(W.compactedFrom(asked), '');
  const idle = { reason: 'idle', idleMs: 9 * 3600e3, messages: 40, budget: 32000, budgetFrom: 'x' };
  assert.equal(W.summarisedLine(idle), 'Earlier turns were summarised after 9 hours without activity. Set when this happens in Preferences: Summarise a conversation after it has rested. Your agent now works from a summary of the dimmed turns above.');
  assert.deepEqual(W.compactedFigures(idle), []);
  // a step from before D332: no reason, no window — the words it had
  const old = { messages: 40, budget: 32000, budgetFrom: 'default', promptTokens: 40000 };
  assert.equal(W.summarisedLine(old), 'Earlier turns were summarised. Your agent now works from a summary of the dimmed turns above.');
  assert.equal(W.summarisedLine(old, { figures: true }), W.summarisedLine(old));
  assert.deepEqual(W.compactedFigures(old), []);
  assert.equal(W.compactedFrom(old), '');
  assert.equal(W.summarisedLine({ masked: 3 }), 'Earlier turns were summarised', 'a masking-only step: no reader\'s sentence');
  for (const d of [budget, tight, asked, idle, old]) assert.ok(!W.summarisedLine(d, { figures: true }).includes('·'), 'no middot in the new words');
  // the template's own page (and its native view): the same reasons, in its line
  assert.equal(R.compactionWords(budget), 'compacted 30 message(s) into the summary, when the conversation reached its context budget (985k in use, budget 985k)');
  assert.equal(R.compactionWords(tight), 'compacted 30 message(s) into the summary: the model\'s window leaves no room beyond the agent\'s own instructions (33k in use, budget 26k), so nearly every turn is — pick a model with a larger window');
  assert.equal(R.compactionWords(asked), 'compacted 12 message(s) into the summary, because you asked');
  assert.equal(R.compactionWords(idle), 'compacted 40 message(s) into the summary, after 9 hours without activity (set in Config: Summarise after it has rested)');
  assert.equal(R.compactionWords(old), 'compacted 40 message(s) into the summary', 'an old step: as it was');
});

// D332: the context beside the model — in use of the budget — and the model's window with where xbin has it from
test('the strip\'s context and the window\'s words', () => {
  assert.deepEqual(['980', '31k', '985k', '1.05M', '2M', '12M'], [980, 31234, 984576, 1048576, 2000000, 12e6].map(W.tok));
  const listed = { tokens: 984576, inUse: 31234, window: 1048576, windowFrom: 'listed', setting: 1000000 };
  assert.equal(W.windowWords(listed), '1,048,576 tokens, as its provider lists it');
  assert.equal(W.windowWords({ window: 200000, windowFrom: 'admin' }), '200,000 tokens, set by an admin');
  assert.equal(W.windowWords({ tokens: 55000, windowFrom: 'assumed' }), 'not listed by its provider: xbin works within 55,000; an admin can set this model’s window in the LLM connector');
  assert.equal(W.windowWords({ windowFrom: 'unknown' }), 'not known yet');
  assert.equal(W.windowWords({ window: 1048576 }), '', 'a backend before D332 says no source: nothing');
  const c = W.contextChip(listed);
  assert.equal(c.text, '31k of 985k');
  assert.equal(c.title, 'Context: 31,234 tokens in use of a 984,576-token budget. This model’s window: 1,048,576 tokens, as its provider lists it.');
  assert.equal(W.contextChip({ tokens: 0, inUse: 40100, known: false, windowFrom: 'unknown' }).text, '40k in use');
  assert.equal(W.contextChip({ tokens: 0, inUse: 40100, known: false, windowFrom: 'unknown' }).tone, 'unknown');
  assert.equal(W.contextChip({ tokens: 55000, inUse: 31000, windowFrom: 'assumed', assumed: true }).tone, 'assumed');
  assert.equal(W.contextChip({ tokens: 198144, window: 262144, setting: 1000000 }), null, 'a backend before D332 (no inUse): no element');
  assert.equal(W.contextChip(null), null);
  assert.match(W.budgetWords({ tokens: 55000, windowFrom: 'assumed', assumed: true, setting: 1000000 }), /^Keeps up to 55,000 tokens of this conversation — an assumption: this model's provider doesn't list its window/);
  assert.equal(W.budgetWords({ tokens: 198144, window: 262144, setting: 1000000 }), 'Keeps up to 198,144 tokens of this conversation — the workspace\'s setting is 1,000,000, and this model\'s window is 262,144 tokens. Older parts are folded away past that.', 'as before D332');
  assert.match(W.budgetWords({ tokens: 120000, window: 200000, windowFrom: 'admin' }), /this model's window is 200,000 tokens, set by an admin\./);
});

// D239: the web and MCP tools in the connection line, and the cards of what xbin didn't read or run
test('the chip says when the web and MCP tools are on; a web refusal has its card', () => {
  const on = W.chipWords({ tiles: 3, orgs: 1 }, 'h/big', false, false, { web: { state: 'asks' }, mcp: { state: 'off', why: 'off' } });
  assert.equal(on.net, 'web');
  assert.match(on.label, /Reads web pages you approve\.$/);
  assert.equal(W.chipWords({ tiles: 3, orgs: 1 }, 'h/big', false, false, { web: { state: 'on' }, mcp: { state: 'asks' } }).net, 'web · MCP');
  assert.equal(W.chipWords({ tiles: 3, orgs: 1 }, 'h/big').net, '', 'an xbind before D239 says nothing: nothing in the line');
  assert.equal(W.chipWords({ tiles: 3, orgs: 1 }, 'h/big', false, false, { web: { state: 'off' } }).net, '');
  const c = W.refusalCard({ kind: 'web', reason: 'Sales keeps its data off the web.' });
  assert.equal(c.title, 'xbin didn’t read that web page');
  assert.equal(c.text, 'Sales keeps its data off the web.');
  assert.deepEqual(c.ways, ['whatCan']);
});

// D248 review, finding 7: the brief card says who wrote the brief — xbind's update brief, or the agent
test('a brief card says whether xbin or the agent wrote it', async () => {
  const { briefCard, BRIEF_BY_XBIN } = await import('../builtin-templates/agent/ws/words.js');
  const b = { id: 1, tile: 'apps/crm', goal: 'g', doneWhen: 'd', state: 'draft' };
  assert.equal(briefCard({ ...b, xbin: 'update' }).by, BRIEF_BY_XBIN);
  assert.equal(briefCard(b).by, 'Written by your agent');
  assert.equal(briefCard({ ...b, goal: "xbin's update brief — written by xbin" }).by, 'Written by your agent', 'the text never decides it');
});

// A real run (2026-12-14, D329): a request of kind "end" waited, filed in a turn a compaction had summarised; as the
// page opened, its card was nowhere near the bottom. Its filing call was summarised, so (D322) it was placed by its time
// as if the summarised lines were absent — but a step of those turns (the hidden "asked: …" line of the question the
// agent asked first, a finish, a compaction's line) is no message and is never flagged summarised: the card went after
// that step, up among the dimmed turns, outside what the page showed. Not its kind, and not the 100 newest requests.
// What waits keeps the tail (D318), whatever its kind.
test('compose: a request that waits, filed in a summarised turn with a step among it, keeps the tail — every kind', () => {
  const sum = (b) => ({ ...b, summarised: true });
  const blocks = [
    ...[{ k: 'user', id: 'u1', text: 'add a README to the coin tile', created: 1000 },
      tool('a1', 'ask_user', '(asked the user; awaiting their reply)', { created: 1001 })].map(sum),
    { k: 'step', id: 's1', kind: 'ask', detail: { kind: 'ask_user', question: 'Close which terminal?' }, created: 1001 }, // the journal's "asked: …": hidden, never summarised
    ...[{ k: 'user', id: 'u2', text: 'Close both.', created: 1010 },
      tool('se1', 'session_end', 'Pending — request 14 waits for your person.', { created: 1011 }),
      { k: 'assistant', id: 'x1', text: 'One request asks you.', created: 1012 }].map(sum),
    { k: 'step', id: 'f1', kind: 'finish', created: 1013 },
    { k: 'step', id: 'c1', kind: 'compaction', created: 1200 },
    { k: 'user', id: 'u3', text: 'what waits?', created: 2000 }, { k: 'assistant', id: 'x3', text: 'The close of your notes terminal.', created: 2001 },
  ];
  for (const kind of ['end', 'call', 'session', 'template', 'changeset', 'web', 'mcp']) {
    const q = { id: 14, kind, ref: kind === 'changeset' ? '0123456789abcdef01234567' : 'rq-14', callId: 'se1', state: kind === 'changeset' ? 'proposed' : 'pending', createdMs: 1_011_500, ...(kind === 'changeset' ? { plan: true } : {}) };
    const L = compose(blocks, { requests: [q] }, { status: 'idle' }, { words: W.W });
    const where = [...L.at.entries()].filter(([, e]) => (e.after || []).some((b) => b.k === 'ws:req:14')).map(([id]) => id);
    assert.deepEqual([L.tail.map((b) => b.k), where, L.head.map((b) => b.k)], [['ws:req:14'], [], []], `a waiting request of kind ${kind}: at the tail, nowhere else`);
  }
  // decided, it is a record of its turn: at the end of that turn as before (the dimmed one), not the tail
  const D = compose(blocks, { requests: [{ id: 14, kind: 'end', ref: 'rq-14', callId: 'se1', state: 'used', createdMs: 1_011_500 }] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual(D.tail.map((b) => b.k), [], 'a decided end request is not at the tail');
});

// D334: a tile agent's failures on its card and on the update that told of them
test('failures: the card lists what stands and what was resolved within a day, newest first, three at most', () => {
  const now = Date.UTC(2026, 11, 14, 12), MIN = 60e3, DAY = 86400e3;
  const F = (id, o = {}) => ({ id, turn: id, atMs: now - id * MIN, error: `e${id}`, ...o });
  assert.deepEqual(W.failureLines({ status: 'idle' }, now), [], 'a row from before the records: none');
  assert.deepEqual(W.failureLines({ status: 'failed', failures: [F(1)] }, now), [], 'the card\'s own state says its newest failure');
  const one = W.failureLines({ status: 'idle', failures: [F(2, { resolvedMs: now - MIN, resolvedBy: 'preset' })] }, now);
  assert.equal(one.length, 1);
  assert.deepEqual([one[0].error, one[0].mark.word, one[0].mark.tone, one[0].mark.how], ['e2', 'Resolved', 'ok', 'sent on by your agent with xbin’s words']);
  assert.deepEqual(W.failureLines({ status: 'idle', failures: [F(2, { resolvedMs: now - DAY - MIN, resolvedBy: 'person' })] }, now), [], 'resolved more than a day ago: off the card');
  const ended = W.failureLines({ status: 'ended', failures: [F(3)] }, now);
  assert.deepEqual([ended[0].mark.word, ended[0].mark.tone, ended[0].mark.at, ended[0].mark.how], ['Not resolved', 'bad', '', '']);
  const many = W.failureLines({ status: 'idle', failures: [1, 2, 3, 4].map((i) => F(i, { resolvedMs: now - i * 1000, resolvedBy: 'message' })) }, now);
  assert.deepEqual(many.map((l) => l.id), [1, 2, 3]);
  assert.equal(W.failureMark({ resolvedMs: now, resolvedBy: 'who knows' }).how, '', 'a way it doesn\'t know: resolved, without saying who');
  for (const w of Object.values(W.RESOLVED_BY)) assert.ok(!w.includes('·'), w);
});

test('failures: an update that told of one carries its mark, on its line and its folded line', () => {
  const agents = [{ id: 9, failures: [{ id: 1, msgId: 7, resolvedMs: 1, resolvedBy: 'preset' }] }, { id: 10, failures: [{ id: 2, msgId: 7 }, { id: 3, msgId: 0 }] }, { id: 11 }];
  const m = W.updateMarks(agents);
  assert.deepEqual([...m.keys()], [7], 'by the update\'s message id; a failure not told yet has none');
  assert.deepEqual(m.get(7).map((x) => [x.agent, x.mark.word]), [[9, 'Resolved'], [10, 'Not resolved']]);
  assert.equal(W.updateMark(m.get(7)).word, 'Not resolved', 'the folded line: one that stands first');
  assert.equal(W.updateMark([m.get(7)[0]]).word, 'Resolved');
  assert.equal(W.updateMark([]), null);
  assert.equal(W.agentOfLine('tile agent #10 in sales/invoices (OpenCode) failed: «x»'), 10);
  assert.equal(W.agentOfLine('request 3 (start a tile agent): approved'), 0);
});

test('failures: the backend writes every field the page reads of them', () => {
  const src = readFileSync(new URL('_backend/ws_failures.go', T), 'utf8');
  for (const f of ['"atMs"', '"error"', '"msgId,omitempty"', '"resolvedMs,omitempty"', '"resolvedBy,omitempty"']) assert.ok(src.includes(f), f);
  assert.ok(readFileSync(new URL('_backend/ws_routes.go', T), 'utf8').includes('`json:"failures,omitempty"`'));
  for (const k of Object.keys(W.RESOLVED_BY)) assert.ok(src.includes(`"${k}"`) || src.includes(`= "${k}"`) || src.includes(`"preset:"`), k);
});
