/**
 * xb/kit-format.js — what the control kit's primitives compute from their
 * props, the same in every renderer (D350): a `time`'s relative words, an
 * `avatar`'s initials, a `meter`'s fill, a `stepper`'s next value, a
 * `slider`'s snapped one, a clock time on an explicit 12- or 24-hour clock,
 * a label's `{time}` slot, a timer's minutes and seconds, a `separator`'s day, a card's box at a text size. The reference renderer (xb/render-kit.js) draws
 * with these; XbinRendererModel's Kit.swift computes the same, and both
 * answer native/spec/kit-vectors.json (hack/xb-kit.test.mjs, KitTests).
 * Pure; its one import is the mobile screens' grid (xb/card-grid.js, pure
 * too), so a card's box has one definition.
 */
import { GRID, colsFor, spanWidth, rowsHeight, validSpan, validRows } from './card-grid.js';

/** atMs(at) → ms since the epoch from a number or an ISO 8601 string; null when neither. */
export function atMs(at) {
  if (typeof at === 'number') return Number.isFinite(at) ? at : null;
  if (typeof at !== 'string' || !at.trim()) return null;
  const t = Date.parse(at);
  return Number.isFinite(t) ? t : null;
}

/**
 * relativeWords(at, now) → the words of a `time format="relative"` at `now`
 * (ms): "now" within 45 s, then whole minutes ("4 min ago", "in 4 min")
 * below 45 min, hours below 22 h ("3 h ago"), days up to 6 ("2 d ago") —
 * each rounded to the nearest — and null from there on: the renderer shows
 * the date instead. The app redraws it as time passes; the tile renders it
 * once.
 */
export function relativeWords(at, now) {
  const t = atMs(at);
  if (t === null || !Number.isFinite(now)) return null;
  const d = now - t;
  const s = Math.abs(d) / 1000;
  const say = (n, unit) => (d < 0 ? `in ${n} ${unit}` : `${n} ${unit} ago`);
  if (s < 45) return 'now';
  if (s < 45 * 60) return say(Math.max(1, Math.round(s / 60)), 'min');
  if (s < 22 * 3600) return say(Math.max(1, Math.round(s / 3600)), 'h');
  const days = Math.max(1, Math.round(s / 86400));
  if (days <= 6) return say(days, 'd');
  return null;
}

// clock(at, hour12, timeZone) → a moment's time of day on the kit's own
// clock, the same in every renderer (kit-vectors.json `clock`): hour12
// true "9:05 AM", "12:30 PM", "12:00 AM" at midnight; false "09:05",
// "14:30", "00:00". In `timeZone` (an IANA name; absent: the device's).
// '' when `at` is no moment. Used where a tile set `hour12` (D350): without
// it a renderer formats the time as the reader's locale does.
export function clock(at, hour12, timeZone) {
  const t = atMs(at);
  if (t === null) return '';
  let h, m;
  if (timeZone) {
    const parts = new Intl.DateTimeFormat('en-US', { timeZone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(new Date(t));
    h = Number(parts.find((x) => x.type === 'hour')?.value) % 24;
    m = Number(parts.find((x) => x.type === 'minute')?.value);
  } else {
    const d = new Date(t);
    h = d.getHours();
    m = d.getMinutes();
  }
  const mm = String(m).padStart(2, '0');
  if (hour12) return `${h % 12 === 0 ? 12 : h % 12}:${mm} ${h < 12 ? 'AM' : 'PM'}`;
  return `${String(h).padStart(2, '0')}:${mm}`;
}

// timeText({at, format, hour12}, now, locale, timeZone) → what a moment
// shows (`time`, a row's `detailAt`, a `{time}` slot, an agenda's line):
// relative words ("4 min ago"; the date past 6 days), else the locale's
// time, date or both — the time on the kit's own clock when `hour12` is
// set. `format` absent: `fallback` (relative for `time`).
export function timeText(p, now, locale, timeZone, fallback = 'relative') {
  const t = atMs(p?.at);
  if (t === null) return '';
  const d = new Date(t);
  const zone = timeZone ? { timeZone } : {};
  const fmt = (o) => new Intl.DateTimeFormat(locale, { ...o, ...zone }).format(d);
  const year = (x) => (timeZone ? Number(new Intl.DateTimeFormat('en-US', { timeZone, year: 'numeric' }).format(x)) : x.getFullYear());
  const sameYear = year(new Date(now)) === year(d);
  const date = { month: 'short', day: 'numeric', ...(sameYear ? {} : { year: 'numeric' }) };
  const h12 = typeof p.hour12 === 'boolean' ? p.hour12 : null;
  switch (p.format ?? fallback) {
    case 'timer': return timerText(t, now);
    case 'time': return h12 === null ? fmt({ hour: 'numeric', minute: '2-digit' }) : clock(t, h12, timeZone);
    case 'date': return fmt(date);
    case 'datetime': return h12 === null ? fmt({ ...date, hour: 'numeric', minute: '2-digit' }) : `${fmt(date)}, ${clock(t, h12, timeZone)}`;
    default: return relativeWords(t, now) ?? fmt(date);
  }
}

// timerSeconds(at, now) → the whole seconds to a moment (counted up to the
// next one, so 0 is the moment itself) or, negative, since it; null for none.
function timerSeconds(at, now) {
  const t = atMs(at);
  if (t === null || !Number.isFinite(now)) return null;
  const d = (t - now) / 1000;
  return d > 0 ? Math.ceil(d) : -Math.floor(-d);
}

/**
 * timerText(at, now) → a `time format="timer"`: minutes and seconds to the
 * moment, and from it on since it — "4:59", "0:07", hours before them from
 * one on ("1:04:59", "26:00:00"). '' when `at` is no moment.
 */
export function timerText(at, now) {
  const s = timerSeconds(at, now);
  if (s === null) return '';
  const a = Math.abs(s), two = (n) => String(n).padStart(2, '0');
  const h = Math.floor(a / 3600), m = Math.floor(a / 60) % 60;
  return h ? `${h}:${two(m)}:${two(a % 60)}` : `${m}:${two(a % 60)}`;
}

/** timerWords(at, now) → the same read out, with which way it runs: "4 minutes 59 seconds left", "1 hour 5 seconds ago", "now". */
export function timerWords(at, now) {
  const s = timerSeconds(at, now);
  if (s === null) return '';
  const a = Math.abs(s);
  const parts = [[Math.floor(a / 3600), 'hour'], [Math.floor(a / 60) % 60, 'minute'], [a % 60, 'second']]
    .filter(([n]) => n > 0).map(([n, u]) => `${n} ${u}${n === 1 ? '' : 's'}`);
  return parts.length ? `${parts.join(' ')} ${s > 0 ? 'left' : 'ago'}` : 'now';
}

// dayNumber(at, timeZone) → the calendar day a moment falls on in the zone, as days since the epoch; null for no
// moment. A bare date ("2026-12-25") is that day in every zone.
function dayNumber(at, timeZone) {
  const bare = typeof at === 'string' && /^(\d{4})-(\d{2})-(\d{2})$/.exec(at.trim());
  if (bare) return Math.floor(Date.UTC(+bare[1], bare[2] - 1, +bare[3]) / 864e5);
  const t = atMs(at);
  if (t === null) return null;
  if (!timeZone) { const d = new Date(t); return Math.floor(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 864e5); }
  const parts = new Intl.DateTimeFormat('en-US', { timeZone, year: 'numeric', month: 'numeric', day: 'numeric' }).formatToParts(new Date(t));
  const n = (type) => Number(parts.find((x) => x.type === type)?.value);
  return Math.floor(Date.UTC(n('year'), n('month') - 1, n('day')) / 864e5);
}

/**
 * dayText(at, now, locale, timeZone) → a day as a `separator` says it
 * (D419; kit-vectors.json `day`): "Today", "Yesterday", the weekday two to
 * six days back, else the date ("Dec 3", with the year when it is not this
 * one) — by calendar days in the reader's zone, never by hours. '' for no
 * moment.
 */
export function dayText(at, now, locale, timeZone) {
  const day = dayNumber(at, timeZone), today = dayNumber(now, timeZone);
  if (day === null || today === null) return '';
  const back = today - day;
  if (back === 0) return 'Today';
  if (back === 1) return 'Yesterday';
  const d = new Date(day * 864e5);
  const fmt = (o) => new Intl.DateTimeFormat(locale, { ...o, timeZone: 'UTC' }).format(d);
  if (back >= 2 && back <= 6) return fmt({ weekday: 'long' });
  const sameYear = d.getUTCFullYear() === new Date(today * 864e5).getUTCFullYear();
  return fmt({ month: 'short', day: 'numeric', ...(sameYear ? {} : { year: 'numeric' }) });
}

/** nextDay(now, timeZone) → the ms at which the zone's next day begins: when a day's words change. */
export function nextDay(now, timeZone) {
  const today = dayNumber(now, timeZone);
  let lo = now, hi = now + 26 * 3600e3; // (a day may last 25 hours, and not every one begins at 00:00)
  while (hi - lo > 1) { const mid = Math.floor((lo + hi) / 2); if (dayNumber(mid, timeZone) > today) hi = mid; else lo = mid; }
  return hi;
}

// TIME_SLOT: the one place in a label (`button`) or a row's title where the
// app puts a moment it formats (`labelAt`, `titleAt`, D350): "Hold {time}".
export const TIME_SLOT = '{time}';
/** fillTime(text, time) → text with its first `{time}` replaced by time (no slot: text as it is). */
export function fillTime(text, time) {
  const s = String(text ?? '');
  const i = s.indexOf(TIME_SLOT);
  return i < 0 ? s : s.slice(0, i) + String(time ?? '') + s.slice(i + TIME_SLOT.length);
}

/** relativeRefresh(at, now) → ms until the words may change (the renderer's next redraw). */
export function relativeRefresh(at, now) {
  const t = atMs(at);
  if (t === null) return 0;
  const s = Math.abs(now - t) / 1000;
  return s < 45 * 60 ? 15000 : s < 22 * 3600 ? 60000 : 600000;
}

const firstGrapheme = (w) => {
  if (typeof Intl !== 'undefined' && typeof Intl.Segmenter === 'function') {
    for (const g of new Intl.Segmenter(undefined, { granularity: 'grapheme' }).segment(w)) return g.segment;
    return '';
  }
  return [...w][0] ?? '';
};

/** initials(name) → an avatar's letters: the first of the first and the last word, upper-cased (one word: its first); '' for none. */
export function initials(name) {
  const words = String(name ?? '').trim().split(/\s+/).filter(Boolean);
  if (!words.length) return '';
  const first = firstGrapheme(words[0]);
  const last = words.length > 1 ? firstGrapheme(words[words.length - 1]) : '';
  return (first + last).toUpperCase();
}

/** fraction(value, max) → a meter's fill, 0…1 (max defaults to 1; a max ≤ 0 or no value: 0). */
export function fraction(value, max) {
  const m = typeof max === 'number' && Number.isFinite(max) ? max : 1;
  if (!(m > 0) || typeof value !== 'number' || !Number.isFinite(value)) return 0;
  return Math.min(1, Math.max(0, value / m));
}

/** percent(f) → "62%" — a meter's default figure. */
export const percent = (f) => `${Math.round(f * 100)}%`;

// tidy(x): a sum of steps without its binary noise (0.1 + 0.2 → 0.3)
const tidy = (x) => Number(x.toFixed(10));

const num = (v, d) => (typeof v === 'number' && Number.isFinite(v) ? v : d);

/** stepTo(value, dir, {min, max, step}) → a stepper's value after − (dir −1) or + (+1): one step, inside min…max. */
export function stepTo(value, dir, { min, max, step } = {}) {
  const st = num(step, 1) > 0 ? num(step, 1) : 1;
  let v = tidy(num(value, num(min, 0)) + (dir < 0 ? -st : st));
  if (typeof min === 'number' && Number.isFinite(min)) v = Math.max(min, v);
  if (typeof max === 'number' && Number.isFinite(max)) v = Math.min(max, v);
  return v;
}

/** canStep(value, dir, {min, max}) → whether − (or +) can move the value. */
export function canStep(value, dir, { min, max } = {}) {
  const v = num(value, num(min, 0));
  if (dir < 0) return !(typeof min === 'number' && Number.isFinite(min)) || v > min;
  return !(typeof max === 'number' && Number.isFinite(max)) || v < max;
}

/** snap(value, {min, max, step}) → a slider's value: inside min…max (default 0…1), on a step from min when there is one. */
export function snap(value, { min, max, step } = {}) {
  const lo = num(min, 0), hi = Math.max(num(max, 1), lo);
  let v = Math.min(hi, Math.max(lo, num(value, lo)));
  const st = num(step, 0);
  if (st > 0) v = Math.min(hi, tidy(lo + Math.round((v - lo) / st) * st));
  return v;
}

/** figure(value, unit) → a value with its unit as the kit draws it: "21 °C" ("%" sticks: "40%"). */
export function figure(value, unit) {
  const v = typeof value === 'number' ? String(tidy(value)) : String(value ?? '');
  const u = String(unit ?? '');
  if (!u) return v;
  return u === '%' ? `${v}%` : `${v} ${u}`;
}

// The box a card's content gets on a mobile screen (docs/native.md §The grid
// and the card). The grid itself — columns cut from a screen `width`
// points wide, gaps, margins, rows, the title bar, the inset — is defined
// once, in /vendor/xb/card-grid.js (D348), which the mobile screen editor
// and the preview's &card= draw with too; this is that grid's answer in
// the shape xbin.native.card says (tree.md §15): {span, rows, cols, width,
// height}, the content box inside the inset and under the title bar. An
// "auto" card is the whole width and at most the tallest card (its box is
// its bound; the content decides inside it). null for a spec that is no
// card.
export const CARD_GRID = GRID;
// The text scale of the largest size before the accessibility ones
// (Dynamic Type xxxLarge: body 23 pt for 17), what `text=large` draws.
export const LARGE_TEXT_SCALE = 23 / 17;
// cardBox(spec, width, textScale) — with a text scale (the reader's text
// size, 1 at the default; D350's second round) the box also says it, and the
// box the card grows to: `textScale`, `grownRows` (whole rows, grownRows())
// and `grownHeight` (its content's points) — the box a card lays out in
// when it shows fewer things at a large text size instead of clipping them.
export function cardBox(spec, width = 390, textScale) {
  const m = typeof spec === 'string' ? /^(\d{1,2})x(\d|auto)$/.exec(spec) : null;
  const span = m ? Number(m[1]) : spec?.span;
  const rows = m ? (m[2] === 'auto' ? 'auto' : Number(m[2])) : spec?.rows;
  if (typeof span !== 'number' || validSpan(span) === null) return null;
  if (!(rows === 'auto' || typeof rows === 'number') || validRows(rows) === null) return null;
  const cols = colsFor(width);
  const s = rows === 'auto' ? cols : Math.min(span, cols);
  const r = rows === 'auto' ? GRID.maxRows : rows;
  const box = { span: s, rows, cols, width: spanWidth(s, width) - 2 * GRID.inset, height: rowsHeight(r) - GRID.title - 2 * GRID.inset };
  if (typeof textScale === 'number' && Number.isFinite(textScale) && textScale > 0) {
    const scale = Math.round(textScale * 1000) / 1000;
    const g = grownRows(r, scale);
    // grown past 8 rows at a large text size: a card grows rather than clips
    Object.assign(box, { textScale: scale, grownRows: g, grownHeight: g * GRID.row + (g - 1) * GRID.gap - GRID.title - 2 * GRID.inset });
  }
  return box;
}

// grownRows(rows, scale) → the rows a card of `rows` takes when body text
// is `scale` times its default size (Dynamic Type; 23/17 at xxxLarge): its
// height grown with the text, rounded UP to whole rows (a point's slack: a
// 3-row card at 23/17 is 200.2 points, 4 rows), never fewer — a card grows
// by rows instead of clipping its content (D350).
export function grownRows(rows, scale = 1) {
  const r = Math.max(1, Math.round(rows) || 1);
  if (!(scale > 1)) return r;
  const G = CARD_GRID;
  const h = r * G.row + (r - 1) * G.gap;
  return Math.max(r, Math.ceil((h * scale + G.gap - 1) / (G.row + G.gap)));
}
