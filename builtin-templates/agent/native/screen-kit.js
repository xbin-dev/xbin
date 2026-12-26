// native/screen-kit.js — what every screen pushed over a conversation does
// the same way: it reads once and again when pulled, shows grey rows in the
// place of what comes, says why something failed with a way to try again, and
// takes a change back rather than ask first (a toast's Undo) where the app
// has one. A screen is an entry of ui.stack (native/nav.js): what it loaded,
// and why it could not, lives on the entry.
//
//   can(name, rev)            the app draws `name` at that revision, or has the feature
//   load(s, fn), again(s)     read once; read again (the pull, Try again)
//   waiting(n)                n grey rows (a list screen's own children)
//   failed(s, retry)          the entry's error as a notice (nothing: none)
//   act(s, fn)                run a change: what failed stays on the screen
//   offerUndo(s, text, back, icon)   it is done: say so, with Undo
//   asks(what)                a button's `confirm` where the app can't undo — else nothing
//   runTitle(run), may(run), refreshRun(run), stale(kind, run)
import { html, nothing, native } from '/vendor/xb-native.js';
import { homeOf } from '../model/homes.js';
import { ui, ctx } from './ui.js';

export const can = (name, rev = 1) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
/** narrow(): a phone's width (an app that doesn't say: a phone). */
export const narrow = () => { try { return native.width !== 'regular'; } catch { return true; } };

/** load(s, fn): once, and after again(s). What was read before stays on the screen while it is read again. */
export function load(s, fn) {
  if (s.loaded) return;
  s.loaded = true;
  Promise.resolve().then(() => fn(s)).then(() => { s.err = ''; }, (e) => { s.err = (e && e.message) || String(e); }).finally(() => { s.refreshing = false; ctx.paint(); });
}
export const again = (s) => () => { s.loaded = false; s.refreshing = true; ctx.paint(); };

const skeletons = (n) => Array.from({ length: n }, () => html`<skeleton kind="row"/>`);
/** waiting(n): grey rows in the place of a list's, at once. */
export const waiting = (n = 6) => (can('skeleton') ? skeletons(n) : html`<progress label="Loading…"/>`);
/** reading(lines): grey lines in the place of a text's. */
export const reading = (lines = 8) => (can('skeleton') ? html`<skeleton kind="text" lines=${lines}/>` : html`<progress label="Loading…"/>`);

export const failed = (s, retry = null) => (s.err ? html`<notice tone="danger" text=${s.err} @dismiss=${can('notice', 2) ? () => { s.err = ''; ctx.paint(); } : nothing}>
    ${retry && can('notice', 2) ? html`<button @tap=${retry}>Try again</button>` : nothing}
  </notice>` : nothing);

export const act = (s, fn) => async (...a) => {
  s.err = '';
  try { await fn(...a); } catch (e) { s.err = (e && e.message) || String(e); }
  ctx.paint();
};

const undoes = () => can('toast');
/** offerUndo(s, text, back, icon): `text` in a bar at the foot, and its Undo (back) — a shake, three fingers and ⌘Z too. */
export function offerUndo(s, text, back, icon = nothing) {
  if (!undoes()) return;
  native.toast({ text, ...(typeof icon === 'string' ? { icon } : {}), undo: act(s, back) }).catch(() => {});
}
/** say(text, icon): it worked; nothing to take back. */
export function told(text, icon) {
  if (can('toast')) native.toast({ text, ...(icon ? { icon } : {}) }).catch(() => {});
}
/** asks(confirm): what a button asks first where there is no undo to offer. */
export const asks = (confirm) => (undoes() ? nothing : confirm);

/** runTitle(run): whose this is, under a screen's title: the conversation's name. */
export const runTitle = (run) => { const v = ctx.app.session.merged(run); return (v && v.run.title) || (ctx.app.convs.find(run) || {}).title || nothing; };
/** may(run): may this person change what is the conversation's? (a viewer reads) */
export const may = (run) => { const v = ctx.app.session.merged(run); return !v || ctx.app.rules.access(v).talk; };
/** refreshRun(): the open run's state again after an edit the stream doesn't carry (memory, files): the counts in its menu follow. */
export function refreshRun() {
  const app = ctx.app;
  if (app.sel != null) app.session.refresh(app.sel).then(() => ctx.paint()).catch(() => {});
}
/** stale(kind, run): the screens of that kind read again when they are next drawn. */
export const stale = (kind, run) => { for (const s of ui.stack) if (s.kind === kind && (run === undefined || s.run === run)) s.loaded = false; };
/** uploadTo(run): where the app puts a file it was given for a conversation (a shared one's home: model/homes.js), as a button's `attach`. */
export const uploadTo = (run, from) => ({ method: 'PUT', path: `${ctx.app.base}/runs/${run}/upload?name={name}${homeOf(run) === 'global' ? '&xbin-partition=global' : ''}`, from });
/** drop(s): the entry, and what was pushed over it, off the stack. */
export const drop = (s) => { const i = ui.stack.indexOf(s); if (i >= 0) ui.stack.splice(i); ctx.paint(); };
