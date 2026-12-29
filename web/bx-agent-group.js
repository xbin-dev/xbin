/**
 * bx-agent-group.js — <bx-agent-group>, ONE approval for several of the
 * workspace agent's requests that wait at once (/vendor/bx-agent-group.js;
 * the dock's foot and /xbin/agent draw it where <bx-agent-approve docked>
 * would show the first of them). Trusted chrome, like the sheet: drawn from
 * xbind's own reading of each request (the store's GET /delegate/requests),
 * never from the agent's page; the agent's own words only in the labelled
 * quote of an opened line.
 *
 * The rules are /vendor/agent-group-words.js's (what goes in, what starts
 * ticked or held, the standing choices, what is sent); the guard is the
 * sheet's: Allow and each standing choice answer only the person's own
 * click (isTrusted), on a window that has their attention, with nothing
 * over it, CHOICES.armMs after it appeared and after anything it stands for
 * changed — a tick, a line opened, a request that arrived meanwhile (marked
 * new) — never Enter. Allow sends, one by one and oldest first, exactly
 * the lines ticked and armed at the click, each the sheet's own once; a line
 * left unticked waits; Deny all denies only lines on screen ARM_MS; a line's
 * own Deny denies it; × and Esc decide nothing. "Always, every change to
 * <tile>" goes through the sheet's own second step (widerWords).
 *
 *   properties  requests   xbind's rows of what waits here (two or more groupable, oldest first)
 *               person     who is asked
 *               hold       the agent's turn that filed them still runs (D381): shown, each line
 *                          openable (▸), but Allow N, Deny all, the standing choices, each
 *                          line's Deny and tick wait, disabled in their places under one line
 *                          (heldLine); when it lifts everything waits CHOICES.armMs again
 *   methods     rearm()    everything waits again
 *               holding    a decision is under way
 *               focusHeading()
 *   events      bx-agent-group-done {ids, verdict: 'decided' | 'later'}
 */
import { LitElement, html, css, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { chromeCss } from '/vendor/agent-chrome-css.js';
import { agentStore } from '/vendor/agent-chrome-store.js';
import { uncovered, onUnsettled } from '/vendor/agent-armed.js';
import { heldLine, described } from '/vendor/bx-agent-approve.js';
import { shown, hiddenLine } from '/vendor/agent-shown.js';
import { sends, undoWords, widerWords, levelWords, DURATIONS, BACK_TIP, CHOICES, stopRefusal, READ_WEB } from '/vendor/agent-chrome-words.js';
import { groupView, onceBody, standingBody, readsWeb, GROUP } from '/vendor/agent-group-words.js';

// what the group keeps between draws — the person's ticks, the lines opened, when each line was first shown — one per
// document, not per element: the foot draws a new element when what it shows moves on (an Allow decided some), and a
// tick the person took away must never come back by itself. A group with none of the last one's lines starts afresh.
let kept = { open: {} };
const keptFor = (requests) => {
  const ids = (requests || []).map((r) => r.id);
  if (kept.lines && !ids.some((id) => kept.lines.includes(id))) kept = { open: {} };
  kept.lines = ids;
  return kept;
};

export class BxAgentGroup extends LitElement {
  static properties = { requests: { attribute: false }, person: { type: String }, hold: { type: Boolean, reflect: true }, _busy: { state: true }, _err: { state: true }, _wider: { state: true } };

  static styles = [chromeCss, css`
    :host { display: flex; flex-direction: column; min-height: 0; }
    .sheet { display: flex; flex-direction: column; min-height: 0; flex: 1 1 auto; background: var(--bx-panel-2, #262730); border-top: 2px solid var(--bx-text, #E9EAF0); }
    .in { display: flex; flex-direction: column; gap: 8px; padding: 10px 12px; overflow: auto; min-height: 0; }
    h2[tabindex]:focus, h2[tabindex]:focus-visible { outline: none; }
    ul { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--bx-border, #33353F); }
    li { border-bottom: 1px solid var(--bx-border, #33353F); padding: 2px 0; }
    li.late { box-shadow: -6px 0 0 -3px var(--bx-accent, #8C9BFF); }
    .row { display: flex; align-items: center; gap: 6px; min-height: 30px; min-width: 0; }
    .row input { flex: none; margin: 0 2px; }
    .row .t { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .row .a { flex: 1 1 0; min-width: 8ch; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bx-muted, #A3A6B6); }
    .row button { flex: none; min-height: 26px; padding: 1px 8px; }
    .row .more { border-color: transparent; background: none; padding: 1px 4px; }
    .new { flex: none; font-weight: 600; color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border-radius: var(--bx-radius, 2px); padding: 0 5px; }
    .warnic { flex: none; color: var(--bx-danger, #FF7A7A); }
    .webic { flex: none; color: var(--bx-warn, #F2994A); }
    .sub { padding: 0 0 4px 26px; display: flex; flex-direction: column; gap: 4px; min-width: 0; }
    pre.inline { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
    .detail { padding: 4px 0 8px 26px; display: flex; flex-direction: column; gap: 6px; min-width: 0; }
    .detail pre.body { max-height: 240px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; margin: 0; }
    .foot { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 8px 12px; border-top: 1px solid var(--bx-border, #33353F); }
    .foot .primary { margin-left: auto; }
    button[aria-disabled="true"] { opacity: .55; cursor: default; }
    .dur { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  `];

  constructor() {
    super();
    this.requests = []; this.person = ''; this.hold = false; this._busy = false; this._err = ''; this._wider = null;
    this._st = kept; this._settled = 0; this._timer = 0; this.store = agentStore();
  }

  connectedCallback() {
    super.connectedCallback();
    this._settled = performance.now();
    this._offSettle = onUnsettled(() => this.rearm()); // the person's attention back, the dock opened: everything waits again
  }
  disconnectedCallback() { super.disconnectedCallback(); clearTimeout(this._timer); this._offSettle?.(); }

  // held, or alive again (D381): everything waits CHOICES.armMs from the moment it can be clicked
  willUpdate(ch) { if (ch.has('hold') && ch.get('hold') !== undefined) { this._settled = performance.now(); this._wider = null; } }

  /** rearm(): every control waits again. */
  rearm() { if (!this.isConnected) return; this._settled = performance.now(); this.requestUpdate(); }
  get holding() { return this._busy; }
  async focusHeading() { await this.updateComplete; this.renderRoot.querySelector('h2')?.focus(); }

  _view(now = performance.now()) {
    this._st = keptFor(this.requests);
    this._st.settledAt = this._settled; // (this element's own appearance, or the attention back: everything waits from then)
    return groupView(this.requests || [], this._st, now);
  }

  // the person's own click on a control nothing covers, the window theirs (and attended ARM_MS: agent-armed.js)
  _may(e) { return !!e && e.isTrusted && !this._busy && !this.hold && document.hasFocus() && uncovered(e.currentTarget); }
  _key = (e) => {
    if (e.key === 'Escape') { e.preventDefault(); this._later(); return; }
    if (e.key === 'Enter' && e.target instanceof HTMLElement && e.target.matches('button[data-allow], button[data-always], button[data-wider-allow]')) e.preventDefault(); // Enter never allows
  };

  _req(id) { return (this.requests || []).find((r) => r.id === id); }

  // decide ids one by one, oldest first, each with send(req): the first answer wins — one decided meanwhile is passed by;
  // a stop or a change xbind reports ends the run and says why (what it shows is read again by the dock)
  async _decide(ids, send) {
    if (this._busy || !ids.length) return;
    this._busy = true; this._err = '';
    const done = [];
    for (const id of ids) {
      const req = this._req(id);
      if (!req) continue;
      const r = await send(req);
      if (r.ok || r.gone) { done.push(id); continue; }
      this._err = r.stopped ? r.stopped : r.error || 'it could not be sent';
      break;
    }
    this._busy = false;
    if (done.length) this.dispatchEvent(new CustomEvent('bx-agent-group-done', { detail: { ids: done, verdict: 'decided' }, bubbles: true, composed: true }));
    this.rearm();
  }

  _allow = (e) => {
    if (!this._may(e) || stopRefusal(this.store.state)) return;
    const v = this._view();
    if (v.allow.armed) this._decide(v.allow.pids, (req) => this.store.approve(req.id, onceBody(req)));
  };
  _denyAll = (e) => { if (e && e.isTrusted && !this.hold) this._decide(this._view().deny.pids, (req) => this.store.deny(req.id)); };
  _denyOne(e, id) { if (e && e.isTrusted && !this.hold) this._decide([id], (req) => this.store.deny(req.id)); }
  _always(e, key) {
    if (!this._may(e) || stopRefusal(this.store.state)) return;
    const a = this._view().standing.find((x) => x.key === key);
    if (a && a.armed) this._decide([a.via.pid], (req) => this.store.approve(req.id, standingBody(req, 'call')));
  }
  _tile(e, key) { // the wider choice: the sheet's own second step, armed anew
    if (!this._may(e)) return;
    const t = this._view().tiles.find((x) => x.key === key);
    if (t && t.armed) { this._wider = { ...t, duration: CHOICES.duration.tile, at: performance.now() }; this.rearm(); }
  }
  _widerAllow = (e) => {
    const w = this._wider;
    if (!w || !this._may(e) || stopRefusal(this.store.state) || performance.now() - Math.max(w.at, this._settled) < CHOICES.armMs) return;
    this._wider = null;
    this._decide([w.via], (req) => this.store.approve(req.id, standingBody(req, 'tile', w.duration)));
  };
  _later() { this.dispatchEvent(new CustomEvent('bx-agent-group-done', { detail: { ids: (this.requests || []).map((r) => r.id), verdict: 'later' }, bubbles: true, composed: true })); }
  _tick(id, on) { this._st.ticks[id] = on; this.requestUpdate(); }
  _open(id) { this._st.open[id] = !this._st.open[id]; this.requestUpdate(); }

  render() {
    // (one the foot already let go of draws nothing: its view would move the document's kept state — Allow's key and when
    // it changed — under the group that is shown, which then never arms; a decision it awaited ends after it left)
    if (!this.isConnected) return nothing;
    const now = performance.now(), v = this._view(now);
    if (v.lines.length < 2) return nothing;
    const wAt = this._wider ? Math.max(this._wider.at, this._settled) + CHOICES.armMs : null; // (the second step arms on its own clock)
    const next = [v.armsAt, wAt].filter((x) => x != null && x > now).sort((a, b) => a - b)[0];
    if (next != null) { clearTimeout(this._timer); this._timer = setTimeout(() => this.requestUpdate(), next - now + 5); }
    const stop = stopRefusal(this.store.state), n = v.lines.length, tiles = new Set(v.lines.map((l) => l.req.tile)).size;
    const dis = (armed) => (armed && !this._busy && !stop && !this.hold ? 'false' : 'true');
    const hold = this.hold, by = described(hold);
    return html`<div class="sheet" role="dialog" aria-labelledby="h" aria-roledescription="xbin approval" data-group data-count=${n} @keydown=${this._key}>
      <div class="xbar"><bx-icon name="shield"></bx-icon><span>xbin</span><span>approval</span><span data-position>${n} requests</span>
        ${this.person ? html`<span class="who">asking ${this.person}</span>` : nothing}
        <button class="xclose" data-close aria-label="Close, decide later" data-tip="Close, decide later" @click=${() => this._later()}><bx-icon name="xmark"></bx-icon></button></div>
      ${this._wider ? this._widerStep(dis) : html`<div class="in">
        <h2 id="h" tabindex="-1">${GROUP.heading(n, tiles)}</h2>
        ${v.readWeb ? html`<div class="banner warn" data-read-web><bx-icon name="globe"></bx-icon><span>${READ_WEB}</span></div>` : nothing}
        <ul>${v.rows.map((r) => this._line(r))}</ul>
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
        ${v.unticked ? html`<div class="small muted" data-unticked>${GROUP.unticked(v.unticked)}</div>` : nothing}
      </div>
      ${hold ? heldLine() : nothing}
      <div class="foot">
        <button data-group-deny ?disabled=${this._busy || !v.deny.count || hold} aria-describedby=${by} data-tip="Denies the requests shown here; one that has only just arrived stays." @click=${this._denyAll}>${GROUP.deny(v.deny.count, v.deny.count === n)}</button>
        ${v.standing.map((a) => html`<button data-always=${a.key} data-armed=${a.armed ? 'yes' : 'no'} ?disabled=${hold} aria-describedby=${by} aria-disabled=${dis(a.armed)} data-tip="This method on this path, whatever it sends: these and every later one."
          @click=${(e) => this._always(e, a.key)}>${GROUP.call(a.count)}</button>`)}
        ${v.tiles.map((t) => html`<button data-always-tile=${t.tile} data-armed=${t.armed ? 'yes' : 'no'} ?disabled=${hold} aria-describedby=${by} aria-disabled=${dis(t.armed)}
          @click=${(e) => this._tile(e, t.key)}><bx-icon name="warning"></bx-icon>${GROUP.tile(t.name, t.count)}</button>`)}
        ${stop ? html`<span class="small err" data-stopped>${stop}</span>`
          : html`<button class="primary" data-allow data-group-allow data-armed=${v.allow.armed ? 'yes' : 'no'} ?disabled=${hold} aria-describedby=${by} aria-disabled=${dis(v.allow.armed)} @click=${this._allow}>${GROUP.allow(v.allow.count)}</button>`}
      </div>`}
    </div>`;
  }

  _line(r) {
    const req = r.b.req, t = r.b.tile, open = !!this._st.open[r.pid], p = req.preview || {};
    const web = readsWeb(req);
    return html`<li class=${r.late ? 'late' : ''} data-id=${r.pid} data-armed=${r.armed ? 'yes' : 'no'} ?data-late=${r.late} ?data-ticked=${r.ticked} ?data-held=${!!r.held} ?data-caution=${!!r.caution} ?data-read-web=${web}>
      <div class="row">
        <input type="checkbox" .checked=${r.ticked} ?disabled=${!!r.held || this._busy || this.hold} aria-describedby=${described(this.hold)} aria-label=${`${t.name}: ${req.method} ${req.target}`} @change=${(e) => this._tick(r.pid, e.target.checked)}>
        ${r.late ? html`<span class="new small" data-tip=${GROUP.lateTitle}>${GROUP.late}</span>` : nothing}
        <b class="t">${shown(t.name)}</b><span class="a mono small" data-tip=${`${req.method} ${req.target}`}>${shown(`${req.method} ${req.target}`)}</span>
        ${web ? html`<bx-icon class="webic" name="globe" data-tip=${READ_WEB}></bx-icon>` : nothing}
        ${r.caution ? html`<bx-icon class="warnic" name="warning" data-tip=${r.caution}></bx-icon>` : nothing}
        <button class="more" aria-expanded=${open ? 'true' : 'false'} aria-label="What exactly it sends" data-tip="What exactly it sends" @click=${() => this._open(r.pid)}><bx-icon name=${open ? 'chevron-down' : 'chevron-right'}></bx-icon></button>
        <button data-deny ?disabled=${this._busy || this.hold} aria-describedby=${described(this.hold)} @click=${(e) => this._denyOne(e, r.pid)}>Deny</button>
      </div>
      <div class="sub">
        ${r.b.inline && r.b.text ? html`${hiddenLine(r.b.text)}<pre class="inline mono small">${shown(r.b.text)}</pre>` : nothing}
        ${r.caution ? html`<div class="small err">${r.caution}</div>` : nothing}
        ${r.held && !open ? html`<div class="small muted" data-held-note>${GROUP.held}</div>` : nothing}
      </div>
      ${open ? html`<div class="detail">
        <dl class="rows">
          <dt>Tile</dt><dd><b>${shown(t.name)}</b> <span class="mono muted">${shown(t.path)}</span>${levelWords(p.level) ? html`<div class="small muted">${levelWords(p.level)}</div>` : nothing}</dd>
          <dt>Sends</dt><dd>${sends(req, true).text ? html`${hiddenLine(req.body)}<pre class="body">${shown(sends(req, true).text)}</pre>` : html`<span class="small muted">${sends(req, true).note}</span>`}</dd>
          <dt>Undo</dt><dd>${shown(undoWords(req))}</dd>
        </dl>
        ${req.summary ? html`<div class="quote"><span class="ql">The agent's own words, not checked by xbin</span>${hiddenLine(req.summary)}<span class="qt">${shown(req.summary)}</span></div>` : nothing}
      </div>` : nothing}
    </li>`;
  }

  _widerStep(dis) {
    const w = this._wider, req = this._req(w.via) || {}, words = widerWords(req);
    const armed = performance.now() - Math.max(w.at, this._settled) >= CHOICES.armMs;
    return html`<div class="in" data-wider>
        <h2 id="h" tabindex="-1">${shown(words.heading)}</h2>
        <div class="banner warn"><bx-icon name="warning"></bx-icon><span>${shown(words.means)}</span></div>
        <p class="small">Also the ${w.count - 1} other ${w.count - 1 === 1 ? 'request' : 'requests'} for this tile waiting here</p>
        <div class="dur" role="radiogroup" aria-label="For how long" data-tip=${BACK_TIP} data-tip-doc="/docs/workspace-agent.md#approvals">${DURATIONS.map((d) => html`<label><input type="radio" name="dur" .checked=${w.duration === d.id}
          @change=${() => { this._wider = { ...w, duration: d.id }; }}> ${d.label}</label>`)}</div>
      </div>
      <div class="foot"><button data-back @click=${() => { this._wider = null; this.rearm(); }}>${words.back}</button>
        <button class="primary danger" data-wider-allow aria-disabled=${dis(armed)} @click=${this._widerAllow}>${words.allow}</button></div>`;
  }
}
if (!customElements.get('bx-agent-group')) customElements.define('bx-agent-group', BxAgentGroup);
