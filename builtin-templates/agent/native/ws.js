// native/ws.js — a person's workspace agent in the xbin app (API.md
// §Workspace mode → the native view; D233): what native.js loads in place
// of the template's own view when the backend says it is a workspace agent.
// It draws the SAME model the web page does (ws/store.js: the sessions, the
// scope, the cards, the notebook, the banners, what the composer takes; the
// run's rows through model/session.js and model/fold.js) with the app's
// platform controls:
//
//   the session in view — its name in the bar, Sessions and ⋯ beside it
//   ├─ the connection line (what it is connected to, the model): the scope panel
//   ├─ what stops it: paused, a used-up quota, turned off, xbin updating, no connection
//   ├─ the conversation, the agent's cards set where it made them (native/ws-chat.js)
//   └─ the composer: the context chip, quick replies, the hint
//   pushed: the notebook, one tool call in full
//   sheets: Sessions, the scope panel, "What can it do?", the tile agents at
//           work (native/ws-panels.js)
//
// Level with the web page (D324): the turns a compaction summarised stay in
// the conversation, quieter (`muted`, where the app draws it — the store's
// `summarised`), the compaction's line says what that means and folds the
// summary; the live marks on the cards (D313); the bar's control for the
// session's tile agents, what waits first; xbin's own slash commands in the
// composer (D316, native/ws-commands.js); and the "opened" signal: when the
// app shows the view again, the backend is told as a pick tells it (D317).
// While the agent starts, native.js draws native/ws-start.js — this view's
// own screen, with a message box — and this view takes over in one paint
// once it can draw the session (what was typed is its draft).
//
// It grants nothing. A request, a tile agent's start and an admin change
// set are the app's own to draw and to decide (the `request` node; the
// app's sheets); this view asks the app's chrome by id — xbin.native.agent,
// with the messages of ws/dock.js, the web page's own — and takes from it
// what it was opened about (the context chip). Pausing shows; Resume is the
// app's, where the composer was.
//
// Addresses (the fragment the app opens the view with, or navigates to):
//   #s=<session id>     that session in view
//   #c=<session id>     the same, a notification's (xbin/agent#c=<id>, D347): the
//                       first one shown when the view opens on it, the list read
//                       again when it began since, the switcher saying it is gone
//   #about=<tile path>  the composer's context chip (as xbin:agent-context {tile})
//   #screen=<name>      …about a screen
//   #scope · #models    the scope panel, or its models
//   #sessions · #notebook · #can
import { html, render, nothing, native } from '/vendor/xb-native.js';
import { createStore } from '../ws/store.js';
import * as dock from '../ws/dock.js';
import { W, chipWords, short, agentsSaid, contextChip } from '../ws/words.js';
import { ui, ctx, fail, nextFrame } from './ui.js';
import { chatDrawn } from './win.js';
import * as chat from './ws-chat.js';
import * as panels from './ws-panels.js';
import * as cmds from './ws-commands.js';
import * as start from './ws-start.js';
import { wsFlowScreens } from './flow.js'; // a workflow's agents (D411), pushed likewise
import { wsWhyScreens } from './why.js'; // an agent message's Why? (D356), pushed over the conversation

const { has } = chat;

// chrome(msg): ask the app's own chrome (an approval or a change set by id, a tile agent's session, one of its
// panels). An app that doesn't show this tile as an agent has none: say so.
async function chrome(msg) {
  if (!msg) return false;
  if (!has('agent')) { fail(W.needsApp); return false; }
  try { return !!(await agentApi().agent(msg)); } catch (e) { fail(e); return false; }
}
// xbin.native as the runtime merged it into the page's xbin (the whole API), else the template layer's own export
const agentApi = () => { const n = globalThis.xbin?.native; return n && typeof n.agent === 'function' ? n : native; };

// --- painting ------------------------------------------------------------------

// held: the starting screen (native/ws-start.js) is on screen until the view can draw the session — nothing of the view
// is drawn before, so the app gets one change, the message box kept
let held = start.active();
let queued = false;
function paint() {
  if (queued || held) return;
  queued = true;
  nextFrame(() => { queued = false; draw(); });
}

// summarised (D322): the turns a compaction summarised stay readable, drawn quieter — where the app draws `muted`
// (vocabulary D324); an older app gets today's view, which shows them not
const store = createStore({ paint, post: chrome, frame: nextFrame, summarised: chat.MUTED(), hooks: { reset: () => { ui.win = null; ui.stack = []; } } });
// what the shared rows read of their host (native/blocks.js, native/win.js)
ctx.app = { session: store.session, get sel() { return store.S.sel; } };
ctx.paint = paint;
chat.bind(store);
panels.bind(store);

let screens = [];
let meta = '';
function draw() {
  // the last tile agent stopped: its sheet goes with the bar's control (as the web's pop-over does)
  if (store.S.pop === 'agents' && !store.activeAgents().list.length) store.S.pop = '';
  screens = [{ key: 'main', tpl: mainScreen }, ...panels.notebookScreens(), ...panels.callScreens(), ...wsFlowScreens(), ...wsWhyScreens()];
  render(start.frame(screens, pop, html`${panels.sessionsSheet()}${panels.scopeSheet()}${panels.whatCanSheet()}${panels.agentsSheet()}`));
  // the tile's name and how many things wait for the person, for the app's own button
  const n = store.needs();
  const m = JSON.stringify({ title: W.title, badge: n ? String(n) : null });
  if (m !== meta) { meta = m; try { native.meta(JSON.parse(m)); } catch { /* no app */ } }
  tellRun();
  chatDrawn();
}

// the conversation on screen, told to the app's chrome when it moves (D355: xbin:agent-waits' run — its shield's
// Diagnose context opens this agent's own page in debug mode on it); the app reads nothing else of the message. One
// the app refused or didn't show (false: its chrome wasn't ready, or it didn't know yet whose agent this is) is told
// again a second later, at most TELL_TRIES times — an app that doesn't know the message refuses it each time, which
// changes nothing here
const TELL_TRIES = 20;
let toldRun, tellFails = 0, tellTimer = null;
function tellRun() {
  const v = store.session.current();
  const run = v && v.run ? Number(v.run.id) || null : null;
  if (run === toldRun || tellTimer || !has('agent')) return; // (a retry pending: it tells the run on screen then)
  toldRun = run;
  const again = () => {
    if (toldRun !== run) return;
    toldRun = undefined;
    if (++tellFails < TELL_TRIES && !tellTimer) tellTimer = setTimeout(() => { tellTimer = null; tellRun(); }, 1000);
  };
  try {
    Promise.resolve(agentApi().agent(dock.waitsMessage({ run }))).then((shown) => { if (shown === false) again(); else tellFails = 0; }, again);
  } catch { /* an app from before the agent bridge */ }
}
// the screen appeared in a container of the app's (a runtime the app kept warm is shown again in a new sheet, whose
// chrome knows nothing yet): told again
function retell() {
  if (tellTimer) { clearTimeout(tellTimer); tellTimer = null; }
  toldRun = undefined; tellFails = 0;
  tellRun();
}

// pop: the person went back to `depth` screens; the ones above leave, top first
function pop(e) {
  const depth = Math.max(1, Math.min(screens.length, Number(e.depth) || 1));
  for (const s of screens.slice(depth).reverse()) s.back?.();
  paint();
}

// --- the session in view --------------------------------------------------------

const TONE = { bad: 'danger', warn: 'warn', info: 'info', ok: 'ok' };

function mainScreen() {
  const S = store.S;
  const s = store.current();
  const name = s ? s.name || (s.main ? 'Main' : 'New session') : W.title;
  const { tpl, pill } = chat.transcriptTpl(); // first: it places the cards the composer's replies come from
  const composer = chat.composerTpl(pill);
  const ask = (view) => () => chrome(dock.openView(view));
  const open = (name2) => () => { S.pop = name2; paint(); };
  const ag = store.activeAgents();
  // the session's tile agents at work, in the bar whatever the scroll (D313): what waits first, then what works;
  // nothing when none is active. It opens their sheet. Words, no glyph: a bar draws a button with an icon as the icon
  // alone, and the words are what the control says
  const agents = ag.needs || ag.working
    ? html`<button role=${ag.needs ? 'primary' : nothing} @tap=${open('agents')}>${agentsSaid(ag)}</button>` : nothing;
  // (the screen's slots are native/ws-start.js shell's: the starting screen draws the same, and the message box keeps its key)
  return start.shell({
    title: name,
    appear: retell,
    toolbar: html`<toolbar>
      ${s && !has('connection') ? (({ summary, net }) => html`<badge>${summary}</badge>${(net || []).map((n) => html`<badge>${n}</badge>`)}`)(connWords(s)) : nothing}
      ${agents}
      <button icon="list" @tap=${open('sessions')}>Sessions</button>
      <menu icon="ellipsis" label="More">
        <button icon="list" @tap=${open('sessions')}>Sessions</button>
        <button icon="plus" @tap=${() => store.sessions.create()}>New session…</button>
        <button icon="filter" @tap=${() => store.openScope({})}>Scope…</button>
        <button icon="doc" @tap=${() => store.openNotebook()}>Notebook</button>
        <button icon="question" @tap=${() => store.showWhatCan()}>${W.whatCanItDo}</button>
        <divider/>
        <button icon="bell" @tap=${ask('needs')}>${W.needsYou}</button>
        <button icon="shield" @tap=${ask('approvals')}>Approvals</button>
        <button icon="clock" @tap=${ask('activity')}>What my agent did</button>
      </menu>
    </toolbar>`,
    connection: s && has('connection') ? connectionTpl(s) : nothing,
    top: [...store.banners().filter(appSays), ...switchBanner()].map(bannerTpl),
    err: S.err ? html`<notice tone="danger" text=${S.err}/><button @tap=${() => { S.err = ''; store.boot(); }}>Try again</button>` : nothing,
    note: ui.err ? html`<notice tone="danger" text=${ui.err}/>` : nothing,
    body: tpl,
    after: S.sendErr ? html`<notice tone="warn" text=${S.sendErr}/>` : nothing,
    composer,
  });
}

// connWords: the chip's segments in xbind's own numbers (ws/words.js chipWords): summary, what is connected as one
// sentence (xbind's own, or its parts with a comma), and net, the tools that reach out (web, MCP) — each a fact of its own
function connWords(s) {
  const w = chipWords(store.counts(), s.model, chat.compact(), store.isPrivate(), s.reach);
  return { ...w, summary: w.summary || [w.conn, w.not].filter(Boolean).join(', ') };
}
// the connection line: a tap opens the scope panel, its model part the models; the web and MCP tools, when on,
// ride the connected part ("14 tiles in 3 orgs, web"); the context — tokens in use of the budget (D332) — leads the
// model's part ("31k of 984k, flash": where the app runs out of room it is the model's name that is cut, as on the
// web), and the label says it whole
function connectionTpl(s) {
  const w = connWords(s);
  const ctx = contextChip(store.budget());
  const model = short(s.model);
  return html`<connection connected=${[w.conn, ...w.net].filter(Boolean).join(', ')} not=${w.not || nothing} model=${model ? (ctx ? `${ctx.text}, ${model}` : model) : nothing} ?private=${store.isPrivate()}
    label=${ctx ? `${w.label} ${ctx.title}` : w.label} @tap=${() => store.openScope({})} @model=${() => store.openScope({ models: true })}/>`;
}

// what the app's own chrome says itself, in one place: paused is its bar under the composer, with Resume (a grant,
// never this view's) — the same words in a banner here too said it twice, and a banner pinned above the conversation
// covered what it scrolled over
const appSays = (b) => b.key !== 'paused';

// a state of the page: its words, and what to do about it — one button, or a held session's ways forward, a row of
// them under the notice (a notice has no children) — never Resume: that is the app's
function bannerTpl(b) {
  const acts = [...(b.button ? [b.button] : []), ...(b.buttons || [])];
  const btn = (x, i) => html`<button role=${acts.length > 1 && i === 0 ? 'primary' : 'plain'} @tap=${() => x.act()}>${x.label}</button>`;
  return html`<notice tone=${TONE[b.tone] || 'info'} title=${b.bold} text=${[b.text, b.more].filter(Boolean).join(' ') || nothing}/>
    ${acts.length > 1 ? html`<stack axis="h" wrap>${acts.map(btn)}</stack>` : acts.length ? btn(acts[0], 0) : nothing}`;
}

// the agent's switch where no banner of the store's says it (xbind's `off` on the empty state: no agent given, the
// agent held on this xbin, no sandboxes) once the conversation has rows — an empty one says it in its empty state
function switchBanner() {
  const e = store.S.empty;
  const off = e && e.off;
  if (!off || !W.offTitle[off] || !store.session.current() || !store.session.shown().blocks.length) return [];
  return [{ key: 'switch', tone: 'warn', bold: W.offTitle[off], text: e.line || W.offWhy[off] }];
}

// --- what the app says, and where it opens the view ------------------------------------

// the app's chrome: what the view was opened about (xbin:agent-context), read as the web page reads it — and, beside
// its docked approval, the person's "Or tell your agent what to do instead…" (xbin:agent-docked {instead}, D335: the
// next message takes the place of what waits; the app put the caret in the message box) or that it showed the approval
// again (any other xbin:agent-docked: disarmed)
try {
  native.on('agent', (m) => {
    const c = dock.contextOf(m);
    if (c) { store.onContext(c); return; }
    const v = dock.conversationOf(m); // a notification's conversation (xbin:agent-conversation, D347)
    if (v != null) { store.showConversation(v); return; }
    const d = dock.dockedOf(m);
    if (d) store.onInstead(d);
  });
} catch { /* a runtime from before the agent bridge */ }
try { native.on('width', () => paint()); } catch { /* a runtime from before width */ }

// The "opened" signal (D317): the app keeps this view's runtime while its container is closed, and shows it again when
// the person opens the agent — a visibility change (hidden while away). Each time it is shown again the backend hears it
// as a pick says it (store.opened: PUT /ws/prefs {lastSession}), once per opening: a session that rested past its mark
// is summarised before they type, and its line reads as on the web. (The first opening is the boot's own select.)
// (the runtime document's visibility — set by the app, xbn.visibility, tree.md — is the one thing of the DOM read here)
let away = false;
const doc = globalThis.document;
doc?.addEventListener?.('visibilitychange', () => {
  if (doc.visibilityState === 'hidden') { away = true; return; }
  if (!away || held || store.S.sel == null) return;
  away = false;
  store.opened();
});

// convOf(hash): the conversation a notification's address names (c=<id>, the push link's own fragment: D347), or null
const convOf = (hash) => dock.conversationOf({ type: dock.MSG.conversation, id: new URLSearchParams(String(hash || '').replace(/^#/, '')).get('c') });

// link: an address of the view (the header lists them)
async function link(hash) {
  const q = new URLSearchParams(String(hash || '').replace(/^#/, ''));
  const S = store.S;
  if (q.has('s')) { const id = Number(q.get('s')); if (S.sessions.some((x) => x.id === id) && id !== S.sel) await store.select(id); }
  const conv = convOf(hash);
  if (conv != null) await store.showConversation(conv); // (read again when the list doesn't hold it; said when it is gone)
  if (q.has('about')) { const c = dock.contextOf({ type: dock.MSG.context, tile: q.get('about') }); if (c) store.onContext(c); }
  if (q.has('screen')) { const c = dock.contextOf({ type: dock.MSG.context, screen: q.get('screen') }); if (c) store.onContext(c); }
  if (q.has('scope')) await store.openScope({});
  if (q.has('models')) await store.openScope({ models: true });
  if (q.has('sessions')) { S.pop = 'sessions'; paint(); }
  if (q.has('notebook')) await store.openNotebook();
  if (q.has('can')) store.showWhatCan();
}

// --- start --------------------------------------------------------------------------------

// what the starting screen holds when the view takes over: the text typed meanwhile is the first session's draft
// (store.select moves a draft written with no session in view to it)
function takeOver() {
  if (!held) return;
  const text = start.handOver();
  if (text && !store.S.drafts.get(store.S.sel)) store.S.drafts.set(store.S.sel, text);
  held = false;
  draw();
}

cmds.bind(store, paint);
paint();
store.wire();
{ const c0 = convOf(globalThis.location?.hash); if (c0 != null) store.showConversation(c0); } // opened on one: boot shows it first
store.boot()
  .catch((e) => { if (!store.S.err) store.S.err = String((e && e.message) || e || 'Your agent could not start.'); })
  .then(takeOver)
  .then(() => link(globalThis.location?.hash || ''))
  .then(paint, fail);
globalThis.addEventListener?.('hashchange', () => { link(globalThis.location.hash).catch(fail); });

/** testApi: what the tests read (never private state they would have to know). */
export const testApi = () => ({ held, sel: store.S.sel, pop: store.S.pop, away, agents: store.activeAgents().list.map((x) => x.a.id), instead: store.insteadIds() });

export { store as app };
