/**
 * frame-hold.js — the tile window's "Reload held" chip (D344). While a
 * coding agent works on the tile, its saves — the agent's and a person's —
 * wait for the end of its turn to reload and rebuild the tile, once. The
 * chip, on the status bar beside the live reload controls, says so with the
 * number of changed files and offers Reload now: one click, the build now
 * of POST /api/xbin/tile-build (docs/protocol/runtime.md §Build now and the
 * turn hold). It shows while the tile is held and files wait, and goes once
 * the tile is let go (or Reload now built them).
 *
 * State per frame (a WeakMap, as frame-deploy.js keeps its own): GET
 * /api/xbin/tile-build when the window loads its tile's state (loadHold,
 * from frame-launcher.js loadTileState), then the `hold` events
 * (onHoldEvent, from bx-frame's _event). An xbind without the route, or a
 * viewer who may not build the tile, gets no chip. A window on a
 * deployment other than the primary shows none: saves go to live reload's
 * target, which the primary's window speaks for.
 *
 * holdTestApi(f) is the UI harness's handle (frame-testapi.js).
 */
import { html, nothing } from 'lit';
import '/vendor/bx-icons.js';
import { noteSet } from '/vendor/frame-agent-note.js';

const API = '/api/xbin/tile-build';
const per = new WeakMap(); // f → {can, held, changed, sessions, building, busy, error, last}

const stateOf = (f) => per.get(f) || null;

function set(f, patch) {
  per.set(f, { ...(per.get(f) || {}), ...patch });
  f.requestUpdate();
}

// the tile's hold as the API or the event says it
const holdOf = (d) => ({ held: !!d.held, changed: d.changed || 0, sessions: d.sessions || 0, building: !!d.building });

// loadHold(f): read the tile's hold (the window opened, or its tile state
// is read again).
export async function loadHold(f) {
  if (!f.src || f.deployment) return;
  try {
    const r = await fetch(`${API}?tile=${encodeURIComponent(f.src)}`, { credentials: 'same-origin' });
    if (!r.ok) return; // an older xbind, or not this viewer's to build: no chip
    const d = await r.json();
    if (f.isConnected) set(f, { can: true, ...holdOf(d) });
  } catch { /* the chip is a convenience: the reload comes at the turn's end all the same */ }
}

// onHoldEvent(f, e) → whether e was a hold event (applied when it is f's tile's).
export function onHoldEvent(f, e) {
  if (e.type !== 'hold') return false;
  if (e.component === f.src && !f.deployment && stateOf(f)) set(f, holdOf(e.data || {}));
  return true;
}

// holdShown(f): the chip is drawn — the tile is held and files wait, or a
// build now runs.
export function holdShown(f) {
  const s = stateOf(f);
  return !!(s && s.can && s.held && (s.changed > 0 || s.building || s.busy));
}

const firstLine = (s) => String(s || '').trim().split('\n')[0].slice(0, 200);

// reloadNow(f): build and reload the tile now; a failure is said on the
// chip (its tooltip and its colour) and, as for any build, on the frame.
async function reloadNow(f) {
  const s = stateOf(f);
  if (!s || s.busy) return;
  set(f, { busy: true, error: '' });
  try {
    const r = await fetch(`${API}?tile=${encodeURIComponent(f.src)}`, { method: 'POST', credentials: 'same-origin' });
    const b = await r.json().catch(() => ({}));
    if (!r.ok) set(f, { error: b.error || `Reload now didn't work (${r.status}).` });
    else if (!b.ok) set(f, { error: b.phase === 'start' ? `It built, and the backend didn't start: ${firstLine(b.error)}` : `The build failed: ${firstLine(b.error)}` });
    set(f, { last: r.ok ? b : null });
  } catch {
    set(f, { error: 'xbind could not be reached. Check the connection and try again.' });
  } finally {
    set(f, { busy: false });
  }
}

// holdChip(f): the chip and its Reload now, or nothing — the same words in
// the folded bar (its label gives way first, the count and the button never).
export function holdChip(f) {
  if (!holdShown(f)) return nothing;
  const s = stateOf(f);
  const files = s.changed === 1 ? '1 file' : `${s.changed} files`;
  const who = s.sessions > 1 ? `${s.sessions} coding agents work` : 'a coding agent works', set = noteSet(f);
  const more = set ? ` and on ${set.length - 1} more` : ''; // (the person's own session on several tiles)
  const working = s.building || s.busy;
  const title = `${who} on this tile${more}: saves wait for the end of the turn to reload and rebuild it (${files} changed). Reload now builds and reloads it at once.`
    + (s.error ? `\nThe last Reload now: ${s.error}` : '');
  return html`<span class=${'hold' + (working ? ' bx-working' : '') + (s.error ? ' bad' : '')} role="status" title=${title} data-hold>
      <bx-icon name=${s.error ? 'error' : 'pause'}></bx-icon><span class="lbl">Reload held</span><span class="n">${files}</span></span>
    <button class="offer hold-now" ?disabled=${working} title="build and reload this tile now" aria-label="Reload now" @click=${() => reloadNow(f)}>${working ? 'Reloading' : 'Reload now'}</button>`;
}

// holdTestApi(f): what the chip shows, and its one action.
export function holdTestApi(f) {
  const s = () => stateOf(f) || {};
  return {
    get state() { const x = s(); return { can: !!x.can, held: !!x.held, changed: x.changed || 0, sessions: x.sessions || 0, building: !!x.building }; },
    get shown() { return holdShown(f); },
    get busy() { return !!s().busy; },
    get error() { return s().error || ''; },
    get last() { return s().last || null; }, // the last Reload now's result (POST /tile-build's answer)
    reloadNow: () => reloadNow(f),
    load: () => loadHold(f),
  };
}
