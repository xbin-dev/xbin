// examples/counter-go/card.js — the counter's card on the xbin app's mobile
// screens (xbin.json "mobile": {"screen": "./card.js"}; docs/native.md §The
// control kit, D350). The app boots this module alone for a card — small and
// quick — and native.js imports it, so a runtime opened for the whole tile
// draws the card too. Laid out for the card's box (xbin.native.card): the
// count with its recent increments and the goal as a ring; +step, the goal
// and the step as declarative calls THE APP sends to this tile's API, so a
// card drawn from a kept copy works the same; the last increments, each
// opening the History screen. It paints from the kept copy at once
// (peekCached), revalidates under the backend's ETag (cachedApi), says
// ready() once it shows real data, and reloads only when the backend says
// something changed (on('changed')) or the screen is pulled (on('refresh')).
// An app before the kit gets the card it always had: the count and a +1.
import { html, widget, native, repeat, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached, selfApi } from '/vendor/bx-kit.js';

let s = null;
let busy = false;

async function load() {
  try {
    s = (await cachedApi('/stats')).data;
    native.cardState(null);
  } catch (e) {
    if (!s) native.cardState({ state: 'error', text: String(e.message ?? e) });
  }
  paint();
  if (s) native.ready();
}

// An app that shows no kit cards (no `cards`): its card, with the +1 the tile runs.
async function inc() {
  busy = true; paint();
  try { await selfApi('/count', { method: 'POST' }); await load(); } finally { busy = false; paint(); }
}
function classic() {
  widget(html`
    <stack axis=${native.widgetSize === 'wide' ? 'h' : 'v'} gap="s" align="center">
      <text style="caption" tone="muted">Counter</text>
      <text style="largeTitle">${s?.count ?? '…'}</text>
      <button role="primary" icon="plus" ?busy=${busy} @tap=${inc}>${`+${s?.step ?? 1}`}</button>
    </stack>`);
}

export function paintCard() {
  if (!native.supports('cards')) { classic(); return; }
  if (!s) { widget(html`<grid columns="2"><skeleton kind="stat"/><skeleton kind="chart"/></grid>`); return; }
  const box = native.card ?? (native.widgetSize === 'wide' ? { span: 4, rows: 3 } : { span: 2, rows: 3 });
  // the rows it lays out in: the person's, or — at a large text size — what the box it grows to holds of rows
  // whose every line is textScale taller (grownHeight, docs/native.md §Cards): never fewer
  const k = Number(box.textScale) > 1 ? Number(box.textScale) : 1;
  const rows = box.rows === 'auto' ? 8 : Math.max(box.rows, Number(box.grownHeight) ? Math.floor((box.grownHeight / k + 44) / 52) : 0);
  const recent = s.history.map((h) => h.count).reverse();
  // the delta's line only where the card has room for it (two rows hold the count and +1 alone)
  const moved = rows >= 3 && s.history.length > 0;
  const count = html`<stat label="Count" value=${s.count} delta=${moved ? `+${s.step} a tap` : undefined}
    trend=${moved ? 'up' : undefined} deltaTone="muted" spark=${rows >= 6 && recent.length > 1 ? recent : undefined}
    action=${{ open: 'history' }}/>`;
  const plus = html`<button style="filled" size="s" icon="plus" action=${{ call: { path: '/count', then: 'refresh' } }}>${`+${s.step}`}</button>`;
  if (box.span <= 2) {
    widget(rows <= 2 ? html`<stack axis="h" gap="s" align="center">${count}${plus}</stack>` : html`<stack gap="s">${count}${plus}</stack>`);
    return;
  }
  const goal = html`<meter label="Goal" kind="ring" value=${s.count} max=${s.goal} detail=${`${s.count} of ${s.goal}`}
    tone=${s.count >= s.goal ? 'ok' : 'accent'}/>`;
  const last = s.history[0];
  const reset = html`<button style="plain" size="s" role="destructive" icon="trash"
    action=${{ call: { path: '/reset', confirm: { title: 'Reset the counter?', message: 'The count and its history go.', label: 'Reset', destructive: true }, then: 'refresh' } }}>Reset</button>`;
  widget(html`<stack gap="s">
    <grid columns="2" gap="m">${count}${goal}</grid>
    <stack axis="h" gap="s" align="center">${plus}${rows >= 6 ? reset : ''}<spacer/>
      ${rows >= 4 ? html`<stepper label="Goal" value=${s.goal} min=${10} max=${1000} step=${10} action=${{ call: { method: 'PUT', path: '/goal' } }}/>` : nothing}
    </stack>
    ${rows >= 5 ? html`<slider label="Step" value=${s.step} min=${1} max=${10} step=${1} action=${{ call: { method: 'PUT', path: '/step', then: 'refresh' } }}/>` : nothing}
    ${rows >= 5 && last ? html`<stack axis="h" gap="xs" align="center">
      <avatar name=${last.by} size="s"/><text style="footnote" lines="1">${`${last.by} counted ${last.count}`}</text><spacer/>
      <time at=${last.at} style="footnote" tone="muted"/>
    </stack>` : nothing}
    ${rows >= 6 && s.history.length > 1 ? html`<group title="Earlier">
      <kv rows=${s.history.slice(1, 4).map((h) => ({ label: `${h.count}`, value: h.by, action: { open: 'history' } }))}/>
    </group>` : nothing}
  </stack>`);
}
const paint = paintCard;

native.on('card', paint);
native.on('widgetsize', paint);
native.on('changed', load);
native.on('refresh', load);
const kept = await peekCached('/stats');
if (kept) s = kept.data;
paint();
load();
