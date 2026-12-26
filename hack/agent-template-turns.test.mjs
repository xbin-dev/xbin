// hack/agent-template-turns.test.mjs — what a conversation folds to on a
// phone (builtin-templates/agent/model/turns.js, D425), held to turns as a
// running agent streamed them (hack/testdata/agent-turns, recorded by the
// template's test/record-turn.mjs) and to turns written here for what the
// scripted model can't play. Every prefix of a stream is drawn as the app
// would, and nothing a reader saw may move into or out of the fold but the
// text still being written; a group's key never changes. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
globalThis.xbin = { self: 'apps/agent', fetch: () => Promise.reject(new Error('no backend here')) };
const { Session } = await import('../builtin-templates/agent/model/session.js');
const { busy } = await import('../builtin-templates/agent/model/fold.js');
const { turnsOf, holds, withDays, firstNew, TurnCache, linesOf, isAnswer, wordsOf } = await import('../builtin-templates/agent/model/turns.js');

const DIR = new URL('./testdata/agent-turns/', import.meta.url);
const RECORDED = Object.fromEntries(readdirSync(DIR).filter((f) => f.endsWith('.json')).map((f) => [f.slice(0, -5), JSON.parse(readFileSync(new URL(f, DIR), 'utf8'))]));

// --- playing a stream -------------------------------------------------------------------

// play(rec, see): the events of a recording put into a Session one by one, as the page takes them; see(rows, i, s) after each
function play(rec, see = () => {}, o = {}) {
  const s = new Session('/api/apps/agent', { change() {}, frame() {} }, { deltas: true, page: 60 });
  const id = rec.before.run.id;
  s.views.set(id, { ...structuredClone(rec.before), paged: true, messageFiles: {}, below: [], fresh: 0 });
  s.runs.set(id, { ...rec.before.run });
  s.sel = id;
  const cache = new TurnCache();
  let rows = [], clock = 1e12;
  const draw = () => {
    const v = s.current();
    rows = turnsOf(s.blocks(id), { busy: busy(v.run.status), status: v.run.status, harness: v.run.engine === 'harness', cut: !!v.hasOlder, now: (clock += 250), ...o }, cache);
    return rows;
  };
  see(draw(), -1, s);
  rec.events.forEach((ev, i) => { s.apply(structuredClone(ev)); see(draw(), i, s); });
  return { rows, s, id, draw };
}

const inner = (x) => (x.k === 'crowd' ? x.items : [x]);
const real = (x) => !String(x).startsWith('draft-');
// where every block stands: its group's key, or 'out'
function places(rows) {
  const at = new Map();
  for (const r of rows) {
    if (r.k === 'steps') for (const x of r.items.flatMap(inner)) at.set(x.id, r.id);
    else if (r.k === 'made') for (const x of r.items) at.set(x.b.id, 'made');
    else at.set(r.id, 'out');
  }
  return at;
}

// held(rec): the invariants, at every event
function held(name, rec, o = {}) {
  const was = new Map();  // block → where it was seen
  let newest = '';        // the newest text at the event before: the one that may still have been being written (a coding agent's)
  let keys = [], list = [];
  const moved = [], text = { where: '', out: 0, in: 0 }; // the text being written: how often it left the group, and went back
  const r = play(rec, (rows, i, s) => {
    const at = places(rows), ids = rows.map((x) => x.id);
    assert.equal(new Set(ids).size, ids.length, `${name} @${i}: every row its own key: ${ids}`);
    for (const [id, p] of at) {
      if (!real(id)) continue;
      const before = was.get(id);
      if (before !== undefined && before !== p) { moved.push(id); assert.equal(id, newest, `${name} @${i}: ${id} moved from ${before} to ${p}`); }
      was.set(id, p);
    }
    // the text being written: the last row while it stands by itself, out once at most and back once at most (rule 5)
    const writes = s.blocks(s.sel).some((b) => b.k === 'draft'), p = at.get('draft-text');
    if (!writes) Object.assign(text, { where: '', out: 0, in: 0 });
    else if (p) {
      const where = p === 'out' ? 'out' : 'in', all = s.blocks(s.sel);
      if (text.where && where !== text.where) text[where]++;
      assert.ok(text.out <= 1 && text.in <= 1, `${name} @${i}: the text being written went back and forth`);
      if (where === 'out' && all[all.length - 1].k === 'draft') assert.equal(ids[ids.length - 1], 'draft-text', `${name} @${i}: nothing stands below it`);
      text.where = where;
    }
    // a group seen is there still, under its key, unless it never held anything
    const now = rows.filter((x) => x.k === 'steps').map((x) => x.id);
    for (const k of keys) assert.ok(now.includes(k), `${name} @${i}: the group ${k} is there still (${now})`);
    keys = rows.filter((x) => x.k === 'steps' && x.items.some((y) => real(y.id))).map((x) => x.id);
    const blocks = s.blocks(s.sel).filter((b) => b.k === 'assistant');
    newest = r0(s) ? (blocks[blocks.length - 1] || {}).id || '' : '';
    // (rows that say the same are the same objects)
    list = rows;
  }, o);
  // what the page builds of the whole view at once is what it had grown to
  const whole = { before: { ...structuredClone(rec.after), hasOlder: false }, events: [] };
  const shape = (rows) => rows.map((x) => (x.k === 'steps' ? ['steps', ...x.items.map((y) => (y.k === 'crowd' ? y.items.map((z) => z.id) : y.id))] : x.k === 'made' ? ['made', ...x.items.map((y) => y.id)] : [x.k, x.id, !!x.foot]));
  if (rec.after) assert.deepEqual(shape(list), shape(play(whole, undefined, o).rows), `${name}: the same as from the view`);
  return { ...r, moved };
}
const r0 = (s) => s.current().run.engine === 'harness';

test('recorded turns: at every event nothing seen moves into or out of the fold, and no key changes', () => {
  assert.ok(Object.keys(RECORDED).length >= 12);
  for (const [name, rec] of Object.entries(RECORDED)) { const r = held(name, rec); assert.deepEqual(r.moved, [], name); }
});

const kinds = (rows) => rows.map((r) => (r.k === 'steps' ? `steps:${r.state}:${r.items.map((x) => (x.k === 'crowd' ? `crowd${x.items.length}` : x.k)).join('+')}` : r.k + (r.foot ? '*' : '')));

test('recorded turns: what each folds to', () => {
  const at = (n) => kinds(play(RECORDED[n]).rows);
  assert.deepEqual(at('hello'), ['user', 'steps:done:think', 'say*']);
  assert.deepEqual(at('tool'), ['user', 'steps:done:tool', 'say*']);
  assert.deepEqual(at('delegate'), ['user', 'steps:done:agent', 'say*']);
  // three started at once are one item; their results, while it rests, begin a turn of their own (rules 10, 11)
  assert.deepEqual(at('fan-out'), ['user', 'steps:done:crowd3', 'say*', 'steps:done:notice', 'say*']);
  // five short texts, each with a call after it: remarks, one group (rule 3)
  assert.deepEqual(at('long'), ['user', `steps:done:${Array(5).fill('say+tool').join('+')}`, 'say*']);
  // a message sent mid-turn stands where it was delivered (rule 2)
  assert.deepEqual(at('steer'), ['user', 'steps:done:tool', 'user', 'say*']);
  assert.deepEqual(at('stop'), ['user', 'steps:stopped:tool+step']);
  // what it made stands under the group that made it, before the answer (rule 6)
  assert.deepEqual(at('render'), ['user', 'steps:done:tool+tool+tool', 'made', 'say*']);
  assert.deepEqual(at('approve'), ['user', 'steps:done:tool+say+tool+step', 'say*']);
  assert.deepEqual(at('ask'), ['user', 'steps:done:tool', 'say*'].map((x) => x), 'the question is the agent\'s words (rule 9)');
  assert.deepEqual(at('finish'), ['user', 'steps:done:tool', 'say*'], '`finish` is no step, its result the answer');
  // a text of three lines and more stands outside wherever it is: the work goes on in a second group (rule 3)
  assert.deepEqual(at('work'), ['user', 'steps:done:think+say+tool+tool+tool', 'say', 'steps:done:tool+tool+tool+say+crowd2+tool+think', 'made', 'say*']);
  const work = play(RECORDED.work).rows;
  assert.deepEqual(work.filter((r) => r.k === 'steps').map((r) => [r.calls, r.failed]), [[3, 0], [6, 0]]);
});

test('where a message stands: a row, or a step of one', () => {
  const { rows } = play(RECORDED.work), id = (x) => +x.id.slice(1);
  const say = rows.findLast((r) => r.k === 'say'), g = rows.find((r) => r.k === 'steps'), i = g.items.findIndex((x) => x.k === 'say');
  assert.deepEqual([holds(rows, id(say)).row, holds(rows, id(say)).step], [say, -1]);
  assert.deepEqual([holds(rows, id(g.items[i])).row, holds(rows, id(g.items[i])).step], [g, i]);
  assert.equal(holds(rows, 1), null);
});

test('an approval: the group waits, under the same key, and goes on once it is answered', () => {
  const seen = [];
  play(RECORDED.approve, (rows) => { const g = rows.find((r) => r.k === 'steps'); if (g && g.state !== (seen[seen.length - 1] || [])[1]) seen.push([g.id, g.state]); });
  const key = seen[0][0];
  assert.deepEqual(seen, [[key, 'live'], [key, 'waiting'], [key, 'live'], [key, 'done']]);
});

// --- turns written here -------------------------------------------------------------------

const T0 = 1_000_000;
/** script(...steps) → a recording: each step one thing the engine writes, with its events in the order it sends them. */
function script(steps, { engine, status = 'idle', messages = [] } = {}) {
  let seq = 100, t = T0, ev = [];
  const run = { id: 9, title: 't', status, engine, parentId: 0, rootId: 9 };
  const push = (type, data, r = 9) => ev.push({ type, run: r, root: 9, ts: (t += 1) * 1000, data });
  const message = (role, content, x = {}) => { const id = x.id || ++seq; push('message', { id, seq: id, runId: 9, role, content, created: t, ...x }); return id; };
  const state = (s, x = {}) => push('run', { ...run, status: s, ...x });
  const draft = (text, think) => {
    if (think) { push('thinking', { text: '', started: t * 1000 }); for (let i = 0; i < think.length; i += 9) push('thinking.delta', { at: i, delta: think.slice(i, i + 9) }); }
    push('text', { text: '' });
    for (let i = 0; i < text.length; i += 9) push('text.delta', { at: i, delta: text.slice(i, i + 9) });
  };
  let calls = 0;
  const api = {
    user: (text, x) => { message('user', text, { sender: 'ada', ...x }); state('running'); },
    // a message of the engine's: reasoning, text, calls [[name, args, result]]
    turn: (text, list = [], { think = '', results = true } = {}) => {
      draft(text, think);
      const tc = list.map(([name, args]) => ({ id: 'k' + ++calls, type: 'function', function: { name, arguments: JSON.stringify(args || {}) } }));
      tc.forEach((c, i) => { push('tool', { index: i, id: c.id, name: c.function.name, args: '' }); push('tool.delta', { index: i, at: 0, delta: c.function.arguments }); });
      push('draft.end', null);
      message('assistant', text, { ...(tc.length ? { toolCalls: tc } : {}), ...(think ? { reasoning: think, reasoningMs: 2000 } : {}) });
      const rows = tc.map((c) => message('tool', '(running…)', { toolCallId: c.id, name: c.function.name }));
      if (results) tc.forEach((c, i) => message('tool', list[i][2] ?? 'ok', { id: rows[i], toolCallId: c.id, name: c.function.name }));
      return tc.map((c, i) => ({ id: rows[i], call: c.id }));
    },
    // a coding agent's (ACP): text flushed as a message of its own, each call another
    says: (text) => { draft(text); push('draft.end', null); message('assistant', text); },
    acts: (kind, title) => { const id = 'a' + ++calls; message('assistant', '', { toolCalls: [{ id, type: 'function', function: { name: `acp:${kind}`, arguments: '{}' } }] });
      const r = message('tool', '(running…)', { toolCallId: id, name: `acp:${kind}`, acp: { kind, title, status: 'in_progress' } });
      message('tool', 'ok', { id: r, toolCallId: id, name: `acp:${kind}`, acp: { kind, title, status: 'completed' } }); },
    step: (kind, detail, x = {}) => push('step', { id: ++seq, runId: 9, kind, detail: JSON.stringify(detail || {}), created: t, ...x }),
    message, state,
    end: (s = 'idle') => state(s),
  };
  steps(api);
  return { before: { run: { ...run, status: 'idle' }, messages, steps: [], links: [], queued: [] }, events: ev };
}
const REMARK = 'Let me look at the tests.';
const LONG = 'The comparison is done on strings, so a token that expires in September sorts before one from August, and every session older than a month is refused although it is still good.';

test('the text being written: under the line, in the answer\'s place, after a moment; from its third line on the work is over; a call after it takes it in', () => {
  assert.equal(isAnswer(REMARK), false);
  assert.equal(isAnswer(LONG), true);
  assert.equal(isAnswer('- a\n- b\n- c'), true, 'three lines are three lines');
  // the number of lines never falls as a text grows (a link's address is no line of its own)
  const md = 'See [the report](https://example.com/a/very/long/address/that/goes/on/and/on/for/more/than/a/line/or/two) now.';
  for (let i = 1, n = 0; i <= md.length; i++) { const k = linesOf(md.slice(0, i)); assert.ok(k >= n, `${i}: ${k} < ${n}`); n = k; }
  const rec = script((e) => { e.user('why?'); e.turn(REMARK, [['bash', { command: 'go test' }]]); e.turn(LONG); e.end(); });
  const trail = [];
  held('a remark, then an answer', rec);
  play(rec, (rows) => { const k = kinds(rows).join(' '); if (k !== trail[trail.length - 1]) trail.push(k); });
  assert.deepEqual(trail, [
    '', 'user', 'user steps:live:',
    'user say',                       // the first words, nothing done yet: an answer as far as anyone knows
    'user steps:live:say+tool',       // a call follows them: a remark
    'user steps:live:say+tool+say',   // the next words, just begun: the newest step
    'user steps:live:say+tool say',   // written for a moment: where the answer will be, the work's line live over it
    'user steps:done:say+tool say',   // three lines: an answer
    'user steps:done:say+tool say*',  // the turn is over
  ]);
});

test('a coding agent\'s texts: the newest is a remark once work follows it, the answer once the turn ends', () => {
  const rec = script((e) => {
    e.user('fix it');
    e.says('I will read the router first.'); e.acts('read', 'router.go');
    e.says('Found it.'); e.acts('edit', 'router.go'); e.acts('execute', 'go test');
    e.says('Fixed, the tests pass.'); e.end();
  }, { engine: 'harness' });
  const r = held('coding agent', rec);
  assert.deepEqual(kinds(r.rows), ['user', 'steps:done:say+tool+say+tool+tool', 'say*']);
  assert.ok(r.moved.length <= 2, `the newest text alone moved, once each: ${r.moved}`);
});

test('a failed turn, a stopped one, one without an answer, the step cap', () => {
  const work = (e) => { e.user('go'); e.turn('', [['bash', { command: 'make' }, 'error: exit 2'], ['read', { path: 'a' }]]); };
  let r = held('failed', script((e) => { work(e); e.step('error', { error: 'llm-gw: 502' }); e.end('error'); }));
  assert.deepEqual(kinds(r.rows), ['user', 'steps:error:tool+tool', 'step']);
  assert.equal(r.rows[1].failed, 1);
  r = held('stopped', script((e) => { work(e); e.step('note', { text: 'interrupted by the owner' }); e.end(); }));
  assert.deepEqual(kinds(r.rows), ['user', 'steps:stopped:tool+tool+step']);
  r = held('canceled', script((e) => { work(e); e.end('canceled'); }));
  assert.deepEqual(kinds(r.rows), ['user', 'steps:stopped:tool+tool']);
  r = held('no answer', script((e) => { work(e); e.end(); e.user('and?'); e.turn('Nothing to say.'); e.end(); }));
  assert.deepEqual(kinds(r.rows), ['user', 'steps:done:tool+tool', 'user', 'say*']);
  r = held('the cap', script((e) => { work(e); e.step('note', { text: 'stopped after 40 steps in one turn (maxTurnSteps) — send a message to continue' }); e.end(); }));
  assert.deepEqual(kinds(r.rows), ['user', 'steps:done:tool+tool', 'step']);
});

test('a compaction in the work is a step, between turns a line; an automation\'s prompt is what was asked', () => {
  const r = held('compactions', script((e) => {
    e.message('user', 'check the prices', { origin: 'schedule', label: 'morning' }); e.state('running');
    e.turn('', [['bash', { command: 'a' }]]); e.step('compaction', { messages: 12, reason: 'budget' }); e.turn('', [['bash', { command: 'b' }]]);
    e.turn('Nothing changed.'); e.end(); e.step('compaction', { messages: 4, reason: 'asked' });
  }));
  assert.deepEqual(kinds(r.rows), ['ask', 'steps:done:tool+step+tool', 'say*', 'step']);
  // asked for in the second the answer was stored in (moments are whole seconds): after it all the same
  const at = { created: T0 + 900 }, same = script((e) => { e.user('look'); e.turn('', [['bash', { command: 'a' }]]); e.message('assistant', 'Seen.', at); e.end(); e.step('compaction', { messages: 4, reason: 'asked' }, at); });
  assert.deepEqual(kinds(held('in the same second', same).rows), ['user', 'steps:done:tool', 'say*', 'step']);
  // …while a note of that second is about the work
  const note = script((e) => { e.user('look'); e.turn('', [['bash', { command: 'a' }]]); e.message('assistant', 'Seen.', at); e.end(); e.step('note', { text: 'approved by the owner' }, at); });
  assert.deepEqual(kinds(held('a note in the same second', note).rows), ['user', 'steps:done:tool+step', 'say*']);
});

test('a host that draws what was summarised quieter has the compaction\'s line outside wherever it came; the work goes on under it', () => {
  const r = held('apart', script((e) => {
    e.user('go'); e.turn('', [['bash', { command: 'a' }]]); e.step('compaction', { messages: 12, reason: 'budget' }); e.turn('', [['bash', { command: 'b' }]]); e.turn('Done.'); e.end();
  }), { apart: true });
  assert.deepEqual(kinds(r.rows), ['user', 'steps:done:tool', 'step', 'steps:done:tool', 'say*']);
});

test('a workflow stands outside; a page rendered three times is one, the newest, where it was', () => {
  const r = held('flow', script((e) => {
    e.user('report'); e.turn('I will start it.', [['workflow', { script: '' }]]); e.turn('It runs.'); e.end();
    e.user('and a page');
    for (const v of [1, 2, 3]) { e.turn('', [['render_html', { path: 'a.html' }]]); e.step('render', { path: 'a.html', version: v }); }
    e.step('render', { path: 'b.html', version: 1 });
    e.turn('There.'); e.end();
  }));
  assert.deepEqual(kinds(r.rows), ['user', 'say', 'flow', 'say*', 'user', 'steps:done:tool+tool+tool', 'made', 'say*']);
  assert.deepEqual(r.rows.find((x) => x.k === 'made').items.map((x) => [x.b.detail.path, x.b.detail.version]), [['a.html', 3], ['b.html', 1]]);
});

test('older pages: a turn cut by the page keeps its group\'s key when the rest of it arrives', () => {
  const msgs = [];
  let n = 0;
  const m = (role, content, x = {}) => { n++; msgs.push({ id: n, seq: n, runId: 9, role, content, created: T0 + n, ...x }); };
  m('user', 'go', { sender: 'ada' });
  for (let i = 0; i < 40; i++) { m('assistant', i % 5 ? '' : REMARK, { toolCalls: [{ id: 'c' + i, type: 'function', function: { name: 'bash', arguments: '{}' } }] }); m('tool', 'ok', { toolCallId: 'c' + i, name: 'bash' }); }
  m('assistant', 'Done.');
  const view = (from) => ({ before: { run: { id: 9, status: 'idle', rootId: 9 }, messages: msgs.slice(from), steps: [], links: [], queued: [], hasOlder: from > 0 }, events: [] });
  const cut = play(view(41));
  assert.deepEqual(cut.rows.map((r) => [r.k, !!r.cut]), [['steps', true], ['say', false]]);
  const key = cut.rows[0].id, had = cut.rows[0].items.length;
  const v = cut.s.views.get(9);
  v.messages = structuredClone(msgs); v.hasOlder = false;
  const rows = cut.draw();
  assert.deepEqual(rows.map((r) => r.k), ['user', 'steps', 'say']);
  assert.equal(rows[1].id, key, 'the same group');
  assert.ok(rows[1].items.length > had && !rows[1].cut);
  // …and dropped again, and back
  v.messages = structuredClone(msgs.slice(61)); v.hasOlder = true;
  assert.equal(cut.draw()[0].id, key);
});

test('rows that say the same are the same objects, and the same list', () => {
  const rec = RECORDED.work;
  let last = null, same = 0, all = 0;
  play(rec, (rows, i, s) => {
    if (last) { all += last.length; same += last.filter((r) => rows.includes(r)).length; }
    last = rows;
  });
  assert.ok(same / all > 0.6, `${same} of ${all}`);
  const p = play(rec);
  assert.equal(p.draw(), p.draw());
});

test('the foot: when the turn began, and whether its line says how long it took', () => {
  const { rows } = play(RECORDED.tool);
  const say = rows.find((r) => r.k === 'say');
  assert.equal(say.foot, true);
  assert.equal(say.work, true);
  assert.equal(say.from, rows[0].t);
  assert.equal(wordsOf(say.b), 'Noted it.');
  const g = rows[1];
  assert.ok(g.from <= g.to && g.to >= g.items.at(-1).b.created, 'from when it was asked to when it was over');
});

test('days and what is new: a day between turns, New once, before the work behind the first unread answer', () => {
  const D = 86400, noon = Math.floor(new Date(2026, 11, 26, 12).getTime() / 1000);
  const rows = [
    { id: 'm1', k: 'user', at: 0, t: noon - 2 * D, b: { sender: 'ada' } }, { id: 'm2', k: 'say', at: 1, t: noon - 2 * D + 60, b: {} },
    { id: 'm3', k: 'user', at: 2, t: noon - 100, b: { sender: 'ada' } }, { id: 'g', k: 'steps', at: 3, t: noon - 50, state: 'done', items: [] }, { id: 'm4', k: 'say', at: 5, t: noon - 40, b: {} },
    { id: 'm5', k: 'user', at: 6, t: noon - 30, b: { sender: 'ada' } }, { id: 'm6', k: 'say', at: 7, t: noon - 20, b: {} }];
  const ids = (o) => withDays(rows, { now: noon * 1000, ...o }).map((r) => r.id);
  const news = (at, o) => firstNew(rows, { seen: at * 1000, me: 'ada', ...o });
  assert.deepEqual(ids({}), ['day:m1', 'm1', 'm2', 'day:m3', 'm3', 'g', 'm4', 'm5', 'm6']);
  assert.equal(news(noon - 90), 'g', 'the work behind the answer comes with it');
  assert.deepEqual(ids({ news: 'g' }), ['day:m1', 'm1', 'm2', 'day:m3', 'm3', 'new', 'g', 'm4', 'm5', 'm6']);
  assert.equal(news(noon - 35), 'm6', 'one\'s own words are no news');
  assert.equal(news(noon - 10), '', 'nothing since');
  assert.equal(news(0), '', 'never read: nothing is new, all of it is');
  assert.equal(firstNew(rows.slice(3), { seen: (noon - 90) * 1000, me: 'ada', cut: true }), 'g');
  assert.deepEqual(ids({ cut: true })[0], 'm1', 'the first row held of a longer conversation: no day of its own');
  assert.deepEqual(withDays(rows.slice(2, 4), { now: noon * 1000 }).map((r) => r.id), ['m3', 'g'], 'today says nothing at the top');
});
