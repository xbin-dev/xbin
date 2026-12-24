/**
 * chat/gauge.js — how full something is, seen and not read
 * (/vendor/chat/gauge.js, revision 14; D414): a conversation's context of
 * its budget, a quota, a limit.
 *
 *   ring({used, of, tone?, label})          16 px, for a head or a chip
 *   bar({used, of, marks?, tone?, label})   a panel's: the bar and its
 *                                           figures ("16k / 985k") beside it
 *
 * lit templates; gaugeCssText is their stylesheet (chatCssText carries it).
 * label: what is measured, for assistive tech, which reads the figures
 * after it. of 0 or missing: not known, an empty dashed gauge with the used
 * figure alone. marks: [{at, label}], a tick on the bar with a tip. The
 * tone is '' under WARN, 'warn' from it, 'bad' from BAD, or the caller's.
 * Pure but for the templates: share(), toneOf(), amount(), figures().
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { amount, figures, share, toneOf } from './gauge-model.js';

export { amount, figures, share, toneOf, WARN, BAD } from './gauge-model.js';

const meter = (g, label) => ({ now: Math.round(share(g) * 100), text: `${label ? `${label}: ` : ''}${figures(g)}` });

export function ring(g) {
  const p = share(g), m = meter(g, g.label), known = Number(g.of) > 0;
  return html`<span class="bxc-ring ${known ? toneOf(g) : 'unknown'}" role="meter" aria-valuemin="0" aria-valuemax="100" aria-valuenow=${known ? m.now : nothing} aria-valuetext=${m.text} aria-label=${g.label || nothing}
    style=${`--p:${(p > 0 ? Math.max(p, 0.04) : 0).toFixed(3)}`}></span>`;
}

export function bar(g) {
  const p = share(g), m = meter(g, g.label), known = Number(g.of) > 0;
  return html`<span class="bxc-gauge"><span class="bxc-bar ${known ? toneOf(g) : 'unknown'}" role="meter" aria-valuemin="0" aria-valuemax="100" aria-valuenow=${known ? m.now : nothing} aria-valuetext=${m.text} aria-label=${g.label || nothing}
      style=${`--p:${(p > 0 ? Math.max(p, 0.01) : 0).toFixed(3)}`}>${known ? (g.marks || []).filter((k) => k.at > 0 && k.at < g.of).map((k) => html`<i style=${`left:${((k.at / g.of) * 100).toFixed(1)}%`} data-tip=${k.label || nothing}></i>`) : nothing}</span>
    <span class="bxc-gfig" aria-hidden="true">${known ? html`<b>${amount(g.used)}</b> / ${amount(g.of)}` : html`<b>${amount(g.used)}</b>`}</span></span>`;
}
