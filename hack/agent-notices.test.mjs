// hack/agent-notices.test.mjs — "Don't show this again" on xbin's
// informational lines in the Agent tab, run by `make js-test`: the key (a
// line's words), the person's `dismissed` pref's `notices` kind (normalised,
// dismissed, restored, bounded; a stored value from before it), the shell's
// settings count and restore over it (an older shell's too), the fold's
// `info` and which notices it offers or hides, and the kit's noticeView
// with and without the hook. The browser side — the ×, hover and keyboard,
// other pages, Settings — is hack/ui-harness's noticeDismiss pass.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as nodeModule from 'node:module';
import { installHooks } from './xbn/hooks.mjs';
import {
  KINDS, NOTICES, noticeKey, normDismissed, isDismissed, dismiss, restore, dismissNotice, boundNotices, noticeStale, updateDismissed,
} from '../web/bx-dismiss.js';
import { Fold, blockOf, noticeOffer } from '../web/agent-fold.js';

installHooks(); // /vendor/<name> as xbind serves it
// the kit's views import lit, which wants a browser's globals as it loads: the least of them, for drawing templates
// (never rendered here — their strings and values are read)
globalThis.window ??= globalThis;
globalThis.HTMLElement ??= class {};
globalThis.customElements ??= { define() {}, get() {} };
globalThis.document ??= { createTreeWalker: () => ({}), createElement: () => ({ content: {} }), createComment: () => ({}), addEventListener() {}, documentElement: {} };
// the shell's bare `lit` (its import map's) for shell-alerts.js
nodeModule.registerHooks({
  resolve: (spec, ctx, next) => (spec === 'lit' ? { url: new URL('../web/vendor/lit-all.min.js', import.meta.url).href, format: 'module', shortCircuit: true } : next(spec, ctx)),
});
const { noticeView, NOTICE_X } = await import('../web/chat/views.js');
const { nothing } = await import('../web/vendor/lit-all.min.js');
const alerts = await import('../workspace-template/shell/shell-alerts.js');

const DAY = 24 * 3600 * 1000;
const iso = (ms) => new Date(ms).toISOString();
const NOW = Date.parse('2026-12-16T12:00:00Z');
const CLAUDE = "Claude Code is not available through the LLM connector yet (it speaks a wire the connector doesn't serve): it runs on your own sign-in";

test('a notice is keyed by its words: the same line in any session, any tile; other words are news', () => {
  assert.equal(noticeKey({ text: 'Using your saved sign-in Personal.' }), 'Using your saved sign-in Personal.');
  assert.equal(noticeKey('Using your saved sign-in Personal.'), 'Using your saved sign-in Personal.', 'a block or its text');
  assert.equal(noticeKey({ text: '  Using your saved\n sign-in\tPersonal. ' }), 'Using your saved sign-in Personal.', 'runs of white space are one space, the ends trimmed');
  assert.notEqual(noticeKey({ text: 'Using your saved sign-in Personal.' }), noticeKey({ text: 'Using your saved sign-in Work.' }), 'another sign-in: another line');
  assert.notEqual(noticeKey({ text: CLAUDE }), noticeKey({ text: CLAUDE.replace('Claude Code', 'Codex') }));
  assert.equal(noticeKey(null), '');
  assert.equal(noticeKey({}), '');
});

test('the pref: the notices kind — normalised, dismissed, restored; a stored value from before it reads as none', () => {
  assert.ok(KINDS.includes('notices'));
  const old = { grants: { 'a|b|reader': 't1' }, alerts: { 'k|m': 't2' }, limits: {} }; // a value stored before the kind
  const n = normDismissed(old);
  assert.deepEqual(n.notices, {});
  assert.deepEqual(n.grants, old.grants, 'the other kinds are as they were');
  assert.deepEqual(normDismissed({ notices: { [CLAUDE]: 't', bad: 5, '': 't' } }).notices, { [CLAUDE]: 't' }, 'junk entries go');
  assert.deepEqual(normDismissed({ notices: ['x'] }).notices, {}, 'a junk kind is none');
  const d = dismissNotice(old, noticeKey({ text: CLAUDE }), iso(NOW));
  assert.ok(isDismissed(d, 'notices', CLAUDE));
  assert.deepEqual(d.grants, old.grants, 'dismissing a line touches no other kind');
  assert.ok(!isDismissed(d, 'notices', 'Using your saved sign-in Personal.'));
  assert.deepEqual(restore(d, 'notices').notices, {});
  assert.deepEqual(restore(d, 'notices', [CLAUDE]).notices, {});
  assert.deepEqual(restore(d, 'notices').grants, old.grants);
});

test('the pref: notices are bounded — the newest NOTICES.max, none older than NOTICES.days', () => {
  assert.deepEqual({ ...NOTICES }, { max: 100, days: 180, renew: 30 });
  let d = normDismissed(null);
  for (let i = 0; i < 130; i++) d = dismissNotice(d, `line ${i}`, iso(NOW - (130 - i) * 60000)); // one a minute, the newest last
  assert.equal(Object.keys(d.notices).length, 100);
  assert.ok(isDismissed(d, 'notices', 'line 129') && isDismissed(d, 'notices', 'line 30') && !isDismissed(d, 'notices', 'line 29'), 'the oldest went');
  d = dismissNotice(normDismissed({ notices: { old: iso(NOW - 181 * DAY), kept: iso(NOW - 179 * DAY), junk: 'yesterday' } }), 'new', iso(NOW));
  assert.deepEqual(Object.keys(d.notices).sort(), ['kept', 'new'], 'a dismissal older than 180 days and one of no readable date go');
  assert.deepEqual(Object.keys(boundNotices({ notices: { a: iso(NOW) } }, iso(NOW)).notices), ['a']);
  // a line still said is renewed once its dismissal is 30 days old: it never ages out
  const s = { notices: { fresh: iso(NOW - 29 * DAY), due: iso(NOW - 31 * DAY), junk: 'x' } };
  assert.equal(noticeStale(s, 'fresh', NOW), false);
  assert.equal(noticeStale(s, 'due', NOW), true);
  assert.equal(noticeStale(s, 'junk', NOW), true);
  const renewed = dismissNotice(s, 'due', iso(NOW));
  assert.equal(renewed.notices.due, iso(NOW));
  assert.equal(noticeStale(renewed, 'due', NOW), false);
});

test('the pref: a value of notices alone is stored, and restoring every kind deletes it', async () => {
  let stored = null;
  const fetchFn = async (url, opts = {}) => {
    if (!opts.method) return stored == null ? { status: 404, ok: false } : { status: 200, ok: true, json: async () => stored };
    if (opts.method === 'PUT') { stored = JSON.parse(opts.body); return { status: 200, ok: true }; }
    if (opts.method === 'DELETE') { const had = stored != null; stored = null; return { status: had ? 200 : 404, ok: had }; }
    throw new Error(opts.method);
  };
  await updateDismissed(fetchFn, (d) => dismissNotice(d, CLAUDE, iso(NOW)));
  assert.deepEqual(stored.notices, { [CLAUDE]: iso(NOW) });
  await updateDismissed(fetchFn, alerts.restoreAll);
  assert.equal(stored, null, 'nothing dismissed: the pref is deleted');
});

test("the settings window's count and restore take the notices in — an older shell's (over KINDS) too", () => {
  const d = normDismissed({ alerts: { 'k|m': 't' }, notices: { [CLAUDE]: 't', 'Using your saved sign-in Personal.': 't' }, later: { x: 't' } });
  assert.equal(alerts.dismissedCount({ _dismissed: d }), 3);
  assert.equal(KINDS.reduce((n, k) => n + Object.keys(d[k] || {}).length, 0), 3, "an older shell's count, over KINDS");
  const back = alerts.restoreAll(d);
  assert.deepEqual(back.notices, {});
  assert.deepEqual(back.alerts, {});
  assert.deepEqual(back.later, { x: 't' }, 'what else the pref holds is kept');
  assert.equal(alerts.dismissedCount({ _dismissed: back }), 0);
  // the row's chips say each kind in words
  const row = alerts.notificationsRows({ _dismissed: d });
  const words = JSON.stringify(row, (k, v) => (typeof v === 'function' ? undefined : v));
  assert.match(words, /agent notices/);
  assert.ok(!words.includes('·'), 'no middot');
});

// a session's log: xbin's lines, informational (info) and not, and an older log's line (no mark)
const log = [
  { seq: 1, type: 'notice', data: { text: CLAUDE, info: true } },
  { seq: 2, type: 'notice', data: { text: 'Using your saved sign-in Personal.', info: true, signin: { source: 'saved', name: 'Personal' } } },
  { seq: 3, type: 'notice', data: { text: "Your saved sign-in Personal isn't used here: it expired — sign in again." } },
  { seq: 4, type: 'message.delta', data: { role: 'user', text: 'hi' } },
  { seq: 5, type: 'notice', data: { text: 'Using your saved sign-in Personal.' } }, // an older xbind's: no mark
  { seq: 6, type: 'notice', data: { text: 'Saved coding-agent sign-ins were switched off for this workspace, so this session — which ran on yours — was ended.' } },
];

test('the fold carries the mark; only a marked line is offered, and a dismissed one is hidden by its words', () => {
  const f = new Fold(log);
  const blocks = f.blocks.map(blockOf);
  const notices = blocks.filter((b) => b.kind === 'notice');
  assert.deepEqual(notices.map((b) => !!b.info), [true, true, false, false, false]);
  assert.equal('info' in notices[2], false, 'an unmarked line carries no field');
  assert.equal(f.st.signin.name, 'Personal', 'the header still has the sign-in');
  // nothing dismissed (or not read yet): the marked lines are offered, shown
  for (const d of [null, normDismissed(null)]) {
    assert.deepEqual(notices.map((b) => noticeOffer(b, d)), [{ key: CLAUDE, hidden: false }, { key: 'Using your saved sign-in Personal.', hidden: false }, null, null, null]);
  }
  // the Claude Code line dismissed: hidden in this session and in a later one that says the same words
  const d = dismissNotice(normDismissed(null), noticeKey(notices[0]), iso(NOW));
  assert.equal(noticeOffer(notices[0], d).hidden, true);
  const later = new Fold([{ seq: 40, type: 'notice', data: { text: `${CLAUDE} `, info: true } }, { seq: 41, type: 'notice', data: { text: CLAUDE.replace('Claude Code', 'Codex'), info: true } }]);
  assert.deepEqual(later.blocks.map(blockOf).map((b) => noticeOffer(b, d).hidden), [true, false], 'the same words hide; other words are news');
  // the unmarked line with the same words as a dismissed one (an older log): shown, as it was
  const d2 = dismissNotice(d, 'Using your saved sign-in Personal.', iso(NOW));
  assert.equal(noticeOffer(notices[1], d2).hidden, true);
  assert.equal(noticeOffer(notices[3], d2), null);
  // a line that is a button or says something went wrong is never offered, whatever its mark
  assert.equal(noticeOffer({ ...notices[0], action: { label: 'Open' } }, d), null);
  assert.equal(noticeOffer({ ...notices[0], tone: 'bad' }, d), null);
  assert.equal(noticeOffer({ kind: 'notice', k: '9', text: '  ', info: true }, d), null, 'no words: nothing to key');
  assert.equal(noticeOffer({ kind: 'assistant', k: '9', text: CLAUDE, info: true }, d), null);
});

// what a lit template holds, as text (its strings and its plain values)
const flat = (t) => (t === nothing || t == null ? '' : typeof t !== 'object' ? String(t) : Array.isArray(t) ? t.map(flat).join('') : t.strings ? t.strings.map((s, i) => s + (i < t.values.length ? flat(t.values[i]) : '')).join('') : '');

test("the kit's noticeView: the host's hook hides a line or gives it a ×; never on a button or a line that went wrong", () => {
  const b = { kind: 'notice', k: '1', v: 0, text: CLAUDE, info: true };
  const asked = [];
  const ctx = (ans) => ({ noticeDismiss: (x) => { asked.push(x.k); return ans; } });
  assert.equal(noticeView(b, ctx({ hidden: true, dismiss() {} })), nothing, 'hidden: nothing drawn');
  const shown = flat(noticeView(b, ctx({ hidden: false, title: 'hide it everywhere', dismiss() {} })));
  assert.match(shown, /class="bxc-acts"><button class="bxc-act" type="button"/);
  assert.match(shown, /aria-label=Don't show this again\s/, '(a bound attribute: its value without quotes here)');
  assert.match(shown, /title=hide it everywhere\s/);
  assert.match(shown, /name="xmark"/);
  assert.ok(shown.includes(CLAUDE));
  assert.ok(shown.indexOf('bxc-acts') < shown.indexOf(CLAUDE), 'the × comes first: floated to the line\'s top right, the text flows around its room');
  assert.equal(NOTICE_X.label, "Don't show this again");
  const none = flat(noticeView(b, ctx(null)));
  assert.ok(!none.includes('bxc-act') && none.includes(CLAUDE), 'null: the line as ever');
  assert.equal(flat(noticeView(b, {})), none, 'a host without the hook: the line as ever');
  asked.length = 0;
  const bad = flat(noticeView({ ...b, tone: 'bad' }, ctx({ hidden: true, dismiss() {} })));
  const act = flat(noticeView({ ...b, action: { label: 'Open the sign-in' } }, { ...ctx({ hidden: true, dismiss() {} }), act() {} }));
  assert.deepEqual(asked, [], 'never asked about a line that went wrong or a button');
  assert.ok(bad.includes(CLAUDE) && !bad.includes('bxc-act') && act.includes('Open the sign-in') && !act.includes('bxc-act'));
  // the fold and the md lines take it too
  assert.match(flat(noticeView({ ...b, fold: true, text: 'Head\nbody' }, ctx({ dismiss() {} }))), /<summary>[\s\S]*Head[\s\S]*bxc-acts[\s\S]*<\/summary>/);
  assert.match(flat(noticeView({ ...b, md: true }, ctx({ dismiss() {} }))), /bxc-nmd[^>]*>.*bxc-acts/s);
});
