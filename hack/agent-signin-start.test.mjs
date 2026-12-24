// hack/agent-signin-start.test.mjs — approving a start is accepting the
// saved sign-in its sheet names (D268): web/agent-start-words.js,
// agent-row-words.js, agent-chrome-words.js approveBody, agent-signins.js
// offerWords. Where xbind says so (preview.session.signInWithStart) there
// is no tick: the sheet and the row say, warned, that the session runs on
// the sign-in, and Start sends the word that makes it the acceptance — held
// to the sign-in shown (seen.signInId). "Start without my sign-in" is the
// sheet's. A request without the flag (filed by an older xbind) keeps its
// tick (hack/agent-row-words.test.mjs). Run with `make js-test`.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as R from '../web/agent-row-words.js';
import * as S from '../web/agent-start-words.js';
import { approveBody, clipText } from '../web/agent-chrome-words.js';
import { homeBody, offerWords } from '../web/agent-signins.js';
import * as P from '../web/agent-plan-words.js';

const at = (s) => `2026-11-30T${s}Z`;
const harnesses = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none', signIn: 'connector', signInId: 'si_1',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] },
{ id: 'codex', name: 'Codex', defaultMode: 'agent', modelsKnown: false, net: 'none', signIn: 'connector', modes: [{ id: 'agent', name: 'Agent', asks: false }], models: [{ id: '' }] }];
const start = (s = {}, o = {}) => ({ id: 'rq_s', kind: 'session', state: 'pending', method: 'POST', target: '/api/xbin/term/sessions', tile: 'apps/eui', bodyShown: true,
  body: JSON.stringify({ cwd: 'apps/eui', kind: 'agent', prompt: 'Goal: tic tac toe' }), created: at('10:01:00'), expires: at('23:00:00'),
  preview: { class: 'session', tile: 'apps/eui', session: { tile: 'apps/eui', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
    signIn: 'connector', signInId: 'si_1', signInWithStart: true, prompt: 'Goal: tic tac toe', choices: { harnesses }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } }, ...o });
const noDot = (v, what) => assert.ok(!JSON.stringify(v).includes('·'), `${what}: no "·" in what a person reads`);
// the sheet's Allow for ticks, as bx-agent-approve.js builds it
const sheet = (r, ticks = {}) => { const pick = S.pickOf(r); return S.sheetBody(r, pick, clipText('Goal: tic tac toe').text, homeBody(r, ticks, S.allowBase(r, pick, 'once', '', ticks))); };

test('the sign-in a start names is accepted by its Start: no tick, the word, held to the sign-in shown', () => {
  const r = start(), pick = S.pickOf(r);
  assert.deepEqual(S.signinWith(r, pick), { id: 'si_1', name: 'Claude Code', trust: null });
  assert.equal(S.signinTick(r, pick), null, 'no tick to make');
  assert.equal(S.signinDecision(r, pick), false, 'nothing left for the sheet alone to decide');
  const body = sheet(r);
  assert.ok(body.knows.includes(S.SIGNIN_START) && body.seen.signInId === 'si_1' && !('signin' in body), JSON.stringify(body));
  // "Start without my sign-in": said, and nothing else changes
  const out = sheet(r, { without: true });
  assert.ok(out.signin === false && out.knows.includes(S.SIGNIN_START) && out.seen.signInId === 'si_1', JSON.stringify(out));
  // a pick that names no sign-in: the word is still said, and seen says none
  const cx = S.choose(pick, r, 'harness', 'codex');
  assert.equal(S.signinWith(r, cx), null);
  const cb = S.sheetBody(r, cx, 'Goal: tic tac toe', S.allowBase(r, cx, 'once', '', {}));
  assert.ok(cb.knows.includes(S.SIGNIN_START) && cb.seen.signInId === '' && !('signin' in cb), JSON.stringify(cb));
});

test('a start without the flag (an older xbind filed it) keeps its tick', () => {
  const r = start({ signInWithStart: undefined }), pick = S.pickOf(r);
  assert.equal(S.signinWith(r, pick), null);
  assert.equal(S.signinTick(r, pick).id, 'si_1');
  assert.ok(!sheet(r).knows.includes(S.SIGNIN_START));
});

test('a pending row of Approvals offers Start with the warning, and the sheet\'s body', () => {
  const r = start(), a = R.rowAllow(r);
  assert.equal(a.kind, 'start');
  assert.equal(a.tick, undefined, 'no tick on the row');
  assert.deepEqual(a.signin, { id: 'si_1', name: 'Claude Code', ...withWords('Claude Code') });
  assert.deepEqual(S.withSeenText(a.body, a.text), sheet(r), 'the row and the sheet: one body');
  noDot(a, 'a start\'s row with its sign-in');
  // with a trust line, the trust is a separate answer: Deny and Review… on the row
  assert.equal(R.rowAllow(start({ signInTrust: { basis: 'b', tile: 'apps/eui', ownerKind: 'person', owner: 'bob', allowed: true } })), null);
});

function withWords(name) {
  const w = offerWords({ name });
  return { fact: w.fact, risk: w.risk };
}

test('the words: a fact, the risk, the opt-out; no tick line', () => {
  const w = offerWords({ name: 'Claude Code', without: 'connector' });
  assert.equal(w.fact, 'This session runs on your Claude Code sign-in.');
  assert.equal(w.risk, 'Your workspace agent directs it and reads what it prints, so what it tells the coding agent could expose your sign-in.');
  assert.equal(w.optOut, 'Start without my sign-in');
  assert.equal(w.optedOut, "Starts without your sign-in. Runs on the workspace's model.");
  assert.equal(w.optIn, 'Use my sign-in');
  noDot(w, 'the sign-in words');
});

test('opting out where the coding agent would then start signed out says so', () => {
  const needed = (o = {}) => ({ signIn: 'needed', choices: { harnesses: [{ ...harnesses[0], signIn: 'needed', ...o }, harnesses[1]] }, ...o });
  const r = start(needed()), pick = S.pickOf(r);
  assert.equal(S.signedOutStart(r, pick, {}), '', 'on the sign-in: signed in');
  assert.equal(S.signedOutStart(r, pick, { without: true }), 'Claude Code');
  assert.equal(R.rowAllow(r).signin.id, 'si_1', 'the row starts it on the sign-in');
  // nothing to name and nothing serves it: a sign-in first, as before
  assert.equal(R.rowAllow(start(needed({ signInId: '' }))), null);
  assert.equal(S.SIGNED_OUT.without('Claude Code'), "Without your sign-in Claude Code would start signed out, and your workspace agent can't sign it in. Started signed out, it waits for you to sign in, its brief held until you do.");
});

test('a continue carries its session\'s own sign-in: no word, no warning', () => {
  const r = start({ continue: { session: 's1', provider: 'claude', providerName: 'Claude Code', mode: 'auto', signInId: 'si_1' } });
  const pick = S.pickOf(r);
  assert.equal(S.signinWith(r, pick), null);
  const b = S.sheetBody(r, pick, 'Goal: tic tac toe', S.allowBase(r, pick, 'once', '', {}));
  assert.ok(!b.knows.includes(S.SIGNIN_START) && !('signin' in b), JSON.stringify(b));
});

test('"accepting 6 times is not great": a plan\'s start lines that name the sign-in start ticked, warned, and one Apply accepts them all', () => {
  const line = (n, s = {}) => ({ n, kind: 'agent.start', line: `Start a tile agent in apps/t${n}`, start: { tile: `apps/t${n}`, provider: 'claude', providerName: 'Claude Code', mode: 'auto', signInWithStart: true, ...s } });
  const trust = { basis: 'b', tile: 'apps/t4', ownerKind: 'org', owner: 'sales', allowed: true };
  const cs = { id: 'cs1', plan: true, state: 'proposed', items: [line(1, { signInId: 'si_1' }), line(2, {}), line(3, { signInId: 'si_1', signInWithStart: undefined }),
    line(4, { signInId: 'si_1', signInTrust: trust }), line(5, { signInId: 'si_2' }), { ...line(6, { signInId: 'si_1' }), warnings: ['QUOTA: it spends the workspace\'s quota'] }] };
  assert.deepEqual(P.planTicks(cs), [1, 2, 3, 5], 'a line on the sign-in starts ticked like any line without a warning — a trust answer or a real warning keeps it unticked');
  assert.deepEqual(P.signinLines(cs, [1, 2, 3, 5], {}), { signin: [1, 5], trust: [], seen: { 1: { signInId: 'si_1' }, 5: { signInId: 'si_2' } } },
    'applied, each line on the sign-in is sent as accepted, with the sign-in its review showed');
  assert.deepEqual(P.signinLines(cs, [1, 2, 5], { 1: { without: true } }), { signin: [5], trust: [], seen: { 5: { signInId: 'si_2' } } }, 'opted out: that line starts without it');
  assert.deepEqual(P.signinLines(cs, [3], { 3: { signin: true } }), { signin: [3], trust: [], seen: { 3: { signInId: 'si_1' } } }, 'an older xbind\'s line: its own tick');
  assert.deepEqual(P.signinLines(cs, [3], {}), { signin: [], trust: [], seen: {} });
  // the footer, beside Apply: how many of the ticked lines run on the sign-in — a line that asks for trust only with it
  assert.equal(P.signinCount(cs, [1, 2, 3, 5], {}), 2);
  assert.equal(P.signinCount(cs, [1, 4, 5], {}), 2, 'the trust line unticked: that line starts without the sign-in');
  assert.equal(P.signinCount(cs, [1, 4, 5], { 4: { trust: true } }), 3);
  assert.equal(P.signinCount(cs, [1, 5], { 5: { without: true } }), 1);
  assert.equal(P.SIGNIN_FOOT(3), '3 of the ticked lines run on your sign-in');
  assert.equal(P.SIGNIN_FOOT(1), '1 of the ticked lines runs on your sign-in');
  // ticking such a line is an ordinary tick: Apply is the acceptance (and waits again when the count moves)
  assert.ok(P.canTick(cs, [], cs.items[0]));
  noDot([P.SIGNIN_FOOT(2)], 'the footer');
});
