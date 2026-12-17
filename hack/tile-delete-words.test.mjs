// hack/tile-delete-words.test.mjs — the words and pure logic of deleting a
// tile (web/tile-delete-words.js, D351): the Delete… dialog's preview, the
// typed confirmation's body, the restore's re-apply checklist and how it is
// applied, a Deleted tiles row's state and acts, the recovery archive's
// password generator (its strength, alphabet and lack of bias) and body,
// and how a missing route is told from a refusal. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  routes, routeMissing, answer, missingWords, previewModel, bindingLine, warningOf, refusalHint, deleteBody, typedOK, deletedLine,
  offerRows, reapply, reapplySummary, restoredLine, recordView, genPassword, PW_ALPHABET, PW_GROUP, PW_GROUPS, passwordBits,
  archiveBody, gpgOffered, looksArmored, postponeDays, postponedTo, dateWords, dateTimeWords, untilWords, agoWords, wipeNowWords,
} from '../web/tile-delete-words.js';

const NOW = Date.parse('2026-12-16T12:00:00Z');
const H = 3600e3, D = 24 * H;
const iso = (ms) => new Date(ms).toISOString();
const res = (status, body) => ({ ok: status >= 200 && status < 300, status, json: async () => { if (body === undefined) throw new Error('not json'); return body; } });

test('a missing route is told from a refusal', async () => {
  assert.equal(routeMissing(404, null), true, 'Go\'s plain 404: an older xbind');
  assert.equal(routeMissing(405, null), true);
  assert.equal(routeMissing(501, { error: 'GPG is not offered' }), true, '501: the route doesn\'t offer that');
  assert.equal(routeMissing(404, { error: 'no such deleted tile' }), false, 'xbind\'s own 404 is an answer');
  assert.equal(routeMissing(409, { error: 'taken' }), false);
  const a = await answer(res(404));
  assert.deepEqual([a.ok, a.missing, a.error], [false, true, 'xbind answered 404']);
  const b = await answer(res(409, { error: 'apps/x is taken' }));
  assert.deepEqual([b.missing, b.error], [false, 'apps/x is taken']);
  assert.match(missingWords('postpone'), /does not offer postponing a wipe yet: update xbind/);
  assert.equal(routes.archive('d1/x'), '/api/xbin/tiles/deleted/d1%2Fx/archive', 'an id is escaped');
  assert.equal(routes.preview('apps/a b'), '/api/xbin/tiles/delete-preview?tile=apps%2Fa%20b');
});

const PV = {
  tile: 'apps/crm', people: 3, names: ['bob', 'org:sales', 'root2'], partitions: 2, deployments: ['main', 'dev'], jobs: 1, sandboxes: 2,
  backupKeys: 4, stores: 17, wipesAt: iso(NOW + 7 * D),
  consumers: [{ consumer: 'apps/web', slot: 'crm', ref: 'apps/crm#eu', provider: 'apps/crm' },
    { consumer: '*', slot: '@archive', ref: 'apps/crm', provider: 'apps/crm' }],
  own: [{ consumer: 'apps/crm', slot: 'db', ref: 'apps/pg', provider: 'apps/pg', mine: true },
    { consumer: 'apps/crm', slot: 'web', ref: { ref: 'runtime', host: 'crm.example.com' }, provider: 'runtime', mine: true }],
  grants: [{ from: 'apps/web', target: 'apps/crm', role: 'reader' }],
  warnings: ['ARCHIVER: it is the workspace\'s archiver — every scheduled backup stops', 'PUBLIC: its public hosts go offline',
    'PEOPLE\'S DATA: it holds people\'s partitions, which go with it', 'NO DATA OF ITS OWN: it roots no scope; its data stays with apps'],
  kept: ['people\'s homes and the fresh homes made for this tile: theirs (removed only by forgetting them)'],
};

test('the preview: what stops, every binding and grant by name, held until, not kept', () => {
  const m = previewModel(PV, { admin: false });
  assert.equal(m.refusal, '');
  assert.match(m.stops[0], /stops now, with every deployment \(main, dev\)/);
  assert.ok(m.stops.some((s) => /2 people’s partitions stop/.test(s)));
  assert.ok(m.stops.some((s) => /1 scheduled agent job is switched off/.test(s)));
  assert.ok(m.stops.some((s) => /2 tile sandboxes are parked/.test(s)));
  assert.ok(m.stops.some((s) => /path is free at once/.test(s)));
  assert.deepEqual(m.consumers.map((b) => [b.consumer, b.slot, b.provider]),
    [['apps/web', 'crm', 'apps/crm#eu'], ['every tile (the workspace default)', '@archive', 'apps/crm']], 'both directions, by name, with the instance');
  assert.deepEqual(m.own.map((b) => [b.slot, b.provider, b.route]), [['db', 'apps/pg', ''], ['web', 'runtime', 'crm.example.com']]);
  assert.deepEqual(m.grants, [{ from: 'apps/web', target: 'apps/crm', role: 'reader', needsAdmin: false, why: '' }], 'an xbind before the verdict: nothing marked');
  assert.match(m.held, /4 backup keys/);
  assert.equal(m.wipeAt, PV.wipesAt);
  assert.match(m.partitions, /2 people have data in it.*never goes into an admin’s recovery archive.*download their own/);
  assert.deepEqual(m.notHeld, ['People\'s homes and the fresh homes made for this tile: theirs (removed only by forgetting them).'], 'the server\'s lines, as sentences');
  assert.ok(m.notBack.some((s) => /consents/.test(s)), 'a partitioned tile\'s consents don\'t come back');
  assert.deepEqual(m.warnings.map((w) => w.key), ['ARCHIVER', 'PUBLIC', 'NO DATA OF ITS OWN'], 'people\'s data folds into the partitions line');
  assert.match(m.warnings[0].text, /every scheduled backup stops/);
  assert.equal(m.wipeNow, null, 'a manager who is no admin is not offered wipe now');
  const a = previewModel(PV, { admin: true });
  assert.ok(Array.isArray(a.wipeNow) && a.wipeNow.some((s) => /cannot be undone/.test(s)), 'an admin is');
  const bare = previewModel({ tile: 'apps/x', consumers: [], own: [], grants: [], warnings: [], kept: [] });
  assert.equal(bare.partitions, '');
  assert.equal(bare.notBack.length, 1);
});

test('a refusal is shown before anything can be typed, with what to do', () => {
  const sealed = previewModel({ tile: 'xbin/wsagent', refusal: 'xbin/wsagent is a system component: it can be switched off, never deleted (docs/sealed.md)' });
  assert.match(sealed.refusal, /system component/);
  assert.match(sealed.hint, /Switch it off instead/);
  assert.equal(sealed.stops, undefined, 'nothing else is drawn');
  assert.match(refusalHint('apps/a holds other tiles (apps/a/b): …'), /Delete or move the tiles inside it/);
  assert.match(refusalHint('apps/a is offloaded: restore it first'), /Restore it first/);
  assert.match(refusalHint('apps/a: a delete or restore of it is under way (d…)'), /Try again/);
  assert.equal(refusalHint('something new'), '');
  assert.deepEqual(warningOf('IMPORTED: it follows a repository'), { key: 'IMPORTED', text: 'It follows a repository: its import goes with it, and comes back with a restore.' });
  assert.deepEqual(warningOf('a later warning'), { key: '', text: 'A later warning.' }, 'an unknown warning reads as written');
  assert.equal(bindingLine({ consumer: 'a', slot: 's', ref: { ref: 'p#i', zone: '*.z.example' } }).route, '*.z.example');
});

test('the typed path, once — or twice for wipe now', () => {
  assert.equal(deleteBody('apps/crm', 'apps/cr'), null);
  assert.equal(deleteBody('apps/crm', 'Apps/crm'), null, 'exactly');
  assert.deepEqual(deleteBody('apps/crm', '  apps/crm '), { tile: 'apps/crm', confirm: 'apps/crm' });
  assert.equal(deleteBody('apps/crm', 'apps/crm', { wipeNow: true, typedWipe: '' }), null, 'wipe now asks again');
  assert.deepEqual(deleteBody('apps/crm', 'apps/crm', { wipeNow: true, typedWipe: 'apps/crm' }),
    { tile: 'apps/crm', confirm: 'apps/crm', wipe: 'now', confirmWipe: 'apps/crm' });
  assert.equal(typedOK('', ''), false);
  const n = deletedLine({ tile: 'apps/crm', wipesAt: iso(NOW + 7 * D), wipeNow: false }, NOW);
  assert.equal(n.undo, true);
  assert.match(n.text, /apps\/crm was deleted\. Its data is held until \w{3} \d+ Dec 2026 \(in 7 days\), then wiped\./);
  assert.deepEqual(deletedLine({ tile: 'apps/crm', wipeNow: true }), { text: 'apps/crm was deleted; its data is wiped now.', undo: false }, 'no Undo for a wipe asked at once');
});

const OFFER = {
  bindings: [
    { consumer: 'apps/web', slot: 'crm', ref: 'apps/crm#eu', provider: 'apps/crm' },
    { consumer: 'apps/crm', slot: 'web', ref: { ref: 'runtime', host: 'crm.example.com' }, provider: 'runtime', mine: true },
    { consumer: 'apps/web', slot: 'crm', ref: 'apps/crm#eu', provider: 'apps/crm' }, // twice: once
    { consumer: '', slot: 'x', ref: 'p' }, // nothing to bind: dropped
  ],
  grants: [{ from: 'apps/web', target: 'apps/crm', role: 'reader' }, { from: 'apps/crm', target: 'apps/pg', role: 'writer' }],
  admin: ['default visibility for org:sales'],
};

test('the re-apply checklist: every row ticked, bindings added to the slot, never replacing it', () => {
  const rows = offerRows(OFFER);
  assert.deepEqual(rows.map((r) => [r.kind, r.checked]), [['binding', true], ['binding', true], ['grant', true], ['grant', true], ['admin', false]]);
  assert.deepEqual(rows[0].body, { component: 'apps/web', slot: 'crm', provider: 'apps/crm#eu', add: true });
  assert.equal(rows[0].url, '/api/xbin/bindings');
  assert.deepEqual(rows[1].body, { component: 'apps/crm', slot: 'web', provider: 'runtime', add: true, host: 'crm.example.com' }, 'an exposed route keeps its host');
  assert.deepEqual(rows[2].body, { from: 'apps/web', target: 'apps/crm', role: 'reader' });
  assert.equal(rows[2].url, '/api/xbin/grants');
  assert.equal(rows[4].text, 'default visibility for org:sales');
  assert.deepEqual(offerRows(null), []);
});

test('re-applying: only the ticked rows, in order, each answer said on its row', async () => {
  const rows = offerRows(OFFER);
  rows[1] = { ...rows[1], checked: false }; // the person unticked the public host
  const calls = [];
  const post = async (url, body) => {
    calls.push([url, body]);
    if (body.role === 'writer') return res(403, { error: 'not approvable by you' });
    if (body.slot === 'nope') throw new Error('offline');
    return res(200, { ok: true });
  };
  const out = await reapply(rows, post);
  assert.deepEqual(calls.map((c) => c[1].slot ?? c[1].role), ['crm', 'reader', 'writer'], 'the unticked one and the admin row are never sent');
  assert.deepEqual(out.map((r) => [r.ok, r.error]), [[true, ''], [true, ''], [false, 'not approvable by you']]);
  assert.equal(reapplySummary(rows, out), '1 binding and 1 grant re-applied; 1 row couldn’t be');
  const thrown = await reapply([{ key: 'k', kind: 'binding', checked: true, url: 'u', body: { slot: 'nope' } }], post);
  assert.deepEqual(thrown, [{ key: 'k', ok: false, error: 'offline' }]);
  assert.equal(reapplySummary([], []), 'nothing to re-apply');
  assert.equal(restoredLine({ tile: 'apps/x', lifecycle: 'disabled' }), 'apps/x is back where it was (disabled, as it was).');
  assert.equal(restoredLine({ tile: 'apps/x', lifecycle: 'enabled' }), 'apps/x is back where it was.');
});

// nx-fix-b B1: xbind's offer judges each entry for the restorer (may, why, needsAdmin)
const JUDGED = {
  bindings: [
    { consumer: 'apps/x', slot: 'llm', ref: 'xbin:llm', provider: 'xbin:llm', mine: true, may: false, needsAdmin: true,
      why: 'binding the workspace\'s LLM connector (xbin:llm) is a workspace-admin act: its calls spend the workspace\'s LLM quota' },
    { consumer: 'apps/x', slot: 'notes', ref: 'apps/w', provider: 'apps/w', mine: true, may: true },
  ],
  grants: [
    { from: 'apps/x', target: 'apps/y', role: 'reader', may: false, needsAdmin: true, why: 'not approvable by you' },
    { from: 'apps/x', target: 'apps/gone', role: 'reader', may: false, why: 'no such tile' },
  ],
  admin: ['default visibility for org:sales'],
};

test('the re-apply checklist with xbind\'s verdict: what the person may not is apart, never ticked, never sent', async () => {
  const rows = offerRows(JUDGED);
  assert.deepEqual(rows.map((r) => [r.kind, r.of ?? '', r.checked, !!r.needsAdmin]),
    [['binding', '', true, false], ['admin', 'binding', false, true], ['admin', 'grant', false, true], ['admin', 'grant', false, false], ['admin', '', false, false]]);
  assert.equal(rows[1].line.provider, 'xbin:llm');
  assert.match(rows[1].why, /workspace-admin act/);
  assert.equal(rows[1].text, 'apps/x llm bound to xbin:llm: binding the workspace\'s LLM connector (xbin:llm) is a workspace-admin act: its calls spend the workspace\'s LLM quota');
  assert.equal(rows[3].text, 'apps/x may use apps/gone (reader): no one can re-apply it as things stand (no such tile)');
  const calls = [];
  const out = await reapply(rows, async (url, body) => { calls.push(body); return res(200, { ok: true }); });
  assert.deepEqual(calls, [{ component: 'apps/x', slot: 'notes', provider: 'apps/w', add: true }], 'the one-click restore applies only what the person may');
  assert.equal(reapplySummary(rows, out), '1 binding re-applied');
  // a shell from before the verdict (v0.3.79's Undo) reads xbind's module: its admin lines are the rows' text
  const oldAdmin = rows.filter((r) => r.kind === 'admin').map((r) => r.text);
  assert.equal(oldAdmin.length, 4);
  assert.ok(oldAdmin[0].startsWith('apps/x llm bound to xbin:llm: '), oldAdmin[0]);
  // an xbind before the verdict: no may, every entry offered and ticked as before
  const legacy = offerRows({ bindings: [{ consumer: 'apps/x', slot: 'llm', ref: 'xbin:llm' }] });
  assert.deepEqual(legacy.map((r) => [r.kind, r.checked]), [['binding', true]]);
});

test('the preview\'s lines say what only a workspace admin may put back', () => {
  const m = previewModel({ tile: 'apps/x', own: [{ consumer: 'apps/x', slot: 'llm', ref: 'xbin:llm', provider: 'xbin:llm', mine: true, needsAdmin: true, why: 'a workspace-admin act' }],
    consumers: [], grants: [{ from: 'apps/x', target: 'apps/y', role: 'reader' }],
    warnings: ['NEEDS AN ADMIN: after a restore by you, 1 binding or grant only a workspace admin may put back: apps/x\'s slot llm (bound to xbin:llm)'] });
  assert.equal(m.own[0].needsAdmin, true);
  assert.equal(m.own[0].why, 'a workspace-admin act');
  assert.equal(m.grants[0].needsAdmin, false);
  assert.equal(m.needsAdmin, 1);
  assert.deepEqual(m.warnings.map((w) => w.key), ['NEEDS AN ADMIN']);
  assert.match(m.warnings[0].text, /^After a restore by you, 1 binding or grant only a workspace admin may put back: apps\/x's slot llm/);
});

test('a record\'s state, countdown and acts', () => {
  const rec = (over) => ({ id: 'd1', tile: 'apps/x', state: 'deleted', wipesAt: iso(NOW + 5 * D), ...over });
  const held = recordView(rec(), NOW);
  assert.deepEqual([held.state, held.word, held.tone], ['held', 'held', ''], 'an xbind without the wipe: held until its date');
  assert.deepEqual(held.acts, { restore: true, archive: true, mine: false, postpone: true, wipe: true });
  const sched = recordView(rec({ wipe: { at: iso(NOW + 12 * H), state: 'scheduled' } }), NOW);
  assert.deepEqual([sched.state, sched.tone], ['scheduled', 'warn'], 'the last day is tinted');
  assert.equal(sched.wipeAt, iso(NOW + 12 * H), 'the wipe\'s own date wins');
  const grace = recordView(rec({ wipe: { at: iso(NOW + 20 * H), overdueSince: iso(NOW - 2 * D), state: 'grace' } }), NOW);
  assert.equal(grace.word, 'waiting 24 hours');
  assert.match(grace.detail, /overdue when xbind started .*waits 24 hours/);
  const wiping = recordView(rec({ wipe: { at: iso(NOW), state: 'wiping' } }), NOW);
  assert.equal(wiping.working, true);
  assert.deepEqual(wiping.acts, { restore: false, archive: false, mine: false, postpone: false, wipe: false }, 'nothing is offered while it wipes');
  const failed = recordView(rec({ wipe: { at: iso(NOW), state: 'failed', error: 'the archiver refused the erase' } }), NOW);
  assert.deepEqual([failed.state, failed.tone, failed.detail], ['wipe-failed', 'danger', 'the archiver refused the erase']);
  assert.equal(recordView(rec({ state: 'restoring' }), NOW).working, true);
  assert.equal(recordView(rec({ state: 'failed', error: 'x' }), NOW).acts.restore, false);
  assert.equal(recordView(rec({ archive: { available: false } }), NOW).acts.archive, false);
  // nx-fix-b B2: /xbin/deleted shows a person only what xbind allows them
  const mgr = recordView(rec({ archive: { available: false, mine: true } }), NOW, { admin: false });
  assert.deepEqual(mgr.acts, { restore: true, archive: false, mine: true, postpone: false, wipe: false }, 'a manager who is no admin: restore, and their own data');
  const own = recordView({ id: 'd2', tile: 'apps/x', state: 'deleted', mine: true, wipe: { at: iso(NOW + 5 * D), state: 'scheduled' }, archive: { available: false, mine: true } }, NOW, { admin: false });
  assert.deepEqual(own.acts, { restore: false, archive: false, mine: true, postpone: false, wipe: false }, 'a record shown for the person\'s own data: its download alone');
  assert.equal(recordView(rec({ archive: { available: true } }), NOW, { admin: false }).acts.archive, true, 'what the record says is theirs');
  assert.match(recordView(rec({ restoreError: 'apps/x is taken' }), NOW).detail, /last restore was refused: apps\/x is taken/);
  assert.equal(gpgOffered(rec()), false);
  assert.equal(gpgOffered(rec({ archive: { available: true, recipient: true } })), true);
});

test('time words: an absolute date and a countdown', () => {
  assert.match(dateWords('2026-12-23T12:00:00Z'), /^Wed 23 Dec 2026$/);
  assert.match(dateTimeWords('2026-12-23T12:00:00Z'), /^Wed 23 Dec 2026, \d\d:\d\d$/);
  assert.equal(untilWords(iso(NOW + 7 * D), NOW), 'in 7 days');
  assert.equal(untilWords(iso(NOW + 5 * H), NOW), 'in 5 hours');
  assert.equal(untilWords(iso(NOW + 12 * 60e3), NOW), 'in 12 minutes');
  assert.equal(untilWords(iso(NOW), NOW), 'due now');
  assert.equal(untilWords(iso(NOW - 3 * D), NOW), 'overdue by 3 days');
  assert.equal(agoWords(iso(NOW - 2 * H), NOW), '2 hours ago');
  assert.equal(dateWords(''), '');
  assert.equal(dateWords('0001-01-01T00:00:00Z'), '', 'Go\'s zero time is no date');
});

test('postpone: 1 to 30 whole days', () => {
  assert.deepEqual(['0', '1', '30', '31', '2.5', 'x', ' 7 '].map(postponeDays), [0, 1, 30, 0, 0, 0, 7]);
  assert.equal(postponedTo(iso(NOW + D), 3, NOW), iso(NOW + 4 * D));
  assert.equal(postponedTo(iso(NOW - D), 3, NOW), iso(NOW + 3 * D), 'from now when the wipe is past due');
});

test('wipe now: what is destroyed, plainly', () => {
  const w = wipeNowWords({ backupKeys: 2, partitions: ['bob'], wipe: { shred: { viable: false, why: 'cephfs: copy-on-write and replicated' } } });
  assert.match(w[0], /encryption keys are destroyed: its encrypted data and 2 archived backups become unreadable/);
  assert.equal(w[1], 'Its files are removed (not overwritten: cephfs: copy-on-write and replicated).', 'never "shredded" where it means nothing');
  assert.match(w[2], /1 person’s partition data/);
  assert.match(w.at(-1), /No restore and no recovery archive afterwards\. This cannot be undone\./);
  assert.equal(wipeNowWords({ wipe: { shred: { viable: true } } })[1], 'Its files are overwritten, then removed.');
});

test('the password: 150 bits from 32 unambiguous symbols, no bias', () => {
  assert.equal(PW_ALPHABET.length, 32);
  assert.equal(new Set(PW_ALPHABET).size, 32, 'no symbol twice');
  for (const c of 'ilou') assert.ok(!PW_ALPHABET.includes(c), `no ${c}: nothing to misread`);
  assert.ok(!/[A-Z]/.test(PW_ALPHABET), 'one case');
  assert.ok(passwordBits() >= 128, `${passwordBits()} bits`);
  const pw = genPassword();
  assert.equal(pw.length, PW_GROUP * PW_GROUPS + PW_GROUPS - 1);
  assert.match(pw, new RegExp(`^[${PW_ALPHABET}]{5}(-[${PW_ALPHABET}]{5}){5}$`));
  const many = new Set(Array.from({ length: 2000 }, () => genPassword()));
  assert.equal(many.size, 2000, 'never the same twice');
  // every byte value once per position: each symbol exactly 8 times — a byte's low five bits pick it, no modulo bias
  const counts = new Map();
  for (let start = 0; start < 256; start += 30) {
    const p = genPassword((n) => Uint8Array.from({ length: n }, (_, i) => (start + i) % 256)).replaceAll('-', '');
    for (const c of p.slice(0, Math.min(30, 256 - start))) counts.set(c, (counts.get(c) || 0) + 1);
  }
  assert.deepEqual([...new Set(counts.values())], [8], 'uniform over the alphabet');
  assert.throws(() => genPassword(() => new Uint8Array(3)), /no randomness/);
});

test('the archive\'s body: only what was given, a password in the body alone', () => {
  assert.deepEqual(archiveBody({}), {});
  assert.deepEqual(archiveBody({ password: 'k3m9x-aaaaa', mine: true }), { password: 'k3m9x-aaaaa', part: 'mine' });
  assert.deepEqual(archiveBody({ recipient: '  -----BEGIN PGP PUBLIC KEY BLOCK-----\nx\n-----END PGP PUBLIC KEY BLOCK-----  ' }),
    { recipient: '-----BEGIN PGP PUBLIC KEY BLOCK-----\nx\n-----END PGP PUBLIC KEY BLOCK-----' });
  assert.ok(!routes.archive('d1').includes('password'), 'the route carries no secret');
  assert.equal(looksArmored('ssh-ed25519 AAAA'), false);
  assert.equal(looksArmored('-----BEGIN PGP PUBLIC KEY BLOCK-----\nabc\n-----END PGP PUBLIC KEY BLOCK-----'), true);
});
