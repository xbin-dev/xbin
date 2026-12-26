// card.js — the LLM gateway's card on the app's mobile screens (xbin.json
// "mobile"; docs/native.md §The control kit): today's cost (or requests),
// the last days as bars, and what is wrong when something is. One read, GET
// /overview, under its ETag; the backend says when a call ended. native.js
// imports it, so a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import * as M from './model.js';

let o = null, failed = '';

function paint() {
  if (!o) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="chart"/></stack>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const wide = box.span > 2, t = M.today(o), kinds = M.figures(o), kind = kinds[0], money = kind === 'cost';
  const week = M.series(o, kind, 7), bad = o.backends.map((b) => ({ b, s: M.state(b, null) })).filter((x) => !x.s.ok);
  const chart = wide && room - 60 - (bad.length ? 26 : 0) >= 96;         // the days as bars where they fit, else as a line
  const spark = chart || room < 72 ? nothing : week.points.map((p) => p[1]); // (a figure with its line is 71 pt)
  const first = money ? html`<stat label="Cost today" value=${M.money(t.cost)} spark=${spark} action=${{ open: '' }}/>`
    : html`<stat label="Requests today" value=${M.count(t.reqs)} spark=${spark} action=${{ open: '' }}/>`;
  const line = bad.length ? html`<stack axis="h" gap="xs"><icon name=${bad[0].s.icon} tone=${bad[0].s.tone}/><text style="footnote" tone=${bad[0].s.tone} lines="1">${`${bad[0].b.name}: ${bad[0].s.word.toLowerCase()}`}</text></stack>` : nothing;
  if (!wide) {
    widget(html`<stack gap="s">${first}${room >= 96 ? line : nothing}</stack>`);
    return;
  }
  widget(html`<stack gap="s">
    <grid columns="3" gap="s">${first}
      ${money ? html`<stat label="Requests" value=${M.count(t.reqs)} action=${{ open: '' }}/>` : html`<stat label="Running" value=${String(o.backends.reduce((a, b) => a + b.active, 0))} action=${{ open: '' }}/>`}
      <stat label="Tokens" value=${M.count(t.tokIn + t.tokOut)} action=${{ open: '' }}/></grid>
    ${chart ? html`<chart kind="bar" x="category" height="s" series=${[{ name: M.FIGURES[kind].label, points: week.points }]}/>` : nothing}
    ${line}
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
