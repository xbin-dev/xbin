// native/list.js — the conversations: who or which channel, the last thing
// said, what failed and why; swiped to try again. Over them what is in the
// way of messages, with the one button that helps.
import { repeat } from '/vendor/xb-native.js';
import * as B from '../model/bridge.js';
import { s, set, act, said, post, load, openTalk, reconnect, banner, button, blank, can, mayWrite, html, nothing } from './ui.js';

export const retry = (id) => act(`retry:${id}`, async () => { await post(`/messages/${id}/retry`); said('Being sent again', 'refresh'); await load(); });

const row = (r) => html`
  <row title=${r.title} titleLines="1" avatar=${r.dm ? { name: r.title } : nothing} icon=${r.dm ? nothing : r.icon} detailAt=${r.at} detailPlace="title" subtitle=${r.line} subtitleLines="2" text=${r.text || nothing} textLines="1"
      live=${r.live || nothing} badge=${r.older > 0 ? `${r.older} failed` : nothing} badgeTone="danger" tone=${r.failed ? 'danger' : nothing} selected=${!!s.open && r.key === `${s.open.account}|${s.open.id}`}
      @tap=${() => openTalk(...r.key.split('|'))}>
    ${r.retry ? html`<actions edge="leading" full menu="press"><button icon="refresh" tone="accent" @tap=${() => retry(r.last.id)}>Try again</button></actions>` : nothing}
    ${r.last.text && !r.last.hidden ? html`<actions menu="press"><button icon="copy" place="menu" copy=${r.last.text}>Copy the last message</button></actions>` : nothing}
  </row>`;

// wants: what is in the way of messages.
export function wants() {
  if (s.down && !s.st) return html`<notice tone="danger" title="The bridge can't be reached" text=${s.down}>${can.notice() ? button('Try again', load, { icon: 'refresh' }) : nothing}</notice>`;
  const n = s.st && B.next(s.st, xbin.self);
  if (!n) return nothing;
  const b = n.id === 'agent' ? button(n.do, null, { icon: 'copy', copy: n.copy }) : n.id === 'secrets' || n.auth ? button(n.do, () => set({ sheet: { kind: 'secrets', v: {} } }), { icon: 'key' })
    : n.id === 'connect' ? button(n.do, reconnect, { icon: 'refresh', busy: s.busy === 'reconnect' }) : nothing;
  return html`<notice tone=${n.tone} title=${n.id.startsWith('claim:') ? `${n.title} is not claimed` : n.title} text=${n.text || nothing}>${can.notice() && (mayWrite() || n.id === 'agent') ? b : nothing}</notice>`;
}

export const tryIt = () => openTalk('console', 'D1');

export function listScreen() {
  const st = s.st, list = s.list;
  const name = st?.info?.title || st?.state?.platform || 'Messages';
  const accounts = st?.state?.accounts || [];
  const chips = B.filters(list || [], accounts);
  const filter = chips.some((c) => c.value === s.filter) ? s.filter : 'all';
  const rows = list ? B.shown(list, { filter, query: s.query }) : [];
  const ph = st && B.phaseOf(st.state?.phase, st.state?.detail);
  const console_ = mayWrite() && st?.state?.platform === 'console' && st.state.phase === 'connected';
  const way = wants();
  return html`<screen title=${name} subtitle=${ph ? ph.word : nothing} style="list" large refreshable refreshing=${s.refreshing} @refresh=${async () => { set({ refreshing: true }); await load(); set({ refreshing: false }); }}
      search=${(list || []).length > 8 || s.query ? s.query : nothing} searchPlaceholder="Person, channel, words" @search=${(e) => set({ query: e.value })}>
    <toolbar>${console_ ? html`<button icon="compose" @tap=${tryIt}>Try it</button>` : nothing}<button icon="plug" @tap=${() => set({ screen: 'connect', open: null, err: '' })}>Connection</button></toolbar>
    ${chips.length ? html`<picker style=${can.chips() ? 'chips' : 'segmented'} value=${filter} options=${chips} @change=${(e) => set({ filter: e.value })}/>` : nothing}
    ${!rows.length && (list || s.down) ? html`${s.err ? html`<section>${banner()}</section>` : nothing}${way === nothing ? nothing : html`<section>${way}</section>`}
        ${s.query ? blank('search', `Nothing for “${s.query}”`) : way === nothing ? blank('chat', 'No message yet', console_ ? button('Say something', tryIt) : nothing) : nothing}`
      : html`<list style="plain">${banner()}${way}${!list ? html`<section><stack gap="xl">${[0, 1, 2, 3, 4].map(() => html`<skeleton kind="row"/>`)}</stack></section>` : repeat(rows, (r) => r.key, row)}</list>`}
  </screen>`;
}
