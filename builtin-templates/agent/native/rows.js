// native/rows.js — the rows of a conversation as the app draws them since
// D425: what was asked, one line for the work, the answer. What folds is
// model/turns.js, what a step is called model/step-words.js; this draws them
// for both native views, the template's (native/chat.js) and a workspace
// agent's (native/ws-chat.js, which sets its cards among them). An app from
// before `steps` is drawn the rows it knows (native/blocks.js).
//
//   rowsOf(id, blocks, run, o)  the rows of a run, the same objects for what
//                               says the same (a cache for each run drawn)
//   rowTpl(r, o)                a row's template
//   o: {talk: may write here, plan, muted(r), spent(r), child: inside a
//       subagent's line, own(b): drawn the host's way (a template or null)}
//
// A line holds one quiet word until it is opened: its arguments and result
// are built then. Each line is built again only when its block, or whether it
// is open, changed.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, push, guard, clip, base, raw, picture, secs, IMAGE, FAMILY_ICON } from './ui.js';
import { isOpen, setOpen, copyTpl } from './blocks.js';
import { turnsOf, TurnCache, WORKS, SETTLE } from '../model/turns.js';
import { titleOf, detailOf, stepWords, nowWords, doneWords, spanWords, went, isLive, iconOf, crowdName, inflect } from '../model/step-words.js';
import { argsShown } from '../model/tool-heads.js';
import { answerOf, spentBy, busy } from '../model/fold.js';
import { compactionWords } from '../model/rules.js';
import { didOf } from './compacted.js';
import { givenWords } from '../model/given.js';
import { splitQuote } from '../model/quote.js';
import { PREVIEW } from '../model/shown.js';
import { flowKit } from '../model/flows.js';
import { flowTpl } from './flow.js';
import { sizeChip, shotsTpl } from './media.js';
import { toldTpl } from './told.js';
import { whyItem } from './why.js';
import { picked, MENU, quote, editAgain } from './said.js';
import { rev } from './caps.js';

const CUT = 1200;   // a result's characters in an opened line; ↗ has all of it
const FIRST = 8;    // the steps a folded, finished group carries: what shows at once when it is opened
const MOST = 80;    // the steps an opened group shows, the newest; the rest are asked for
const on = (x) => (x ? true : nothing);

// --- the rows of a run -----------------------------------------------------------------------

const caches = new Map(); // run id → {turns, blocks, key, out}
/** rowsOf(id, blocks, run, {cut, apart}): the rows; cut: an older page isn't held; apart: a compaction is a line of its own (model/turns.js). */
export function rowsOf(id, blocks, run, { cut = false, apart = false } = {}) {
  let c = caches.get(id);
  if (!c) { c = { turns: new TurnCache(), blocks: null, key: '', out: [] }; if (caches.size > 24) caches.delete(caches.keys().next().value); } else caches.delete(id);
  caches.set(id, c);
  hear(id, run);
  const status = (run && run.status) || '', key = `${status}|${cut}`;
  if (c.blocks === blocks && c.key === key) return c.out;
  c.blocks = blocks; c.key = key;
  c.out = turnsOf(blocks, { busy: busy(status), status, harness: !!run && run.engine === 'harness', cut, apart, now: Date.now() }, c.turns);
  settle(c);
  return c.out;
}
// a text just begun stands by itself in a moment (model/turns.js rule 4), whether or not another word of it comes
function settle(c) {
  const t = c.turns.text;
  if (!t || t.out || c.wake) return;
  c.wake = setTimeout(() => { c.wake = null; c.key = ''; ctx.paint(); }, Math.max(20, t.since + SETTLE - Date.now()));
}

// what the subagents of a conversation are at, by their names: its own `now` (API.md, D427) says one at a time, the last
// that moved ("Globex: Fetch the 2027 prices"), so nobody's steps are read for a line about them
const nows = new Map(); // run id → name → what it is at
function hear(id, run) {
  const m = /^(.{1,120}?): (.+)$/.exec((run && run.now) || '');
  if (!m) return;
  if (!nows.has(id)) { if (nows.size > 8) nows.delete(nows.keys().next().value); nows.set(id, new Map()); }
  nows.get(id).set(m[1], m[2]);
}
const heard = (names) => { for (const said of nows.values()) for (const n of names) if (n && said.has(n)) return said.get(n); return ''; };

// --- a line of the work ------------------------------------------------------------------------

const STATE = { writing: 'writing', running: 'running', waiting: 'running', approval: 'ok', error: 'error', stopped: 'canceled', done: 'ok' };
const TONE = { ok: 'ok', bad: 'danger', run: 'accent', warn: 'warn' };
const chipOf = (o) => ({ text: o.text, ...(TONE[o.tone] ? { tone: TONE[o.tone] } : {}) });
const text = (v) => (typeof v === 'string' ? v : JSON.stringify(v, null, 2));

// the arguments: short ones in a block, a long one by itself under its name
function argsTpl(b) {
  const short = [], long = [];
  const a = argsShown(b.args);
  if (b.name === 'bash' && a.command) return html`<code text=${'$ ' + a.command} copy wrap/>`;
  for (const [k, v] of Object.entries(a)) { const s = text(v); (s.length > 80 || s.includes('\n') ? long : short).push([k, s]); }
  return html`${short.length ? html`<text style="footnote" mono selectable>${short.map(([k, s]) => `${k}: ${s}`).join('\n')}</text>` : nothing}
    ${repeat(long, ([k]) => k, ([k, s]) => html`<text style="caption" tone="muted">${k}</text><code text=${clip(s, CUT * 4)} wrap/>`)}`;
}
// what an opened line holds: what it was asked, the pictures, what came back
function callBody(b) {
  const own = ctx.ext.body(b);
  if (own) return own;
  const done = b.result && !isLive(b.state), long = done && b.result.length > CUT;
  return html`${argsTpl(b)}${shotsTpl(b)}
    ${done ? html`<code text=${long ? b.result.slice(0, CUT) + '…' : b.result} wrap/>` : nothing}`;
}

const lineMemo = new WeakMap(); // block → {stamp, tpl}
function memo(b, stamp, make) {
  const m = lineMemo.get(b);
  if (m && m.stamp === stamp) return m.tpl;
  const tpl = make();
  lineMemo.set(b, { stamp, tpl });
  return tpl;
}

// what was thought on the way to a call that is a line by itself (loneOf): in it, before what it did
const thoughtsTpl = (o) => (o.thoughts ? html`${repeat(o.thoughts, (x) => x.id, (x) => html`<steps title=${doneWords({ items: [x], calls: 0, ms: x.b.ms || 0 }).title}
  open=${isOpen(x.id, false)} @toggle=${setOpen(x.id)}>${thoughtTpl(x.b)}</steps>`)}` : nothing);
const thoughtTpl = (b) => html`<text style="footnote" tone="muted" selectable>${b.text}</text>`;

// a call: its kids are a coding agent's own subagent's steps
function callTpl(b, o) {
  const open = isOpen(b.id, !!o.sole && !isLive(b.state)), kids = b.kids && b.kids.length;
  const make = () => {
    const long = open && b.result && b.result.length > CUT, size = sizeChip(b), detail = detailOf(b) || (size ? size.text : '') || o.took || '';
    const chips = open && b.outcome ? [chipOf(b.outcome)].filter((x) => x.text !== detail) : []; // (an open one's pictures say their size)
    const all = ctx.ext.full(b) || (() => push({ kind: 'call', run: ctx.app.sel, id: b.id }));
    return html`<toolcard style="line" title=${titleOf(b)} icon=${iconOf(b) || FAMILY_ICON[b.fam] || 'wrench'} family=${b.fam} state=${STATE[went(b)] || 'ok'} detail=${detail || nothing}
        chips=${chips.length ? chips : nothing} open=${open} @toggle=${setOpen(b.id)} @open=${long ? all : nothing} live=${b.state === 'approval' ? 'needs' : kids && isLive(b.state) ? 'agent' : nothing} muted=${on(o.muted)}>
      <text style="caption" tone="muted" mono>${b.name}</text>
      ${open ? html`${thoughtsTpl(o)}${callBody(b)}${kids ? stepsIn(`${b.id}:kids`, b.kids, b.state, o) : nothing}` : nothing}
    </toolcard>`;
  };
  return open && (kids || o.thoughts) ? make() : memo(b, `${open}|${!!o.muted}|${o.took || ''}`, make);
}

// the steps of a coding agent's own subagent, inside its call's line
function stepsIn(id, blocks, state, o) {
  const rows = turnsOf(blocks, { busy: isLive(state), status: isLive(state) ? 'running' : 'idle', harness: true, now: Date.now() }, kidCaches.get(id) || kidCaches.set(id, new TurnCache()).get(id));
  return html`${repeat(rows, (r) => r.id, (r) => inLine(r, o))}`;
}
const kidCaches = new Map();

const tokens = (n) => (n && flowKit() ? flowKit().tokenWords(n) : '');
const AGENT = { running: 'running', approval: 'ok', error: 'error', stopped: 'canceled', done: 'ok' };

// a subagent: its name, what it is at; opened, its answer and its steps
function agentTpl(b, o) {
  const own = ctx.ext.line(b, o);
  if (own) return own;
  const s = ctx.app.session, open = isOpen(b.id, !!o.sole && !WORKS.has(b.state)), live = WORKS.has(b.state), child = b.child || {};
  const rows = b.blocks ? rowsOf(b.childId, b.blocks, child, { cut: !!(s.views && s.views.get(b.childId) || {}).hasOlder }) : null;
  const at = live && rows ? [...rows].reverse().find((r) => r.k === 'steps' && r.items.length) : null;
  const now = b.state === 'approval' ? 'needs your approval' : at ? nowWords(at, { status: child.status }).title : live ? inflect(heard([b.link && b.link.label, child.title]), true) : '';
  const title = live && now ? `${titleOf(b)}: ${now}` : titleOf(b);
  const n = child.llmCalls || 0, spent = tokens(spentBy(child));
  if (open && b.childId && !b.blocks) s.ui.act.loadChild(b.childId);
  const err = open && b.childId && !b.blocks ? s.ui.readError(b.childId) : '';
  const answer = !live && b.result && !b.result.startsWith('(') ? answerOf(b.result) : '';
  const steps = n ? `${n} step${n === 1 ? '' : 's'}` : '';
  const chips = open ? [...(b.fork ? ['fork'] : []), ...(steps && live ? [steps] : []), ...(spent ? [`${spent} tokens`] : []), ...givenWords(b.link && b.link.files)].map((x) => ({ text: x })) : [];
  return html`<toolcard style="line" title=${title} icon="branch" family="agent" state=${AGENT[b.state] || 'running'} detail=${(!live && steps) || nothing} chips=${chips.length ? chips : nothing}
      open=${open} @toggle=${(e) => { if (e.open && b.childId) s.failed.clear(b.childId); setOpen(b.id)(e); }} @open=${b.childId && o.openChild ? () => o.openChild(b.childId) : nothing}
      live=${b.state === 'approval' ? 'needs' : live ? 'agent' : nothing} muted=${on(o.muted)}>
    <text style="footnote" tone="muted" lines=${3}>${b.task || titleOf(b)}</text>
    ${open ? thoughtsTpl(o) : nothing}
    ${!open ? nothing : rows ? html`${repeat(rows.filter((r) => r.k !== 'user'), (r) => r.id, (r) => inLine(r, { ...o, child: true }))}`
      : html`${answer ? html`<markdown source=${answer}/>` : nothing}${err ? html`<notice tone="danger" title="Couldn't read its steps" text=${err}/>`
        : live || !answer ? html`<text style="footnote" tone="muted">Reading its steps</text>` : nothing}`}
  </toolcard>`;
}

// a row of a subagent's inside its line: a line's children are fewer than a transcript's
function inLine(r, o) {
  switch (r.k) {
    case 'steps': return stepsTpl(r, { ...o, sole: false });
    case 'say': return r.text ? html`<markdown source=${r.text} streaming=${on(r.b.k === 'draft')} selectable/>` : nothing;
    case 'made': return madeTpl(r, o);
    case 'step': return r.b.kind === 'older' ? html`<transcript>${lineTpl(r.b, o)}</transcript>`
      : r.b.kind === 'error' ? html`<notice tone="danger" text=${(r.b.detail || {}).error || 'It failed.'}/>` : html`<text style="footnote" tone="muted">${stepWords(r.b)}</text>`;
    case 'user': case 'ask': return html`<text style="footnote" tone="muted" lines=${4}>${r.b.text}</text>`;
  }
  return nothing;
}

const STEP_ICON = { yield: 'clock', compaction: 'archive', state_changed: 'flag', cancel: 'stop', finish: 'check' };
const stepIcon = (b, w) => STEP_ICON[b.kind] || (w === 'Approved' || w === 'Allowed once' ? 'check' : w === 'Denied' || w === 'Stopped' ? 'stop' : 'info');

function thinkTpl(b, o) {
  const open = isOpen(b.id, !!o.sole && !b.live);
  return memo(b, `${open}|${!!o.muted}`, () => html`<thinking text=${b.text} ?live=${b.live} seconds=${b.live || !b.ms ? nothing : secs(b.ms)} open=${open} @toggle=${setOpen(b.id)} muted=${on(o.muted)}/>`);
}

function itemTpl(x, o) {
  const { b } = x, own = b && o.own ? o.own(b) : null;
  if (own) return own;
  switch (x.k) {
    case 'think': return thinkTpl(b, o);
    case 'say': return memo(b, `${!!o.muted}`, () => html`<message role="assistant" markdown text=${b.text} streaming=${on(b.k === 'draft')} muted=${on(o.muted)}/>`);
    case 'tool': return callTpl(b, o);
    case 'agent': return agentTpl(b, o);
    case 'crowd': return crowdTpl(x, o);
    case 'notice': {
      const open = isOpen(b.id, false), body = b.text.split('\n').slice(1).join('\n').trim();
      return html`<toolcard style="line" title=${titleOf(b)} icon="mail" family="notice" state="ok" open=${open} @toggle=${setOpen(b.id)} muted=${on(o.muted)}>
        <text style="caption" tone="muted">${b.text.split('\n')[0].replace(/^\[|\]$/g, '')}</text>${open ? html`<markdown source=${clip(body, CUT * 8)}/>` : nothing}</toolcard>`;
    }
    case 'step': {
      if (b.kind === 'compaction') return compactionTpl(b, b.detail || {});
      const w = stepWords(b);
      return html`<toolcard style="line" title=${w} icon=${stepIcon(b, w)} family="note" state="ok" muted=${on(o.muted)}/>`;
    }
  }
  return nothing;
}

// subagents one message started: a line for all of them, a line each once it is open
function crowdTpl(x, o) {
  const work = x.items.filter((y) => WORKS.has(y.b.state)), bad = x.items.filter((y) => y.b.state === 'error').length, ask = x.items.some((y) => y.b.state === 'approval');
  const open = isOpen(x.id, !!o.sole || work.length > 0), n = x.items.length, done = n - work.length;
  return html`<steps title=${crowdName(x.items)} detail=${[work.length ? `${done} of ${n} done` : 'done', bad ? `${bad} failed` : ''].filter(Boolean).join(', ')}
      live=${ask ? 'needs' : work.length ? 'agent' : nothing} tone=${bad && !work.length ? 'danger' : nothing} peek=${0} open=${open} @toggle=${setOpen(x.id)} muted=${on(o.muted)}>
    ${repeat(x.items, (y) => y.id, (y) => itemTpl(y, { ...o, sole: false }))}
  </steps>`;
}

// --- a group -----------------------------------------------------------------------------------

const isCall = (x) => x.k === 'tool' || x.k === 'agent' || x.k === 'crowd';
// loneOf(r, o): the one thing a turn that is over did, thoughts aside, or the one report it woke for: its line stands
// for the work, or it would be said twice, by the work's line and in it. One opened while it went on stays as it is.
// (A subagent's line holds no lines.)
const wrapped = new Set(); // the works opened while they went on
const oneOf = (r) => {
  const x = r.items.find((y) => isCall(y) || y.k === 'notice');
  return x && x.k !== 'crowd' && r.items.every((y) => y === x || (y.k === 'think' && x.k !== 'notice')) ? x : null;
};
const loneOf = (r, o) => (!o.top || r.state !== 'done' || r.kids || r.cut || wrapped.has(r.id) ? null : oneOf(r));
/** stepsTpl(r, o): the work, folded to a line. */
export function stepsTpl(r, o = {}) {
  const own = r.state === 'live' || r.state === 'waiting', live = own || r.kids > 0, lone = loneOf(r, o);
  if (lone) {
    const thoughts = r.items.filter((x) => x !== lone);
    return itemTpl(lone, { ...o, thoughts: thoughts.length ? thoughts : null, took: r.to > r.from && r.from ? spanWords(r.to - r.from) : '' });
  }
  const open = isOpen(r.id, false), calls = r.items.filter(isCall), sole = calls.length === 1 && r.items.every((x) => isCall(x) || x.k === 'think');
  if (live && open) wrapped.add(r.id);
  const asks = live && r.items.flatMap((x) => (x.k === 'crowd' ? x.items : [x])).some((x) => x.k === 'agent' && x.b.state === 'approval');
  const w = r.state === 'waiting' ? { title: o.waits || 'Waits for you', detail: '' }
    : live ? nowWords(r, { status: own ? o.status : 'awaiting', plan: own ? o.plan : null }) : doneWords(r);
  // (a thought alone opens to its words; what one call did, to that call)
  const each = { ...o, sole: open && (sole || r.items.length === 1) };
  const more = ui.more && ui.more.get(r.id) || MOST, n = r.items.length, from = open || live ? Math.max(0, n - more) : 0;
  const items = open || live ? r.items.slice(from) : r.items.slice(0, FIRST);
  return html`<steps title=${w.title} detail=${w.detail || nothing} at=${live && r.state !== 'waiting' && r.from ? r.from * 1000 : nothing} live=${r.state === 'waiting' || asks ? 'needs' : live ? (r.kids || o.harness ? 'agent' : 'work') : nothing}
      tone=${r.state === 'error' ? 'danger' : r.state === 'stopped' ? 'warn' : nothing} open=${open} @toggle=${setOpen(r.id)} muted=${on(o.muted)}>
    ${from && open ? html`<toolcard style="line" title=${`${from} earlier steps`} icon="arrow-up" state="ok" @open=${() => { (ui.more ||= new Map()).set(r.id, more + MOST); ctx.paint(); }}/>` : nothing}
    ${!live && n === 1 && r.items[0].k === 'think' ? thoughtTpl(r.items[0].b)
      : repeat(items, (x) => x.id, (x) => itemTpl(x, each))}
  </steps>`;
}

// --- what is said -------------------------------------------------------------------------------

const metaOf = (r, o) => [r.work || !r.from || !(r.t > r.from) ? '' : spanWords(r.t - r.from), o.spent ? o.spent(r) : ''].filter(Boolean).join(', ');
const feet = () => rev('actions', 4); // glyphs in a line under a message

/** sayTpl(r, o): the agent's words; under the last of a turn how long it took, and what to do with them. */
export function sayTpl(r, o = {}) {
  const b = r.b, live = b.k === 'draft', t = r.text;
  return html`<message role="assistant" markdown text=${t} streaming=${on(live)} meta=${(r.foot && metaOf(r, o)) || nothing} muted=${on(o.muted)}
      selectionMenu=${o.talk && !live ? MENU : nothing} @selection=${o.talk && !live ? picked : nothing}>
    ${t ? html`<actions menu=${r.foot && feet() ? 'foot' : 'press'}>
      ${copyTpl(t)}
      <button icon="share" @tap=${() => Promise.resolve(native.share({ text: t })).catch(() => {})}>Share…</button>
      ${o.talk && !live ? html`<button icon="quote" @tap=${() => quote(t)}>Quote</button>` : nothing}
      ${o.why === false ? nothing : whyItem(b)}
    </actions>` : nothing}</message>`;
}

/** userTpl(r, o): a person's message. o.me: who reads; o.last: their last one, which can be sent again. */
export function userTpl(r, o = {}) {
  const b = r.b, s = ctx.app.session, v = s.current(), { quote: q, text: said } = splitQuote(b.text);
  const linked = (f) => !!(v && ((v.messageFiles || {})[b.msgId] || []).includes(f.path));
  const files = (b.files || []).map((f) => ({ f, ok: linked(f) }));
  const other = b.sender && b.sender !== o.me;
  return html`<message role="user" text=${said} links quote=${q ? { text: q } : nothing} sender=${other ? b.sender : nothing} muted=${on(o.muted)}
      files=${files.length ? files.map(({ f, ok }) => ({ name: ok ? base(f.path) : `${base(f.path)} (deleted)`, mime: f.mime,
        src: ok ? (IMAGE.test(f.mime) ? picture(f.pic || { run: v.run.id, path: f.path, mime: f.mime }, PREVIEW) : raw(v.run.id, f.path)) : undefined,
        ...(ok && f.pic && f.pic.w && f.pic.h ? { w: f.pic.w, h: f.pic.h } : {}) })) : nothing}>
    <actions menu="press">
      ${said ? copyTpl(b.text) : nothing}
      ${o.talk && o.last && !other && said ? html`<button icon="pencil" @tap=${() => editAgain(b)}>Edit and send again</button>` : nothing}
      ${o.talk && said ? html`<button icon="quote" @tap=${() => quote(said)}>Quote</button>` : nothing}
      ${o.openFile ? repeat(files.filter((x) => x.ok), (x) => x.f.path, (x) => html`<button icon="folder" @tap=${() => o.openFile(v.run.id, x.f.path)}>${`Show ${base(x.f.path)} in Files`}</button>`) : nothing}
    </actions>
  </message>`;
}

const ASK_ICON = { Scheduled: 'clock', 'Watcher check': 'eye', 'Learn a skill': 'book', Triggered: 'bolt', 'Project starter': 'folder' };
/** askTpl(r): what an automation or a parent asked, folded to who asked. */
export function askTpl(r, o = {}) {
  const lines = r.b.text.split('\n'), head = lines[0].replace(/^\[|\]$/g, '').replace(/ — .*$/, ''), label = head.split(': ')[0];
  const open = isOpen(r.id, false);
  return html`<toolcard style="line" title=${/^message from your parent/.test(head) ? 'Asked by the agent that started it' : head} icon=${ASK_ICON[label] || 'mail'} family="notice" state="ok" open=${open} @toggle=${setOpen(r.id)} muted=${on(o.muted)}>
    <text selectable>${lines.slice(1).join('\n').trim() || head}</text></toolcard>`;
}

// --- what stands between ---------------------------------------------------------------------------

const MIME = { xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  pptx: 'application/vnd.openxmlformats-officedocument.presentationml.presentation', pdf: 'application/pdf', html: 'text/html', htm: 'text/html', md: 'text/markdown' };
const extOf = (p) => String(p || '').split('.').pop().toLowerCase();
/** madeTpl(r, o): what the work made: pages and documents as files (a tap opens them here, a long press shares), a live page as a card, what it told its person as a banner. */
export function madeTpl(r, o = {}) {
  const pages = r.items.filter((x) => x.b.kind === 'render'), live = r.items.filter((x) => x.b.kind === 'live');
  const run = (b) => b.run || ctx.app.sel, fileOf = (d) => d.doc || d.path;
  return html`${pages.length ? html`<files style="list" files=${pages.map(({ id, b }) => { const d = b.detail; return { id, name: base(fileOf(d)), mime: MIME[extOf(fileOf(d))] || '', src: raw(run(b), fileOf(d)), ...(!d.doc && d.bytes ? { size: d.bytes } : {}) }; })}
      @open=${(e) => { const x = pages.find((y) => y.id === e.id); if (x && o.openRender) { const d = x.b.detail; o.openRender(run(x.b), d.path, d.version, false, d.links); } }}/>` : nothing}
    ${repeat(live, (x) => x.id, ({ b }) => html`<toolcard title=${`Live page on ${b.detail.name || b.detail.sandbox}:${b.detail.port}`} icon="globe" family="live" state="ok" @open=${() => o.openLive && o.openLive(run(b), b.detail, false)}/>`)}
    ${repeat(r.items.filter((x) => x.k === 'told'), (x) => x.id, (x) => toldTpl(x.b))}`;
}

// a compaction: its line opens to why; under it what the context came to and, on the newest, Undo (native/compacted.js)
function compactionTpl(b, d) {
  const open = isOpen(b.id, false), { said, row } = didOf(ctx.app.session, b);
  return html`<toolcard style="line" title=${stepWords(b)} icon="archive" family="notice" state="ok" open=${open} @toggle=${setOpen(b.id)}><text style="footnote" tone="muted">${compactionWords(d)}</text></toolcard>${said ? html`<text style="footnote" tone="muted">${said}</text>` : nothing}${row}`;
}

/** lineTpl(b): a journal line that stands by itself. */
export function lineTpl(b, o = {}) {
  const d = b.detail || {};
  if (b.kind === 'error') {
    const k = b.id + ':more', open = isOpen(k, false);
    return html`<notice tone="danger" text=${d.error || d.text || 'It failed.'}/>${d.more ? html`<toolcard style="line" title="What came back" icon="info" family="notice" open=${open} @toggle=${setOpen(k)}><text selectable>${d.more}</text></toolcard>` : nothing}`;
  }
  if (b.kind === 'off') return html`<notice tone="warn" text=${d.text || ''}/>`;
  if (b.kind === 'compaction') {
    return compactionTpl(b, d);
  }
  if (b.kind === 'older') return html`<toolcard style="line" title=${d.text} icon="arrow-up" family="notice" state="ok" @open=${guard(() => ctx.app.session.loadOlder(b.run))}/>`;
  if (d.more) {
    const k = b.id + ':more', open = isOpen(k, false);
    return html`<toolcard style="line" title=${stepWords(b)} icon="branch" family="notice" state="ok" open=${open} @toggle=${setOpen(k)}><text style="caption" tone="muted">${stepWords(b)}</text>${open ? html`<markdown source=${d.more}/>` : nothing}</toolcard>`;
  }
  const w = stepWords(b);
  return w ? html`<text style="footnote" tone="muted">${w}</text>` : nothing;
}

const drawn = new WeakMap(); // a row (one object for what it says) → {stamp, tpl}: a token streamed rebuilds the row it is in
/** rowTpl(r, o): any row. */
export function rowTpl(r, o = {}) {
  const x = o.muted ? { ...o, muted: o.muted(r) } : o;
  const stamp = stampOf(r, x);
  if (stamp === null) return draw(r, x);
  const m = drawn.get(r);
  if (m && m.stamp === stamp) return m.tpl;
  const tpl = draw(r, x);
  drawn.set(r, { stamp, tpl });
  return tpl;
}
// opened: the work, or the one call its line stands for
const opened = (r) => { const x = oneOf(r); return isOpen(r.id, false) || !!(x && isOpen(x.id, false)); };
// stampOf: what a row's drawing depends on beside the row; null: built every time (what is open in it, or moves)
function stampOf(r, o) {
  const by = `${!!o.talk}|${!!o.last}|${!!o.muted}`;
  switch (r.k) {
    case 'say': return `${by}|${r.foot ? metaOf(r, o) : ''}`;
    case 'user': return (r.b.files || []).length ? null : by;
    case 'steps': return (r.state === 'done' || r.state === 'error' || r.state === 'stopped') && !r.kids && !opened(r) && !(o.own && r.items.some((x) => x.k === 'notice')) ? by : null; // (a host's own line says more than its row)
    case 'ask': return `${by}|${isOpen(r.id, false)}`;
    case 'made': return r.items.some((x) => x.k === 'told') ? null : by; // (whether it is done moves)
    case 'day': case 'new': return by;
  }
  return null;
}

function draw(r, x) {
  switch (r.k) {
    case 'user': return userTpl(r, x);
    case 'ask': return askTpl(r, x);
    case 'say': return sayTpl(r, x);
    case 'steps': return stepsTpl(r, { ...x, top: true });
    case 'made': return madeTpl(r, x);
    case 'flow': return r.b.workflow ? flowTpl(r.b, x.flow || {}) : callTpl(r.b, x);
    case 'step': return lineTpl(r.b, x);
    case 'day': return html`<separator at=${r.ms}/>`;
    case 'new': return html`<separator text="New" tone="accent"/>`;
  }
  return nothing;
}
