// search-tokens — a mail list's filters and search (D419): chips over the
// rows (All, Unread 12, Flagged…) with no card round them, filters as tokens
// in the search field with words of its own ("Search mail"), the search
// opened by a button (`searchFocus`), "Updated just now" between the buttons
// of the bottom toolbar and New message standing out there, and a banner
// that offers what to do and can be closed.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

const mails = [
  { id: 'm1', from: 'Ada Lovelace', subject: 'Notes on the engine', unread: true, flagged: true, files: true },
  { id: 'm2', from: 'Grace Hopper', subject: 'The compiler is ready to try', unread: true },
  { id: 'm3', from: 'Ada Lovelace', subject: 'Lunch on Thursday?', unread: true },
  { id: 'm4', from: 'Katherine Johnson', subject: 'Numbers for the board', files: true },
];
let filter = 'all';
let tokens = [];
let query = '';
let focus = '';
let offline = true;
const open = [];

const FILTERS = [
  { value: 'all', label: 'All' },
  { value: 'unread', label: 'Unread', badge: '12' },
  { value: 'flagged', label: 'Flagged', icon: 'flag', tone: 'warn' },
  { value: 'files', label: 'Has files', icon: 'paperclip' },
  { value: 'spam', label: 'Junk', icon: 'spam', tone: 'muted', badge: '3' },
];
const shows = (m) => (filter === 'all' || m[filter]) && tokens.every((t) => t.id !== 'from-ada' || m.from.startsWith('Ada'))
  && `${m.from} ${m.subject}`.toLowerCase().includes(query.toLowerCase());

const paint = () => {
  const list = mails.filter(shows);
  render(html`
  <screen title="Inbox" style="list" search=${query} searchPlaceholder="Search mail" .searchTokens=${tokens} searchFocus=${focus}
      @search=${(e) => { query = e.value; paint(); }}
      @remove-token=${(e) => { tokens = tokens.filter((t) => t.id !== e.id); paint(); }}>
    <toolbar><button icon="search" shortcut="cmd+f" @tap=${() => { focus = `f${open.push('search')}`; paint(); }}>Search</button></toolbar>
    <toolbar place="bottom">
      <button icon="filter" @tap=${() => { tokens = [{ id: 'from-ada', label: 'from Ada', icon: 'person' }, { id: 'week', label: 'This week' }]; paint(); }}>Filter</button>
      <text>Updated just now</text>
      <button icon="compose" style="filled" shortcut="cmd+n" @tap=${() => {}}>New message</button>
    </toolbar>
    <picker style="chips" value=${filter} .options=${FILTERS} @change=${(e) => { filter = e.value; paint(); }}/>
    ${offline ? html`<notice tone="warn" title="You are offline" text="Three letters wait to be sent." @tap=${() => {}} @dismiss=${() => { offline = false; paint(); }}>
      <button role="primary" @tap=${() => {}}>Try now</button>
      <button @tap=${() => {}}>Show them</button>
    </notice>` : nothing}
    <list>${list.length ? repeat(list, (m) => m.id, (m) => html`<row title=${m.from} subtitle=${m.subject} nav @tap=${() => {}}/>`)
    : html`<empty icon="inbox" title="Nothing here"/>`}</list>
  </screen>`);
};
paint();
