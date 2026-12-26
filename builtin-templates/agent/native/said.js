// native/said.js — words taken from a conversation into the next message
// (D425): Quote, "Ask about this" on a selection, the person's own last
// message once more. What is asked about rides over the box as a chip
// (native/box.js) and at the head of the message once it is sent
// (model/quote.js). The caret goes into the box each time.
import { native } from '/vendor/xb-native.js';
import { ctx, draftKey, draftOf, setDraft } from './ui.js';
import { withQuote } from '../model/quote.js';

/** MENU: what a selection in an answer offers beside Copy. */
export const MENU = [{ id: 'ask', label: 'Ask about this', icon: 'chat' }, { id: 'quote', label: 'Quote', icon: 'quote' }];

const quotes = new Map(); // place → what the next message there is about
let carets = 0;
/** caret(): the composer's `focus`: a new word each time something here asks for the caret. */
export const caret = () => (carets ? `say-${carets}` : '');
export function takeCaret() { carets++; ctx.paint(); }

export const quoteAt = (place = draftKey()) => quotes.get(place) || '';
export function dropQuote(place = draftKey()) { quotes.delete(place); ctx.paint(); }

/** ask(text): the next message is about these words: a chip, and the caret. */
export function ask(text) { const t = String(text || '').trim(); if (!t) return; quotes.set(draftKey(), t); takeCaret(); }
/** quote(text): the words themselves in the draft, to answer under. */
export function quote(text) {
  const t = String(text || '').trim();
  if (!t) return;
  const had = draftOf(), q = withQuote(t, '').trimEnd() + '\n\n';
  setDraft(had.trim() ? `${had.trimEnd()}\n\n${q}` : q);
  takeCaret();
}
/** picked(e): a choice from MENU over selected words. */
export const picked = (e) => (e.id === 'quote' ? quote(e.text) : ask(e.text));

/** editAgain(b): the person's own message back in the box; what stood there comes back by the system's undo. */
export function editAgain(b) {
  const had = draftOf(), place = draftKey();
  setDraft(b.text);
  takeCaret();
  if (had.trim()) { try { native.undo('Edit', () => { setDraft(had, place); ctx.paint(); }); } catch { /* an app without it */ } }
}

/** said(text): the message as it is sent: with what it is about. */
export const said = (text, place = draftKey()) => withQuote(quotes.get(place), text);
