// pretty-open.js — "Show Pretty" on this page's own blocks (D364): a class's
// and the agent's system prompt, a skill's content, a schedule's and a
// trigger's goal, a coding agent's task, a project's policy, an event's
// detail, a workspace agent's summary. The viewer is xbind's
// (/vendor/chat/pretty.js, chat kit revision 9); this page is an
// instance's copy and may run on an older xbind, so it asks first — the
// kit's revision (/vendor/chat/rev.js, which boot.js has already loaded),
// then the viewer — and until both are here, on an older xbind for good,
// no button is drawn: no button rather than a broken one.
//
//   prettyReady()          the viewer is here (false until known)
//   onPrettyReady(paint)   paint again once it is known
//   prettyBtn(get, title, cls)   the button (lit), or nothing when not ready;
//                          get() the text or value, read when clicked
//   prettyEl(get, title, cls)    the same as an element (null when not ready)
//   NEEDS_PRETTY           the kit revision that brought it
import { html, nothing } from '/vendor/lit-all.min.js';

export const NEEDS_PRETTY = 9;

let mod = null; // the viewer's module once here; false: this xbind has none
let asked = null;
const waiting = new Set();

/**
 * loadPretty(rev, viewer): ask once — the kit's revision, then the viewer
 * (each a function returning a module promise, for tests).
 */
export function loadPretty(rev = () => import('/vendor/chat/rev.js'), viewer = () => import('/vendor/chat/pretty.js')) {
  return (asked ||= rev().then((m) => (Number(m && m.KIT) >= NEEDS_PRETTY ? viewer() : null), () => null)
    .then((m) => (m && typeof m.openPretty === 'function' ? m : false), () => false)
    .then((m) => { mod = m; for (const p of waiting) { try { p(); } catch { /* a painter's own trouble */ } } waiting.clear(); return m; }));
}

/** prettyReady(): the viewer can open here. */
export const prettyReady = () => !!mod;

/** onPrettyReady(paint): paint once it is known whether the viewer is here. */
export function onPrettyReady(paint) {
  if (mod !== null) return;
  waiting.add(paint);
  loadPretty();
}

const label = () => (mod && mod.PRETTY_WORDS ? mod.PRETTY_WORDS.button : 'Show Pretty');
const tip = () => (mod && mod.PRETTY_WORDS ? mod.PRETTY_WORDS.buttonTitle : '');
const open = (e, get, title) => { e.preventDefault(); e.stopPropagation(); mod.openPretty(get, { title, from: e.currentTarget }); };

/** prettyBtn(get, title, cls): the lit button, or nothing (not ready: asked for, and the caller painted again when known). */
export function prettyBtn(get, title, cls = 'btn ghost btnsm') {
  if (!mod) { if (mod === null) loadPretty(); return nothing; }
  return html`<button type="button" class=${cls} data-pretty data-tip=${tip()} @click=${(e) => open(e, get, title)}>${label()}</button>`;
}

/** prettyEl(get, title, cls, doc): the button as an element, or null. */
export function prettyEl(get, title, cls = 'btn ghost btnsm', doc = globalThis.document) {
  if (!mod) { if (mod === null) loadPretty(); return null; }
  const b = doc.createElement('button');
  b.type = 'button';
  b.className = cls;
  b.dataset.pretty = '';
  b.dataset.tip = tip();
  b.textContent = label();
  b.addEventListener('click', (e) => open(e, get, title));
  return b;
}
