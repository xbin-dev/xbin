// hack/agent-row-words.test.mjs — what a row of "Waiting for you" lets its
// person decide (D266): web/agent-row-words.js. A row offers Allow only
// where it shows everything the approval binds, and allows exactly what the
// sheet would as it first shows; Deny is on every row that decides. Run with
// `make js-test`.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as R from '../web/agent-row-words.js';
import * as S from '../web/agent-start-words.js';
import { approveBody, clipText, sends } from '../web/agent-chrome-words.js';
import { homeBody } from '../web/agent-signins.js';

const at = (s) => `2026-11-29T${s}Z`;
// a request's bodySize is its body's, in bytes — unless the case says otherwise
const sized = (r, o = {}) => ({ ...r, bodySize: 'bodySize' in o ? o.bodySize : Buffer.byteLength(r.body || '') });
const call = (o = {}, p = {}) => sized({ id: 'rq_c', kind: 'call', state: 'pending', method: 'POST', target: '/api/apps/mail/send', tile: 'apps/mail', contentType: 'application/json',
  body: '{"to":"ana","text":"Lunch at one?"}', bodyShown: true, created: at('10:00:00'), expires: at('23:00:00'),
  preview: { class: 'tile-write', reversible: false, tile: 'apps/mail', owner: 'user:ada', level: 'write', role: 'writer', standing: { call: 'x', tile: 'y' }, ...p }, ...o }, o);
const harnesses = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }, { id: 'bypassPermissions', name: 'Bypass permissions', asks: false, explicit: true }],
  models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] }];
const start = (s = {}, o = {}) => ({ id: 'rq_s', kind: 'session', state: 'pending', method: 'POST', target: '/api/xbin/term/sessions', tile: 'apps/eui', bodyShown: true,
  body: JSON.stringify({ cwd: 'apps/eui', kind: 'agent', prompt: 'Goal: tic tac toe' }), created: at('10:01:00'), expires: at('23:00:00'),
  preview: { class: 'session', tile: 'apps/eui', session: { tile: 'apps/eui', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
    signIn: 'connector', prompt: 'Goal: tic tac toe', choices: { harnesses }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } }, ...o });
const tmpl = (o = {}, c = {}) => sized({ id: 'rq_t', kind: 'template', state: 'pending', method: 'POST', target: '/api/xbin/templates/new', user: 'ada', body: '{"source":"counter-go","path":"apps/tally"}',
  bodyShown: true, preview: { class: 'template', reversible: false, create: { template: 'counter-go', path: 'apps/tally', owner: 'user:ada', ...c } }, ...o }, o);
const web = (p = {}) => ({ id: 'rq_w', kind: 'web', state: 'pending', method: 'POST', target: '/api/xbin/delegate/web/fetch', body: '{"url":"https://status.example.com/x"}', bodyShown: true, bodySize: 38,
  preview: { class: 'web', url: 'https://status.example.com/x', host: 'status.example.com', orgs: ['sales'], why: 'This conversation holds data of Sales', reversible: false, ...p } });
const mcp = (p = {}) => ({ id: 'rq_m', kind: 'mcp', state: 'pending', method: 'POST', target: '/api/xbin/delegate/mcp/call', tile: 'apps/dice', body: '{"server":"apps/dice","tool":"wipe","arguments":{"table":"main"}}',
  bodyShown: true, bodySize: 64, preview: { class: 'mcp', tile: 'apps/dice', server: 'apps/dice', serverName: 'Dice', tool: 'wipe', title: 'Wipe', description: 'Clears it.', readOnly: false,
    arguments: '{\n  "table": "main"\n}', reversible: false, pin: { hash: 'h' }, changed: [], standing: { tool: 'wipe again' }, ...p } });
const noDot = (v, what) => assert.ok(!JSON.stringify(v).includes('·'), `${what}: no "·" in what a person reads`);

test('a tile call: its call line whole, its body in the box; Allow once sends what the sheet sends', () => {
  const r = call(), a = R.rowAllow(r);
  assert.deepEqual([a.kind, a.title, a.line, a.text, a.label, a.textLabel], ['call', 'Approve a change to Mail', 'POST /api/apps/mail/send', r.body, 'Allow once', 'Sends']);
  assert.deepEqual(S.withSeenText(a.body, a.text), S.sheetBody(r, null, sends(r).text, approveBody(r, 'once')), 'the row and the sheet: one body');
  assert.deepEqual(S.withSeenText(a.body, a.text), { grant: 'once', knows: ['seen-text'], seen: { textLen: 35 } });
  noDot(a, 'a call\'s row');
  // a call with no body: nothing to show, nothing to say of it
  const none = R.rowAllow(call({ body: '', contentType: '' }));
  assert.deepEqual([none.text, none.seenText, none.empty], ['', false, 'nothing: the call has no body']);
  assert.deepEqual(S.sheetBody(call({ body: '', bodySize: 0 }), null, '', approveBody(call(), 'once')), { grant: 'once' });
});

test('a call the row can\'t show whole, or the sheet says more of: no Allow on the row', () => {
  for (const [why, r] of [
    ['a body nobody can read', call({ bodyBinary: true, bodyShown: false, body: '' }, { body: { binary: true, size: 9, sha256: 'x' } })],
    ['a body not all there', call({ bodySize: 900 })],
    ['hidden characters in the body', call({ body: '{"t":"pay ‮evil"}', bodySize: 18 })],
    ['hidden characters in the path', call({ target: '/api/apps/mail/s​end' })],
    ['another content type', call({ contentType: 'application/x-www-form-urlencoded' })],
    ['a warning', call({}, { warnings: ['PUBLIC: anyone'] })],
    ['a conversation that read the web', call({}, { readWeb: true })],
    ['a preview that says more than a call\'s', call({}, { host: 'evil.example' })],
    ['not a write to a tile', call({}, { class: 'admin' })],
    ['not pending', call({ state: 'approved' })],
  ]) assert.equal(R.rowAllow(r), null, why);
});

test('a tile agent\'s start: as its sheet preselects it — Start never ticks a sign-in, remembers nothing', () => {
  const r = start(), a = R.rowAllow(r);
  assert.deepEqual([a.kind, a.title, a.label, a.line, a.text], ['start', 'Start a tile agent in Eui', 'Start', 'apps/eui', 'Goal: tic tac toe']);
  assert.deepEqual(a.chips, ['Claude Code', 'model sonnet', 'mode Auto', 'acts without asking']);
  assert.deepEqual(a.parts, ['Its model only. No internet.', 'It can call the tile APIs this tile is granted.', 'Written by your agent']);
  const pick = S.pickOf(r);
  const sheet = S.sheetBody(r, pick, clipText('Goal: tic tac toe').text, approveBody(S.picked(r, pick), 'once'));
  assert.deepEqual(S.withSeenText(a.body, a.text), sheet, 'the row and the sheet: one body');
  assert.deepEqual(sheet, { grant: 'once', knows: ['continue', 'seen-text'], seen: { signInId: '', net: 'none', textLen: 17 }, harness: 'claude', model: 'sonnet', mode: 'auto' });
  assert.ok(!('remember' in sheet) && !('signin' in sheet));
  noDot(a, 'a start\'s row');
  // xbin's own update brief: by xbind's word, its opening moved after the goal (rowText)
  assert.equal(R.rowAllow(start({ briefBy: 'xbin' })).byXbin, true);
  // a fresh home here, no question: said on the row
  assert.ok(R.rowAllow(start({ home: { mode: 'fresh' } })).parts.includes('A fresh home here: nothing from your home is visible to this tile.'));
});

test('a start whose one sign-in decision is the saved sign-in\'s tick: the row draws that tick, unticked, and Start sends what the sheet sends with it either way (D267)', () => {
  const r = start({ signInId: 'si_1' }), a = R.rowAllow(r), pick = S.pickOf(r);
  assert.equal(a.kind, 'start');
  assert.deepEqual(a.tick && { id: a.tick.id, name: a.tick.name, line: a.tick.line, out: a.tick.out }, { id: 'si_1', name: 'Claude Code', line: 'Use my Claude Code sign-in for this session', out: '' });
  assert.equal(a.tick.warn, 'Your workspace agent directs this session: what it tells the coding agent could expose your sign-in.', "the sheet's own warning");
  // the sheet's Allow, each tick state: allowBase, its Home answer (none here), the pick and the brief on screen
  const sheet = (ticks) => S.sheetBody(r, pick, clipText('Goal: tic tac toe').text, homeBody(r, ticks, S.allowBase(r, pick, 'once', '', ticks)));
  assert.deepEqual(S.withSeenText(a.body, a.text), sheet({}), 'unticked: the row and the sheet, one body');
  assert.deepEqual(S.withSeenText(a.tick.body, a.text), sheet({ signin: true }), 'ticked: the row and the sheet, one body');
  assert.ok(!('signin' in a.body) && a.tick.body.signin === true && a.body.seen.signInId === 'si_1' && a.tick.body.seen.signInId === 'si_1');
  assert.ok(!('remember' in a.tick.body) && !('trust' in a.tick.body), 'the tick alone: nothing remembered, no trust');
  noDot(a, 'a start\'s row with its tick');
  // signed out without it: the row says so in one short line, and Start waits for the tick (start signed out: the sheet's)
  const out = R.rowAllow(start({ signIn: 'needed', signInId: 'si_1' }));
  assert.equal(out.tick.out, 'Claude Code');
  assert.equal(S.SIGNED_OUT.row('Claude Code'), 'Claude Code would start signed out. Tick your sign-in to start it here.');
  assert.equal(S.signedOutStart(start({ signIn: 'needed', signInId: 'si_1' }), pick, { signin: true }), '', 'ticked, it starts signed in');
  noDot(S.SIGNED_OUT.row('Claude Code'), 'the row\'s signed-out line');
  // the tick names the pick's own sign-in: switched to a coding agent that offers none, no tick
  const two = start({ signInId: 'si_1', choices: { harnesses: [...harnesses, { id: 'codex', name: 'Codex', defaultMode: 'auto', modes: [{ id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }] }] } });
  assert.equal(S.signinTick(two, pick).id, 'si_1');
  assert.equal(S.signinTick(two, { ...pick, harness: 'codex', mode: 'auto', model: '' }), null);
});

test('a start that would begin signed out with no saved sign-in to tick: Deny and Review…, and the row says why', () => {
  const r = start({ signIn: 'needed' });
  assert.equal(R.rowAllow(r), null);
  assert.equal(R.rowHold(r), "Claude Code isn't signed in here — Review… to sign in");
  assert.equal(R.rowHold(start()), '', 'runs on the connector: nothing to say');
  assert.equal(R.rowHold(start({ signIn: 'needed', signInId: 'si_1', signInTrust: { basis: 'b' } })), '', 'a sign-in to tick (with its trust line): the sheet asks');
  const [row] = R.rows({ state: { workspace: true }, requests: [r], failed: [], changesets: [], sessions: [] });
  assert.deepEqual([row.deny, !!row.allow, row.hold], ['Deny', false, "Claude Code isn't signed in here — Review… to sign in"]);
  noDot(row.hold, 'the hold line');
});

test('a start whose sheet asks a choice the row can\'t: Deny and Review… only', () => {
  for (const [why, s, o] of [
    ['a sign-in first', { signIn: 'needed' }],
    ['a trust line', { signInTrust: { basis: 'b' } }],
    ['the saved sign-in\'s tick and its trust line', { signInId: 'si_1', signInTrust: { basis: 'b' } }],
    ['the saved sign-in\'s tick and a bypass mode', { signInId: 'si_1', mode: 'bypassPermissions' }],
    ['the saved sign-in\'s tick and a Home question', { signInId: 'si_1', home: { mode: 'fresh', trust: { basis: 'b' } } }],
    ['a Home question', { home: { mode: 'fresh', trust: { basis: 'b' } } }],
    ['a bypass mode the agent suggested', { modeNotTaken: 'bypassPermissions' }],
    ['a model the agent suggested that xbin couldn\'t take (D380)', { modelNotTaken: "Your agent suggested sonnet, which isn't offered for Codex here." }],
    ['a coding agent the agent named, its mode held to asking (D380)', { modeHeld: 'Your own choice asks before acting; Codex has no mode that does, so it opens in Approve for me, which acts without asking.' }],
    ['a bypass mode preselected', { mode: 'bypassPermissions' }],
    ['a mode the picker has not', { mode: 'plan' }],
    ['a resume', { resume: true }],
    ['a session to continue (its own row)', { continue: { session: 's1', provider: 'claude' } }],
    ['a VM', { vm: true }],
    ['an older xbind\'s start: no choices', { choices: undefined }],
    ['hidden characters in the brief', { prompt: 'Goal‮' }],
    ['a conversation that read the web', {}, { preview: { readWeb: true, session: start().preview.session } }],
  ]) assert.equal(R.rowAllow(start(s, o)), null, why);
  // the predicate the sign-in line's work hooks into (agent-start-words.js), and the one decision of it a row may take
  assert.equal(S.signinDecision(start({ signInId: 'si_1' })), true);
  assert.equal(S.signinDecision(start({ signIn: 'needed' })), true);
  assert.equal(S.signinDecision(start()), false);
  assert.equal(S.signinDecision(call()), false);
  assert.equal(S.signinTick(start({ signInId: 'si_1' })).id, 'si_1');
  for (const s of [{ signIn: 'needed' }, { signInId: 'si_1', signInTrust: { basis: 'b' } }, {}]) assert.equal(S.signinTick(start(s)), null, JSON.stringify(s));
  assert.equal(S.signinTick(call()), null);
});

test('a new tile, a web page, an MCP tool: Allow once where all of it shows; the wider choices stay on the sheet', () => {
  const t = R.rowAllow(tmpl());
  assert.deepEqual([t.kind, t.label, t.chips, t.line, t.text], ['template', 'Create the tile', ['template counter-go', 'owned by you'], 'apps/tally', tmpl().body]);
  assert.deepEqual(S.withSeenText(t.body, t.text), S.sheetBody(tmpl(), null, sends(tmpl()).text, approveBody(tmpl(), 'once')));
  assert.equal(R.rowAllow(tmpl({}, { extra: 1 })), null, 'a creation that says more than the sheet shows');
  const w = R.rowAllow(web());
  assert.deepEqual([w.kind, w.label, w.text, w.parts], ['web', 'Read this page', 'https://status.example.com/x', ['This conversation holds data of Sales']]);
  assert.deepEqual(S.withSeenText(w.body, w.text), { grant: 'once', knows: ['seen-text'], seen: { textLen: 28 } });
  assert.equal(R.rowAllow(web({ readWeb: true })), null, 'a conversation that read the web: its sheet says so');
  assert.equal(R.rowAllow(web({ url: 'https://a.example/‮x' })), null);
  const m = R.rowAllow(mcp());
  assert.deepEqual([m.kind, m.label, m.chips, m.line, m.text, m.parts], ['mcp', 'Allow once', ['Dice', 'tool wipe'], 'apps/dice', '{\n  "table": "main"\n}', ['Its server doesn’t mark it read-only: it may change things.']]);
  assert.deepEqual(S.withSeenText(m.body, m.text), { grant: 'once', knows: ['seen-text'], seen: { textLen: 21 } }, 'once — never "always, this tool" from a row');
  for (const [why, p] of [['an outside server', { outside: true, host: 'mcp.example' }], ['a tool that changed', { changed: ['description'] }], ['hidden characters in its name', { tool: 'wi​pe' }]]) assert.equal(R.rowAllow(mcp(p)), null, why);
  noDot([t, w, m], 'the rows');
});

test('the batch as the list draws it: Deny on every row that decides, Reject a plan\'s; Allow only where it shows; none while stopped', () => {
  const store = { state: { workspace: true }, requests: [call(), start({ signInId: 'si_1', signInTrust: { basis: 'b' } }, { id: 'rq_s2' }), start({ signInId: 'si_1' }, { id: 'rq_s3', created: at('10:02:00') }),
    { id: 'rq_x', kind: 'later', state: 'pending', created: at('10:05:00') }], failed: [],
    changesets: [{ id: 'cs_1', state: 'proposed', plan: true, created: at('09:00:00'), items: [{ n: 1, kind: 'grant.add', line: 'Give it read' }] }], sessions: [] };
  const rows = R.rows(store);
  assert.deepEqual(rows.map((r) => [r.kind, r.id, r.deny, r.allow ? r.allow.kind : '', !!(r.allow && r.allow.tick)]),
    [['changeset', 'cs_1', 'Reject', '', false], ['request', 'rq_c', 'Deny', 'call', false], ['request', 'rq_s2', 'Deny', '', false], ['request', 'rq_s3', 'Deny', 'start', true], ['request', 'rq_x', '', '', false]]);
  assert.ok(R.rows({ ...store, state: { workspace: true, paused: true } }).every((r) => r.stopped === 'paused'));
  assert.equal(R.rows(store, 'held')[0].stopped, 'held', 'xbind\'s refusal of a row\'s Allow');
});

// An end of the person's sessions (D321) is decided on the sheet, where each session is a line to untick: a row
// offers Deny and Review… only — never an Allow that would end every one unseen.
test('an end of the person\'s sessions: a row denies it, never allows it', () => {
  const r = { id: 'r9', kind: 'end', state: 'pending', preview: { end: { sessions: [{ id: 't-1', tile: 'apps/orders', kind: 'terminal' }] } } };
  assert.equal(R.rowAllow(r), null);
  assert.equal(R.rowDeny({ kind: 'request', id: 'r9' }, r), 'Deny');
});
