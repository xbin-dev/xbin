// native/caps.js — what the app that draws this view can do, asked in one
// place. An app of this generation (vocabulary: `steps`, `dock`, a composer
// in a box, a row's live mark) gets the screens as they are now: four places
// in a bar of tabs, plain lists, chips. One from before them gets the view it
// had: the conversation list as the root, the rest behind its ⋯.
import { html, native, nothing } from '/vendor/xb-native.js';

/** rev(name, n): the app draws primitive (or knows feature) `name` at revision n or later. */
export function rev(name, n = 1) {
  try { return !!native.supports?.(name, n); } catch { return false; }
}

/** since(name, n, value): a prop's value where the app draws `name` at revision n or later, else nothing: a prop it doesn't know would cost it the view. */
export const since = (name, n, value) => (rev(name, n) ? value : nothing);

/** waitingTpl(n): n grey rows, where what is read will stand. */
export const waitingTpl = (n) => (rev('skeleton') ? Array.from({ length: n }, () => html`<skeleton kind="row"/>`) : html`<progress label="Loading…"/>`);

/** modern(): the app has the controls these screens are made of. */
export const modern = () => rev('steps') && rev('dock') && rev('tabs') && rev('row', 6) && rev('picker', 4);

/** folds(): …and those of a conversation: a turn's work on a line, what waits docked, the message box (D425, D426). */
export const folds = () => modern() && rev('transcript', 5) && rev('toolcard', 3) && rev('composer', 5);

/** wideNow(): the app told a regular width (xbin.native.width: an iPad, an open Duo). */
export function wideNow() {
  try { return native.width === 'regular'; } catch { return false; }
}

/** toast(o): a word that it worked, with a way back (undo) — nothing from an app without it. */
export function toast(o) {
  if (!rev('toast')) return false;
  try { Promise.resolve(native.toast(o)).catch(() => {}); return true; } catch { return false; }
}
