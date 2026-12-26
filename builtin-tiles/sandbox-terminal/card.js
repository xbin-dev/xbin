// card.js — sandbox-terminal's card on the app's mobile screens (xbin.json
// "mobile"; docs/native.md §The control kit): the sandboxes that run, each
// one tap from its terminals. One read, GET /sandboxes, when it is shown and
// when the screen is pulled: the managers don't say when one starts.
// native.js imports it, so a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import * as T from './sbxterm.js';
import * as M from './model.js';

let list = null, failed = '';
const open = (r) => ({ open: `s=${encodeURIComponent(r.key)}` });

function paint() {
  if (!list) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  const none = M.empty(list, xbin.self);
  if (none) { native.cardState({ state: 'empty', text: none.title }); widget(html`<stack/>`); return; }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const rows = M.order(T.groups(list).flatMap((g) => g.rows)), up = rows.filter((r) => r.state === 'running').length;
  const n = Math.max(0, Math.floor((room - 54) / 28)); // (the figure and the gap under it, then a line each)
  widget(html`<stack gap="s">
    <stat label="Running" value=${String(up)} unit=${`of ${rows.length}`} action=${{ open: '' }}/>
    ${!n ? nothing : box.span > 2 ? html`<kv rows=${rows.slice(0, n).map((r) => ({ label: r.name, value: M.row(r).state, tone: M.row(r).tone, action: open(r) }))}/>`
      : html`<agenda rows=${rows.slice(0, n).map((r) => ({ title: r.name, tone: r.state === 'running' ? undefined : M.row(r).tone, action: open(r) }))}/>`}
  </stack>`);
}

async function load() {
  try { list = (await cachedApi('/sandboxes')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
  if (list) native.ready();
}
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('refresh', load);
  peekCached('/sandboxes').then((k) => { if (k && !list) { list = k.data; paint(); native.ready(); } });
  paint();
  load();
}
