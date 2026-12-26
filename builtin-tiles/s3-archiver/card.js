// card.js — the S3 archiver's card on the app's mobile screens (xbin.json
// "mobile"; docs/native.md §The control kit): when the last backup came, how
// much is kept, and what failed or is late when something is. One read, GET
// /overview, under its ETag; the backend says when a backup came. native.js
// imports it, so a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import * as M from './model.js';

let o = null, failed = '';

function paint() {
  if (!o) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  if (!o.configured || !o.mayChange) {
    native.cardState({ state: 'empty', text: o.configured ? o.bucket : 'No bucket yet' });
    widget(html`<stack/>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const wide = box.span > 2, last = M.newest(o), bad = o.failures || [], late = (o.tiles || []).filter((t) => M.late(t) && !bad.some((f) => f.key === t.key));
  const words = o.error ? { tone: 'danger', icon: 'error', text: M.why(o.error) } : bad.length ? { tone: 'danger', icon: 'error', text: `${bad.length} failed` }
    : late.length ? { tone: 'warn', icon: 'timer', text: `${late.length} late` } : { tone: 'ok', icon: 'check-circle', text: 'All backed up' };
  const n = Math.max(0, Math.floor((room - (wide ? 32 : 52)) / 27));
  const rows = [...bad.map((f) => ({ label: f.tile || f.key, value: M.why(f.error), tone: 'danger', action: { open: `t=${f.key}` } })),
    ...late.map((t) => ({ label: M.name(t), value: 'Late', tone: 'warn', action: { open: `t=${t.key}` } })),
    ...(o.tiles || []).filter((t) => t.key && !late.includes(t) && !bad.some((f) => f.key === t.key)).map((t) => ({ label: M.name(t), value: M.size(t.size), action: { open: `t=${t.key}` } }))].slice(0, n);
  widget(html`<stack gap="s">
    <stack axis="h" gap="s"><icon name=${words.icon} tone=${words.tone}/><text style="headline" lines="1">${words.text}</text>${wide && last ? html`<spacer/><time at=${last} style="footnote" tone="muted"/>` : nothing}</stack>
    ${!wide && last ? html`<stack axis="h" gap="s"><time at=${last} style="footnote" tone="muted"/>${k > 1 ? nothing : html`<text style="footnote" tone="muted">${M.size(o.bytes)}</text>`}</stack>` : nothing}
    ${wide && rows.length ? html`<kv rows=${rows}/>` : rows.length ? html`<agenda rows=${rows.map((r) => ({ title: r.label, tone: r.tone, action: r.action }))}/>` : nothing}
  </stack>`);
}

async function load() {
  try { o = (await cachedApi('/overview')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
  if (o) native.ready();
}
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('changed', load);
  native.on('refresh', load);
  peekCached('/overview').then((k) => { if (k && !o) { o = k.data; paint(); native.ready(); } });
  paint();
  load();
}
