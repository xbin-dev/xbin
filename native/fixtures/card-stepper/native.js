// card-stepper — a thermostat's card on a mobile screen (D350): a stepper
// whose change THE APP sends to the tile's own API — a declarative call, no
// handler, so a card drawn from a kept copy works the same — then refreshes.
// The tile paints from its kept copy at once (peekCached: the per-tile
// store), revalidates (cachedApi: If-None-Match, a 304 here), and says
// ready() once it shows real data; on('refresh') and on('changed') reload.
import { html, render, widget, native } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

let target = null;
async function load() {
  target = (await cachedApi('/target')).data.target;
  paint();
  native.ready();
}
function paint() {
  render(html`<screen title="Heating" style="form"><section>
    <row title="Living room" detail=${target == null ? '…' : `${target} °C`}/>
  </section></screen>`);
  widget(html`<stack gap="xs">
    <text style="footnote" tone="muted" lines="1">Living room target</text>
    <stepper value=${target ?? undefined} min=${16} max=${26} step=${0.5} unit="°C"
      action=${{ call: { method: 'PUT', path: '/target', then: 'refresh' } }}/>
  </stack>`);
}
native.on('refresh', load);
native.on('changed', load);
const kept = await peekCached('/target');
if (kept) target = kept.data.target;
paint();
load();
