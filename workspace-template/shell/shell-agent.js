/**
 * shell-agent.js — the shell's one hook for the workspace agent (D232): the
 * top-bar chip, and the dock beside the canvas.
 *
 * Everything the chip opens is xbind's own chrome, served with xbind
 * (/vendor/bx-agent-dock.js and what it loads): this module only decides
 * whether the chip shows, counts what waits, and makes room. For a person
 * who uses their agent (the state's `ahead`) it makes the dock, closed, once
 * the shell has settled, so that the chip only has to show it (D415): the
 * agent's page is framed in it and waits, asking its backend nothing, until
 * it is on screen. For anyone else nothing of the agent loads until the chip
 * is pressed, and on an xbind from before the workspace agent (no
 * /vendor/agent-chrome-words.js, no /api/xbin/delegate/state) it draws
 * nothing at all.
 *
 *   followAgent(shell)  start: read the state, follow the `delegate` events;
 *                       → stop()
 *   agentChip(shell)    the chip, left of the person's menu: hidden for a person
 *                       with no agent (and for everyone but admins before
 *                       setup — an admin's reads "Set up agent");
 *                       its count is what waits for the person; a pause
 *                       glyph while their agent is paused
 *   agentDock(shell)    the dock, after <main>: it pushes the canvas; on a
 *                       narrow screen it is the whole page
 *   openAgent(shell, {tile})  open it about a tile
 *   agentTileItems(shell, path, items)  the tile menu with "Ask my agent
 *                       about this tile" in it (the last of the tile's own
 *                       lines, before the workspace section):
 *                       the dock, opened about that tile — not where the
 *                       chip is hidden, before setup or while turned off
 *
 * Ctrl+J / ⌘J toggles the dock unless the person is typing somewhere (a
 * terminal, a field): there the keys are theirs. A tile's bx-open-agent
 * (xbin:open-agent, D278) opens it as the chip does.
 *
 * A tile the person's own Apply created opens on the screen in view
 * (D281): the dock says which once the review has closed (bx-agent-created
 * {tiles}: a plan's tile.create lines, or a "Create the tile" they allowed
 * on this page) and openCreated opens each as a click on its sidebar row
 * would — on a Tiled screen tiling.js places it, on a phone it is the tile
 * in front — leaving a tile already on the screen, and the dock, as they are.
 * A screen the Apply's lines made or arranged is shown once this tab has
 * read its layout again (D362, agent-follow.js); a tile such a line places
 * is on that screen, and is not also opened on the one in view.
 */
import { html, nothing } from 'lit';
import { onEvent } from '/vendor/events-socket.js';
import { deepActive } from '/vendor/bx-kit.js';
import { validTile } from './route.js';
import { followApply } from './agent-follow.js';
import { openMobile } from './shell-mobile.js';

const get = (path) => fetch('/api/xbin' + path, { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null)).catch(() => null);

/** shownAlert(a): false for the one alert that only names /xbin/agent (kind agent-page) — for shells without this chip. */
export const shownAlert = (a) => !a || a.kind !== 'agent-page';

export function followAgent(shell) {
  const a = shell._agent = { words: null, state: null, llm: null, open: false, loaded: false, context: null };
  const read = async () => {
    if (!a.words) return;
    [a.state, a.llm] = await Promise.all([get('/delegate/state'), get('/llm')]);
    shell.requestUpdate();
    ahead(shell);
  };
  // xbind's own words for the chip: an xbind without them has no workspace agent, and the shell stays as it was
  import('/vendor/agent-chrome-words.js').then((m) => { a.words = m; read(); }, () => {});
  const off = onEvent((e) => { if (e && e.type === 'delegate') read(); });
  const key = (e) => {
    if (!a.words || !(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey || e.key.toLowerCase() !== a.words.CHOICES.shortcut.key) return;
    const at = deepActive();
    if (at && (at.isContentEditable || /^(input|textarea|select)$/i.test(at.localName) || at.closest?.('.xterm'))) return; // typing: the keys are theirs
    if (!chipOf(shell).shown) return;
    e.preventDefault();
    openAgent(shell, about(shell), !a.open);
  };
  window.addEventListener('keydown', key);
  // a tile's "Open my workspace agent" (xbin:open-agent, D278; <bx-frame> passes it on only for the
  // person's own click in that tile): what the chip does, opening only — nothing where there is no chip —
  // and about nothing: the tile that asked is not made the subject of the person's next message
  const ask = () => { if (chipOf(shell).shown && !a.open) openAgent(shell, null, true); };
  window.addEventListener('bx-open-agent', ask);
  // the tiles the person's own Apply in xbin's review created (D281), and the screen its lines made or arranged (D362):
  // the dock's word, from this page only (agent-follow.js)
  const made = (e) => { followApply(shell, e.detail, { openCreated, openMobile }); };
  window.addEventListener('bx-agent-created', made);
  return () => { off(); window.removeEventListener('keydown', key); window.removeEventListener('bx-open-agent', ask); window.removeEventListener('bx-agent-created', made); };
}

/**
 * openCreated(shell, tiles): open each tile a person's own Apply created on
 * the screen in view, as a click on its sidebar row would, once the shell
 * lists it (a "Create the tile" is made by the agent's call a moment after
 * xbind says its ticket was used: the components are read again, for up to
 * 15 s); the first is brought to the front and into view. A tile already on
 * the screen, or one the person can't list, is left alone.
 */
export async function openCreated(shell, tiles) {
  const want = [...new Set((Array.isArray(tiles) ? tiles : []).filter((p) => typeof p === 'string' && validTile(p)))].filter((p) => !shell._isOpen(p));
  if (!want.length) return;
  const listed = (p) => shell._components.some((c) => c.path === p);
  for (let i = 0; i < 30 && want.some((p) => !listed(p)); i++) {
    if (i) await new Promise((r) => setTimeout(r, 500));
    await shell._load();
  }
  const open = want.filter((p) => listed(p) && !shell._isOpen(p));
  for (const p of open) shell._toggle(p);
  if (!open.length) return;
  shell._routeFocus = { path: open[0], at: null, session: '', tries: 0 }; // to the front and into view, once its card is drawn (shell-route.js)
  shell.requestUpdate();
}

// settled(): the page has loaded and the browser has nothing better to do
const settled = () => new Promise((resolve) => {
  const idle = () => (window.requestIdleCallback ? window.requestIdleCallback(resolve, { timeout: 5000 }) : setTimeout(resolve, 1000));
  if (document.readyState === 'complete') idle(); else window.addEventListener('load', idle, { once: true });
});

// ahead(shell): the dock made, closed, before it is asked for — once, for a person who uses their agent, and not where
// the browser was told to save data
async function ahead(shell) {
  const a = shell._agent;
  if (a.ahead || a.loaded || !a.state?.ahead || navigator.connection?.saveData) return;
  a.ahead = true;
  await settled();
  if (!a.loaded) await loadDock(shell);
}

/** loadDock(shell): xbin's dock (/vendor/bx-agent-dock.js) in this shell, closed until openAgent → false on an older xbind. */
async function loadDock(shell) {
  const a = shell._agent;
  try { await import('/vendor/bx-agent-dock.js'); } catch { return false; }
  if (!a.loaded) { a.loaded = true; shell.requestUpdate(); }
  return true;
}

// what the person has in front when they open the dock: the active tile's window, if any (the page is told: "about <tile>")
// or the window a tile pinned in the top bar has open (D437)
const about = (shell) => { const tile = /^(?:tile|pin):(.+)$/.exec(shell._front ?? '')?.[1]; return tile ? { tile } : null; };

const chipOf = (shell) => {
  const a = shell._agent;
  if (!a || !a.words) return { shown: false };
  return a.words.chip({ state: a.state, llm: a.llm, me: shell._who, count: a.words.needCount(a.state) });
};

/** openAgent(shell, {tile} | {screen} | null, open = true): show the dock (about a tile or a screen, when one is named), or close it. */
export async function openAgent(shell, context = null, open = true) {
  const a = shell._agent;
  if (!a) return;
  if (open && !a.loaded && !(await loadDock(shell))) return; // an older xbind: nothing to open
  a.open = open;
  if (open) a.context = context;
  shell.requestUpdate();
}

export function agentTileItems(shell, path, items) {
  const a = shell._agent, c = chipOf(shell);
  if (!c.shown || !a.words) return items;
  const st = a.words.dockState({ state: a.state, llm: a.llm, me: shell._who });
  if (st === 'setup' || st === 'off') return items; // no agent to ask yet, or none now
  const item = { icon: 'agent', label: 'Ask my agent about this tile', action: () => openAgent(shell, { tile: path }) };
  const at = items.findIndex((x) => x.kind === 'header' && /^(workspace|admin)$/i.test(x.label)); // the tile's own lines end there (D247)
  const out = [...items];
  if (at > 0 && out[at - 1].kind === 'sep') out.splice(at - 1, 0, item); else out.push(item);
  return out;
}

export function agentChip(shell) {
  const c = chipOf(shell), a = shell._agent;
  if (!c.shown) return nothing;
  return html`<button class="chip agent ${a.open ? 'on' : ''}" title=${c.spoken} aria-label=${c.spoken} aria-pressed=${a.open ? 'true' : 'false'}
      @click=${() => openAgent(shell, about(shell), !a.open)}><bx-icon name="agent"></bx-icon>${shell._mobile ? nothing : String(c.label ?? '').replace(/^./, (x) => x.toUpperCase())}${c.paused ? html`<bx-icon name="pause" label="paused"></bx-icon>`
        : c.count ? html`<span class="agent-count" style="display:inline-flex;align-items:center;justify-content:center;min-width:16px;height:16px;padding:0 4px;margin-left:6px;background:var(--bx-warn, #F2994A);color:var(--bx-accent-ink, #0B0C12);font:var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing:var(--bx-tracking-meta, 0.03em)">${c.count}</span>` : nothing}</button>`;
}

// a waiting tile agent (the tray's row, or the agent's page asking): the
// shell lands on the tile and its session as for a link (shell-route.js
// takes bx-open-session; a tile the person doesn't list is refused there)
const openSession = (d) => { if (d && d.tile && d.session) window.dispatchEvent(new CustomEvent('bx-open-session', { cancelable: true, detail: { from: 'agent', tile: d.tile, session: d.session } })); };

// a new session of a tile's own agent with the person's words in its
// composer, unsent (the agent's page: "Hand this to <tile>'s own agent"):
// taken here — the dock shows a plain link to a shell that doesn't — and
// landed on as a session link is, the tile's window opening on a new
// session's launcher (bx-frame open({session: "new", draft}))
const newSession = (e) => {
  const d = e.detail;
  if (!d || !d.tile) return;
  e.preventDefault();
  window.dispatchEvent(new CustomEvent('bx-open-session', { cancelable: true, detail: { from: 'agent', tile: d.tile, session: 'new', draft: typeof d.draft === 'string' ? d.draft : '' } }));
};

export function agentDock(shell) {
  const a = shell._agent;
  if (!a || !a.loaded) return nothing;
  // on a narrow screen the dock is the whole page, over the canvas
  const full = !!shell._mobile;
  // what the dock is told here: its event says anything else only when it opened or closed itself — a dock just made
  // says "closed" once, and a click may have opened it meanwhile
  a.told = a.open;
  return html`<bx-agent-dock ?open=${a.open} ?full=${full} .context=${a.context} style=${full ? 'position:absolute;inset:0;z-index:40' : nothing}
    @bx-agent-dock=${(e) => { if (a.told !== e.detail.open) { a.told = a.open = e.detail.open; shell.requestUpdate(); } }}
    @bx-agent-open-session=${(e) => { openSession(e.detail); if (full) openAgent(shell, null, false); }}
    @bx-agent-new-session=${(e) => { newSession(e); if (full && e.defaultPrevented) openAgent(shell, null, false); }}></bx-agent-dock>`;
}
