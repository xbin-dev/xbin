/**
 * bx-agent-panels.js — the smaller pieces of xbin's chrome for the
 * workspace agent (/vendor/bx-agent-panels.js, D232), each an element the
 * dock (and /xbin/agent) hosts, each reading the document's store
 * (agent-chrome-store.js) — trusted chrome, the person's own session:
 *
 *   <bx-agent-needs>      Approvals, Pending (D250, D412): the one batch of
 *                         what waits for the person, with its count, each
 *                         act once, oldest first, one action each — requests,
 *                         plans and admin changes, a start that failed to
 *                         open (Try again), tile agent sessions that wait —
 *                         and Review all when more than one opens a review.
 *                         `held`: the ids the dock's foot holds while the
 *                         agent's turn runs (D381) — their rows say the
 *                         agent may still change them, and stay live: the
 *                         panel is the way to them whatever the page says.
 *                         A follow-up (a message, a continue) is allowed on
 *                         its row (D251): its chips, its first lines and
 *                         Show all, Send and Deny beside Review… — and so
 *                         is any request whose row shows all it binds
 *                         (D266, agent-row-words.js: Allow once, Start,
 *                         Create the tile, Read this page) — a start whose
 *                         Start accepts the sign-in it names with that
 *                         sign-in's warning on its row (D268); one an older
 *                         xbind filed whose one sign-in decision is the
 *                         saved sign-in's tick with that tick, unticked
 *                         (D267); Deny
 *                         (Reject) is on every row that decides
 *   <bx-agent-approvals>  Approvals, Always allowed: the standing ones, each
 *                         with Take back (the dock puts it under Pending)
 *   <bx-agent-activity>   "What my agent did": the audit log in sentences
 *                         (Changes · Refused · Everything)
 *   <bx-agent-prefs>      what a tile agent the agent starts gets — the coding
 *                         agent, each one's mode and model, what was
 *                         remembered for tiles (D250) —, whether it
 *                         reads the web and uses MCP tools, after how long
 *                         at rest it summarises a conversation (D327), and — for
 *                         admins — the opt-in to proposing admin changes;
 *                         opened from the dock's own menu, never by the
 *                         agent's page, and every control that widens the
 *                         agent's reach armed like Allow (WidenGuard)
 *   <bx-agent-setup>      what the dock shows in place of the agent's page:
 *                         the three setup steps (an admin, before setup),
 *                         not available, turned off, paused, held
 *
 * Events (bubbling, composed): bx-agent-review {kind, id} (a row's
 * Review…), bx-agent-review-all {items: [{kind, id}]} (the batch's Review
 * all), bx-agent-open-session {tile, session} (a waiting session's Open).
 * A panel's title and the way back are the dock's row (agent-dock-head.js).
 */
import { LitElement, html, css, nothing, repeat } from '/vendor/lit-all.min.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import '/vendor/bx-icons.js';
import '/vendor/chat/tip.js'; // data-tip (D414)
import '/vendor/bx-tile-icon.js'; // a standing approval's tile, named with its icon (D369)
import { chromeCss } from '/vendor/agent-chrome-css.js';
import { agentStore } from '/vendor/agent-chrome-store.js';
import { WidenGuard, signinName, noteBox, standingEl } from '/vendor/bx-agent-approve.js';
import { shown, hiddenLine } from '/vendor/agent-shown.js';
import { NOTE, GROUP, pickable, pickSig, barFor, groupsOf, outcome, carries, selectAll, selectThese } from '/vendor/agent-decide-words.js';
import { uncovered, onUnsettled } from '/vendor/agent-armed.js';
import '/vendor/bx-agent-permits.js';
import { standingRow, didByDay, DID_FILTERS, clock, stateWords, setupSteps, SETUP_INTRO, dockState, sessionModes, notOffered, MODE_DEFAULT, netPrefs, CHOICES, stopWords } from '/vendor/agent-chrome-words.js';
import { batch, batchTitle, PENDING_TIP, STANDING_TIP, APPROVALS_DOC, rowText, rowSeen, withSeenText, SHEET, SIGNED_OUT } from '/vendor/agent-start-words.js';
import { rows as needRows } from '/vendor/agent-row-words.js';
import { HOLD } from '/vendor/agent-foot-words.js';
import { IDLE, idleChoice, idlePatch, NUDGE, nudgeOn, nudgePatch, SCREENS, screensOn, screensPatch } from '/vendor/agent-prefs.js';

import { DID_KEPT, DID_TIP } from '/vendor/agent-chrome-words.js';
import { NEVER_TIP } from '/vendor/agent-prefs.js';
import '/vendor/chat/tip.js'; // data-tip (D414): what a setting means, on demand — on the row, so that its control's focus shows it too

const DOC = '/docs/workspace-agent.md';

// an element that draws the store: it subscribes while it is in the page
class StoreView extends LitElement {
  constructor() { super(); this.store = agentStore(); this._off = null; }
  connectedCallback() { super.connectedCallback(); this._off = this.store.subscribe(() => this.requestUpdate()); }
  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); this._off = null; }
  fire(type, detail = {}) { this.dispatchEvent(new CustomEvent(type, { detail, bubbles: true, composed: true })); }
}

// the two parts of the Approvals panel (D412): a heading each, their lists one under the other
const sectionCss = css`.hd { min-height: 36px; box-sizing: border-box; padding: 4px 12px; display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .hd h3 { color: var(--bx-text, #E9EAF0); } .hd .n { color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; } .empty { padding: 4px 12px 12px; }`;

export class BxAgentNeeds extends StoreView {
  static properties = { held: { attribute: false }, // ids of the conversation on screen filed while its turn runs (D381): their rows say so, and stay live
    _err: { state: true }, _busy: { state: true }, _all: { state: true }, _stop: { state: true }, _rowErr: { state: true }, _ticked: { state: true },
    _notes: { state: true }, // _notes: the rows whose "Ask for changes…" is open, id → the words so far (D269)
    _sel: { state: true }, _done: { state: true } }; // _sel: the rows selected, id → what each was selected for (pickSig); _done: a group decision's outcome, as parts
  static styles = [chromeCss, sectionCss, css`:host { display: block; flex: none; }
    .hd .grow { flex: 1; }
    .list > li .tx { display: flex; flex-direction: column; gap: 2px; } .list > li .tx b bx-tile-icon { margin-right: 6px; } .list > li > button { flex: none; }
    /* a row that decides (D266): its actions on one line at its end where the dock is wide, under its text where it is narrow */
    .list > li.dec { flex-wrap: wrap; } .list > li.dec .tx { flex: 1 1 280px; min-width: 0; }
    .list > li.dec .acts { display: flex; gap: 8px; flex-wrap: wrap; justify-content: flex-end; margin-left: auto; align-self: flex-end; }
    .line { overflow-wrap: anywhere; white-space: pre-wrap; }
    pre.body.row { margin: 2px 0 0; white-space: pre-wrap; overflow-wrap: anywhere; max-height: 40vh; overflow: auto; }
    .opening { margin-top: 4px; } .banner { margin: 0 12px 8px; }
    label.tick { display: flex; gap: 6px; align-items: flex-start; margin-top: 4px; } label.tick input { margin-top: 3px; flex: none; }
    .notebox { display: flex; flex-direction: column; gap: 4px; margin-top: 6px; } .notebox textarea { width: 100%; box-sizing: border-box; resize: vertical; min-height: 3.5em; }
    /* a selection (D269): a box at a row's start, the bar over the list, a run of one conversation's requests under one header */
    .list > li > input.pick { flex: none; margin-top: 4px; } .list > li.grp { padding-top: 6px; padding-bottom: 0; border-bottom: 0; }
    .bar { position: sticky; top: 0; z-index: 1; display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 8px 12px; margin: 0 0 8px;
      background: var(--bx-selection, #262C5C); border-top: 1px solid var(--bx-accent, #8C9BFF); border-bottom: 1px solid var(--bx-accent, #8C9BFF); } .bar .grow, .grp .grow { flex: 1; min-width: 0; }
    .bar > .signin { flex: 1 1 100%; display: flex; flex-direction: column; gap: 2px; min-width: 0; } /* the selection's sign-in, before its Allow (D268, D269) */`];

  // _over: the rows whose text box overflows as laid out now (measured after each render and on every resize — a row
  // not measured yet counts as overflowing); _end: the shown-whole rows whose box was scrolled to its end (D252);
  // _stop: xbind's refusal of an Allow sent from a row (the agent stopped meanwhile): no row offers Allow then;
  // _rowErr: {id, text} — why a row's Allow decided nothing (what it showed changed), on that row; _ticked: the rows whose
  // own sign-in tick (D267) their person ticked — row and sign-in, in this element only: never remembered, never ticked
  // for them; the tick answers as the sheet's does (WidenGuard: their own click, a moment after it shows, never Enter)
  constructor() {
    super(); this._err = ''; this._busy = ''; this._all = new Set(); this._shownAt = new WeakMap(); this._order = ''; this._over = new Map(); this._end = new Set(); this._fitsWas = new Map(); this._stop = ''; this._rowErr = null;
    this._ticked = new Set(); this._widen = new WidenGuard(this); this._notes = new Map();
    this._sel = new Map(); this._barAt = performance.now(); this._done = []; this._warnKey = '';
  }
  connectedCallback() {
    super.connectedCallback(); this.store.readSessions();
    this._ro = new ResizeObserver(() => this._measure());
    this._offSettle = onUnsettled(() => { if (this.hasUpdated) this.rearm(); }); // back in front of the person: every row waits again
  }
  disconnectedCallback() { super.disconnectedCallback(); this._ro?.disconnect(); this._ro = null; this._offSettle?.(); this._offSettle = null; }
  /** rearm(): every permission card, and every row's Allow and Deny, waits again (something brought the tray into view — a page's message may). */
  rearm() { for (const p of this.renderRoot.querySelectorAll('bx-agent-permits')) p.rearm(); this._shownAt = new WeakMap(); this._barAt = performance.now(); this._widen.rearm(); this.requestUpdate(); }
  // when each row's Allow and Deny came into view: they answer as Allow on the sheet does — not before CHOICES.armMs.
  // The list changing — a row gone (the agent can withdraw its own request), one come, the order — moves rows under
  // the pointer: every row's buttons, and its sign-in tick, wait again then (D251 review L1)
  willUpdate() {
    const list = batch(this.store), order = list.map((r) => `${r.kind}:${r.id}`).join(' ');
    if (order !== this._order) {
      this._order = order; this._shownAt = new WeakMap(); this._widen.rearm(); this._barAt = performance.now(); // (the bar's Allow waits again too: D269)
      const ids = new Set(list.map((r) => r.id));
      if ([...this._ticked].some((k) => !ids.has(k.split('\n')[0]))) this._ticked = new Set([...this._ticked].filter((k) => ids.has(k.split('\n')[0])));
    }
  }
  // a row's own sign-in tick (D267), by the request and the sign-in it offers: ticked by its person, now
  _tickKey(r) { return r.allow && r.allow.tick ? `${r.id}\n${r.allow.tick.id}` : ''; }
  _isTicked(r) { const k = this._tickKey(r); return !!k && this._ticked.has(k); }
  // Start waits for the tick where the start would begin signed out without it (starting signed out is the sheet's)
  _held(r) { return !!(r.allow && r.allow.tick && r.allow.tick.out && !this._isTicked(r)); }
  _tick(e, r) {
    const k = this._tickKey(r);
    if (!k) return;
    const next = new Set(this._ticked);
    if (e.target.checked) next.add(k); else next.delete(k);
    this._ticked = next;
    // what the row's buttons send changed under them: they wait again, as for any change of the list
    for (const b of this.renderRoot.querySelectorAll(`li[data-id="${r.id}"] button[data-send], li[data-id="${r.id}"] button[data-deny]`)) this._shownAt.delete(b);
  }
  updated() {
    for (const el of this.renderRoot.querySelectorAll('button[data-send], button[data-deny], button[data-deny-note]')) if (!this._shownAt.has(el)) this._shownAt.set(el, performance.now());
    for (const el of this.renderRoot.querySelectorAll('pre[data-inline-text]')) {
      this._ro?.observe(el);
      // an Allow that becomes clickable (its text scrolled to the end, or the box now showing all of it) waits as a new one
      const li = el.closest('li'), fits = el.dataset.fits, send = li.querySelector('button[data-send]');
      if (fits === 'yes' && this._fitsWas.get(li.dataset.id) !== 'yes' && send) this._shownAt.set(send, performance.now());
      this._fitsWas.set(li.dataset.id, fits);
    }
    this._measure();
    this._prune();
  }

  // ---- group decisions (D269): every row that decides has a select box; the bar decides the selected, each as its row would ----

  // what each row may be selected for now (agent-decide-words.js pickable): its own Allow only while all of its text is on screen
  _kinds(list) {
    const out = new Map();
    for (const r of list) {
      const k = pickable(r, this._held(r) ? 'held' : this._sendable(r));
      if (k) out.set(r.id, k);
    }
    return out;
  }
  // a selected row that left the list, lost what it was selected for, or now sends something else drops out — the bar waits again
  _prune() {
    if (!this._sel.size) return;
    const list = needRows(this.store, this._stop), kinds = this._kinds(list);
    const keep = new Map([...this._sel].filter(([id, sig]) => { const r = list.find((x) => x.id === id); return r && kinds.has(id) && (sig === 'deny' ? kinds.get(id) === 'deny' : kinds.get(id) === 'allow' && this._sig(r) === sig); }));
    if (keep.size !== this._sel.size) { this._sel = keep; this._barAt = performance.now(); }
  }
  // the saved sign-in a row's Allow puts into its session (D268, or its row's own tick, D267): '' none. Such a start is
  // selected like any other row — by its box, "Select all", "Select these" — and the bar then says so before its Allow,
  // whose click is the acceptance for each of them ("accepting 6 times is not great", the owner)
  _carries(r) { return carries(r, this._isTicked(r)); }
  // what a selection of r is pinned to: what its own button sends now — with its row's sign-in tick as it stands
  _sig(r) { return pickSig(r) + (this._isTicked(r) ? '\nticked' : ''); }
  _select(rs, on) {
    const list = needRows(this.store, this._stop), kinds = this._kinds(list), next = new Map(this._sel);
    for (const r of rs) {
      const row = list.find((x) => x.id === r.id);
      if (on && row && kinds.has(r.id)) next.set(r.id, kinds.get(r.id) === 'allow' ? this._sig(row) : 'deny'); else next.delete(r.id);
    }
    this._sel = next; this._barAt = performance.now(); this._done = [];
  }
  _barArmed(e) {
    const el = e.currentTarget;
    return e.isTrusted && !this._busy && performance.now() - this._barAt >= CHOICES.armMs && document.hasFocus() && uncovered(el);
  }
  // the bar's Allow or Deny: each selected row decided exactly as its own button would — one ordinary decision at a time,
  // in the list's order; one refused as changed is said by name and the rest are decided
  async _group(e, verb) {
    if (!this._barArmed(e)) return;
    const list = needRows(this.store, this._stop), kinds = this._kinds(list);
    const rs = list.filter((r) => this._sel.has(r.id));
    if (rs.length < 2 || (verb === 'allow' && rs.some((r) => kinds.get(r.id) !== 'allow' || this._sig(r) !== this._sel.get(r.id)))) return;
    // …and the bar's warning as it was drawn, a moment ago at least: the sign-ins this Allow accepts are the ones it named
    if (verb === 'allow' && this._warnOf(list, kinds) !== this._warnKey) { this._barAt = performance.now(); this.requestUpdate(); return; }
    this._busy = 'group'; this._err = ''; this._rowErr = null; this._done = [];
    const results = [];
    for (const r of rs) {
      let res;
      if (verb === 'allow') {
        if (results.some((x) => x.stopped)) { results.push({ verb, title: r.title, ok: false, stopped: true }); continue; }
        const d = this._d(r), shownText = rowSeen(d, this._all.has(r.id)); // (with xbin's standing lines once its text was whole: D270)
        const body = this._isTicked(r) ? r.allow.tick.body : d.body;
        res = await this.store.approve(r.id, d.seenText === false ? body : withSeenText(body, shownText));
      } else res = r.kind === 'changeset' ? await this.store.reject(r.id) : await this.store.deny(r.id);
      results.push({ verb, title: r.title, ok: !!res.ok, changed: !!res.changed, stopped: res.stopped || '', gone: !!res.gone, error: res.ok ? '' : res.error });
      if (res.stopped) this._stop = res.stopped;
    }
    this._busy = '';
    this._sel = new Map(); // (decided, or to look at again: nothing stays selected for a second click)
    this._done = outcome(results); this._barAt = performance.now();
    if (results.some((x) => x.changed)) { await this.store.readRequests(); this._shownAt = new WeakMap(); }
  }
  // the bar's sign-in warning as the selection stands (barFor's signin.key; '' none)
  _warnOf(list, kinds) {
    const b = barFor(list, new Set(this._sel.keys()), kinds, (id) => this._carries(list.find((r) => r.id === id)));
    return b && b.signin ? b.signin.key : '';
  }
  // whether each row's text box overflows as it is laid out now — a row whose text the counting calls whole still
  // offers Show all, not Allow, when its box doesn't show all of it on this screen (D252)
  _measure() {
    let changed = false;
    for (const el of this.renderRoot.querySelectorAll('li[data-id] pre[data-inline-text]')) {
      // (not laid out — the tray hidden: not known to fit, so not offered)
      const id = el.closest('li').dataset.id, over = el.clientHeight === 0 || el.scrollHeight > el.clientHeight + 1;
      if (this._over.get(id) !== over) { this._over.set(id, over); changed = true; }
      if (!over) this._atEnd(el, id);
    }
    if (changed) this.requestUpdate();
  }
  _atEnd(el, id) {
    if (this._end.has(id) || el.scrollTop + el.clientHeight < el.scrollHeight - 2) return;
    this._end = new Set([...this._end, id]);
  }
  // what a row allows, if anything: a follow-up's (inPlace, D251), or another request's that its row shows whole (D266)
  _d(r) { return r.stopped ? null : r.inline || r.allow || null; }
  // a row's state for Allow: 'send' — all of its text is on screen (it fits its box, or it was shown whole and its box
  // scrolled to its end; or it has none); 'scroll' — shown whole in a box that must be scrolled to its end first; 'show' — Show all first
  _sendable(r) {
    const d = this._d(r);
    if (!d) return 'none';
    if (!d.text) return 'send';
    const all = this._all.has(r.id), over = this._over.get(r.id) !== false;
    if (!rowText(d.text, all, d.byXbin).whole) return 'show';
    if (!over) return 'send';
    if (!all) return 'show';
    return this._end.has(r.id) ? 'send' : 'scroll';
  }
  _armedClick(e) {
    const el = e.currentTarget, at = this._shownAt.get(el);
    return e.isTrusted && !this._busy && at != null && performance.now() - at >= CHOICES.armMs && document.hasFocus() && uncovered(el);
  }

  _act(r) {
    if (r.kind === 'session') return this.fire('bx-agent-open-session', { tile: r.tile, session: r.id });
    return this.fire('bx-agent-review', { kind: r.kind === 'retry' ? 'request' : r.kind, id: r.id });
  }

  // Allow on a row (D251, D266): the person's own click, on a button in view for a moment, uncovered, in a window that
  // has their attention — never Enter, never a script. Refused as the sheet's would be, it decides nothing: stopped —
  // why, in the place of every row's Allow; what the row showed changed since — the list read again, and why on the row
  async _send(e, r) {
    const d = this._d(r);
    if (!d || !this._armedClick(e) || this._sendable(r) !== 'send' || this._held(r)) return; // all of it on screen, or no Allow (D251 review H1, D252)
    this._busy = r.id; this._err = ''; this._rowErr = null;
    // with how much of the text was on screen when its person clicked: xbind allows only all of it (D252, D266) — and a
    // start's sign-in as its row's tick stands (D267: the sheet's Start, ticked or not)
    // (a brief's: with xbin's standing lines drawn under it once the text above them was whole, D270)
    const shownText = rowSeen(d, this._all.has(r.id));
    const body = this._isTicked(r) ? r.allow.tick.body : d.body;
    const res = await this.store.approve(r.id, d.seenText === false ? body : withSeenText(body, shownText));
    this._busy = '';
    if (res.ok || res.gone) return;
    if (res.stopped) { this._stop = res.stopped; return; }
    if (res.changed) {
      this._all = new Set([...this._all].filter((x) => x !== r.id)); this._end = new Set([...this._end].filter((x) => x !== r.id));
      this._ticked = new Set([...this._ticked].filter((k) => k.split('\n')[0] !== r.id)); // (ticked for what it showed)
      this._rowErr = { id: r.id, text: res.error };
      await this.store.readRequests();
      this._shownAt = new WeakMap(); // (what it shows now waits as a new row)
      return;
    }
    this._err = res.error;
  }

  // Deny (a plan's or admin changes' Reject) on a row: armed as Allow is — the list may move under the pointer. note: the
  // person's words for their agent, "Deny and tell my agent" (D269)
  async _deny(e, r, note = '') {
    if (!this._armedClick(e)) return;
    this._busy = r.id; this._err = ''; this._rowErr = null;
    const res = r.kind === 'changeset' ? await this.store.reject(r.id, note) : await this.store.deny(r.id, note);
    this._busy = '';
    if (res.ok || res.gone) { const n = new Map(this._notes); n.delete(r.id); this._notes = n; }
    if (!res.ok && !res.gone) this._err = res.error;
  }

  // "Ask for changes…" on a row: its field opens under the row's text (focus in it), or closes
  async _askChanges(r) {
    const n = new Map(this._notes);
    if (n.has(r.id)) n.delete(r.id); else n.set(r.id, '');
    this._notes = n;
    await this.updateComplete;
    if (n.has(r.id)) this.renderRoot.querySelector(`li[data-id="${r.id}"] textarea[data-note]`)?.focus();
  }

  // a row may take words with its Deny: a request's (of a kind this chrome decides), a proposal of the person's own
  _asks(r) {
    if (r.deny === 'Deny' && r.kind === 'request') return true;
    const cs = r.deny === 'Reject' && r.kind === 'changeset' ? (this.store.changesets || []).find((c) => c.id === r.id) : null;
    return !!cs && !cs.from; // (another person's request to an admin: its words would go to no agent of theirs)
  }

  // the row's text: whole when it fits the row (rowText) or once Show all — the goal first, the brief's standing first
  // paragraph after it — else its first lines and how long it is; under it, xbin's standing lines where xbind marked
  // them at a brief's end (D270): one element, closed — not measured, not the row's text
  _inline(r, d) {
    const t = rowText(d.text, this._all.has(r.id), d.byXbin);
    const state = this._sendable(r);
    return html`${d.textLabel ? html`<span class="small muted" data-text-label>${d.textLabel}</span>` : nothing}${hiddenLine(d.text)}<pre class="body row small" data-inline-text data-whole=${t.whole ? 'yes' : 'no'} data-fits=${state === 'send' ? 'yes' : 'no'} tabindex="-1"
        @scroll=${(e) => { const was = this._end.has(r.id); this._atEnd(e.currentTarget, r.id); if (!was && this._end.has(r.id)) this.requestUpdate(); }}>${shown(t.lead)}${t.whole ? '' : '…'}</pre>
      ${t.whole && t.opening ? html`<div class="small muted opening" data-inline-opening>${SHEET.opensWith}${shown(t.opening)}</div>` : nothing}
      ${t.note ? html`<span class="small muted" data-inline-note>${t.note}</span>` : nothing}
      ${d.text ? html`<span class="small">${prettyLink(() => d.text, d.textLabel || 'The text')}</span>` : nothing}
      ${standingEl(d.standing)}
      ${state === 'scroll' ? html`<span class="small muted" data-inline-scroll>Scroll to the end of the text to ${(d.label || 'Send') === 'Send' ? 'send' : 'allow'} it</span>` : nothing}`;
  }

  // Show all: the whole text, in place; Allow comes in its place (armed a moment after it shows)
  async _showAll(e, r) {
    if (!e.isTrusted) return;
    this._all = new Set([...this._all, r.id]);
    await this.updateComplete;
    this.renderRoot.querySelector(`li[data-id="${r.id}"] [data-inline-text]`)?.focus();
  }

  // what a request's own row shows of it beyond the batch's chips (D266): the line drawn whole, its facts, its text
  _shows(r) {
    const a = r.allow;
    if (!a) return r.inline ? this._inline(r, r.inline) : nothing;
    return html`${a.line ? html`<div class="mono small line" data-row-line>${shown(a.line)}</div>` : nothing}
      ${a.parts.length ? html`<span class="parts small muted" data-allow-parts>${a.parts.map((p) => html`<span>${shown(p)}</span>`)}</span>` : nothing}
      ${a.text ? this._inline(r, a) : a.empty ? html`<span class="small muted" data-inline-empty>${a.textLabel}: ${a.empty}</span>${standingEl(a.standing)}` : nothing}
      ${a.tick && !r.stopped ? this._tickLine(r, a.tick) : nothing}
      ${a.signin ? html`<span class="small parts" data-row-signin-with=${a.signin.id}><span class="tag bad"><bx-icon name="warning"></bx-icon>YOUR SIGN-IN</span><b>${a.signin.fact}</b><span class="chip" data-signin-name><bx-agent-signin view="name" sid=${a.signin.id}></bx-agent-signin></span></span>
        <span class="small" data-row-signin-risk>${a.signin.risk}</span>` : nothing}`;
  }

  // a start's one sign-in decision, on its row (D267): the sheet's line and warning, the sign-in named from the person's
  // own list, unticked — and, where it would start signed out without it, that said and Start waiting for the tick
  _tickLine(r, t) {
    const on = this._isTicked(r);
    return html`<label class="tick small" data-row-tick=${t.id}><input type="checkbox" data-row-signin data-widen="on" .checked=${on} ?disabled=${this._busy === r.id}
        @click=${this._widen.click} @keydown=${this._widen.key} @change=${(e) => this._tick(e, r)}>
        <span><b>${t.line}</b> <span class="chip" data-signin-name><bx-agent-signin view="name" sid=${t.id}></bx-agent-signin></span></span></label>
      <span class="small" data-row-tick-warn><span class="tag bad"><bx-icon name="warning"></bx-icon>YOUR SIGN-IN</span> <span>${t.warn}</span></span>
      ${t.out && !on ? html`<span class="small err" data-row-signed-out>${SIGNED_OUT.row(t.out)}</span>` : nothing}`;
  }

  // Deny on the left, the quiet one; Review…; Allow — its kind's own word — the primary on the right (or Show all first)
  _acts(r) {
    const d = this._d(r), state = this._sendable(r), busy = this._busy === r.id;
    const noEnter = (e) => { if (e.key === 'Enter') e.preventDefault(); };
    return html`<span class="acts">${r.deny ? html`<button data-deny data-reject=${r.kind === 'changeset' ? '' : nothing} ?disabled=${busy} @click=${(e) => this._deny(e, r)} @keydown=${noEnter}>${r.deny}</button>` : nothing}
      ${this._asks(r) ? html`<button data-ask-changes aria-expanded=${this._notes.has(r.id) ? 'true' : 'false'} ?disabled=${busy} @click=${() => this._askChanges(r)}>${NOTE.ask}</button>` : nothing}
      <button data-act @click=${() => this._act(r)}>Review…</button>
      ${!d ? nothing : state !== 'show'
        ? html`<button class="primary" data-send data-row-allow=${d.kind} aria-label=${d.spoken || d.label || 'Send'} ?disabled=${busy || state !== 'send' || this._held(r)} @click=${(e) => this._send(e, r)} @keydown=${noEnter}>${d.label || r.action}</button>`
        : html`<button class="primary" data-inline-all @click=${(e) => this._showAll(e, r)}>Show all</button>`}</span>`;
  }

  render() {
    const list = needRows(this.store, this._stop);
    const t = batchTitle(list);
    const stop = list.length ? list[0].stopped : '', w = stop && list.some((r) => r.deny) ? stopWords(stop, 'request') : null;
    // group decisions (D269): what each row may be selected for, the bar over the selection, the runs of one conversation
    const kinds = this._kinds(list), canAllow = selectAll(list, kinds);
    const bar = barFor(list, new Set(this._sel.keys()), kinds, (id) => this._carries(list.find((r) => r.id === id)));
    // the bar's warning came, went, or says another count or sign-in: its buttons wait again (what Allow selected accepts changed)
    const wkey = bar && bar.signin ? bar.signin.key : '';
    if (wkey !== this._warnKey) { this._warnKey = wkey; this._barAt = performance.now(); }
    const sess = (id) => String(((this.store.requests || []).find((x) => x.id === id) || {}).session || '');
    const groups = groupsOf(list, sess), items = [];
    list.forEach((r, i) => { const g = groups.find((x) => x.start === i); if (g) items.push({ group: g }); items.push({ r }); });
    this._picks = list.filter((r) => r.deny).length > 1; // (one row that decides: nothing to select it with)
    const noEnter = (e) => { if (e.key === 'Enter') e.preventDefault(); };
    const barOn = performance.now() - this._barAt >= CHOICES.armMs; // (drawn as waiting; the click is checked again)
    if (bar && !barOn) setTimeout(() => this.requestUpdate(), CHOICES.armMs + 20);
    return html`<div class="hd"><h3 data-batch-title data-tip=${PENDING_TIP} data-tip-doc=${APPROVALS_DOC} tabindex="0">${t.title}</h3>${t.count ? html`<span class="count" data-batch-count>${t.count}</span>` : nothing}
        <span class="grow"></span>
        ${canAllow.length > 1 ? html`<button data-select-all ?disabled=${!!this._busy} @click=${() => this._select(canAllow, true)}>${GROUP.selectAll(canAllow.length)}</button>` : nothing}
        ${t.reviewAll ? html`<button class="primary" data-review-all @click=${() => this.fire('bx-agent-review-all', { items: list.filter((r) => r.review).map((r) => ({ kind: r.kind, id: r.id })) })}>${t.reviewAll}</button>` : nothing}</div>
      ${w ? html`<div class="banner warn stopped" role="status" data-stopped=${stop}><bx-icon name="pause"></bx-icon><span><b>${w.title}.</b> ${w.text} ${w.still}</span></div>` : nothing}
      ${bar ? html`<div class="bar" role="region" aria-label="Selection" data-bar>${bar.signin ? html`<div class="signin" data-bar-signin=${bar.signin.count}>
            <span class="small parts"><span class="tag bad"><bx-icon name="warning"></bx-icon>YOUR SIGN-IN</span><b data-bar-signin-fact>${bar.signin.fact}</b>${bar.signin.ids.map((id) => signinName(id))}</span>
            <span class="small" data-bar-signin-risk>${bar.signin.risk}</span></div>` : nothing}<span class="small grow" data-bar-why>${bar.why}</span>
          <button class="link" data-bar-clear @click=${() => this._select(list, false)}>${GROUP.clear}</button>
          <button data-bar-deny aria-disabled=${barOn && !this._busy ? 'false' : 'true'} @click=${(e) => this._group(e, 'deny')} @keydown=${noEnter}>${bar.deny}</button>
          ${bar.allow ? html`<button class="primary" data-bar-allow aria-disabled=${barOn && !this._busy ? 'false' : 'true'} @click=${(e) => this._group(e, 'allow')} @keydown=${noEnter}>${bar.allow}</button>` : nothing}</div>` : nothing}
      ${this._done.length ? html`<div class="banner" role="status" data-group-done><bx-icon name="info"></bx-icon><span class="parts">${this._done.map((x) => html`<span>${shown(x)}</span>`)}</span></div>` : nothing}
      ${list.length ? html`<ul class="list" aria-label=${t.title}>${repeat(items, (x) => (x.group ? `g:${x.group.ids[0]}` : `${x.r.kind}:${x.r.id}`), (x) => (x.group ? this._groupHead(x.group, list, kinds) : this._row(x.r, kinds)))}</ul>`
        : html`<div class="empty" data-empty>Nothing pending</div>`}
      ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}`;
  }

  // a run of requests of one conversation: one header, its count, and "Select these" (xbind records no turn: no more is claimed)
  _groupHead(g, list, kinds) {
    const rs = selectThese(g, list, kinds);
    return html`<li class="grp" data-group=${g.ids.join(' ')}><span class="small muted grow">${GROUP.from(g.count)}</span>
      ${rs.length > 1 ? html`<button class="link" data-select-group ?disabled=${!!this._busy} @click=${() => this._select(rs, true)}>${GROUP.selectThese}</button>` : nothing}</li>`;
  }

  _row(r, kinds) {
    const k = kinds.get(r.id) || '';
    return html`<li data-kind=${r.kind} data-id=${r.id} class=${r.deny || this._d(r) ? 'dec' : ''}
          data-inline=${(r.inline || r.allow) ? (r.inline || r.allow).kind : nothing}>
        ${r.deny && this._picks ? html`<input type="checkbox" class="pick" data-pick=${k || 'none'} .checked=${this._sel.has(r.id)} ?disabled=${!k || !!this._busy}
          aria-label=${`${GROUP.select}: ${r.title}`} data-tip=${k ? GROUP.select : 'Show all of it to select it'} @change=${(e) => this._select([r], e.target.checked)}>` : nothing}
        <span class="tx">${r.danger ? html`<span class="tag bad" data-row-danger=${r.danger}><bx-icon name="warning"></bx-icon>${r.danger}</span> ` : nothing}<b>${r.title}</b>
          ${(r.allow ? r.allow.chips : r.chips).length ? html`<span class="chips" data-chips>${(r.allow ? r.allow.chips : r.chips).map((c) => html`<span class="chip">${shown(c)}</span>`)}${signinName(r.signInId)}</span>` : nothing}
          ${this._shows(r)}
          ${r.hold ? html`<span class="small" data-row-hold>${r.hold}</span>` : nothing}
          ${this.held && this.held.has(r.id) ? html`<span class="small muted" data-row-held>${HOLD.row}</span>` : nothing}
          ${r.parts.length ? html`<span class="parts small muted" data-parts>${r.parts.map((p) => html`<span>${p}</span>`)}</span>` : nothing}
          ${this._rowErr && this._rowErr.id === r.id ? html`<span class="small err" role="alert" data-row-error>${this._rowErr.text}</span>` : nothing}
          ${this._notes.has(r.id) && this._asks(r) ? noteBox({ id: `note-${r.id}`, text: this._notes.get(r.id), busy: this._busy === r.id, label: r.kind === 'changeset' ? NOTE.reject : NOTE.deny,
            set: (t) => { this._notes = new Map(this._notes).set(r.id, t); }, close: () => this._askChanges(r), send: (e, note) => this._deny(e, r, note) }) : nothing}
          ${r.permits ? html`<bx-agent-permits data-permits .session=${r.id} .agentName=${r.agentName} @bx-agent-permitted=${() => this.store.readSessions()}></bx-agent-permits>` : nothing}</span>
        ${r.deny || this._d(r) ? this._acts(r)
          : r.kind === 'retry' ? html`<button data-retry @click=${() => this.fire('bx-agent-review', { kind: 'request', id: r.id })}>${r.action}</button>`
          : html`<button data-act @click=${() => this._act(r)}>${r.action}</button>`}</li>`;
  }

}

export class BxAgentApprovals extends StoreView {
  static properties = { _busy: { state: true }, _err: { state: true } };
  static styles = [chromeCss, sectionCss, css`:host { display: block; flex: none; border-top: 1px solid var(--bx-border, #33353F); }`];
  constructor() { super(); this._busy = ''; this._err = ''; }
  connectedCallback() { super.connectedCallback(); this.store.readApprovals(); }

  async _take(e, id) {
    if (!e.isTrusted || this._busy) return;
    this._busy = id; this._err = '';
    const r = await this.store.takeBack(id);
    this._busy = '';
    if (!r.ok) this._err = r.error;
  }

  render() {
    const list = this.store.approvals || [];
    return html`<div class="hd"><h3 data-standing-title data-tip=${STANDING_TIP} data-tip-doc=${APPROVALS_DOC} tabindex="0">Always allowed</h3>${list.length ? html`<span class="small n" data-standing-count>${list.length}</span>` : nothing}</div>
      ${list.length ? html`<ul class="list" aria-label="Always allowed">${list.map((a) => { const r = standingRow(a); return html`<li data-id=${a.id} data-scope=${a.scope}>
          <span class="tx"><b>${a.tile && !a.server ? html`<bx-tile-icon tile=${a.tile} size="16"></bx-tile-icon>` : nothing}${r.tile}</b> <span class="mono small muted">${r.path}</span>
            <div>${r.wider ? html`<bx-icon name="warning" label="wider"></bx-icon> ` : nothing}${r.text}</div><div class="small muted"><span class="bx-facts">${[r.since, r.until].filter(Boolean).map((x) => html`<span>${x}</span>`)}</span></div></span>
          <button ?disabled=${this._busy === a.id} @click=${(e) => this._take(e, a.id)}>Take back</button></li>`; })}</ul>`
        : html`<div class="empty" data-empty>Nothing: it asks each time</div>`}
      ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}`;
  }
}

export class BxAgentActivity extends StoreView {
  static properties = { _filter: { state: true }, _rows: { state: true }, _err: { state: true }, _more: { state: true } };
  static styles = [chromeCss, css`:host { display: flex; flex-direction: column; min-height: 0; flex: 1; } .day { padding: 8px 12px 0; } .kept { margin-left: auto; } .when { flex: none; font-variant-numeric: tabular-nums; }`];
  constructor() { super(); this._filter = 'change'; this._rows = null; this._err = ''; this._more = false; }
  connectedCallback() { super.connectedCallback(); this._load(); }

  async _load(before = '') {
    const r = await this.store.audit(before);
    if (!r.ok) { this._err = r.error; this._rows = this._rows || []; return; }
    this._rows = before ? [...(this._rows || []), ...r.calls] : r.calls;
    this._more = r.calls.length >= 200;
  }

  render() {
    const days = didByDay(this._rows || [], this._filter);
    return html`<div class="panel">
      <div class="ph"><div class="seg" role="group" aria-label="Show">${DID_FILTERS.map((f) => html`<button aria-pressed=${this._filter === f.id ? 'true' : 'false'} data-filter=${f.id}
        @click=${() => { this._filter = f.id; }}>${f.label}</button>`)}</div><span class="small muted kept tipped" data-kept data-tip=${DID_TIP} data-tip-doc="/docs/workspace-agent.md#approvals">${DID_KEPT}</span></div>
      <div class="pb">${this._rows == null ? html`<div class="empty">Reading…</div>` : !days.length ? html`<div class="empty" data-empty>Nothing here yet.</div>`
        : days.map((d) => html`<h3 class="day">${d.day}</h3><ul class="list">${d.rows.map((r) => html`<li data-group=${r.group}><bx-icon name=${r.icon}></bx-icon>
            <span class="tx">${r.text}<b>${r.strong}</b>${(r.detail || []).length ? html`<div class="small muted mono" data-detail><span class="bx-facts wrap">${r.detail.map((x) => html`<span>${x}</span>`)}</span></div>` : nothing}</span><span class="when small muted">${r.at ? clock(r.at) : ''}</span></li>`)}</ul>`)}
        ${this._more ? html`<div class="empty"><button @click=${() => this._load(this._rows[this._rows.length - 1].ts)}>Earlier</button></div>` : nothing}
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}</div></div>`;
  }
}

// the coding agents of the start picker: those the person hid (D340) under "Hidden by you", the one picked where it is
function harnessOptions(provs, prefs, cur) {
  const opt = (p) => html`<option value=${p.id} ?selected=${p.id === cur}>${p.name || p.id}</option>`;
  const hidden = (p) => p.id !== cur && !!(prefs && prefs.harnesses && prefs.harnesses[p.id] && prefs.harnesses[p.id].hidden);
  const all = provs || [], hid = all.filter(hidden);
  return html`${all.filter((p) => !hidden(p)).map(opt)}${hid.length ? html`<optgroup label="Hidden by you" data-hidden-by-you>${hid.map(opt)}</optgroup>` : nothing}`;
}

export class BxAgentPrefs extends StoreView {
  // layout="settings": the settings window's section (D341) — each part a
  // row of the window's grid: its name left, its controls and their lines right; the filter hides a part ([data-bxs-hide])
  static properties = { layout: { type: String, reflect: true }, _prefs: { state: true }, _provs: { state: true }, _err: { state: true } };
  static styles = [chromeCss, css`:host { display: flex; flex-direction: column; min-height: 0; flex: 1; } .sec { padding: 12px; display: flex; flex-direction: column; gap: 8px; border-bottom: 1px solid var(--bx-border, #33353F); }
    [data-bxs-hide] { display: none !important; }
    :host([layout="settings"]) { display: block; flex: none; } :host([layout="settings"]) .panel > .pb { overflow: visible; }
    :host([layout="settings"]) .sec { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr); column-gap: 32px; row-gap: 8px; align-items: start; padding: 12px 0; }
    :host([layout="settings"]) .sec:first-child { padding-top: 4px; }
    :host([layout="settings"]) .sec > h3 { grid-column: 1; grid-row: 1; font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);
      font-weight: 600; text-transform: none; color: var(--bx-text, #E9EAF0); }
    :host([layout="settings"]) .sec > :not(h3) { grid-column: 2; justify-self: stretch; }
    :host([layout="settings"]) .sec > select { justify-self: start; } :host([layout="settings"]) label.mode .nm { flex: 0 0 112px; }
    @container (max-width: 560px) { :host([layout="settings"]) .sec { grid-template-columns: minmax(0, 1fr); } :host([layout="settings"]) .sec > h3, :host([layout="settings"]) .sec > :not(h3) { grid-column: 1; grid-row: auto; } }
    label.row { display: flex; gap: 8px; align-items: flex-start; } label.row input { margin-top: 3px; } label.row.sub { padding-left: 24px; }
    label.mode { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; } label.mode .nm { flex: 1 1 120px; min-width: 0; }
    label.mode select, label.mode input { flex: 1 1 160px; min-width: 0; max-width: 100%; } label.mode.sub { padding-left: 16px; }
    .sec > select { align-self: flex-start; min-width: 200px; max-width: 100%; }
    ul.outside { margin: 0 0 0 24px; padding-left: 16px; overflow-wrap: anywhere; }`];
  // what widens the agent's reach — starting without asking, the internet, other tiles' APIs, the admin opt-in — answers
  // only a deliberate click, as Allow does (bx-agent-approve.js WidenGuard)
  constructor() { super(); this._prefs = null; this._provs = []; this._err = ''; this._widen = new WidenGuard(this); }
  connectedCallback() {
    super.connectedCallback();
    this.store.prefs().then((p) => { this._prefs = p || {}; });
    this.store.providers().then((p) => { this._provs = p; });
  }

  async _save(patch, top = false) {
    this._err = '';
    const r = await this.store.setPrefs(top ? patch : { agentSessions: patch });
    if (r.ok) this._prefs = r.prefs; else this._err = r.error;
  }

  async _admin(e) {
    if (!e.isTrusted) return;
    const r = await this.store.setAdminChanges(e.target.checked);
    if (!r.ok) { this._err = r.error; e.target.checked = !e.target.checked; }
  }

  // the web and MCP tools (D239): the person's own toggles, within what the workspace policy allows
  async _net(e, id) {
    if (!e.isTrusted) return;
    this._err = '';
    const r = await this.store.setNet({ [id]: e.target.checked });
    if (!r.ok) { this._err = r.error; e.target.checked = !e.target.checked; }
  }

  // when the agent summarises a conversation that has rested (D327): one choice, saved on change. A value the API set
  // that is none of the choices is one more option, said as it is, and kept until another is picked (agent-prefs.js)
  _idle() {
    const c = idleChoice(this._prefs);
    return html`<div class="sec" data-bxs-row data-idle data-tip=${IDLE.tip} data-tip-doc="${DOC}#context"><h3 id="pidle">${IDLE.title}</h3>
      <select data-idle-compact aria-labelledby="pidle" @change=${(e) => this._pickIdle(e.target)}>
        ${c.options.map((o) => html`<option value=${o.value} ?selected=${o.value === c.value} data-custom=${o.custom ? '' : nothing}>${o.name}</option>`)}</select></div>`;
  }

  // whether it may send its tile agents on after a failure with xbin's own words (D334): on widens what it does
  // unasked, so turning it on answers only a deliberate click, as Allow does; off is saved at once
  _nudge() {
    return html`<div class="sec" data-bxs-row data-nudge><h3 id="pnudge">${NUDGE.title}</h3>
      <label class="row" data-tip=${NUDGE.tip}><input type="checkbox" data-nudge-pref data-widen="on" .checked=${nudgeOn(this._prefs)}
        @click=${this._widen.click} @keydown=${this._widen.key} @change=${(e) => this._pickNudge(e.target)}>
        <span>${NUDGE.label}</span></label></div>`;
  }

  // whether it sees and arranges the person's own screens (D362): on widens what it reads, so turning it on answers
  // only a deliberate click, as the switch above; off is saved at once
  _screens() {
    return html`<div class="sec" data-bxs-row data-screens><h3 id="pscreens">${SCREENS.title}</h3>
      <label class="row" data-tip=${SCREENS.tip}><input type="checkbox" data-screens-pref data-widen="on" .checked=${screensOn(this._prefs)}
        @click=${this._widen.click} @keydown=${this._widen.key} @change=${(e) => this._pickScreens(e.target)}>
        <span>${SCREENS.label}</span></label></div>`;
  }

  async _pickScreens(box) {
    const patch = screensPatch(this._prefs, box.checked);
    if (!patch) return;
    await this._save(patch, true);
    if (this._err) box.checked = screensOn(this._prefs); // not saved: the control says what holds
  }

  async _pickNudge(box) {
    const patch = nudgePatch(this._prefs, box.checked);
    if (!patch) return;
    await this._save(patch, true);
    if (this._err) box.checked = nudgeOn(this._prefs); // not saved: the control says what holds
  }

  async _pickIdle(sel) {
    const patch = idlePatch(this._prefs, sel.value);
    if (!patch) return;
    await this._save(patch, true);
    if (this._err) sel.value = idleChoice(this._prefs).value; // not saved: the control says what holds
  }

  render() {
    const a = (this._prefs && this._prefs.agentSessions) || {};
    const st = this.store.state || {};
    const start = a.start === 'allow' ? 'allow' : 'ask';
    return html`<div class="panel"><div class="pb">
      ${this._prefs == null ? html`<div class="empty">Reading…</div>` : html`
      <div class="sec" data-bxs-row role="radiogroup" aria-labelledby="ps"><h3 id="ps">When my agent wants to start a tile agent</h3>
        <label class="row"><input type="radio" name="start" data-start="ask" .checked=${start === 'ask'} @change=${() => this._save({ start: 'ask' })}><span>Ask me each time</span></label>
        <label class="row" data-tip="With the network below. In any other mode each start still comes to you, and you are told in the chat."><input type="radio" name="start" data-start="allow" data-widen="on" .checked=${start === 'allow'} @click=${this._widen.click} @keydown=${this._widen.key}
          @change=${() => this._save({ start: 'allow' })}>
          <span>Start without asking<div class="small muted">Only in a mode that asks before acting</div></span></label></div>
      <div class="sec" data-bxs-row data-modes><h3 data-tip="What an approval preselects, and what a start without asking runs. A choice you remember for a tile comes first.">Sessions my workspace agent starts</h3>
        <label class="mode"><span class="nm">Coding agent</span>
          <select data-pref-harness aria-label="The coding agent sessions my agent starts run on" @change=${(e) => this._save({ harness: e.target.value || null })}>
            <option value="" ?selected=${!a.harness}>The workspace's default</option>
            ${harnessOptions(this._provs, this._prefs, a.harness)}</select></label>
        ${sessionModes(this._provs, a.modes).map((r) => html`<div class="small muted">${r.name}</div>
          <label class="mode sub"><span class="nm">Mode</span>
          <select data-mode=${r.id} aria-label=${`Mode for ${r.name}`} @change=${(e) => this._save({ modes: { [r.id]: e.target.value || null } })}>
            <option value="" ?selected=${!r.value}>${MODE_DEFAULT}</option>
            ${r.options.map((o) => html`<option value=${o.id} ?selected=${o.id === r.value}>${o.name}</option>`)}</select></label>
          <label class="mode sub" data-tip="Your own sessions of it start on this model too."><span class="nm">Model</span>
            <input data-model=${r.id} aria-label=${`Model for ${r.name}`} placeholder="its default" .value=${((this._prefs.harnesses || {})[r.id] || {}).model || ''}
              @change=${(e) => this._save({ harnesses: { [r.id]: { model: e.target.value.trim() || null } } }, true)}></label>
          ${r.never.length ? html`<div class="small muted" data-never=${r.id}><span class="tipped" data-tip=${NEVER_TIP}>${notOffered(r.never)}</span></div>` : nothing}`)}
        <label class="row"><input type="checkbox" data-net data-widen="off" .checked=${!a.net || a.net === 'none'} @click=${this._widen.click} @keydown=${this._widen.key}
          @change=${(e) => this._save({ net: e.target.checked ? 'none' : null })}><span>Its model only. No internet.</span></label>
        <label class="row"><input type="checkbox" data-api data-widen="on" .checked=${a.api !== false} @click=${this._widen.click} @keydown=${this._widen.key}
          @change=${(e) => this._save({ api: e.target.checked })}><span>Other tiles: it may call the tile APIs its tile is granted</span></label></div>
      ${Object.keys(a.tiles || {}).length ? html`<div class="sec" data-bxs-row data-remembered><h3 data-tip="What you asked an approval to remember. It comes first on that tile's approvals.">Remembered for tiles</h3>
        <ul class="list">${Object.entries(a.tiles).sort(([x], [y]) => x.localeCompare(y)).map(([tile, c]) => html`<li data-tile=${tile}>
          <span class="tx"><b class="mono">${tile}</b><span class="chips">${[c.harness, c.model ? `model ${c.model}` : '', c.mode ? `mode ${c.mode}` : ''].filter(Boolean).map((x) => html`<span class="chip">${x}</span>`)}</span></span>
          <button data-forget=${tile} @click=${() => this._save({ tiles: { [tile]: null } })}>Forget</button></li>`)}</ul></div>` : nothing}
      <div class="sec" data-bxs-row data-net-tools><h3>The web and MCP tools</h3>
        ${netPrefs(st).map((x) => html`<label class="row ${x.sub ? 'sub' : ''}" data-tip=${x.tip} data-tip-doc="${DOC}#the-web-and-mcp-tools"><input type="checkbox" data-net-pref=${x.id} data-widen="on" .checked=${x.on} ?disabled=${!x.allowed}
            @click=${this._widen.click} @keydown=${this._widen.key} @change=${(e) => this._net(e, x.id)}>
          <span>${x.label}${(x.allowed ? x.note : x.why) ? html`<div class="small muted" data-net-note>${x.allowed ? x.note : x.why}</div>` : nothing}</span></label>
        ${x.allowed && x.servers && x.servers.length ? html`<ul class="small outside" data-mcp-servers aria-label="MCP servers outside this workspace">${x.servers.map((s) => html`<li><b>${s.name}</b> <span class="mono muted">${s.host}</span></li>`)}</ul>` : nothing}`)}</div>
      ${this._nudge()}
      ${this._screens()}
      ${this._idle()}
      ${st.canAdminChanges ? html`<div class="sec" data-bxs-row data-admin><h3>Admin changes</h3>
        <label class="row" data-tip="It reads grants, bindings, org shares and limits, and proposes changes in batches. You approve each batch." data-tip-doc="${DOC}#approvals"><input type="checkbox" data-admin-changes data-widen="on" .checked=${!!st.adminChanges} @click=${this._widen.click} @keydown=${this._widen.key}
          @change=${this._admin}><span>Let my agent propose admin changes</span></label></div>` : nothing}`}
      ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
    </div></div>`;
  }
}

export class BxAgentSetup extends StoreView {
  static properties = { _busy: { state: true }, _err: { state: true }, _copied: { state: true } };
  static styles = [chromeCss, css`:host { display: block; padding: 16px 12px; overflow: auto; } .st { display: flex; flex-direction: column; gap: 12px; max-width: 560px; }
    ol { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
    ol > li { display: flex; gap: 12px; align-items: flex-start; padding: 8px 12px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); }
    ol > li.off { opacity: .55; } ol > li .n { flex: none; width: 20px; height: 20px; display: inline-flex; align-items: center; justify-content: center; border: 1px solid var(--bx-border-strong, #666A7E); }
    ol > li.done .n { color: var(--bx-ok, #A3CF5E); border-color: currentColor; } ol > li .tx { flex: 1; min-width: 0; } a { color: var(--bx-link, #8C9BFF); }`];
  constructor() { super(); this._busy = false; this._err = ''; this._copied = false; }

  async _do(e, fn) {
    if (!e.isTrusted || this._busy) return;
    this._busy = true; this._err = '';
    const r = await fn();
    this._busy = false;
    if (r && r.ok === false) this._err = r.error;
  }

  render() {
    const s = this.store, kind = dockState(s);
    if (kind === 'page' || kind === 'hidden') return nothing;
    if (kind === 'setup') {
      const steps = setupSteps(s);
      return html`<div class="st" data-state="setup"><h2>${SETUP_INTRO.title}</h2><p class="muted"><span class="tipped" data-tip=${SETUP_INTRO.tip} data-tip-doc="${DOC}#setting-it-up">${SETUP_INTRO.text}</span></p>
        <ol>${steps.map((x, i) => html`<li class="${x.done ? 'done' : ''} ${x.enabled ? '' : 'off'}" data-step=${x.id} data-tip=${x.tip}>
          <span class="n" aria-hidden="true">${x.done ? html`<bx-icon name="check"></bx-icon>` : i + 1}</span>
          <span class="tx"><b>${x.title}</b>${x.done ? html` <span class="tag ok">${x.tag || 'done'}</span>` : nothing}<div class="small muted">${x.text}</div></span>
          ${!x.action || !x.enabled ? nothing : x.id === 'model' ? html`<a href="/xbin/llm" target="_top">${x.action}</a>`
            : x.id === 'on' ? html`<button class="primary" ?disabled=${this._busy} @click=${(e) => this._do(e, () => s.setWorkspace(true))}>${x.action}</button>`
              : html`<a href="/docs/workspace-agent.md#running-it" target="_blank" rel="noopener">${x.action}</a>`}
          ${(x.choices || []).map((c) => html`<button class=${c.primary ? 'primary' : ''} data-who=${c.who} ?disabled=${this._busy} @click=${(e) => this._do(e, () => s.setWho(c.who))}>${c.label}</button>`)}</li>`)}</ol>
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}</div>`;
    }
    const st = s.state || {};
    const w = stateWords(kind, { admins: st.admins, at: kind === 'paused' ? st.pausedAt : st.workspaceAt, held: st.held, why: st.heldWhy, host: !!(st.locks && st.locks.enabled) });
    const ask = `Could you connect a language model for the workspace agent? (${location.origin}/xbin/llm)`;
    return html`<div class="st" data-state=${kind}>
      <div class="banner ${kind === 'paused' || kind === 'unavailable' || kind === 'held' ? 'warn' : ''}" role="status"><bx-icon name=${kind === 'paused' ? 'pause' : kind === 'soon' ? 'info' : 'warning'}></bx-icon>
        <span><b>${w.title}</b> ${w.text}${w.more ? html`<div class="small">${w.more}</div>` : nothing}</span></div>
      <div class="btns" style="justify-content:flex-start">
        ${kind === 'paused' ? html`<button class="primary" data-resume ?disabled=${this._busy} @click=${(e) => this._do(e, () => s.setPaused(false))}>Resume</button>` : nothing}
        ${kind === 'unavailable' ? html`<button data-copy @click=${() => navigator.clipboard?.writeText(ask).then(() => { this._copied = true; })}>${this._copied ? 'Copied' : 'Copy a message for an admin'}</button>` : nothing}
        ${kind === 'unavailable' || kind === 'held' || kind === 'offline' ? html`<button data-again @click=${() => s.refresh()}>${kind === 'offline' ? 'Try now' : 'Check again'}</button>` : nothing}
      </div>
      ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}</div>`;
  }
}

for (const [name, cls] of [['bx-agent-needs', BxAgentNeeds], ['bx-agent-approvals', BxAgentApprovals], ['bx-agent-activity', BxAgentActivity], ['bx-agent-prefs', BxAgentPrefs], ['bx-agent-setup', BxAgentSetup]]) {
  if (!customElements.get(name)) customElements.define(name, cls);
}
