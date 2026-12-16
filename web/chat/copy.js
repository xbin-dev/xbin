/**
 * chat/copy.js — a message's Copy as Markdown (/vendor/chat/copy.js): what
 * the button by every message of a transcript puts on the clipboard, and how
 * it gets there. The button itself is the views' (views.js copyView).
 *
 * What is copied is the message's markdown source as plain text — ONE
 * flavour, text/plain — so a paste anywhere, a rich editor too, is the
 * markdown the model (or the person) wrote, never a rendering of it.
 * Copying a selection with Ctrl/⌘+C is the page's own and keeps whatever it
 * does (the agent template sets text and HTML, D199).
 *
 *   messageMarkdown(block)  the markdown of a message block: a person's
 *                           words as they sent them, an answer's source as
 *                           it stands (one still being written: what has
 *                           arrived) — byte for byte; '' for any other kind
 *   joinParts(texts)        the parts of one message — its text that a
 *                           thought or a call split in two — as one text,
 *                           in order, a blank line between them
 *   copyMarkdown(text)      → Promise<boolean>: the text on the clipboard,
 *                           text/plain only. In a tile's frame, which has no
 *                           clipboard of its own, the embedding page writes
 *                           it (xbin.copy({text}): no HTML is sent, so none
 *                           is made); where nothing answers that, and in a
 *                           page of its own (xbind's chrome), the document's
 *                           clipboard, else execCommand('copy') on a scratch
 *                           selection whose copy event sets the text — what
 *                           an http LAN deployment or an unfocused document
 *                           needs. Call it inside the click.
 *   COPY_WORDS              the button's words
 *
 * Pure but for copyMarkdown, which touches the document only when called.
 */

export const COPY_WORDS = Object.freeze({
  label: 'Copy as Markdown',
  done: 'Copied',
  refused: 'Copy refused',
  refusedTitle: 'The clipboard refused it: select the text and press Ctrl+C (⌘C)',
});

/** messageMarkdown(b): the markdown of a message block (user, assistant, draft) as its source holds it; '' otherwise. */
export function messageMarkdown(b) {
  if (!b || (b.kind !== 'user' && b.kind !== 'assistant' && b.kind !== 'draft')) return '';
  return typeof b.text === 'string' ? b.text : '';
}

/** joinParts(texts): one message's parts as one text — each as written, a blank line between two (none doubled). */
export function joinParts(texts) {
  const parts = (texts || []).map((t) => String(t ?? '')).filter((t) => t !== '');
  if (parts.length < 2) return parts[0] || '';
  return parts.map((t, i) => (i < parts.length - 1 ? t.replace(/\n+$/, '') : t)).join('\n\n');
}

// a tile's frame: a page inside another, with the xbin client that hands a copy up to it
const framed = () => { try { return !!globalThis.window && window.parent !== window; } catch { return true; } };

export async function copyMarkdown(text) {
  const t = String(text ?? '');
  if (!t) return false;
  const x = globalThis.xbin;
  if (framed() && x && typeof x.copy === 'function') {
    try { if (await x.copy({ text: t })) return true; } catch { /* refused: the frame's own way below */ }
  }
  try {
    if (globalThis.navigator?.clipboard?.writeText) { await navigator.clipboard.writeText(t); return true; }
  } catch { /* refused (a sandboxed frame, no focus, no permission): the copy command below */ }
  return commandCopy(t);
}

// execCommand('copy') with a copy listener that sets text/plain alone; the person's selection and focus come back
function commandCopy(text) {
  if (typeof document === 'undefined' || !document.body) return false;
  const prev = document.activeElement;
  const sel = document.getSelection();
  const ranges = sel ? [...Array(sel.rangeCount).keys()].map((i) => sel.getRangeAt(i)) : [];
  const ta = Object.assign(document.createElement('textarea'), { value: text, readOnly: true });
  ta.setAttribute('aria-hidden', 'true');
  ta.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;pointer-events:none';
  const onCopy = (e) => { e.stopImmediatePropagation(); e.clipboardData.setData('text/plain', text); e.preventDefault(); };
  document.body.appendChild(ta);
  document.addEventListener('copy', onCopy, true);
  let ok = false;
  try { ta.focus({ preventScroll: true }); ta.select(); ok = document.execCommand('copy'); } catch { /* no command */ }
  document.removeEventListener('copy', onCopy, true);
  ta.remove();
  try {
    if (sel && ranges.length) { sel.removeAllRanges(); for (const r of ranges) sel.addRange(r); }
    if (prev && prev.isConnected && prev.focus) prev.focus({ preventScroll: true });
  } catch { /* fine */ }
  return ok;
}
