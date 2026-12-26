// card.js — the egress approver's card on the app's mobile screens
// (xbin.json "mobile"; docs/native.md §The control kit): what asks, with
// Allow and Block on it (the app sends them to this tile's own API, also
// from the copy it kept), or that nothing does. One read, GET /state, under
// its ETag; the backend says when something asks. native.js imports it, so a
// runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import { norm } from './fmt.js';
import * as M from './model.js';

let st = null, failed = '';
const call = (path, ip) => ({ call: { path, body: { ip }, then: 'refresh' } });

function paint() {
  if (!st) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  if (!st.clients && !st.pending.length && !st.approved.length) {
    native.cardState({ state: 'empty', text: 'No tile goes through here' });
    widget(html`<stack/>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const wide = box.span > 2, waits = M.lists(st).pending;
  if (!waits.length) {
    widget(html`<stack gap="s">
      <stack axis="h" gap="s"><icon name="shield" tone="ok"/><text style="headline">Nothing asks</text></stack>
      <grid columns="2" gap="s"><stat label="Allowed" value=${st.approved.length} action=${{ open: '' }}/><stat label="Blocked" value=${st.denied.length} action=${{ open: '' }}/></grid>
    </stack>`);
    return;
  }
  // each: its name, where and what for, its answers (90 pt; on a narrow card without the second line 70)
  const may = st.mayDecide, each = (wide ? 90 : 70) - (may ? 0 : 36), n = Math.max(1, Math.floor((room + 8) / each));
  const shown = waits.slice(0, n), more = waits.length - shown.length;
  widget(html`<stack gap="s">
    ${shown.map((v, i) => html`<stack key=${v.ip} gap="xs">
      ${i ? html`<divider/>` : nothing}
      <stack axis="h" gap="s"><text style="headline" lines="1">${M.title(v)}</text>${wide && !i && more > 0 ? html`<spacer/><button style="plain" size="s" action=${{ open: '' }}>${`${more} more`}</button>` : nothing}</stack>
      ${wide ? html`<text style="footnote" tone="muted" lines="1">${M.asks(v)}</text>` : nothing}
      ${may ? html`<stack axis="h" gap="s">
        <button style="filled" size="s" action=${call('/approve', v.ip)}>Allow</button>
        ${wide ? html`<button style="tinted" size="s" action=${{ call: { path: '/approve', body: { ip: v.ip, seconds: 3600 }, then: 'refresh' } }}>For an hour</button>` : nothing}
        <button style="tinted" size="s" tone="danger" action=${call('/deny', v.ip)}>Block</button>
      </stack>` : nothing}
    </stack>`)}
    ${!wide && more > 0 && room >= each * n + 20 ? html`<text style="footnote" tone="muted">${`${more} more`}</text>` : nothing}
  </stack>`);
}

async function load() {
  try { st = norm((await cachedApi('/state')).data); failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
  if (st) native.ready();
  const n = st?.mayDecide ? st.pending.length : 0; // (what waits for this person)
  if (st) native.meta({ badge: n ? String(n) : null, live: n ? 'needs' : null });
}
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('changed', load);
  native.on('refresh', load);
  peekCached('/state').then((kept) => { if (kept && !st) { st = norm(kept.data); paint(); native.ready(); } });
  paint();
  load();
}
