// examples/calendar/native.js — a calendar as a native view for the xbin app: a month to choose a day in, a week, a
// day turned with a thumb; event.js is one event and the form that makes or changes one, model.js the days and times.
//
// Moments go to the app as moments (`detailAt`): it words them in the reader's clock. The backend may keep another
// one, so what is shown and what is sent is `at`, never its `day` and `time` (API.md).
//
// Addresses of this view (the card, a link, a notification open them): #new, #day=YYYY-MM-DD, #event=<id>
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import { isoDay, plusDays, weekOf, monthSpan, monthTitle, dayTitle, dayWords, weekday, byDay, marksOf, isNow, gaps, lasts } from './model.js';
import { eventScreen, eventForm, write, remove, toPhone } from './event.js';
import './card.js';

const today = () => isoDay(new Date());
const months = {};                                          // GET /events for a month and a week each side, by its first day
let { view = 'month', day = today(), open = '' } = native.state ?? {};
let failed = '';

const span = (d) => `${d.slice(0, 8)}01`;
const events = () => months[span(day)] ?? null;             // null: not here yet
const on = (d) => (events() ? byDay(events()).get(d) ?? [] : []);
const find = (id) => Object.values(months).flat().find((e) => e.id === id);

async function load() {
  const key = span(day), { from, to } = monthSpan(day), path = `/events?from=${from}&to=${to}`;
  const kept = months[key] ? null : await peekCached(path); // what this phone kept of that month, at once
  if (kept) { months[key] = kept.data.events; paint(); }
  try { months[key] = (await cachedApi(path)).data.events; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
}
function go(o) {
  ({ view, day, open } = { view, day, open, ...o });
  native.saveState({ view, open });
  paint();
  if (!events()) load();
}

// `turned`: on a page that a swipe turns, where a row's own swipes would be in its way: they are in the long press alone.
const row = (e, turned) => html`
  <row title=${e.title} titleLines="2" subtitle=${[e.minutes ? lasts(e.minutes) : '', e.place].filter(Boolean).join(', ') || nothing} subtitleLines="1"
      detail=${e.at ? nothing : 'All day'} detailAt=${e.at ?? nothing} detailFormat="time" detailPlace="title" ?selected=${e.id === open}
      badge=${isNow(e, Date.now()) ? 'Now' : nothing} badgeTone="accent" nav @tap=${() => go({ open: e.id })}>
    <actions full menu="press">
      <button icon="trash" role="destructive" place=${turned ? 'menu' : 'both'} @tap=${() => remove(e)}>Delete</button>
      <button icon="pencil" tone="accent" place=${turned ? 'menu' : 'both'} @tap=${() => write({ event: e })}>Edit</button>
      <button place="menu" icon="calendar-plus" @tap=${() => toPhone(e)}>Add to this phone's calendar</button>
    </actions>
  </row>`;
const problem = () => (failed ? html`<notice tone="danger" text=${failed}><button @tap=${load}>Try again</button></notice>` : nothing);
const shapes = () => html`<stack gap="l">${[1, 2, 3].map(() => html`<skeleton kind="row"/>`)}</stack>`;
const rows = (d, none, turned = false) => (!events() ? (failed ? nothing : shapes()) : on(d).length ? repeat(on(d), (e) => e.id, (e) => row(e, turned)) : none);
const nothingOn = html`<stack><text tone="muted">Nothing planned</text></stack>`;

// The month: the system's own, turned and tapped as in any app, with a mark under the days that have something on; under
// it the day chosen, then what else is ahead. A month turned to begins at today, or its first day, and is fetched.
const turned = (month) => go({ day: month === today().slice(0, 7) ? today() : `${month}-01` });
function monthView() {
  const later = [...(events() ? byDay(events()) : [])].filter(([d]) => d > day && d.slice(0, 7) === day.slice(0, 7));
  return html`${problem()}
    <field kind="date" calendar value=${day} days=${marksOf(Object.values(months).flat())} @month=${(e) => turned(e.value)} @change=${(e) => go({ day: e.value })}/>
    <list style="plain">
      <section title=${dayWords(day, today())}>${rows(day, nothingOn)}</section>
      ${repeat(later, ([d]) => d, ([d, list]) => html`<section title=${dayWords(d, today())}>${repeat(list, (e) => e.id, (e) => row(e, false))}</section>`)}
    </list>`;
}
// The week and the day: a page each, turned by a swipe, alone on the screen (a line of chips may stand over a pager).
// Three weeks' worth are there at a time; the middle one is this one. A day's header takes something new.
const weekView = () => html`
  <pager selected=${weekOf(day)[0]} dots=${false} @change=${(e) => go({ day: weekOf(today())[0] === e.key ? today() : e.key })}>
    ${repeat([-7, 0, 7].map((n) => plusDays(weekOf(day)[0], n)), (d) => d, (first) => html`<list style="plain">${problem()}
      ${repeat(weekOf(first), (d) => d, (d) => html`<section title=${dayWords(d, today())} more="Add" @more=${() => write({ day: d })}>${rows(d, nothing, true)}</section>`)}</list>`)}
  </pager>`;
function dayView() {
  const near = weekOf(day).flatMap((d) => [plusDays(d, -7), d, plusDays(d, 7)]).sort();
  return html`
    <picker style="chips" value=${day} @change=${(e) => go({ day: e.value })}
      options=${weekOf(day).map((d) => ({ value: d, label: weekday(d), badge: on(d).length ? String(on(d).length) : undefined, tone: d === today() ? 'accent' : undefined }))}/>
    <pager selected=${day} dots=${false} @change=${(e) => go({ day: e.key })}>${repeat(near, (d) => d, dayPage)}</pager>`;
}
function dayPage(d) {
  if (!events()) return html`<list style="plain">${problem()}<section>${rows(d)}</section></list>`;
  const lines = [...on(d).map((e) => [e.at ?? 0, row(e, true)]), ...gaps(on(d), d, Date.now()).map((g) => [g.at, html`
    <row icon="plus" title=${g.minutes === 720 ? 'Nothing planned' : `Free for ${lasts(g.minutes)}`} tone="muted" detailAt=${g.at} detailFormat="time" detailPlace="title" @tap=${() => write({ at: g.at })}/>`])];
  return html`<list style="plain">${lines.length ? lines.sort((a, b) => a[0] - b[0]).map((l) => l[1]) : html`<empty icon="calendar" title="Nothing planned"/>`}</list>`;
}

// Beside the calendar on an iPad, while no event is open: the day's own list
const besides = () => html`<screen title=${dayTitle(day)} style="list" large=${false}>${dayPage(day)}</screen>`;
// (an iPad's column has room for two things in its bottom bar: New event is over it there)
const wide = () => native.width === 'regular';
const newEvent = () => html`<button icon="plus" style="filled" shortcut="cmd+n" @tap=${() => write({ day })}>New event</button>`;
const calendar = () => html`
  <screen title=${view === 'month' ? 'Calendar' : monthTitle(day)} style=${view === 'month' ? 'list' : 'scroll'} large=${false} refreshable @refresh=${load}>
    ${wide() ? html`<toolbar>${newEvent()}</toolbar>` : nothing}
    <toolbar place="bottom">
      <button ?disabled=${day === today()} @tap=${() => go({ day: today() })}>Today</button>
      <picker style="segmented" value=${view} @change=${(e) => go({ view: e.value })}
        options=${[{ value: 'month', label: 'Month' }, { value: 'week', label: 'Week' }, { value: 'day', label: 'Day' }]}/>
      ${wide() ? nothing : newEvent()}
    </toolbar>
    ${{ month: monthView, week: weekView, day: dayView }[view]()}
  </screen>`;

const paint = () => render(html`<split ?detail=${!!find(open)} @close=${() => go({ open: '' })}>${calendar()}${find(open) || !wide() ? eventScreen(find(open)) : besides()}</split>${eventForm(paint)}`);

function route() {
  const [what, value = ''] = decodeURIComponent(location.hash.slice(1)).split('=');
  if (what === 'day' && /^\d{4}-\d{2}-\d{2}$/.test(value)) go({ day: value, open: '', view: 'day' });
  else if (what === 'event') go({ open: value, day: value.slice(0, 10) || day });
  else go({});
  if (what === 'new') write({ day });
}
addEventListener('hashchange', route);
native.on('width', paint);                                   // an iPad's Split View
native.on('changed', load);                                   // the backend said something changed (xbin.TileChanged)
route();
load();
