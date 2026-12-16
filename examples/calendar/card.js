// examples/calendar/card.js — the calendar's card on the xbin app's mobile
// screens (xbin.json "mobile": {"screen": "./card.js"}; docs/native.md §The
// control kit, D350). The app boots this module alone for a card, and
// native.js imports it, so a runtime opened for the whole tile draws the
// card too.
//
// What it shows, laid out for its box (xbin.native.card): the next event —
// its time and how soon, which the APP keeps current (`time`), so a card
// drawn from a kept copy never says "in 5 min" an hour later — then the
// rest of today and the next days, each opening that day (#day=…, an inner
// screen of native.js), and two acts: New event (#new, the form) and Hold
// next slot, a call THE APP sends to this tile's own API — the backend
// picks the time (POST /events/quick), so a kept copy never replays a
// stale one.
//
// It paints from the kept copy at once (peekCached), revalidates under the
// backend's ETag (cachedApi: an unchanged week costs a 304), says ready()
// once it shows real data, and reloads only when the backend says
// something changed (on('changed'): its TileChanged on every write) or the
// screen is pulled (on('refresh')). An app before the kit's cards gets no
// card from it — the app's own — and it reads nothing there.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

const PATH = '/upcoming';
const GRACE = 30 * 60 * 1000;   // an event that started this long ago is still "now" (events have no end)

let s = null;        // GET /upcoming: {day, days, zone, events: [{id, day, time, title, at?}]}
let failed = '';     // the first load's error, while nothing is shown
let told = false;    // ready() said
let shown = 'null';  // the card state last sent, as JSON ('null': the tree shows)
const state = (st) => { const k = JSON.stringify(st); if (k !== shown) { shown = k; native.cardState(st); } };

async function load() {
  try {
    s = (await cachedApi(PATH)).data;
    failed = '';
  } catch (e) {
    if (!s) failed = String(e.message ?? e);
  }
  paint();
  if (s && !told) { told = true; native.ready(); }
}

// the local day of a Date, YYYY-MM-DD
const isoDay = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
// dayWords('2026-09-22') → "Today", "Tomorrow", else the weekday ("Thursday")
function dayWords(day, today) {
  if (day === today) return 'Today';
  const t = new Date(`${today}T12:00:00`);
  t.setDate(t.getDate() + 1);
  if (day === isoDay(t)) return 'Tomorrow';
  return new Intl.DateTimeFormat(undefined, { weekday: 'long' }).format(new Date(`${day}T12:00:00`));
}

// what is still ahead: timed events not yet GRACE past, all-day ones from today on
function ahead(now) {
  const today = isoDay(new Date(now));
  return (s?.events ?? []).filter((e) => (e.at ? e.at >= now - GRACE : e.day >= today));
}

const hold = { call: { path: '/events/quick', body: { title: 'Hold' }, then: 'refresh' } };

// when(e) → its time as the calendar keeps it ("14:30", "all day"), after
// its day's word past today ("Tomorrow 08:15", "Thursday")
const when = (e, today) => (e.day === today ? e.time || 'all day' : `${dayWords(e.day, today)} ${e.time}`.trim());

// the next timed event, prominent: when, its title, and how soon (a `time`
// the app keeps current)
const next = (e, today, wide) => (wide
  ? html`<group><stack axis="h" gap="s" align="center">
      <text style="headline">${when(e, today)}</text>
      <text style="headline" lines="1">${e.title}</text><spacer/>
      <time at=${e.at} style="subheadline" tone="accent"/>
    </stack></group>`
  : html`<stack gap="none">
      <text style="headline" lines="1">${e.title}</text>
      <stack axis="h" gap="xs">
        <text style="subheadline">${when(e, today)}</text>
        <time at=${e.at} style="subheadline" tone="accent"/>
      </stack>
    </stack>`);

export function paintCard() {
  if (!s) {
    state(failed ? { state: 'error', text: `Couldn't read the calendar: ${failed}` } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="row"/><skeleton kind="text" lines="2"/></stack>`);
    return;
  }
  state(null);
  const box = native.card ?? (native.widgetSize === 'wide' ? { span: 4, rows: 3 } : { span: 2, rows: 3 });
  const auto = box.rows === 'auto';
  const now = Date.now();
  const today = isoDay(new Date(now));
  const all = ahead(now);
  const first = all.find((e) => e.at);
  const rest = all.filter((e) => e !== first);
  const none = html`<text style="subheadline" tone="muted">${`Nothing in the next ${s.days || 7} days`}</text>`;
  if (box.span <= 2) {
    // small: the next event and how much more today; one act
    const more = rest.filter((e) => e.day === today).length;
    widget(html`<stack gap="s">
      ${first ? next(first, today, false) : none}
      ${box.rows === 2 ? nothing : html`<text style="footnote" tone="muted" lines="1">${more ? `${more} more today` : 'Nothing more today'}</text>`}
      <button style="filled" size="s" icon="clock" action=${hold}>Hold next slot</button>
    </stack>`);
    return;
  }
  // wide: the next event, then the later ones — as many lines as the box
  // holds (about 27 pt a line under the next event and the buttons), each
  // opening its day — then the acts and how many more there are
  const h = box.height ?? (Number(box.rows) || 3) * 52 - 52;
  const fit = auto ? 6 : Math.max(0, Math.floor((h - 92) / 27));
  const listed = rest.slice(0, fit);
  const left = rest.length - listed.length;
  widget(html`<stack gap="s">
    ${first ? next(first, today, true) : none}
    ${listed.length ? html`<kv rows=${listed.map((e) => ({ label: when(e, today), value: e.title, action: { open: `day=${e.day}` } }))}/>` : nothing}
    <stack axis="h" gap="s" align="center">
      <button style="filled" size="s" icon="plus" action=${{ open: 'new' }}>New event</button>
      <button style="bordered" size="s" icon="clock" action=${hold}>Hold next slot</button>
      <spacer/>
      ${left > 0 ? html`<text style="footnote" tone="muted" lines="1">${`${left} more`}</text>` : nothing}
    </stack>
  </stack>`);
}
const paint = paintCard;

// An app before the kit's cards shows its own card for the tile: nothing to
// draw, nothing to read.
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('widgetsize', paint);
  native.on('changed', load);
  native.on('refresh', load);
  const kept = await peekCached(PATH);
  if (kept) s = kept.data;
  paint();
  if (s) { told = true; native.ready(); }   // a kept answer is real data too: the app keeps what it shows
  load();
}
