/**
 * <bx-home-choice> — the question xbin asks before a person's first session
 * on a tile that isn't only theirs and that they haven't answered for
 * (D255; docs/agent-signins.md "Your home on a tile that isn't only
 * yours"): which home — a fresh one here, nothing of theirs visible to the
 * tile, or their real home, by trusting the tile. Drawn by the tile's
 * window (bx-frame, frame-home.js) over its sessions, in xbin's own chrome;
 * every word is xbind's question rendered as text (lit escapes).
 *
 *   .question  xbind's question (GET /agent/signins/home → home.trust):
 *              {tile, name?, basis, ownerKind, owner?, ownerName?, admin?,
 *              editors?, names?, through?, past?, pastUntil?, pastAdmins?,
 *              pastMore?, allowed, forbidden?}
 *              — or {several: [one a tile], basis}: a session on several
 *              tiles asks once for all of them (homeSetWords)
 *              — with talk: true where a running conversation in their own
 *              home is given the tiles
 *   .error     a refusal to show under the facts ('' none)
 *
 * Each fact is its own row and each person their own chip (no "·"
 * separators). "Use a fresh home here" is the primary choice and never
 * warned; "Trust this tile" is warned and ARMED (/vendor/agent-armed.js:
 * the person's own click, a moment after it shows, never Enter or a
 * script's click) and waits until everyone who can change the tile has
 * been shown. Fires `bx-home-choice` (bubbles, composed) once with
 * {choice: 'fresh' | 'trust' | null} — null: Cancel, Escape, the backdrop.
 *
 * With .about (homeAboutWords: the home chip's dialog) it says what the
 * session's home is instead, laid out the same way — the tile's rows, one
 * line per fact — with its actions: Close, Forget this tile's home, Use a
 * fresh home here (on a tile they trust), Trust this tile (warned, armed,
 * for .basis). It fires {choice: 'trust' | 'fresh' | 'forget' | null}.
 */
import { LitElement, html, css, nothing } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import '/vendor/bx-icons.js';
import { ArmedButtons } from '/vendor/agent-armed.js';
import { homeChoiceWords, homeSetWords, SHOW_FIRST } from '/vendor/agent-signins.js';

export class BxHomeChoice extends LitElement {
  static properties = {
    question: { attribute: false },
    about: { attribute: false }, // the chip's dialog: homeAboutWords (null: the question)
    basis: { type: String }, // .about's trust action is armed for it
    error: { type: String },
    _all: { state: true }, // everyone who can (or could) change the tile is shown
  };

  static styles = [scrollCss, css`
    :host { position: fixed; inset: 0; z-index: 4000; display: block; }
    .backdrop { position: absolute; inset: 0; background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
    .box {
      position: absolute; left: 50%; top: 45%; transform: translate(-50%, -50%);
      width: min(480px, calc(100vw - 32px)); max-height: 86vh; overflow: auto; box-sizing: border-box;
      background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0);
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
      box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); padding: 16px;
      font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);
    }
    h3 { margin: 0 0 4px; font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    .intro { margin: 0 0 12px; color: var(--bx-muted, #A3A6B6); }
    .facts { display: grid; grid-template-columns: fit-content(60%) 1fr; gap: 6px 12px; margin: 0 0 8px; }
    .fact { display: contents; }
    dt { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif);
      letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; padding-top: 3px; }
    dt.tile { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-top: 1px; text-transform: none; font: inherit; letter-spacing: inherit; color: inherit; }
    dd { margin: 0; display: flex; flex-wrap: wrap; gap: 4px; min-width: 0; }
    .chip { display: inline-block; max-width: 100%; overflow-wrap: anywhere; padding: 1px 6px; border-radius: var(--bx-radius, 2px);
      border: 1px solid var(--bx-border, #33353F); background: var(--bx-bg, #0B0C12); font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
    button.link { border: 0; background: none; padding: 0; color: var(--bx-accent, #8C9BFF); cursor: pointer; font: inherit; letter-spacing: inherit; text-decoration: underline; }
    .err { margin: 8px 0; padding: 8px 12px; border: 1px solid var(--bx-danger, #FF7A7A); color: var(--bx-danger, #FF7A7A);
      background: var(--bx-danger-bg, #3A2B32); border-radius: var(--bx-radius, 2px); }
    .choice { margin: 12px 0 0; padding: 12px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
    .choice.trust { border-color: var(--bx-warn, #F2994A); }
    .choice p { margin: 8px 0 0; }
    .choice .risk { color: var(--bx-warn, #F2994A); }
    ul.lines { margin: 8px 0 0; padding: 0; list-style: none; display: grid; gap: 6px; }
    ul.lines li { margin: 0; }
    .more { margin: 12px 0 0; color: var(--bx-muted, #A3A6B6); }
    .more a { color: var(--bx-accent, #8C9BFF); }
    .btns { gap: 8px; flex-wrap: wrap; }
    button.danger { color: var(--bx-danger, #FF7A7A); border-color: var(--bx-danger, #FF7A7A); }
    .forbidden { margin: 12px 0 0; color: var(--bx-muted, #A3A6B6); }
    .btns { display: flex; justify-content: flex-end; margin-top: 16px; }
    button.act { box-sizing: border-box; min-height: var(--bx-control-h, 28px); font: inherit; letter-spacing: inherit; font-weight: 600; padding: 4px 11px; cursor: pointer;
      border-radius: var(--bx-radius, 2px); border: 1px solid var(--bx-border-strong, #666A7E); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); }
    button.act:hover { background: var(--bx-hover, #2A2B34); }
    button.primary { background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); }
    button.primary:hover { background: var(--bx-accent-hover, #A9B4FF); }
    button.warn { color: var(--bx-warn, #F2994A); border-color: var(--bx-warn, #F2994A); display: inline-flex; align-items: center; gap: 6px; }
    button[aria-disabled="true"], button:disabled { opacity: 0.55; cursor: default; }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); }
    @media (max-width: 520px) {
      .box { top: auto; bottom: 0; left: 0; right: 0; transform: none; width: 100%; max-height: 92vh; border-left: 0; border-right: 0; border-bottom: 0; }
      .facts:not(:has(dt.tile)) { grid-template-columns: 1fr; gap: 2px; }
      .facts:not(:has(dt.tile)) dd { margin-bottom: 6px; }
      button.act { width: 100%; justify-content: center; }
    }
  `];

  #armed = new ArmedButtons(this); // "Trust this tile": the person's deliberate click
  #onKey = (e) => { if (e.key === 'Escape') { e.stopPropagation(); this.#done(null); } };

  constructor() { super(); this.error = ''; this._all = false; this.about = null; this.basis = ''; }
  connectedCallback() {
    super.connectedCallback();
    document.addEventListener('keydown', this.#onKey, true);
    this.updateComplete.then(() => this.renderRoot.querySelector('button.primary')?.focus());
  }
  disconnectedCallback() { super.disconnectedCallback(); document.removeEventListener('keydown', this.#onKey, true); }

  #done(choice) {
    this.dispatchEvent(new CustomEvent('bx-home-choice', { detail: { choice }, bubbles: true, composed: true }));
  }

  /** words(): what the sheet says now (the harness reads it through the frame's testApi). */
  words() { return this.about || (this.question?.several ? homeSetWords(this.question.several, this._all, this.question.talk) : homeChoiceWords(this.question, this._all)); }

  #facts(facts) {
    return html`<dl class="facts">${facts.map((f) => html`<div class="fact" data-fact=${f.key}><dt class=${f.tile ? 'tile' : nothing} title=${f.tile || nothing}>${f.label}</dt>
      <dd>${f.chips.map((c) => html`<span class="chip">${c}</span>`)}</dd></div>`)}</dl>`;
  }

  // the chip's dialog: what this session's home is, and the changes
  #renderAbout(a) {
    return html`
      <div class="backdrop" @click=${() => this.#done(null)}></div>
      <div class="box about" role="dialog" aria-modal="true" aria-labelledby="hc-title">
        <h3 id="hc-title">${a.title}</h3>
        ${a.intro ? html`<p class="intro">${a.intro}</p>` : nothing}
        ${this.#facts(a.facts)}
        <ul class="lines">${a.lines.map((l) => html`<li>${l}</li>`)}</ul>
        ${this.error ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon> ${this.error}</p>` : nothing}
        ${a.trust ? html`<div class="choice trust">
          <button class="act warn" data-choice="trust" data-armed=${this.basis || ''} aria-disabled="true"
            @click=${(e) => { if (this.#armed.may(e)) this.#done('trust'); }} @keydown=${this.#armed.key}><bx-icon name="warning"></bx-icon>${a.trust.label}</button>
          <p class="risk">${a.trust.risk}</p>
          <p>${a.trust.then}</p>
        </div>` : a.forbidden ? html`<p class="forbidden" data-forbidden>${a.forbidden}</p>` : nothing}
        ${a.toFresh ? html`<div class="choice fresh">
          <button class="act" data-choice="fresh" @click=${() => this.#done('fresh')}>${a.toFresh.label}</button>
          <p>${a.toFresh.line}</p>
        </div>` : nothing}
        <p class="more"><a href=${a.docs} target="_blank" rel="noopener">How homes on tiles work</a></p>
        <div class="btns">
          ${a.forget ? html`<button class="act danger" data-choice="forget" @click=${() => this.#done('forget')}>${a.forget}</button>` : nothing}
          <button class="act primary" data-choice="close" @click=${() => this.#done(null)}>Close</button>
        </div>
      </div>`;
  }

  render() {
    if (this.about) return this.#renderAbout(this.about);
    const w = this.words();
    const q = this.question || {};
    // the trust button is armed for what it stands for: the question's basis, and whether everyone has been shown
    const key = `${q.basis || ''}:${w.more > 0 ? 'some' : 'all'}`;
    return html`
      <div class="backdrop" @click=${() => this.#done(null)}></div>
      <div class="box" role="dialog" aria-modal="true" aria-labelledby="hc-title">
        <h3 id="hc-title">${w.title}</h3>
        <p class="intro">${w.intro}</p>
        ${this.#facts(w.facts)}
        ${w.more > 0 ? html`<button class="link" data-show-all @click=${() => { this._all = true; }}>${w.showAll}</button>` : nothing}
        ${this.error ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon> ${this.error}</p>` : nothing}
        <div class="choice fresh">
          <button class="act primary" data-choice="fresh" @click=${() => this.#done('fresh')}>${w.fresh.label}</button>
          <p>${w.fresh.line}</p>
        </div>
        ${w.trust.label ? html`<div class="choice trust">
          <button class="act warn" data-choice="trust" data-armed=${key} aria-disabled="true" ?disabled=${w.more > 0}
            @click=${(e) => { if (this.#armed.may(e)) this.#done('trust'); }} @keydown=${this.#armed.key}><bx-icon name="warning"></bx-icon>${w.trust.label}</button>
          <p class="risk">${w.trust.risk}</p>
          ${w.more > 0 ? html`<p class="small">${SHOW_FIRST}</p>` : nothing}
        </div>` : html`<p class="forbidden" data-forbidden>${w.forbidden}</p>`}
        <div class="btns"><button class="act" data-choice="cancel" @click=${() => this.#done(null)}>${w.cancel}</button></div>
      </div>`;
  }
}

customElements.define('bx-home-choice', BxHomeChoice);
