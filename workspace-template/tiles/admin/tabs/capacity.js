// tabs/capacity.js: how near the server is to its ends, a block of gauges on
// runtime → resources under the host's own facts (GET /capacity; an xbind
// without the route draws nothing). What a gauge says is capacity-model.js's.
import { html, nothing } from 'lit';
import { xbinApi as api } from '/vendor/bx-kit.js';
import { gauges } from './capacity-model.js';

const pct = (x) => `${(x * 100).toFixed(2)}%`;

const gauge = (g) => html`<div class="cap-g ${g.tone}" data-cap=${g.id} data-cap-tone=${g.tone || 'ok'} role="meter" aria-label=${g.label}
    aria-valuemin="0" aria-valuemax="100" aria-valuenow=${Math.round(g.fill * 100)} aria-valuetext=${g.aria} title=${g.title || nothing}>
  <div class="cap-h"><span class="l">${g.label}</span><span class="v"><b>${g.now}</b>${g.of ? html` <span>/ ${g.of}</span>` : nothing}</span></div>
  <div class="cap-b ${g.open ? 'open' : ''}" aria-hidden="true">
    <div class="cap-t"><i class="f" style=${g.fill ? `width:${pct(g.fill)}` : 'width:0;min-width:0'}></i>${g.rest ? html`<i class="f rest" style=${`left:${pct(g.fill)};width:${pct(g.rest)}`}></i>` : nothing}</div>
    ${g.mark === null ? nothing : html`<i class="m ${g.markTone}" style=${`left:${pct(g.mark)}`}></i>`}
  </div>
  <div class="cap-w">${g.highs.map((h) => html`<span title=${h.title || nothing}>${h.words}</span>`)}${g.hits
    ? html`<span class="x ${g.hits.tone}" data-cap-hits title=${g.hits.title}>${g.hits.words}</span>` : nothing}</div>
</div>`;

export const capacityBlock = (cap) => {
  const list = gauges(cap);
  return list.length ? html`<h4>Capacity</h4><div class="cap" data-cap-block>${list.map(gauge)}</div>` : nothing;
};

// CapacityPoll asks every ten seconds at most, as often as xbind itself looks
// again at what costs it a look, and only once a minute an xbind that doesn't
// answer (one from before the route).
export class CapacityPoll {
  constructor() { this.cap = null; this._next = 0; }
  async get(now = Date.now()) {
    if (now < this._next) return this.cap;
    this._next = now + 10000;
    try { this.cap = await api('/capacity'); } catch { this._next = now + 60000; }
    return this.cap;
  }
}
