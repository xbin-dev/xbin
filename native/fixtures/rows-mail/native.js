// rows-mail — an inbox: a plain list on a list screen (edge to edge, the
// day's headers staying at the top), rows with a person, a bold name and a
// dot while unread, the time at the end of the name's line, what the message
// starts with, its labels. The actions open by a long press or a swipe, each
// swipe in its colour; Snooze holds its times. The script snoozes one until
// tomorrow and marks one read.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let mail = [];
const paint = () => render(view());
const drop = (m) => { mail = mail.filter((x) => x !== m); paint(); };
const read = (m) => { m.unread = !m.unread; paint(); };
const snooze = (m, until) => { m.waiting = until; m.chips = [{ text: `Until ${until}`, tone: 'warn' }]; paint(); };

const row = (m) => html`
  <row key=${m.id} avatar=${{ name: m.from, src: m.picture, tone: m.tone }} title=${m.from} titleLines=${1} ?unread=${m.unread}
       subtitle=${m.subject} subtitleLines=${1} text=${m.preview} detailAt=${m.at} detailFormat=${m.old ? 'date' : 'time'} detailPlace="title"
       marks=${m.marks ?? nothing} chips=${m.chips ?? nothing} badge=${m.count > 1 ? String(m.count) : nothing} badgeTone=${m.count > 1 ? 'muted' : nothing} nav
       @tap=${() => read(m)}>
    <actions edge="leading" full menu="press">
      <button icon=${m.unread ? 'mail-open' : 'mail'} tone="accent" @tap=${() => read(m)}>${m.unread ? 'Read' : 'Unread'}</button>
    </actions>
    <actions full menu="press">
      <button icon="archive" tone="ok" @tap=${() => drop(m)}>Archive</button>
      <menu icon="snooze" label="Snooze">
        ${['This evening', 'Tomorrow', 'Next week'].map((t) => html`<button @tap=${() => snooze(m, t.toLowerCase())}>${t}</button>`)}
      </menu>
      <divider/>
      <button icon="flag" tone="warn" place="swipe" @tap=${() => {}}>Flag</button>
      <button icon="spam" place="menu" @tap=${() => drop(m)}>Junk</button>
      <button icon="trash" role="destructive" place="menu" @tap=${() => drop(m)}>Delete</button>
    </actions>
  </row>`;

const view = () => html`
  <screen title="Inbox" subtitle=${`${mail.filter((m) => m.unread).length} unread`} style="list">
    <notice tone="info" text="Updated a moment ago"/>
    <list style="plain">
      <section title="Today">${repeat(mail.filter((m) => !m.old), (m) => m.id, row)}</section>
      <section title="Earlier" more="See all" @more=${() => {}}>${repeat(mail.filter((m) => m.old), (m) => m.id, row)}</section>
    </list>
    <toolbar place="bottom"><button icon="sliders">Filter</button><button icon="compose">New message</button></toolbar>
  </screen>`;

mail = await selfApi('/messages');
paint();
