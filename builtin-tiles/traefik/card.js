// card.js — the public HTTPS tile's card on the app's mobile screens
// (xbin.json "mobile"; docs/native.md §The control kit): whether all is
// well, and the sites that aren't right, or the next certificates to end.
// One read, GET /state, under its ETag. native.js imports it, so a runtime
// opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import * as M from './model.js';

let st = null, failed = '';

function paint() {
  if (!st) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="row"/><skeleton kind="row"/></stack>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const wide = box.span > 2, o = M.overall(st), rs = M.routes(st), bad = rs.filter((r) => !r.state.ok);
  const n = Math.max(0, Math.floor((room - 32) / 27)), shown = (bad.length ? bad : rs).slice(0, n);
  widget(html`<stack gap="s">
    <stack axis="h" gap="s"><icon name=${o.icon} tone=${o.tone}/><text style="headline" lines="1">${wide || o.title.length < 16 ? o.title : o.ok ? 'Up' : bad.length ? `${bad.length} not right` : o.title}</text></stack>
    ${shown.length ? (wide
      ? html`<kv rows=${shown.map((r) => ({ label: r.host, value: r.state.word || M.left(r), tone: r.state.ok ? 'muted' : r.state.tone, action: { open: `host=${r.host}` } }))}/>`
      : html`<agenda rows=${shown.map((r) => ({ title: r.host, tone: r.state.ok ? undefined : r.state.tone, action: { open: `host=${r.host}` } }))}/>`)
      : rs.length || !n ? nothing : html`<text style="footnote" tone="muted">No site yet</text>`}
  </stack>`);
}

async function load() {
  try { st = (await cachedApi('/state')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
  if (st) native.ready();
}
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('changed', load);
  native.on('refresh', load);
  peekCached('/state').then((k) => { if (k && !st) { st = k.data; paint(); native.ready(); } });
  paint();
  load();
}
