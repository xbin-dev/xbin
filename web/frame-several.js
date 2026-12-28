/**
 * frame-several.js — sessions on several tiles in the tile window
 * (docs/several-tiles.md). `f` is the BxFrame; the model and the words are
 * several.js's.
 *
 * Starting one: `Add tiles` beside the start screen's heading opens the list
 * of tiles (bx-tile-picker.js); what is ticked there is f._more, and while
 * there is any the heading says how many, the tiles stand under it as chips
 * (tile-chips.js), and every start of the window — a cell, the + menu — is on
 * all of them: once (bx-frame _startKind; the next start is on this tile
 * again, and Last time in the list has them back). From a window whose panes are all taken the
 * + menu's Several tiles opens a start screen over them (openSeveral; Not now
 * puts it away).
 *
 * Its tab is in its first tile's window. In the other tiles' windows it is a
 * row, f._guests: under Running on the start screen and in the + menu
 * (guestRows, guestItems); a press goes to its tab (goTo), and closing this
 * window ends nothing. A past one is resumed there too (resumeThere).
 */
import { html, nothing } from 'lit';
import '/vendor/bx-tile-picker.js';
import '/vendor/tile-chips.js';
import { mountedFrames } from '/vendor/events-socket.js';
import { askOpenSession, loadProviders, providerName } from '/vendor/frame-launcher.js';
import { noteState } from '/vendor/frame-agent-note.js';
import { askHome } from '/vendor/frame-home.js';
import { focusCells } from '/vendor/frame-start.js';
import { isSeveral, isGuest, firstOf, setOf, setName, tilesWord, listWords, baseOf } from '/vendor/several.js';

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };
const moreOf = (f) => f._more || [];

/** startTiles(f): the tiles the next start is on, or null: this window's alone. */
export const startTiles = (f) => (moreOf(f).length ? setOf(f.src, moreOf(f)) : null);

/** setMore(f, tiles): the ticks. What may start on them is asked again (each tile's rules count). */
export function setMore(f, tiles) {
  f._more = [...tiles];
  loadProviders(f);
  f.requestUpdate();
}

// ---- on the start screen ----

/** headWords(f): what the start screen's heading says after "Start a session", and its title. */
export function headWords(f) {
  const tiles = startTiles(f);
  return { several: !!tiles, where: tiles ? setName(tiles) : f.src.split('/').pop() || f.src, title: tiles ? listWords(tiles) : f.src };
}

/** addButton(f): Add tiles, beside the heading. */
export const addButton = (f) => html`<button class="ladd" data-add-tiles title="Start it on more tiles" aria-haspopup="dialog" ?disabled=${!!f._starting} @click=${(e) => openPicker(f, e.currentTarget)}><bx-icon name="grid"></bx-icon><span class="lbl">Add tiles</span></button>`;

/** tileChips(f): the tiles beside this one, on a line of their own. */
export function tileChips(f) {
  const more = moreOf(f);
  if (!more.length) return nothing;
  return html`<bx-tile-chips .tiles=${startTiles(f).slice(1)} ?disabled=${!!f._starting}
    @bx-tile-chip-out=${(e) => setMore(f, more.filter((t) => t !== e.detail.tile))} @bx-tile-chips-more=${(e) => openPicker(f, e.currentTarget)}></bx-tile-chips>`;
}

/** openPicker(f, from): the list of tiles, from the button `from`. */
export function openPicker(f, from) {
  if (f._starting) return;
  f._picker = { from, anchor: from.getBoundingClientRect() };
  f.requestUpdate();
}

/** pickerSheet(f): the list while it is open (drawn in the window's pop, over its panes). */
export function pickerSheet(f) {
  const p = f._picker;
  if (!p) return nothing;
  const shut = (e) => {
    const start = e.detail.done && moreOf(f).length; // done: Enter starts, on the cell started last; else back on the button
    f._picker = null;
    // opened for it alone, and nothing was ticked: the start screen it brought goes too
    if (f._handoff?.several && !moreOf(f).length) f._handoff = null;
    f.requestUpdate();
    f.updateComplete.then(() => { const b = p.from?.isConnected ? p.from : f.renderRoot?.querySelector('[data-add-tiles]'); if (start) focusCells(f, b); else b?.focus({ preventScroll: true }); });
  };
  return html`<bx-tile-picker first=${f.src} .ticked=${moreOf(f)} .anchor=${p.anchor} ?sheet=${SHEET.matches}
    @bx-tile-picker-change=${(e) => setMore(f, e.detail.ticked)} @bx-tile-picker-close=${shut}></bx-tile-picker>`;
}

/** openSeveral(f): a start on several tiles from the + menu: the start screen there is, else one over the panes — and the list. */
export async function openSeveral(f) {
  const button = () => f.renderRoot?.querySelector('[data-handoff] [data-add-tiles]') || f.renderRoot?.querySelector(`.pane[data-pane="${f._ide.focus}"] [data-add-tiles]`);
  if (!button()) { f._handoff = { draft: '', several: true }; await f.updateComplete; }
  const b = button();
  if (b) openPicker(f, b);
}

// ---- the sessions of other tiles that work here too ----

const STATES = { answer: ['needs you', 'bx-needs-you'], signin: ['sign in', 'bx-needs-you'], working: ['working', 'bx-working agent'], error: ['failed', ''] };

/** guestRows(f) → [{row, name, agent, tiles, state, mark, title}]: them, as the start screen and the + menu say them. */
export function guestRows(f) {
  return (f._guests || []).filter((r) => !r.parent).map((r) => { // (a sub-agent of one is in its parent's window)
    const agent = r.kind === 'agent' ? providerName(f, r.provider) : 'Bash';
    const [state, mark] = STATES[r.kind === 'agent' ? noteState(f, r.id) : ''] || [r.kind === 'agent' ? 'idle' : 'running', ''];
    return { row: r, name: r.name || setName(r.tiles), agent, tiles: tilesWord(r.tiles.length), state, mark, title: `${r.name || setName(r.tiles)}\n${agent}, in ${baseOf(firstOf(r))}’s window\n${listWords(r.tiles)}` };
  });
}

/** guestList(f): Running, on the start screen. */
export function guestList(f) {
  const rows = guestRows(f);
  if (!rows.length) return nothing;
  return html`<div class="lrecent" data-guests>
    <div class="lsec" role="heading" aria-level="2">Running</div>
    <div class="lrows">${rows.map((g) => html`<div class=${`lrow ${g.mark}`} data-session=${g.row.id}>
      <button class="lopen" title=${g.title} @click=${() => goTo(f, g.row)}>
        <span class="lname">${g.name}</span><span class="lsub la">${g.agent}</span><span class="lsub lt6">${g.tiles}</span><span class="lsub lg">${g.state}</span></button>
      <span class="lr"><button class="lresume" @click=${() => goTo(f, g.row)}>Open</button></span></div>`)}</div>
  </div>`;
}

/** guestItems(f): …and in the + menu. */
export const guestItems = (f) => guestRows(f).map((g) => ({ label: g.name, icon: g.row.kind === 'agent' ? 'agent' : 'terminal', badge: g.tiles, hint: g.state, action: () => goTo(f, g.row) }));

/** goTo(f, row): the session's tab, in its first tile's window. → whether somebody took it. */
export const goTo = (f, row) => new Promise((done) => { askOpenSession(f, { tile: firstOf(row), session: row.id }, done); });

/**
 * resumeThere(f, row): a past session whose tab belongs in another tile's window is resumed there: started here, with
 * the tiles xbind kept for it, and shown where its tab is. → why it couldn't, or ''.
 */
export async function resumeThere(f, row) {
  try {
    const r = await fetch('/api/xbin/term/sessions', { method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ cwd: firstOf(row), kind: 'agent', provider: row.provider, resume: row.id, vm: row.vm || undefined }) });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || `it could not be resumed (${r.status})`);
    await goTo(f, { id: j.id, cwd: j.cwd, tiles: j.tiles || row.tiles });
    return '';
  } catch (e) {
    const why = String(e.message || e);
    f._confirm('The session could not be resumed', why, 'OK');
    return why;
  }
}

/**
 * tileWindow(f, tile): the window of another of the session's tiles: its card brought into sight by the shell
 * (bx-open-tile), where there is one that does, and its window opened; else the link to the tile.
 */
export async function tileWindow(f, tile) {
  if (tile === f.src) { f._front(); return true; }
  const there = () => [...mountedFrames].find((x) => x.src === tile && !x.deployment && typeof x.open === 'function' && !x.hasAttribute('docked'));
  const ev = new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile } });
  const taken = !window.dispatchEvent(ev);
  for (let i = 0; i < 40; i++) { // (the shell draws the card first; as long as it waits for one itself)
    const x = there();
    if (x) { x.open(); return true; }
    if (!taken) break;
    await new Promise((r) => setTimeout(r, 100));
  }
  if (!taken) location.assign(`${location.pathname}?tile=${encodeURIComponent(tile).replace(/%2F/gi, '/')}`);
  return false;
}

// ---- a session's own Add tiles ----

/** addTilesTo(f, i, anchor): the list of tiles for session tab i, its own ticked (its element in the head has it: bx-session-tiles.js). */
export function addTilesTo(f, i, anchor = null) {
  const t = f._sessions[i];
  if (!t || t.ended || t.history) return;
  if (i !== f._active) f._setActive(i);
  f.updateComplete.then(() => {
    const el = t.kind === 'agent' ? f.renderRoot.querySelector(`bx-agent[data-key="${t.key}"]`)?.renderRoot?.querySelector('bx-session-tiles') : f.renderRoot.querySelector('.status bx-session-tiles');
    el?.add(anchor || f.renderRoot.querySelector('.status')?.getBoundingClientRect());
  });
}

/** restartShell(f, cur, {tiles, what}): a shell on the tiles it was given: a new one, as any of its settings' changes (the window asks). */
export async function restartShell(f, cur, { tiles, what }) {
  const i = f._sessions.findIndex((t) => t.key === cur.key);
  if (i < 0 || (await askHome(f, undefined, tiles.length > 1 ? tiles : null)) === false) return;
  await f._respawn(i, { tiles: tiles.length > 1 ? tiles : undefined }, what);
}

/** isElsewhere(f, row): a row of this window whose tab is in another tile's. */
export const isElsewhere = (f, row) => isSeveral(row) && isGuest(row, f.src);

/** severalTestApi(f): the harness's handle. */
export function severalTestApi(f) {
  return {
    get tiles() { return startTiles(f); },
    get picker() { return f.renderRoot.querySelector('bx-tile-picker')?.testApi() ?? null; },
    get guests() { return guestRows(f).map(({ row, ...g }) => ({ id: row.id, ...g })); },
    get chips() { const c = f.renderRoot.querySelector('bx-tile-chips'); return c ? [...c.renderRoot.querySelectorAll('.c')].filter((x) => !x.hidden).map((x) => x.dataset.tile) : []; },
    addTiles: () => f.renderRoot.querySelector('[data-add-tiles]')?.click(),
    menu: () => openSeveral(f),
    set: (tiles) => setMore(f, tiles),
    goTo: (id) => { const r = (f._guests || []).find((x) => x.id === id); return r ? goTo(f, r) : false; },
  };
}
