/**
 * shell-inbox.js — the shell's one hook for the notification inbox (D347):
 * the top bar's chip, the panel under it and the popups.
 *
 * Everything they draw is xbind's own chrome, served with xbind
 * (/vendor/bx-inbox.js and what it loads; docs/elements.md §The
 * notification inbox): this module loads it, shows the chip once the
 * person's inbox has answered, and lands on a row's place through the
 * shell's own link grammar (route.js). On an xbind from before the inbox
 * (no /vendor/bx-inbox.js), or where the inbox isn't this person's to read
 * (view-as, a store that couldn't open), it draws nothing at all.
 *
 *   followInbox(shell)  start: load xbind's chrome, follow the inbox → stop()
 *   inboxChip(shell)    the chip, left of the workspace agent's: a bell, the
 *                       unread count as an element of its own, the one
 *                       needs-you mark (D313) while a row that waits is unread
 *   inboxLayer(shell)   the panel (on a narrow screen, the page under the top
 *                       bar) and the popups under the chip
 *   openInbox(shell, open = true)
 *   shownAlert(a)       false for the alert that names /xbin/inbox (a shell
 *                       without this chip shows it)
 *   inboxTestApi(shell) the harness's handle (bx-shell's testApi)
 *
 * Opening a row lands where its link says (docs/protocol/notifications.md
 * §Opening a row): c/<tile>/#<frag> — the tile, its page at the fragment;
 * agent/<session> — the session in the tile's window; xbin/agent#… — the
 * workspace agent's dock, on the request, the change set, Needs you or the
 * conversation (#c=); agent-jobs/<job> — the tile's Scheduled tab with
 * that job open (?tile=&job=); xbin/<page> — xbind's page.
 * What the person can't reach says so in the strip a link's does.
 *
 * The panel marks a row whose tile is switched off or no longer a component
 * (D351) from the shell's own list (tileStateOf: the deleted records too,
 * where GET /tiles/deleted gives the person any); opening one lands as any
 * row does, and the route strip says what became of the tile.
 */
import { html, nothing } from 'lit';
import { openAgent } from './shell-agent.js';
import { unlisted } from './menus.js';
import { deletedList } from './shell-mobile.js';

const MODULE = '/vendor/bx-inbox.js';

export function followInbox(shell) {
  const ib = shell._inbox = { m: null, store: null, open: false };
  ib.titleOf = (p) => shell._components.find((c) => c.path === p)?.title || '';
  let off = () => {};
  let stopped = false;
  import(MODULE).then((m) => {
    if (stopped) return;
    ib.m = m;
    ib.store = m.inboxStore();
    try { // the chip's look is xbind's: the bell's count, the needs-you mark
      const sheet = new CSSStyleSheet();
      sheet.replaceSync(m.chipCssText);
      shell.renderRoot.adoptedStyleSheets = [...shell.renderRoot.adoptedStyleSheets, sheet];
    } catch { /* an older browser: the chip unstyled */ }
    ib.store.atSource = (row) => atSource(shell, m.targetOf(row));
    off = ib.store.subscribe(() => shell.requestUpdate());
    ib.store.start();
  }, () => { ib.failed = true; /* an older xbind: no inbox, no chip */ });
  return () => { stopped = true; off(); };
}

// the person is already at a row's source: its tile is the window in front, or (the workspace agent's) its dock is open
function atSource(shell, t) {
  if (document.visibilityState !== 'visible') return false;
  if (t.kind === 'tile') return shell._front === `tile:${t.tile}`;
  if (t.kind === 'wsagent') return !!shell._agent?.open;
  return false;
}

/**
 * shownAlert(a): false for the one alert that only names /xbin/inbox (kind
 * inbox-page, D347) — it is for shells without this chip, which show it by
 * the code every shell has (GET /alerts' message and Dismiss).
 */
export const shownAlert = (a) => !a || a.kind !== 'inbox-page';

export function openInbox(shell, open = true) {
  const ib = shell._inbox;
  if (!ib?.store) return;
  ib.open = open;
  shell.requestUpdate();
}

function closeInbox(shell, how) {
  const ib = shell._inbox;
  if (!ib) return;
  ib.open = false;
  shell.requestUpdate();
  if (how !== 'outside' && how !== 'open') shell.updateComplete.then(() => shell.renderRoot.querySelector('.top button.chip.inbox')?.focus());
}

// a row opened (the panel's or a popup's): land on its place as a link would, taking the event
function land(shell, e) {
  const { target: t } = e.detail || {};
  if (!t) return;
  switch (t.kind) {
    case 'tile':
      shell._routeWant = { screen: '', tile: t.tile, at: t.at ? t.at : null }; // shell-route.js lands, or says why it can't
      break;
    case 'session':
      shell._routeWant = { screen: '', tile: t.tile, at: null, session: t.session };
      break;
    case 'jobs': // as the shell's own ?tile=&job= link: the tile's window, its Scheduled tab, the job open (route.js)
      shell._routeWant = { screen: '', tile: t.tile, at: null, job: t.job };
      break;
    case 'wsagent': {
      if (!shell._agent?.words) return; // no dock in this shell: the link (/xbin/agent…)
      openAgent(shell, null, true).then(() => shell.updateComplete).then(() => {
        const dock = shell.renderRoot.querySelector('bx-agent-dock');
        if (!dock) return;
        if (t.review) dock.review?.(t.review[0], t.review[1]);
        else if (t.view) dock.show?.(t.view);
        else if (t.conversation) dock.conversation?.(t.conversation); // that conversation (D347)
      });
      break;
    }
    default:
      return; // xbind's own pages, and anything else: the link
  }
  e.preventDefault();
  if (shell._inbox) shell._inbox.open = false;
  shell.requestUpdate();
}

// the tiles' states for the panel's marks: (path) → null | {state: disabled | hidden | gone, at?, wipesAt?} — a
// new function whenever the shell's list, the rows or the deleted records change, so the panel draws again
function tileStateOf(shell) {
  const ib = shell._inbox;
  if (!shell._compsLoaded || typeof ib?.m?.targetOf !== 'function') return null;
  const comps = shell._components ?? [], ix = ib.store.inbox;
  const rowsKey = `${ix.rows.size}:${ix.history.size}:${ix.seq}`;
  let memo = ib.ts;
  if (!memo || memo.comps !== comps || memo.rowsKey !== rowsKey) {
    const by = new Map(comps.map((c) => [c.path, c]));
    const missing = new Set();
    for (const r of [...ix.rows.values(), ...ix.history.values()]) { // the tiles the rows lead to (a page's: the row's own)
      const t = ib.m.targetOf(r), p = t.kind === 'tile' || t.kind === 'session' || t.kind === 'jobs' ? t.tile : t.kind === 'page' ? r.tile : '';
      if (p && !by.has(p)) missing.add(p);
    }
    memo = ib.ts = { comps, rowsKey, by, missing: [...missing], recs: null, fn: null };
  }
  const recs = deletedList(shell, 'inbox', memo.missing);
  if (memo.fn && memo.recs === recs) return memo.fn;
  const by = memo.by;
  memo.recs = recs;
  memo.fn = (p) => {
    const c = by.get(p);
    if (c) return unlisted(c) ? { state: c.state } : null;
    let rec = null;
    for (const d of recs) if (d?.tile === p && d.state === 'deleted' && (!rec || Date.parse(d.at) > Date.parse(rec.at))) rec = d;
    // (the record's dates as the panel's words take them: the commit, the wipe's — inbox-model.js goneOf)
    return rec ? { state: 'gone', at: rec.committed || rec.at, wipesAt: rec.wipe?.at || rec.wipesAt, wiping: rec.wipe?.state === 'wiping' } : { state: 'gone' };
  };
  return memo.fn;
}

export function inboxChip(shell) {
  const ib = shell._inbox;
  if (!ib?.store) return nothing;
  const c = ib.store.chip();
  if (!c.shown) return nothing;
  return html`<button class="chip inbox ${ib.open ? 'on' : ''} ${c.needsYou ? 'bx-needs-you' : ''}" data-inbox-chip title=${c.label} aria-label=${c.label}
      aria-haspopup="dialog" aria-expanded=${ib.open ? 'true' : 'false'} @click=${() => openInbox(shell, !ib.open)}><bx-icon name="bell"></bx-icon>${
        c.unread ? html`<span class="inbox-count" data-inbox-count>${c.unread > 99 ? '99+' : c.unread}</span>` : nothing}</button>`;
}

export function inboxLayer(shell) {
  const ib = shell._inbox;
  if (!ib?.store || !ib.store.chip().shown) return nothing;
  return html`<bx-inbox ?open=${ib.open} ?full=${shell._mobile} .titleOf=${ib.titleOf} .tileState=${ib.open ? tileStateOf(shell) : null}
      @bx-inbox-close=${(e) => closeInbox(shell, e.detail?.how)} @bx-inbox-open=${(e) => land(shell, e)}></bx-inbox>
    <bx-inbox-popups ?full=${shell._mobile} ?hidden=${ib.open || !!shell._firstRun} .titleOf=${ib.titleOf}
      @bx-inbox-open=${(e) => land(shell, e)} @bx-inbox-show=${() => openInbox(shell, true)}></bx-inbox-popups>`;
}

export function inboxTestApi(shell) {
  const el = (sel) => shell.renderRoot.querySelector(sel);
  return {
    // 'shown' | 'hidden' (an xbind without the inbox, or not this person's) | 'loading'
    get inboxChip() {
      const ib = shell._inbox;
      if (!ib || ib.failed) return 'hidden';
      if (!ib.m) return 'loading';
      return ib.store.chip().shown ? 'shown' : ib.store.state === 'loading' || ib.store.state === 'idle' ? 'loading' : 'hidden';
    },
    get inboxOpen() { return !!shell._inbox?.open; },
    openInbox: (open = true) => { openInbox(shell, open); return shell.updateComplete; },
    inbox: () => el('bx-inbox')?.testApi() ?? null,
    inboxPopups: () => el('bx-inbox-popups')?.testApi() ?? null,
  };
}
