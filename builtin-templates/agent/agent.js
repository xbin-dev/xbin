// agent.js — the control tile's web view. Your conversations (sidebar.js —
// per person, D83; subagents live inside their parent's session), a home
// view of what needs you, the chat of the selected conversation, the render
// pane for render_html output (sandboxed, see frameDoc), the workflow tree
// (workflow.js), the Automations page (automations.js: schedules, watchers),
// and the agent's settings, a dialog over all of it (settings.js). The open
// conversation's head is head.js; its files and memory have a panel beside
// it (conv-panel.js).
//
// The state lives in model/ (shared with the native view): model/app.js wires
// the Session (chat-view.js adds its lit template), the conversation list and
// the Automations page to one live stream — nothing polls — and says where
// you are; model/rules.js says which controls show, model/actions.js talks to
// the backend. This file draws and wires the DOM. No framework beyond lit's
// render(), no build step; xbin.fetch attributes calls to this element.
// Feature modules draw into it through the seams (web-ext.js: the chat's
// blocks and end, the head, each paint, the new-chat dialog) —
// harness-web.js imports them.
import { html, render, nothing } from '/vendor/lit-all.min.js';

const $ = (id) => document.getElementById(id);
// esc() comes from the kit and escapes quotes as well as &<>: its output lands
// in ATTRIBUTE position in the settings tabs (title=, data-*, value=) with
// model-controlled data — memory keys the agent writes, skill names it authors.
import { selfApi as api, jbody, esc } from '/vendor/bx-kit.js';
import { Session } from './chat-view.js';
import { ChatWindow } from './chat-window.js';
import { queueTpl } from './chat-cards.js';
import { sidebarTpl, viewsTpl, makeSideUI } from './sidebar.js';
import { homeTpl } from './home.js';
import { AutoPage, autoPageTpl, sideEntryTpl } from './automations.js';
import './auto-channels.js'; // draws the Channels kind on that page
import './auto-triggers.js'; // …and Triggers
import { openShare } from './share.js';
import { makeHead, keys } from './head.js';
import { makePanel } from './conv-panel.js'; // This conversation: its files and memory
import { pathTpl } from './conv-files.js';
import { syncTips } from './tooltips.js'; // data-tip: what a control is, after a rest of the pointer
import { loadNames } from './model/model-name.js';
import { makeClassPicker, classOptionsTpl } from './classes.js';
import { makeSettings } from './settings.js'; // the gear's dialog: what is the whole agent's
import { makeSandboxUI } from './sandboxes.js';
import { createApp } from './model/app.js';
import { VIEW_PAGE } from './model/session.js';
import { HOME } from './model/home.js';
import { leftAfter } from './model/sent.js';
import * as rules from './model/rules.js';
import * as actions from './model/actions.js';
import { lasts } from './model/file-views.js';
import { liveURL, liveFrame, liveLabel } from './live.js';
import { mountLive, unmountLive } from './live-status.js';
import { makePorts } from './ports.js';
import { docFile, makeFilePane } from './file-pane.js'; // a file itself in the pane: a workbook (D442)
import { makeZoom, watchFrame } from './preview-frame.js'; // the preview's zoom, and its file links' watch (D207)
import { stepLinks, frameLinks, dropTicket } from './model/report-links.js';
import { mountPartitionUI } from './partition-ui.js';
import { mountNewShare } from './homes-ui.js'; // a person's partition: who can see a new chat (two homes)
import { hostedPaint } from './hosted-ui.js'; // non-secure (hosted) conversations: the warning, the lock
import { pageComposer, paintPageComposer, sendPage } from './page-composer.js'; // a page's own bar (a project's: its coordinator) or none
import { makeWorkflow } from './workflow.js';
import { ext, ctx as extCtx } from './web-ext.js';
import './harness-web.js'; // the coding harnesses' modules (their hooks on ext)
import './project-web.js'; // Projects' modules: the page (ext.page; atop Mine, ext.listTop), a task's chips, crumb and cards
import './effort-chip.js'; // the composer's reasoning-effort chip beside the model (D249)
import { typed } from './page-commands.js'; // the slash menu and xbin's own commands (D316): /compact, /clear, /stop, …
import { steerWords } from './model/harness-ask.js'; // a coding harness's queued chips
import { makeMedia } from './page-media.js'; // Recent media (D398)
import { onTraceReady, debugKey, followTrace } from './debug-open.js'; // Diagnose context (D355)
import { onPrettyReady } from './pretty-open.js'; // Show Pretty (D364): Settings' prompts, on an xbind that serves it
import('/vendor/chat/tip.js').then((t) => { if (window.xbin.openDocs) t.tipDocs(window.xbin.openDocs); }).catch(() => { /* an older xbind: no tips of the kit's */ }); // a tip's Learn more, through the workspace (D414)
// The drawn glyphs (<bx-icon name>, D184). An xbind from before them serves
// no /vendor/bx-icons.js: the buttons and badges keep their words.
try { await import('/vendor/bx-icons.js'); } catch { /* an older xbind: words without glyphs */ }
// Raw-bytes endpoints (a file's bytes, an upload body) go through xbin.fetch
// directly — the kit's api() parses JSON — so they need this backend's prefix
// (model/actions.js rawFile, Attachments.upload).
const base = `/api/${xbin.self}`;
const num = (v) => Number(v) || 0;

// The model (model/app.js): where you are (app.sel — the selected run id,
// null = home; app.page), who you are (app.me), the class for new asks
// (app.classId), what needs you, the halt switch, the composer's attachments.
// The home view's words are HOME (model/home.js) — an instance that
// specializes the agent (a persona, a domain) changes those and nothing else.
// A long conversation (D130): drafts stream as deltas, the open conversation
// is read in pages (VIEW_PAGE), and the timeline renders a window of its
// blocks (chat-window.js), letting go of what lies far from the reader.
// on screen: the page is, and this tile's window in it: one that was put aside (a minimized window, a tile pinned in
// the top bar and hidden) stays open out of view, and its page isn't told
let inView = true;
const app = createApp({
  Session, AutoPage,
  route: (h) => setHash(h),
  visible: () => inView && document.visibilityState === 'visible',
  deltas: true, ...VIEW_PAGE,
});
if (typeof IntersectionObserver === 'function') new IntersectionObserver((es) => { inView = es[es.length - 1].isIntersecting; app.looked(); }).observe(document.documentElement);
document.addEventListener('visibilitychange', () => app.looked());
const { session, convs, autos } = app;
Object.assign(extCtx, { app, paint: () => paint() }); // what the seams' modules share (web-ext.js)
const win = new ChatWindow(session);
globalThis.agentChat = { testApi: () => win.testApi() }; // the UI harness's view of the chat's window
// opening or closing a card keeps the reader's view, even at the bottom
{
  const toggle = session.ui.toggle;
  session.ui.toggle = (id, dflt) => { win.keepView(); toggle(id, dflt); };
}

// The class for NEW asks (D116; app.classId, fixed per run once started —
// the exfiltration firewall is the class's): the composer's picker
// (classes.js), at home. Your pick is kept by the per-user prefs API, NOT
// localStorage: tile frames are sandboxed opaque origins with no localStorage
// at all, and touching it throws — at module scope that kills the whole tile.
const classPicker = makeClassPicker(app, $('cpick'));
// The coding sandbox (D115): #ssel beside the model, the head's sandbox button, the Sandboxes dialog.
const ports = makePorts(app, { openLive: (det) => openLive(det), repaint: () => paint() }); // the popover's Ports section
const sbxUI = makeSandboxUI(app, { sel: $('ssel'), dlg: $('sbxdlg'), repaint: () => paint(), popExtra: ports.tpl });
const media = extCtx.media = makeMedia({ session, win, paint: () => paint() }); // chat-kit.js opens a card's picture through it
extCtx.sbxUI = sbxUI; // the seams' modules open its dialog (harness-start.js: Create, prefilled)

// --- the session ----------------------------------------------------------
//
// What the model says, the page draws: the chat on change, the list and the
// Automations entry when theirs change. app.page is what the main pane shows
// when no conversation is open: null (home) or 'automations'.

app.on('change', () => paint());
app.on('runs', () => { paintSide(); if (app.sel == null) paint(); settings.sync(); });
app.on('list', () => { paintSide(); paint(); settings.sync(); }); // the head's sharing reads the list row
app.on('autos', () => { paintSide(); if (app.page) paint(); });
app.on('needs', () => { if (app.sel == null) paint(); });
app.on('me', () => { $('gear').hidden = false; settings.sync(); syncHalt(); }); // everyone: a person's own MCP servers (mcp-direct.js)
app.on('halt', () => { syncHalt(); settings.sync(); });
app.on('class', () => classPicker.paint(session.current()));
app.on('model', () => paint());
app.on('harness', () => paint()); // the coding agents' catalog and picks (app.harness)
app.on('attach', () => renderAttach());
app.on('sending', () => {
  $('send').disabled = app.sending;
  if (!app.sending) renderAttach();
  else if (app.sel != null && !win.atBottom) win.latest(); // what you send shows at the end: go there
});
app.on('error', (e) => alert(e.message));
// Opening a conversation closes the run tree and a preview of another
// run's file; once it is open the chat starts at its end.
app.on('select', (id) => {
  wf.close();
  if (preview && preview.runId !== id) closePreview();
  prevSeen = null;
  win.reset();
});
app.on('selected', () => {
  win.toBottom();
  paintSide(); paint();
});
app.on('home', () => {
  closePreview(); prevSeen = null; prevDismissed = 0;
  wf.close();
  paintSide(); paint();
});
app.on('page', () => { paintSide(); paint(); });
app.on('projects', () => { paintSide(); if (app.page || app.sel != null) paint(); }); // app.projects
session.ui.act.openFile = (path) => panel.openFile(path);
Object.assign(session.ui.act, { openPreview: (path, ver, run, links) => openPreview(path, ver, false, run, links), openDoc: (det, run) => openDoc(det, false, run), openLive, downloadFile: async (run, path, ver) => { try { xbin.download(path.split('/').pop(), await rawBlob(run || app.sel, path, ver)); } catch (e) { alert(e.message); } } }); // the rendered / live lines (a subagent's: its run); a written document's download (D201), the version its line names

// --- the conversation list -------------------------------------------------
//
// Your conversations (GET /conversations — the server lists only what you may
// see), kept current by the stream. A subagent is never a row: it lives inside
// its parent's chat and the run tree.

const sideUI = makeSideUI({
  convs, api, selectRun: (id) => app.select(id), goHome: () => app.home(), paint: () => paintSide(),
  current: () => session.current(), search: () => $('csearch'), me: () => app.me,
  share: (r) => openShare(r, app.me, () => convs.load()),
  listTop: () => ext.listTop(convs), // atop Mine (projects.js: your active projects)
});

function paintSide() {
  render(sideEntryTpl(autos, app.page === 'automations', () => app.openAutomations()), $('autos'));
  render(ext.side() || nothing, $('sideext')); // entries under Automations (none of the template's own since D209)
  render(sidebarTpl(convs, sideUI), $('runs'));
  render(viewsTpl(convs, sideUI), $('views'));
  syncHalt();
}

// --- home (no conversation open) -------------------------------------------

const goHome = () => app.home();
const selectRun = (id) => app.select(id);

function homeView() {
  const mcp = xbin.iface && xbin.iface('mcp');
  return homeTpl(HOME, app.needs, {
    mcpBound: !!(mcp && (mcp.endpoints || []).length),
    pick: (e) => { $('msg').value = e; autosize(); $('msg').focus(); },
    select: (id) => selectRun(id),
    openMcp: () => openSettings('mcp'),
    dismissUnfinished: (id) => actions.dismissUnfinished(id).then(() => app.loadNeeds(), (e) => alert(e.message)), // D198
  });
}

// setHash keeps a link to what you look at (#c=<id>); a sandboxed frame may
// refuse history changes, which then just don't happen.
function setHash(h) {
  try { history.replaceState(null, '', h ? '#' + h : location.pathname + location.search); } catch { /* sandboxed */ }
}

// --- painting -------------------------------------------------------------------

// The narrow layout (index.html, max-width 560px): the conversation list is
// a drawer the head's menu button opens, closed again by picking a
// conversation, going home or tapping beside it.
function sideOpen(on) { document.querySelector('.wrap').classList.toggle('sideopen', on); }
$('sideback').onclick = () => sideOpen(false);
for (const ev of ['select', 'home', 'page']) app.on(ev, () => sideOpen(false));

// paint draws everything that depends on the session. lit patches only what
// changed, and the chat renders a window of its blocks (chat-window.js:
// measured right before the render, corrected right after, so what the
// reader looks at never moves) — cheap enough to run on every streamed token.
let shownPage = '';
function paint() {
  const v = session.current();
  media.sync(v); // (its pictures: a card opens one among the others, and the ⋯ counts them)
  panel.draw(v);
  render(head.tpl(v), $('top'));
  const tl = $('timeline');
  if (v) {
    win.attach(tl);
    const s = session.shown();
    render(session.template(win.place(s), s), tl);
    win.after();
  } else {
    win.detach();
    render(app.page === 'automations' ? autoPageTpl(autos) : (app.page && ext.page(app.page)?.body) || homeView(), tl);
  }
  // a page opens at its top
  const shown = v ? '' : `${app.page}:${autos.open ? autos.open.kind + autos.open.id : ''}:${!!(autos.form || autos.custom)}`;
  if (!v && shown !== shownPage) tl.scrollTop = 0;
  shownPage = shown;
  render(queueTpl(v ? session.queued() : [], (iid) => session.removeQueued(iid).catch((e) => alert(e.message)), steerWords(v)), $('queue'));
  $('queue').hidden = !(v && session.queued().length);
  const c = rules.composer(v, HOME);
  classPicker.paint(v);
  syncModelPicker(v);
  sbxUI.paint();
  $('stop').hidden = !c.stop;
  $('msg').disabled = c.disabled;
  $('msg').placeholder = c.placeholder;
  paintPageComposer(pageComposer(app, v), app);
  hostedPaint(v, app); // a hosted conversation's lock and warning (hosted-ui.js); nothing elsewhere
  if (v) { syncPreview(v); fileNews(); }
  if (wf.shown) wf.dirty();
  ext.paint(v);
  syncTips();
}

// The composer's model (model/rules.js modelPicker): the open conversation's,
// from its next turn — or, at home, the next new chat's; your last pick is
// your default. Grouped by provider when several are bound (D111). Each by
// its short name, the whole reference in its tip (D414).
loadNames().then(() => paint());
function modelOptsTpl(p) {
  const opt = (o) => html`<option value=${o.value} ?selected=${o.value === p.value}>${o.short}</option>`;
  if (!p.groups.length) return html`${p.options.map(opt)}`;
  return html`${p.options.filter((o) => !o.group).map(opt)}${p.groups.map((g) => html`<optgroup label=${g.label}>
    ${p.options.filter((o) => o.group === g.path).map(opt)}</optgroup>`)}`;
}
function syncModelPicker(v) {
  const p = rules.modelPicker(v, app.model, app.catalog);
  const el = $('msel');
  el.hidden = !p.shown;
  el.disabled = p.disabled;
  el.dataset.tip = p.tip;
  render(modelOptsTpl(p), el);
  if (el.value !== p.value) el.value = p.value;
}
$('msel').onchange = () => app.pickModel($('msel').value).catch((e) => { alert(e.message); paint(); });

// --- the run tree ------------------------------------------------------
//
// The tree of the conversation's runs (workflow.js), from the head's Runs.

const wf = makeWorkflow({ selectRun });

// The conversation's panel and the head. Who has which room: conv-panel.js.
const panel = makePanel({ app, session, rawBlob: (run, path) => rawBlob(run, path), openPreview: (path, ver, live) => openPreview(path, ver, live), openLarge: (f, run, view, draft) => { openFile(f, false, run, view, draft); maximize(true); filePane.focus(); }, written: (run, f) => written(run, f), closePreview: () => closePreview(), preview: () => preview, paint: () => paint() });
const head = makeHead({ app, session, convs, control: (a) => control(a), media, sbxUI, wf, panel, paint: () => paint(), atEnd: () => win.atBottom });

// app.me is who the tile is talking for (GET /me, D83): settings, the brake
// and oversight are the managers' — people with write access to the tile.
// syncHalt draws the brake (model/rules.js says when it shows).
function syncHalt() {
  const b = $('halt');
  const h = rules.halt(app.me, app.halted, convs.all());
  b.hidden = !h.shown;
  render(html`<bx-icon name=${h.icon}></bx-icon>${h.label}`, b);
  b.dataset.tip = h.title;
  b.setAttribute('aria-label', h.title);
  b.dataset.on = app.halted ? '1' : '';
}

// --- render pane --------------------------------------------------------

// The policy the rendered document runs under. The iframe's sandbox (only
// allow-downloads, D207) stops scripts, forms, popups and top navigation,
// but it does NOT stop subresource LOADS: a bare
// <img src="https://…/?leak=…"> would still fire a real request from the user's
// browser, which in a private-lane run is exfiltration. Nothing in the platform
// CSP prevents that (there is no img-src on /c/ documents), so this policy is
// the thing that closes it. A CSP the model writes itself can only intersect
// ours, never relax it.
const FRAME_CSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; " +
                  "font-src data:; form-action 'none'; base-uri 'none'";
// Arbitrary HTML assumes a white page and a sane body margin — the model's
// page, not ours: it keeps that in either theme (D184), in its sandboxed frame.
// theme-ok: the model's HTML assumes a white page with the browser's own type
const FRAME_CSS = 'html{background:#fff;color:#111;color-scheme:light}' +
                  // theme-ok: the model's HTML assumes a white page with the browser's own type
                  'body{margin:12px;font:14px/1.5 system-ui,-apple-system,sans-serif}' +
                  'img,svg,video,canvas,table,pre{max-width:100%}' +
                  'pre{overflow-x:auto}table{border-collapse:collapse}';

// frameDoc composes what the render frame parses. The model's file is
// UNTRUSTED, so it is parsed with DOMParser — which produces a document with no
// browsing context: nothing loads, nothing executes, and the pre-pass is free
// of side effects. Re-serializing is also a normalizer: unterminated attributes
// and mismatched tags come back well-formed and correctly escaped, so there is
// no regex guessing at tag syntax (a naive /<meta[^>]+refresh/ misses
// `<meta/http-equiv=refresh …>`, which parses perfectly well).
function frameDoc(src, links) {
  const doc = new DOMParser().parseFromString(String(src ?? ''), 'text/html');
  let blocked = 0;

  // A meta refresh navigates the FRAME, which its sandbox permits (only top
  // navigation is blocked) and which no CSP directive covers since navigate-to
  // was dropped from the spec. It is a plain outbound GET — strip it.
  doc.querySelectorAll('meta[http-equiv]').forEach((m) => {
    if (/^\s*refresh\s*$/i.test(m.getAttribute('http-equiv') || '')) { m.remove(); blocked++; }
  });
  // A click on an off-page link is the same GET, one interaction later. Keep
  // in-page anchors (#toc) — fragment navigation inside about:srcdoc is fine —
  // and the report's links to its files, which links (href → its download
  // URL, from the render step's links: D207) names and nothing else does:
  // those download (Content-Disposition: attachment, sandbox allow-downloads),
  // in this frame, so they never open or navigate anything.
  doc.querySelectorAll('[target]').forEach((e) => e.removeAttribute('target'));
  doc.querySelectorAll('a[href], area[href]').forEach((a) => {
    const h = a.getAttribute('href') || '', to = links && links.get(h.trim());
    a.removeAttribute('ping'); // a click's beacon
    if (to) { a.setAttribute('href', to); a.setAttribute('download', ''); a.setAttribute('target', '_self'); a.setAttribute('rel', 'noreferrer'); }
    else if (!h.startsWith('#')) a.removeAttribute('href');
  });
  doc.querySelectorAll('a').forEach((a) => a.removeAttributeNS('http://www.w3.org/1999/xlink', 'href')); // an SVG link
  // Count what the policy will refuse. In a private-lane run an unexpected
  // remote image is a signal worth showing the human, not just silence.
  doc.querySelectorAll('img[src], source[src], link[href], use[href], iframe[src], object[data]')
    .forEach((el) => {
      const u = el.getAttribute('src') || el.getAttribute('href') || el.getAttribute('data') || '';
      if (u && !/^(data:|#)/i.test(u)) blocked++;
    });

  const mk = (tag, attrs, text) => {
    const e = doc.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
    if (text) e.textContent = text;
    return e;
  };
  // Order is load-bearing: the CSP meta must be the first thing in <head> in
  // the serialized byte stream, or anything parsed before it escapes it.
  doc.head.prepend(
    mk('meta', { 'http-equiv': 'Content-Security-Policy', content: FRAME_CSP }),
    mk('meta', { charset: 'utf-8' }),
    mk('meta', { name: 'viewport', content: 'width=device-width,initial-scale=1' }),
    mk('base', { target: '_blank' }),   // no href: makes any surviving link inert
    mk('style', {}, FRAME_CSS),
  );
  // Our doctype, emitted first, locks standards mode whatever the model wrote.
  return { html: '<!doctype html>' + doc.documentElement.outerHTML, blocked };
}

let preview = null;     // {runId, path, ver, live, links?}; a file itself: {…, kind: 'file', draft: what is seen isn't saved}
let prevSig = '';       // (run, path, version) currently loaded IN the frame
let prevSeen = null;    // newest render step seq observed for this run
let prevDismissed = 0;  // render step seq the user closed on

function closePreview() {
  const keysIn = $('preview').contains(document.activeElement), file = preview?.kind === 'file' ? preview.path : '';
  preview = null;
  $('preview').hidden = true;
  maximize(false);
  dropLive();
  if (keysIn && (panel.shown || file)) panel.focus(file);
  // prevSig and .srcdoc stay put, so reopening the same file is instant.
}

// prevName: what the pane shows, in its head: a file's path, or a live page's own words
function prevName(name, words) {
  render(words ? html`<span class="fn">${name}</span>` : pathTpl(name), $('prev-path'));
  $('prev-path').dataset.tip = name;
}

// dropLive ends a live page (its scripts and connections go with its
// frame), or a file's view, and puts the static pane's controls back.
function dropLive() {
  unmountLive();
  filePane.drop();
  $('livefr')?.remove();
  $('prevframe').hidden = false;
  $('prev-now').hidden = true;
  $('prev-src').hidden = $('prev-zoom').hidden = false;
  $('prev-reload').hidden = true;
  $('prev-icon').setAttribute('name', 'photo');
}

// openFile shows a session file itself (file-pane.js): f as Files has it;
// live: it follows what the run writes next, as a render does; view: the one
// Files had of it, which goes on here, draft: of what is typed there and not saved.
const filePane = makeFilePane($, () => showNow());
function openFile(f, live, run, view, draft) {
  if (app.sel == null) return null;
  const of = run || app.sel, same = preview?.kind === 'file' && preview.path === f.path && preview.run === of;
  if (!same) dropLive();
  preview = { runId: app.sel, run: of, kind: 'file', path: f.path, ver: num(f.version), live: !!live, draft: !!draft };
  $('preview').hidden = false;
  prevName(f.path);
  $('prev-ver').textContent = f.version ? 'v' + f.version : '';
  $('prev-ver').dataset.tip = '';
  fileNews();
  if (win.atBottom) win.toBottom();
  return filePane.show(of, f, view);
}
// openDoc: a document the agent wrote (its render step's detail): the workbook itself; the snapshot drawn when it was
// written for any other, and where that version isn't kept any more or can't be shown. The pane is there at once, so
// what is chosen or closed while it loads counts
async function openDoc(det, live, run) {
  const f = docFile(det), snapshot = () => openPreview(det.path, num(det.version), live, run, det.links);
  if (!f) return snapshot();
  const shown = openFile(f, live, run), p = preview, why = await shown;
  return why && lasts(why) && preview === p ? snapshot() : undefined;
}
// fileNews: what is seen in the pane is one version of the file; said when there is a later one (as the conversation's list
// of files has it) or it isn't saved
function fileNews() {
  if (preview?.kind !== 'file') return;
  const f = preview.ver && preview.run === app.sel && (session.current()?.files || []).find((x) => x.path === preview.path);
  const later = f && num(f.version) > preview.ver ? `v${f.version}` : '', say = preview.draft ? 'Not saved' : later ? `${later} is newer` : '';
  $('prev-warn').hidden = !say;
  if ($('prev-warn-t').textContent !== say) $('prev-warn-t').textContent = say;
  $('prev-now').hidden = !later || preview.draft;
}
// showNow: the file in the pane as it is now (the button that asked for it goes: the keys are the view's then)
async function showNow() {
  const p = preview, keys = document.activeElement === $('prev-now');
  try {
    const f = (await actions.files(p.run)).find((x) => x.path === p.path);
    if (preview !== p) return;
    if (!f) throw new Error(`${p.path} was deleted`);
    openFile(f, p.live, p.run);
    if (keys) filePane.focus();
  } catch (e) { alert(e.message); }
}
// written: a file was saved in Files: the pane that shows it goes on with it as it is now
function written(run, f) {
  const p = preview;
  if (!p || p.run !== run || p.path !== f.path) return;
  if (p.kind === 'file') openFile(f, p.live, run); else if (!p.kind) openPreview(f.path, f.version, p.live, run);
}
function maximize(on) {
  $('main').classList.toggle('prev-max', on);
  $('prev-max').querySelector('bx-icon')?.setAttribute('name', on ? 'restore' : 'maximize');
}

// openLive shows a preview_port step's page, live (live.js); run: the step's
// (a subagent's, shown in its parent), else the open one.
async function openLive(det, run) {
  if (app.sel == null) return;
  const p = preview = { runId: app.sel, run: run || app.sel, kind: 'live', det, live: true };
  dropLive();
  $('preview').hidden = false;
  $('prevframe').hidden = true;
  $('prev-src').hidden = $('prev-zoom').hidden = true;
  $('prev-reload').hidden = false;
  $('prev-icon').setAttribute('name', 'signal');
  prevName(liveLabel(det), true);
  $('prev-ver').textContent = '';
  $('prev-warn').hidden = true;
  if (win.atBottom) win.toBottom();
  let src;
  try { src = await liveURL(p.run, det); } catch (e) {
    if (preview !== p) return;
    $('prev-warn').hidden = false;
    $('prev-warn-t').textContent = e.message || e;
    return;
  }
  if (preview !== p) return; // closed or replaced meanwhile
  $('livefr')?.remove();
  const f = liveFrame(src);
  $('prevframe').after(f);
  mountLive($('preview'), f, src); // the status strip: what the page's URL answers, and Check
}

async function openPreview(path, ver, live, run, links) {
  if (app.sel == null || !path) return;
  dropLive();
  preview = { runId: app.sel, run: run || app.sel, path, ver: num(ver), live: !!live, links };
  $('preview').hidden = false;
  prevName(path);
  // The pane just took height from the timeline: a chat that followed its
  // end still does.
  if (win.atBottom) win.toBottom();
  await paintPreview();
}

// paintPreview is the ONLY writer of .srcdoc, and it writes only when the
// (run, path, version) triple changes: assigning srcdoc reloads the frame — a
// white flash and a lost scroll position — so this gate is what stops the 1.5s
// poll from thrashing it.
async function paintPreview() {
  const p = preview;
  if (!p || p.kind) return;
  const sig = `${p.run}\u0000${p.path}\u0000${p.ver}`;
  if (sig === prevSig) return;
  let f, fl; // the file, and its links' download URLs (D207: the step's, else the newest render's of it)
  try {
    [f, fl] = await Promise.all([actions.file(p.run, p.path), frameLinks(p.run, p.links || stepLinks(session.merged(p.run)?.steps, p.path))]);
  } catch (e) {
    $('prev-warn').hidden = false;
    $('prev-warn-t').textContent = e.message || e;
    return;
  }
  if (!preview || preview.path !== p.path || preview.run !== p.run) return; // stale
  const { html, blocked } = frameDoc(f.content, fl.map);
  prevSig = sig;
  frameWatch.expect();
  // PROPERTY assignment, never interpolation into an srcdoc="…" attribute: the
  // DOM takes the raw string, so there is no attribute escaping to get wrong
  // and the model's bytes never touch an innerHTML path. This is the single
  // most important invariant in the render feature.
  $('prevframe').srcdoc = html;
  const stale = p.ver && f.version && f.version !== p.ver;
  $('prev-ver').textContent = f.version ? 'v' + f.version : '';
  $('prev-ver').dataset.tip = stale ? `It was rendered at v${p.ver}. This is the file now, v${f.version}.` : '';
  const warns = [];
  if (blocked) warns.push(`${blocked} external resource${blocked > 1 ? 's' : ''} blocked`);
  if (stale) warns.push(`showing v${f.version} (chip was v${p.ver})`);
  if (fl.note || p.away) warns.push(p.away ? 'that file didn\'t download: try again' : fl.note);
  $('prev-warn').hidden = !warns.length;
  $('prev-warn-t').textContent = warns.join(', ');
}

// syncPreview follows the run's newest render step. Called from paint on
// every tick; it only acts when a NEW render lands.
function syncPreview(d) {
  if (preview && preview.runId !== app.sel) closePreview();
  const rs = (d.steps || []).filter((s) => s.kind === 'render' || s.kind === 'live');
  const last = rs.length ? rs[rs.length - 1] : null;
  if (!last) { prevSeen = null; return; }
  let det = {};
  try { det = JSON.parse(last.detail); } catch { return; }

  const first = prevSeen === null;
  // Landing on an old finished run should not pop a pane open; a render that
  // arrives while you are watching should.
  const fresh = first ? (Date.now() / 1000 - last.created) < 60 : last.seq > prevSeen;
  prevSeen = last.seq;
  if (!fresh) return;
  if (prevDismissed === last.seq) return;          // the user closed this one
  if (wf.shown || panel.over) return; // don't yank an open view away
  if (document.visibilityState !== 'visible') return;
  if (preview && !preview.live) return;            // the user pinned an older chip
  if (last.kind === 'live') return openLive(det);  // preview_port (live.js, D135)
  openDoc(det, true);
}
// A file link that answered with a page (an expired ticket, a file deleted
// since) took the frame away from the report: show it again, with a fresh link.
const frameWatch = watchFrame($('prevframe'), () => {
  if (!preview || preview.kind || !prevSig) return;
  dropTicket(preview.run); preview.away = true; prevSig = ''; paintPreview();
});
makeZoom($); // the header's − % + (#49)

const rawBlob = (run, path, v) => actions.rawFile(base, run, path, v);

async function control(action) {
  if (action === 'wf') {
    const v = session.current();
    if (panel.over) panel.close();
    if (wf.shown) wf.close(); else wf.open(v ? (v.run.rootId || v.run.id) : app.sel);
    return paint();
  }
  if (action === 'delete') {
    if (!confirm('Delete this conversation and its history?')) return;
    try { await actions.deleteRun(app.sel); } catch (e) { return alert(e.message); }
    session.runs.delete(app.sel);
    return goHome();
  }
  // resume | compact | learn → POST /runs/{id}/{action}
  try { await actions.control(app.sel, action); } catch (e) { alert(e.message); }
}

// --- composer -----------------------------------------------------------

// Attachments waiting to be sent (app.attach, model/actions.js): uploaded into
// the run's session files and then named in the message. These are their chips.
const { fmtBytes } = actions;
const addFiles = (list) => app.attach.add(list);

function renderAttach() {
  const host = $('attach');
  const attachments = app.attach.items;
  host.hidden = attachments.length === 0;
  // a failed upload leads with the error glyph, an uploaded one ends with a check (D184)
  host.innerHTML = attachments.map((a) => `<span class="chip ${a.state || ''}" data-tip="${esc(a.err || a.type || '')}">
    ${a.state === 'bad' ? '<bx-icon name="error"></bx-icon>' : ''}<span class="nm">${esc(a.name)}</span><span class="sz">${a.state === 'up' ? 'uploading…' : a.err ? esc(a.err) : fmtBytes(a.size)}</span>${a.state === 'done' ? '<bx-icon name="check" label="uploaded"></bx-icon>' : ''}
    <button data-rm="${a.key}" aria-label="Remove ${esc(a.name)}" ${app.sending ? 'disabled' : ''}><bx-icon name="xmark"></bx-icon></button></span>`).join('');
  host.querySelectorAll('[data-rm]').forEach((b) => b.onclick = () => app.attach.remove(+b.dataset.rm));
}

// send: at home a fresh ask that opens with its streaming answer; in a
// conversation a message — while the run works it is queued and delivered at
// its next step (the strip above the composer shows it until then); on a page
// with a bar of its own, the page's (page-composer.js: a project's coordinator).
// The box empties of what was sent once the text is on its way (app.send,
// model/app.js) — and only of that: the backend answers a moment after Send,
// and what a person typed meanwhile (their next message, a command) stays
// (model/sent.js). An exact xbin command (page-commands.js) runs here
// instead, and nothing is sent.
const sentFrom = (was) => () => { const left = leftAfter(was, $('msg').value); if (left == null) return; $('msg').value = left; autosize(); };
const send = () => { const was = $('msg').value, sent = sentFrom(was); return typed(was, sent) || sendPage(app, session.current(), was, sent) || app.send(was, sent); };
$('send').onclick = send;
$('clip').onclick = () => $('clipin').click();
$('clipin').onchange = () => { addFiles($('clipin').files); $('clipin').value = ''; };
// Pasting an image (a screenshot) attaches it; pasting text is left alone.
$('msg').addEventListener('paste', (e) => {
  const files = [...(e.clipboardData?.files || [])];
  if (!files.length) return;
  e.preventDefault();
  addFiles(files);
});
// Drop anywhere on the run view. dragenter/leave fire for every child, so the
// highlight is driven by a counter rather than by which element was entered.
{
  const main = $('main');
  let depth = 0;
  const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes('Files');
  main.addEventListener('dragenter', (e) => { if (!hasFiles(e)) return; e.preventDefault(); depth++; main.classList.add('dropping'); });
  main.addEventListener('dragover', (e) => { if (hasFiles(e)) e.preventDefault(); });
  main.addEventListener('dragleave', () => { if (--depth <= 0) { depth = 0; main.classList.remove('dropping'); } });
  main.addEventListener('drop', (e) => {
    if (!hasFiles(e)) return;
    e.preventDefault(); depth = 0; main.classList.remove('dropping');
    addFiles(e.dataTransfer.files);
    $('msg').focus();
  });
}
// Enter sends, Shift+Enter is a new line — and Enter that confirms an IME
// composition (CJK input) is the IME's, not a send.
$('msg').addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); send(); }
});
// The composer grows with its text, up to a third of the tile.
function autosize() {
  const m = $('msg');
  m.style.height = 'auto';
  m.style.height = Math.min(m.scrollHeight, Math.max(80, window.innerHeight / 3)) + 'px';
}
$('msg').addEventListener('input', autosize);
// Stop interrupts the run. Messages still queued come back into the composer
// rather than being sent to a run you just stopped.
$('stop').onclick = async () => {
  try {
    const text = await app.stop();
    if (text) { $('msg').value = [text, $('msg').value].filter(Boolean).join('\n\n'); autosize(); $('msg').focus(); }
  } catch (e) { alert(e.message); }
};

// One click, no confirm — during a runaway every dialog is another second of
// spend. The undo is the same button. (settings.js has it too: its dialog
// lies over this one.)
async function setHalt(on) {
  try { await app.setHalt(on); } catch (e) { return alert(e.message); }
  if (wf.shown) wf.load();
}
$('halt').onclick = () => setHalt(!app.halted);
// Render pane header. Closing remembers WHICH render was dismissed, so the
// poll doesn't immediately reopen the same one.
$('prev-close').onclick = () => { prevDismissed = prevSeen; closePreview(); };
$('prev-max').onclick = () => {
  maximize(!$('main').classList.contains('prev-max'));
  if (win.atBottom) win.toBottom();
};
$('prev-reload').onclick = () => { if (preview?.kind === 'live') openLive(preview.det, preview.run); };
$('prev-dl').onclick = () => { if (preview) session.ui.act.downloadFile(preview.run, preview.path, preview.ver); }; // (what is shown)
$('prev-now').onclick = () => showNow();
$('prev-src').onclick = () => {
  if (preview) panel.openFile(preview.path);
};
document.addEventListener('keydown', (e) => { const v = session.current(); if (v) debugKey(e, v.run.id, v.run.title || ''); }); // Ctrl/⌘+Shift+D
document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape' || $('newdlg').open || $('sbxdlg').open || settings.shown) return;
  if (classPicker.open) { classPicker.close(); return; }
  if (sbxUI.closePop()) return;
  if (panel.over) { panel.close(); return; }
  if (preview) { prevDismissed = prevSeen; closePreview(); return; }
  if (wf.shown) { wf.close(); paint(); return; }
  panel.close();
});
$('home').onclick = goHome;
$('home').onkeydown = keys(goHome);

// --- new chat ------------------------------------------------------------

$('new').onclick = () => { goHome(); $('msg').focus(); };
// "New chat with options": a title, a system prompt, a class — the first
// message is the dialog's text; the seams' fields (ext.newChat) add theirs.
let newExt = [];
const drawNewExt = () => render(newExt.map((x) => x.tpl()), $('n-ext'));
$('newopts').onclick = () => {
  $('n-goal').value = ''; $('n-title').value = ''; $('n-system').value = '';
  render(classOptionsTpl(app, app.classId), $('n-class'));
  $('n-class').value = app.classId;
  newExt = ext.newChat(drawNewExt) || [];
  drawNewExt();
  $('newdlg').showModal();
};
const newShare = mountNewShare(document.querySelector('#newdlg .dlg-bd')); // {} unless a person's partition
$('n-create').onclick = async (e) => {
  const text = $('n-goal').value.trim();
  const share = text ? newShare() : {}; // null: people chosen, none named (the dialog says so and stays)
  if (!text || !share) { e.preventDefault(); return; }
  try {
    await app.ask(Object.assign({ text, title: $('n-title').value.trim(), system: $('n-system').value.trim(), class: $('n-class').value },
      ...newExt.map((x) => (x.body ? x.body() : {})), share));
  } catch (err) { alert(err.message); }
};
let searchT = null;
$('csearch').oninput = () => {
  clearTimeout(searchT);
  const v = $('csearch').value;
  if (v.includes('#join=')) { $('csearch').value = ''; app.join(v); return; } // a pasted invite link
  searchT = setTimeout(() => convs.search(v).catch(() => {}), 200);
};

// --- settings ------------------------------------------------------------

const settings = makeSettings(app, { dlg: $('setdlg'), gear: $('gear'), setHalt });
const openSettings = (id) => settings.open(id); // one page of it (model/settings.js PAGES)
// something was opened behind it (a link): there it is
for (const ev of ['select', 'home', 'page']) app.on(ev, () => settings.close());

// --- start ------------------------------------------------------------------

paint();
onTraceReady(paint); // Diagnose context shows once this xbind is known to serve the debugger (debug-open.js)
onPrettyReady(paint); // Show Pretty shows once this xbind is known to serve it (pretty-open.js)
app.start();
mountPartitionUI(app); // a partitioned instance's notices (partition-ui.js); nothing unpartitioned
// A link to a conversation (#c=<id>) opens it; an invite (#join=…) joins it;
// #auto[=kind:id] opens the Automations page — on load, and when the address
// changes while the tile is open (model/router.js).
const followHash = () => { if (!followTrace(location.hash, (run) => app.select(run))) app.follow(location.hash); }; // #trace=<run>&…: its debugger too
followHash();
addEventListener('hashchange', followHash);
