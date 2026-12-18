/**
 * agent-job-card.js — a proposal in a transcript (D346): the door's
 * schedule_propose, whichever coding agent called it, gets a card under its
 * tool card — the job's name, its cadence in words, the prompt's first
 * lines, its deployment — with **Enable** as the one click, preselected for
 * the keyboard (the card's default: focused when it appears and nothing
 * else has the focus). Enabling is the person's own act: the card calls
 * POST /agent/jobs/<id>/on with their session (and their browser's zone);
 * nothing else can. A job that isn't the reader's — an admin reading
 * someone's transcript — or no longer there says so instead.
 *
 * jobOther(b, ctx, depth) is the Agent tab's ChatCtx `other` hook: the
 * tool card, then the proposal card, for such a call; null for any other
 * block (the kit draws it).
 */
import { LitElement, html, css, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js';
import { toolView } from '/vendor/chat/cards.js';
import { blockView } from '/vendor/chat/views.js';
import { jobsApi, proposalOf, firstLines, when, full, liveClass } from '/vendor/agent-jobs.js';

/** jobOther(b, ctx, depth): the ChatCtx `other` hook (bx-agent.js). */
export function jobOther(b, ctx, depth) {
  const id = proposalOf(b);
  if (!id) return null;
  return html`${toolView(b, ctx, depth, blockView)}<bx-agent-job-card job=${id} ?readonly=${!!ctx.readonly}></bx-agent-job-card>`;
}

export class BxAgentJobCard extends LitElement {
  static properties = {
    job: { type: String },
    readonly: { type: Boolean }, // a transcript read back (history): Enable still works — the job is live
    fetcher: { attribute: false },
    _j: { state: true },    // the job (null: loading)
    _gone: { state: true }, // why there is none to show
    _busy: { state: true },
    _err: { state: true },
  };

  static styles = [unsafeCSS(liveCssText), css`
    :host { display: block; margin: 4px 0 8px; }
    .card { box-sizing: border-box; display: grid; grid-template-columns: minmax(0, 1fr) max-content; gap: 4px 12px; align-items: start; padding: 8px 12px;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028);
      color: var(--bx-text, #E9EAF0); font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    .head { display: flex; align-items: center; gap: 8px; min-width: 0; }
    .head bx-icon { color: var(--bx-muted, #A3A6B6); }
    .name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .chip { box-sizing: border-box; display: inline-flex; align-items: center; height: 20px; padding: 0 6px; white-space: nowrap;
      font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-muted, #A3A6B6); border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
    .chip.warn { color: var(--bx-warn, #F2994A); border-color: currentColor; }
    .chip.ok { color: var(--bx-ok, #A3CF5E); border-color: currentColor; }
    .facts { grid-column: 1; display: flex; flex-wrap: wrap; gap: 4px 16px; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .facts b { color: var(--bx-text, #E9EAF0); font-weight: 450; }
    pre { grid-column: 1 / -1; margin: 2px 0 0; padding: 6px 8px; white-space: pre-wrap; overflow-wrap: anywhere; max-height: 96px; overflow: hidden;
      font: var(--bx-font-code, 500 13px/18px ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); background: var(--bx-panel-2, #262730); border-radius: var(--bx-radius, 2px); }
    .acts { grid-column: 2; grid-row: 1 / span 2; display: flex; gap: 8px; align-items: center; }
    .who, .err { grid-column: 1 / -1; font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-muted, #A3A6B6); }
    .err { color: var(--bx-danger, #FF7A7A); }
    button { box-sizing: border-box; display: inline-flex; align-items: center; gap: 6px; height: var(--bx-control-h, 28px); padding: 0 12px; cursor: pointer; font-weight: 600;
      color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); font: inherit; letter-spacing: inherit; }
    button.primary { color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); }
    button:disabled { opacity: 0.5; cursor: default; }
    button:focus-visible { outline: 2px solid var(--bx-focus, #3DD6F5); outline-offset: 1px; }
  `];

  constructor() {
    super();
    this.job = ''; this.readonly = false; this.fetcher = null;
    this._j = null; this._gone = ''; this._busy = false; this._err = ''; this._focused = false;
  }

  connectedCallback() {
    super.connectedCallback();
    this._load();
    this._follow();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    if (this._off) this._off();
  }

  async _follow() {
    try {
      const es = await import('/vendor/events-socket.js');
      if (!this.isConnected) return;
      this._off = es.onEvent((e) => { if (e && e.type === 'agent-jobs' && e.data && e.data.id === this.job) this._load(); });
    } catch { /* no socket */ }
  }

  async _load() {
    if (!this.job) return;
    const r = await jobsApi(this.fetcher).get(this.job);
    if (r.ok) { this._j = r.data; this._gone = ''; return; }
    this._j = null;
    this._gone = r.status === 404 ? 'This proposal is no longer there, or isn’t yours to enable.' : r.error;
  }

  async _enable() {
    if (this._busy) return;
    this._busy = true; this._err = '';
    const r = await jobsApi(this.fetcher).on(this.job);
    this._busy = false;
    if (r.ok) this._j = r.data; else this._err = r.error;
  }

  updated() {
    // Enable is the card's default: focused once it appears, unless the person is typing elsewhere
    if (this._focused || !this._j || this._j.state !== 'proposed') return;
    this._focused = true;
    const active = document.activeElement;
    if (!active || active === document.body) this.renderRoot.querySelector('button[data-enable]')?.focus({ preventScroll: true });
  }

  render() {
    if (this._gone) return html`<div class="card" data-gone><div class="who">${this._gone}</div></div>`;
    const j = this._j;
    if (!j) return html`<div class="card"><div class="who">Reading the proposed job…</div></div>`;
    const proposed = j.state === 'proposed';
    return html`<div class=${`card ${liveClass(j)}`} role="group" aria-label=${`Scheduled job ${j.name}`} data-job=${j.id} data-state=${j.state}
        @keydown=${(e) => { if (e.key === 'Enter' && proposed && e.target === e.currentTarget) this._enable(); }}>
      <div class="head"><bx-icon name="clock"></bx-icon><span class="name" title=${j.name}>${j.name}</span>
        ${proposed ? html`<span class="chip warn">Proposed</span>` : j.state === 'on' ? html`<span class="chip ok">On</span>` : html`<span class="chip">Off</span>`}</div>
      <div class="facts"><span><b>${j.every}</b></span>${j.timezone ? html`<span>${j.timezone}</span>` : nothing}
        ${j.deployment ? html`<span>on <b>${j.deployment}</b></span>` : nothing}<span>${j.limitMinutes} min limit</span>
        ${j.next ? html`<span title=${full(j.next)}>next ${when(j.next)}</span>` : nothing}</div>
      <div class="acts">${proposed
        ? html`<button class="primary" data-enable ?disabled=${this._busy} @click=${() => this._enable()}>Enable</button>`
        : nothing}${j.prompt ? prettyLink(() => j.prompt, 'The job\'s prompt', '') : nothing}</div>
      <pre>${firstLines(j.prompt, 3)}</pre>
      <div class="who">${proposed ? 'It runs nothing until you enable it: then as a new xbin Agent session of yours on this tile at each due time, with nobody watching, on the workspace’s models. Its changes build when its turn ends.'
        : j.state === 'on' ? 'Enabled. It is in the tile’s Scheduled list, where you can change it, run it now or switch it off.' : 'Switched off. The tile’s Scheduled list switches it on again.'}</div>
      ${this._err ? html`<div class="err" role="alert">${this._err}</div>` : nothing}
    </div>`;
  }

  testApi() {
    const s = this;
    return { get job() { return s._j; }, get gone() { return s._gone; }, enable: () => s._enable(), reload: () => s._load(), whenIdle: () => s.updateComplete };
  }
}

if (!customElements.get('bx-agent-job-card')) customElements.define('bx-agent-job-card', BxAgentJobCard);
