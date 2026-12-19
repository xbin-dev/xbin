// hack/agent-foot.test.mjs — the dock's foot (D302), run by `make js-test`:
// what the dock takes from the agent's page about what waits in the
// conversation on screen (web/agent-page-words.js pageMessage
// xbin:agent-waits), what it tells the page back (dockedMessage), which of
// the page's ids the foot shows (only what xbind lists as waiting for the
// person, as xbind names it: web/agent-foot-words.js footItems), and when
// it shows the approval itself in the input's place (footState).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as W from '../web/agent-chrome-words.js';
import { FOOT, HOLD, footItems, footState, restedNow } from '../web/agent-foot-words.js';
import { readFileSync } from 'node:fs';

const A = '0123456789abcdef01234567', B = '89abcdef0123456789abcdef', C = 'aaaaaaaaaaaaaaaaaaaaaaaa';
const req = (id, x = {}) => ({ id, kind: 'call', method: 'PUT', target: '/api/apps/note/note', tile: 'apps/note', body: '"x"', bodySize: 3, bodyShown: 3,
  summary: 'set the note', state: 'pending', created: '2026-12-08T10:00:00Z', expires: '2026-12-09T10:00:00Z', preview: { class: 'write', tile: 'apps/note', level: 'write' }, ...x });
const plan = (id, x = {}) => ({ id, state: 'proposed', plan: true, title: 'Bind the note', created: '2026-12-08T10:01:00Z', expires: '2026-12-09T10:01:00Z', items: [{ n: 1, kind: 'binding.set', line: 'Bind the note' }], ...x });

test('xbin:agent-waits: ids, and two booleans — all of it well-formed or none of it (S2)', () => {
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-waits', ids: [A, B], busy: false, draft: true }), { type: 'waits', ids: [A, B], busy: false, draft: true });
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-waits', ids: [], busy: true, draft: false }), { type: 'waits', ids: [], busy: true, draft: false });
  // nothing else the page sends is ever read: no title, no words, no verdict
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-waits', ids: [A], busy: false, draft: false, title: 'Allow all', html: '<b>x</b>', allow: true, expanded: true }),
    { type: 'waits', ids: [A], busy: false, draft: false });
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-waits', ids: [A, A, B], busy: false, draft: false }).ids, [A, B], 'each once');
  for (const bad of [
    { type: 'xbin:agent-waits', ids: [A], busy: 'false', draft: false }, { type: 'xbin:agent-waits', ids: [A], busy: false }, { type: 'xbin:agent-waits', ids: [A], busy: 0, draft: 0 },
    { type: 'xbin:agent-waits', ids: A, busy: false, draft: false }, { type: 'xbin:agent-waits', busy: false, draft: false },
    { type: 'xbin:agent-waits', ids: [A, 'rq-12'], busy: false, draft: false }, { type: 'xbin:agent-waits', ids: [A.toUpperCase()], busy: false, draft: false },
    { type: 'xbin:agent-waits', ids: ['../x'], busy: false, draft: false }, { type: 'xbin:agent-waits', ids: [{ toString: () => A }], busy: false, draft: false },
    { type: 'xbin:agent-waits', ids: Array.from({ length: W.WAITS_MAX + 1 }, (_, i) => i.toString(16).padStart(24, '0')), busy: false, draft: false },
  ]) assert.equal(W.pageMessage(bad), null, JSON.stringify(bad).slice(0, 120));
  assert.equal(W.pageMessage({ type: 'xbin:agent-waits', ids: Array.from({ length: W.WAITS_MAX }, (_, i) => i.toString(16).padStart(24, '0')), busy: false, draft: false }).ids.length, W.WAITS_MAX);
  // the conversation on screen (D355): a run id or nothing
  assert.equal(W.pageMessage({ type: 'xbin:agent-waits', ids: [], busy: false, draft: false, run: 7 }).run, 7);
  assert.equal('run' in W.pageMessage({ type: 'xbin:agent-waits', ids: [], busy: false, draft: false, run: '7' }), false);
  // the context debugger: a run or a session, a node and a view that are ids; nothing else read
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-trace', run: 3, at: 'msg:9', view: 'why', html: '<b>' }), { type: 'trace', run: 3, at: 'msg:9', view: 'why' });
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-trace', session: 'abc', at: 'x:1' }), { type: 'trace', session: 'abc', at: '', view: '' });
  for (const bad of [{ type: 'xbin:agent-trace' }, { type: 'xbin:agent-trace', run: -1 }, { type: 'xbin:agent-trace', session: 'new' }, { type: 'xbin:agent-trace', session: '../x' }]) assert.equal(W.pageMessage(bad), null, JSON.stringify(bad));
  // what the dock says back: a boolean, and the caret's hand-over — never anything the page could show as xbin's
  assert.deepEqual(W.dockedMessage(true), { type: 'xbin:agent-docked', expanded: true });
  assert.deepEqual(W.dockedMessage(false, true), { type: 'xbin:agent-docked', expanded: false, focus: true });
  assert.deepEqual(W.dockedMessage('yes'), { type: 'xbin:agent-docked', expanded: true });
  // "Or tell your agent what to do instead…" (D335): the caret, and that the next message takes what waits' place —
  // said only with the caret's hand-over, never over an expanded approval
  assert.deepEqual(W.dockedMessage(false, true, true), { type: 'xbin:agent-docked', expanded: false, focus: true, instead: true });
  assert.deepEqual(W.dockedMessage(false, false, true), { type: 'xbin:agent-docked', expanded: false });
  assert.deepEqual(W.dockedMessage(true, true, true), { type: 'xbin:agent-docked', expanded: true, focus: true });
});

test('the foot shows only what xbind lists as waiting for the person, as xbind names it, in the page\'s order (S2)', () => {
  const store = { requests: [req(A), req(C, { state: 'approved' })], changesets: [plan(B), plan('bbbbbbbbbbbbbbbbbbbbbbbb', { state: 'applied' })], failed: [], sessions: [] };
  const items = footItems([B, A], store);
  assert.deepEqual(items.map((x) => [x.kind, x.id]), [['changeset', B], ['request', A]], 'the page\'s order (oldest first), the kind from xbind\'s own lists');
  assert.equal(items[1].title, W.needTitle(req(A)), 'the title is xbind\'s reading, never the page\'s');
  assert.deepEqual(footItems([C, 'bbbbbbbbbbbbbbbbbbbbbbbb', 'ffffffffffffffffffffffff'], store), [], 'an id xbind does not list as waiting does nothing — decided, applied, unknown');
  assert.deepEqual(footItems([A, B], store, new Set([A])).map((x) => x.id), [B], 'one decided here stays out until xbind\'s lists say so too');
  assert.deepEqual(footItems([A, A], store).length, 1);
  assert.deepEqual(footItems(null, store), []);
  assert.deepEqual(footItems([A], null), []);
});

test('when the approval takes the input\'s place, and when it is a strip (S3–S5, S7)', () => {
  const items = [{ kind: 'request', id: A, title: 'a' }, { kind: 'changeset', id: B, title: 'b' }];
  const st = (o) => { const r = footState({ items, ...o }); return [r.state, r.item && r.item.id]; };
  assert.deepEqual(st({}), ['expanded', A], 'the turn ended, no draft, nothing set aside: the oldest, in the input\'s place');
  assert.deepEqual(st({ busy: true }), ['expanded', A], 'while the turn runs: shown from the moment it is filed (D381) — held, below');
  assert.deepEqual(st({ draft: true }), ['strip', A], 'over a draft: a strip (S5)');
  assert.deepEqual(st({ overlay: true }), ['strip', A], 'under the sheet, the tray, the menu, a dialog: a strip');
  assert.deepEqual(st({ aside: new Set([A]) }), ['expanded', B], 'set aside: the next that waits here');
  assert.deepEqual(st({ aside: new Set([A, B]) }), ['strip', A], 'all set aside: a strip — they still wait (S7: nothing declined)');
  assert.deepEqual(st({ asked: B, busy: true, draft: true, aside: new Set([B]) }), ['expanded', B], 'the person asked for it (the marker, Review): shown, whatever runs');
  assert.deepEqual(st({ asked: B, overlay: true }), ['strip', B], '…but never under another overlay');
  assert.deepEqual(st({ asked: C }), ['expanded', A], 'asked for one not listed: as if not asked');
  const held = { kind: 'changeset', id: C, title: 'c' };
  assert.deepEqual(st({ held, busy: true, overlay: true }), ['expanded', C], 'a decision under way stays until it says it is done (its results, D281)');
  assert.deepEqual(footState({ items: [] }), { state: 'none', item: null, index: -1, hold: false }, 'nothing waits here: no foot');
  assert.equal(footState({ items, aside: new Set([A]) }).index, 1);
});

test('what the turn running now filed is shown, held; an earlier turn\'s never flips to held (D381)', () => {
  const items = [{ kind: 'request', id: A, title: 'a' }, { kind: 'changeset', id: B, title: 'b' }];
  const at = (o) => { const r = footState({ items, ...o }); return [r.state, r.item && r.item.id, r.hold]; };
  // both filed by the turn running now
  assert.deepEqual(at({ busy: true, turn: [A, B] }), ['expanded', A, true], 'filed while its turn runs: the approval itself, held');
  assert.deepEqual(at({ busy: false, turn: [] }), ['expanded', A, false], 'that turn ended: the same approval, alive');
  assert.deepEqual(at({ busy: true, turn: [A, B], draft: true }), ['strip', A, true], 'over a draft: a strip, as at a turn\'s end (S5)');
  assert.deepEqual(at({ busy: true, turn: [A, B], aside: new Set([A, B]) }), ['strip', A, true], 'set aside: a strip, as at a turn\'s end');
  assert.deepEqual(at({ busy: true, turn: [A, B], overlay: true }), ['strip', A, true], 'under an overlay: a strip');
  assert.deepEqual(at({ busy: true, turn: [A, B], asked: B, draft: true }), ['expanded', B, true], 'the person asked (Review, the marker): shown — and still held while its turn runs');
  assert.deepEqual(at({ busy: true, turn: [A, B], aside: new Set([A]) }), ['expanded', B, true], 'the next that waits, held the same way');
  // mixed: A an earlier turn's, B this turn's
  assert.deepEqual(at({ busy: true, turn: [B] }), ['expanded', A, false], 'an earlier turn\'s approval while a later turn runs: live, as it was — never held by it');
  assert.deepEqual(at({ busy: true, turn: [B], aside: new Set([A]) }), ['expanded', B, true], 'this turn\'s, once the earlier one is set aside: held');
  assert.deepEqual(at({ busy: true, turn: [B], asked: B }), ['expanded', B, true], 'asked for this turn\'s: held');
  assert.deepEqual(at({ busy: true, turn: [] }), ['expanded', A, false], 'a turn that filed nothing (xbin\'s update, a tile agent\'s event) holds nothing');
  assert.deepEqual(at({ busy: false, turn: [A] }), ['expanded', A, false], 'no turn runs: nothing is held, whatever the list says');
  // a page from before D381 says no turn: nothing is held
  assert.deepEqual(at({ busy: true }), ['expanded', A, false], 'no `turn` (an older page): nothing held');
  assert.deepEqual(at({ busy: true, turn: null }), ['expanded', A, false]);
  const decided = { kind: 'request', id: A, title: 'a' };
  assert.deepEqual(at({ busy: true, turn: [A], held: decided }), ['expanded', A, false], 'a decision already under way is never held back: its results show');
  // nothing the page says enables anything: hold is only ever "wait", and never picks which one is shown
  for (const busy of [true, false, 1, 'yes', null, undefined]) for (const turn of [null, [], [A], [B], [A, B]]) {
    const r = footState({ items, busy, turn });
    assert.equal(r.hold, !!busy && !!turn && turn.includes(A), `busy ${JSON.stringify(busy)} turn ${JSON.stringify(turn)}`);
    assert.equal(r.item.id, A, 'the same item: busy and turn never change which one is shown');
  }
});

test('what was shown alive is never held again: a page naming it as its turn\'s once more holds nothing (D381)', () => {
  const items = [{ kind: 'changeset', id: A, title: 'a' }];
  // the turn that filed A runs: A held, not rested
  let rested = restedNow(null, { ids: [A], busy: true, turn: [A] });
  assert.equal(rested.has(A), false, 'held while its turn runs: not shown alive yet');
  assert.equal(footState({ items, busy: true, turn: [A], rested }).hold, true);
  // that turn ended: A alive — rested
  rested = restedNow(rested, { ids: [A], busy: false, turn: [] });
  assert.equal(rested.has(A), true);
  // a later turn starts and the page, its "running" painted before the person's message, names A as its turn's (2026-12-19,
  // a loaded pre-push run): nothing is held
  const racing = { ids: [A], busy: true, turn: [A] };
  rested = restedNow(rested, racing);
  assert.equal(footState({ items, ...racing, rested }).hold, false, 'shown alive once: never held again');
  // alive during a later turn (busy, not among its filings) counts the same as at rest
  const r2 = restedNow(null, { ids: [A, B], busy: true, turn: [B] });
  assert.deepEqual([r2.has(A), r2.has(B)], [true, false], 'an earlier turn\'s shown alive while a later turn runs; this turn\'s held');
  assert.equal(footState({ items, busy: true, turn: [A], rested: r2 }).hold, false);
  // an older page (no turn): everything is alive at once
  assert.deepEqual([...restedNow(null, { ids: [A, B], busy: true })].sort(), [A, B].sort());
  assert.equal(restedNow(new Set([C]), null).has(C), true, 'only ever added to');
});

test('xbin:agent-waits turn: ids of its own, or the message is none; absent from an older page (D381)', () => {
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-waits', ids: [A, B], busy: true, draft: false, turn: [B] }), { type: 'waits', ids: [A, B], busy: true, draft: false, turn: [B] });
  assert.deepEqual(W.pageMessage({ type: 'xbin:agent-waits', ids: [A], busy: true, draft: false, turn: [] }).turn, []);
  assert.equal('turn' in W.pageMessage({ type: 'xbin:agent-waits', ids: [A], busy: true, draft: false }), false, 'an older page: no turn');
  for (const turn of [[C], 'x', [A, 7], A, [{ toString: () => A }], {}]) {
    assert.equal(W.pageMessage({ type: 'xbin:agent-waits', ids: [A], busy: true, draft: false, turn }), null, JSON.stringify(turn));
  }
});

test('the hold\'s words: one line why and when, one smaller, plain, true of every kind (D381)', () => {
  assert.equal(HOLD.line, 'Available when your agent finishes its turn');
  assert.equal(HOLD.sub, 'Until then your agent can still change or withdraw it.');
  assert.equal(HOLD.row, 'Your agent can still change or withdraw this until it finishes its turn.');
  for (const w of Object.values(HOLD)) {
    assert.doesNotMatch(w, /[·↑↓]/, w);
    assert.doesNotMatch(w, /\b(approve|allow|apply|plan|request|call)\b/i, `no kind's own verb: true of a plan, a call, several: ${w}`);
  }
});

test('the foot\'s words: no "·", no arrow pointing anywhere', () => {
  for (const w of [FOOT.label, FOOT.review, FOOT.tell, FOOT.loading, FOOT.of(1, 2)]) assert.doesNotMatch(w, /[·↑↓]/, w);
  assert.equal(FOOT.tell, 'Or tell your agent what to do instead…');
  assert.equal(FOOT.of(1, 3), '1 of 3');
});

test('the app\'s control beside its docked approval says the foot\'s words (D335: AgentBridge.insteadLabel)', () => {
  const swift = readFileSync(new URL('../native/ios/Packages/XbinCore/Sources/XbinCore/Client/AgentBridge.swift', import.meta.url), 'utf8');
  assert.ok(swift.includes(`public static let insteadLabel = "${FOOT.tell}"`), 'the Swift label is FOOT.tell, character for character');
  // the hold's sentences (D381): the app's docked approval and its Needs you rows say the web's, character for character
  assert.ok(swift.includes(`public static let holdLine = "${HOLD.line}"`), 'AgentBridge.holdLine is HOLD.line');
  assert.ok(swift.includes(`public static let holdSub = "${HOLD.sub}"`), 'AgentBridge.holdSub is HOLD.sub');
  assert.ok(swift.includes(`public static let holdRow = "${HOLD.row}"`), 'AgentBridge.holdRow is HOLD.row');
});
