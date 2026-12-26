// native/list.js — the inbox: what waits for the person under its own header,
// then the rest; filters, a search that can be narrowed to repositories.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { s, set, open, mark, loadInbox, leave, setTell, noOffer } from './state.js';
import { filters, shown, line, oneOwner, itemKey, repoSuggestions } from '../model/inbox.js';
import { can } from './compat.js';

const web = () => can('action.link');

const row = (short) => (it) => {
  const l = line(it, short);
  return html`
    <row icon=${l.icon} tone=${l.tone} title=${it.title} titleLines="2" ?unread=${it.unread} live=${l.live ?? nothing} detailAt=${it.updated} detailPlace="title"
        subtitle=${l.words} subtitleLines="2"
        ?selected=${!!s.stack[0] && itemKey(s.stack[0]) === itemKey(it)} @tap=${() => open(it)}>
      <actions edge="leading" full menu="press">
        <button icon=${it.unread ? 'mail-open' : 'mail'} tone="accent" @tap=${() => mark(it, !it.unread)}>${it.unread ? 'Read' : 'Unread'}</button>
      </actions>
      <actions menu="press">
        ${it.url ? html`<button icon="copy" tone="muted" copy=${it.url}>Copy link</button>
          ${web() ? html`<button icon="external" @tap=${() => leave(it.url)}>GitHub</button>` : nothing}
          <button place="menu" icon="share" @tap=${() => native.share({ url: it.url, text: it.title })}>Share…</button>` : nothing}
      </actions>
    </row>`;
};
const group = (items) => repeat(items, itemKey, row(oneOwner(s.inbox.items)));

// what stands where rows would: grey shapes until the first answer, one word when there are none
function instead(items) {
  if (!s.inbox) return s.failed ? nothing : html`<section><stack gap="xl">${[1, 2, 3, 4, 5, 6, 7].map(() => html`<skeleton kind="row"/>`)}</stack></section>`;
  if (items.length || s.failed) return nothing;
  if (s.query || s.repos.length) return html`<empty icon="search" title="Nothing found"/>`;
  return html`<empty icon="check-circle" title=${s.filter === 'waits' ? 'Nothing waits for you' : 'Nothing open'}/>`;
}

export function list() {
  const items = s.inbox?.items ?? [];
  const { waiting, rest } = shown(items, s);
  const fs = filters(items, s.filter);
  const bare = !!s.inbox && !waiting.length && !rest.length && !s.query && !s.repos.length; // one word in the middle, no rows
  const suggestions = repoSuggestions(items, s.query, s.repos).map((r) => ({ value: `repo:${r}`, label: r, icon: 'folder' }));
  const narrowed = (e) => { const r = /^repo:(.+)$/.exec(e.value)?.[1]; if (r) set({ query: '', repos: [...s.repos, r] }); };
  return html`
    <screen title="GitHub" style=${bare ? 'scroll' : 'list'} large refreshable refreshing=${s.loading && !!s.inbox} @refresh=${() => loadInbox(true)}
        search=${s.query} searchPlaceholder="Search" searchTokens=${s.repos.map((r) => ({ id: r, label: r.split('/')[1], icon: 'folder' }))} suggestions=${suggestions}
        @search=${(e) => set({ query: e.value })} @submit=${narrowed} @remove-token=${(e) => set({ repos: s.repos.filter((r) => r !== e.id) })}>
      <toolbar><button icon="gear" @tap=${() => set({ sheet: 'settings' })}>Settings</button></toolbar>
      ${fs.length > 1 ? html`<picker style="chips" value=${s.filter} options=${fs} @change=${(e) => set({ filter: e.value })}/>` : nothing}
      ${s.failed ? html`<notice tone="danger" text=${s.failed}><button @tap=${() => loadInbox(true)}>Try again</button></notice>` : nothing}
      ${s.offer ? html`<notice tone="info" title="Get these as notifications?" @dismiss=${noOffer}>
        <button @tap=${() => setTell({ reviews: true, mine: true, comments: true })}>Turn on</button></notice>` : nothing}
      ${bare ? instead([]) : html`<list style="plain">
        ${waiting.length ? html`<section title="Waits for you">${group(waiting)}</section>` : nothing}
        ${instead([...waiting, ...rest])}
        ${rest.length ? (waiting.length ? html`<section title="Open">${group(rest)}</section>` : group(rest)) : nothing}
      </list>`}
    </screen>`;
}
