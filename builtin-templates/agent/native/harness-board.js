// native/harness-board.js — the Coding agents board in the native view
// (D147 §4.3.6, §8 U7), the web's harness-board.js with the app's
// primitives:
//
//   screen   'hboard' {root}: the coding agents in the open conversation's
//            tree (root null: at home, yours that run or need you) in
//            sections — Needs you, Running, Done — in the order they
//            started: a row each (what it does now, its monogram and state;
//            a tap opens its chat) with its swipe actions (Stop, Message,
//            Cancel task, confirmed); a parked one holds its permission or
//            question (native/harness-ask.js's, answered on the child) — its
//            sign-in says to open it
//            'hmsg' {id, name}: Message — a multiline field, Send (queues or
//            steers) and, while it works, Interrupt and send; the agent that
//            started it is told
//   toolbar  Coding agents N: a button while any needs you, and on a wide
//            screen (not in a coding agent's own chat)
//   menu     the same in a conversation's ⋯, where it is no button
//   main     the list's ⋯ menu: Coding agents N — the list's bar holds New
//            chat and ⋯ only (a phone's width)
//   task     the Task screen's Delegated section: each coding agent below the
//            run, its state and task, a tap to its chat
//
// The board at home is the Agents place (D424): what needs you, what works —
// a row says the task, what it is at now, whose it is and where, with Approve
// and Deny where it says all of what would run — then the coding agents'
// conversations at rest; New chat with one of them in its bar. An app from
// before the places has the rows with the whole ask inside (rowBefore).
//
// The rows are app.board's (model/harness-board.js).
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ui, ctx, push, top, guard } from './ui.js';
import { wide, tabbed, newChat } from './nav.js';
import { placesTpl } from './places.js';
import { modern } from './caps.js';
import { convRow } from './conv-row.js';
import { actionsTpl, answer, answering } from './conv-acts.js';
import { wouldRun } from '../model/conv-row.js';
import { startOf, chooseAgent, AGENT } from '../model/harness-start.js';
import { openChild } from './chat.js';
import { parkTpl } from './harness-child.js';
import { sectioned, emptyWords, delegatedWords } from '../model/harness-board.js';
import { loadTail, cancelWords, messageWords } from '../model/harness-child.js';
import { ownerOf } from '../model/harness-ask.js';
import { HARNESSES, isHarness } from '../model/harness.js';

const TONE = { ok: 'ok', bad: 'danger', warn: 'warn', run: 'accent' };
const rootOf = (v) => (v ? v.run.rootId || v.run.id : null);
const title = (id) => (ctx.app.convs.find(id) || {}).title || '#' + id;

ext.register({
  // in the bar while one waits for you, and on a wide screen, which has the room; else in the ⋯
  toolbar(v) {
    const b = v && boardButton(v);
    return b && b.inBar ? b.tpl : null;
  },
  main(before) {
    if (tabbed()) return null; // it is a place of its own (native/places.js)
    const c = ctx.app.board.chip(null);
    if (!c) return null;
    return html`<button icon="terminal" @tap=${() => { before(); push({ kind: 'hboard', root: null }); }}>${words(c)}</button>`;
  },
  menu(v) {
    const b = boardButton(v);
    return b && !b.inBar ? { open: b.tpl } : null;
  },
  screen: (s) => (s.kind === 'hboard' ? boardScreen(s) : s.kind === 'hmsg' ? messageScreen(s) : null),
  task(s) {
    const app = ctx.app;
    const rows = app.board.delegated(app.session.merged(s.run) || app.session.current());
    if (!rows.length) return null;
    return html`<section title="Delegated">
      ${repeat(rows, (r) => r.id, (r) => {
        const d = delegatedWords(r);
        return html`<row title=${`#${d.id} ${d.title}`} subtitle=${d.task !== d.title && d.task ? `${d.state.word}: ${d.task}` : d.state.word}
          detail=${d.mono} tone=${TONE[d.state.tone] || nothing} nav @tap=${() => openRow(r)}/>`;
      })}
    </section>`;
  },
});

// words: the button's: how many, and how many wait for you
const words = (c, badges = []) => [`Coding agents${c ? ` ${c.n}` : ''}`, c && c.needs ? `${c.needs} waiting for you` : '', ...badges].filter(Boolean).join(', ');

// boardButton: the way to a conversation's board: its coding agents, and what else its screen holds (the seams' dock:
// CI). Not in a coding agent's own chat, while none waits
function boardButton(v) {
  const root = rootOf(v);
  const c = ctx.app.board.chip(root);
  const dock = isHarness(v.run) ? [] : ext.dock(v) || [];
  if (!c && !dock.length) return null;
  const needs = !!(c && c.needs) && !isHarness(v.run);
  return { inBar: needs || (wide() && !isHarness(v.run)),
    tpl: html`<button icon=${needs ? 'bell' : 'terminal'} @tap=${() => push({ kind: 'hboard', root })}>${words(c, dock.map((d) => d.badge))}</button>` };
}

// openRow: its chat, pushed over the board (back returns to it — native/nav.js)
function openRow(r) {
  openChild(r.id);
}

// act runs a row's action; what it said (or why it failed) stays on the board
const act = (s, fn, note) => async () => {
  s.err = ''; s.note = '';
  try { await fn(); s.note = note; } catch (e) { s.err = (e && e.message) || String(e); }
  ctx.paint();
};

const boardScreen = (s) => (modern() ? agentsScreen(s) : screenBefore(s));

// --- the board ---------------------------------------------------------------------------------------

const TITLE = { needs: 'Needs you', running: 'Working', done: 'Done' };
const cap = (t) => (t ? t[0].toUpperCase() + t.slice(1) : '');

function agentsScreen(s) {
  const app = ctx.app;
  const home = s.root == null;
  const rows = app.board.rows(s.root);
  for (const r of rows) if (r.card.park && !r.card.park.harness && r.run.status === 'waiting_input') loadTail(app.session, r.id); // its park in full: may it be answered here
  const secs = sectioned(rows);
  if (home && !s.read) readRest(s);
  // the coding agents' conversations at rest: those of the list, and the older ones
  const at = new Set(rows.map((r) => r.id));
  const rest = home ? merged(app.convs.all().filter((r) => isHarness(r)), s.rest || []).filter((r) => !at.has(r.id) && !r.archivedAt && !r.gone) : [];
  const dock = home ? [] : ext.dock(app.session.merged(s.root) || app.session.current()) || [];
  const loading = home ? !s.rest && !rest.length : app.board.loading(s.root);
  return html`<screen title=${home ? 'Agents' : 'Coding agents'} subtitle=${home ? nothing : title(s.root)} style="list" large=${home ? true : nothing}
      refreshable @refresh=${() => { app.board.reset(); s.read = false; ctx.paint(); }}>
    ${home ? newTpl() : nothing}
    ${s.first ? placesTpl() : nothing}
    ${s.err ? html`<notice tone="danger" text=${s.err} @dismiss=${() => { s.err = ''; ctx.paint(); }}/>` : nothing}
    ${secs.length || rest.length ? html`<list style="plain" density="compact">
      ${repeat(secs, (x) => x.key, (x) => html`<section title=${TITLE[x.key]}>${repeat(x.rows, (r) => r.id, (r) => agentRow(s, r, home))}</section>`)}
      ${rest.length ? html`<section title=${secs.length ? 'Recent' : nothing}>${repeat(rest, (r) => 'rest:' + r.id, (r) => convRow(r, { actions: actionsTpl(r), selected: wide() && app.root === r.id }))}</section>` : nothing}
    </list>` : dock.length ? nothing
      : loading ? html`<skeleton kind="row"/><skeleton kind="row"/><skeleton kind="row"/>`
      : html`<empty icon="terminal" title=${home ? 'No agent has worked here yet' : emptyWords(false, false)}/>`}
    ${dock.map((d) => d.tpl())}
  </screen>`;
}

const merged = (a, b) => [...new Map([...b, ...a].map((r) => [r.id, r])).values()].sort((x, y) => (y.activityMs || 0) - (x.activityMs || 0));
// readRest: every conversation of a coding agent (GET /conversations?kind=agents), once a visit
function readRest(s) {
  s.read = true;
  ctx.app.convs.ofKind('agents').then((rows) => { s.rest = rows; }, () => { s.rest = s.rest || []; }).finally(() => ctx.paint());
}

// newTpl: a new chat with one of them: which, where there are several.
function newTpl() {
  const app = ctx.app;
  const rows = startOf(app).picker.rows.filter((r) => !r.disabled && r.value !== AGENT);
  const start = (id) => () => { chooseAgent(app, id); newChat(); };
  if (!rows.length) return nothing;
  return html`<toolbar>${rows.length === 1 ? html`<button icon="compose" style="filled" @tap=${start(rows[0].value)}>${`New chat with ${rows[0].name}`}</button>`
    : html`<menu icon="compose" style="filled" label="New chat with">${rows.map((r) => html`<button icon=${r.icon} @tap=${start(r.value)}>${r.name}</button>`)}</menu>`}</toolbar>`;
}

// agentRow: one at work or waiting: its task and when it began; what it is at, or what it asks; whose it is and where.
function agentRow(s, r, home) {
  const app = ctx.app;
  const c = r.card;
  const talk = app.rules.access(r.view).talk;
  const needs = r.section === 'needs';
  const run = needs && talk ? wouldRun(r.run.pendingState) : null;
  const key = `board:${r.id}`;
  const busy = answering(key);
  const item = { run: r.run, subRun: r.id, reason: c.state.key, pendingState: r.run.pendingState };
  const yes = () => answer(key, item, run, true), no = () => answer(key, item, run, false);
  const whole = !!(run && run.whole);
  const where = home && r.root !== r.id ? `${c.name}, in ${title(r.root)}` : c.name;
  const said = c.status && c.status.toLowerCase() !== c.state.word ? c.status.replace(/…$/, '').replace(/^Running: (?=[A-Z][a-z]+ )/, '') : cap(c.state.word);
  const act2 = (fn) => guard(async () => { await fn(); });
  return html`<row title=${c.title} titleLines=${1} live=${needs ? 'needs' : r.section === 'running' ? 'agent' : nothing}
      detailAt=${(r.run.updated || r.run.created || 0) * 1000 || nothing} detailPlace="title"
      subtitle=${whole ? run.text : cap(said)} subtitleLines=${whole ? nothing : needs ? 2 : 1} text=${where} textLines=${1}
      marks=${c.state.key === 'failed' ? [{ icon: 'warning', tone: 'danger', label: 'failed' }] : nothing} @tap=${() => openRow(r)}>
    ${whole ? html`<actions edge="leading" menu="press"><button icon="check" tone="ok" @tap=${yes}>Approve</button></actions>` : nothing}
    ${talk && (c.can.stop || c.can.message || c.can.cancel) ? html`<actions menu="press">
      ${c.can.stop ? html`<button icon="stop" tone="warn" @tap=${act2(() => app.harness.stop(c.id))}>Stop</button>` : nothing}
      ${c.can.message ? html`<button icon="chat" tone="accent" @tap=${() => push({ kind: 'hmsg', id: c.id, name: c.name, parent: c.parent, key: c.state.key, text: '' })}>Message</button>` : nothing}
      ${c.can.cancel ? html`<divider/><button icon="xmark" role="destructive" place="menu" confirm=${{ title: cancelWords(c), label: 'Cancel task', destructive: true }}
        @tap=${act2(() => app.harness.cancel(c.id))}>Cancel task</button>` : nothing}
    </actions>` : nothing}
    ${whole ? html`<stack axis="h" gap="s">
      <button size="s" style="filled" ?disabled=${busy} ?busy=${busy} @tap=${yes}>Approve</button>
      <button size="s" style="bordered" ?disabled=${busy} @tap=${no}>Deny</button>
    </stack>` : nothing}
  </row>`;
}

// --- an app from before the places --------------------------------------------------------------------

function screenBefore(s) {
  const app = ctx.app;
  const home = s.root == null;
  const rows = app.board.rows(s.root);
  for (const r of rows) if (r.card.park && !r.card.park.harness) loadTail(app.session, r.id); // its park in full, to answer here
  const secs = sectioned(rows);
  return html`<screen title="Coding agents" subtitle=${home ? nothing : 'in ' + title(s.root)} style="list"
      refreshable @refresh=${() => { app.board.reset(); ctx.paint(); }}>
    ${s.err ? html`<section><notice tone="danger" text=${s.err}/></section>` : s.note ? html`<section><notice tone="ok" text=${s.note}/></section>` : nothing}
    ${secs.length ? repeat(secs, (x) => x.key, (x) => html`<section title=${x.title} badge=${String(x.rows.length)}>
        ${repeat(x.rows, (r) => r.id, (r) => rowBefore(s, r, home))}
      </section>`)
    : html`<section><empty title=${app.board.loading(s.root) ? 'Loading…' : emptyWords(home, false)}/></section>`}
    ${home ? nothing : (ext.dock(app.session.merged(s.root) || app.session.current()) || []).map((d) => d.tpl())}
  </screen>`;
}

function rowBefore(s, r, home) {
  const app = ctx.app;
  const c = r.card;
  const w = { owner: ownerOf(r.view, app.me), talk: app.rules.access(r.view).talk, name: c.name, access: r.view && r.view.access };
  const park = r.section === 'needs' ? parkTpl(r.b, r.run, c, w) : nothing;
  // the status, then its counters and time as an aside (one line of words: a row's subtitle is one text)
  const head = [home && r.root !== r.id ? 'in ' + title(r.root) : '', c.status].filter(Boolean).join(', ');
  const sub = c.meta.length ? (head ? `${head} (${c.meta.join(', ')})` : c.meta.join(', ')) : head;
  const acts = w.talk && (c.can.stop || c.can.message || c.can.cancel);
  return html`<row title=${c.title} subtitle=${sub} detail=${c.mono} badge=${c.state.word} icon=${(HARNESSES[c.provider] || {}).icon || 'agent'}
      tone=${TONE[c.state.tone] || nothing} nav @tap=${() => openRow(r)}>
    ${acts ? html`<actions>
      ${c.can.stop ? html`<button icon="stop" @tap=${act(s, () => app.harness.stop(c.id), `Stopped ${c.name}'s turn (#${c.id}).`)}>Stop</button>` : nothing}
      ${c.can.message ? html`<button icon="chat" @tap=${() => push({ kind: 'hmsg', id: c.id, name: c.name, parent: c.parent, key: c.state.key, text: '' })}>Message</button>` : nothing}
      ${c.can.cancel ? html`<button icon="xmark" role="destructive" confirm=${{ title: cancelWords(c), label: 'Cancel task', destructive: true }}
        @tap=${act(s, () => app.harness.cancel(c.id), `Canceled #${c.id}.`)}>Cancel task</button>` : nothing}
    </actions>` : nothing}
    ${park}
  </row>`;
}

// Message: straight to the coding agent (POST /runs/{id}/message; interrupt: its turn is stopped first)
function messageScreen(s) {
  const app = ctx.app;
  const words = messageWords({ name: s.name, parent: s.parent, state: { key: s.key } });
  const send = (interrupt) => async () => {
    const text = String(s.text || '').trim();
    s.err = '';
    if (!text) { s.err = 'Write the message first.'; return ctx.paint(); }
    s.busy = true;
    ctx.paint();
    try {
      await app.harness.steer(s.id, text, { interrupt });
      s.busy = false;
      if (top() === s) ui.stack.pop();
      const b = top();
      if (b && b.kind === 'hboard') { b.note = words.sent(interrupt); b.err = ''; }
    } catch (e) { s.busy = false; s.err = (e && e.message) || String(e); }
    ctx.paint();
  };
  return html`<screen title=${`Message ${s.name}`} subtitle=${`#${s.id}`} style="form">
    <toolbar>
      <button icon="send" role="primary" ?busy=${!!s.busy} @tap=${send(false)}>Send</button>
    </toolbar>
    ${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}
    <section>
      <field kind="multiline" placeholder=${words.placeholder} value=${s.text || ''} @input=${(e) => { s.text = e.value; }}/>
    </section>
    ${s.key === 'working' ? html`<section><button icon="bolt" ?disabled=${!!s.busy} @tap=${send(true)}>Interrupt and send</button></section>` : nothing}
  </screen>`;
}
