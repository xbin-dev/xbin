// The scm-github template's view in the xbin app: its words and decisions
// (model/inbox.js, model/pull.js, pure) and its flows, played in node against
// the stand-in GitHub of the app's UI tests (testdata/e2e-tiles/gh/stub.js) —
// approve, merge, comment, run again, sign in; and that an app from before its
// controls gets the short view with nothing unsupported.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { runNative } from './xbn/node.mjs';
import { fullCaps } from '../web/xb/vocab.js';
import { parseRoute, itemRoute, filters, shown, line, checks, repoSuggestions, oneOwner } from '../builtin-templates/scm-github/model/inbox.js';
import { stateOf, checksHead, holds, nextAct, mergeAsk, took, delta, readable, quoted, logTail } from '../builtin-templates/scm-github/model/pull.js';

const ROOT = new URL('..', import.meta.url).pathname;
const NOW = Date.parse('2026-12-26T14:13:20Z');

// ── words ─────────────────────────────────────────────────────────────────────────────
const it = (o) => ({ kind: 'pull', repo: 'acme/web', number: 7, title: 'Retry', updated: 1, review: 'required', checks: { state: 'success', passed: 3, total: 3 }, ...o });

test('addresses: a pull request, an issue, the list; nothing else is one', () => {
  assert.deepEqual(parseRoute('#pr=acme/web.js/42'), { kind: 'pull', repo: 'acme/web.js', number: 42 });
  assert.deepEqual(parseRoute('issue=acme/web/9'), { kind: 'issue', repo: 'acme/web', number: 9 });
  for (const h of ['', '#pulls', '#pr=acme/web', '#pr=acme/../x/1', '#pr=a/b/c/1', 'pr=acme/web/0x1']) assert.equal(parseRoute(h).kind, 'list', h);
  assert.equal(parseRoute('#signin').kind, 'signin');
  assert.equal(itemRoute(it({})), 'pr=acme/web/7');
  assert.equal(itemRoute(it({ kind: 'issue' })), 'issue=acme/web/7');
});

test('a filter that would show nothing is left out, but for the one chosen', () => {
  const items = [it({ mine: true, waits: 'failing' }), it({ number: 8 })];
  assert.deepEqual(filters(items, 'all').map((f) => f.value), ['all', 'waits', 'mine', 'reviews']);
  assert.deepEqual(filters(items, 'issues').map((f) => f.value), ['all', 'waits', 'mine', 'reviews', 'issues']);
  assert.equal(filters(items, 'all')[1].badge, '1');
});

test('what waits stands first, whatever is searched; a search has words and repositories', () => {
  const items = [it({ number: 1, author: 'ada' }), it({ number: 2, waits: 'review', title: 'Dark mode' }), it({ number: 3, repo: 'acme/api', kind: 'issue', checks: undefined, labels: ['bug'] })];
  const at = (o) => { const r = shown(items, o); return [r.waiting.map((x) => x.number), r.rest.map((x) => x.number)]; };
  assert.deepEqual(at({}), [[2], [1, 3]]);
  assert.deepEqual(at({ query: 'dark MODE' }), [[2], []]);
  assert.deepEqual(at({ query: '#1' }), [[], [1]]);
  assert.deepEqual(at({ query: 'bug' }), [[], [3]]);
  assert.deepEqual(at({ repos: ['acme/api'] }), [[], [3]]);
  assert.deepEqual(repoSuggestions(items, 'ap'), ['acme/api']);
  assert.deepEqual(repoSuggestions(items, 'ap', ['acme/api']), []);
  assert.equal(oneOwner(items), true);
  assert.equal(oneOwner([...items, it({ repo: 'other/x' })]), false);
});

test('a row: which one, what it waits for; what is as it should be isn’t said', () => {
  const failing = { state: 'failure', passed: 2, total: 3, failing: ['lint'] };
  const rows = [
    [it({ waits: 'review', author: 'ada' }), 'acme/web #7, ada asks for your review', 'accent'],
    [it({ waits: 'review', author: 'ada', checks: failing }), 'acme/web #7, ada asks for your review, lint failed', 'accent'],
    [it({ waits: 'failing', mine: true, author: 'me', checks: failing }), 'acme/web #7, lint failed', 'danger'],
    [it({ waits: 'merge', mine: true }), 'acme/web #7, ready to merge', 'ok'],
    [it({ draft: true, mine: true }), 'acme/web #7, draft', 'muted'],
    [it({ mine: true, checks: { state: 'pending', passed: 1, total: 3 } }), 'acme/web #7, 1 of 3 checks done', 'warn'],
    [it({ mine: true, review: '' }), 'acme/web #7, 3 checks passed', 'muted'],
    [it({ kind: 'issue', assigned: true, comments: 1, checks: undefined }), 'acme/web #7, assigned to you, 1 comment', 'ok'],
  ];
  for (const [x, words, tone] of rows) { const l = line(x); assert.deepEqual([l.words, l.tone], [words, tone]); }
  assert.equal(line(rows[5][0]).live, 'work');
  assert.equal(line(rows[0][0], true).words.startsWith('web #7'), true);
  assert.equal(checks({ state: 'failure', passed: 0, total: 9, failing: ['a', 'b'] }).text, '2 checks failed');
});

const pr = (o) => ({ number: 7, repo: 'acme/web', title: 'Retry', state: 'open', mine: false, base: { ref: 'main' }, commits: 3, people: [], can: {}, merge: { state: 'clean', can: false }, checks: { state: 'success', ok: 1, total: 1, list: [] }, ...o });
const bad = { state: 'failure', ok: 0, total: 1, list: [{ state: 'failed' }] };

test('the one thing to do now', () => {
  const next = (o, me = 'me') => nextAct(pr(o), me)?.id ?? null;
  assert.equal(next({ can: { review: true } }), 'approve');
  assert.equal(next({ can: { review: true }, people: [{ login: 'Me', state: 'approved' }], merge: { can: true } }), 'merge');
  assert.equal(next({ can: { review: true }, people: [{ login: 'me', state: 'changes_requested' }] }), 'approve');
  assert.equal(next({ mine: true, draft: true, can: { ready: true } }), 'ready');
  assert.equal(next({ mine: true, can: { rerun: true }, checks: bad, merge: { can: true } }), 'rerun');
  assert.equal(next({ mine: true, checks: bad, merge: { can: true } }), 'merge', 'GitHub would merge it: a check that isn’t required failed');
  assert.equal(next({ mine: true }), null);
  assert.equal(next({ state: 'merged', can: { review: true }, merge: { can: true } }), null);
});

test('what holds it, how it is merged, how it stands', () => {
  const h = (state, o = {}) => holds(pr({ merge: { state }, ...o }));
  assert.equal(h('dirty'), 'Conflicts with main');
  assert.equal(h('behind'), 'Behind main');
  assert.equal(h('blocked'), 'Needs an approval');
  assert.equal(h('blocked', { checks: bad }), 'Its checks failed');
  assert.equal(h('blocked', { review: 'approved' }), 'Held by a rule of the branch');
  assert.equal(h('clean'), '');
  assert.equal(h('dirty', { state: 'closed' }), '');
  assert.deepEqual(mergeAsk(pr({}), 'squash'), { title: 'Merge #7 into main?', message: 'Retry\nacme/web: 3 commits as one.' });
  assert.equal(mergeAsk(pr({ commits: 1 }), 'merge').message, 'Retry\nacme/web: 1 commit and a merge commit.');
  assert.equal(stateOf(pr({ draft: true })).text, 'Draft');
  assert.equal(stateOf(pr({ draft: true, state: 'closed' })).text, 'Closed');
  assert.equal(checksHead({ list: [], total: 0, ok: 0 }), null);
  assert.deepEqual(checksHead({ list: [{ state: 'ok' }], total: 1, ok: 1 }), { title: '1 check passed', tone: 'ok', icon: 'check-circle', open: false });
  assert.equal(checksHead({ list: [{ state: 'failed' }, { state: 'running' }] }).title, '1 check failed');
  assert.equal(took({ started: 1000, completed: 49000 }), '48 s');
  assert.equal(took({ started: 1000, completed: 181000 }), '3 min');
  assert.equal(took({ started: 1000 }), '');
  assert.deepEqual([delta({ add: 3, del: 1 }), delta({ add: 0, del: 0, status: 'renamed' }), delta({ add: 0, del: 0, none: true })], ['+3 −1', 'moved', 'binary']);
});

test('text people and CI wrote: read, not drawn as a page', () => {
  assert.equal(readable('<!-- a template\nleft this -->\nHi\r\n<details><summary>More</summary>\n\n<b>bold</b></details>'), 'Hi\n**More**\n\nbold');
  assert.equal(readable('![a map](https://x.example/m.png)\n<img width="3" src="https://x.example/p.png">'), '[a map](https://x.example/m.png)\n[Picture](https://x.example/p.png)');
  assert.equal(readable('```html\n<b>x</b>\n```'), '```html\n<b>x</b>\n```');
  assert.equal(readable('<!-- never closed'), '');
  assert.equal(readable('<img src="javascript:alert(1)">'), '');
  assert.equal(quoted('a\n\nb'), '> a\n>\n> b\n\n');
  assert.equal(logTail('\u001b[31m2026-10-03T10:00:00.123Z ##[error]boom\u001b[0m\nlast\n\n'), 'Error: boom\nlast');
  assert.equal(logTail('1\n2\n3', 2), '2\n3');
});

// ── flows ─────────────────────────────────────────────────────────────────────────────
// play({hash, stub, calls, steps}) → the run, with what the view asked of its backend (r.extra)
async function play({ stub = {}, steps = [], ...data }, caps) {
  const dir = mkdtempSync(join(tmpdir(), 'scm-native-'));
  try {
    writeFileSync(join(dir, 'setup.mjs'), 'export default () => {};\nexport const result = () => globalThis.GH_CALLS;\n');
    writeFileSync(join(dir, 'state.js'), `globalThis.GH_STUB = ${JSON.stringify(stub)};\n`);
    writeFileSync(join(dir, 'native.js'), `import './state.js';\nimport '${ROOT}native/ios/scripts/testdata/e2e-tiles/gh/stub.js';\nimport '${ROOT}builtin-templates/scm-github/native.js';\n`);
    const r = await runNative({ entry: join(dir, 'native.js'), data: { self: 'apps/gh', now: NOW, tz: 'UTC', locale: 'en-US', setup: join(dir, 'setup.mjs'), ...data }, steps, ...(caps ? { caps } : {}) });
    assert.deepEqual(r.errors, []);
    assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []);
    r.posts = r.extra.filter((c) => c.method !== 'GET' && c.path !== '/api/seen').map(({ path, body }) => [path, body]);
    return r;
  } finally { rmSync(dir, { recursive: true, force: true }); }
}
const nodes = (n, out = []) => { if (n) { out.push(n); for (const c of n.c ?? []) nodes(c, out); } return out; };
const all = (r, t, p = {}) => nodes(r.tree.root).filter((n) => n.t === t && Object.entries(p).every(([k, v]) => n.p?.[k] === v));
const one = (r, t, p) => { const l = all(r, t, p); assert.equal(l.length, 1, `${t} ${JSON.stringify(p)}: ${l.length}`); return l[0]; };
const tap = (select, extra = {}) => ({ event: { select, type: 'tap', payload: {}, ...extra } });
const toast = (r) => r.calls.filter((c) => c.what === 'toast').map((c) => (c.args[0] ?? c.args).text);

test('the inbox: what waits first, no sentence and no · in it', async () => {
  const r = await play({});
  assert.deepEqual(all(r, 'section').map((s) => s.p.title), ['Waits for you', 'Open']);
  assert.equal(one(r, 'section', { title: 'Waits for you' }).c.length, 3);
  assert.equal(JSON.stringify(r.tree).includes('·'), false);
  assert.ok(r.messages.some((m) => m.op === 'meta' && m.badge === '3') || JSON.stringify(r.messages).includes('"badge":"3"'));
});

test('approve: asked once, about the commit that was read; it waits no more', async () => {
  const r = await play({ hash: '#pr=northlight/harbour/231', calls: { choose: 'approve' }, steps: [tap('button[label=Approve]')] });
  assert.deepEqual(r.posts, [['/api/pull/review', { repo: 'northlight/harbour', number: 231, event: 'approve', body: '', sha: 'a'.repeat(40) }]]);
  assert.match(r.calls.find((c) => c.what === 'choose').args.title ?? r.calls.find((c) => c.what === 'choose').args[0].title, /^Approve #231\?$/);
  assert.deepEqual(toast(r), ['Approved #231']);
  assert.equal(one(r, 'section', { title: 'Waits for you' }).c.length, 2);
  assert.equal(all(r, 'menu', { label: 'Merge' }).length, 1, 'approved: it can be merged now');
});

test('merge: asked with its name and its branch; a No merges nothing; the way is chosen by a long press', async () => {
  const no = await play({ hash: '#pr=northlight/lamps/77', steps: [tap('menu[label=Merge]')] });
  assert.deepEqual(no.posts, []);
  const yes = await play({ hash: '#pr=northlight/lamps/77', calls: { choose: 'go' }, steps: [tap('menu[label=Merge]')] });
  assert.deepEqual(yes.posts, [['/api/pull/merge', { repo: 'northlight/lamps', number: 77, method: 'squash', sha: 'c'.repeat(40) }]]);
  assert.equal(all(yes, 'menu', { label: 'Merge' }).length, 0);
  assert.ok(all(yes, 'text').some((t) => t.p.text === 'Merged by nora-lind'));
  const other = await play({ hash: '#pr=northlight/lamps/77', calls: { choose: 'go' }, steps: [tap('menu[label=Merge] button[label="Rebase and merge"]')] });
  assert.equal(other.posts[0][1].method, 'rebase');
});

test('a comment: quoted from the words selected, held while unsent, sent once; a failure keeps it', async () => {
  const quote = { event: { select: 'section[title=Description] markdown', type: 'selection', payload: { id: 'quote', text: 'the berth keeps its id' } } };
  const w = await play({ hash: '#pr=northlight/harbour/231', steps: [quote] });
  assert.equal(one(w, 'field').p.value, '> the berth keeps its id\n\n');
  assert.equal(all(w, 'sheet', { open: true })[0].p.hold, false, 'only a quote: nothing to lose');
  const text = '> the berth keeps its id\n\nGood.';
  const write = [quote, { event: { select: 'field', type: 'input', payload: { value: text } } }];
  const held = await play({ hash: '#pr=northlight/harbour/231', calls: { choose: 'keep' }, steps: [...write, { event: { select: 'sheet[open=true]', type: 'attempt', payload: {} } }, tap('toolbar[place=bottom] button[label=Comment]')] });
  assert.equal(one(held, 'field').p.value.startsWith(text), true, 'kept for later');
  const sent = await play({ hash: '#pr=northlight/harbour/231', steps: [...write, tap('button[label=Send]')] });
  assert.deepEqual(sent.posts, [['/api/comment', { repo: 'northlight/harbour', number: 231, body: text }]]);
  assert.equal(all(sent, 'sheet', { open: true }).length, 0);
  assert.ok(all(sent, 'markdown').length > all(w, 'markdown').length, 'it stands in the conversation');
});

test('what failed: first in the checks, with its notes and log; run again', async () => {
  const r = await play({ hash: '#pr=northlight/harbour/228', steps: [tap('row[title="e2e (webkit)"]')] });
  assert.ok(all(r, 'row', { title: 'keeps the lifts of a renamed berth' }).length, 'what it noted');
  assert.match(one(r, 'code').p.text, /^Running 118 tests/);
  const again = await play({ hash: '#pr=northlight/harbour/228', steps: [tap('button[label="Run again"]')] });
  assert.deepEqual(again.posts, [['/api/pull/rerun', { repo: 'northlight/harbour', number: 228, sha: 'b'.repeat(40) }]]);
  assert.equal(all(again, 'row', { title: '1 check running' }).length, 1);
});

test('the files: one a page, turned by a swipe, a button or the list of them', async () => {
  const open = [tap('row[title="schedule.go"]')], base = { hash: '#pr=northlight/harbour/231' };
  const at = (r) => all(r, 'screen').at(-1).p;
  assert.deepEqual([at(await play({ ...base, steps: open })).title, at(await play({ ...base, steps: open })).subtitle], ['schedule.go', '1 of 5']);
  assert.equal(at(await play({ ...base, steps: [...open, tap('button[label="Next file"]')] })).title, 'schedule_test.go');
  assert.equal(at(await play({ ...base, steps: [...open, { event: { select: 'pager', type: 'change', payload: { key: 'docs/schedule.md' } } }] })).title, 'schedule.md');
});

test('ready for review, with a way back; unread again; an issue closed', async () => {
  const d = await play({ hash: '#pr=northlight/lamps/80', calls: { toast: 'action' }, steps: [tap('toolbar[place=bottom] button[label="Ready for review"]')] });
  assert.deepEqual(d.posts.map((p) => p[1].draft), [false, true], 'and Undo');
  const u = await play({ steps: [{ event: { select: 'row[title="Winter opening hours"] actions[edge=leading] button', type: 'tap', payload: {} } }] });
  assert.equal(one(u, 'row', { title: 'Winter opening hours' }).p.unread, true);
  const i = await play({ hash: '#issue=northlight/harbour/198', steps: [tap('button[label="Close as done"]')] });
  assert.deepEqual(i.posts, [['/api/state', { repo: 'northlight/harbour', number: 198, state: 'closed', reason: 'completed' }]]);
});

test('signed out, not set up, no person here, a failure: each with the one button that helps', async () => {
  const out = await play({ stub: { signin: 'none' }, steps: [tap('button[label="Sign in with GitHub"]'), tap('button[label="Copy and open GitHub"]')] });
  assert.ok(all(out, 'text').some((t) => t.p.text === 'WDJB-MJHT'));
  assert.deepEqual(out.calls.filter((c) => c.what === 'copy' || c.what === 'open').map((c) => c.what), ['copy', 'open']);
  assert.equal(one(await play({ stub: { signin: 'none', configured: false, manager: true } }), 'button', { label: 'Set it up' }).p.action.web, '');
  assert.equal(all(await play({ stub: { partition: 'global' } }), 'row', { title: 'App' }).length, 1);
  assert.equal(all(await play({ stub: { fail: 'api/inbox' } }), 'button', { label: 'Try again' }).length, 1);
  assert.equal(all(await play({ stub: { fail: 'api/pull$' }, hash: '#pr=northlight/harbour/231' }), 'button', { label: 'Try again' }).length, 1);
});

test('notifications: offered once, off until taken', async () => {
  const on = await play({ steps: [tap('button[label="Turn on"]')] });
  assert.deepEqual(on.posts, [['/api/tell', { reviews: true, mine: true, comments: true }]]);
  assert.equal(all(on, 'button', { label: 'Turn on' }).length, 0);
  assert.equal(all(await play({ stub: { webhooks: 'inactive' } }), 'button', { label: 'Turn on' }).length, 0, 'nothing would come');
});

test('an app from before the controls: the short view, nothing unsupported', async () => {
  const caps = fullCaps();
  delete caps.prims.pager; caps.prims.picker = 3; caps.prims.menu = 2; caps.prims.sheet = 2; caps.prims.row = 4; caps.prims.actions = 2;
  const r = await play({ hash: '#pulls' }, caps);
  assert.equal(r.tree.root.t, 'nav');
  assert.ok(all(r, 'row').some((x) => x.p.title.startsWith('Keep the lift')));
});
