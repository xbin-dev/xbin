// boot.js — the page's entry: is this xbind new enough for the page, then
// agent.js (or, for a workspace agent, ws/page.js: below).
//
// The chat is drawn with xbind's chat kit (/vendor/chat/…, D224), and an
// instance of this template is a copy in a workspace: it can be newer than
// the xbind it runs on (a template merged in before xbind was updated). A
// module importing something an older xbind doesn't serve would fail to load
// and leave an empty page, so the kit says its revision
// (/vendor/chat/rev.js: KIT, which only grows) and this file asks first:
//
//   - the revision is there and at least NEEDS.kit: agent.js is loaded, as
//     index.html's own <script> did before. A failure in agent.js is
//     agent.js's — it is reported as an uncaught error, never as "needs
//     xbind";
//   - it is missing (an xbind from before the kit) or lower: the page says
//     which xbind it needs, and nothing else is loaded.
//
// NEEDS: raise `kit` when the page starts to use something a later kit
// revision brought (rev.js lists them), and `xbind` to the first release
// that serves it. Revision 2: the models say a coding agent's calls and
// requests with the kit's /vendor/chat/tools.js and /vendor/chat/ask.js
// (model/harness-heads.js, model/harness-ask.js). Revision 4: the chat is
// drawn with the kit's views (chat-kit.js: /vendor/chat/views.js, css.js),
// as its second host — its own tools' words on the kit's card, its hook
// classes on the kit's rows.
//
// The native view (native.js) imports those models too, and a module can't
// ask first: on an older xbind its import of the kit is a 404, native.js
// fails to load, and the app shows this page instead (/docs/native.md →
// Fallback) — which says which xbind it needs.
//
// Workspace mode (API.md §Workspace mode; D231, D235): the same backend is a
// person's workspace agent when xbind starts it so, and then its page is
// another one — ws/page.js, a small tree of its own over the same models —
// in place of agent.js, whose routes that backend doesn't serve. A
// workspace agent is a sealed component, and those live at xbin/<name>, a
// path no workspace can hold (docs/protocol/sealed.md): only there is the
// backend asked — once the kit is known to be there — GET /ws/state, which
// answers its mode. A normal instance is asked nothing more than before.
// The workspace agent's page needs `ws` (revision 5: a plan and a question
// in the host's words; 7: a message's Copy as Markdown, views.js copyView,
// on the person's messages it draws itself; 14: tips, gauges and a model's
// short name, D414); it ships with xbind, so the two always match.
//
// While it starts. On a sealed path the page is the workspace agent's until
// the backend says otherwise, and a first start takes seconds — xbind holds
// GET /ws/state while it builds and starts the person's backend. So there:
//   - the normal page's shell is never on screen: index.html hides it (its
//     style keys on the <meta name="xbin-component"> xbind's injection puts
//     in <head>, before anything paints), and this file shows it only when
//     the answer is the normal page (data-agent-page="normal");
//   - the moment this file runs it draws the workspace agent's loading state
//     (ws/loading.js: the page in grey, a status line, a message box to type
//     into), which ws/page.js takes over from (globalThis.wsLoading);
//   - pageMode is patient: asked again, at most 4 s apart, until an answer
//     decides — a 404 or a 200 — never "normal" because it was slow; the
//     loading state says what each try that didn't decide met.
//   - each try is POST /ws/boot (D415): the mode with everything ws/page.js
//     opens with, in one answer, which its store takes over
//     (globalThis.wsBooted) — a round trip where there were four. A backend
//     without the route is asked GET /ws/state, as before;
//   - meanwhile the page's own modules are fetched, all at once
//     (ws/modules.js), not each when the one that imports it has come.
//
// Framed but not on screen. xbin's shell frames this page before its person
// opens the dock (shell-agent.js), and a frame in a closed dock has no size.
// Until it gets one (onScreen) everything above is done but the asking: the
// loading state drawn, the modules there, nothing asked of the backend and
// no stream open, so a person who never opens their agent costs no backend.
// Opened, the page is one answer away.
// At any other path none of this happens: nothing is hidden, nothing more
// is loaded, and the shell is the page as before.
export const NEEDS = Object.freeze({ kit: 4, ws: 14, xbind: 'v0.3.80' });

// What xbin's chrome said before the page listened: the dock tells a workspace agent's page what it was opened about
// (xbin:agent-context) once, when its frame has loaded — and the conversation to show, a notification's (xbin:agent-
// conversation, D347), and how much of the page's top row its parts cover (xbin:agent-chrome, D412) — and ws/page.js is asked for only after /ws/state answered, later than that. The last such
// message of each kind from the framing window is kept here; ws/dock.js listen() takes them first.
if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
  window.addEventListener('message', (e) => {
    if (e.source !== window.parent || !e.data) return;
    if (e.data.type === 'xbin:agent-context') globalThis.wsEarlyContext = e.data;
    else if (e.data.type === 'xbin:agent-conversation') globalThis.wsEarlyConversation = e.data;
    else if (e.data.type === 'xbin:agent-chrome') globalThis.wsEarlyChrome = e.data;
  });
}

// pageMode(fetch, self): 'workspace' | 'normal' — model/mode.js, which the native view (native.js) asks the same way.
export { pageMode } from './model/mode.js';
import { pageMode, askBoot, SEALED } from './model/mode.js';

/** onScreen(win): resolves once this document has a size — at once in a window or an open dock. */
export function onScreen(win = globalThis.window) {
  const sized = () => win.innerWidth > 0 && win.innerHeight > 0;
  if (sized()) return Promise.resolve();
  return new Promise((resolve) => {
    let ro = null;
    const look = () => { if (!sized()) return; win.removeEventListener('resize', look); if (ro) ro.disconnect(); resolve(); };
    win.addEventListener('resize', look);
    if (win.ResizeObserver) { ro = new win.ResizeObserver(look); ro.observe(win.document.documentElement); }
  });
}

/** fetchAhead(doc, urls): the modules at urls (relative: this document's), fetched and parsed, not run — after what is asked for meanwhile. */
export function fetchAhead(doc, urls) {
  for (const href of urls) {
    const l = doc.createElement('link');
    l.rel = 'modulepreload';
    l.fetchPriority = 'low';
    l.href = href;
    doc.head.append(l);
  }
}

/**
 * sealedSelf(doc): this page's component path when it is a sealed
 * component's (xbin/<name>), else '' — the injected client's xbin.self, or
 * the <meta name="xbin-component"> it reads it from.
 */
export function sealedSelf(doc = globalThis.document) {
  const self = globalThis.xbin?.self ?? doc?.querySelector?.('meta[name="xbin-component"]')?.content ?? '';
  return SEALED.test(self) ? self : '';
}

// the normal page's shell, which index.html hides on a sealed path, shown: the answer is the normal page after all
const normalShell = (doc) => { doc.documentElement.dataset.agentPage = 'normal'; };

// kitRevision(): the KIT this xbind serves; 0 when it serves none.
export async function kitRevision(load = () => import('/vendor/chat/rev.js')) {
  try {
    const n = Number((await load()).KIT);
    return Number.isFinite(n) && n > 0 ? n : 0;
  } catch { return 0; }
}

// needsXbind(doc, kit): the page, in place of the app.
export function needsXbind(doc, kit, need = NEEDS.kit) {
  // the docs are the workspace's: a tile on its own origin links there
  const ws = doc.querySelector('meta[name="xbin-workspace-origin"]')?.content || '';
  const box = doc.createElement('div');
  box.className = 'needs';
  box.id = 'needs-xbind';
  box.setAttribute('role', 'alert');
  box.dataset.kit = String(kit);
  const head = doc.createElement('b');
  head.textContent = `This agent needs xbind ${NEEDS.xbind} or newer`;
  const why = doc.createElement('p');
  why.append(kit
    ? `Chat kit: revision ${kit} here, ${need} needed. `
    : 'This xbind is older than the chat kit. ',
  'Nothing is lost: update xbind, then reload. ');
  const how = doc.createElement('a');
  how.href = `${ws}/docs/install.md`;
  how.target = '_blank';
  how.rel = 'noopener noreferrer';
  how.textContent = 'How to update';
  why.append(how);
  box.append(head, why);
  doc.body.replaceChildren(box);
}

// faces(doc): the faces a conversation is the first to use — code, and an answer's emphasis — asked for once the page is
// up. On a slow link they came after its words, and every row in sight moved a few pixels (D417). (An older xbind has no
// such tokens.)
function faces(doc) {
  const s = getComputedStyle(doc.documentElement), of = (token) => s.getPropertyValue(token).trim();
  for (const f of [of('--bx-font-code'), of('--bx-font') && `italic ${of('--bx-font')}`]) if (f && doc.fonts) doc.fonts.load(f).catch(() => { /* the fallback face */ });
}

async function boot() {
  // #debug&trace=<run>…: this page is the agent's context debugger (D355, debug/boot.js — its own window, opened by
  // debug-open.js): nothing of the chat loads
  if (/^#debug(&|$)/.test(location.hash)) { normalShell(document); import('./debug/boot.js').then((m) => m.start(document)).catch((e) => { throw e; }); return; }
  // a sealed path: the workspace agent's loading state at once (the kit's revision is asked meanwhile)
  const sealed = sealedSelf(document);
  const drawing = sealed
    ? import('./ws/loading.js').then((m) => m.show(document)).catch((e) => { console.warn('[agent] the loading state did not draw', e); return null; })
    : null;
  // the page's modules, and — once the frame is on screen — its first answer, beside each other and the kit's revision
  if (sealed) import('./ws/modules.js').then((m) => fetchAhead(document, m.MODULES)).catch(() => { /* they come as they are imported */ });
  const ask = async (u) => { drawing.then((l) => l && l.asking()); return askBoot(sealed, u); };
  const wait = async (ms) => { const l = await drawing; return l ? l.wait(ms) : new Promise((r) => { setTimeout(r, ms); }); };
  const mode = sealed && onScreen().then(() => pageMode(ask, sealed, wait, { patient: true, onWait: (w) => { drawing.then((l) => l && l.waiting(w)); } }));
  const kit = await kitRevision();
  const loading = await drawing;
  const notThis = () => { if (loading) loading.remove(true); if (sealed) normalShell(document); };
  if (kit < NEEDS.kit) {
    console.warn(`[agent] this page needs xbind ≥ ${NEEDS.xbind} (chat kit revision ${NEEDS.kit}; this xbind serves ${kit || 'none'})`);
    notThis();
    needsXbind(document, kit);
    return;
  }
  // a workspace agent's page (ws/page.js), or the normal one; their own failure is said the way a failing
  // <script type="module"> says it (and, on the loading state, in its words)
  const ws = sealed && (await mode) === 'workspace';
  if (ws && kit < NEEDS.ws) {
    console.warn(`[agent] the workspace agent's page needs chat kit revision ${NEEDS.ws}; this xbind serves ${kit}`);
    notThis();
    needsXbind(document, kit, NEEDS.ws);
    return;
  }
  const fail = (e) => { if (typeof reportError === 'function') reportError(e); else setTimeout(() => { throw e; }); };
  if (ws) {
    globalThis.wsLoading = loading; // ws/page.js takes over from it: the typed text, its caret, the focus
    import('./ws/page.js').then(() => faces(document)).catch((e) => { if (loading) loading.broken((e && e.message) || e); fail(e); });
  } else {
    notThis();
    import('./agent.js').then(() => faces(document)).catch(fail);
  }
}
if (typeof document !== 'undefined') boot();
