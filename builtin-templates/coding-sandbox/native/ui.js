// native/ui.js — what the native view keeps of its own (the model keeps the
// rest, model/app.js): the place it is in, the screens pushed over each
// place, the open sheet and its draft, what is being done and what failed —
// and the helpers its screens share. No lit, no DOM: native.js draws with
// /vendor/xb-native.js, and node tests run it against the fake backend
// (test/native-stub.mjs).
import { html, nothing, native } from '/vendor/xb-native.js';

export const PLACES = ['boxes', 'images', 'settings'];

export const ui = {
  place: 'boxes',                                  // boxes | images | settings (operators have the last two)
  stacks: { boxes: [], images: [], settings: [] }, // the screens pushed over each: {kind, id?, path?, …}
  filter: '',       // whose sandboxes: mine | all ('' until the person chose: mine, or all when none is theirs)
  query: '',        // the list's search
  sheet: null,      // the open sheet: {kind, draft, first, …} (native/sheets.js)
  err: '',          // the last failure: a banner on the screen on top until it is closed
  busy: '',         // what is being done (its button spins)
  refreshing: false,
};

// The model and the repaint, set once by native.js.
export const ctx = { app: null, paint: () => {} };

// --- what this app can draw ------------------------------------------------------

const has = (name, rev) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
// can: the few things an older app lacks and that would send it to the web page.
export const can = {
  chips: () => has('picker', 4), fit: () => (has('sheet', 3) ? 'fit' : 'medium'), tokens: () => has('tokenfield'),
  attach: () => has('button', 6), split: () => has('split', 2), preview: () => has('preview'), toast: () => has('toast'),
  empty: () => has('empty', 2), notice: () => has('notice', 2),
};
export const wide = () => { try { return native.width === 'regular' && can.split(); } catch { return false; } };

// --- moving about -------------------------------------------------------------------

export const stack = () => ui.stacks[ui.place];
export const top = () => stack()[stack().length - 1] || null;
export function push(screen) { stack().push(screen); ui.err = ''; ctx.paint(); }
export function back() { stack().pop(); ui.err = ''; ctx.paint(); }
// select: from a list beside its detail (an iPad) the screen takes the
// detail's place; on a phone it is pushed.
export function select(screen) { if (wide()) stack().length = 0; push(screen); }

// --- doing things ----------------------------------------------------------------------

export function fail(e) { ui.err = String((e && e.message) || e || 'Something went wrong'); native.haptic?.('error'); ctx.paint(); }

// act does one thing a control asked for: busy while it runs; a refusal is a
// banner on the screen. Answers whether it worked.
export async function act(key, fn) {
  ui.busy = key; ui.err = '';
  ctx.paint();
  let ok = true;
  try { await fn(); } catch (e) { ok = false; fail(e); }
  ui.busy = '';
  ctx.paint();
  return ok;
}

// said: a word that something is done, with a way back where there is one.
export function said(text, icon, undo) {
  native.haptic?.('success');
  if (can.toast()) native.toast({ text, icon, ...(undo ? { undo } : {}) }).catch(() => {});
}

// ask: a question with a few answers (null: none of them); an older app has
// no such sheet and answers what is safe to assume.
export async function ask(o, otherwise = null) {
  if (!has('choose')) return otherwise;
  try { return await native.choose(o); } catch { return otherwise; }
}

// --- small pieces of a screen --------------------------------------------------------------

// banner: what went wrong, on the screen on top.
export const banner = () => (ui.err ? html`<section><notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/></section>` : nothing);

// blank: an empty place, with the one button that fills it.
export const blank = (icon, title, label = '', tap = null, more = {}) => (label && can.empty()
  ? html`<empty icon=${icon} title=${title}><button icon=${more.icon ?? nothing} copy=${more.copy ?? nothing} @tap=${tap ?? nothing}>${label}</button></empty>`
  : html`<empty icon=${icon} title=${title}/>`);

export const grey = (n = 4) => html`<stack gap="xl">${Array.from({ length: n }, () => html`<skeleton kind="row"/>`)}</stack>`;

// nextFrame(fn): once, at the next display frame — or within 50 ms where
// frames stall (a hidden runtime document).
export function nextFrame(fn) {
  let done = false;
  const run = () => { if (!done) { done = true; fn(); } };
  if (typeof requestAnimationFrame === 'function') requestAnimationFrame(run);
  setTimeout(run, 50);
}
