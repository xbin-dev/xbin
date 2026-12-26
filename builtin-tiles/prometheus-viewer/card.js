// card.js — the Prometheus viewer's card on the app's mobile screens
// (xbin.json "mobile"; docs/native.md §The control kit): the metrics one
// keeps, each with its figure and its last hour, and what doesn't answer.
// The tile has no backend: the card scrapes a few times when it is shown
// (a rate needs two) and when the screen is pulled. native.js imports it, so a
// runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { asEndpoints, epLabel, scrape } from './prom.js';
import * as M from './model.js';
import * as K from './store.js';

const eps = asEndpoints(xbin.iface('sources')), names = eps.map(epLabel), hist = new Map();
let sources = null, all = [], kept = [];

function paint() {
  if (!eps.length) { native.cardState({ state: 'empty', text: 'Nothing to read yet' }); widget(html`<stack/>`); return; }
  if (!sources) { native.cardState({ state: 'loading' }); widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="chart"/></stack>`); return; }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const wide = box.span > 2, down = sources.map((s, i) => (s.error ? names[i] : '')).filter(Boolean);
  const mine = kept.map((id) => all.find((m) => m.id === id)).filter(Boolean);
  const line = down.length ? html`<stack axis="h" gap="xs"><icon name="error" tone="danger"/><text style="footnote" tone="danger" lines="1">${`${down.map(M.short).join(', ')} down`}</text></stack>` : nothing;
  if (down.length && room < 74) { // (no room for a figure under the line: what is wrong comes first)
    widget(html`<stat label="Down" value=${down.length > 1 ? `${down.length} of ${names.length}` : M.short(down[0])} valueTone="danger" action=${{ open: '' }}/>`);
    return;
  }
  const rows = Math.max(1, Math.floor((room - (down.length ? 26 : 0)) / 78));
  const shown = (mine.length ? mine : all).slice(0, rows * (wide ? 2 : 1));
  widget(html`<stack gap="s">
    ${line}
    <grid columns=${wide ? 2 : 1} gap="m">${shown.map((m) => {
      const r = M.row(m, hist), s = m.series.map((x) => M.line(m, x, hist)).sort((a, b) => (b.at(-1)?.[1] || 0) - (a.at(-1)?.[1] || 0))[0] || [];
      return html`<stat key=${m.id} label=${m.title} value=${r.text} spark=${s.length > 2 && room >= 76 ? s.map((p) => p[1]) : nothing} action=${{ open: `m=${encodeURIComponent(m.id)}` }}/>`;
    })}</grid>
  </stack>`);
}

async function load() {
  if (!eps.length) return paint();
  sources = await scrape(eps, hist, undefined, M.KEEP);
  all = sources.flatMap((s, i) => (s.metrics ? M.catalogue(s.metrics, i, names[i]) : []));
  paint();
  native.ready();
}
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('refresh', load);
  paint();
  K.readKept().then(async (ids) => { kept = ids; await K.readSamples(hist, names); for (let i = 0; i < 4; i++) { await load(); await new Promise((r) => { setTimeout(r, 3000); }); } });
}
