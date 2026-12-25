// One letter: who and when, its words or its original HTML as tall as it is,
// files, an invitation, and what to do with it.
import { html, nothing, native } from '/vendor/xb-native.js';
import { LABELS } from './data.js';
import { s, set, hear, letters, sender, move, mark, write, shown } from './state.js';

const QUOTE = [{ id: 'quote', label: 'Quote', icon: 'quote' }, { id: 'task', label: 'Make a task', icon: 'check-circle' }];
const picked = (l) => (e) => (e.id === 'quote' ? write('reply', l, e.text) : hear(`task: ${e.text}`));

async function follow(e) {
  try { await native.open(e.href); } catch (err) { hear(String(err.message)); }
}
async function invite(l) {
  const start = new Date(); start.setDate(start.getDate() + l.event.days); start.setHours(9, 0, 0, 0);
  hear(`event ${await native.addEvent({ title: l.event.title, location: l.event.location, start: +start, end: +start + 2 * 864e5, allDay: true })}`);
}

function body(l) {
  if (!l.html) return html`<text links selectable selectionMenu=${QUOTE} @selection=${picked(l)} @link=${follow}>${l.text}</text>`;
  return html`
    ${s.web ? nothing : html`<notice tone="muted" title="Pictures are not loaded" text="Loading them tells the sender you opened this.">
      <button @tap=${() => set({ web: true })}>Load pictures</button></notice>`}
    <canvas html=${l.html} fit height="xl" images=${s.web ? 'web' : 'none'} selectionMenu=${QUOTE} @selection=${picked(l)} @link=${follow}/>`;
}

export function letter() {
  const l = letters.find((x) => x.id === s.open);
  if (!l) return html`<screen title="No letter"><empty icon="mail" title="No letter open"/></screen>`;
  const all = shown();
  const i = all.findIndex((x) => x.id === l.id);
  const go = (k) => set({ open: all[k].id, web: false });
  return html`
    <screen title=${l.subject} style="scroll">
      <toolbar>
        <button icon="collapse" ?disabled=${i <= 0} shortcut="cmd+up" @tap=${() => go(i - 1)}>Previous</button>
        <button icon="expand" ?disabled=${i < 0 || i >= all.length - 1} shortcut="cmd+down" @tap=${() => go(i + 1)}>Next</button>
      </toolbar>
      <toolbar place="bottom">
        <button icon="archive" shortcut="cmd+e" @tap=${() => move([l.id], 'archive', 'Archived')}>Archive</button>
        <menu label="Snooze" icon="snooze"><button @tap=${() => move([l.id], 'snoozed', 'Snoozed')}>Tomorrow morning</button></menu>
        <button icon=${l.starred ? 'star-fill' : 'star'} @tap=${() => mark([l.id], { starred: !l.starred })}>Star</button>
        <menu label="Reply" icon="reply" role="primary" style="filled" @tap=${() => write('reply', l)}>
          <button icon="reply-all" shortcut="cmd+shift+r" @tap=${() => write('all', l)}>Reply all</button>
          <button icon="forward-mail" @tap=${() => write('forward', l)}>Forward</button>
        </menu>
      </toolbar>
      <text style="title3">${l.subject}</text>
      <row title=${sender(l)} avatar=${{ name: sender(l) }} subtitle=${`to me${l.cc ? ' and 1 more' : ''}`} detailAt=${l.at} detailFormat="datetime" detailPlace="title"
        chips=${(l.labels ?? []).map((x) => LABELS[x])}/>
      ${body(l)}
      ${l.files ? html`<section title="Files"><files files=${l.files}/></section>` : nothing}
      ${l.files?.some((f) => f.mime.startsWith('audio')) ? html`<player title="Voice note" src=${l.files.find((f) => f.mime.startsWith('audio')).src} duration="1"/>` : nothing}
      ${l.event ? html`<map height="s" markers=${[{ id: 'p', lat: l.event.lat, lon: l.event.lon, title: l.event.location, icon: 'location', tone: 'accent' }]}/>
        <button icon="calendar-plus" style="tinted" @tap=${() => invite(l)}>Add to Calendar</button>` : nothing}
    </screen>`;
}
