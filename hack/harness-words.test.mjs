// hack/harness-words.test.mjs — unit tests for what the settings window's
// Coding agents sections say (web/harness-words.js, D340), run by
// `make js-test`, over the backend's own example answers of
// GET /agent/harnesses (hack/ui-harness/fixtures/harnesses/*.json, written
// by internal/harness TestWriteExamples): each row's state as one element,
// In use and its chip, the lines under a row, the details' sources, the
// navigation badge, the Shown switches' bound, a person's rows and chips,
// and the mode a new session starts in.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  cliOf, verOf, when, day, checkedWords, stateOf, inUse, latestOf, notesOf, olderWords, busyWords, sources, keptWords, pkgCols, badgeOf,
  shownValue, isShown, signinChip, personRows, modeChoice, neverWords, working, PART_OF,
} from '../web/harness-words.js';

const ex = (name) => JSON.parse(readFileSync(new URL(`./ui-harness/fixtures/harnesses/${name}.json`, import.meta.url)));
const H = (v, id) => v.harnesses.find((h) => h.id === id);
const NOW = new Date(2026, 11, 16, 18, 0).getTime(); // Dec 16, 18:00 local

test('cliOf, verOf: the CLI is the last package', () => {
  const v = ex('managed-previous-kept');
  assert.equal(cliOf(H(v, 'claude').active.packages).name, '@anthropic-ai/claude-code');
  assert.equal(verOf(H(v, 'claude').active.packages), '2.1.350');
  assert.equal(verOf(H(v, 'gemini').builtin.packages), '0.60.0');
  assert.equal(verOf([]), '');
  assert.equal(cliOf(null), null);
});

test('when: today a clock time, yesterday, this year a date, before the ISO date', () => {
  assert.equal(when(new Date(2026, 11, 16, 9, 5).getTime(), NOW), 'today 09:05');
  assert.equal(day(new Date(2026, 11, 16, 9, 5).getTime(), NOW), 'today');
  assert.equal(day(new Date(2026, 2, 3, 12, 0).getTime(), NOW), 'Mar 3');
  assert.equal(when(new Date(2026, 11, 15, 23, 59).getTime(), NOW), 'yesterday 23:59');
  assert.equal(when(new Date(2026, 2, 3, 12, 0).getTime(), NOW), 'Mar 3');
  assert.equal(when(new Date(2025, 11, 31, 12, 0).getTime(), NOW), '2025-12-31');
  assert.equal(when('', NOW), '');
});

test('checkedWords: never, or when; nothing while unavailable', () => {
  assert.equal(checkedWords(ex('unavailable')), '');
  assert.equal(checkedWords({ available: true, checkedAt: '' }), 'Never checked');
  assert.match(checkedWords(ex('installing'), NOW), /^Checked /);
});

test('stateOf: one element a row — update, working, failed, up to date, not checked, unavailable', () => {
  const b = ex('builtin-updates-available');
  assert.deepEqual(stateOf(H(b, 'claude'), b), { kind: 'update', action: 'Update' });
  const i = ex('installing');
  assert.deepEqual(stateOf(H(i, 'claude'), i), { kind: 'working', text: 'Installing 2.1.347' });
  const f = ex('failed');
  assert.deepEqual(stateOf(H(f, 'gemini'), f), { kind: 'failed', text: 'Failed', action: 'Try again' });
  assert.deepEqual(stateOf(H(f, 'claude'), f), { kind: 'ok', text: 'Up to date' });
  const u = ex('unavailable');
  assert.deepEqual(stateOf(H(u, 'claude'), u), { kind: 'none' });
  const never = { ...H(b, 'claude'), update: false, latest: { packages: [], checkedAt: '', error: '' } };
  assert.deepEqual(stateOf(never, b), { kind: 'idle', text: 'Not checked yet' });
  const unreached = { ...never, latest: { packages: [], checkedAt: '2026-12-15T14:00:00Z', error: 'registry.npmjs.org: connection refused' } };
  assert.deepEqual(stateOf(unreached, b), { kind: 'idle', text: 'Couldn\'t check' });
  assert.equal(stateOf({ ...H(b, 'claude'), state: 'verifying' }, b).text, 'Checking 2.1.347');
  assert.equal(stateOf({ ...H(b, 'claude'), state: 'checking' }, b).text, 'Checking for updates');
  assert.ok(working({ state: 'verifying' }) && !working({ state: 'failed' }));
  // this image runs the latest: Update is for the sandboxes on older images (updateScope, olderImages)
  const o = ex('older-images');
  assert.deepEqual(stateOf(H(o, 'codex'), o), { kind: 'older', text: 'Up to date here', action: 'Update 1 older image' });
  assert.deepEqual(stateOf({ ...H(o, 'codex'), olderImages: 3 }, o).action, 'Update 3 older images');
  assert.deepEqual(stateOf(H(o, 'claude'), o), { kind: 'ok', text: 'Up to date' }, 'a release in force for older images, nothing to update');
});

test('inUse, latestOf: the CLI\'s version and its chip; why there is no latest', () => {
  const m = ex('managed-previous-kept');
  const at = Date.parse(H(m, 'claude').active.installedAt), local = new Date(at); // (whatever zone the test runs in)
  const c = inUse(H(m, 'claude'), at + 60000);
  assert.equal(c.ver, '2.1.350');
  assert.equal(c.managed, true);
  assert.equal(c.chip, 'Updated today');
  assert.equal(inUse(H(m, 'claude'), at + 3 * 86400000).chip, `Updated ${local.toLocaleString('en-US', { month: 'short' })} ${local.getDate()}`);
  assert.deepEqual([inUse(H(m, 'codex')).ver, inUse(H(m, 'codex')).chip], ['0.156.1', 'Built in']);
  assert.equal(inUse({ active: { source: 'builtin', packages: [{ name: 'x', version: '' }] } }).ver, '', 'a base that doesn\'t say: unknown');
  const o = ex('older-images');
  assert.deepEqual([inUse(H(o, 'claude')).ver, inUse(H(o, 'claude')).chip], ['2.1.350', 'Built in'], 'In use is what a new session on this image runs');
  assert.deepEqual(latestOf(H(m, 'codex')), { ver: '0.177.4', text: '' });
  assert.deepEqual(latestOf({ latest: { packages: [], error: 'x' } }), { ver: '', text: 'unknown' }, 'the state beside it says why');
  assert.deepEqual(latestOf({ latest: { packages: [] } }), { ver: '', text: 'unknown' });
});

test('notesOf: a failure\'s reason, an unreadable registry, an update for older images only', () => {
  const f = ex('failed');
  const n = notesOf(H(f, 'gemini'), f);
  assert.equal(n.length, 1);
  assert.equal(n[0].tone, 'bad');
  assert.match(n[0].text, /^The update failed, so new sessions keep Gemini CLI 0\.60\.0\. @google\/gemini-cli 0\.73\.0: gemini --version said "0\.72\.0", not 0\.73\.0\.$/);
  assert.deepEqual(notesOf(H(f, 'claude'), f), []);
  const e = { ...H(f, 'codex'), latest: { ...H(f, 'codex').latest, error: 'registry.npmjs.org answered 503' } };
  assert.match(notesOf(e, f)[0].text, /couldn't read the latest version \(the last known is 0\.177\.4\)\. registry\.npmjs\.org answered 503\./);
  // an update for older images is the table's one line, not a row's
  const ov = ex('older-images');
  assert.deepEqual(ov.harnesses.map((h) => notesOf(h, ov)), [[], [], [], [], []]);
  assert.deepEqual(notesOf(H(ex('unavailable'), 'claude'), ex('unavailable')), []);
});

test('olderWords: one line for the table, however many rows update older images alone', () => {
  const ov = ex('older-images');
  assert.equal(ov.harnesses.filter((h) => h.updateScope === 'olderImages').length, 3);
  assert.equal(olderWords(ov), 'Up to date here: the current base image already runs the latest. Sandboxes still on an older image (tile sandboxes and terminals not yet moved to the current one) run that image\'s own version; Update installs the latest for them.');
  const three = { ...ov, harnesses: ov.harnesses.map((h) => (h.updateScope === 'olderImages' ? { ...h, olderImages: 3 } : h)) };
  assert.match(olderWords(three), /still on 3 older images .* run their image's own version/);
  const mixed = { ...ov, harnesses: ov.harnesses.map((h, i) => (h.updateScope === 'olderImages' ? { ...h, olderImages: i } : h)) };
  assert.match(olderWords(mixed), /Sandboxes still on older images \(/, 'counts that differ: no number');
  assert.equal(olderWords(ex('builtin-updates-available')), '');
  assert.equal(olderWords(ex('unavailable')), '');
});

test('busyWords: one install at a time, named', () => {
  const i = ex('installing');
  assert.equal(busyWords(i, H(i, 'codex')), 'One install runs at a time: Claude Code is being installed.');
  assert.equal(busyWords(i, H(i, 'claude')), '');
});

test('sources, keptWords: a release in force for older images under a built-in In use is said, not a contradiction', () => {
  const o = ex('older-images');
  const rows = sources(H(o, 'claude'));
  assert.deepEqual(rows.map((r) => [r.key, r.active, !!r.forOlder, r.act && r.act.label]), [['builtin', true, false, null], ['r1797444300', false, true, null], ['latest', false, false, null]]);
  assert.match(keptWords(H(o, 'claude')), /^This image carries 2\.1\.350 itself, so its new sessions run the built-in one; the active release stays in force for sandboxes on older images/);
  assert.match(keptWords(H(o, 'claude')), /A release of Claude Code takes about 1\.3 GiB on disk\.$/);
  assert.match(keptWords(H(ex('managed-previous-kept'), 'claude')), /^New sessions run the version in use/);
});

test('sources, pkgCols: built in, each kept release, the latest; the CLI first', () => {
  const m = ex('managed-previous-kept');
  const rows = sources(H(m, 'claude'), NOW);
  assert.deepEqual(rows.map((r) => r.key), ['builtin', 'r1797440700', 'r1797343500', 'latest']);
  assert.deepEqual(rows.map((r) => r.act && r.act.label), ['Use built-in', null, 'Use previous', null]);
  assert.deepEqual(rows.map((r) => r.active), [false, true, false, false]);
  assert.equal(rows[2].pkgs['@anthropic-ai/claude-code'], '2.1.347');
  assert.deepEqual(pkgCols(H(m, 'claude')), [{ name: '@anthropic-ai/claude-code', role: 'CLI' }, { name: '@agentclientprotocol/claude-agent-acp', role: 'Adapter' }]);
  assert.deepEqual(pkgCols(H(m, 'gemini')), [{ name: '@google/gemini-cli', role: 'CLI' }]);
  const b = sources(H(m, 'codex'), NOW);
  assert.equal(b[0].active, true);
  assert.equal(b[0].act, null, 'built in, in use: no Use built-in');
});

test('badgeOf: the count of updates, a failure marks it as needing you', () => {
  assert.deepEqual(badgeOf(ex('builtin-updates-available')), { count: 4, needs: false, note: '4 updates available' });
  assert.deepEqual(badgeOf(ex('failed')), { count: 3, needs: true, note: '2 updates available, 1 failed' });
  assert.deepEqual(badgeOf(ex('installing')), { count: 3, needs: false, note: '3 updates available' });
  assert.equal(badgeOf(ex('unavailable')), null);
  assert.equal(badgeOf({ available: true, harnesses: [] }), null);
});

test('shownValue: the bound on harnesses with one switched; all of them back is "any"', () => {
  const ids = ['claude', 'codex', 'gemini', 'opencode'];
  const any = { harnesses: 'any', knownHarnesses: ids };
  assert.deepEqual(shownValue(any, ids, 'opencode', false), ['claude', 'codex', 'gemini']);
  assert.equal(shownValue(any, ids, 'opencode', true), undefined, 'already shown: nothing to write');
  assert.equal(shownValue({ harnesses: ['claude', 'codex', 'gemini'], knownHarnesses: ids }, ids, 'opencode', true), 'any');
  assert.deepEqual(shownValue({ harnesses: ['claude'], knownHarnesses: ids }, ids, 'gemini', true), ['claude', 'gemini']);
  assert.deepEqual(shownValue({ harnesses: ['claude'], knownHarnesses: ids }, ids, 'claude', false), [], 'the last one off: none shown');
  assert.deepEqual(shownValue(null, ids, 'codex', false), ['claude', 'gemini', 'opencode'], 'no policy read: every known one');
  assert.ok(isShown({ harnesses: 'any' }, 'x') && isShown(null, 'x') && !isShown({ harnesses: ['a'] }, 'x'));
});

const PROVS = [
  { id: 'claude', name: 'Claude Code', version: '2.1.350', modes: [{ id: 'default', name: 'Default' }, { id: 'acceptEdits', name: 'Accept edits' }, { id: 'bypassPermissions', name: 'Bypass permissions', explicit: true }], defaultMode: 'default' },
  { id: 'codex', name: 'Codex', llm: { use: 'connector', forced: true } },
  { id: 'gemini', name: 'Gemini CLI', llm: { use: 'signin', reason: 'the workspace connector can\'t serve it' } },
  { id: 'opencode', name: 'OpenCode', login: 'opencode auth login' },
];

test('personRows: shown ones in order, the workspace\'s switched-off ones last; hidden and default from the preferences', () => {
  const prefs = { harness: 'claude', harnesses: { gemini: { hidden: true } } };
  const rows = personRows({ providers: PROVS, prefs, policy: { harnesses: ['claude', 'gemini', 'opencode'] } });
  assert.deepEqual(rows.map((r) => [r.id, r.hidden, r.isDefault, r.off]), [
    ['claude', false, true, false], ['gemini', true, false, false], ['opencode', false, false, false], ['codex', false, false, true]]);
  assert.equal(rows[0].version, '2.1.350');
  // no preferences (view-as): the rows' own hidden
  const ro = personRows({ providers: [{ id: 'x', hidden: true }], prefs: null, policy: null });
  assert.deepEqual([ro[0].hidden, ro[0].isDefault], [true, false]);
});

test('signinChip: a saved sign-in, one to sign in again, the connector, one needed, none', () => {
  const sig = { harnesses: [
    { id: 'claude', signins: [{ id: 's1', name: 'Work', default: true }] },
    { id: 'codex', signins: [] },
    { id: 'gemini', signins: [] },
    { id: 'fake', signins: [{ id: 's2', name: 'Old', default: true, refusedAt: 5, refused: '401' }] },
  ] };
  assert.deepEqual([signinChip(PROVS[0], sig).text, signinChip(PROVS[0], sig).tone], ['Saved: Work', 'ok']);
  assert.equal(signinChip(PROVS[1], sig).text, 'LLM connector');
  assert.deepEqual([signinChip(PROVS[2], sig).text, signinChip(PROVS[2], sig).needs], ['Needs a sign-in', true]);
  assert.equal(signinChip(PROVS[3], sig).text, 'Signs in on each tile', 'xbind keeps none for it');
  assert.deepEqual([signinChip({ id: 'fake' }, sig).text, signinChip({ id: 'fake' }, sig).needs], ['Sign in again', true]);
  assert.equal(signinChip({ id: 'fake' }, { harnesses: [{ id: 'fake', signins: [{ name: 'E', default: true, expiresAt: 1 }] }] }, 10).text, 'Sign in again');
  assert.equal(signinChip({ id: 'codex' }, sig).text, 'No saved sign-in');
});

test('modeChoice: the agent\'s own default first, never a bypass mode — named instead', () => {
  const m = modeChoice(PROVS[0], { mode: 'acceptEdits' });
  assert.deepEqual(m.options.map((o) => o.value), ['', 'default', 'acceptEdits']);
  assert.equal(m.options[0].name, 'The agent\'s own default (Default)');
  assert.equal(m.value, 'acceptEdits');
  assert.deepEqual(m.never, ['Bypass permissions']);
  assert.equal(modeChoice(PROVS[0], { mode: 'bypassPermissions' }).value, '', 'a saved bypass mode reads as the default, as the launcher takes it');
  assert.equal(modeChoice(PROVS[0], null).value, '');
  assert.match(neverWords(['Yolo'], 'Fake'), /^Not offered as a default: Yolo\. It skips every check Fake has of its own; pick it in a session/);
});

test('xbin Agent (D342): part of xbin — xbind\'s version, no update, no latest, no sign-in; the default when nothing is picked', () => {
  for (const name of ['builtin-updates-available', 'failed', 'installing', 'managed-previous-kept', 'older-images', 'unavailable']) {
    const v = ex(name), x = H(v, 'xbin');
    assert.equal(v.harnesses[0].id, 'xbin', `${name}: its row first`);
    assert.equal(x.partOf, 'xbin');
    assert.deepEqual(stateOf(x, v), { kind: 'ok', text: PART_OF.state }, name);
    assert.deepEqual(notesOf(x, v), []);
    assert.equal(x.update, false);
  }
  const x = H(ex('builtin-updates-available'), 'xbin');
  assert.deepEqual(inUse(x), { ver: '0.3.99', chip: 'Part of xbin', managed: false, title: PART_OF.title });
  assert.deepEqual(latestOf(x), { ver: '', text: 'with xbin' });
  assert.equal(badgeOf({ available: true, harnesses: [x] }), null, 'never an update to count');
  // a person's section: no sign-in of any kind
  assert.deepEqual([signinChip({ id: 'xbin', connectorOnly: true }, null).text, signinChip({ id: 'xbin', connectorOnly: true }, null).needs], ['Workspace models', false]);
  const un = signinChip({ id: 'xbin', connectorOnly: true, unavailable: 'xbin Agent has no model to run on' }, { harnesses: [] });
  assert.deepEqual([un.text, un.tone, un.title], ['Not available', 'warn', 'xbin Agent has no model to run on']);
  // the default radio: the person's pick, else xbind's `default` row — never decided here
  const provs = [{ id: 'xbin', default: true }, { id: 'claude' }];
  assert.deepEqual(personRows({ providers: provs, prefs: { harnesses: {} }, policy: null }).map((r) => [r.id, r.isDefault, r.picked]), [['xbin', true, false], ['claude', false, false]]);
  assert.deepEqual(personRows({ providers: provs, prefs: { harness: 'claude', harnesses: {} }, policy: null }).map((r) => [r.id, r.isDefault, r.picked]), [['xbin', false, false], ['claude', true, true]]);
  assert.deepEqual(personRows({ providers: provs, prefs: null, policy: null }).map((r) => r.isDefault), [false, false], 'no preferences (view-as): nothing chosen');
  assert.equal(isShown({ harnesses: ['claude', 'xbin'] }, 'xbin'), true);
});


// Codex's own login in the person's home (GET /agent/signins ownLogin):
// named — "ChatGPT, signed in in your home" when xbin saw it made by its
// device code — before a saved key where it wins (it does for Codex: a CLI
// that keeps its key in a file starts on its home's), after one otherwise.
test('the Sign-in column names a home login', async () => {
  const { signinChip: chip } = await import('../web/harness-words.js');
  const row = { id: 'codex', name: 'Codex' };
  const sig = (own, saved = []) => ({ harnesses: [{ id: 'codex', signins: saved, ownLogin: own }] });
  assert.equal(chip(row, sig({ via: 'chatgpt', wins: true })).text, 'ChatGPT, signed in in your home');
  assert.equal(chip(row, sig({})).text, 'Signed in in your home');
  const saved = [{ id: 's1', name: 'Work', default: true }];
  assert.equal(chip(row, sig({ via: 'chatgpt', wins: true }, saved)).text, 'ChatGPT, signed in in your home');
  assert.equal(chip(row, sig({ via: 'chatgpt' }, saved)).text, 'Saved: Work');
  assert.equal(chip(row, sig(undefined, saved)).text, 'Saved: Work');
  assert.ok(!chip(row, sig({ via: 'chatgpt', wins: true })).title.includes('·'));
});
