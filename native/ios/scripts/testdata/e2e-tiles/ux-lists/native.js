// Rows and lists for the UI tests (XbinUxListsTests), one scene each by the
// link's fragment: #mail — an inbox (swipes, a menu by long press, a snooze
// menu), #pick — rows picked and dragged (#press: their menu by a long press
// alone; #drag: no menu), #letters — a list by letter,
// #card — a list among other things on a scroll screen. The first line says
// what the tile heard last.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let heard = 'nothing';
const hear = (s) => { heard = s; paint(); };
const scene = () => location.hash.slice(1) || 'mail';
const said = () => html`<text style="footnote">${`heard ${heard}`}</text>`;

// ── #mail ──
const now = Date.now();
let mail = [
  { id: 'm:1', from: 'Ada Okafor', subject: 'Launch checklist', text: 'Two things left.\nI can take the second.', at: now - 6e4, unread: true, marks: [{ icon: 'paperclip', label: 'has a file' }], chips: [{ text: 'Launch', tone: 'accent' }] },
  { id: 'm:2', from: 'Northwind Bank International Business', subject: 'Your statement', text: 'Sign in to see it.', at: now - 36e5, unread: true },
  { id: 'm:3', from: 'Mo Farah', subject: 'Lunch?', text: 'The place by the river.', at: now - 72e5 },
  { id: 'm:4', from: 'Priya Raman', subject: 'Offsite notes', text: 'Typed up.', at: now - 2 * 864e5, old: true },
];
let more = 0;
const drop = (m, verb) => { mail = mail.filter((x) => x !== m); hear(`${verb} ${m.id}`); };
const letter = (m) => html`
  <row key=${m.id} title=${m.from} titleLines=${1} avatar=${{ name: m.from }} ?unread=${m.unread} subtitle=${m.subject} text=${m.text}
       detailAt=${m.at} detailFormat="time" detailPlace="title" marks=${m.marks ?? nothing} chips=${m.chips ?? nothing} nav @tap=${() => hear(`tap ${m.id}`)}>
    <actions edge="leading" full menu="press"><button icon="mail-open" tone="accent" @tap=${() => { m.unread = !m.unread; hear(`read ${m.id}`); }}>Read</button></actions>
    <actions full menu="press">
      <button icon="archive" tone="ok" @tap=${() => drop(m, 'archive')}>Archive</button>
      <menu icon="snooze" label="Snooze">
        <button @tap=${() => hear(`snooze ${m.id} tomorrow`)}>Tomorrow</button>
        <button @tap=${() => hear(`snooze ${m.id} next week`)}>Next week</button>
      </menu>
      <button icon="flag" tone="warn" place="swipe" @tap=${() => hear(`flag ${m.id}`)}>Flag</button>
      <button icon="spam" place="menu" @tap=${() => drop(m, 'junk')}>Junk</button>
    </actions>
  </row>`;
const inbox = () => html`
  <screen title="Inbox" style="list">
    ${said()}
    <list style="plain">
      <section title="Today">${repeat(mail.filter((m) => !m.old), (m) => m.id, letter)}</section>
      <section title="Earlier" more="See all" @more=${() => hear('see all')}>${repeat(mail.filter((m) => m.old), (m) => m.id, letter)}</section>
    </list>
    <toolbar><button icon="plus" @tap=${() => { mail = [{ id: `n:${++more}`, from: `New sender ${more}`, subject: 'Hello', text: 'Just in.', at: now }, ...mail]; hear('new'); }}>New mail</button></toolbar>
  </screen>`;

// ── #pick ──
let steps = ['one', 'two', 'three', 'four', 'five', 'six'];
let picking = false, picked = [];
const moved = ({ key, before }) => {
  const rest = steps.filter((x) => x !== key);
  rest.splice(before === null ? rest.length : rest.indexOf(before), 0, key);
  steps = rest;
  hear(`move ${key} before ${before ?? 'the end'}: ${steps.join(' ')}`);
};
const pick = () => html`
  <screen title="Steps" style="list">
    ${said()}
    <list density="compact" selecting=${picking} selected=${picked} reorder
          @selecting=${(e) => { picking = e.value; hear(`selecting ${e.value}`); }} @select=${(e) => { picked = e.keys; hear(`select ${picked.join(' ') || 'none'}`); }} @move=${moved}>
      ${repeat(steps, (s) => s, (s) => html`<row title=${`Step ${s}`} @tap=${() => hear(`tap ${s}`)}>${scene() === 'drag' ? nothing
    : html`<actions menu=${scene() === 'press' ? 'press' : 'button'}><button @tap=${() => hear(`done ${s}`)}>Finish</button></actions>`}</row>`)}
    </list>
    <toolbar><button @tap=${() => { picking = !picking; picked = []; paint(); }}>${picking ? 'Done' : 'Select'}</button></toolbar>
  </screen>`;

// ── #letters ──
const names = 'Ada Alan Bea Bo Chidi Dana Eli Farah Goran Hana Ines Jonas Kai Lena Mo Nora Omar Priya Quinn Rosa Sami Tara Uma Vera Wim Xenia Yusuf Zoe'.split(' ');
const letters = () => html`
  <screen title="People" style="scroll">
    <list style="plain">${repeat([...new Set(names.map((n) => n[0]))], (l) => l, (l) => html`
      <section title=${`${l} names`} index=${l}>${names.filter((n) => n[0] === l).map((n) => html`<row key=${n} title=${n} avatar=${{ name: n }}/>`)}</section>`)}</list>
  </screen>`;

// ── #card ──
let days = ['a', 'b', 'c'];
const card = () => html`
  <screen title="Card" style="scroll">
    ${said()}
    <list selecting=${true} selected=${picked} @select=${(e) => { picked = e.keys; hear(`select ${picked.join(' ') || 'none'}`); }}>
      <separator at=${now}/>
      ${repeat(days, (d) => d, (d) => html`<row title=${`Day ${d}`} @tap=${() => hear(`tap ${d}`)}/>`)}
      <separator text="New" tone="accent"/>
    </list>
  </screen>`;

const paint = () => render({ mail: inbox, pick, press: pick, drag: pick, letters, card }[scene()]?.() ?? inbox());
addEventListener('hashchange', () => { heard = 'nothing'; paint(); });
paint();
