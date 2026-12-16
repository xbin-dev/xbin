/**
 * trace/open.js — what opens "Diagnose context" (D355) in xbind's own
 * documents: the only trace code a page loads before a person asks
 * (/vendor/trace/open.js). Everything else — the kit, its views, the source
 * over xbind's routes — is imported when the debugger opens.
 *
 *   openTrace({kind, id, at?, view?, range?, title?})
 *       a full-viewport overlay over the page: its grey loading layout at
 *       once (no network first), then the host's wiring, imported lazily
 *       (hosts/xbind.js: the session's source, the kit's createDebugger).
 *       Esc or the close control shuts it and the focus goes back where it
 *       came from. kind: 'session' (a live tile agent session) | 'history'
 *       (an ended one); at: a ref to select first (`call:12`, `msg:…`,
 *       `run:…`); view: a view's id; range: [a, b] of `part:<hash>`'s text.
 *       → {el, close(), closed: Promise}
 *   parseLink(hash) / linkHash(state) / linkFor(state)
 *       the deep links of /xbin/trace: #s=<session>&call=<n>&part=<hash>&range=a-b&at=<ref>&view=<id>,
 *       #h=<history id> (the same fields after it); at: a node to select first (msg:<id>, tool:<id>, …)
 *   isTraceKey(e)   Ctrl/⌘+Shift+D: every agent view binds it to open the debugger on the conversation in view
 *   WORDS           the words every entry says ("Diagnose context" everywhere)
 *
 * The overlay is plain DOM and the theme's tokens: it draws before lit, the
 * kit or anything else is fetched, in the 100 ms a click may take to answer.
 * A failure anywhere after — the kit not there, a route refused — is said
 * in its body, in words, with what to do; the page under it is untouched.
 */
import { deepActive } from '../bx-kit.js'; // (relative: /vendor/bx-kit.js in a page, the file in node's tests)

/** The words of every entry and of the overlay (the hosts in xbind's tree say these; an agent template instance has its own). */
export const WORDS = Object.freeze({
  item: 'Diagnose context',
  itemTitle: 'Open the context debugger on this conversation: every model request, what each held, compactions, findings',
  diagnose: 'Diagnose',
  inspect: 'Inspect request',
  inspectTitle: 'The model request that wrote this message, as it was sent',
  why: 'Why?',
  whyTitle: 'Ask why the agent did this here: the answer points at the words in its request',
  loading: 'Opening the context debugger…',
  close: 'Close the context debugger',
  newTab: 'Open in a new tab',
});

// isTraceKey(e): Ctrl+Shift+D (⌘+Shift+D on a Mac) and nothing else held
export const isTraceKey = (e) => !!e && (e.key === 'D' || e.key === 'd' || e.code === 'KeyD') && e.shiftKey && (e.ctrlKey || e.metaKey) && !e.altKey;
/** shortcutWord(mac): the shortcut as a person reads it */
export const shortcutWord = (mac = /Mac|iP(hone|ad)/.test(globalThis.navigator?.platform || '')) => (mac ? '⌘⇧D' : 'Ctrl+Shift+D');

// ---- deep links ------------------------------------------------------------------------

const ID = /^[A-Za-z0-9._:-]{1,128}$/;
const HASH = /^[0-9a-f]{64}$/;
const VIEW = /^[a-z][a-z0-9._-]{0,63}$/;
const REF = /^(call|part|msg|tool|cmp|run|session|step|analysis|finding):[A-Za-z0-9._:-]{1,128}$/; // a node (docs/protocol/trace.md: <kind>:<id>)

/**
 * msgRef(block) → the ref of an agent message as the Agent tab drew it
 * (a chat block: its key `k` is the seq of the event that began it, `mid`
 * the agent's own id for it when it sent one): `msg:<mid>`, else
 * `msg:m<seq>` — the names the kit's reducer of an event log gives a
 * message (model/acp-fold.js), and, for xbin Agent, the id its engine's
 * trace names an answer by (its ACP messageId). One rule, here, so the tab
 * and the debugger cannot name a message differently.
 */
export const msgRef = (b) => `msg:${b?.mid || `m${b?.k}`}`;

/**
 * parseLink(hash): the debugger a link names, or null — {kind: 'session' |
 * 'history', id, call: n|null, part: hash|null, range: [a, b]|null, at:
 * ref|null, view: id|null}. A field that doesn't parse is dropped, never
 * guessed.
 */
export function parseLink(hash) {
  const q = new URLSearchParams(String(hash || '').replace(/^#/, '').replace(/\/$/, ''));
  const s = q.get('s'), h = q.get('h');
  const kind = s ? 'session' : h ? 'history' : '';
  const id = s || h || '';
  if (!kind || !ID.test(id)) return null;
  const n = Number(q.get('call'));
  const part = (q.get('part') || '').toLowerCase();
  const r = /^(\d{1,9})-(\d{1,9})$/.exec(q.get('range') || '');
  const view = q.get('view') || '', at = q.get('at') || '';
  return {
    kind, id,
    call: Number.isInteger(n) && n > 0 ? n : null,
    part: HASH.test(part) ? part : null,
    range: r && HASH.test(part) && +r[1] <= +r[2] ? [+r[1], +r[2]] : null,
    at: REF.test(at) ? at : null,
    view: VIEW.test(view) ? view : null,
  };
}

/** linkHash(state): the fragment of a link to state (without '#'), its fields in the grammar's order. */
export function linkHash(st) {
  const p = [`${st.kind === 'history' ? 'h' : 's'}=${encodeURIComponent(st.id)}`];
  if (st.call) p.push(`call=${st.call}`);
  if (st.part) p.push(`part=${st.part}`);
  if (st.part && st.range) p.push(`range=${st.range[0]}-${st.range[1]}`);
  if (st.at) p.push(`at=${encodeURIComponent(st.at)}`);
  if (st.view) p.push(`view=${encodeURIComponent(st.view)}`);
  return p.join('&');
}

/** linkFor(state): xbind's page on it, /xbin/trace#… */
export const linkFor = (st) => `/xbin/trace#${linkHash(st)}`;

/** atOf(state): the ref a link selects first — its at, else its call, else its part, else '' */
export const atOf = (st) => (!st ? '' : st.at ? st.at : st.call ? `call:${st.call}` : st.part ? `part:${st.part}` : '');

// ---- the overlay -----------------------------------------------------------------------

const CSS = `
[data-bx-trace] { position: fixed; inset: 0; z-index: 3900; display: flex; flex-direction: column; background: var(--bx-bg); color: var(--bx-text);
  font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); }
[data-bx-trace][data-page] { position: static; height: 100vh; }
[data-bx-trace] > header { flex: none; display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 4px 0 12px; box-sizing: border-box;
  border-bottom: 1px solid var(--bx-border); background: var(--bx-panel-2); }
[data-bx-trace] > header > b { font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); white-space: nowrap; }
[data-bx-trace] .t { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-bx-trace] .truth { flex: none; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); border: 1px solid var(--bx-border);
  border-radius: var(--bx-radius); padding: 0 6px; line-height: 20px; }
[data-bx-trace] .truth:empty { display: none; }
[data-bx-trace] header a, [data-bx-trace] header button { flex: none; display: inline-flex; align-items: center; gap: 4px; height: 28px; padding: 0 8px; box-sizing: border-box;
  border: 0; border-radius: var(--bx-radius); background: none; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); cursor: pointer; text-decoration: none; }
[data-bx-trace] header a:hover, [data-bx-trace] header button:hover { background: var(--bx-hover); color: var(--bx-text); }
[data-bx-trace] :focus-visible { outline: var(--bx-focus-outline); outline-offset: calc(-1 * var(--bx-focus-width)); }
[data-bx-trace] > .mount { flex: 1; min-height: 0; position: relative; display: flex; }
[data-bx-trace] .grey { flex: 1; display: grid; grid-template-columns: 260px 1fr 320px; grid-template-rows: 28px 1fr 120px; gap: 1px; background: var(--bx-border); }
[data-bx-trace] .grey > div { background: var(--bx-panel); padding: 8px; display: flex; flex-direction: column; gap: 8px; overflow: hidden; }
[data-bx-trace] .grey .bar { height: 12px; background: var(--bx-panel-2); border-radius: var(--bx-radius); }
[data-bx-trace] .grey .tabs { grid-column: 1 / 4; flex-direction: row; align-items: center; padding: 0 8px; }
[data-bx-trace] .grey .tabs .bar { width: 72px; }
[data-bx-trace] .grey .side { grid-row: 2 / 4; }
[data-bx-trace] .grey .foot { grid-column: 2 / 4; }
[data-bx-trace] .grey .main { position: relative; }
[data-bx-trace] .grey .main .bar.wide { height: 100%; }
[data-bx-trace] .grey .say { position: absolute; left: 16px; bottom: 16px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
[data-bx-trace] .fail { margin: 48px auto; max-width: 640px; padding: 16px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); background: var(--bx-panel);
  display: flex; flex-direction: column; gap: 8px; align-self: flex-start; }
[data-bx-trace] .fail b { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
[data-bx-trace] .fail p { margin: 0; color: var(--bx-muted); }
[data-bx-trace] .fail code { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); overflow-wrap: anywhere; }
@media (max-width: 820px) { [data-bx-trace] .grey { grid-template-columns: 1fr; grid-template-rows: 28px 1fr; } [data-bx-trace] .grey .side, [data-bx-trace] .grey .rail, [data-bx-trace] .grey .foot { display: none; } }
`;

let styled = null; // the document the overlay's sheet is in
function sheet(doc) {
  if (styled === doc && doc.querySelector('style[data-bx-trace-css]')) return;
  const s = doc.createElement('style');
  s.dataset.bxTraceCss = '';
  s.textContent = CSS;
  doc.head.append(s);
  styled = doc;
}

// the grey layout the debugger's own takes the place of: tabs along the top, the trajectory's list, the graph, the inspector
function greyLayout(doc, say) {
  const g = doc.createElement('div');
  g.className = 'grey';
  g.setAttribute('aria-hidden', 'true');
  const box = (cls, bars, wide) => {
    const d = doc.createElement('div');
    d.className = cls;
    for (let i = 0; i < bars; i++) { const b = doc.createElement('div'); b.className = 'bar' + (wide ? ' wide' : ''); if (!wide && cls !== 'tabs') b.style.width = `${40 + ((i * 37) % 55)}%`; d.append(b); }
    return d;
  };
  const main = box('main', 1, true);
  const s = doc.createElement('div');
  s.className = 'say';
  s.textContent = say;
  main.append(s);
  g.append(box('tabs', 5), box('side', 14), main, box('rail', 8), box('foot', 4));
  return g;
}

const HOSTS = { session: '/vendor/trace/hosts/xbind.js', history: '/vendor/trace/hosts/xbind.js' };

let current = null; // the overlay open in this document (one at a time: a second open replaces it)

/**
 * openTrace(opts): the debugger over this page — see the head of this file.
 * opts.page: fill the document instead (xbind's own /xbin/trace page: no close).
 * opts.load: the host module (a test's stand-in); default by kind.
 */
export function openTrace(opts = {}) {
  const doc = opts.doc || globalThis.document;
  if (current) current.close(true);
  sheet(doc);
  const from = opts.page ? null : deepActive(); // the element that has the focus, through shadow roots: the tab a menu came from
  const root = doc.createElement('div');
  root.dataset.bxTrace = '';
  root.dataset.state = 'loading';
  root.dataset.kind = opts.kind || '';
  root.dataset.id = opts.id || '';
  if (opts.page) root.dataset.page = '';
  root.setAttribute('role', opts.page ? 'main' : 'dialog');
  if (!opts.page) root.setAttribute('aria-modal', 'true');
  root.setAttribute('aria-label', `${WORDS.item}${opts.title ? `: ${opts.title}` : ''}`);
  root.tabIndex = -1;
  const head = doc.createElement('header');
  const lead = doc.createElement('b');
  lead.textContent = WORDS.item;
  const title = doc.createElement('span');
  title.className = 't';
  title.textContent = opts.title || '';
  const truth = doc.createElement('span');
  truth.className = 'truth';
  truth.dataset.truth = '';
  head.append(lead, title, truth);
  if (!opts.page && opts.id) {
    const a = doc.createElement('a');
    a.href = linkFor({ kind: opts.kind, id: opts.id, at: REF.test(opts.at || '') ? opts.at : null, view: VIEW.test(opts.view || '') ? opts.view : null });
    a.target = '_blank';
    a.rel = 'noopener';
    a.dataset.newtab = '';
    a.textContent = WORDS.newTab;
    head.append(a);
  }
  let x = null;
  if (!opts.page) {
    x = doc.createElement('button');
    x.type = 'button';
    x.dataset.close = '';
    x.title = `${WORDS.close} (Esc)`;
    x.setAttribute('aria-label', WORDS.close);
    x.innerHTML = '<bx-icon name="xmark"></bx-icon>';
    head.append(x);
  }
  const mount = doc.createElement('div');
  mount.className = 'mount';
  mount.append(greyLayout(doc, WORDS.loading));
  root.append(head, mount);
  (opts.into || doc.body).append(root);

  let done, shut = false, dbg = null;
  const closed = new Promise((r) => { done = r; });
  const keys = (e) => { if (e.key === 'Escape' && !e.defaultPrevented && !opts.page) { e.preventDefault(); e.stopPropagation(); close(); } };
  // the keyboard stays in the overlay while it is open: a focus that leaves it is brought back
  const trap = (e) => { if (!shut && !opts.page && !root.contains(e.target) && !(e.target && e.target.closest && e.target.closest('[data-bx-trace]'))) root.focus({ preventScroll: true }); };
  root.addEventListener('keydown', keys);
  doc.addEventListener('focusin', trap, true);
  if (x) x.addEventListener('click', () => close());

  function close(replaced = false) {
    if (shut) return;
    shut = true;
    doc.removeEventListener('focusin', trap, true);
    try { dbg && dbg.destroy && dbg.destroy(); } catch (e) { console.warn('[trace] the debugger did not close cleanly', e); }
    root.remove();
    if (current === handle) current = null;
    if (!replaced && from && from.isConnected && typeof from.focus === 'function') { try { from.focus({ preventScroll: true }); } catch { /* fine */ } }
    done();
  }

  const ui = {
    root, mount,
    get open() { return !shut; },
    title(t) { title.textContent = t || ''; root.setAttribute('aria-label', `${WORDS.item}${t ? `: ${t}` : ''}`); },
    truth(t, tip) { truth.textContent = t || ''; truth.title = tip || ''; },
    /** fail(head, text, detail): the body says what went wrong and what to do, in place of the debugger */
    fail(headText, text, detail) {
      if (shut) return;
      root.dataset.state = 'failed';
      const box = doc.createElement('div');
      box.className = 'fail';
      box.setAttribute('role', 'alert');
      box.dataset.fail = '';
      const b = doc.createElement('b');
      b.textContent = headText;
      const p = doc.createElement('p');
      p.textContent = text || '';
      box.append(b, p);
      if (detail) { const c = doc.createElement('code'); c.textContent = String(detail); box.append(c); }
      mount.replaceChildren(box);
    },
    ready() { if (!shut) root.dataset.state = 'ready'; },
    close: () => close(),
  };
  const handle = { el: root, close: () => close(), closed, ui };
  current = handle;
  if (!opts.page) root.focus({ preventScroll: true });

  const load = opts.load || (() => import(HOSTS[opts.kind] || HOSTS.session));
  Promise.resolve().then(load).then((host) => {
    if (shut) return null;
    return host.mount(mount, { kind: opts.kind, id: opts.id, at: opts.at || '', view: opts.view || '', range: opts.range || null, title: opts.title || '', ctx: opts.ctx || null }, ui);
  }).then((d) => {
    if (shut) { try { d && d.destroy && d.destroy(); } catch { /* fine */ } return; }
    dbg = d || null;
    if (dbg) ui.ready();
  }, (e) => {
    console.warn('[trace] the debugger did not open', e);
    ui.fail("The context debugger didn't open", 'This xbind could not load the debugger. Reload the page; if it stays so, xbind may need an update.', (e && e.message) || e);
  });
  return handle;
}

/** openTraceOn(st, opts): the debugger a parsed link names (parseLink), its call or part selected first. */
export const openTraceOn = (st, opts = {}) => openTrace({ ...opts, kind: st.kind, id: st.id, at: atOf(st), view: st.view || '', range: st.range });
