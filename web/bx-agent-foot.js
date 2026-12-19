/**
 * bx-agent-foot.js — <bx-agent-foot>, the foot of xbin's dock for the
 * workspace agent (/vendor/bx-agent-foot.js, D302): what waits for the
 * person's approval in the conversation on screen, where the input is.
 * Trusted chrome: it is drawn in the dock's own document, BELOW the agent's
 * frame — the frame ends where the foot begins, so the page can draw
 * neither over nor under it — and only from what the dock read from xbind
 * (agent-foot-words.js): the page said which ids wait, nothing more.
 *
 *   properties  state     'strip' | 'expanded' (the dock's footState)
 *               item      {kind, id, title, parts}: xbind's row of it
 *               data      xbind's reading of it (GET …/requests/<id> or …/changesets/<id>), for expanded
 *               position  "1 of 2" when more wait here ('' none)
 *               count     how many wait here
 *               person    who is asked
 *               epoch     the dock's count of expands: each one draws a new approval, armed from that moment (S3)
 *               inPlace   it is in the composer's place (default): under it, "Or tell your agent what to do
 *                         instead…" — false while a turn runs and the page keeps its composer (D381): that is
 *                         the way to say something then
 *               hold      the agent's turn that filed it still runs (D381; reflected): the approval is shown
 *                         as at the turn's end, everything on it that opens or decides waiting under one
 *                         line that says why and when (its own `hold`); lifted, the same element comes
 *                         alive by itself, armed from then
 *   methods     focusHeading()  focus on the approval's heading — never on a control that approves (S4)
 *               focusReview()   focus on the strip's Review
 *               rearm()         its approval's Allow / Apply waits again
 *               holding         its approval's decision is under way (the dock keeps it shown)
 *   events      bx-foot-review   the strip's Review: show it here
 *               bx-foot-aside    "Or tell your agent what to do instead…": set it aside, the caret to the page's composer
 *               (and, from the approval in it: bx-agent-done, bx-agent-full)
 *
 * strip: one line — what waits, as xbind names it, and Review (while the
 * turn runs too: it shows the approval held). expanded:
 * the approval itself, the SAME component and code path as the sheet
 * (<bx-agent-approve docked>) or the plan's review (<bx-agent-changes
 * docked>) — its choices, picks, sign-in lines, Deny / Reject, Allow / Apply
 * armed as there — and under it a control that looks like the message box:
 * clicking it, or tabbing to it, sets the approval aside and decides
 * nothing.
 */
import { LitElement, html, css, nothing, keyed, guard } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { chromeCss } from '/vendor/agent-chrome-css.js';
import { FOOT } from '/vendor/agent-foot-words.js';
import '/vendor/bx-agent-approve.js';
import '/vendor/bx-agent-changes.js';
import '/vendor/bx-agent-group.js';

export class BxAgentFoot extends LitElement {
  static properties = {
    state: { type: String, reflect: true }, item: { attribute: false }, data: { attribute: false },
    position: { type: String }, count: { type: Number }, person: { type: String }, epoch: { type: Number }, hold: { type: Boolean, reflect: true }, inPlace: { attribute: false },
    group: { attribute: false }, // two or more requests that wait here one approval decides (agent-group-words.js): <bx-agent-group>
  };

  static styles = [chromeCss, css`
    :host { display: flex; flex-direction: column; min-height: 0; background: var(--bx-panel, #1F2028); }
    :host(:not([state])), :host([state=""]) { display: none; }
    .strip { display: flex; align-items: center; gap: 8px; padding: 6px 8px 6px 12px; min-height: 40px; box-sizing: border-box;
      border-top: 2px solid var(--bx-warn, #F2994A); }
    .strip > bx-icon { color: var(--bx-warn, #F2994A); flex: none; }
    .strip .what { flex: 1; min-width: 0; display: flex; flex-direction: column; }
    .strip .t { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
    .strip .k { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .strip .n { flex: none; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .exp { display: flex; flex-direction: column; flex: 1 1 auto; min-height: 0; }
    .exp > bx-agent-approve, .exp > bx-agent-changes, .exp > bx-agent-group { flex: 1 1 auto; min-height: 0; }
    /* what the person does instead of deciding: it looks like the message box it stands for */
    .tell { flex: none; justify-content: flex-start; margin: 8px 12px; min-height: 36px; padding: 6px 8px; cursor: text; text-align: left;
      font-weight: 400; color: var(--bx-subtle, #8E91A2); background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border-strong, #666A7E); }
    .tell:hover:not(:disabled) { background: var(--bx-panel, #1F2028); border-color: var(--bx-text, #E9EAF0); }
  `];

  constructor() {
    super();
    this.state = ''; this.item = null; this.data = null; this.position = ''; this.count = 0; this.person = ''; this.epoch = 0; this.group = null; this.hold = false; this.inPlace = true;
  }

  connectedCallback() {
    super.connectedCallback();
    this.setAttribute('role', 'region');
    this.setAttribute('aria-label', FOOT.label);
  }

  _approval() { return this.renderRoot && this.renderRoot.querySelector('bx-agent-approve, bx-agent-changes, bx-agent-group'); }

  /** focusHeading(): focus on the approval's heading (tabindex -1): Enter and Space there decide nothing. */
  async focusHeading() {
    await this.updateComplete;
    const a = this._approval();
    if (!a) return;
    await a.updateComplete;
    a.focusHeading();
  }

  async focusReview() { await this.updateComplete; this.renderRoot.querySelector('[data-foot-review]')?.focus(); }

  get holding() { const a = this._approval(); return !!(a && a.holding); }

  /** rearm(): its approval's Allow / Apply waits again (what the foot lists changed under it). */
  rearm() { this._approval()?.rearm?.(); }

  _fire(name) { this.dispatchEvent(new CustomEvent(name, { detail: { id: this.item && this.item.id }, bubbles: true, composed: true })); }

  // the person's own way to the message box: a click, or the keys that brought them here (Tab) — never a focus the
  // chrome itself moved
  _tellFocus(e) { if (e.currentTarget.matches(':focus-visible')) this._fire('bx-foot-aside'); }

  // "Or tell your agent what to do instead…": only where the approval stands in for the composer — while a turn runs the
  // page's own composer is there, and it is the way to say something (D381)
  _tell() { return this.inPlace ? html`<button class="tell" data-foot-tell @click=${() => this._fire('bx-foot-aside')} @focus=${this._tellFocus}>${FOOT.tell}</button>` : nothing; }

  render() {
    const it = this.item;
    if (!it || !this.state) return nothing;
    if (this.state === 'expanded' && this.group && this.group.length > 1) {
      // several requests that wait here, one approval: the same element across a late arrival — its lines' arming is its own
      return html`<div class="exp" data-foot-expanded data-kind="group" data-id=${it.id}>
        ${keyed(`${this.epoch}:group`, html`<bx-agent-group .requests=${this.group} .person=${this.person} .hold=${this.hold}></bx-agent-group>`)}
        ${this._tell()}</div>`;
    }
    if (this.state === 'expanded' && this.data) {
      // handed xbind's reading once (guard): an approval that moved on by itself — a plan's results after Apply, a
      // request read again — is never put back by the foot drawing again
      // (hold: the same element, held or alive — it re-arms itself when that changes, D381)
      const one = it.kind === 'changeset'
        ? guard([this.data, this.epoch, this.person, this.hold], () => html`<bx-agent-changes docked .set=${this.data} .person=${this.person} .hold=${this.hold}></bx-agent-changes>`)
        : guard([this.data, this.epoch, this.person, this.position, this.hold], () => html`<bx-agent-approve docked .request=${this.data} .person=${this.person} .position=${this.position} .hold=${this.hold}></bx-agent-approve>`);
      return html`<div class="exp" data-foot-expanded data-kind=${it.kind} data-id=${it.id}>
        ${keyed(`${this.epoch}:${it.kind}:${it.id}`, one)}
        ${this._tell()}</div>`;
    }
    return html`<div class="strip" data-foot-strip data-kind=${it.kind} data-id=${it.id}><bx-icon name="shield"></bx-icon>
      <span class="what"><span class="k">${this.state === 'expanded' ? FOOT.loading : FOOT.label}</span><span class="t" data-foot-title>${it.title}</span></span>
      ${this.count > 1 && this.position ? html`<span class="n" data-foot-count>${this.position}</span>` : nothing}
      <button class="primary" data-foot-review ?disabled=${this.state === 'expanded'} @click=${() => this._fire('bx-foot-review')}>${FOOT.review}</button></div>`;
  }
}
if (!customElements.get('bx-agent-foot')) customElements.define('bx-agent-foot', BxAgentFoot);
