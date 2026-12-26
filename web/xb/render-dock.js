/**
 * xb/render-dock.js — what stands over a screen's end in the reference
 * renderer: `dock` (D425), `approval`, and the place both a dock and a
 * composer's box have there (docs/native-patterns.md "An agent's
 * conversation").
 *
 * <xb-docks> holds a screen's docked children. When one of them floats (a
 * dock, a composer's box) the screen's body runs on under them; how tall they
 * are stands on the screen's element as --xb-dock-h, so whatever scrolls ends
 * above them (a transcript's last row, a `latest` button), and --xb-half is
 * the half of the screen a dock may take.
 */
import { css, live, repeat } from '/vendor/lit-all.min.js';
import { html, nothing, kids, P, cls, icon, str } from '/vendor/xb/render-base.js';

const TONES = new Set(['muted', 'accent', 'ok', 'warn', 'danger']);

/** floats(n): a docked child the screen's body runs on under. */
export const floats = (n) => n.t === 'dock' || (n.t === 'composer' && P(n).style === 'box');

if (!customElements.get('xb-docks')) {
  customElements.define('xb-docks', class extends HTMLElement {
    connectedCallback() {
      const screen = this.closest('xb-screen');
      if (!screen) return;
      const measure = () => {
        screen.style.setProperty('--xb-half', `${Math.round(screen.clientHeight / 2)}px`);
        screen.style.setProperty('--xb-dock-h', this.hasAttribute('data-floats') ? `${this.offsetHeight}px` : '0px');
        // a reader at the end stays there: the last row moves up with the dock
        const view = this.getRootNode().host;
        for (const t of screen.querySelectorAll('xb-transcript.follow:not([data-anchor])')) {
          if (view?.uiOf?.(t.dataset.k).atBottom !== false) t.scrollTop = t.scrollHeight;
        }
      };
      this.ro = new ResizeObserver(measure);
      this.ro.observe(this);
      this.ro.observe(screen);
      measure();
    }
    disconnectedCallback() {
      this.ro?.disconnect();
      this.closest('xb-screen')?.style.removeProperty('--xb-dock-h');
    }
  });
}

/** docksTpl(docked, cx): a screen's docked children, in its order. */
export const docksTpl = (docked, cx) => html`<xb-docks class=${cls('docks', docked.some(floats) && 'floats')} ?data-floats=${docked.some(floats)}>${repeat(docked, (c) => c.k, (c) => cx.node(c))}</xb-docks>`;

function dock(n, cx) {
  const t = P(n).tone;
  const inner = cx.in('free', { docked: true });
  return html`<xb-dock data-k=${n.k} class=${cls('dock', TONES.has(t) && 'toned')} style=${TONES.has(t) ? `--dock:var(--xb-${t})` : nothing}><div class="dk">${kids(n).map((c) => inner.node(c))}</div></xb-dock>`;
}

// ── approval ────────────────────────────────────────────────────────────────

const REFUSES = /reject|deny|cancel/;
const optRole = (o, i, opts) => {
  const k = str(o.kind).toLowerCase();
  if (REFUSES.test(k)) return 'r-destructive';
  const firstAllow = opts.findIndex((x) => !/reject|deny|cancel|always/.test(str(x.kind).toLowerCase()));
  return i === (firstAllow < 0 ? 0 : firstAllow) ? 'r-primary' : 'r-default';
};
// inARow(opts) → the answers as they stand side by side: refusals first, the likely one at the end, under the thumb
// (the app's ChatApproval.inARow); in a column they keep the tile's order.
const inARow = (opts) => {
  const at = { 'r-destructive': 0, 'r-default': 1, 'r-primary': 2 };
  return opts.map((o, i) => ({ o, role: optRole(o, i, opts), i })).sort((a, b) => at[a.role] - at[b.role] || a.i - b.i);
};

// xb-answers: side by side when their words fit on one line, else a column of full-width rows.
if (!customElements.get('xb-answers')) {
  customElements.define('xb-answers', class extends HTMLElement {
    connectedCallback() {
      const fit = () => {
        this.classList.remove('column');
        this.classList.add('measured');
        const over = this.scrollWidth > this.clientWidth + 1;
        this.classList.remove('measured');
        this.classList.toggle('column', over);
      };
      let w = -1;
      this.ro = new ResizeObserver(() => { if (this.clientWidth !== w) { w = this.clientWidth; fit(); } });
      this.ro.observe(this);
      fit();
    }
    disconnectedCallback() { this.ro?.disconnect(); }
  });
}
// xb-fold: whether its text is cut at its eight lines (the words that say so stand only then).
if (!customElements.get('xb-fold')) {
  customElements.define('xb-fold', class extends HTMLElement {
    connectedCallback() {
      const pre = this.querySelector('pre');
      if (!pre) return;
      this.ro = new ResizeObserver(() => { if (!this.hasAttribute('open')) this.toggleAttribute('cut', pre.scrollHeight > pre.clientHeight + 1); });
      this.ro.observe(pre);
    }
    disconnectedCallback() { this.ro?.disconnect(); }
  });
}

const settledTpl = (p, s, opts) => {
  const picked = opts.find((o) => str(o.id) === str(s.id));
  return html`<div class="ap-settled"><span>${picked ? str(picked.label) : str(s.id)}</span>${s.by ? html`<span>answered by ${s.by}</span>` : nothing}</div>`;
};

function approval(n, cx) {
  const p = P(n);
  const opts = (Array.isArray(p.options) ? p.options : []).filter((o) => o && typeof o === 'object');
  const s = p.settled && typeof p.settled === 'object' ? p.settled : null;
  const u = cx.ui(n.k);
  const choose = (o) => cx.emit(n, 'choose', { id: str(o.id), feedback: p.feedback ? str(u.fb) : '' });
  const feedback = !s && p.feedback ? html`<textarea class="ap-fb" rows="2" placeholder="Feedback (optional)" .value=${live(str(u.fb))}
    @input=${(e) => { u.fb = e.target.value; }}></textarea>` : nothing;
  // rev 2: with `icon` or `code`, and in a dock — what is asked, what would run, then the answers in a row
  if (p.icon || p.code || cx.x.docked) {
    const code = str(p.code).replace(/\n+$/, '');
    const all = u.all === code; // (the next one's is folded again)
    const count = code.split('\n').length;
    return html`<xb-approval data-k=${n.k} class=${cls('card', 'appr2', s && 'settled')}>
      <div class="ap-head">${icon(s ? 'ui-circle-check' : p.icon || 'shield', s ? 'ap-ic ok' : 'ap-ic')}<span class="ap-title">${str(p.title) || 'Permission needed'}</span></div>
      ${p.text ? html`<div class="ap-text">${p.text}</div>` : nothing}
      ${code ? html`<xb-fold class="ap-code" ?open=${all}><button aria-expanded=${all ? 'true' : 'false'} @click=${() => { u.all = all ? null : code; cx.update(); }}><pre>${code}</pre><span class="ap-more">${all ? 'Show less' : count > 1 ? `Show all ${count} lines` : 'Show all'}</span></button></xb-fold>` : nothing}
      ${p.note ? html`<div class="ap-note">${p.note}</div>` : nothing}
      ${s ? settledTpl(p, s, opts) : html`${feedback}
        <xb-answers class="ap-ans">${inARow(opts).map(({ o, role, i }) => html`<button class=${cls('btn', 'b-ans', role)} style=${`--at:${i}`} @click=${() => choose(o)}>${str(o.label ?? o.id)}</button>`)}</xb-answers>`}
    </xb-approval>`;
  }
  return html`<xb-approval data-k=${n.k} class=${cls('card', 'appr', s && 'settled')}>
    <div class="ap-head">${icon(s ? 'ui-circle-check' : 'shield', s ? 'ap-ic ok' : 'ap-ic')}<span class="ap-title">${str(p.title) || 'Permission needed'}</span></div>
    ${p.text ? html`<div class="ap-text">${p.text}</div>` : nothing}
    ${p.note ? html`<div class="ap-note">${p.note}</div>` : nothing}
    ${s ? settledTpl(p, s, opts) : html`${feedback}
      <div class="ap-opts">${opts.map((o, i) => html`<button class=${cls('btn', 'b-opt', optRole(o, i, opts))} @click=${() => choose(o)}>${str(o.label ?? o.id)}</button>`)}</div>`}
  </xb-approval>`;
}

export const DOCK = { dock, approval };

export const DOCK_CSS = css`
  .docks { display: flex; flex-direction: column; flex: none; min-height: 0; position: relative; }
  /* floating: the body runs on under them and ends above them */
  .docks.floats { z-index: 2; gap: 8px; margin-top: calc(-1 * var(--xb-dock-h, 0px)); padding: 0 var(--xb-margin) 24px; pointer-events: none; }
  .docks.floats:not(:last-child), .tabs-body .docks.floats { padding-bottom: 8px; }
  .docks.floats > * { pointer-events: auto; position: relative; }
  .docks.floats::before { content: ''; position: absolute; left: 0; right: 0; bottom: 0; height: min(100%, 72px); background: linear-gradient(to top, var(--xb-bg) 20px, transparent); }
  /* the gap between two of them is the screen's own: a slice of a row passing under it would be read */
  .docks.floats > xb-dock + *::before { content: ''; position: absolute; left: 0; right: 0; top: -8px; height: 8px; background: var(--xb-bg); }
  .docks.floats > xb-composer:not(.box) { margin: 0 calc(-1 * var(--xb-margin)) -24px; }
  .docks.floats > xb-request { background: var(--xb-surface); }
  .screen:has(> .docks.floats) > .body { padding-bottom: calc(var(--xb-dock-h, 0px) + 16px); }
  .screen:has(> .docks.floats) > .body.chat { padding-bottom: 0; }
  .screen:has(> .docks.floats) > .body.chat > xb-transcript { padding-bottom: calc(var(--xb-dock-h, 0px) + 14px); scroll-padding-bottom: calc(var(--xb-dock-h, 0px) + 14px); }

  xb-dock { display: flex; flex-direction: column; min-height: 0; max-height: var(--xb-half, 50vh); background: var(--xb-surface); border: 1px solid var(--xb-border); border-radius: var(--xb-radius);
    box-shadow: var(--xb-control-shadow); animation: xb-dock-in 0.26s cubic-bezier(0.2, 0.9, 0.3, 1); overflow: hidden; }
  xb-dock.toned { border-top: 2px solid var(--dock); }
  @keyframes xb-dock-in { from { transform: translateY(14px); opacity: 0; } }
  @media (prefers-reduced-motion: reduce) { xb-dock { animation: none; } }
  .dk { min-height: 0; overflow-y: auto; overscroll-behavior: contain; display: flex; flex-direction: column; }
  .dk > * { flex: none; }
  /* the dock is the card: what stands in it has no frame of its own, a line between two of them */
  .dk > * + * { border-top: 0.5px solid var(--xb-separator); }
  .dk > .card { background: none; box-shadow: none; border-radius: 0; }
  .dk > .card:not(.live-needs) { padding: 12px 14px; }
  .dk > xb-row.lone { background: none; border-radius: 0; }
  .dk > xb-text, .dk > xb-steps, .dk > xb-button { margin: 0; padding: 10px 14px; }
  .dk > xb-notice { margin: 0; border-radius: 0; }

  .appr2 { padding: 12px 14px 14px; display: flex; flex-direction: column; gap: 8px; }
  .appr2 .ap-head { align-items: flex-start; }
  .appr2 .ap-head .ic { margin-top: calc((var(--xb-line-headline) - var(--xb-icon)) / 2); }
  .ap-code { display: block; background: var(--xb-surface2); box-shadow: inset 2px 0 0 var(--xb-border); border-radius: var(--xb-radius); }
  .ap-code > button { display: block; width: 100%; text-align: left; position: relative; }
  .ap-code pre { margin: 8px 12px; font-family: var(--xb-mono); font-variant-ligatures: none; font-size: calc(var(--xb-size-footnote) * 1.02); line-height: var(--xb-line-footnote);
    white-space: pre-wrap; overflow-wrap: anywhere; max-height: calc(8 * var(--xb-line-footnote)); overflow: hidden; }
  .ap-code[open] pre { max-height: none; }
  .ap-more { display: none; padding: 0 12px 8px; font: var(--xb-font-footnote); font-weight: 600; color: var(--xb-accent-text); }
  .ap-code[cut] pre { margin-bottom: 4px; -webkit-mask-image: linear-gradient(to top, transparent, #000 calc(1.5 * var(--xb-line-footnote))); mask-image: linear-gradient(to top, transparent, #000 calc(1.5 * var(--xb-line-footnote))); }
  .ap-code[cut] .ap-more, .ap-code[open] .ap-more { display: block; }
  .ap-ans { display: flex; justify-content: flex-end; gap: 8px; margin-top: 4px; }
  .ap-ans.measured { justify-content: flex-start; } .ap-ans.measured > .b-ans { flex: none; max-width: none; }
  .ap-ans.column { flex-direction: column; }
  .ap-ans.column > .b-ans { order: var(--at); white-space: normal; }
  .b-ans { flex: 1 1 0; min-width: max-content; max-width: 260px; min-height: 44px; padding: 6px 14px; border-radius: var(--xb-radius); font: var(--xb-font-headline); white-space: nowrap;
    color: var(--xb-text); background: var(--xb-fill); }
  .ap-ans.column > .b-ans { min-width: 0; max-width: none; flex: none; }
  .b-ans.r-primary { background: var(--xb-accent); color: var(--xb-on-accent); }
  .appr2.settled .ap-code, .appr2.settled .ap-text { opacity: 0.8; }
  .dk > .quest > .ap-opts > .b-opt { flex: 1 1 0; max-width: 260px; min-height: 44px; margin: 0; padding: 6px 14px; text-align: center; font: var(--xb-font-headline); }
  .dk > .quest > .ap-opts > .b-opt:not(.r-primary) { background: var(--xb-fill); color: var(--xb-text); }
  /* in a dock what one answers with stays in sight while the rest scrolls */
  .dk > .appr2:last-child > .ap-ans, .dk > .quest:last-child > .ap-opts { position: sticky; bottom: 0; background: var(--xb-surface); margin: -4px 0 -12px; padding: 8px 0 12px; }
`;
