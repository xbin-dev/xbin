// The list: a row says who, what, how it starts and when; swipes, a long
// press, picking many, filters, a search with tokens.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { LABELS, PEOPLE } from './data.js';
import { s, set, hear, shown, sender, unread, move, mark, write, BOXES } from './state.js';

const LATER = [['Later today', 4], ['Tomorrow morning', 20], ['Next week', 24 * 6]];
const snooze = (ids) => html`<menu label="Snooze" icon="snooze">
  ${LATER.map(([label]) => html`<button icon="clock" @tap=${() => move(ids, 'snoozed', 'Snoozed')}>${label}</button>`)}
</menu>`;
const marks = (l) => [l.files && { icon: 'paperclip', label: 'has files' }, l.starred && { icon: 'star-fill', tone: 'warn', label: 'starred' },
  l.waiting && { icon: 'waiting', label: 'waiting for an answer' }, l.muted && { icon: 'bell-off', label: 'muted' }].filter(Boolean);

const row = (l) => html`
  <row title=${sender(l)} subtitle=${l.subject} subtitleLines="1" text=${l.text.replace(/\s+/g, ' ')} textLines="2" titleLines="1"
      avatar=${{ name: sender(l) }} ?unread=${l.unread} detailAt=${l.at} detailFormat=${Date.now() - l.at < 864e5 ? 'time' : 'date'} detailPlace="title"
      badge=${l.thread > 1 ? l.thread : nothing} badgeTone="muted" marks=${marks(l)} chips=${(l.labels ?? []).map((x) => LABELS[x])}
      ?selected=${l.id === s.open} @tap=${() => { l.unread = false; set({ open: l.id, web: false }); }}>
    <actions edge="leading" full menu="press">
      <button icon=${l.unread ? 'mail-open' : 'mail'} tone="accent" @tap=${() => mark([l.id], { unread: !l.unread })}>${l.unread ? 'Read' : 'Unread'}</button>
    </actions>
    <actions full menu="press">
      <button icon="archive" tone="ok" @tap=${() => move([l.id], 'archive', 'Archived')}>Archive</button>
      ${snooze([l.id])}
      <divider/>
      <button place="menu" icon="reply" @tap=${() => write('reply', l)}>Reply</button>
      <button place="menu" icon=${l.starred ? 'star-fill' : 'star'} @tap=${() => mark([l.id], { starred: !l.starred })}>${l.starred ? 'Remove star' : 'Star'}</button>
      <button place="menu" icon="bell-off" @tap=${() => mark([l.id], { muted: !l.muted })}>${l.muted ? 'Unmute' : 'Mute'}</button>
      <button place="menu" role="destructive" icon="trash" @tap=${() => move([l.id], 'bin', 'Deleted')}>Delete</button>
    </actions>
  </row>`;

export const drawer = () => html`
  <sheet edge="leading" ?open=${s.drawer} title="Mailboxes" @dismiss=${() => set({ drawer: false })}>
    <list>${repeat(BOXES, (b) => b.id, (b) => html`<row title=${b.title} icon=${b.icon} ?selected=${b.id === s.box}
      detail=${b.id === 'inbox' ? unread() || nothing : nothing} @tap=${() => set({ box: b.id, drawer: false, open: null })}/>`)}</list>
  </sheet>`;

export function list() {
  const rows = shown();
  const box = BOXES.find((b) => b.id === s.box);
  const n = s.picked.length;
  return html`
    <screen title=${s.picking ? (n ? `${n} selected` : 'Select') : box.title} style="list" large refreshable
        @refresh=${() => native.haptic('light')} search=${s.query} searchPlaceholder="Search mail" searchTokens=${s.tokens}
        suggestions=${PEOPLE.filter((p) => s.query && p.name.toLowerCase().includes(s.query.toLowerCase())).map((p) => ({ value: `from:${p.email}`, label: p.name, icon: 'person' }))}
        @search=${(e) => set({ query: e.value })} @remove-token=${(e) => set({ tokens: s.tokens.filter((t) => t.id !== e.id) })}
        @submit=${(e) => { const m = /^from:(.+)/.exec(e.value); if (m) set({ query: '', tokens: [{ id: m[1], label: PEOPLE.find((p) => p.email === m[1]).name, icon: 'person' }] }); }}>
      <toolbar place="leading">
        ${s.picking ? html`<button @tap=${() => set({ picked: n === rows.length ? [] : rows.map((l) => l.id) })}>${n === rows.length ? 'None' : 'All'}</button>`
          : html`<button icon="sidebar" @tap=${() => set({ drawer: true })}>Mailboxes</button>`}
      </toolbar>
      <toolbar>
        <button @tap=${() => set({ picking: !s.picking, picked: [] })}>${s.picking ? 'Done' : 'Select'}</button>
      </toolbar>
      ${s.picking ? html`<toolbar place="bottom">
          <button icon="archive" ?disabled=${!n} @tap=${() => move(s.picked, 'archive', 'Archived')}>Archive</button>
          <button icon="mail-open" ?disabled=${!n} @tap=${() => mark(s.picked, { unread: false })}>Mark as read</button>
          <button icon="trash" role="destructive" ?disabled=${!n} @tap=${() => move(s.picked, 'bin', 'Deleted')}>Delete</button>
        </toolbar>` : html`<toolbar place="bottom">
          <button icon="chat" @tap=${() => set({ open: 'agent' })}>Assistant</button>
          <text style="caption" tone="muted">${`${unread()} unread`}</text>
          <button icon="compose" style="filled" shortcut="cmd+n" @tap=${() => write('new')}>New message</button>
        </toolbar>`}
      <picker style="chips" value=${s.filter} @change=${(e) => set({ filter: e.value })} options=${[
        { value: 'all', label: 'All' }, { value: 'unread', label: 'Unread', badge: String(unread()) }, { value: 'files', label: 'Files', icon: 'paperclip' },
        ...Object.entries(LABELS).map(([value, l]) => ({ value, label: l.text, tone: l.tone }))]}/>
      <list style="plain" selecting=${s.picking} selected=${s.picked} @selecting=${(e) => set({ picking: e.value })} @select=${(e) => set({ picked: e.keys })}>
        ${rows.length ? repeat(rows, (l) => l.id, row) : html`<empty icon="inbox" title="Nothing here"><button @tap=${() => set({ filter: 'all', query: '', tokens: [] })}>Show all</button></empty>`}
      </list>
      ${s.heard.length ? html`<section title="Heard">${s.heard.map((h) => html`<row title=${h}/>`)}</section>` : nothing}
    </screen>`;
}
