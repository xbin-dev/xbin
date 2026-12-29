/**
 * frame-testapi.js — <bx-frame>'s test surface, extracted from bx-frame (the
 * frame is near its size budget): the stable names the UI harness
 * (hack/ui-harness) drives instead of the frame's private members, which a
 * refactor may rename. `f` is the BxFrame; this reads and writes its existing
 * state only, and nothing in the frame calls it. New test names go here,
 * never in the element.
 *
 * The window is an IDE since D202 (frame-ide-view.js): the names from
 * before it keep their meaning where one is left — `layout` is what open()
 * would show, `beside` whether a panel (the side list or the logs dock)
 * shows beside the sessions — and `ide` drives the panes, tabs and tools.
 */
import { launcherItems, openHistory, resumeHistory, notOffered } from '/vendor/frame-launcher.js';
import { deployTestApi, hasLayout } from '/vendor/frame-deploy.js';
import { legacyOf } from '/vendor/frame-ide.js';
import { ideLayout, ideTestApi, codeTileOf } from '/vendor/frame-ide-view.js';
import { aboutHome } from '/vendor/frame-home.js';
import { buffersFor, setInlineProvider, inlineProvider } from '/vendor/code-buffers.js';
import { realInline, registerInline } from '/vendor/frame-assist.js';
import { noteTestApi, isLoading } from '/vendor/frame-agent-note.js';
import { holdTestApi } from '/vendor/frame-hold.js';
import { severalTestApi } from '/vendor/frame-several.js';

// The layouts open(layout) takes (the shell's tile menu): 'deployments'
// once the tile's deployments state has loaded (frame-deploy.js hasLayout);
// 'runtime' the Runtime tab (D388); 'split', the old code + terminal
// layout, last.
const LAYOUTS = ['term', 'code', 'logs', 'prs'];

// a session tab's element (the stage holds them keyed, in no tab order)
const elOf = (f, sel, t) => (t ? f.renderRoot.querySelector(`${sel}[data-key="${t.key}"]`) : null);

// The editor (D286): a file tab's buffer — code-editor.js FileBuffer, as
// the window's buffers (code-buffers.js) list it — read and driven by its
// own methods; a proposal staged as the assistant would stage one; and a
// fake inline provider that streams the pieces it is given, so the passes
// need no model — or the real one (D287: the connector's, frame-assist.js),
// which the window registers with its first file.
const proposalResults = new Map();
const inlineCalls = [];
const regOf = (f) => buffersFor(codeTileOf(f) || f.src);
function editorApi(f, path) {
  const b = () => regOf(f).get(path);
  return {
    get open() { return !!b(); },
    get text() { return b()?.text() ?? null; },
    get save() { const x = b(); return x ? { state: x.machine?.state || '', words: x.words().text, rev: x.rev(), dirty: x.info().dirty, note: x.info().note, autosave: x.autosave } : null; },
    get writable() { return !!b()?.writable; },
    get gone() { return !!b()?.gone; },
    get marks() { return b()?.marks() ?? []; }, // [{line (1-based), kind: add | mod | del}]
    get conflict() { const c = b()?.conflict; return c ? { absent: c.absent, theirs: c.theirs, patch: c.patch } : null; },
    get chunks() { return b()?.chunks() ?? []; },
    get prompt() { return b()?.prompt() ?? null; },
    get cursor() { return b()?.cursorInfo() ?? null; },
    focus() { b()?.view?.focus(); },
    select(from, to = from) { const v = b()?.view; if (v) { v.dispatch({ selection: { anchor: from, head: to }, scrollIntoView: true }); v.focus(); } },
    flush: () => b()?.flush(),
    refresh: () => b()?.refresh(),
    readHead: () => b()?.readHead(),
    keepMine: () => b()?.keepMine(),
    takeTheirs: () => b()?.takeTheirs(),
    peek: (line) => b()?.peek(line) ?? false,
    accept: (id) => b()?.accept(id) ?? false,
    reject: (id) => b()?.reject(id) ?? false,
    acceptAll: () => b()?.acceptAll('p') ?? false,
    rejectAll: () => b()?.rejectAll('p') ?? false,
    inline: () => b()?.inline() ?? false,
    get inlineOffered() { return !!b()?.inlineOffered(); },
  };
}
function codeTestApi(f) {
  return {
    editor: (path) => editorApi(f, path),
    get open() { return regOf(f).open(); },
    get active() { return regOf(f).active(); },
    get tile() { return codeTileOf(f); }, // the tile the code tools read (a deployment's frame: its tile)
    read: (path, proposed) => regOf(f).read(path, { proposed: !!proposed }),
    // buffers.propose(path, content, {label}); its answer, once every chunk is decided, in proposalResult(path)
    stageProposal(path, content, label = '') {
      proposalResults.delete(path);
      regOf(f).propose(path, content, { label }).then((r) => proposalResults.set(path, r), (e) => proposalResults.set(path, { error: String(e?.message || e) }));
    },
    proposalResult: (path) => proposalResults.get(path) ?? null,
    // which inline provider the editor asks: 'real' (the connector's), 'fake', or 'none'
    get inline() { const p = inlineProvider(); return !p ? 'none' : p === realInline() ? 'real' : 'fake'; },
    // the connector's provider back in place (after fakeInline); resolves once it is
    realInline: () => registerInline().then(() => { if (realInline()) setInlineProvider(realInline()); return !!realInline(); }),
    // setInlineProvider with a fake that yields `pieces` one every `ms` (null: none registered; realInline puts the real one back)
    fakeInline(pieces, ms = 40) {
      inlineCalls.length = 0;
      setInlineProvider(pieces ? async function* fake(a) {
        inlineCalls.push({ component: a.component, path: a.path, before: a.before, selected: a.selected, after: a.after, instruction: a.instruction });
        for (const p of pieces) {
          await new Promise((r) => setTimeout(r, ms));
          if (a.signal.aborted) return;
          yield p;
        }
      } : null);
    },
    get inlineCalls() { return inlineCalls.slice(); },
  };
}

export function testApi(f) {
  return {
    get layouts() { return [...LAYOUTS, ...(hasLayout(f) ? ['deployments'] : []), 'runtime', 'split']; },
    get beside() { return legacyOf(f._ide).beside; }, // a side list or the logs dock shows beside the sessions
    get paneW() { return legacyOf(f._ide).paneW; }, // what older frames read (the side panel has its own width)
    get iframe() { return f._iframe; },
    get hovered() { return f.hovered; },
    setHover(v) { f._hover = !!v; },
    get reloading() { return f.reloading; },
    get reloads() { return f._loadGen || 0; }, // reloads completed (a deploy that reloads the frame shows as +1)
    get deploy() { return deployTestApi(f); }, // the live reload state and controls (frame-deploy.js)
    get hold() { return holdTestApi(f); }, // saves held while a coding agent works: the chip and Reload now (frame-hold.js, D344)
    beginReload: () => f._beginReload(),
    notifyLoad: () => f._onFrameLoad(),
    reload: () => f._reload(), // as a save's live reload does
    get loading() { return isLoading(f); }, // the document hasn't fired load: the loading bar is drawn (D301)
    // the agent note (D301): {shown, state, session, name, words, origin, last, count, button, sessions}
    get agentNote() { return noteTestApi(f); },
    // sessions on several tiles (frame-several.js): the ticks, the list, the rows of other tiles' sessions that work here
    get several() { return severalTestApi(f); },
    get terminalOpen() { return f._termOpen; },
    closeTerminal() { f._termOpen = false; },
    open: (layout) => f.open(layout),
    get pop() { return f._pop ? f._popBox() : null; }, // the viewport box
    setPop(box) { f._setPopBox(box); f.requestUpdate(); f._popChanged(); },
    popElement: () => f.renderRoot.querySelector('.pop'),
    focusTerminal() { elOf(f, 'bx-terminal', f._sessions[f._active])?.shadowRoot?.querySelector('textarea')?.focus(); },
    // key: the tab's identity (its element's data-key); ref: where the layout places it (D202); guess: its id is a
    // listing's guess its element has not confirmed (term-sessions.js tabsFrom)
    get tabs() { return f._sessions.map((s) => ({ key: s.key, ref: s.ref, guess: !!(s.id && s.guess), kind: s.kind || 'shell', id: s.id, name: s.name, provider: s.provider, status: s.status, ended: !!s.ended, history: s.history || null, resume: s.resume || null, net: s.net, api: s.api !== false, deployment: s.deployment || '', gpu: s.gpu, vm: !!s.vm, run: s.run || null, origin: s.origin || '', homeAsk: !!s.homeAsk, parent: s.parent || '', ...(s.tiles ? { tiles: s.tiles } : {}) })); },
    // the session listings the tab list took (frame-launcher.js listed): how many, and the last one's ids
    get listing() { return { n: f._lists | 0, ids: (f._listedRows || []).map((r) => r.id) }; },
    get history() { return f._history || []; }, openHistory(id) { const r = (f._history || []).find((x) => x.id === id); if (r) openHistory(f, r); }, resumeHistory(id) { const r = (f._history || []).find((x) => x.id === id); if (r) resumeHistory(f, r); },
    get activeTab() { return f._active; }, // the session in view (the status bar's)
    setActiveTab(i) { f._setActive(i | 0); },
    get layout() { return ideLayout(f); },
    get narrow() { return f._narrow || !!f._barFold; }, // the window is narrow, or its status bar folded for want of room (frame-status.js folded)
    // the folded status bar's menu (a narrow window's pickers) open or shut — before D202 the tools row
    setTools(v) { if (!v) f._menu = null; else f.renderRoot.querySelector('.status button.fold')?.click(); },
    // each resolves once the tab is there — after the home question where one is asked (D255): a pass that answers the
    // question calls these without awaiting them ((f) => { f.newTerm(); })
    newTerm() { return f._newTerm(); },
    newAgent() { return f._newAgent(); },
    startKind(kind, provider, opts) { return f._startKind(kind, provider, opts || {}); }, // launcher path (a provider eager-creates)
    get handoff() { return f._handoff ? { draft: f._handoff.draft } : null; }, // a new session's launcher asked for: open({session: "new", draft})
    get notOffered() { return notOffered(f.src).map((p) => ({ id: p.id, why: p.unavailable })); }, // the harnesses the tile's rules keep out, and why (D229)
    launcherItems() { return launcherItems(f).map((it) => it.label || it.kind || (it.kind === 'sep' ? '—' : '')); },
    // the same items' hints, the words a menu row shows at its end ('last' on the last choice)
    launcherHints() { return launcherItems(f).map((it) => it.hint || ''); },
    // the + menu's "Hidden by you" submenu (D340): its items' words, or null
    hiddenItems() { const h = launcherItems(f).find((it) => it.items && it.icon === 'eye-slash'); return h ? h.items.map((it) => it.label || it.kind) : null; },
    closeTab(i) { f._closeTerm(i | 0); },
    get dialog() { return f._dialog?.spec ?? null; },
    // the window's open menu (a panel's More, a chip's): its items' words, or null; closeMenu() shuts it
    get menu() { return f._menu ? { items: (f._menu.items || []).map((i) => ({ label: i.label, disabled: !!i.disabled })) } : null; },
    closeMenu() { f._menu = null; },
    answerDialog(button, values = {}) { f._dialogDone({ detail: { button, values } }); },
    aboutHome() { return aboutHome(f); }, // the status bar's home chip, clicked (D255)
    // the home question before a session starts (D255): what its sheet says, or null; answerHomeChoice('fresh' | null) —
    // "Trust this tile" is only ever the person's own click on its armed button, never a script's
    get homeChoice() {
      const el = f.renderRoot.querySelector('bx-home-choice');
      return f._homeAsk && el ? { question: f._homeAsk.question, error: f._homeAsk.error || '', ...el.words() } : null;
    },
    answerHomeChoice(choice) { if (f._homeAsk && (choice === 'fresh' || choice === null)) f._homeAsk.resolve(choice); },
    // the home chip's dialog (aboutHome): what it says, or null; answerHomeAbout('forget' | 'fresh' | null) — never 'trust'
    get homeAbout() {
      const el = f.renderRoot.querySelector('bx-home-choice');
      return f._homeAbout && el ? { basis: f._homeAbout.basis, ...el.words() } : null;
    },
    answerHomeAbout(choice) { if (f._homeAbout && (choice === 'forget' || choice === 'fresh' || choice === null)) f._homeAbout.resolve(choice); },
    // the <bx-agent> testApi for session tab i (default: the one in view); null for a shell tab
    agent(i = f._active) {
      const t = f._sessions[i];
      return t?.kind === 'agent' ? elOf(f, 'bx-agent', t)?.testApi?.() ?? null : null;
    },
    // the panes, tabs, tools, dock and status bar (frame-ide-view.js ideTestApi)
    get ide() { return ideTestApi(f); },
    // the editor and the window's open files (D286)
    get code() { return codeTestApi(f); },
    // the Runtime tab's <bx-tile-runtime> testApi (D388): {denied, range, unit, parts, charts, retry(part)}, or null while it isn't drawn
    get runtime() { return f.renderRoot.querySelector('bx-tile-runtime')?.testApi?.() ?? null; },
  };
}
