// Screens, menus and pickers for the UI tests (XbinUxSTests, D419): a scene
// a deep link, each with a line that says the last thing the tile heard —
// "3 chips change {"value":"unread"}" — so a test reads it off the screen.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let scene = location.hash.slice(1) || 'filters';
let n = 0;
let last = 'nothing yet';
const hear = (what, f) => (e = {}) => {
  const { type, ...p } = e;
  last = `${++n} ${what}${Object.keys(p).length ? ` ${JSON.stringify(p)}` : ''}`;
  f?.(p);
  paint();
};
const heard = () => html`<row title="Heard" subtitle=${last}/>`;

// ── a list's filters and search ─────────────────────────────────────────────
let filter = 'all', query = '', focus = '', offline = true, tokens = [{ id: 'ada', label: 'from Ada', icon: 'person' }, { id: 'week', label: 'This week' }];
const FILTERS = [{ value: 'all', label: 'All' }, { value: 'unread', label: 'Unread', badge: '12' }, { value: 'flagged', label: 'Flagged', icon: 'flag', tone: 'warn' },
  { value: 'files', label: 'Has files', icon: 'paperclip' }, { value: 'junk', label: 'Junk', icon: 'spam' }, { value: 'sent', label: 'Sent', icon: 'send' }];
const filters = () => html`
  <screen title="Inbox" style="list" search=${query} searchPlaceholder="Search mail" .searchTokens=${tokens} searchFocus=${focus}
      @search=${hear('search', (e) => { query = e.value; })} @submit=${hear('submit')} @remove-token=${hear('remove-token', (e) => { tokens = tokens.filter((t) => t.id !== e.id); })}>
    <toolbar><button icon="search" @tap=${hear('open search', () => { focus = `f${n}`; })}>Open search</button></toolbar>
    <toolbar place="bottom">
      <button icon="filter" @tap=${hear('filter')}>Filter</button>
      <text>Updated just now</text>
      <button icon="compose" style="filled" shortcut="cmd+n" @tap=${hear('compose')}>New message</button>
    </toolbar>
    <picker style="chips" value=${filter} .options=${FILTERS} @change=${hear('chips', (e) => { filter = e.value; })}/>
    ${offline ? html`<notice tone="warn" title="You are offline" text="Three letters wait to be sent." @tap=${hear('notice tap')} @dismiss=${hear('notice dismiss', () => { offline = false; })}>
      <button role="primary" @tap=${hear('try now')}>Try now</button>
      <button @tap=${hear('show them')}>Show them</button></notice>` : nothing}
    <list>${heard()}${repeat(Array.from({ length: 30 }, (_, i) => i), (i) => i, (i) => html`<row title=${`Letter ${i + 1}`} nav @tap=${hear(`row ${i + 1}`)}/>`)}</list>
  </screen>`;

// a search whose suggestions become tokens, beside two buttons in the bar
let asked = '', people = [];
const asks = () => html`
  <screen title="People" style="list" search=${asked} searchPlaceholder="Search people" .searchTokens=${people}
      .suggestions=${asked ? [{ value: 'ada', label: 'from Ada', icon: 'person' }] : []}
      @search=${(e) => { asked = e.value; paint(); }} @remove-token=${hear('remove-token', () => { people = []; })}
      @submit=${hear('submit', (e) => { if (e.value === 'ada') { people = [{ id: 'ada', label: 'from Ada', icon: 'person' }]; asked = ''; } })}>
    <toolbar place="bottom"><button icon="filter" @tap=${hear('filter')}>Filter</button><button icon="compose" @tap=${hear('compose')}>New message</button></toolbar>
    <list>${heard()}</list>
  </screen>`;

// ── menus and keys ──────────────────────────────────────────────────────────
let note = '', sort = 'date', columns = ['from'], threads = true;
const menus = () => html`
  <screen title="Menus" style="list">
    <toolbar>
      <menu icon="sliders" label="View">
        <picker label="Sort by" value=${sort} .options=${[{ value: 'date', label: 'Date' }, { value: 'from', label: 'Sender' }]} @change=${hear('sort', (e) => { sort = e.value; })}/>
        <picker label="Columns" multiple .values=${columns} .options=${[{ value: 'from', label: 'From' }, { value: 'files', label: 'Files' }]} @select=${hear('columns', (e) => { columns = e.values; })}/>
        <toggle label="Threads" value=${threads} @change=${hear('threads', (e) => { threads = e.value; })}/>
      </menu>
      <menu label="Send" icon="arrow-up" style="filled" @tap=${hear('send')}>
        <button icon="moon" @tap=${hear('tonight')}>Tonight</button>
        <menu label="Later"><button @tap=${hear('monday')}>Monday</button></menu>
      </menu>
    </toolbar>
    <section>${heard()}</section>
    <section title="Keys">
      <button shortcut="cmd+r" @tap=${hear('first')}>First with cmd+r</button>
      <button shortcut="cmd+r" @tap=${hear('second')}>Second with cmd+r</button>
      <button shortcut="cmd+e" disabled @tap=${hear('off')}>Off with cmd+e</button>
      <button shortcut="shift+cmd+d" icon="trash" @tap=${hear('delete')}>Delete with shift+cmd+d</button>
      <button shortcut="space" @tap=${hear('pause')}>Pause with space</button>
      <field label="Note" value=${note} @input=${(e) => { note = e.value; paint(); }}/>
    </section>
  </screen>`;

// keys by their names, by themselves (docs/native-patterns.md lists them all), and two an iPad's focus never takes
const NAMED = ['return', 'tab', 'space', 'up', 'down', 'left', 'right', 'j', 'cmd+down'];
const keys = () => html`
  <screen title="Keys" style="list">
    <section>${heard()}</section>
    <section title="Keys">${NAMED.map((k) => html`<button shortcut=${k} @tap=${hear(`key ${k}`)}>${`Key ${k}`}</button>`)}</section>
  </screen>`;

// ── one letter a page ───────────────────────────────────────────────────────
const LETTERS = Array.from({ length: 200 }, (_, i) => `m${i + 1}`);
let front = 'm1';
const wide = Array.from({ length: 14 }, (_, i) => `column ${i + 1}`).join('  |  ');
const letters = () => html`
  <screen title="Letters">
    <toolbar place="bottom">
      <button icon="arrow-down" @tap=${hear('to 100', () => { front = 'm100'; })}>To 100</button>
      <text>${last}</text>
      <button icon="flag" @tap=${hear('flag')}>Flag</button>
    </toolbar>
    <pager selected=${front} @change=${hear('page', (e) => { front = e.key; })}>
      ${repeat(LETTERS, (l) => l, (l, i) => html`<stack>
        <text style="title2">${`Letter ${i + 1}`}</text>
        ${i === 1 ? html`<code>${wide}</code>` : nothing}
        ${Array.from({ length: 60 }, (_, j) => html`<text>${`Letter ${i + 1}, line ${j + 1}: a few words so that it is as long as a letter is.`}</text>`)}
      </stack>`)}
    </pager>
  </screen>`;

// ── a sheet as tall as what it holds, one that holds ────────────────────────
let open = false, text = '', more = 0;
const sheets = () => html`
  <screen title="Sheets" style="list">
    <section>${heard()}<button @tap=${hear('open', () => { open = true; })}>New note</button></section>
  </screen>
  <sheet open=${open} title="Note" detents="fit" ?hold=${text !== ''} @attempt=${hear('attempt')} @dismiss=${hear('dismiss', () => { open = false; })}>
    <toolbar><button role="plain" @tap=${hear('cancel', () => { open = false; text = ''; })}>Cancel</button><button role="primary" @tap=${hear('save', () => { open = false; text = ''; })}>Save</button></toolbar>
    <text>${`In the sheet: ${last}`}</text>
    <field label="Note" value=${text} @input=${(e) => { text = e.value; paint(); }}/>
    <button @tap=${hear('more', () => { more += 3; })}>Add lines</button>
    <button @tap=${hear('many', () => { more = 60; })}>Add sixty lines</button>
    ${Array.from({ length: more }, (_, i) => html`<text>${`Line ${i + 1}`}</text>`)}
  </sheet>`;

// ── pickers ─────────────────────────────────────────────────────────────────
let folder = 'work', labels = ['later'], hour = 9, notify = 'quiet';
const FOLDERS = [{ value: 'inbox', label: 'Inbox', icon: 'inbox', section: 'Mailboxes' }, { value: 'junk', label: 'Junk', icon: 'spam', section: 'Mailboxes', detail: 'Deleted after 30 days' },
  ...['Bills', 'Contracts', 'Family', 'House', 'Insurance', 'Invoices', 'Loans', 'School', 'Taxes', 'Travel', 'Work', 'Zoo'].map((l) => ({ value: l.toLowerCase(), label: l, icon: 'folder', section: 'Folders' }))];
const LABELS = [{ value: 'urgent', label: 'Urgent', icon: 'flag', tone: 'danger' }, { value: 'later', label: 'Later', icon: 'clock' }, { value: 'money', label: 'Money', icon: 'tag', tone: 'ok' }];
const pickers = () => html`
  <screen title="Pickers" style="form">
    <section>${heard()}</section>
    <section>
      <picker label="Folder" style="sheet" value=${folder} .options=${FOLDERS} @change=${hear('folder', (e) => { folder = e.value; })}/>
      <picker label="Labels" style="sheet" multiple .values=${labels} .options=${LABELS} @select=${hear('labels', (e) => { labels = e.values; })}/>
    </section>
    <section><picker label="Notify" style="inline" value=${notify} .options=${[{ value: 'all', label: 'Everything', detail: 'Sound and banner' }, { value: 'quiet', label: 'Quietly', detail: 'In the list only' }]} @change=${hear('notify', (e) => { notify = e.value; })}/></section>
    <section><picker label="Hour" style="wheel" value=${hour} .options=${Array.from({ length: 24 }, (_, h) => ({ value: h, label: `${h}:00` }))} @change=${hear('hour', (e) => { hour = e.value; })}/></section>
  </screen>`;

// ── cards sideways, a timer, an empty state ─────────────────────────────────
let day = 'mon';
const at = Date.now() + 90_000;
const trip = () => html`
  <screen title="Trip">
    ${heard()}
    <pager style="cards" selected=${day} @change=${hear('day', (e) => { day = e.key; })}>
      ${repeat(['mon', 'tue', 'wed', 'thu', 'fri'], (d) => d, (d, i) => html`<group title=${`Day ${d}`}>${Array.from({ length: i + 1 }, (_, j) => html`<text>${`${d} plan ${j + 1}`}</text>`)}</group>`)}
    </pager>
    <text style="headline">Places</text>
    <stack axis="h" gap="s" scroll>${['Nyhavn', 'Tivoli', 'The Round Tower', 'Louisiana', 'Kronborg'].map((x) => html`<button @tap=${hear(`place ${x}`)}>${x}</button>`)}</stack>
    <stack axis="h"><text>Leaves in</text><time at=${at} format="timer"/></stack>
    <empty icon="ticket" title="No tickets" text="They show here once bought."><button role="primary" @tap=${hear('buy')}>Buy one</button><button @tap=${hear('import')}>Import</button></empty>
  </screen>`;

const SCENES = { filters, asks, menus, keys, letters, sheets, pickers, trip };
const paint = () => render((SCENES[scene] ?? filters)());
addEventListener('hashchange', () => { scene = location.hash.slice(1); last = 'nothing yet'; paint(); });
paint();
