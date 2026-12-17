// examples/calendar/native.js — today's events as a native list with an add
// form, for the xbin app (docs/frontend-kit.md). Same calls as index.html: GET
// /events, POST /events, and a reload on this tile's own bus
// (`res:<self>/bus/events/…`), so an event added anywhere — here, on the web
// page, by another app — shows up at once.
//
// Its card on the app's mobile screens is card.js (xbin.json "mobile"),
// imported here so a runtime opened for the whole tile draws the card too.
// Two inner screens the card opens, pushed over Today (the location.hash,
// read at start and on hashchange — docs/native.md §How it runs):
//   #new             a new event: its day, time and title
//   #day=YYYY-MM-DD  that day's events
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi, jbody } from '/vendor/bx-kit.js';
import './card.js';

let events = null, err = '';
const draft = { time: '', title: '' };
let route = '';
let other = null;   // the inner screen's state: #new's form, or #day='s {day, events}
const isoDay = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;

async function load() {
  try {
    events = (await selfApi('/events')).events;
    if (other && 'events' in other) other.events = (await selfApi(`/events?day=${other.day}`)).events;
    err = '';
  } catch (e) { err = String(e.message ?? e); }
  paint();
}
async function add() {
  if (!draft.title.trim()) return;
  try {
    // the same day the page sends: its UTC date (kept identical on purpose)
    await selfApi('/events', jbody({ day: new Date().toISOString().slice(0, 10), time: draft.time, title: draft.title }, 'POST'));
    draft.time = ''; draft.title = '';   // the bus event reloads the list
  } catch (e) { err = String(e.message ?? e); }
  paint();
}
// #new: the form's own day, time and title; back to Today once it is added
async function addOther() {
  if (!other?.title?.trim() || !other.day) return;
  other.busy = true; paint();
  try {
    await selfApi('/events', jbody({ day: other.day, time: other.time || '', title: other.title.trim() }, 'POST'));
    go('');
  } catch (e) { other.err = String(e.message ?? e); other.busy = false; paint(); }
}
const set = (k) => (e) => { draft[k] = e.value; paint(); };
const setOther = (k) => (e) => { other[k] = e.value; paint(); };

const today = () => html`
  <screen title="Today" style="list">
    ${err ? html`<section><notice tone="danger" text=${err}/></section>` : nothing}
    <section title="today">
      ${events === null ? html`<progress label="loading…"/>`
        : events.length === 0 ? html`<empty title="nothing today"/>`
        : repeat(events, (e) => e.id, (e) => html`<row title=${e.title} detail=${e.time || '--:--'} mono="detail"/>`)}
    </section>
    <section title="new event">
      <field label="Time" placeholder="HH:MM" value=${draft.time} @input=${set('time')}/>
      <field label="Title" placeholder="new event" value=${draft.title} @input=${set('title')} @submit=${add}/>
      <button role="primary" ?disabled=${!draft.title.trim()} @tap=${add}>add</button>
    </section>
  </screen>`;
const newScreen = () => html`
  <screen title="New event" style="form">
    <section>
      <field label="Day" kind="date" value=${other.day} @change=${setOther('day')}/>
      <field label="Time" kind="time" value=${other.time} hint="Empty: all day" @change=${setOther('time')}/>
      <field label="Title" placeholder="What" value=${other.title} @input=${setOther('title')} @submit=${addOther}/>
      <button role="primary" ?busy=${other.busy} ?disabled=${!other.title.trim()} @tap=${addOther}>Add</button>
      ${other.err ? html`<notice tone="danger" text=${other.err}/>` : nothing}
    </section>
  </screen>`;
// a day's title in the reader's words ("Thursday, December 17")
const dayTitle = (day) => new Intl.DateTimeFormat(undefined, { weekday: 'long', month: 'long', day: 'numeric' }).format(new Date(`${day}T12:00:00`));
const dayScreen = () => html`
  <screen title=${dayTitle(other.day)} style="list">
    <section>
      ${other.events === null ? html`<progress label="loading…"/>`
        : !other.events.length ? html`<empty icon="calendar" title="Nothing that day"/>`
        : repeat(other.events, (e) => e.id, (e) => html`<row title=${e.title} detail=${e.time || 'all day'} mono="detail"/>`)}
    </section>
  </screen>`;

function paint() {
  const inner = route === 'new' ? newScreen : other && 'events' in other ? dayScreen : null;
  if (!inner) { render(today()); return; }
  // an inner screen, pushed over Today: Back pops it
  render(html`<nav @pop=${() => go('')}>${today()}${inner()}</nav>`);
}
// go: the screen a route names (a deep link, the card's actions, Back); an
// unknown route is Today
function go(r) {
  const day = /^day=(\d{4}-\d{2}-\d{2})$/.exec(r)?.[1];
  route = r === 'new' || day ? r : '';
  other = r === 'new' ? { day: isoDay(new Date()), time: '', title: '', busy: false, err: '' } : day ? { day, events: null } : null;
  paint();
}

// own resources through xbin.self — never a hardcoded install path
xbin.bus.on(`res:${xbin.self}/bus/events/`, load);
addEventListener('hashchange', () => { go(location.hash.replace(/^#/, '')); if (other?.events === null) load(); });
go(location.hash.replace(/^#/, ''));   // at once ("loading…"): the app wants a tree before the backend answers
load();
