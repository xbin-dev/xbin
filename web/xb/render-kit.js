/**
 * xb/render-kit.js — the control kit's primitives in the reference renderer
 * (D350): grid, group, stat, kv, agenda, meter, time, avatar, stepper,
 * slider, skeleton. Dense, token-only, Base Two's square corners; what they compute
 * comes from xb/kit-format.js (the app's Kit.swift answers the same
 * vectors). Taps and changes go through the view's act() (xb/render.js): a
 * JS handler while the runtime is live, else the node's `action`, which
 * the host runs as the app does (xb/actions.js).
 */
import { css } from '/vendor/lit-all.min.js';
import { html, svg, nothing, P, cls, tone, icon, spinner, str, toneVar } from '/vendor/xb/render-base.js';
import { linkPlace, linkWords } from '/vendor/xb/actions.js';
import { atMs, initials, fraction, percent, stepTo, canStep, snap, figure, timeText, timerText, timerWords } from '/vendor/xb/kit-format.js';

export { timeText };

const GAPS = new Set(['none', 'xs', 's', 'm', 'l', 'xl', 'xxl']);
const TYPES = new Set(['largeTitle', 'title', 'title2', 'title3', 'headline', 'body', 'callout',
  'subheadline', 'footnote', 'caption', 'caption2', 'mono']);
const TONES = new Set(['muted', 'accent', 'ok', 'warn', 'danger']);
const num = (v, d) => (typeof v === 'number' && Number.isFinite(v) ? v : d);
const acting = (cx, n, i) => !!cx.ui(i == null ? n.k : `${n.k}#${i}`).acting;
// what a tap does, for the eye: copy and share show their glyph, a link
// (leaving the app) the external one, the rest a chevron
export const actionGlyph = (a) => (!a ? '' : a.copy != null ? 'copy' : a.share ? 'share' : a.link ? 'external' : a.call ? '' : 'forward');

// a kit element right in a section is one of its cells: the section's insets, the line above it
const inCell = (cx) => (cx.place === 'group' ? 'cell' : nothing);

function grid(n, cx) {
  const p = P(n);
  const cols = Math.min(6, Math.max(1, Math.round(num(p.columns, 2))));
  const gap = GAPS.has(p.gap) ? p.gap : 's';
  return html`<xb-grid data-k=${n.k} class=${inCell(cx)} style=${`grid-template-columns:repeat(${cols},minmax(0,1fr));gap:var(--xb-gap-${gap})`}>${cx.kids(n, 'free')}</xb-grid>`;
}

function group(n, cx) {
  const p = P(n);
  return html`<xb-group data-k=${n.k} class=${cls(TONES.has(p.tone) && `g-${p.tone}`)} style=${TONES.has(p.tone) ? `--g:${toneVar(p.tone)}` : ''}>
    ${p.title ? html`<div class="g-title">${p.title}</div>` : nothing}${cx.kids(n, 'free')}</xb-group>`;
}

// a sparkline of a stat's recent values, in the accent (the app's spark chart's colour)
function spark(values, t) {
  const v = (Array.isArray(values) ? values : []).filter((x) => typeof x === 'number' && Number.isFinite(x));
  if (v.length < 2) return nothing;
  const lo = Math.min(...v), hi = Math.max(...v);
  const W = 100, H = 20, pad = 2;
  const pts = v.map((y, i) => `${((i / (v.length - 1)) * W).toFixed(2)},${(hi === lo ? H / 2 : H - pad - ((y - lo) / (hi - lo)) * (H - 2 * pad)).toFixed(2)}`);
  return html`<svg class="st-spark" viewBox=${`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">${
    svg`<polyline points=${pts.join(' ')} fill="none" stroke=${toneVar(TONES.has(t) ? t : 'accent')} stroke-width="1.5" vector-effect="non-scaling-stroke" stroke-linejoin="round"/>`}</svg>`;
}
const TREND = { up: 'ui-trend-up', down: 'ui-trend-down', flat: 'ui-trend-flat' };

function stat(n, cx) {
  const p = P(n);
  const tap = !!p.action || cx.on(n, 'tap');
  const busy = acting(cx, n);
  const go = tap && !busy ? () => cx.act(n, 'tap', {}) : null;
  const label = [p.label, figure(p.value, p.unit), p.delta, linkWords(p.action)].filter((x) => x != null && x !== '').join(', ');
  return html`<xb-stat data-k=${n.k} class=${cls(cx.place === 'group' && 'cell', tap && 'tap', busy && 'busy')} role=${tap ? 'button' : 'group'} aria-label=${label}
      title=${linkPlace(p.action) || nothing}
      tabindex=${tap ? '0' : nothing} @click=${go} @keydown=${go ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); } } : nothing}>
    ${p.label ? html`<div class="st-label">${p.label}</div>` : nothing}
    <div class="st-row"><span class=${cls('st-value', TONES.has(p.valueTone) && tone(p.valueTone))}>${str(p.value)}</span>${p.unit ? html`<span class="st-unit">${p.unit}</span>` : nothing}${busy ? spinner('st-spin') : nothing}</div>
    ${p.delta || p.trend ? html`<div class=${cls('st-delta', tone(p.deltaTone || 'muted'))}>${TREND[p.trend] ? icon(TREND[p.trend], 'st-tr') : nothing}${p.delta ? html`<span>${p.delta}</span>` : nothing}</div>` : nothing}
    ${spark(p.spark, 'accent')}
  </xb-stat>`;
}

function kv(n, cx) {
  const rows = (Array.isArray(P(n).rows) ? P(n).rows : []).filter((r) => r && typeof r === 'object');
  const listens = cx.on(n, 'tap');
  return html`<xb-kv data-k=${n.k} class=${inCell(cx)}>${rows.map((r, i) => {
    const tap = !!r.action || listens;
    const busy = acting(cx, n, i);
    const go = tap && !busy ? () => cx.act(n, 'tap', { index: i }) : null;
    const g = actionGlyph(r.action);
    return html`<div class=${cls('kv-row', tap && 'tap')} role=${tap ? 'button' : nothing} tabindex=${tap ? '0' : nothing} @click=${go}
        aria-label=${r.action?.link ? `${str(r.label)}, ${str(r.value)}, ${linkWords(r.action)}` : nothing} title=${linkPlace(r.action) || nothing}
        @keydown=${go ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); } } : nothing}>
      <span class="kv-k">${str(r.label)}</span>
      <span class=${cls('kv-v', tone(r.tone), r.mono && 'mono')}>${str(r.value)}</span>
      ${busy ? spinner('kv-spin') : g ? icon(g, 'kv-g') : nothing}
    </div>`;
  })}</xb-kv>`;
}

// agenda: a schedule — a line each, the time (the app's words: kit-format's
// timeText, its `format` default time) in a muted column as wide as the
// widest, the title left-aligned after it with its quiet detail under it;
// a line with an action (or a tile listening to tap) is a button.
function agenda(n, cx) {
  const p = P(n);
  const rows = (Array.isArray(p.rows) ? p.rows : []).filter((r) => r && typeof r === 'object');
  const listens = cx.on(n, 'tap');
  const now = cx.v.clock(), locale = cx.v.locale || undefined;
  const h12 = typeof p.hour12 === 'boolean' ? p.hour12 : undefined;
  return html`<xb-agenda data-k=${n.k} class=${inCell(cx)} data-ticks="">${rows.map((r, i) => {
    const tap = !!r.action || listens;
    const busy = acting(cx, n, i);
    const go = tap && !busy ? () => cx.act(n, 'tap', { index: i }) : null;
    const g = actionGlyph(r.action);
    const t = atMs(r.at) === null ? '' : timeText({ at: r.at, format: r.format, hour12: h12 }, now, locale, undefined, 'time');
    const when = [r.label, t].filter((x) => x != null && x !== '').join(' ');
    return html`<div class=${cls('ag-row', tap && 'tap')} role=${tap ? 'button' : nothing} tabindex=${tap ? '0' : nothing} @click=${go}
        aria-label=${[when, str(r.title), r.detail, linkWords(r.action)].filter(Boolean).join(', ')} title=${linkPlace(r.action) || nothing}
        @keydown=${go ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); } } : nothing}>
      <span class="ag-t">${when}</span>
      <span class="ag-main"><span class=${cls('ag-title', tone(r.tone))}>${str(r.title)}</span>${r.detail ? html`<span class="ag-d">${r.detail}</span>` : nothing}</span>
      ${busy ? spinner('kv-spin') : g ? icon(g, 'kv-g') : nothing}
    </div>`;
  })}</xb-agenda>`;
}

function meter(n, cx) {
  const p = P(n);
  const f = fraction(p.value, p.max);
  const fig = p.detail ?? percent(f);
  const col = toneVar(TONES.has(p.tone) ? p.tone : 'accent');
  // rev 2: ticks on the bar, each read out with the figure
  const marks = (Array.isArray(p.marks) ? p.marks : []).filter((k) => k && k.at > 0 && fraction(k.at, p.max) < 1);
  const aria = { role: 'meter', min: 0, max: 100, now: Math.round(f * 100), label: [p.label, fig, ...marks.map((k) => k.label)].filter(Boolean).join(', ') };
  if (p.kind === 'ring') {
    const r = 18, c = 2 * Math.PI * r;
    return html`<xb-meter data-k=${n.k} class=${cls('m-ring', cx.place === 'group' && 'cell')} role=${aria.role} aria-valuemin="0" aria-valuemax="100" aria-valuenow=${aria.now} aria-label=${aria.label}>
      <svg class="mt-ring" viewBox="0 0 44 44" aria-hidden="true">${svg`
        <circle cx="22" cy="22" r=${r} fill="none" stroke="var(--xb-fill)" stroke-width="5"/>
        <circle cx="22" cy="22" r=${r} fill="none" stroke=${col} stroke-width="5" stroke-dasharray=${`${(f * c).toFixed(2)} ${c.toFixed(2)}`} transform="rotate(-90 22 22)"/>`}</svg>
      <div class="mt-text">${p.label ? html`<div class="mt-label">${p.label}</div>` : nothing}<div class="mt-fig">${fig}</div></div>
    </xb-meter>`;
  }
  return html`<xb-meter data-k=${n.k} class=${cls('m-bar', cx.place === 'group' && 'cell')} role=${aria.role} aria-valuemin="0" aria-valuemax="100" aria-valuenow=${aria.now} aria-label=${aria.label}>
    <div class="mt-head">${p.label ? html`<span class="mt-label">${p.label}</span>` : nothing}<span class="mt-fig">${fig}</span></div>
    <div class="mt-track"><div class="mt-fill" style=${`width:${(f * 100).toFixed(1)}%;background:${col}`}></div>${marks.map((k) => html`<i style=${`left:${(fraction(k.at, p.max) * 100).toFixed(1)}%`}></i>`)}</div>
  </xb-meter>`;
}

// xb-ticker: a timer's words (time rev 3), its own clock — it writes them
// each second while it is on screen, and nothing else is drawn again.
if (typeof HTMLElement !== 'undefined' && !customElements.get('xb-ticker')) {
  customElements.define('xb-ticker', class extends HTMLElement {
    set spec(v) { this._spec = v; this.tell(); }
    get now() { return this._spec?.now ?? Date.now(); }
    tell() {
      clearTimeout(this._next);
      if (!this._spec) return;
      const { at } = this._spec, now = this.now;
      const words = timerText(at, now);
      if (this.textContent !== words) { this.textContent = words; this.parentElement?.setAttribute('aria-label', timerWords(at, now)); }
      // to the next whole second of the moment
      if (this._seen && this._spec.now == null) this._next = setTimeout(() => this.tell(), 1000 - ((((now - at) % 1000) + 1000) % 1000) + 5);
    }
    connectedCallback() {
      this._io = new IntersectionObserver((es) => { this._seen = es[es.length - 1].isIntersecting; this.tell(); });
      this._io.observe(this);
      this.tell();
    }
    disconnectedCallback() { this._io?.disconnect(); this._seen = false; clearTimeout(this._next); }
  });
}

function time(n, cx) {
  const p = P(n);
  const t = atMs(p.at);
  if (p.format === 'timer' && t !== null) {
    return html`<xb-time data-k=${n.k} class=${cls('timer', cx.place === 'group' && 'cell', `t-${TYPES.has(p.style) ? p.style : 'body'}`, tone(p.tone))} role="timer"
      title=${new Date(t).toISOString()}><xb-ticker .spec=${{ at: t, now: Number.isFinite(cx.v.now) ? cx.v.now : null }}></xb-ticker></xb-time>`;
  }
  return html`<xb-time data-k=${n.k} class=${cls(cx.place === 'group' && 'cell', `t-${TYPES.has(p.style) ? p.style : 'body'}`, tone(p.tone))}
    title=${t === null ? nothing : new Date(t).toISOString()}>${timeText(p, cx.v.clock(), cx.v.locale || undefined)}</xb-time>`;
}

const AV = { s: 24, m: 32, l: 44 };
function avatar(n, cx) {
  const p = P(n);
  const size = AV[p.size] ?? AV.m;
  const url = p.src ? cx.v.image(p.src) : '';
  const letters = initials(p.name);
  const t = TONES.has(p.tone) ? p.tone : 'accent';
  return html`<xb-avatar data-k=${n.k} role="img" aria-label=${str(p.name) || 'avatar'}
      style=${`width:${size}px;height:${size}px;font-size:${Math.round(size * 0.42)}px;--av:${toneVar(t)}`}>
    ${letters ? html`<span>${letters}</span>` : icon('person')}${url ? html`<img src=${url} alt="" @error=${(e) => e.currentTarget.setAttribute('data-failed', '')}>` : nothing}</xb-avatar>`;
}

function stepper(n, cx) {
  const p = P(n);
  const v = cx.val(n, 'value', undefined);
  const o = { min: p.min, max: p.max, step: p.step };
  const busy = acting(cx, n);
  const off = !!p.disabled || busy;
  const go = (dir) => { if (!off && canStep(v, dir, o)) cx.act(n, 'change', { value: stepTo(v, dir, o) }); };
  const shown = typeof v === 'number' ? figure(v, p.unit) : '—';
  return html`<xb-stepper data-k=${n.k} class=${cls(cx.place === 'group' && 'cell', off && 'disabled', !p.label && 'bare')}>
    ${p.label ? html`<span class="sp-label">${p.label}</span>` : nothing}
    <span class="sp-ctl" role="group" aria-label=${str(p.label) || 'value'}>
      <button class="sp-btn" aria-label=${`Decrease${p.label ? ` ${p.label}` : ''}`} ?disabled=${off || !canStep(v, -1, o)} @click=${() => go(-1)}>${icon('minus')}</button>
      <span class="sp-val" aria-live="polite">${busy ? spinner() : shown}</span>
      <button class="sp-btn" aria-label=${`Increase${p.label ? ` ${p.label}` : ''}`} ?disabled=${off || !canStep(v, 1, o)} @click=${() => go(1)}>${icon('plus')}</button>
    </span>
  </xb-stepper>`;
}

function slider(n, cx) {
  const p = P(n);
  const o = { min: p.min, max: p.max, step: p.step };
  const u = cx.ui(n.k);
  const v = snap(u.dragging ?? cx.val(n, 'value', undefined), o);
  const busy = acting(cx, n);
  const lo = num(p.min, 0), hi = Math.max(num(p.max, 1), lo);
  const st = num(p.step, 0) > 0 ? p.step : 'any';
  return html`<xb-slider data-k=${n.k} class=${cls(cx.place === 'group' && 'cell', (p.disabled || busy) && 'disabled')}>
    <div class="sl-head">${p.label ? html`<span class="sl-label">${p.label}</span>` : nothing}<span class="sl-fig">${busy ? spinner() : figure(v, p.unit)}</span></div>
    <input type="range" class="sl-input" min=${lo} max=${hi} step=${st} .value=${String(v)} ?disabled=${!!p.disabled || busy} aria-label=${str(p.label) || 'value'}
      @input=${(e) => { u.dragging = Number(e.target.value); cx.update(); }}
      @change=${(e) => { u.dragging = undefined; cx.act(n, 'change', { value: snap(Number(e.target.value), o) }); }}>
  </xb-slider>`;
}

function skeleton(n, cx) {
  const p = P(n);
  const kind = ['text', 'row', 'stat', 'chart'].includes(p.kind) ? p.kind : 'text';
  const lines = Math.min(12, Math.max(1, Math.round(num(p.lines, 3))));
  const bar = (w, c = '') => html`<i class=${cls('sk', c)} style=${`width:${w}`}></i>`;
  const body = kind === 'row' ? html`<i class="sk sk-sq"></i><span class="sk-col">${bar('58%')}${bar('34%', 'thin')}</span>`
    : kind === 'stat' ? html`${bar('44%', 'thin')}${bar('62%', 'big')}${bar('30%', 'thin')}`
      : kind === 'chart' ? html`<i class="sk sk-chart"></i>`
        : Array.from({ length: lines }, (_, i) => bar(i === lines - 1 && lines > 1 ? '62%' : i % 2 ? '92%' : '100%'));
  return html`<xb-skeleton data-k=${n.k} class=${cls(`sk-${kind}`, cx.place === 'group' && 'cell')} role="status" aria-label="Loading">${body}</xb-skeleton>`;
}

export const KIT = { grid, group, stat, kv, agenda, meter, time, avatar, stepper, slider, skeleton };

export const KIT_CSS = css`
  xb-grid { display: grid; min-width: 0; align-items: start; }
  xb-grid > * { min-width: 0; }

  xb-group { display: flex; flex-direction: column; gap: 6px; min-width: 0; padding: 8px 10px;
    background: var(--xb-surface2); border-radius: var(--xb-radius); box-shadow: inset 0 0 0 0.5px var(--xb-separator); }
  xb-group[class^="g-"], xb-group[class*=" g-"] { background: color-mix(in srgb, var(--g) 9%, var(--xb-surface)); box-shadow: inset 2px 0 0 var(--g); }
  .g-title { font: var(--xb-font-footnote); font-weight: 600; color: var(--xb-muted); }

  xb-stat { display: flex; flex-direction: column; gap: 1px; min-width: 0; }
  xb-stat.tap { cursor: pointer; }
  xb-stat.tap:active { opacity: 0.7; }
  .st-label { font: var(--xb-font-footnote); color: var(--xb-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .st-row { display: flex; align-items: baseline; gap: 4px; min-width: 0; }
  .st-value { font: var(--xb-font-title-2); font-weight: 600; font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .st-unit { font: var(--xb-font-subheadline); color: var(--xb-muted); white-space: nowrap; }
  .st-spin { width: 14px; height: 14px; margin-left: auto; align-self: center; }
  .st-delta { display: flex; align-items: center; gap: 3px; font: var(--xb-font-footnote); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .st-tr { width: 13px; height: 13px; stroke-width: 2.4; }
  .st-spark { display: block; width: 100%; height: 20px; margin-top: 3px; }

  xb-kv { display: flex; flex-direction: column; min-width: 0; }
  .kv-row { display: flex; align-items: baseline; gap: 10px; min-height: 26px; padding: 4px 0; font: var(--xb-font-subheadline); min-width: 0; }
  .kv-row + .kv-row { border-top: 0.5px solid var(--xb-separator); }
  .kv-row.tap { cursor: pointer; }
  .kv-row.tap:active { background: var(--xb-fill); }
  .kv-k { flex: 0 0 auto; max-width: 45%; color: var(--xb-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .kv-v { flex: 1 1 auto; text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .kv-row.tap .kv-v:not([class*="tone-"]) { color: var(--xb-accent-text); }
  .kv-g, .kv-spin { width: 14px; height: 14px; flex: none; align-self: center; color: var(--xb-muted); }

  /* agenda: the times in one column (subgrid: as wide as the widest), the titles after it */
  xb-agenda { display: grid; grid-template-columns: max-content minmax(0, 1fr) auto; column-gap: 10px; min-width: 0; }
  .ag-row { display: grid; grid-column: 1 / -1; grid-template-columns: subgrid; align-items: baseline; min-height: 26px; padding: 4px 0; font: var(--xb-font-subheadline); min-width: 0; }
  .ag-row + .ag-row { border-top: 0.5px solid var(--xb-separator); }
  .ag-row.tap { cursor: pointer; }
  .ag-row.tap:active { background: var(--xb-fill); }
  .ag-t { color: var(--xb-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .ag-main { display: flex; flex-direction: column; min-width: 0; }
  .ag-title { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .ag-d { font: var(--xb-font-footnote); color: var(--xb-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .ag-row .kv-g, .ag-row .kv-spin { grid-column: 3; }

  xb-meter { display: flex; min-width: 0; }
  xb-meter.m-bar { flex-direction: column; gap: 4px; }
  .mt-head { display: flex; justify-content: space-between; gap: 8px; font: var(--xb-font-footnote); }
  .mt-label { color: var(--xb-text); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .mt-fig { color: var(--xb-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .mt-track { position: relative; height: 6px; border-radius: 1px; background: var(--xb-fill); overflow: hidden; }
  .mt-fill { height: 100%; border-radius: 1px; }
  .mt-track > i { position: absolute; top: 0; bottom: 0; width: 1.5px; background: var(--xb-text); }
  xb-meter.m-ring { align-items: center; gap: 8px; }
  .mt-ring { width: 44px; height: 44px; flex: none; }
  .mt-text { display: flex; flex-direction: column; min-width: 0; font: var(--xb-font-footnote); }
  xb-meter.m-ring .mt-fig { font: var(--xb-font-headline); color: var(--xb-text); }

  xb-time { display: inline-block; white-space: nowrap; font-variant-numeric: tabular-nums; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  xb-stack.h > xb-time { flex: 0 1 auto; }
  xb-stack:not(.h) > xb-time { display: block; }

  xb-avatar { display: inline-flex; flex: none; align-items: center; justify-content: center; overflow: hidden; border-radius: var(--xb-radius);
    background: color-mix(in srgb, var(--av) 16%, var(--xb-surface)); color: var(--av); font-weight: 600; letter-spacing: 0; line-height: 1; }
  xb-avatar { position: relative; }
  xb-avatar img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
  xb-avatar img[data-failed] { display: none; }
  xb-avatar .ic { width: 60%; height: 60%; }

  xb-stepper { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .sp-label { flex: 1 1 auto; min-width: 0; font: var(--xb-font-subheadline); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  xb-stepper.cell .sp-label { font: var(--xb-font-body); } /* among a form's rows: as they are */
  .sp-ctl { display: inline-flex; align-items: center; flex: none; margin-left: auto; border-radius: var(--xb-radius); box-shadow: inset 0 0 0 1px var(--xb-border); }
  .sp-btn { width: 34px; height: 30px; display: flex; align-items: center; justify-content: center; color: var(--xb-accent-text); }
  .sp-btn:disabled { color: var(--xb-muted); opacity: 0.45; }
  .sp-btn:not(:disabled):active { background: var(--xb-fill); }
  .sp-btn .ic { width: 16px; height: 16px; stroke-width: 2.4; }
  .sp-val { min-width: 52px; padding: 0 4px; text-align: center; font: var(--xb-font-headline); font-variant-numeric: tabular-nums; display: flex; justify-content: center;
    box-shadow: inset 1px 0 0 var(--xb-border), inset -1px 0 0 var(--xb-border); line-height: 30px; }
  .sp-val .spin { width: 16px; height: 16px; align-self: center; }
  xb-stepper.disabled .sp-val { color: var(--xb-muted); }
  /* no label: the control takes the width (a small card's one control) */
  xb-stepper.bare .sp-ctl { flex: 1 1 auto; margin-left: 0; }
  xb-stepper.bare .sp-val { flex: 1 1 auto; }

  xb-slider { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .sl-head { display: flex; justify-content: space-between; gap: 8px; font: var(--xb-font-subheadline); }
  .sl-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sl-fig { color: var(--xb-muted); font-variant-numeric: tabular-nums; white-space: nowrap; display: flex; }
  .sl-fig .spin { width: 14px; height: 14px; }
  .sl-input { width: 100%; margin: 4px 0; accent-color: var(--xb-accent); height: 24px; }
  xb-slider.disabled { opacity: 0.55; }

  xb-skeleton { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .sk { display: block; height: 10px; border-radius: 1px; background: var(--xb-fill); }
  .sk.thin { height: 8px; }
  .sk.big { height: 20px; }
  xb-skeleton.sk-row { flex-direction: row; align-items: center; gap: 10px; }
  .sk-sq { width: 28px; height: 28px; flex: none; }
  .sk-col { display: flex; flex-direction: column; gap: 6px; flex: 1; min-width: 0; }
  xb-skeleton.sk-stat { gap: 5px; }
  .sk-chart { height: var(--xb-h-xs); }
`;
