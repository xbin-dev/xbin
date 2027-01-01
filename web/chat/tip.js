/**
 * chat/tip.js — what a control is, on demand (/vendor/chat/tip.js, revision
 * 14; D414). An agent's page has labels, values, states, errors and actions
 * and explains nothing in the open: what needs a word more has a tip.
 *
 *   data-tip="Tiles this session may use. Blocked ones stay blocked."
 *                      the tip; its first sentence is its title
 *   data-tip-title     the title apart: then data-tip is all body
 *   data-tip-doc="/docs/workspace-agent.md#scope"
 *                      a "Learn more" link under it, a page of the docs
 *                      (nothing but /docs/…) in a tab of its own. A tile's
 *                      frame may not open one: there the link shows once the
 *                      page has said who does (tipDocs).
 *
 *   hover   after HOVER ms of the pointer resting on the element: passing
 *           over things shows nothing. Once one shows, moving onto another
 *           tipped element switches at once (and for SKIP ms after one
 *           closed). A tip with a link stays while the pointer goes to it.
 *   focus   at once when it gets keyboard focus; the element is
 *           aria-describedby the tip while it shows (not across a shadow
 *           root: there its text is the element's aria-description)
 *   touch   a tap shows it until the next tap
 *   Escape, a click, a scroll or the element going away hides it
 *
 * Imported once by a page; nothing to call. It works in shadow roots, and
 * over an open <dialog>. A `title` on the same element would show a second,
 * slower tip of the browser's: leave it out. hideTip(), syncTips() (after a
 * paint: hides the tip of an element that left the page), tipParts(el),
 * tipDocs(open): open(href) is asked to open a docs link from here on.
 */
export const HOVER = 600;
const SKIP = 300;
const LEAVE = 220; // how long a tip with a link waits for the pointer on its way
const ID = 'bx-tip';

let box = null;      // the tip's element (made on first use, moved to where it can be seen)
let cur = null;      // the element whose tip shows
let how = '';        // how it was shown: hover | focus | touch
let wait = null;     // the element the hover timer waits on
let timer = 0, leaving = 0;
let closedAt = 0;
let pressed = false; // a mouse button is down (a drag): no tips meanwhile
let described = null; // [element, attribute, its own value] while it points at the tip
const at = { x: 0, y: 0 };

let opener = null;
/** tipDocs(open): who opens a tip's docs page: open('/docs/…'). null: the link itself, where this frame may. */
export function tipDocs(open) { opener = open; }
// a sandboxed document without popups (xbin-client.js reads the same meta) drops target="_blank"
const popups = () => { const s = document.querySelector('meta[name="xbin-sandbox"]')?.content; return !s || s.split(' ').includes('allow-popups'); };

const CSS = `position: fixed; inset: auto; margin: 0; border: 0; z-index: 2147483647; max-width: 340px; width: max-content; box-sizing: border-box; padding: 6px 10px;
  background: var(--bx-text, #E9EAF0); color: var(--bx-bg, #0B0C12); border-radius: var(--bx-radius, 2px); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6));
  font: var(--bx-font-meta, 13px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); text-transform: none; text-align: left; white-space: normal; overflow-wrap: anywhere;`;

// where el's tip is drawn: inside the open dialog that holds el (the rest of the page is under it and inert), else the body
function homeOf(el) {
  for (let n = el; n; n = n.parentNode || n.host) if (n.localName === 'dialog' && n.open) return n;
  return document.body;
}

function tipBox(el) {
  if (!box) {
    box = document.createElement('div');
    box.id = ID;
    box.className = 'bxtip';
    box.setAttribute('role', 'tooltip');
    box.style.cssText = CSS;
    box.addEventListener('pointerenter', () => clearTimeout(leaving));
    box.addEventListener('pointerleave', () => { if (how === 'hover') hideTip(); });
  }
  const home = homeOf(el);
  if (box.parentNode !== home) home.append(box);
  return box;
}

/** tipParts(el): {title, body, doc} of an element's data-tip. */
export function tipParts(el) {
  const text = String(el.dataset.tip || '').trim();
  const doc = /^\/docs\//.test(el.dataset.tipDoc || '') ? el.dataset.tipDoc : '';
  if (el.dataset.tipTitle != null) return { title: el.dataset.tipTitle, body: text, doc };
  const m = /^(.+?[.?!])\s+([\s\S]+)$/.exec(text);
  return m ? { title: m[1].replace(/\.$/, ''), body: m[2], doc } : { title: '', body: text, doc };
}

function undescribe() {
  if (!described) return;
  const [el, attr, own] = described;
  if (own) el.setAttribute(attr, own); else el.removeAttribute(attr);
  described = null;
}
function describe(el) {
  const near = el.getRootNode() === box.getRootNode();
  const attr = near ? 'aria-describedby' : 'aria-description';
  const own = el.getAttribute(attr);
  described = [el, attr, own];
  el.setAttribute(attr, near ? [own, ID].filter(Boolean).join(' ') : [own, String(el.dataset.tip || '').trim()].filter(Boolean).join(' '));
}

function place(b, r, x, y) {
  const w = b.offsetWidth, h = b.offsetHeight;
  const vw = document.documentElement.clientWidth, vh = document.documentElement.clientHeight;
  let left, top;
  if (r) { left = r.left; top = r.bottom + 6; if (top + h > vh - 8) top = r.top - h - 6; } // under the element, else above it
  else { left = x + 14; top = y + 18; if (top + h > vh - 8) top = y - h - 10; } // by the pointer
  if (left + w > vw - 8) left = vw - 8 - w;
  b.style.left = Math.round(Math.max(8, left)) + 'px';
  b.style.top = Math.round(Math.max(8, top)) + 'px';
}

function linkTo(doc) {
  const a = document.createElement('a');
  a.href = doc; a.target = '_blank'; a.rel = 'noopener'; a.tabIndex = -1;
  a.textContent = 'Learn more';
  a.style.cssText = 'display: block; margin-top: 4px; color: inherit; text-decoration: underline; font-weight: 600;';
  a.addEventListener('click', (e) => {
    if (opener) { e.preventDefault(); opener(doc); }
    hideTip();
  });
  return a;
}

function show(el, mode) {
  clearTimeout(timer); clearTimeout(leaving); wait = null;
  const { title, body, doc: page } = tipParts(el);
  if (!title && !body) return;
  const doc = page && (opener || popups()) ? page : '';
  const b = tipBox(el);
  undescribe();
  if (cur !== el) {
    b.replaceChildren();
    if (title) { const t = document.createElement('b'); t.textContent = title; t.style.cssText = 'display: block; font-weight: 600;'; b.append(t); }
    if (body) { const d = document.createElement('span'); d.textContent = body; b.append(d); }
    if (doc) b.append(linkTo(doc));
  }
  b.style.pointerEvents = doc ? 'auto' : 'none';
  cur = el; how = mode;
  b.hidden = false;
  b.style.display = '';
  if (mode === 'focus') describe(el);
  // (a tip with a link is by its element, so that the pointer can go to it; one shown by the keyboard too)
  if (mode === 'focus' || doc) place(b, el.getBoundingClientRect()); else place(b, null, at.x, at.y);
  b.classList.add('on');
}

/** hideTip(): the tip goes. */
export function hideTip() {
  clearTimeout(timer); clearTimeout(leaving); wait = null;
  if (!cur) return;
  undescribe();
  cur = null; how = '';
  closedAt = Date.now();
  if (box) { box.classList.remove('on'); box.hidden = true; box.style.display = 'none'; }
}

/** syncTips(): hide the tip of an element that left the page (call after a paint). */
export function syncTips() { if (cur && !cur.isConnected) hideTip(); if (wait && !wait.isConnected) { clearTimeout(timer); wait = null; } }

// the tipped element an event is about: through every shadow root it crossed
const tipped = (e) => (e.composedPath ? e.composedPath() : [e.target]).find((n) => n.dataset && n.dataset.tip) || null;
const inBox = (e) => !!box && e.composedPath().includes(box);

// (pointermove, not pointerover: a move between two elements of one shadow root sends the document no pointerover)
let last = null;
function move(e) {
  at.x = e.clientX; at.y = e.clientY;
  if (e.buttons === 0) pressed = false; // a button let go outside the window
  if (e.pointerType === 'touch' || pressed) return;
  if (inBox(e)) { last = null; return; }
  const el = tipped(e);
  if (el === last && (!el || el === cur || el === wait)) return;
  last = el;
  if (el && (el === cur || el === wait)) { clearTimeout(leaving); return; }
  if (!el) {
    clearTimeout(timer); wait = null;
    if (!cur || how === 'focus') return;
    if (tipParts(cur).doc) { clearTimeout(leaving); leaving = setTimeout(hideTip, LEAVE); } else hideTip();
    return;
  }
  if ((cur && how === 'hover') || Date.now() - closedAt < SKIP) { show(el, 'hover'); return; } // one is open: switch at once
  clearTimeout(timer);
  wait = el;
  timer = setTimeout(() => { if (wait === el && el.isConnected) show(el, 'hover'); }, HOVER);
}

function down(e) {
  if (inBox(e)) return;
  if (e.pointerType === 'touch') {
    const el = tipped(e);
    at.x = e.clientX; at.y = e.clientY;
    if (el && el !== cur) show(el, 'touch'); else hideTip();
    return;
  }
  pressed = true;
  last = null;
  hideTip();
}

// the element the keyboard is on, through shadow roots
function focused() {
  let a = document.activeElement;
  while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
  return a;
}
function byKeyboard() {
  if (pressed) return;
  const a = focused();
  let el = a;
  while (el && !(el.dataset && el.dataset.tip)) el = el.parentNode || el.host || null;
  if (!el) { if (how === 'focus') hideTip(); return; }
  if (cur === el && how === 'focus') return;
  let kb = false;
  try { kb = a.matches(':focus-visible'); } catch { /* an old engine: no keyboard tips */ }
  if (kb) show(el, 'focus'); // a click into a text box is not the keyboard's
}

if (typeof document !== 'undefined') {
  const cap = { capture: true, passive: true };
  document.addEventListener('pointermove', move, cap);
  document.addEventListener('pointerout', (e) => { if (e.relatedTarget || inBox(e)) return; last = null; clearTimeout(timer); wait = null; if (how === 'hover') hideTip(); }, cap); // out of the window
  document.addEventListener('pointerdown', down, cap);
  document.addEventListener('pointerup', () => { pressed = false; }, cap);
  document.addEventListener('pointercancel', () => { pressed = false; }, cap);
  document.addEventListener('focusin', byKeyboard);
  document.addEventListener('focusout', () => { if (how === 'focus') hideTip(); });
  document.addEventListener('keyup', (e) => { if (e.key === 'Tab' || /^(Arrow|Home|End|Page)/.test(e.key)) byKeyboard(); }, true); // (a move inside one shadow root sends the document no focusin)
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && cur) hideTip(); }, true);
  document.addEventListener('scroll', () => { if (cur && how !== 'focus') hideTip(); }, cap);
}
