// card.js — the webhooks tile's card on the app's mobile screens (xbin.json
// "mobile"; docs/native.md §The control kit): how many came in today and how
// many failed, then the last ones; a tap opens one. One read, GET /hooks,
// under its ETag; the backend says when something came in. native.js imports
// it, so a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import * as M from './model.js';

let st = null, failed = '';

function paint() {
  if (!st) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  const rows = M.rows(st);
  if (!(st.hooks || []).length) {
    native.cardState({ state: 'empty', text: 'No endpoints yet' });
    widget(html`<stack/>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104);
  const midnight = new Date().setHours(0, 0, 0, 0);
  const today = rows.filter((r) => r.at >= midnight), bad = today.filter((r) => !r.state.ok).length;
  const wide = box.span > 2;
  const came = html`<stat label="Today" value=${today.length} action=${{ open: '' }}/>`;
  const fails = html`<stat label="Failed" value=${bad} valueTone=${bad ? 'danger' : 'muted'} action=${{ open: '' }}/>`;
  // under the two figures, a line each: when, and what (24 pt, and 47 with its second line)
  const n = Math.max(0, Math.floor((room - 54 * k) / ((wide ? 47 : 24) * k)));
  widget(html`<stack gap="s">
    <grid columns="2" gap="s">${came}${fails}</grid>
    ${rows.length && n ? html`<agenda rows=${rows.slice(0, n).map((r) => ({ at: r.at, format: 'relative', title: r.title, tone: r.state.ok ? undefined : r.state.tone,
      detail: wide ? (r.state.ok ? r.text || undefined : r.state.word) : undefined, action: { open: `d=${r.id}` } }))}/>` : nothing}
    ${!rows.length && n ? html`<text style="footnote" tone="muted">Nothing has come in</text>` : nothing}
  </stack>`);
}

async function load() {
  try { st = (await cachedApi('/hooks')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
  if (st) native.ready();
}
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('changed', load);
  native.on('refresh', load);
  peekCached('/hooks').then((kept) => { if (kept && !st) { st = kept.data; paint(); native.ready(); } });
  paint();
  load();
}
