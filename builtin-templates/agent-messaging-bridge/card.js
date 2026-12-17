// card.js — the messaging bridge's card on the xbin app's mobile screens
// (xbin.json "mobile"; docs/native.md §The control kit): whether it is
// connected and to what, since when, the last message in and the agent's
// last reply — when and who, never the words — the accounts waiting for a
// claim, the last error with Reconnect. One read, GET /card (card.go), under
// its ETag; the backend says when it changed (xbin.TileChanged), so the card
// reloads then and when the screen is pulled — never on a timer. Painted
// from the copy this phone kept (peekCached) while the runtime starts.
// native.js imports it: a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

// phaseOf: the connection's phase in words, with its glyph and tone (the
// native view says it the same way); `short`, the words a half-width card's
// headline holds.
export function phaseOf(phase, detail = '') {
  switch (phase) {
    case 'connected': return { word: 'Connected', detail: '', icon: 'check', tone: 'ok' };
    case 'needs-agent': return { word: 'Not bound to an agent', short: 'No agent', detail: 'Bind its agent interface to an agent', icon: 'warning', tone: 'warn' };
    case 'needs-secrets': return { word: 'Needs its credentials', short: 'No credentials', detail: detail ? `${detail}, on the web page` : 'On the web page', icon: 'key', tone: 'warn' };
    case 'error': return { word: 'Not connected', detail, icon: 'error', tone: 'danger' };
    default: return { word: 'Connecting…', detail, icon: 'clock', tone: 'warn' };
  }
}

let c = null;
let failed = '';

async function load() {
  try {
    c = (await cachedApi('/card')).data;
    failed = '';
  } catch (e) {
    failed = String(e.message ?? e);
  }
  paint();
}

// a moment: words, then the time the app keeps current
const at = (words, ms, quiet = true) => html`<stack axis="h" gap="xs" align="center">
  <text style="footnote" tone=${quiet ? 'muted' : undefined} lines="1">${words}</text><spacer/><time at=${ms} style="footnote" tone="muted"/></stack>`;

function paint() {
  if (!native.supports('cards')) return; // an app before the kit: its standard card
  if (!c) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="row"/><skeleton kind="text" lines="2"/></stack>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3 };
  // the rows it lays out in: the person's, or — at a large text size — what the box it grows to holds of rows
  // whose every line is textScale taller (grownHeight, docs/native.md §Cards): never fewer
  const k = Number(box.textScale) > 1 ? Number(box.textScale) : 1;
  const rows = box.rows === 'auto' ? 8 : Math.max(box.rows, Number(box.grownHeight) ? Math.floor((box.grownHeight / k + 44) / 52) : 0);
  const ph = phaseOf(c.phase, c.detail);
  // the phase in words, and — where there is room beside it — what it is connected to (two columns: the phase alone)
  const head = html`<stack axis="h" gap="xs" align="center">
    <icon name=${ph.icon} tone=${ph.tone}/><text style="headline" tone=${ph.tone === 'ok' ? undefined : ph.tone} lines="1">${box.span > 2 ? ph.word : ph.short ?? ph.word}</text>
    ${box.span > 2 ? html`<spacer/><text style="footnote" tone="muted" lines="1">${c.title}</text>` : nothing}</stack>`;
  const lastIn = c.lastIn ? at(`${c.lastIn.who || 'Someone'} in ${c.lastIn.where || 'a chat'}`, c.lastIn.at, false) : html`<text style="footnote" tone="muted">No message yet</text>`;
  const fix = c.phase === 'error' || c.phase === 'connecting'
    ? html`<button style="bordered" size="s" icon="refresh" action=${{ call: { path: '/reconnect', then: 'refresh' } }}>Reconnect</button>`
    : c.phase !== 'connected' ? html`<button style="bordered" size="s" icon="external" action=${{ web: '' }}>Open the page</button>` : nothing;
  const counts = html`<stack axis="h" gap="xs" align="center">
    <text style="footnote" tone="muted" lines="1">${`${c.in} in, ${c.out} ${c.out === 1 ? 'reply' : 'replies'}`}</text><spacer/>
    ${c.unclaimed ? html`<text style="footnote" tone="warn" lines="1">${`${c.unclaimed} to claim`}</text>` : nothing}</stack>`;
  if (box.span <= 2) {
    widget(html`<stack gap="xs">${head}
      ${rows >= 2 ? (ph.detail ? html`<text style="footnote" tone="muted" lines=${rows >= 3 ? 2 : 1}>${ph.detail}</text>` : lastIn) : nothing}
      ${rows >= 3 ? (fix !== nothing ? fix : counts) : nothing}</stack>`);
    return;
  }
  const stats = html`<grid columns="3" gap="s">
    <stat label="In" value=${c.in} unit=${c.in === 1 ? 'message' : 'messages'}/>
    <stat label="Replies" value=${c.out}/>
    <stat label="Channels" value=${`${c.claimed} of ${c.accounts}`} delta=${c.unclaimed ? `${c.unclaimed} to claim` : undefined} deltaTone="warn"/>
  </grid>`;
  // what fits: a problem's words come first, then the numbers, then the moments
  const roomy = rows >= 5 || (rows >= 4 && !ph.detail);
  widget(html`<stack gap="s">
    ${head}
    ${ph.detail ? html`<text style="footnote" tone="muted" lines="2">${ph.detail}</text>` : nothing}
    ${roomy ? stats : counts}
    ${lastIn}
    ${c.lastOut && roomy && (fix === nothing || rows >= 5) ? at(`The agent replied in ${c.lastOut.where || 'a chat'}`, c.lastOut.at) : nothing}
    ${rows >= 5 && c.since && c.phase === 'connected' ? at('Connected since', c.since) : nothing}
    ${rows >= 6 && c.lastError && c.phase === 'connected' ? at(`Last error: ${c.lastError.text}`, c.lastError.at) : nothing}
    ${fix}
  </stack>`);
}

// only an app that shows the kit's cards hears anything from here
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('widgetsize', paint);
  native.on('changed', load);
  native.on('refresh', load);
}

async function start() {
  if (!native.supports('cards')) return;
  const kept = await peekCached('/card');
  if (kept) c = kept.data;
  paint();
  if (c) native.ready(); // the kept answer is real data too
  await load();
  if (c) native.ready();
}
start();
