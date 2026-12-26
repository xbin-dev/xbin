// native/nav.js — where the person is in the native view (D190): a place
// (native/places.js: Chats, Projects, Automations, Agents — ui.tab, D424)
// and a stack of route entries over its first screen, each place with its
// own. An app from before the four places has one, the conversation list. The
// model (model/app.js) keeps one selection for both views — the open
// conversation (app.sel) or a page (app.page) — so the history is this
// layer's: ui.stack holds every entry, and the model follows the top one.
//
//   ui.stack = [{kind: 'project', pid: 7}, {kind: 'chat', run: 102}, {kind: 'files', run: 102}]
//     → the list ‹ Web ‹ task 2's conversation ‹ its files; app.sel = 102
//
// Entries are plain objects {kind, …} (what a screen loaded lives on its
// entry). The kinds that say where the model is — PLACES — are a
// conversation ({kind: 'chat', run}), the new chat screen ('new'), the
// Automations page ('auto') and Projects ('projects', 'project' and
// 'project-team' {pid}); every other kind is a tool screen pushed over
// whatever place is under it (memory, files, settings, the Coding agents
// board, …: native/tools.js and the seams' screens). With no place on the
// stack the list is the place: the model is home.
//
// A place's own first screen is an entry too (root(): the projects' list, the
// Automations page, the Agents board; the chats' is none — the model is home),
// under ui.stack and never in it. So "the list ‹" above reads "the place's
// first screen ‹": #proj=7 is Projects ‹ Web.
//
// How it moves:
//   push(entry)     (native/ui.js) a screen on top — a place among them is
//                   followed by the model at the next paint (follow())
//   open(entry)     a place: back to it when it is already on the stack,
//                   else pushed; a conversation replaces the new chat screen
//                   it was started from
//   the model       app.select() from anywhere (a row, a card, a board, a
//                   started chat) pushes the conversation (wire(): the
//                   'select' event); app.home() on its own (the conversation
//                   was deleted, revoked, could not be read) takes it off
//   pop             the nav's back (native/main.js) cuts the stack; the model
//                   follows the new top
//   go(key)         a place comes in front, its stack as it was left
//   link(address)   a deep link (#c=, #auto, #proj, #join=, and the card's
//                   #new and #list) picks its place and builds its stack
//                   afresh: #c=42 is Chats ‹ chat 42 (its parents under a
//                   subagent once its view says them)
//   saved()/restore a restarted runtime comes back to the same place and
//                   stack (xbin.native.saveState: {hash, nav, tab, at})
//
// How it is drawn is native/main.js's (layout()): a phone has the places as
// a bar of tabs, a nav in the one in front (what is pushed covers the bar); a
// wide screen a split, the place's first screen beside its stack, the places
// as chips atop it; an older app the list as its root (rev2('split'): a
// split that collapses; before that one `nav`). The model here is the same
// for all.
import { native } from '/vendor/xb-native.js';
import { ui, ctx } from './ui.js';
import * as router from '../model/router.js';
import { PLACES as TABS, placeOf } from '../model/places.js';
import { modern } from './caps.js';

export const PLACES = new Set(['chat', 'new', 'auto', 'projects', 'project', 'project-team']);
const PROJECT = new Set(['project', 'project-team']);

// rev2: the app renders `name` at vocabulary revision 2 (D189) — the gate
// for what the layout uses of it (the split on wide screens, anchors…). An
// app of rev 1 gets today's phone stack everywhere.
export function rev2(name) {
  try { return !!native.supports?.(name, 2); } catch { return false; }
}

// rev3: the same for revision 3 (a row's line limits, D350).
export function rev3(name) {
  try { return !!native.supports?.(name, 3); } catch { return false; }
}

// compact: the screen is a phone's narrow width (xbin.native.width, told by
// an app of rev 2): a bar keeps two items — New chat and ⋯ on the list, ⋯ and
// one action in a conversation — so its title shows; the pickers and the
// seams' items fold into ⋯ (native/pick.js). An app that doesn't say: the bar
// as on a wide screen.
export function compact() {
  try { return native.width === 'compact' && rev2('menu'); } catch { return false; }
}

// wide: a regular-width screen where the list sits beside the open place
// (an iPad's split): the app's own bar names the tile, the detail column the
// conversation.
export function wide() {
  try { return native.width === 'regular' && rev2('split'); } catch { return false; }
}

// --- the places at the root ------------------------------------------------------------

// roots: each place's own first screen as an entry — one object for good, as what a screen loaded lives on it.
const roots = Object.fromEntries(TABS.map((t) => [t.key, t.root ? { ...t.root, first: true } : null]));

/** root(): the entry of the first screen in front (null: the conversation list). */
export const root = () => roots[ui.tab] || null;

/** tabbed(): the root is four places (an older app has the list alone, and its ⋯). */
export const tabbed = modern;

/** go(key): the place `key` comes in front; top: at its first screen. */
export function go(key, { top = false } = {}) {
  if (!(key in roots)) return;
  if (top) (ui.stacks[key] ||= []).length = 0;
  if (ui.tab !== key) {
    ui.tab = key;
    // a conversation this place still had open may be gone by now: that is no news (follow)
    for (const e of ui.stack) if (e.kind === 'chat') e.restored = true;
  }
  paint();
}

// same: two entries are the same place (a tool screen never is: each push
// is its own).
export function same(a, b) {
  if (!a || !b || a.kind !== b.kind && !(PROJECT.has(a.kind) && PROJECT.has(b.kind))) return false;
  if (a.kind === 'chat') return a.run === b.run;
  if (PROJECT.has(a.kind)) return a.pid === b.pid;
  return a.kind === 'new' || a.kind === 'auto' || a.kind === 'projects';
}

const lastIndex = (pred) => { for (let i = ui.stack.length - 1; i >= 0; i--) if (pred(ui.stack[i], i)) return i; return -1; };
const paint = () => ctx.paint();
// setStack: the whole stack at once (in place: modules hold ui, not the array).
const setStack = (list) => { ui.stack.splice(0, ui.stack.length, ...list); };

// cut leaves the first n entries (what was pushed over them goes).
export function cut(n) {
  if (n < ui.stack.length) ui.stack.length = Math.max(0, n);
  paint();
}

// open: a place — back to it when it is on the stack already, else pushed
// (a conversation started from the new chat screen takes that screen's place).
export function open(entry) {
  const i = lastIndex((x) => same(x, entry));
  if (i >= 0) { cut(i + 1); return ui.stack[i]; }
  // a place's first screen: this place's, or — with nothing open to come back to — its own place
  const tab = tabbed() ? placeOf(entry) : '';
  if (tab && (tab === ui.tab || !ui.stack.length)) { go(tab, { top: true }); return root(); }
  const t = ui.stack[ui.stack.length - 1];
  if (t && t.kind === 'new' && entry.kind === 'chat') ui.stack.pop();
  ui.stack.push(entry);
  paint();
  return entry;
}

// place: the entry that says where the model is (null: the list — home).
export function place() {
  const i = lastIndex((x) => PLACES.has(x.kind));
  if (i >= 0) return ui.stack[i];
  const r = root();
  return r && PLACES.has(r.kind) ? r : null;
}

// chatAt: the open conversation's entry (the topmost conversation on the stack).
export function chatAt() {
  const i = lastIndex((x) => x.kind === 'chat');
  return i < 0 ? null : ui.stack[i];
}

// abovePlace: the entries pushed over the place on top (its tool screens).
export function abovePlace() {
  const i = lastIndex((x) => PLACES.has(x.kind));
  return ui.stack.slice(i + 1);
}

// --- the model follows the stack ---------------------------------------------------------

let driving = 0; // the model's events while this layer drives it are its own echo
let quiet = 0;   // a restored conversation is being opened: a failure to read it is not shown
// quietly: the model's error is a restored stack's (native/main.js: not a notice).
export const quietly = () => quiet > 0;
function drive(fn) {
  driving++;
  try { return fn(); } finally { driving--; }
}

// follow: the model goes where the top place is — idempotent, run before each
// paint draws (native/main.js), so every way the stack moved is followed.
export function follow() {
  const app = ctx.app;
  if (!app) return;
  const p = place();
  drive(() => {
    if (!p || p.kind === 'new') {
      if (app.sel != null || app.page != null) app.home();
    } else if (p.kind === 'chat') {
      if (app.sel !== p.run) {
        // a conversation the saved stack had, deleted or revoked since: it
        // leaves the stack (the 'home' below), quietly — nobody asked for it
        const restored = p.restored;
        p.restored = false;
        if (restored) quiet++;
        app.select(p.run).catch(() => {}).finally(() => { if (restored) quiet--; });
      }
    } else if (p.kind === 'auto') {
      if (app.sel != null || app.page !== 'automations') {
        reopenAutos(app.autos.open || p.at); // the automation that was open (a restarted runtime: the saved one)
      }
    } else {
      const pid = p.kind === 'projects' ? null : p.pid;
      if (app.sel != null || app.page !== 'projects') app.openProjects(pid).catch(() => {});
      else if (app.projects.opened !== pid) app.projects.open(pid).catch(() => {});
    }
  });
}

// reopenAutos: the Automations page with what was open on it — once: from then on that is the model's to say. Gone
// since: the page, quietly (nobody asked for it now).
function reopenAutos(at) {
  const p = place();
  if (p && p.kind === 'auto') p.at = null;
  ctx.app.openAutomations(at && at.kind, at && at.id).then(() => {
    const a = ctx.app.autos;
    if (at && a.loaded && a.open && !a.item()) { a.err = ''; return a.show(null); }
  }).catch(() => {});
}

// wire: what the model does on its own reaches the stack.
export function wire(app) {
  app.on('select', (id) => {
    if (driving || id == null) return;
    const t = chatAt();
    // a conversation that never opened (it moved to your own space, or went) is replaced
    if (t && place() === t && !t.loaded && t.run !== id) ui.stack.splice(ui.stack.indexOf(t));
    const p = place();
    if (p && p.kind === 'chat' && p.run === id) return;
    open({ kind: 'chat', run: id, up: !ui.stack.length && !root() }); // (from another place's first screen, back returns there)
  });
  app.on('selected', (id) => {
    const t = chatAt();
    if (!t || t.run !== id) return;
    t.loaded = true;
    if (t.up) parents(t);
  });
  app.on('home', () => {
    if (driving) return;
    // the open conversation went (deleted, revoked, unreadable): it leaves the stack
    const i = lastIndex((x) => x.kind === 'chat');
    if (i >= 0) cut(i);
  });
  app.on('page', () => {
    if (driving) return;
    if (app.page === 'automations' && place()?.kind !== 'auto') open({ kind: 'auto' });
    if (app.page === 'projects' && !PROJECT.has(place()?.kind) && place()?.kind !== 'projects') {
      open({ kind: 'projects' });
      if (app.projects.opened != null) open(projectEntry(app.projects.opened));
    }
  });
}

// parents: a conversation opened from the list or a link has its parents
// (a subagent's chain) under it, so back goes up — unless one of them is on
// the stack already (it was opened from there: back returns there).
function parents(t) {
  t.up = false;
  const v = ctx.app.session.current();
  const chain = (v && v.chain) || [];
  if (!chain.length || ui.stack.some((x) => x.kind === 'chat' && chain.some((c) => c.id === x.run))) return;
  ui.stack.splice(ui.stack.indexOf(t), 0, ...chain.map((c) => ({ kind: 'chat', run: c.id, title: c.title, loaded: true })));
  paint();
}

// --- the ways in ---------------------------------------------------------------------------

export const newChat = () => open({ kind: 'new' });
export const openChat = (run) => open({ kind: 'chat', run: +run });

// openAutos: the Automations page, one automation's with kind/id.
export function openAutos(kind, id) {
  open({ kind: 'auto' });
  drive(() => ctx.app.openAutomations(kind, id).catch(() => {}));
}

// projectEntry: a project's screen — a team project's is the team board.
export function projectEntry(pid) {
  const pv = ctx.app.projects.find(pid) || {};
  return { kind: pv.kind === 'team' ? 'project-team' : 'project', pid: +pid };
}

// openProjects: the Projects list, or one project — over where you are (a
// task's conversation leads to its project: back returns to the task), or
// back to it when the list or the project is on the stack already.
export function openProjects(pid) {
  if (pid == null) open({ kind: 'projects' });
  else open(projectEntry(pid));
}

// build: a whole stack, from its first screen — one that is a place's own is that place, in front.
function build(list) {
  const tab = tabbed() ? placeOf(list[0]) : '';
  ui.tab = tab || 'chats';
  if (tab === 'auto') roots.auto.at = list[0].at || null;
  setStack(tab ? list.slice(1) : list);
}

// link: an address (a deep link's fragment, a hash) builds the stack afresh.
// Two more are this view's own, for the card's inner screens (xbin.json
// "mobile", native/card.js): #new — the new chat screen (the web's home is
// that page already) — and #list, the conversation list (the root: so is
// any address the router doesn't know).
export function link(address) {
  const app = ctx.app;
  if (/^#?new$/.test(String(address || ''))) { build([{ kind: 'new' }]); follow(); paint(); return Promise.resolve(); }
  const to = router.parse(address);
  if (to.join) { build([]); paint(); return app.join(to.join); }
  if (to.conv != null) build([{ kind: 'chat', run: to.conv, up: true }]);
  else if (to.auto) build([{ kind: 'auto', at: to.auto.kind ? { kind: to.auto.kind, id: +to.auto.id } : null }]);
  else if (to.proj) build([{ kind: 'projects' }, ...(to.proj.id != null ? [projectEntry(to.proj.id)] : [])]);
  else build([]);
  if (to.auto) drive(() => app.openAutomations(to.auto.kind, to.auto.id).catch(() => {}));
  else follow();
  paint();
  return Promise.resolve();
}

// --- saved across a restarted runtime -------------------------------------------------------

// What of an entry is saved (a screen's loaded data never is): the ids its
// kind needs. A kind not here ends the saved stack — a form or a seam's
// screen comes back as the screen it was pushed from.
const SAVE = {
  chat: ['run'], new: [], projects: [], project: ['pid', 'at'], 'project-team': ['pid'], 'project-people': ['pid'],
  'project-task': ['pid', 'n'], 'project-change': ['pid', 'n', 'file'], 'project-wiki-page': ['pid', 'slug'], 'project-status': ['pid'], ci: ['root'], flow: ['run'],
  task: ['run'], memory: ['run'], files: ['run'], file: ['run', 'path'], skills: [], tree: ['root'],
  settings: [], hboard: ['root'], sandboxes: [],
};

export function saved() {
  const out = [];
  for (const s of ui.stack) {
    if (s.kind === 'auto') { const o = ctx.app.autos.open; out.push({ kind: 'auto', ...(o ? { at: { kind: o.kind, id: o.id } } : {}) }); continue; }
    const keys = SAVE[s.kind];
    if (!keys) break;
    const e = { kind: s.kind };
    for (const k of keys) if (s[k] != null) e[k] = s[k];
    out.push(e);
  }
  return out;
}

// savedPlace: the place in front, with the automation it has open ({} : the chats).
export function savedPlace() {
  if (ui.tab === 'chats') return {};
  const o = ui.tab === 'auto' && ctx.app.autos.open;
  return { tab: ui.tab, ...(o ? { at: { kind: o.kind, id: o.id } } : {}) };
}

// restore: the saved stack (nothing when it is not one), over the saved place.
export function restore(list, { tab = '', at = null } = {}) {
  if (!Array.isArray(list)) return false;
  const first = tabbed() && roots[tab] ? { ...roots[tab], at } : null;
  build([...(first ? [first] : []), ...list].filter((e) => e && typeof e === 'object' && (SAVE[e.kind] || e.kind === 'auto'))
    .map((e) => ({ ...e, ...(e.kind === 'chat' ? { loaded: true, restored: true } : {}) })));
  const p = place();
  if (p && p.kind === 'auto') drive(() => reopenAutos(p.at));
  else follow();
  paint();
  return true;
}
