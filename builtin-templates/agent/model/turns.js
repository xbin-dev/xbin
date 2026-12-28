// model/turns.js — a conversation as a person reads it on a phone (D425):
// from the fold's blocks (model/fold.js) to rows, a turn being what was
// asked, one line for the work, the answer.
//
//   turnsOf(blocks, o, cache) → rows
//
// A row is {id, k, at, …}: `at` the index of its first block (the window of
// rows lets blocks go by it), `t` its moment (seconds, 0 unknown).
//
//   user     what a person said {b}
//   ask      what an automation, a parent or a project's starter asked {b}
//   say      the agent's words to the person {b, text}; `foot` on the last of
//            a turn that is over, with the turn's span {from, to, first}
//   steps    the work: {items, state, calls, failed, kids, from, to, ms, cut,
//            writing: the text being written stands under it}
//   made     what the work before it made for the person: a rendered page, a
//            document, a live page, what it told them and isn't quiet (k told)
//            {items: [{id, b}]}, the newest of each
//   flow     a workflow's card {b}
//   card     a host's own card in place of a call {b}
//   step     a journal line that stands alone {b}: an error, a note, a
//            compaction between turns, the agent's switch
//   day      a new day {ms}; new: where the reader left off
//
// THE RULES, held to recorded turns and to every prefix of them
// (hack/agent-template-turns.test.mjs):
//
//  1. A tool call and its result, a subagent, thinking, a journal line of the
//     engine's and the engine's own notices ("results of the subagents") are
//     work: they join the open group, or open one.
//  2. What a person wrote, and what an automation or a parent asked, stands
//     outside, closes the group and begins a turn. A message sent mid-turn is
//     one, where it was delivered; until then it is the composer's.
//  3. The agent's text is outside when it is an answer: the last thing the
//     engine's turn says (a message with no calls), or three lines and more
//     wherever it stands. A short text with work after it is a remark: inside.
//  4. The text being written stands under the line, in the answer's place, once
//     it has been written for a moment (SETTLE) or only thinking came before
//     it, and the work's line stays live over it; from its third line on it is
//     the answer and the work is over. If a call follows it was a remark: it
//     moves into the group, as its last step, and nothing stands below it to
//     move. In that first moment it is the newest step under the line: a quick
//     model's remarks are done by then, and a row that came and went at the
//     end with each of sixty steps would shake all that is over it. A coding
//     agent's newest text counts as being written until work follows it or
//     its turn ends: nothing else says which it is.
//  5. So only the text being written moves, twice at most: out once, and back
//     when a call follows. Every other block is placed by what was before it
//     and by itself.
//  6. A page, a document, a live page the agent made stand under the group
//     that made them, one each, the newest version: the group is not split.
//     So does what notify_user told and stays until it is done (b.notice):
//     they come here from it. Its call is a step all the same.
//  7. A workflow stands outside: it goes on after the turn that began it.
//  8. A failed or stopped turn's group says so; the error stands outside.
//     A compaction in the middle of the work is a step, between turns a line;
//     always a line for a host that draws what was summarised quieter
//     (o.apart): it says where that ends, and why.
//  9. A question to the person is the agent's words, outside; `finish` and
//     `ask_user` are not steps: their words stand there already.
// 10. Results that come while the agent rests begin a turn of their own: the
//     answer before them keeps its foot.
// 11. Subagents started by one message are one item with a count.
// 12. A group's key is made of the turn's opening row and the group's place in
//     the turn; a block remembers the group it was seen in, so the key stays
//     when older pages arrive before it.
//
// Pure (no DOM, no imports).

/** A text of this many lines is an answer wherever it stands. */
export const ANSWER_LINES = 3;
/** How long a text is written under the line before it stands by itself, ms (rule 4). */
export const SETTLE = 700;
const WIDE = 60; // characters of a line: between a phone's and a tablet's

/** linesOf(text): about how many lines a text takes, never fewer as it grows. */
export function linesOf(text) {
  let n = 0;
  for (const l of String(text ?? '').replace(/\]\([^)\n]*\)?/g, ']').split('\n')) { const t = l.trim(); if (t) n += Math.ceil(t.length / WIDE); }
  return n;
}
/** isAnswer(text): long enough to be read for itself. */
export const isAnswer = (text) => linesOf(text) >= ANSWER_LINES;

// the engine's own notices: results it hands the agent, told by the first line it writes (model/fold.js NOTICE)
const ENGINE = /^\[(subagent results|results of the runs|direct message to #|workspace updates)/;
/** engineNotice(b): a notice the engine wrote for the agent, not something asked. */
export const engineNotice = (b) => b.k === 'notice' && ENGINE.test(b.text || '');
const STOPPED = /^(interrupted by the owner|stopped by |the run was stopped)/;
const CAPPED = /^stopped after \d+ steps/;
const WORDLESS = new Set(['finish', 'ask_user']); // their words are the journal line's, which stands outside
const isCall = (x) => x.k === 'tool' || x.k === 'agent' || x.k === 'crowd';
const sec = (ms) => (ms ? ms / 1000 : 0);

// what a block is on its own: 'work' | 'open' | 'text' | 'made' | 'flow' | 'line' | 'say' | 'none'
function kindOf(b) {
  switch (b.k) {
    case 'user': return 'open';
    case 'notice': return engineNotice(b) ? 'work' : 'open';
    case 'think': case 'agent': return 'work';
    case 'assistant': case 'draft': return 'text';
    case 'card': return 'card'; // (a host's own, in place of the call it says: native/ws-rows.js)
    case 'tool': return b.flow || b.workflow ? 'flow' : WORDLESS.has(b.name) ? 'none' : 'work';
    case 'step': switch (b.kind) {
      case 'render': case 'live': return 'made';
      case 'ask': return 'say';
      case 'finish': return (b.detail || {}).result ? 'say' : 'none';
      case 'error': case 'off': case 'older': return 'line';
      case 'note': return CAPPED.test((b.detail || {}).text || '') ? 'line' : 'mid';
      default: return 'mid'; // (compaction, yield, state_changed, cancel: a step inside the work, a line between turns)
    }
  }
  return 'line';
}
// what a page, a document or a live page is, whatever its version
const madeOf = (b) => { const d = b.detail || {}; return b.kind === 'live' ? `live:${d.sandbox}:${d.port}` : d.path || b.id; };
/** wordsOf(b): what a `say` row says. */
export const wordsOf = (b) => (b.k === 'step' ? (b.kind === 'ask' ? (b.detail || {}).question : (b.detail || {}).result) || '' : b.text || '');

/** holds(rows, msgId): the row a message's words stand in, and which of its steps they are (-1: the row itself); null: none of these. */
export function holds(rows, msgId) {
  const id = 'm' + msgId, is = (x) => x.id === id || (x.b || {}).id === id || !!(x.items && x.items.some(is));
  for (const row of rows) {
    if (row.id === id) return { row, step: -1 };
    const step = row.items ? row.items.findIndex(is) : -1;
    if (step >= 0) return { row, step };
  }
  return null;
}

/** What turnsOf remembers of a conversation between calls: a block's group, the rows it last made, when an answer began, since when the newest text is written and whether it stands by itself. */
export class TurnCache {
  constructor() { this.groups = new Map(); this.rows = new Map(); this.ends = new Map(); this.out = null; this.text = null; }
}

const sameList = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);
const sameRow = (a, b) => { const ks = Object.keys(b); return Object.keys(a).length === ks.length && ks.every((k) => k === 'at' || (k === 'items' ? sameList(a.items, b.items) : Object.is(a[k], b[k]))); };

// a block as an item of a group: the same object while the block is
const itemMemo = new WeakMap();
function itemOf(b, k = b.k, id = b.id) {
  let x = itemMemo.get(b);
  if (!x || x.k !== k) itemMemo.set(b, (x = { id, k, b }));
  return x;
}

// what a call told, as an item of `made`: the same object while the block is
const toldMemo = new WeakMap();
const toldOf = (b) => toldMemo.get(b) || (toldMemo.set(b, { id: 'told:' + b.id, k: 'told', b }), toldMemo.get(b));

/**
 * turnsOf(blocks, o, cache) → the rows.
 *   o.busy     the run works (model/fold.js busy)
 *   o.status   its status
 *   o.harness  a coding agent's run (rule 4)
 *   o.cut      an older page isn't held: the first group may have more
 *   o.apart    a compaction stands outside the work (rule 8)
 *   o.now      ms, for when an answer began (a clock of the caller's)
 *   cache      a TurnCache: rows that say the same are the same objects
 */
export function turnsOf(blocks, o = {}, cache = new TurnCache()) {
  const rows = [], turnAt = [], list = blocks || [], n = list.length;
  let turn = { key: '', ord: 0, from: 0 }, g = null, prevT = 0;
  const kinds = list.map(kindOf);
  const next = (i) => { for (let j = i + 1; j < n; j++) if (kinds[j] !== 'none') return kinds[j]; return ''; };

  const open = (i) => (g = g || { items: [], made: new Map(), at: i, from: turn.ord ? prevT : turn.from || (list[i] || {}).created || 0, ord: turn.ord++, stopped: false });
  const row = (r) => { rows.push(r); turnAt.push(turn); if (r.t) prevT = r.t; };
  // close: the group ends; by: what ended it (its moment is when the work was over), null at the end of the list
  const close = (state, by = null, writing = false) => {
    if (!g) return;
    const me = g, on = state === 'live' || state === 'waiting';
    g = null;
    const items = crowds(me.items), key = keyOf(me, turn, cache, items);
    if (items.length || on) {
      const of = facts(items);
      let to = 0;
      if (on) cache.ends.delete(key);
      else {
        to = cache.ends.get(key) || (by ? by.created || sec(o.now) : of.last);
        if (by && !by.created && to) cache.ends.set(key, to); // (an answer being written has no moment yet: the first time it was seen, kept)
      }
      row({ id: key, k: 'steps', at: me.at, t: to || of.last, items, state: !on && me.stopped ? 'stopped' : state, calls: of.calls, failed: of.failed, kids: of.kids,
        from: me.from, to, ms: of.ms, cut: !!o.cut && !turn.key && me.ord === 0, writing });
    } else turn.ord = me.ord;
    if (me.made.size) row({ id: 'made:' + key, k: 'made', at: me.at, t: 0, items: [...me.made.values()] });
  };
  const begin = (b) => { turn = { key: b.id, ord: 0, from: b.created || 0 }; };

  // late: moments are whole seconds, and a step of the second its turn's answer was stored in comes after it: the group it
  // was in while the answer was being written
  const late = (b) => {
    const last = rows[rows.length - 1];
    if (!last || last.k !== 'say' || last.t !== b.created) return null;
    for (let i = rows.length - 1; i >= 0 && turnAt[i] === turn; i--) if (rows[i].k === 'steps') return rows[i];
    return null;
  };

  // rules 3 and 4: where a text stands: 'in' the group, 'out' an answer, 'tail': the newest, short so far, under a
  // group that goes on. after: the kind of what follows ('' nothing yet)
  const place = (b, after) => {
    if (isAnswer(b.text)) return 'out';
    const draft = b.k === 'draft', works = after === 'work' || after === 'mid' || after === 'made';
    if (!draft && !b.calls && !o.harness) return 'out'; // the engine's turn ended with it
    if (works) return 'in';
    if (after !== '' || b.calls || !(draft || o.busy)) return 'out';
    const t = (cache.text = cache.text || { since: o.now || 0, out: false }), called = !!(g && g.items.some(isCall));
    if (!called || (o.now || 0) - t.since >= SETTLE) t.out = true;
    return t.out ? (g && g.items.length ? 'tail' : 'out') : 'in';
  };
  const last = list[n - 1];
  if (!(last && (last.k === 'draft' || (o.harness && last.k === 'assistant' && o.busy)))) cache.text = null;
  let tail = null;

  for (let i = 0; i < n; i++) {
    const b = list[i], kind = kinds[i];
    switch (kind) {
      case 'none': break;
      case 'open':
        close('done', b);
        begin(b);
        row({ id: b.id, k: b.k === 'user' ? 'user' : 'ask', at: i, t: b.created || 0, b });
        break;
      case 'work':
        if (b.k === 'notice' && !g) begin(b); // rule 10
        open(i).items.push(itemOf(b));
        if (b.notice) g.made.set('told:' + b.id, toldOf(b));
        break;
      case 'mid':
        if (b.kind === 'compaction' && (o.apart || !g)) { // (never the work's of the second its answer came in)
          close('done', b);
          row({ id: b.id, k: 'step', at: i, t: b.created || 0, b });
          break;
        }
        if (!g && late(b)) { const r = late(b); r.items = [...r.items, itemOf(b)]; break; }
        if (!g) { row({ id: b.id, k: 'step', at: i, t: b.created || 0, b }); break; }
        if (b.kind === 'cancel' || STOPPED.test((b.detail || {}).text || '')) g.stopped = true;
        g.items.push(itemOf(b));
        break;
      case 'made': {
        const what = madeOf(b), x = itemOf(b, 'made', what);
        if (g) { g.made.delete(what); g.made.set(what, x); break; }
        const by = late(b), at = by ? rows.indexOf(by) + 1 : rows.length - 1, had = rows[at];
        if (had && had.k === 'made') had.items = [...had.items.filter((y) => y.id !== what), x];
        else if (by) { rows.splice(at, 0, { id: 'made:' + by.id, k: 'made', at: i, t: 0, items: [x] }); turnAt.splice(at, 0, turn); }
        else row({ id: 'made:' + b.id, k: 'made', at: i, t: 0, items: [x] });
        break;
      }
      case 'text':
        switch (place(b, next(i))) {
          case 'in': open(i).items.push(itemOf(b, 'say')); continue;
          case 'tail': tail = { id: b.id, k: 'say', at: i, t: b.created || 0, b, text: b.text }; continue;
        }
        // falls through: an answer
      default:
        close(b.kind === 'error' ? 'error' : 'done', b);
        if (kind === 'say' || kind === 'text') row({ id: b.id, k: 'say', at: i, t: b.created || 0, b, text: wordsOf(b) });
        else row({ id: b.id, k: kind === 'flow' || kind === 'card' ? kind : 'step', at: i, t: b.created || 0, b });
    }
  }
  const end = rows[rows.length - 1];
  if (o.busy && !g && end && !(end.k === 'say' && (end.b.k === 'draft' || (!o.harness && ended(end))))) open(n);
  close(o.busy ? 'live' : o.status === 'waiting_input' ? 'waiting' : o.status === 'error' ? 'error' : ['canceled', 'cancelled'].includes(o.status) ? 'stopped' : 'done', null, !!tail && tail.b.k === 'draft');
  if (tail) row(tail);
  feet(rows, turnAt, turn, o);

  // the same objects for what says the same
  const kept = new Map();
  for (let i = 0; i < rows.length; i++) {
    const was = cache.rows.get(rows[i].id);
    if (was && sameRow(was, rows[i])) { was.at = rows[i].at; rows[i] = was; }
    kept.set(rows[i].id, rows[i]);
  }
  cache.rows = kept;
  if (cache.out && sameList(cache.out, rows)) return cache.out;
  return (cache.out = rows);
}

// keyOf: rule 12
function keyOf(g, turn, cache, items) {
  const real = items.flatMap((x) => (x.k === 'crowd' ? x.items : [x])).filter((x) => !String(x.id).startsWith('draft-'));
  let key = '';
  for (const x of real) { key = cache.groups.get(x.id) || ''; if (key) break; }
  key = key || (turn.key ? `g:${turn.key}:${g.ord}` : `g:^${g.ord ? g.ord + ':' : ''}${real.length ? real[0].id : ''}`);
  for (const x of real) cache.groups.set(x.id, key);
  return key;
}

// crowds: rule 11 — the subagents one message started, as one item
const crowdMemo = new WeakMap(); // the first subagent's item → the crowd last made from it
function crowds(items) {
  if (items.filter((x) => x.k === 'agent').length < 2) return items;
  const out = [];
  for (let i = 0; i < items.length; i++) {
    const a = items[i];
    let j = i + 1;
    if (a.k === 'agent' && a.b.msg) while (j < items.length && items[j].k === 'agent' && items[j].b.msg === a.b.msg) j++;
    if (j - i < 2) { out.push(a); continue; }
    const of = items.slice(i, j), had = crowdMemo.get(a);
    if (had && sameList(had.items, of)) out.push(had);
    else { const c = { id: 'w:' + a.id, k: 'crowd', items: of }; crowdMemo.set(a, c); out.push(c); }
    i = j - 1;
  }
  return out;
}

/** WORKS: the states of a call that is not over (model/fold.js). */
export const WORKS = new Set(['running', 'approval', 'waiting', 'writing']);
function facts(items) {
  let calls = 0, failed = 0, kids = 0, ms = 0, last = 0;
  const see = (x) => {
    if (x.k === 'crowd') { x.items.forEach(see); return; }
    if (isCall(x)) { calls++; if (x.b.state === 'error') failed++; }
    if (x.k === 'agent' && WORKS.has(x.b.state)) kids++;
    if (x.k === 'think') ms += Number(x.b.ms) || 0;
    if (x.b.created > last) last = x.b.created;
  };
  items.forEach(see);
  return { calls, failed, kids, ms, last };
}

// feet: the last thing said in each turn that is over has the turn's line under it (`foot`), with when the turn began
// (`from`) and whether there was work (`work`: its line says how long it took already)
function feet(rows, turnAt, now, o) {
  for (let i = rows.length - 1, seen = new Set(); i >= 0; i--) {
    const r = rows[i], t = turnAt[i];
    if (r.k !== 'say' && r.k !== 'steps' && r.k !== 'flow') continue;
    if (seen.has(t)) continue;
    seen.add(t);
    if (r.k !== 'say' || r.b.k === 'draft' || (t === now && o.busy && !(!o.harness && ended(r)))) continue; // (work after its last words, or still at it)
    Object.assign(r, { foot: true, from: t.from, work: rows.some((x, j) => turnAt[j] === t && x.k === 'steps') });
  }
}
// a message the engine's turn ended with: words, and no calls beside them
const ended = (r) => r.b.k === 'step' || (r.b.k === 'assistant' && !r.b.calls);

/**
 * firstNew(rows, {seen, me, cut}) → the key of the first row the reader
 * hasn't seen ('' none): seen: ms, when they last read it. Their own words
 * are no news; in a conversation never read before nothing is; what an
 * answer took is before the answer. Asked once, when a conversation opens.
 */
export function firstNew(rows, { seen = 0, me = '', cut = false } = {}) {
  if (!seen) return '';
  let had = cut;
  for (const r of rows) {
    if (!r.t) continue;
    if (r.t * 1000 <= seen || (r.k === 'user' && (!r.b.sender || r.b.sender === me))) { had = true; continue; }
    return had ? r.id : '';
  }
  return '';
}

/** withDays(rows, {cut, news, now}) → rows with the days between turns, and `new` before the row whose key is `news`. */
export function withDays(rows, { cut = false, news = '', now = Date.now() } = {}) {
  const out = [];
  const dayOf = (t) => { const d = new Date(t * 1000); return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`; };
  let day = cut ? null : dayOf(now / 1000);
  for (const r of rows) {
    if (r.t && (r.k === 'user' || r.k === 'ask')) {
      const d = dayOf(r.t);
      if (day !== null && d !== day) out.push({ id: `day:${r.id}`, k: 'day', at: r.at, t: 0, ms: r.t * 1000 });
      day = d;
    }
    if (news && r.id === news) {
      const last = out[out.length - 1];
      if (last && last.k === 'day' && dayOf(last.ms / 1000) === dayOf(now / 1000)) out.pop(); // (New says it: two lines for today are one too many)
      out.push({ id: 'new', k: 'new', at: r.at, t: 0 });
    }
    out.push(r);
  }
  return out;
}
