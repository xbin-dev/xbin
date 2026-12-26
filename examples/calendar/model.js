// examples/calendar/model.js — days, times and presets of the calendar's view: plain functions of dates, so they are
// tested in node (hack/examples-native.test.mjs). A day is 'YYYY-MM-DD' on the reader's own clock.
const two = (n) => String(n).padStart(2, '0');
export const isoDay = (d) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
export const isoTime = (d) => `${two(d.getHours())}:${two(d.getMinutes())}`;
// noon: a day of 23 or 25 hours moves no date
export const dateOf = (day) => new Date(`${day}T12:00:00`);
export function plusDays(day, n) { const d = dateOf(day); d.setDate(d.getDate() + n); return isoDay(d); }
export function plusMonths(day, n) {
  const d = dateOf(day), want = d.getDate();
  d.setDate(1); d.setMonth(d.getMonth() + n);
  d.setDate(Math.min(want, new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate()));
  return isoDay(d);
}
// The week of a day, from the reader's first day of it (Monday, or Sunday in the US)
export function weekOf(day, first = firstWeekday()) {
  const start = plusDays(day, -((dateOf(day).getDay() - first + 7) % 7));
  return Array.from({ length: 7 }, (_, i) => plusDays(start, i));
}
export function firstWeekday(locale) {
  try { const l = new Intl.Locale(locale ?? new Intl.DateTimeFormat().resolvedOptions().locale); return (l.getWeekInfo?.() ?? l.weekInfo).firstDay % 7; } catch { return 1; }
}
// The days asked of the backend for a month: a week more each side, for the weeks it begins and ends in and for a
// backend in another time zone.
export function monthSpan(day) {
  const first = `${day.slice(0, 8)}01`;
  return { from: plusDays(first, -7), to: plusDays(plusMonths(first, 1), 6) };
}

const words = (o, locale) => new Intl.DateTimeFormat(locale, o);
export const monthTitle = (day, locale) => words({ month: 'long', year: 'numeric' }, locale).format(dateOf(day));
export const dayTitle = (day, locale) => words({ weekday: 'long', day: 'numeric', month: 'long' }, locale).format(dateOf(day));
export const weekday = (day, locale) => `${words({ weekday: 'short' }, locale).format(dateOf(day))} ${dateOf(day).getDate()}`;
export function dayWords(day, today, locale) {
  return day === today ? 'Today' : day === plusDays(today, 1) ? 'Tomorrow' : day === plusDays(today, -1) ? 'Yesterday' : dayTitle(day, locale);
}
export const lasts = (min) => (min < 60 ? `${min} min` : min % 60 ? `${Math.floor(min / 60)} h ${min % 60} min` : `${min / 60} h`);

// An event's own day on the reader's clock, and events by day, in order: all day first.
export const dayOf = (e) => (e.at ? isoDay(new Date(e.at)) : e.day);
export function byDay(events) {
  const out = new Map();
  for (const e of [...events].sort((a, b) => (dayOf(a) < dayOf(b) ? -1 : dayOf(a) > dayOf(b) ? 1 : (a.at ?? 0) - (b.at ?? 0)))) out.set(dayOf(e), [...(out.get(dayOf(e)) ?? []), e]);
  return out;
}
// The marks under a month's days: how many events each has. An event known from two months counts once.
export const marksOf = (events) => [...byDay([...new Map(events.map((e) => [e.id, e])).values()])]
  .map(([day, list]) => ({ day, count: list.length, label: list.length === 1 ? '1 event' : `${list.length} events` }));
export const endOf = (e) => (e.at && e.minutes ? e.at + e.minutes * 60000 : null);
export const isNow = (e, now) => !!e.at && e.at <= now && now < (endOf(e) ?? e.at + 30 * 60000);

// gaps(events, day, now): the free stretches of an hour and more between 8 and 20 that are still ahead, each a place
// to put something.
export function gaps(events, day, now) {
  const at = (h) => +new Date(`${day}T${two(h)}:00:00`);
  const out = [];
  let from = Math.max(at(8), Math.ceil(now / 18e5) * 18e5);
  const add = (to) => { if (to - from >= 36e5) out.push({ at: from, minutes: Math.round((to - from) / 60000) }); };
  for (const e of events) {
    if (!e.at) continue;
    if (e.at < at(20)) add(Math.min(e.at, at(20)));
    from = Math.max(from, endOf(e) ?? e.at + 36e5);
  }
  add(at(20));
  return out;
}

// presets(day, now): likely starts for a new event — on another day, that day's; today, what is still ahead.
export function presets(day, now) {
  const t = new Date(now), today = isoDay(t);
  const at = (d, h) => `${d}T${two(h)}:00`;
  if (day !== today) return [{ value: at(day, 9), label: 'Morning' }, { value: at(day, 13), label: 'Midday' }, { value: at(day, 15), label: 'Afternoon' }, { value: at(day, 19), label: 'Evening' }];
  const soon = new Date(Math.ceil((now + 15 * 60000) / 18e5) * 18e5);
  const monday = plusDays(today, ((8 - t.getDay()) % 7) || 7);
  return [{ value: `${isoDay(soon)}T${isoTime(soon)}`, label: 'Next half hour' },
    ...(t.getHours() < 18 ? [{ value: at(today, 19), label: 'This evening' }] : []),
    { value: at(plusDays(today, 1), 9), label: 'Tomorrow morning' }, { value: at(monday, 9), label: 'Monday morning' }];
}

// What the form holds for an event (or for a new one at a start), and what is sent for it.
export function draftOf(e, now) {
  const start = e.at ? new Date(e.at) : null;
  return { id: e.id, title: e.title ?? '', allDay: !!e.id && !e.at, start: start ? `${isoDay(start)}T${isoTime(start)}` : `${e.day ?? isoDay(new Date(now))}T09:00`,
    minutes: e.minutes ?? 60, place: e.place ?? '', notes: e.notes ?? '' };
}
export const bodyOf = (d) => ({ title: d.title.trim(), place: d.place.trim(), notes: d.notes.trim(),
  ...(d.allDay ? { day: d.start.slice(0, 10), time: '' } : { at: +new Date(d.start), minutes: d.minutes }) });
