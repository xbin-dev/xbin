// hack/push-model.test.mjs — phone notifications' diagnostics in a page
// (web/push-model.js, D393), run by `make js-test`, on the routes' answers
// in the contract's shapes (hack/fixtures/push-diag/): the inbox row's
// facts from its trail (none and failed but never quiet, cleared; nothing
// for pushed, pending or no trail), the phones named from the person's
// sign-in devices, the log's sources and its second elements, a test's
// per-phone answers and a refusal's words, the admin's relay, key and
// counts, the settings window's mark on Notifications (D396) — xbind's
// sentences kept verbatim throughout.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { cleanTrail, trailMarks, clearedWords, pushNeedsYou, phonesOf, logOf, tilesOf, statusOf, testOf, adminOf, relayHost, countFacts, keyFact, agoWords, sinceWords, names, BADGE } from '../web/push-model.js';
import { Inbox } from '../web/inbox-model.js';

const DIR = new URL('./fixtures/push-diag/', import.meta.url).pathname;
const FX = Object.fromEntries(readdirSync(DIR).filter((f) => f.endsWith('.json')).map((f) => [f.slice(0, -5), JSON.parse(readFileSync(join(DIR, f), 'utf8'))]));
const NOW = 1797847200;
const DEVICES = FX.devices.devices;
const row = (id) => FX.rows.items.find((r) => r.id === id);

test('an inbox row wears a fact only when its push went wrong in a way the person did not choose', () => {
  const marks = Object.fromEntries(FX.rows.items.map((r) => [r.id, trailMarks(r.push)]));
  assert.deepEqual(marks.n_0051, [{ kind: 'failed', text: 'not delivered', words: 'Not delivered: Apple refused it (BadDeviceToken).' }]);
  assert.deepEqual(marks.n_0056, [{ kind: 'failed', text: 'not delivered', words: 'Not delivered: the notification relay refused it (rate_limited).' }]);
  assert.deepEqual(marks.n_0057, [{ kind: 'none', text: 'not sent to a phone', words: 'Not sent to a phone: too many notifications in a short time.' }]);
  assert.deepEqual(marks.n_0059, [{ kind: 'failed', text: 'not delivered', words: 'Not known: xbin restarted before it had an answer.' }], 'restart: a code added after the first table');
  for (const id of ['n_0050', 'n_0061']) assert.deepEqual(marks[id], [], `${id}: push off or no phone is said once, in the preferences`);
  for (const id of ['n_0053', 'n_0058']) assert.deepEqual(marks[id], [], `${id}: quiet or muted is the person's own choice`);
  assert.deepEqual(marks.n_0052, [], 'an alert taken back is the normal course: the log says it');
  assert.deepEqual(marks.n_0054, [], 'pushed');
  assert.deepEqual(marks.n_0055, [], 'a row from before the trail');
  assert.deepEqual(marks.n_0060, [], 'pending: waiting for the agent\'s turn to end');
  assert.deepEqual(marks.n_0062, [], 'resolved: it stopped waiting before the turn ended — no failure');
  assert.deepEqual(trailMarks({ state: 'none', why: 'kinds', words: 'x' }), [], 'kinds: the person\'s own choice');
  assert.deepEqual(trailMarks({ state: 'none', why: 'stale', words: 'Not sent to a phone: your phone has to register again (it does when the app next opens).' })[0].text, 'not sent to a phone');
  assert.deepEqual(trailMarks({ state: 'failed', why: 'gone', words: 'g' })[0].kind, 'failed');
  assert.deepEqual(trailMarks({ state: 'later', why: 'apple', words: 'x' }), [], 'a state xbind adds later: no fact');
  assert.deepEqual(BADGE, ['stale', 'budget', 'queue', 'relay', 'apple', 'gone', 'restart']);
  assert.equal(clearedWords(row('n_0052').push), 'Taken back from your phone: read on the web.', 'its own words');
  assert.equal(clearedWords({ state: 'pushed', cleared: { at: 1, via: 'web' } }), 'Taken back from your phone.');
  assert.equal(cleanTrail(null), null);
  assert.equal(cleanTrail({ state: 'later', words: 'w' }).words, 'w', 'any state xbind names is kept for the log');
});

test('the settings window marks Notifications only when the person can turn push on and a phone of theirs waits (D396)', () => {
  assert.equal(pushNeedsYou(FX['status-off']), true, 'off, an admin, a phone registered');
  assert.equal(pushNeedsYou({ ...FX['status-off'], devices: [] }), false, 'off, an admin, no phone: nothing waits');
  assert.equal(pushNeedsYou(FX['status-person-off']), false, 'off, but not theirs to turn on');
  assert.equal(pushNeedsYou({ ...FX['status-person-off'], devices: FX['status-off'].devices }), false, 'off with a phone, still not theirs to turn on');
  assert.equal(pushNeedsYou(FX['status-env']), false, 'the environment sets the relay');
  assert.equal(pushNeedsYou(FX['status-admin']), false, 'on');
  assert.equal(pushNeedsYou(FX['status-person-none']), false, 'on, no phone');
  assert.equal(pushNeedsYou({ enabled: false, admin: true }), false, 'no devices listed');
  assert.equal(pushNeedsYou(null), false);
});

test('a change of the trail alone (the event\'s op push) reaches the held row: its seq moved, nothing else', () => {
  const ib = new Inbox();
  const r = { ...row('n_0055'), seq: 10 };
  ib.applyList({ items: [r], counts: { unread: 1, needs: 0, important: 0, badge: 1 }, seq: 10 });
  assert.deepEqual(trailMarks(ib.rows.get('n_0055').push), []);
  assert.equal(ib.applyEvent({ op: 'push', ids: ['n_0055'], counts: { unread: 1, needs: 0, important: 0, badge: 1 }, seq: 11 }), true, 'the event asks for a sweep');
  const out = ib.applySweep({ items: [{ ...r, seq: 11, push: row('n_0051').push }], seq: 11, counts: { unread: 1, needs: 0, important: 0, badge: 1 } });
  assert.equal(out.changed, true);
  assert.deepEqual(out.fresh, [], 'no popup: the row did not arrive again');
  assert.equal(trailMarks(ib.rows.get('n_0055').push)[0].text, 'not delivered');
});

test('phones: named from the sign-in devices, their last result in xbind\'s words, a stale one marked', () => {
  const p = phonesOf(FX['status-admin'], DEVICES);
  assert.deepEqual(p.map((x) => [x.deviceId, x.name, x.kinds, x.ok, x.stale]), [
    ['dv_7Qm2', "Ada's iPhone", 'all', true, false],
    ['dv_k9Lx', "Ada's iPad", 'agent, tile.question, inbox', false, false],
    ['web-4c1e0b9a', '', 'inbox', false, true],
  ]);
  assert.equal(p[1].lastWords, 'Not delivered: Apple refused it (BadDeviceToken).');
  assert.deepEqual([p[1].sent, p[1].failed, p[1].lastTry], [7, 3, NOW - 300]);
  // a registration with no try yet: no result, its last sent as its last try
  const off = phonesOf(FX['status-off'], DEVICES)[0];
  assert.deepEqual([off.ok, off.lastWords, off.lastTry], [null, '', 0]);
  assert.deepEqual(phonesOf({ devices: [{ deviceId: 'x', lastSent: 5 }] }, []).map((x) => x.lastTry), [5]);
  assert.deepEqual(phonesOf(null, DEVICES), []);
  assert.equal(names([{ id: 'a', name: 'A' }, { id: 'b' }, null]).size, 1);
});

test('the log: when, from (a tile, xbin, the workspace agent), xbind\'s words, the taken-back alert and the phones missed', () => {
  const titles = { 'apps/leads': 'Leads' };
  const l = logOf(FX['status-admin'], { titleOf: (t) => titles[t] || '', devices: DEVICES });
  assert.deepEqual(l.map((e) => [e.id, e.row, e.from, e.state]), [
    ['pl_0108', '', 'xbin', 'pushed'], ['pl_0107', 'n_0042', 'Leads', 'pushed'], ['pl_0106', 'n_0041', 'Your workspace agent', 'pending'],
    ['pl_0105', 'n_0040', 'crawler', 'none'], ['pl_0104m', '', 'crawler', 'none'], ['pl_0104', 'n_0039', 'xbin', 'none'], ['pl_0103', 'n_0038', 'Leads', 'failed'], ['pl_0102', 'n_0037', 'Leads', 'none'],
  ]);
  assert.equal(l[4].words, 'Not sent to a phone: you muted this tile.', 'an entry that never became a row: its words as any other');
  assert.equal(l[1].cleared, 'Taken back from your phone: read on the web.');
  assert.equal(l[0].cleared, '');
  assert.deepEqual(l[0].others, [{ deviceId: 'dv_k9Lx', name: "Ada's iPad", words: 'Not delivered: Apple refused it (BadDeviceToken).' }], 'the phone a two-phone send missed');
  assert.deepEqual(l[5].others, [], 'one phone: its words are the trail\'s already');
  assert.equal(l[3].words, 'Not sent to a phone: you muted this tile.');
  assert.deepEqual(tilesOf(FX['status-admin']).sort(), ['apps/crawler', 'apps/leads']);
});

test('the status: xbind\'s sentence, push on or off, whether the caller may turn it on', () => {
  assert.deepEqual(statusOf(FX['status-off']), { enabled: false, why: 'off', words: 'Phone notifications are off for this workspace.', admin: true, workspace: 'ws_3f9a2c' });
  assert.equal(statusOf(FX['status-person']).admin, false);
  assert.equal(statusOf(null), null);
});

test('a test notification: each phone\'s answer, accepted by one at least; a refusal\'s words', () => {
  const t = testOf(202, FX['test-202'], DEVICES);
  assert.equal(t.ok, true);
  assert.equal(t.words, 'Sent to 1 phone.');
  assert.deepEqual(t.results.map((r) => [r.name, r.result, r.words, r.ok]), [
    ["Ada's iPhone", 'ok', 'Sent to this phone.', true],
    ["Ada's iPad", 'apple', 'Not delivered: Apple refused it (BadDeviceToken).', false],
  ]);
  assert.equal(testOf(202, FX['test-202-none'], DEVICES).ok, false, 'nobody accepted it');
  const p = testOf(202, FX['test-202-pending'], DEVICES);
  assert.deepEqual(p.results.map((x) => [x.result, x.ok, x.waiting, x.words]), [['ok', true, false, 'Sent to this phone.'], ['pending', false, true, 'No answer yet: it may still arrive.']]);
  // a refusal: xbind's status sentence when its why is the refusal's code, else the refusal's error
  const r = testOf(409, FX['test-409'], DEVICES, FX['status-off']);
  assert.deepEqual([r.ok, r.refused, r.code, r.words, r.results.length], [false, true, 'off', 'Phone notifications are off for this workspace.', 0]);
  assert.equal(testOf(409, FX['test-409-nodevice'], DEVICES, FX['status-person-none']).words, 'Phone notifications are on for this workspace; none of your phones is registered here.');
  assert.equal(testOf(409, FX['test-409'], DEVICES, FX['status-person']).words, 'push is off on this workspace (an admin turns it on: PUT /api/xbin/push/config)', 'the status moved on since: the refusal\'s own');
  assert.equal(testOf(409, FX['test-409'], DEVICES).words, FX['test-409'].error);
  assert.equal(testOf(429, { error: 'too many test notifications; try later' }).words, 'too many test notifications; try later');
  assert.equal(testOf(0, {}).words, 'error 0');
  // an older xbind's 202 ({devices}): no answers, none accepted to say
  assert.deepEqual([testOf(202, { devices: 2 }).ok, testOf(202, { devices: 2 }).results.length], [false, 0]);
});

test('the admin\'s view: the relay\'s host, the key\'s check, the counts, the errors newest first', () => {
  const a = adminOf(FX['config-admin'], DEVICES);
  assert.deepEqual([a.enabled, a.env, a.host, a.registrations, a.stale, a.since], [true, false, 'notif-fwd.xbin.dev', 5, 1, NOW - 86400]);
  assert.deepEqual(countFacts(a).map((c) => c.text), ['128 sent', '6 failed', '2 held back', '4 retried']);
  assert.deepEqual(keyFact(a, NOW), { ok: true, text: 'key checked 6h ago', title: keyFact(a, NOW).title });
  assert.deepEqual(a.errors.map((e) => [e.user, e.name || e.deviceId, e.code]), [['ada', "Ada's iPad", 'apple'], ['ada', "Ada's iPhone", 'relay'], ['dev1', 'd_5e1f', 'gone']]);
  // push never turned on: the relay Turn on uses; no key checked yet
  const off = adminOf(FX['config-off'], DEVICES);
  assert.deepEqual([off.enabled, off.host, keyFact(off, NOW)], [false, 'notif-fwd.xbin.dev', null]);
  assert.deepEqual(countFacts(off).map((c) => c.text), ['0 sent', '0 failed']);
  // set by the environment, its key forgotten: xbind's words
  const env = adminOf(FX['config-env'], DEVICES);
  assert.deepEqual([env.env, env.host, keyFact(env, NOW).ok, keyFact(env, NOW).text], [true, 'relay.example.com', false, "the relay no longer knows this workspace's key: set a new XBIN_PUSH_RELAY_KEY"]);
  assert.equal(adminOf(null), null);
  assert.equal(relayHost('http://127.0.0.1:29108'), '127.0.0.1:29108');
  assert.equal(relayHost(''), '');
  assert.deepEqual([agoWords(NOW - 10, NOW), agoWords(NOW - 7200, NOW)], ['just now', '2h ago']);
  assert.match(agoWords(NOW - 30 * 86400, NOW), /^on Nov 2[0-2]$/, 'a date (in the zone this runs in)');
  assert.match(sinceWords(NOW, NOW + 60), /^since \d\d:\d\d$/, 'today: the time');
  assert.match(sinceWords(NOW - 2 * 86400, NOW), /^since Dec (1[89]|20)$/, 'before: the day');
  assert.match(sinceWords(NOW - 30 * 86400, NOW), /^since Nov 2[0-2]$/);
  assert.equal(sinceWords(0, NOW), '');
});

test('no sentence written here has a middle dot', () => {
  const src = readFileSync(new URL('../web/push-model.js', import.meta.url), 'utf8') + readFileSync(new URL('../web/push-diag.js', import.meta.url), 'utf8');
  assert.equal(src.includes('·'), false);
});
