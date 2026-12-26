// native/main.js — the agent tile's native view: what the xbin app draws with
// platform UI instead of the web page (API.md "The frontend"); native.js
// loads it for every instance that isn't a person's workspace agent (whose
// view is native/ws.js). It
// renders the SAME model the web view drives (model/: the Session and its
// blocks, the conversation list, the Automations page, rules, actions, the
// router), as four places, each with a navigation stack (D190, D424):
//
//   Chats (the conversation list), Projects, Automations, Agents — a phone's
//   │   bar of tabs, a wide screen's chips atop its first column
//   │   (native/places.js); an app from before them has the list alone, the
//   │   rest in the ⋯ of its bar
//   └─ pushed: a conversation (a subagent's over its parent: back goes up),
//      the new chat screen, the Automations screens, Projects (a project's
//      board, a task's conversation over it), and tools over any of them:
//      its memory, its files (+ editor), the workflow tree, one tool call in
//      full, the render preview, the coding sandboxes, the Coding agents
//      board…
//   + the sheets: the settings (their own stack: native/settings.js), new
//     chat with options, rename, share, a person's partition forms
//     (native/homes.js)
//
// What is pushed covers the bar of tabs, so a conversation has the whole
// screen. On an iPad or a Duo the place and its stack sit side by side
// (layout()) — a render preview and its conversation half each instead
// (split rev 3, D208).
//
// The stack is this view's own (native/nav.js: route entries in ui.stack,
// saved for a restarted runtime); the model keeps one selection, as for the
// web, and follows the top entry. Back returns where you came from.
//
// The web's features and this view's are held level by model/features.js
// (native-features.js says what this view implements; the parity test is
// hack/agent-template-features.test.mjs). A UX change lands in the model and
// in both views in the same change.
//
// Streaming uses GET /stream?deltas=1 and the open conversation is read in
// pages (API.md); images come as sized thumbnails the app loads itself.
import { html, render, nothing, native } from '/vendor/xb-native.js';
import { createApp } from '../model/app.js';
import { VIEW_PAGE } from '../model/session.js';
import { RELAY } from '../model/sandboxes.js';
import { ui, ctx, fail, nextFrame } from './ui.js';
import { chatRouteScreen, chatDrawn } from './chat.js';
import { newScreen, newChatSheet, optionsSheet, wireNext } from './home.js';
import { listScreen, renameSheet, paintKept, keepList } from './convs.js';
import { readDrafts, keepDrafts } from './drafts.js';
import { shareSheet } from './share.js';
import { sandboxAskSheet } from './sandboxes.js';
import { hostedWarnSheet } from './hosted.js';
import { partitionSheets } from './homes.js';
import { toolScreen, openRender, openLive } from './tools.js';
import { seenWrites } from './files.js'; // the agent wrote a file: what shows it is read again
import { treeDirty } from './runs.js';
import { settingsAt, closeSettings, settle, unsaved, leaveUnsaved } from './settings.js';
import { autoScreens, autoSheet } from './auto.js';
import * as nav from './nav.js';
import { screensTpl } from './screens.js';
import { places, keptPlaces } from './places.js';
import { wideNow, modern } from './caps.js';
import './harness-all.js'; // the coding harnesses' modules (their hooks on ctx.ext, native/ext.js)
import './project-all.js'; // Projects' modules (native/project-all.js)

const visible = () => (globalThis.document?.visibilityState ?? 'visible') === 'visible';

// route keeps the address of where you are: in the runtime document's hash
// when it may change it, and in the app's saved state with the stack (a
// restarted runtime comes back to the same screens: native/nav.js saved()).
let hash = '';
let savedKey = '';
function route(h) {
  hash = h;
  try { globalThis.history?.replaceState?.(null, '', h ? '#' + h : globalThis.location.pathname + globalThis.location.search); } catch { /* sandboxed */ }
  save();
}
function save() {
  // cols: the list hidden beside the open place (an iPad's sidebar) stays so
  const st = { hash, nav: nav.saved(), ...nav.savedPlace(), ...keptPlaces(), ...(ui.cols === 'detail' ? { cols: 'detail' } : {}) };
  const key = JSON.stringify(st);
  if (key === savedKey) return;
  savedKey = key;
  try { native.saveState(st); } catch { /* no app */ }
}

const app = createApp({ deltas: true, ...VIEW_PAGE, counts: modern(), route, visible, frame: nextFrame });
ctx.app = app;
app.sbx.tty = RELAY; // terminals through the tile's own relay (native/terminal.js: the app's terminal dials only the tile's routes)

// --- painting ------------------------------------------------------------------

let queued = false;
let begun = false; // it is known where to start: until then nothing is drawn, and so nothing saved over what was
function paint() {
  if (queued || !begun) return;
  queued = true;
  // the model follows the stack first (native/nav.js), then the screens are drawn
  nextFrame(() => { queued = false; nav.follow(); draw(); });
}
ctx.paint = paint;
ctx.typed = keepDrafts;

let screens = [];
let meta = '';
function draw() {
  syncPreview();
  // the place's first screen, then each entry of its stack as its screen(s)
  const at = settingsAt();
  const [list, ...own] = firstOf();
  const stack = [...own, ...(at < 0 ? ui.stack : ui.stack.slice(0, at)).flatMap(screensOf)];
  screens = [list, ...stack];
  render(html`${layout(list, stack)}${at < 0 ? nothing : settingsSheet(ui.stack.slice(at))}
    ${newChatSheet()}${optionsSheet()}${renameSheet()}${shareSheet()}${sandboxAskSheet()}${hostedWarnSheet()}${partitionSheets()}${autoSheet()}`);
  // the tile's title and badge in the app's navigator and switcher — the open
  // conversation's on a phone; beside the split (an iPad) the tile's own, as
  // the detail column already names the conversation (D190)
  const v = app.session.current();
  const m = { title: v && !nav.wide() ? app.rules.topBar(v).title : app.HOME.title, badge: app.needs.length ? String(app.needs.length) : null };
  const key = JSON.stringify(m);
  if (key !== meta) { meta = key; try { native.meta(m); } catch { /* no app */ } }
  save();
  chatDrawn();
  seenWrites();
  ctx.ext.drawn(); // the seams' modules see what is on top now (native/ext.js)
}

// settingsSheet: the settings and what was pushed over them (native/settings.js), in a sheet over the page: it stays
// where it was, and is there again when the sheet goes (D413).
function settingsSheet(entries) {
  const sets = entries.flatMap(screensOf);
  return html`<sheet open title="Settings" ?hold=${unsaved()} @attempt=${leaveUnsaved} @dismiss=${closeSettings}>
    <nav @pop=${(e) => { settle(); sets.slice(Math.max(1, Number(e.depth) || 1)).reverse().forEach((x) => x.leave?.()); paint(); }}>${screensTpl(sets)}</nav>
  </sheet>`;
}

// firstOf: the place in front's first screen — the list, the projects, the Agents board, or the Automations page with
// what the model has open on it (an automation, a form).
function firstOf() {
  const r = nav.root();
  if (!r) return [{ key: 'list', tpl: listScreen }];
  if (r.kind === 'auto') return autoScreens();
  return [{ key: `first:${r.kind}`, entry: r, tpl: () => toolScreen(r) }];
}

// tabs: a phone's root (D424): the places as a bar of tabs, a nav in the one in front — what is pushed covers the bar.
function tabs(list, stack) {
  return html`<tabs style="bar" selected=${ui.tab} @change=${(e) => nav.go(String(e.key))}>
    ${places().map((p) => html`<tab key=${p.key} title=${p.title} icon=${p.icon} badge=${p.badge || nothing}>
      ${p.key === ui.tab ? html`<nav @pop=${pop}>${screensTpl([list, ...stack])}</nav>` : nothing}
    </tab>`)}
  </tabs>`;
}

// idle: a wide screen's second column while its place has nothing open: the new chat screen, or nothing chosen.
const NONE = { projects: ['folder', 'No project open'], auto: ['clock', 'No automation open'], agents: ['terminal', 'No agent open'] };
function idle() {
  const [icon, title] = NONE[ui.tab] || [];
  if (!title) return { key: 'home', tpl: () => newScreen() };
  return { key: `none:${ui.tab}`, tpl: () => html`<screen style="scroll"><empty icon=${icon} title=${title}/></screen>` };
}

// layout: how the screens are drawn: a phone's places as tabs (tabs()), else
// a split. Where the app has the collapsing split
// of vocabulary rev 2 (D189; nav.rev2('split')), the list is its primary
// column and the stack a nav in its detail one (D190 B3): side by side on an
// iPad or a Duo — the list beside the open conversation and what is pushed
// over it, the new chat screen in the detail column while nothing is open
// (the web's home pane) — and on a phone the split collapses to the list
// with the stack pushed over it, as before. From an app of rev 1, anywhere:
// one nav of the list, then the stack.
//
// A render preview on top of a conversation on a wide screen, from an app
// with split rev 3 (D208, #41): the preview and its conversation share the
// screen, half each (`halves`; an open Duo puts one each side of the hinge) —
// the conversation, live, where the list was, the report beside it with a
// Close; the list and what was pushed between them come back when it closes.
// The bar's sidebar button hides the conversation for a wider report. On a
// phone the preview stays pushed over the conversation, a full-screen reader.
function layout(list, stack) {
  if (nav.tabbed() && !(wideNow() && nav.rev2('split'))) return tabs(list, stack);
  if (!nav.rev2('split')) return html`<nav @pop=${pop}>${screensTpl([list, ...stack])}</nav>`;
  const h = halves(stack);
  if (h) {
    return html`<split halves detail=${true} columns=${ui.docCols || 'all'} @close=${h.close}
        @columns=${(e) => { ui.docCols = e.value; paint(); }}>
      ${h.chat.tpl()}
      ${toolScreen(h.doc.entry, { close: h.close })}
    </split>`;
  }
  ui.docCols = '';
  const detail = stack.length ? stack : [idle()];
  // the context debugger on top (native/debug.js) has the whole width: a desktop-sized tool, never squeezed beside
  // the list (D355); the person's own choice of columns comes back when it goes
  const top = ui.stack[ui.stack.length - 1];
  const cols = top && top.kind === 'trace' ? 'detail' : ui.cols;
  // the list asked for while the debugger has the whole width (an iPad's sidebar button): the debugger goes — the way
  // back from it where it was opened from the list, with no screen under it to go Back to (Diagnose test05, iPad)
  return html`<split detail=${stack.length > 0} columns=${cols} @close=${() => pop({ depth: 1 })}
      @columns=${(e) => {
        if (top && top.kind === 'trace' && e.value !== 'detail') { ui.cols = e.value; pop({ depth: ui.stack.length }); return; }
        ui.cols = e.value; paint();
      }}>
    ${list.tpl()}
    <nav @pop=${(e) => pop({ depth: (Number(e.depth) || 1) + 1 })}>${screensTpl(detail)}</nav>
  </split>`;
}

// halves: the render preview on top and the conversation under it, when they
// share a wide screen (layout()); close takes the preview off as Back does —
// closed, it stays closed.
function halves(stack) {
  try { if (native.width !== 'regular' || !native.supports?.('split', 3)) return null; } catch { return null; }
  const doc = stack[stack.length - 1];
  if (!doc || !doc.entry || doc.entry.kind !== 'render') return null;
  let chat = null;
  for (let i = stack.length - 2; i >= 0 && !chat; i--) if (stack[i].entry && stack[i].entry.kind === 'chat') chat = stack[i];
  if (!chat) return null;
  return { chat, doc, close: () => { prevDismissed = prevSeen; doc.leave(); paint(); } };
}

// screensOf: a stack entry's screen — the Automations page is up to three
// (the page, one automation, a form: the model's AutoPage holds which).
// leave: the entry goes off the stack, with what was pushed over it.
let seq = 0;
function screensOf(s) {
  if (!s.id) s.id = ++seq;
  const leave = () => { s.flush?.(); const i = ui.stack.indexOf(s); if (i >= 0) nav.cut(i); }; // flush: what was being typed
  switch (s.kind) {
    case 'chat': return [{ key: `chat:${s.id}`, entry: s, tpl: () => chatRouteScreen(s), leave }];
    case 'new': return [{ key: `new:${s.id}`, entry: s, tpl: () => newScreen(s), leave }];
    case 'auto': return autoScreens().map((x, i) => (i ? x : { ...x, entry: s, leave }));
  }
  return [{ key: `tool:${s.id}`, entry: s, tpl: () => toolScreen(s), leave }];
}

// pop: the person went back to `depth` screens; the screens above leave
// (their entries go off the stack; a dismissed render preview stays closed)
// and the new top one says where it is (an automation's form closes). The
// model follows the stack before the next draw (nav.follow).
function pop(e) {
  const list = screens;
  const depth = Math.max(1, Math.min(list.length, Number(e.depth) || 1));
  for (const s of list.slice(depth).reverse()) {
    if (s.entry && s.entry.kind === 'render') prevDismissed = prevSeen;
    s.leave?.();
  }
  list[depth - 1].back?.();
  paint();
}

app.on('*', () => paint());
app.on('list', keepList);
app.on('needs', keepList);
wireNext(app);
app.on('error', (e) => { if (!nav.quietly()) fail(e); }); // a restored stack's gone conversation just leaves it
// What the model does on its own reaches the stack: a conversation opened
// anywhere is pushed, one deleted or revoked leaves it (native/nav.js).
nav.wire(app);
app.on('home', () => { prevSeen = null; prevDismissed = 0; });
// An open workflow tree follows the runs it shows.
app.on('change', () => { for (const s of ui.stack) if (s.kind === 'tree' && s.tree) treeDirty(s); });

// --- the render preview follows the run's newest render ------------------------------

let prevSeen = null;     // the newest render step seen in this run
let prevDismissed = 0;   // the render step the person closed
let prevRun = null;
function syncPreview() {
  const v = app.session.current();
  if (!v) return;
  if (prevRun !== v.run.id) { prevRun = v.run.id; prevSeen = null; }
  const rs = (v.steps || []).filter((s) => s.kind === 'render' || s.kind === 'live');
  const last = rs[rs.length - 1];
  if (!last) { prevSeen = null; return; }
  let det = last.detail;
  try { if (typeof det === 'string') det = JSON.parse(det); } catch { return; }
  const at = last.seq ?? last.id;
  const first = prevSeen === null;
  // landing on an old finished run does not pop it open; one that arrives while you look does
  const fresh = first ? Date.now() / 1000 - last.created < 60 : at > prevSeen;
  prevSeen = at;
  if (!fresh || prevDismissed === at || !visible()) return;
  const p = nav.place();
  if (!p || p.kind !== 'chat' || p.run !== v.run.id) return;      // the conversation is not on top
  const over = nav.abovePlace();
  const r = over.find((x) => x.kind === 'render' || x.kind === 'live');
  if (over.length && over[over.length - 1] !== r) return;         // don't yank an open screen away
  if (r && !r.live) return;                                       // the person pinned an older one
  if (last.kind === 'live') return openLive(v.run.id, det, true); // preview_port (D135)
  openRender(v.run.id, det.path, det.version, true, det.links);
}

// --- start --------------------------------------------------------------------------------

// What was here the last time first — the list, what was typed — from the app's store, which answers in a moment; a store
// that doesn't holds nothing up (the grey rows then stand for the list).
// Where one was is read before it: a view that drew the kept list first saved that place over the one it was to come
// back to, now and then (2026-12-26).
const st = native.state && typeof native.state === 'object' ? native.state : {};
await Promise.race([Promise.all([paintKept(), readDrafts()]), new Promise((ok) => { setTimeout(ok, 80); })]);
begun = true;
paint();
app.start();
// Where to start: the address the app opened (#c=<id>, #auto[=kind:id],
// #proj[=<id>], #join=<token> — model/router.js) builds the stack; else the
// stack the runtime had last; else its address (saved before the stack was).
if (st.cols === 'detail') ui.cols = 'detail'; // the sidebar the person hid stays hidden
const opened = globalThis.location?.hash || '';
if (opened.length > 1) nav.link(opened).catch(fail);
else if (!nav.restore(st.nav, st)) nav.link(st.hash ? '#' + st.hash : '').catch(fail);
// the screen's width class changed (an iPad's Split View, xbin.native.width): the bars lay out again
try { native.on('width', () => paint()); } catch { /* a runtime from before width */ }
// a deep link while the runtime runs (the app's xbn.navigate fires hashchange)
globalThis.addEventListener?.('hashchange', () => { nav.link(globalThis.location.hash).catch(fail); });

export { app };
