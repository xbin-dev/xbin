// card-controls — a home's card on a mobile screen (D350): every control the
// kit lets a card work in place, each with a declarative action THE APP
// sends to the tile's own API (no handler for its change or tap, so a card
// drawn from a kept copy works the same): a toggle and a picker PUT their
// value, a slider PATCHes its with a body of its own, a stepper PUTs, and a
// filled button POSTs a scene and refreshes. The tile hears each call come
// back (@done: a live runtime only) and says so in one line.
import { html, render, widget, native, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let s = null;
let said = '';
async function load() { s = await selfApi('/home'); paint(); native.ready(); }
const done = (what) => (e) => { said = e.ok ? `${what} saved` : `${what} failed (${e.status})`; paint(); };

function paint() {
  render(html`<screen title="Home" style="form"><section><row title="Mode" detail=${s?.mode ?? '…'}/></section></screen>`);
  if (!s) { widget(html`<skeleton kind="row"/>`); return; }
  const small = (native.card?.span ?? 2) < 4;
  const porch = html`<toggle label="Porch light" value=${s.porch} action=${{ call: { method: 'PUT', path: '/lights/porch' } }} @done=${done('Porch light')}/>`;
  const fan = html`<stepper label="Fan" value=${s.fan} min=${0} max=${5} action=${{ call: { method: 'PUT', path: '/fan' } }} @done=${done('Fan')}/>`;
  const night = html`<button style="filled" size=${small ? 's' : 'm'} icon="moon" action=${{ call: { path: '/scenes/night', then: 'refresh' } }} @done=${done('Night')}>Night</button>`;
  const status = said ? html`<text style="caption" tone="muted" lines="1">${said}</text>` : nothing;
  if (small) { widget(html`<stack gap="s">${porch}${fan}${night}${status}</stack>`); return; }
  widget(html`<stack gap="s">
    ${porch}
    <picker style="segmented" value=${s.mode} options=${[{ value: 'home', label: 'Home' }, { value: 'eco', label: 'Eco' }, { value: 'away', label: 'Away' }]}
      action=${{ call: { method: 'PUT', path: '/mode' } }} @done=${done('Mode')}/>
    <slider label="Hall dimmer" value=${s.dimmer} min=${0} max=${100} step=${5} unit="%" action=${{ call: { method: 'PATCH', path: '/lights/hall', body: { scene: 'evening' } } }} @done=${done('Dimmer')}/>
    ${fan}
    <stack axis="h" gap="s" align="center">${night}
      <button style="plain" icon="lock" action=${{ call: { path: '/doors/lock', confirm: { title: 'Lock every door?', message: 'The garage too.', label: 'Lock' } } }}>Lock all</button>
      <spacer/>${status}
    </stack>
  </stack>`);
}
native.on('card', paint);
native.on('refresh', load);
paint();
load();
