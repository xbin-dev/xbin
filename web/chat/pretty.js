/**
 * chat/pretty.js — "Show Pretty" (D364): a pop-up that lays a JSON value
 * (or a text) out for a person — a system prompt inside a raw request, a
 * tool's description, a tool call's arguments — with strings rendered as
 * markdown. One viewer for every block that shows a prompt, a tool
 * description or raw JSON: the debugger kit's, the Agent tab's, the chat
 * kit's cards, the agent template's pages, a builder's own tile.
 *
 *   openPretty(src, {title, from, copy, doc})  the pop-up, now. src: a text
 *       (JSON text is laid out as its value; anything else is one text), a
 *       value, or a function/Promise giving either (the pop-up says it is
 *       reading until it arrives). `from`: the element that opened it —
 *       focus goes back there on close. `copy(text)`: the host's own copy
 *       (else the chat kit's copyMarkdown: xbin.copy in a tile's frame,
 *       the clipboard, the copy command). → {close(), el}
 *   prettyButton(get, {title, className})  a <button> "Show Pretty" whose
 *       click opens get()'s value — for a page that draws without lit
 *   drawPretty(src, doc)   the laid-out value as an element (the dialog's
 *       body; a test's DOM)
 *   PRETTY_WORDS           the words, the button's label among them
 *   prettyCssText          the pop-up's CSS (its own shadow root holds it)
 *
 * What it draws is pretty-model.js's (the rules and LIMITS are there). The
 * text is UNTRUSTED — tool results, web pages, other people's messages, a
 * hostile repository's files — so every string reaches the DOM as
 * textContent, and markdown only through the hardened renderer
 * (/vendor/chat/md.js, D224: raw HTML escaped, images as their text,
 * links on safe schemes in a new tab). innerHTML is set in one place
 * (mdBlock) and only to md()'s output. Nothing is fetched because a person
 * opened the pop-up.
 *
 * Big values open fast: past the root's own sections a container opens by
 * itself only while it is small and the open's budget (LIMITS.eager) has
 * room; the rest start closed and draw when opened, an array LIMITS.page
 * items at a time.
 *
 * The pop-up is a modal <dialog> in a shadow root of its own, appended to
 * the document's body: the house's tokens and fonts reach it from the
 * document (both themes), nothing of the host's styles does. Esc, the
 * Close button and a click on the scrim close it; Pretty/Raw switch views;
 * no hover or keyboard is needed (the iOS app shows the debugger in a web
 * view). Sized for a 32-inch display, usable at 430 px.
 */
import { md, mdCssText } from '/vendor/chat/md.js';
import { copyMarkdown } from '/vendor/chat/copy.js';
import { liveCssText } from '/vendor/bx-live.js';
import { LIMITS, sourceOf, strOf, sizeOf, sizeWords, shapeOf, headOf, partsOf, gist, firstLine, jsonText } from '/vendor/chat/pretty-model.js';

export { LIMITS };

export const PRETTY_WORDS = Object.freeze({
  button: 'Show Pretty',
  buttonTitle: 'This block laid out for reading: strings as markdown, JSON in a string unpacked',
  title: 'Pretty',
  pretty: 'Pretty',
  raw: 'Raw',
  copy: 'Copy',
  copyTitle: 'The raw text, on the clipboard',
  copied: 'Copied',
  refused: 'Copy refused',
  close: 'Close',
  jsonIn: 'JSON in a string',
  reading: 'Reading…',
  text: 'text',
  json: 'JSON',
  more: (n, left) => `Show ${n} more (${left.toLocaleString('en-US')} left)`,
  rest: (n) => `Show the other ${sizeWords(n)} as text`,
  rawRest: (n) => `Show the other ${sizeWords(n)}`,
  deep: 'Nested too deep to lay out: its JSON text',
  noParams: 'Takes no parameters.',
  required: 'required',
  cols: ['name', 'type', 'required', 'description'],
});
const W = PRETTY_WORDS;

export const prettyCssText = `
:host { all: initial; }
dialog { box-sizing: border-box; width: min(1440px, calc(100vw - 32px)); height: fit-content; min-height: min(240px, calc(100vh - 48px));
  max-height: calc(100vh - 48px); max-height: calc(100dvh - 48px); max-width: none;
  margin: auto; padding: 0; display: flex; flex-direction: column; overflow: hidden;
  background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
  box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6));
  font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
dialog:not([open]) { display: none; }
dialog::backdrop { background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
@media (max-width: 600px) { dialog { width: calc(100vw - 16px); height: calc(100vh - 16px); height: calc(100dvh - 16px); max-height: none; } }
.hd { flex: none; display: flex; align-items: center; gap: 8px; padding: 6px 8px 6px 12px; border-bottom: 1px solid var(--bx-border, #33353F); flex-wrap: wrap; }
.ti { font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);
  min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 0 1 auto; }
.meta { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); white-space: nowrap; }
.sp { flex: 1; }
button { font: inherit; letter-spacing: inherit; min-height: var(--bx-control-h, 28px); padding: 0 10px; cursor: pointer; color: var(--bx-text, #E9EAF0);
  background: var(--bx-panel-2, #262730); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
button:hover { background: var(--bx-hover, #2A2B34); }
button:focus-visible, summary:focus-visible { outline: 2px solid var(--bx-focus, #3DD6F5); outline-offset: -2px; }
.seg { display: inline-flex; }
.seg button + button { margin-left: -1px; }
.seg button[aria-pressed=true] { background: var(--bx-selection, #262C5C); color: var(--bx-selection-text, #E9EAF0); }
.bd { flex: 1; min-height: 0; overflow: auto; padding: 8px 12px 16px; outline: none; }
.raw { margin: 0; white-space: pre-wrap; word-break: break-word; font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace);
  letter-spacing: var(--bx-tracking-code, -0.025em); }
.wait { color: var(--bx-muted, #A3A6B6); padding: 8px 0; }
.err { color: var(--bx-danger, #FF7A7A); padding: 8px 0; white-space: pre-wrap; }
/* the laid-out value */
.pv { min-width: 0; }
.pv .row { display: flex; gap: 10px; align-items: baseline; min-height: 22px; padding: 1px 0; }
.pv .k { flex: none; max-width: 40%; color: var(--bx-muted, #A3A6B6); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace);
  letter-spacing: var(--bx-tracking-code, -0.025em); overflow-wrap: anywhere; }
.pv .v { min-width: 0; overflow-wrap: anywhere; white-space: pre-wrap; }
.pv .num, .pv .lit { color: var(--bx-syn-number, #FFD54A); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
.pv .str { color: var(--bx-text, #E9EAF0); }
.pv .op { color: var(--bx-muted, #A3A6B6); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
.pv details { margin: 2px 0; }
.pv summary { display: flex; gap: 10px; align-items: baseline; min-height: 24px; padding: 1px 4px 1px 0; cursor: pointer; list-style: none; border-radius: var(--bx-radius, 2px); }
.pv summary::-webkit-details-marker { display: none; }
.pv summary::before { content: ""; flex: none; align-self: center; width: 5px; height: 5px; margin: 0 3px 0 2px; border: solid var(--bx-subtle, #8E91A2);
  border-width: 0 1.5px 1.5px 0; transform: rotate(-45deg); }
.pv details[open] > summary::before { transform: translateY(-2px) rotate(45deg); }
.pv summary:hover { background: var(--bx-hover, #2A2B34); }
.pv .h { flex: none; font-weight: 700; color: var(--bx-syn-function, #96A6FF); }
.pv .sec > summary .h, .pv .sec > summary .k { font: var(--bx-font-body, 450 15.5px/20px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-body, 0.005em); font-weight: 700; color: var(--bx-text, #E9EAF0); }
.pv .ix { flex: none; min-width: 2ch; text-align: right; color: var(--bx-subtle, #8E91A2); font-variant-numeric: tabular-nums; }
.pv .sub { flex: none; color: var(--bx-muted, #A3A6B6); }
.pv .gist { flex: 1; min-width: 0; color: var(--bx-muted, #A3A6B6); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pv details[open] > summary .gist { visibility: hidden; }
.pv .z { flex: none; margin-left: auto; color: var(--bx-subtle, #8E91A2); font-variant-numeric: tabular-nums; }
.pv .chip { flex: none; padding: 0 6px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); color: var(--bx-muted, #A3A6B6);
  font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
.pv .b { padding-left: 14px; margin-left: 5px; border-left: 1px solid var(--bx-border, #33353F); }
.pv .md { min-width: 0; overflow-wrap: anywhere; font: var(--bx-font-body, 450 15.5px/20px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-body, 0.005em); }
.pv .md > :first-child, .pv .md > .md-b:first-child > :first-child { margin-top: 0; }
.pv .txt { margin: 4px 0; white-space: pre-wrap; word-break: break-word; font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace);
  letter-spacing: var(--bx-tracking-code, -0.025em); background: var(--bx-code-bg, #16171D); border: 1px solid var(--bx-border, #33353F); padding: 6px 10px; }
.pv .more { margin: 4px 0; }
.pv .note { color: var(--bx-muted, #A3A6B6); margin: 2px 0; }
.pv table.sc { border-collapse: collapse; margin: 4px 0 6px; width: auto; max-width: 100%; font-variant-numeric: tabular-nums; }
.pv .sc th, .pv .sc td { padding: 2px 8px; border: 1px solid var(--bx-border, #33353F); text-align: left; vertical-align: top; }
.pv .sc th { background: var(--bx-panel-2, #262730); color: var(--bx-muted, #A3A6B6); font-weight: 600; }
.pv .sc td.n { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); white-space: nowrap; }
.pv .sc td.t { color: var(--bx-syn-type, #5CCBE3); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
.pv .sc td.d .md p { margin: 0; }
@media (max-width: 600px) { .pv .sc td.n { white-space: normal; overflow-wrap: break-word; } .pv .k { max-width: 45%; } }
${mdCssText('.md')}
${liveCssText}
`;

// ---- the laid-out value ----------------------------------------------------------------------

const el = (doc, tag, cls, text) => {
  const e = doc.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = String(text);
  return e;
};
const isObj = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);
const keyWords = (k) => { const s = String(k); return s.length > 200 ? `${s.slice(0, 200)}…` : s; };

/** mdBlock(doc, text): markdown, through the hardened renderer — the one innerHTML here; past LIMITS.md the rest as text on request. */
function mdBlock(doc, text) {
  const box = el(doc, 'div', 'md');
  const s = String(text);
  box.innerHTML = md(s.length > LIMITS.md ? s.slice(0, LIMITS.md) : s); // md(): escaped raw HTML, images as text, safe links (D224)
  if (s.length <= LIMITS.md) return box;
  const wrap = el(doc, 'div');
  const b = el(doc, 'button', 'more', W.rest(s.length - LIMITS.md));
  b.type = 'button';
  b.addEventListener('click', () => { b.replaceWith(el(doc, 'pre', 'txt', s.slice(LIMITS.md))); });
  wrap.append(box, b);
  return wrap;
}

/**
 * A fold: a <details> whose body is drawn the first time it opens (open:
 * now). A person's open draws with a budget of its own.
 */
function fold(X, sum, open, fill, cls = '') {
  const d = el(X.doc, 'details', cls);
  const s = el(X.doc, 'summary');
  s.append(...sum.filter(Boolean));
  d.append(s);
  let drawn = false;
  const draw = (X2) => { if (drawn) return; drawn = true; const b = el(X.doc, 'div', 'b'); fill(b, X2); d.append(b); };
  if (open) { d.open = true; draw(X); }
  d.addEventListener('toggle', () => { if (d.open) draw({ ...X, b: { left: LIMITS.eager } }); });
  return d;
}
const span = (X, cls, text) => (text ? el(X.doc, 'span', cls, text) : null);
const size = (X, n) => span(X, 'z', sizeWords(n));

/** opens(X, n, depth): a container draws open — the root's own sections always (depth 0); below, while small and in budget */
function opens(X, n, depth) {
  if (depth <= 0) return true;
  return n <= LIMITS.openBytes && X.b.left >= n;
}

/** A value under a key: a row (inline) or a fold (a block). */
function keyed(X, key, v, depth) {
  const d = X.doc;
  if (v === null || typeof v !== 'object') {
    if (typeof v !== 'string') { const r = el(d, 'div', 'row'); r.append(el(d, 'span', 'k', keyWords(key)), el(d, 'span', `v ${typeof v === 'number' ? 'num' : 'lit'}`, jsonText(v))); return r; }
    return keyedString(X, key, v, depth);
  }
  if (depth >= LIMITS.depth) return deepText(X, key, v);
  const n = sizeOf(v);
  const arr = Array.isArray(v);
  const h = arr ? null : headOf(v);
  return fold(X, [span(X, 'k', keyWords(key)), h?.title ? span(X, 'h', h.title) : null, span(X, 'gist', gist(v)), size(X, n)], opens(X, n, depth),
    (b, X2) => (arr ? items(X2, b, v, depth + 1) : object(X2, b, v, depth + 1)), depth <= 0 ? 'sec' : '');
}

function keyedString(X, key, s, depth, k = strOf(s, X.jd)) {
  const d = X.doc;
  if (k.kind === 'inline' || k.kind === 'data' || k.kind === 'opaque') {
    const r = el(d, 'div', 'row');
    r.append(key == null ? '' : el(d, 'span', 'k', keyWords(key)), inlineString(X, s, k));
    X.b.left -= Math.min(s.length, 200);
    return r;
  }
  const n = s.length;
  const open = depth === 0 || X.b.left >= Math.min(n, LIMITS.md);
  if (open) X.b.left -= Math.min(n, LIMITS.md);
  return fold(X, [key == null ? null : span(X, 'k', keyWords(key)), k.kind === 'md' ? null : span(X, 'chip', W.jsonIn), span(X, 'gist', k.kind === 'json' ? gist(k.value) : firstLine(s)), size(X, n)], open,
    (b, X2) => b.append(stringBody(X2, s, k, depth)));
}

function inlineString(X, s, k) {
  if (k.kind === 'data') return el(X.doc, 'span', 'v op', `data: ${k.mime}, ${sizeWords(k.size)} (base64)`);
  if (k.kind === 'opaque') return el(X.doc, 'span', 'v op', `${s.slice(0, 24)}… (${sizeWords(s.length)})`);
  return el(X.doc, 'span', 'v str', s);
}

/** A string's body: markdown, a value laid out (JSON in a string), or its text (JSON past the depth cap). */
function stringBody(X, s, k, depth) {
  const d = X.doc;
  if (k.kind === 'json') {
    const box = el(d, 'div', 'pv');
    const X2 = { ...X, jd: X.jd + 1 };
    if (Array.isArray(k.value)) items(X2, box, k.value, depth + 1); else object(X2, box, k.value, depth + 1);
    return box;
  }
  if (k.kind === 'jsontext') return el(d, 'pre', 'txt', s);
  return mdBlock(d, s);
}

/** A value drawn without its key's line (a message's text, a tool's description, a call's arguments). */
function bare(X, box, key, v, depth) {
  if (typeof v === 'string') {
    const k = strOf(v, X.jd);
    if (k.kind === 'inline') { if (v) box.append(mdBlock(X.doc, v)); X.b.left -= v.length; return; } // a short text is a line of prose, no key
    if (k.kind === 'md' || k.kind === 'json' || k.kind === 'jsontext') {
      const n = v.length;
      const open = depth <= 0 || X.b.left >= Math.min(n, LIMITS.md);
      if (!open) { box.append(keyedString(X, key, v, depth, k)); return; }
      X.b.left -= Math.min(n, LIMITS.md);
      if (k.kind !== 'md') { const r = el(X.doc, 'div', 'row'); r.append(el(X.doc, 'span', 'k', keyWords(key)), el(X.doc, 'span', 'chip', W.jsonIn)); box.append(r); }
      box.append(stringBody(X, v, k, depth));
      return;
    }
    box.append(keyedString(X, key, v, depth, k));
    return;
  }
  if (isObj(v) && depth < LIMITS.depth && opens(X, sizeOf(v), depth)) { object(X, box, v, depth); return; }
  box.append(keyed(X, key, v, depth));
}

/** An object's rows (pretty-model.js partsOf), LIMITS.page at a time. */
function object(X, box, v, depth) {
  const parts = partsOf(v);
  paged(X, box, parts, (p, X2) => {
    if (p.as === 'text') { const f = X2.doc.createDocumentFragment(); bare(X2, f, p.key, p.value, depth); return f; }
    if (p.as === 'items') { const f = el(X2.doc, 'div', 'its'); items(X2, f, p.value, depth); return f; }
    if (p.as === 'item') return item(X2, p.value, p.key, depth);
    if (p.as === 'schema') return schema(X2, p.key, p.rows);
    return keyed(X2, p.key, p.value, depth);
  });
}

/** An array's items: numbered, each object with its own heading. */
function items(X, box, arr, depth) {
  paged(X, box, arr, (v, X2, i) => item(X2, v, i, depth));
}

function item(X, v, i, depth) {
  if (!isObj(v) && !Array.isArray(v)) return keyed(X, i, v, depth);
  if (textBlock(v) && strOf(v.text, X.jd).kind !== 'json') { const f = el(X.doc, 'div', 'tb'); bare(X, f, 'text', v.text, depth + 1); return f; } // {type: 'text', text}: its words
  if (depth >= LIMITS.depth) return deepText(X, i, v);
  const n = sizeOf(v);
  const h = Array.isArray(v) ? { title: '', sub: '' } : headOf(v);
  const sh = shapeOf(v);
  return fold(X, [span(X, 'ix', String(i)), span(X, 'h', h.title), span(X, 'sub', h.sub), span(X, 'gist', gist(v)), size(X, n)], opens(X, n, depth),
    (b, X2) => (Array.isArray(v) ? items(X2, b, v, depth + 1) : object(X2, b, v, depth + 1)), sh ? `it ${sh}` : 'it');
}

/** textBlock(v): a content block that is only its text ({type: 'text', text}, and its cache mark) */
const textBlock = (v) => typeof v.text === 'string' && /^(input_|output_)?text$/.test(v.type) && Object.keys(v).every((k) => k === 'type' || k === 'text' || k === 'cache_control');

/** A tool's parameters: name, type, required, description. */
function schema(X, key, rows) {
  const d = X.doc;
  const box = el(d, 'div', 'schema');
  const head = el(d, 'div', 'row');
  head.append(el(d, 'span', 'k', keyWords(key)));
  box.append(head);
  if (!rows.length) { box.append(el(d, 'p', 'note', W.noParams)); return box; }
  const t = el(d, 'table', 'sc');
  const hr = el(d, 'tr');
  for (const c of W.cols) hr.append(el(d, 'th', '', c));
  t.append(hr);
  for (const r of rows) {
    const tr = el(d, 'tr');
    const desc = el(d, 'td', 'd');
    if (r.description) desc.append(mdBlock(d, r.description));
    tr.append(el(d, 'td', 'n', r.name), el(d, 'td', 't', r.type), el(d, 'td', 'r', r.required ? W.required : ''), desc);
    t.append(tr);
    X.b.left -= r.description.length + 40;
  }
  box.append(t);
  return box;
}

/** Deeper than LIMITS.depth: the value's JSON text, closed. */
function deepText(X, key, v) {
  return fold(X, [span(X, 'k', keyWords(key)), span(X, 'gist', W.deep)], false, (b) => b.append(el(X.doc, 'pre', 'txt', jsonText(v, 2))));
}

/** list drawn LIMITS.page at a time; "Show more" draws the next page with a budget of its own. */
function paged(X, box, list, one) {
  let at = 0;
  const next = (X2) => {
    const end = Math.min(list.length, at + LIMITS.page);
    for (; at < end; at++) box.append(one(list[at], X2, at));
    if (at < list.length) {
      const b = el(X.doc, 'button', 'more', W.more(Math.min(LIMITS.page, list.length - at), list.length - at));
      b.type = 'button';
      b.addEventListener('click', () => { b.remove(); next({ ...X, b: { left: LIMITS.eager } }); });
      box.append(b);
    }
  };
  next(X);
}

/**
 * drawPretty(src, doc): the laid-out value as an element. src: a text or a
 * value (sourceOf). A text that isn't JSON is its markdown.
 */
export function drawPretty(src, doc = globalThis.document) {
  const s = src && src.raw && src.kind ? src : sourceOf(src);
  const X = { doc, jd: 0, b: { left: LIMITS.eager } };
  const box = el(doc, 'div', 'pv');
  const v = s.value;
  if (s.kind === 'text' || typeof v === 'string') { box.append(mdBlock(doc, v)); return box; }
  if (Array.isArray(v)) { items(X, box, v, 1); return box; } // (its items as a section's: open while small and in budget)
  if (isObj(v)) {
    const sh = shapeOf(v);
    if (sh) { box.append(item(X, v, '', 0)); return box; } // a message, a tool, a call alone: its heading, open
    object(X, box, v, 0);
    return box;
  }
  box.append(keyed(X, '', v, 0));
  return box;
}

// ---- the pop-up ------------------------------------------------------------------------------

let current = null;

/** copyText(text, host, dlg): the host's copy, else the kit's; a scratch copy inside the dialog when both refuse (a modal makes the rest inert). */
async function copyText(text, o, dlg) {
  if (typeof o.copy === 'function') { try { const r = await o.copy(text); if (r !== false) return true; } catch { /* the kit's, below */ } }
  if (await copyMarkdown(text).catch(() => false)) return true;
  const doc = dlg.ownerDocument;
  const ta = Object.assign(doc.createElement('textarea'), { value: text, readOnly: true });
  ta.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0';
  dlg.append(ta);
  let ok = false;
  try { ta.focus({ preventScroll: true }); ta.select(); ok = doc.execCommand('copy'); } catch { /* none */ }
  ta.remove();
  return ok;
}

/**
 * openPretty(src, o): the pop-up on src (see the header). One at a time: a
 * new one takes the old one's place. → {close(), el: the dialog}
 */
export function openPretty(src, o = {}) {
  const doc = o.doc || (o.from && o.from.ownerDocument) || globalThis.document;
  if (current) current.close();
  const from = o.from || null;
  const host = el(doc, 'div');
  host.setAttribute('data-bx-pretty', '');
  const root = host.attachShadow({ mode: 'open' });
  const style = el(doc, 'style');
  style.textContent = prettyCssText;
  // the house's thin scrollbars: /vendor/bx-scroll.js installs its tracker when imported, so it is asked for here, never at load
  const bars = el(doc, 'style');
  import('/vendor/bx-scroll.js').then((m) => { bars.textContent = m.scrollCssText || ''; }, () => {});
  const dlg = el(doc, 'dialog');
  dlg.setAttribute('aria-labelledby', 'bxp-t');
  const hd = el(doc, 'div', 'hd');
  const ti = el(doc, 'b', 'ti', o.title || W.title);
  ti.id = 'bxp-t';
  const meta = el(doc, 'span', 'meta');
  const seg = el(doc, 'div', 'seg');
  seg.setAttribute('role', 'group');
  seg.setAttribute('aria-label', 'View');
  const bP = el(doc, 'button', 'vp', W.pretty), bR = el(doc, 'button', 'vr', W.raw);
  const bC = el(doc, 'button', 'cp', W.copy), bX = el(doc, 'button', 'x', W.close);
  for (const b of [bP, bR, bC, bX]) b.type = 'button';
  bC.title = W.copyTitle;
  seg.append(bP, bR);
  hd.append(ti, meta, el(doc, 'span', 'sp'), seg, bC, bX);
  const bd = el(doc, 'div', 'bd');
  bd.tabIndex = 0;
  dlg.append(hd, bd);
  root.append(style, bars, dlg);
  doc.body.append(host);

  let s = null, mode = 'pretty', pv = null, rawEl = null, closed = false;
  const show = () => {
    bP.setAttribute('aria-pressed', String(mode === 'pretty'));
    bR.setAttribute('aria-pressed', String(mode === 'raw'));
    if (!s) return;
    if (mode === 'pretty') { pv ||= drawPretty(s, doc); bd.replaceChildren(pv); return; }
    if (!rawEl) {
      const t = s.raw();
      rawEl = el(doc, 'div');
      const pre = el(doc, 'pre', 'raw', t.length > LIMITS.raw ? t.slice(0, LIMITS.raw) : t);
      rawEl.append(pre);
      if (t.length > LIMITS.raw) {
        const b = el(doc, 'button', 'more', W.rawRest(t.length - LIMITS.raw));
        b.type = 'button';
        b.addEventListener('click', () => { pre.textContent = t; b.remove(); });
        rawEl.append(b);
      }
    }
    bd.replaceChildren(rawEl);
  };
  const ready = (v) => {
    if (closed) return;
    s = sourceOf(v);
    meta.textContent = `${s.kind === 'text' || typeof s.value === 'string' ? W.text : W.json}, ${sizeWords(s.kind === 'text' ? s.value.length : s.raw().length)}`;
    show();
  };
  bP.addEventListener('click', () => { mode = 'pretty'; show(); });
  bR.addEventListener('click', () => { mode = 'raw'; show(); });
  bC.addEventListener('click', async () => {
    if (!s) return;
    const ok = await copyText(s.raw(), o, dlg);
    bC.textContent = ok ? W.copied : W.refused;
    setTimeout(() => { bC.textContent = W.copy; }, 1500);
  });
  const handle = {
    el: dlg,
    close() {
      if (closed) return;
      closed = true;
      try { dlg.close(); } catch { /* not open */ }
      host.remove();
      if (current === handle) current = null;
      if (from && from.isConnected && typeof from.focus === 'function') from.focus({ preventScroll: true });
      if (typeof o.onClose === 'function') o.onClose();
    },
  };
  bX.addEventListener('click', () => handle.close());
  dlg.addEventListener('cancel', (e) => { e.preventDefault(); handle.close(); });
  // the host's own keys (the debugger's arrows and letters) are not for while the pop-up is up
  dlg.addEventListener('keydown', (e) => { e.stopPropagation(); if (e.key === 'Escape') { e.preventDefault(); handle.close(); } });
  dlg.addEventListener('click', (e) => { if (e.target === dlg) { const r = dlg.getBoundingClientRect(); if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) handle.close(); } });
  current = handle;
  if (typeof dlg.showModal === 'function') dlg.showModal(); else dlg.setAttribute('open', '');
  bd.focus({ preventScroll: true });
  show();

  let given = src;
  try { if (typeof given === 'function') given = given(); } catch (e) { given = Promise.reject(e); }
  if (given && typeof given.then === 'function') {
    bd.replaceChildren(el(doc, 'div', 'wait bx-working', W.reading));
    given.then(ready, (e) => { if (!closed) bd.replaceChildren(el(doc, 'div', 'err', String(e && e.message ? e.message : e))); });
  } else ready(given);
  return handle;
}

/** prettyButton(get, o): a <button> "Show Pretty" opening get()'s value (o: openPretty's, and className). */
export function prettyButton(get, o = {}) {
  const doc = o.doc || globalThis.document;
  const b = el(doc, 'button', o.className || '', W.button);
  b.type = 'button';
  b.title = W.buttonTitle;
  b.setAttribute('data-pretty', '');
  b.addEventListener('click', (e) => { e.stopPropagation(); openPretty(get, { ...o, from: b }); });
  return b;
}
