// hack/agent-brief-standing.test.mjs — xbin's standing lines under a brief
// (D270): where xbind marks them at a brief's end (briefStanding {at, len},
// UTF-8 bytes) the chrome draws the text above them as the brief — alone
// measured against a row's 12 lines and 1,200 characters, alone deciding
// Show all — and the lines as one labelled element under it; the approval
// says all of the brief was on screen once that text was. No mark, no
// split: never the chrome's own search for the words. Run with `make js-test`.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as W from '../web/agent-chrome-words.js';
import * as S from '../web/agent-start-words.js';
import * as R from '../web/agent-row-words.js';
import { startRows } from '../web/agent-plan-words.js';

// xbin.BriefStanding (sdk/delegate.go), as xbind writes it after a blank line — the test's copy: the chrome has none
const BLOCK = "xbin's standing lines, the same in every brief:\n" +
  '- Keep test and fixture data out of this tile\'s live data: work on a copy, or on a deployment of the tile (/docs/tile-deployments.md).\n' +
  "- Don't restart the live backend unless the task needs it; when you did, say so in your report.\n" +
  '- End your last message with one line that sums up what you did and what is left.';
const bytes = (s) => Buffer.byteLength(s);
// what xbind says of a brief that ends with the block (internal/server briefStandingOf)
const mark = (above) => ({ at: bytes(above), len: bytes(`\n\n${BLOCK}`) });

const harnesses = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }] }];
const start = (prompt, s = {}) => ({ id: 'rq_s', kind: 'session', state: 'pending', method: 'POST', target: '/api/xbin/term/sessions', tile: 'apps/eui', bodyShown: true,
  body: JSON.stringify({ cwd: 'apps/eui', kind: 'agent', prompt }), created: '2026-11-30T10:00:00Z', expires: '2026-12-01T10:00:00Z',
  preview: { class: 'session', tile: 'apps/eui', session: { tile: 'apps/eui', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: '', net: 'none', api: true,
    signIn: 'connector', prompt, choices: { harnesses }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } } });
const CONT = { session: 'ts-1', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: '' };

// the follow-up the approvalsUx pass files: nine lines of the agent's, thirteen with the block — the row's regression
const ABOVE = ["This is a piece of work in this tile, handed to you by ada's workspace agent on their behalf.", '', 'Goal: Add a computer player to the tic tac toe game.',
  'Done when: One can play against the computer.', 'Leave alone: Other tiles.', 'Check by: Play a game against it.', '',
  'Work inside this tile only. When you are done, answer with what you changed.'].join('\n');
const WITH = `${ABOVE}\n\n${BLOCK}`;

test('briefParts: the brief apart exactly where xbind marked it, in UTF-8 bytes; anything else is one text', () => {
  const above = 'Goal: square dots — ✓ 8 px ▪ 😀\nDone when: Zażółć gęślą jaźń.';
  const p = W.briefParts(`${above}\n\n${BLOCK}`, mark(above));
  assert.deepEqual(p, { text: above, standing: `\n\n${BLOCK}` });
  assert.equal(p.text + p.standing, `${above}\n\n${BLOCK}`, 'the two parts are the brief, nothing dropped or added');
  assert.equal(W.standingLines(p.standing), BLOCK, 'drawn: the lines, without the blank line before them');
  assert.deepEqual(W.briefParts(`\n\n${BLOCK}`, mark('')), { text: '', standing: `\n\n${BLOCK}` }, 'the block alone');
  const one = (prompt) => ({ text: prompt, standing: '' });
  for (const [why, prompt, m] of [
    ['no mark', WITH, undefined],
    ['a mark that is not the brief\'s end', WITH, { at: bytes(ABOVE), len: bytes(BLOCK) }],
    ['a mark past the end', WITH, { at: bytes(ABOVE), len: bytes(`\n\n${BLOCK}`) + 1 }],
    ['a mark through a character (inside the ń)', `${above}\n\n${BLOCK}`, { at: bytes(above) - 2, len: bytes(`\n\n${BLOCK}`) + 2 }],
    ['a mark of no length', WITH, { at: bytes(WITH), len: 0 }],
    ['a mark that is not numbers', WITH, { at: String(bytes(ABOVE)), len: bytes(`\n\n${BLOCK}`) }],
    ['a negative mark', WITH, { at: -1, len: bytes(WITH) + 1 }],
  ]) assert.deepEqual(W.briefParts(prompt, m), one(prompt), why);
});

test('a start\'s rows: the text above the lines and the lines, only where xbind marked them on a brief it labelled so', () => {
  const r = W.sessionRows(start(WITH, { briefBy: 'agent+xbin', briefStanding: mark(ABOVE) }));
  assert.deepEqual([r.brief, r.briefText, r.standing, r.briefBy], [WITH, ABOVE, `\n\n${BLOCK}`, W.BRIEF_BY_AGENT_XBIN]);
  // xbind's own update brief ends with them too
  assert.equal(W.sessionRows(start(WITH, { briefBy: 'xbin', briefStanding: mark(ABOVE) })).standing, `\n\n${BLOCK}`);
  // an older xbind (no mark), the agent's own brief (a mark xbind never writes for one), a page's own search: none — the
  // brief one text, the same rows as before
  const before = W.sessionRows(start(WITH, { briefBy: 'agent+xbin' }));
  assert.equal(before.brief, WITH);
  assert.ok(!('standing' in before) && !('briefText' in before), 'no new fields without a mark');
  assert.ok(!('standing' in W.sessionRows(start(WITH, { briefBy: 'agent', briefStanding: mark(ABOVE) }))), "an agent's brief is the agent's, whatever it carries");
  assert.ok(!('standing' in W.sessionRows(start(WITH))), 'an xbind before D270');
});

test('a row: only the text above the lines is measured; the lines are counted once it is whole', () => {
  const marked = start(WITH, { briefBy: 'agent+xbin', briefStanding: mark(ABOVE) });
  const a = R.rowAllow(marked);
  assert.equal(a.text, ABOVE);
  assert.equal(a.standing, `\n\n${BLOCK}`);
  assert.ok(WITH.split('\n').length > S.ROW_FIT_LINES && ABOVE.split('\n').length <= S.ROW_FIT_LINES, 'the case: whole with the block it needs Show all');
  assert.equal(S.rowText(a.text).whole, true, 'the text above the lines fits the row');
  assert.equal(S.rowSeen(a), WITH, 'on screen: all of the brief');
  assert.deepEqual(S.withSeenText(a.body, S.rowSeen(a)).seen.textLen, bytes(WITH), 'the approval says the whole length, as xbind requires');
  // the same brief from an older xbind: one text, too long for the row — Show all first, its first lines counted
  const b = R.rowAllow(start(WITH, { briefBy: 'agent+xbin' }));
  assert.equal(b.text, WITH);
  assert.ok(!('standing' in b));
  assert.equal(S.rowText(b.text).whole, false);
  assert.equal(S.rowSeen(b), S.rowText(b.text).shown);
  assert.ok(bytes(S.rowSeen(b)) < bytes(WITH));
  assert.equal(S.rowSeen(b, true), WITH, 'after Show all, all of it');
});

test('a long text above the lines still needs Show all, and until then only its first lines count', () => {
  const long = Array.from({ length: 14 }, (_, k) => `Step ${k + 1}: walk through the board.`).join('\n');
  const a = R.rowAllow(start(`${long}\n\n${BLOCK}`, { briefBy: 'agent+xbin', briefStanding: mark(long) }));
  assert.equal(a.text, long);
  const t = S.rowText(a.text);
  assert.equal(t.whole, false, 'Show all: the text above the lines is longer than a row');
  assert.match(t.note, /^14 lines, [\d,]+ characters$/, 'its length is the text\'s, not the block\'s');
  assert.equal(S.rowSeen(a), t.shown, 'the first lines, without the lines under them');
  assert.equal(S.rowSeen(a, true), `${long}\n\n${BLOCK}`, 'shown whole: all of the brief');
  // 1,200 characters is the text's: a text of 1,150 with the block under it fits
  const wide = 'x'.repeat(1150), w = R.rowAllow(start(`${wide}\n\n${BLOCK}`, { briefBy: 'agent+xbin', briefStanding: mark(wide) }));
  assert.ok([...`${wide}\n\n${BLOCK}`].length > S.ROW_FIT_CHARS && S.rowText(w.text).whole);
});

test('text that looks like the lines stays the agent\'s text without xbind\'s mark', () => {
  // (xbind refuses a brief with the lines' first line anywhere but at its end; a page can still forge a preview)
  const a = R.rowAllow(start(WITH, { briefBy: 'agent' }));
  assert.equal(a.text, WITH, 'in the box, measured, as written');
  assert.ok(!a.standing);
});

test('a continue\'s row: the same split, the same count', () => {
  const marked = start(WITH, { briefBy: 'agent+xbin', briefStanding: mark(ABOVE), continue: CONT });
  const c = S.inPlace(marked);
  assert.deepEqual([c.kind, c.text, c.standing], ['continue', ABOVE, `\n\n${BLOCK}`]);
  assert.equal(S.rowSeen(c), WITH);
  assert.deepEqual(S.withSeenText(c.body, S.rowSeen(c)).seen.textLen, bytes(WITH));
  const old = S.inPlace(start(WITH, { briefBy: 'agent+xbin', continue: CONT }));
  assert.deepEqual([old.text, 'standing' in old], [WITH, false], 'an older xbind\'s: one text');
  // xbin's update brief: the opening line still moves after the goal, within the text above the lines
  const x = S.inPlace(start(WITH, { briefBy: 'xbin', briefStanding: mark(ABOVE), continue: CONT }));
  const t = S.rowText(x.text, false, x.byXbin);
  assert.ok(t.whole && /^This is a piece of work/.test(t.opening) && !t.lead.includes("xbin's standing lines"));
});

test('a message carries no standing lines: its text is drawn whole, whatever it says', () => {
  const msg = { id: 'rq_m', kind: 'message', state: 'pending', tile: 'apps/eui', preview: { message: { session: 'ts-1', provider: 'claude', providerName: 'Claude Code', mode: 'auto', text: WITH, briefStanding: mark(ABOVE) } } };
  const m = S.inPlace(msg);
  assert.equal(m.text, WITH);
  assert.ok(!('standing' in m));
});

test('the sheet: the box shows the text above the lines, the approval counts all of the brief once it is whole', () => {
  const r = W.sessionRows(start(WITH, { briefBy: 'agent+xbin', briefStanding: mark(ABOVE) }));
  const b = W.briefShown(r, false);
  assert.deepEqual([b.box, b.clipped, b.text, b.standing], [ABOVE, false, WITH, `\n\n${BLOCK}`]);
  assert.equal(W.lengthNote(b), '', 'a short one says nothing of its length');
  // the brief of a start on six tiles is 6,000 to 9,000 characters: whole at once, so that its start is one press
  const long = (n) => { const t = 'y'.repeat(n); return [t, W.sessionRows(start(`${t}\n\n${BLOCK}`, { briefBy: 'agent+xbin', briefStanding: mark(t) }))]; };
  for (const n of [W.CLIP + 1, W.BRIEF_ROOM]) {
    const [t, r1] = long(n), w = W.briefShown(r1, false);
    assert.deepEqual([w.clipped, w.box, w.text], [false, t, `${t}\n\n${BLOCK}`], `${n} characters: whole`);
    assert.equal(W.lengthNote(w), `${n} characters`, 'and its length stands under its box');
  }
  const [big, rb] = long(W.BRIEF_ROOM + 10), c = W.briefShown(rb, false);
  assert.deepEqual([c.clipped, c.box.length, c.text.length, c.total], [true, W.CLIP, W.CLIP, W.BRIEF_ROOM + 10], 'a longer one is clipped: its first characters, the lines not counted');
  assert.equal(W.briefShown(rb, true).text, `${big}\n\n${BLOCK}`, 'Show all: all of the brief');
  assert.equal(W.lengthNote(c), `first ${W.CLIP} of ${W.BRIEF_ROOM + 10} characters`, 'the note counts the text\'s characters');
  // no mark: the brief is one text
  const o = W.briefShown(W.sessionRows(start(WITH)), false);
  assert.deepEqual([o.box, o.text, o.standing], [WITH, WITH, '']);
});

test('a plan\'s start line: the same split from xbind\'s start', () => {
  const r = startRows({ kind: 'agent.start', start: { tile: 'apps/eui', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, prompt: WITH, briefBy: 'agent+xbin', briefStanding: mark(ABOVE) } });
  assert.deepEqual([r.briefText, r.standing], [ABOVE, `\n\n${BLOCK}`]);
  assert.ok(!W.STANDING.label.includes('·') && !W.STANDING.tip.includes('·'));
});
