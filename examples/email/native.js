// examples/email/native.js — a small, whole inbox as a native view, to read and to copy from: rows with swipes and
// Undo, a search and filters, picking many, a letter (its original HTML too), and compose.js, a letter to write.
// The backend's mailbox is made up (backend/mailbox.go); the words behind it all are docs/native-patterns.md.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { cachedApi, peekCached, selfApi, jbody } from '/vendor/bx-kit.js';
import { compose, write } from './compose.js';
import './card.js';

let mail = null;                         // GET /letters: {me, letters: [{id, box, from, to, subject, preview, at, unread}]}
let failed = '';                         // why the last request didn't work
let box = 'inbox', query = '';           // what the list shows; box is one of BOXES
let picking = false, picked = [];        // picking rows, by letter id
let body = null, pictures = false;       // the open letter's {id, text, html}; whether its pictures may load
let { open = '' } = native.state ?? {};  // the open letter's id: a restart comes back to it

const BOXES = { inbox: 'Inbox', unread: 'Unread', sent: 'Sent', archive: 'Archive' };
const find = (id) => mail?.letters.find((l) => l.id === id);
const unread = () => mail?.letters.filter((l) => l.box === 'inbox' && l.unread).length ?? 0;
const who = (l) => (l.box === 'sent' ? `To ${l.to.map((p) => p.name || p.email).join(', ')}` : l.from.name);
const shown = () => mail.letters.filter((l) => (box === 'unread' ? l.box === 'inbox' && l.unread : l.box === box)
  && `${who(l)} ${l.subject} ${l.preview}`.toLowerCase().includes(query.trim().toLowerCase()));

async function load() {
  try { mail = (await cachedApi('/letters')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  seen();
}
// the open letter is read once both its words and the list are here, whichever comes first
const seen = () => (body?.id === open && find(open)?.unread ? change({ [open]: { unread: false } }) : paint());

// change({m1: {box: 'archive'}}, 'Archived'): on the screen at once, then in the backend. What the letters were
// before is all Undo needs: the same call, the other way.
async function change(set, words) {
  const ids = Object.keys(set).filter(find);
  const was = Object.fromEntries(ids.map((id) => [id, { box: find(id).box, unread: find(id).unread }]));
  for (const id of ids) Object.assign(find(id), set[id]);
  if (words && ids.includes(open)) open = '';
  picking = false; picked = [];
  paint();
  try { await selfApi('/letters', jbody(set, 'PATCH')); } catch (e) { await load(); failed = String(e.message ?? e); paint(); return; }
  if (!words) return;
  native.haptic('success');
  native.toast({ text: ids.length > 1 ? `${ids.length} ${words.toLowerCase()}` : words, undo: () => change(was) }).catch(() => {});
}
const all = (ids, to) => Object.fromEntries(ids.map((id) => [id, to]));
const archive = (ids) => change(all(ids, { box: 'archive' }), 'Archived');
const bin = (ids) => change(all(ids, { box: 'bin' }), 'Deleted');

async function show(id) {
  open = id; body = null; pictures = false; failed = '';
  native.saveState({ open });
  paint();
  if (!id) return;
  try { body = (await cachedApi(`/letters/${id}`)).data; } catch (e) { failed = String(e.message ?? e); }
  seen();
}

const row = (l) => html`
  <row avatar=${{ name: l.from.name }} title=${who(l)} titleLines="1" ?unread=${l.unread} detailAt=${l.at} detailPlace="title"
      subtitle=${l.subject} subtitleLines="1" text=${l.preview} ?selected=${l.id === open} @tap=${() => show(l.id)}>
    <actions edge="leading" full menu="press">
      <button icon=${l.unread ? 'mail-open' : 'mail'} tone="accent" @tap=${() => change({ [l.id]: { unread: !l.unread } })}>${l.unread ? 'Read' : 'Unread'}</button>
    </actions>
    <actions full menu="press">
      ${l.box === 'inbox' ? html`<button icon="archive" tone="ok" @tap=${() => archive([l.id])}>Archive</button>` : nothing}
      <button icon="trash" role="destructive" @tap=${() => bin([l.id])}>Delete</button>
    </actions>
  </row>`;

// what stands where the rows will: shapes until the first answer, a word when there is none
const instead = () => (!mail && !failed ? html`<section><stack gap="xl">${[1, 2, 3, 4, 5].map(() => html`<skeleton kind="row"/>`)}</stack></section>`
  : mail && !shown().length ? html`<empty icon="inbox" title=${query ? 'No letter found' : 'Nothing here'}/>` : nothing);
const problem = () => (failed ? html`<notice tone="danger" text=${failed}><button @tap=${() => (open ? show(open) : load())}>Try again</button></notice>` : nothing);

const inbox = () => html`
  <screen title=${BOXES[box]} style="list" large refreshable @refresh=${load}
      search=${query} searchPlaceholder="Search mail" @search=${(e) => { query = e.value; paint(); }}>
    <toolbar><button @tap=${() => { picking = !picking; picked = []; paint(); }}>${picking ? 'Done' : 'Select'}</button></toolbar>
    ${picking ? html`<toolbar place="bottom">
        <button icon="archive" ?disabled=${!picked.length} @tap=${() => archive(picked)}>Archive</button>
        <button icon="mail-open" ?disabled=${!picked.length} @tap=${() => change(all(picked, { unread: false }))}>Mark as read</button>
        <text style="footnote" tone="muted">${`${picked.length} selected`}</text>
        <button icon="trash" role="destructive" ?disabled=${!picked.length} @tap=${() => bin(picked)}>Delete</button>
      </toolbar>` : html`<toolbar place="bottom">
        <text style="caption" tone="muted">${!mail ? '' : unread() ? `${unread()} unread` : 'All read'}</text>
        <button icon="compose" style="filled" shortcut="cmd+n" @tap=${() => write()}>New message</button>
      </toolbar>`}
    <picker style="chips" value=${box} @change=${(e) => { box = e.value; paint(); }}
      options=${Object.entries(BOXES).map(([value, label]) => ({ value, label, badge: value === 'unread' && unread() ? String(unread()) : undefined }))}/>
    ${problem()}
    <list style="plain" selecting=${picking} selected=${picked}
        @selecting=${(e) => { picking = e.value; picked = []; paint(); }} @select=${(e) => { picked = e.keys; paint(); }}>${mail ? repeat(shown(), (l) => l.id, row) : nothing}</list>
    ${instead()}
  </screen>`;

const QUOTE = [{ id: 'quote', label: 'Quote', icon: 'quote' }]; // our item in the menu over selected words

function letter() {
  const l = find(open);
  if (!l) return html`<screen title=""><empty icon="mail" title="No letter open"/></screen>`;
  const answer = (quoted) => write({ to: l.box === 'sent' ? l.to : [l.from], subject: l.subject.replace(/^(re: )?/i, 'Re: '),
    text: `\n\n${l.from.name} wrote:\n${(quoted || body?.text || l.preview).replace(/^/gm, '> ')}` });
  return html`
    <screen title=${l.subject} style="scroll">
      <toolbar place="bottom">
        <button icon="trash" @tap=${() => bin([l.id])}>Delete</button>
        ${l.box === 'inbox' ? html`<button icon="archive" shortcut="cmd+e" @tap=${() => archive([l.id])}>Archive</button>` : nothing}
        <button icon="mail" @tap=${() => { change({ [l.id]: { unread: true } }); show(''); }}>Mark as unread</button>
        <button icon="reply" style="filled" shortcut="cmd+r" @tap=${() => answer()}>Reply</button>
      </toolbar>
      <text style="title3">${l.subject}</text>
      <row avatar=${{ name: l.from.name }} title=${l.from.name} subtitle=${`to ${l.to.map((p) => (p.email === mail.me.email ? 'me' : p.name || p.email)).join(', ')}`}
        detailAt=${l.at} detailFormat="datetime" detailPlace="title"/>
      ${problem()}
      ${body?.id !== l.id ? html`<skeleton lines="6"/>` : body.html ? html`
        ${/<img/i.test(body.html) && !pictures ? html`<notice tone="muted" title="Pictures are not loaded" text="Loading them tells the sender you opened this.">
          <button @tap=${() => { pictures = true; paint(); }}>Load pictures</button></notice>` : nothing}
        <canvas html=${body.html} fit height="xl" images=${pictures ? 'web' : 'none'} selectionMenu=${QUOTE}
          @selection=${(e) => answer(e.text)} @link=${(e) => native.open(e.href).catch((x) => { failed = x.message; paint(); })}/>`
        : html`<text links selectable selectionMenu=${QUOTE} @selection=${(e) => answer(e.text)}>${body.text}</text>`}
    </screen>`;
}

// The list and the letter: side by side on an iPad, one over the other on a phone. The letter to write lies over both.
const paint = () => render(html`<split ?detail=${!!open} @close=${() => show('')}>${inbox()}${letter()}</split>${compose(mail, paint)}`);

// An address of this view: #m=<letter> (a notification's link, the card's rows), #new
function go() {
  const at = location.hash.slice(1);
  if (at === 'new') write(); else if (at.startsWith('m=')) show(at.slice(2)); else if (open) show(open); else paint();
}
addEventListener('hashchange', go);
native.on('changed', load);                      // the backend said the mailbox changed (xbin.TileChanged)
mail = (await peekCached('/letters'))?.data ?? null; // what this phone kept from last time, at once
go();
load();
