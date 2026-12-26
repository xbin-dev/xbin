// model/cadence.js — when an automation runs, for a person: a cron line in
// words ("Every day at 03:00", "Weekdays at 09:00", "Every 15 min"), as the
// picks of a form (each hour, each day at a time, days of the week, a day of
// the month) and back, whether it is one at all, and when it runs next. Pure:
// both views use it, hack/agent-template-cadence.test.mjs holds it.
//
// What a line means is xbind's scheduler's reading: 5 fields (minute hour
// day-of-month month day-of-week, days 0-6 or names; both days given: either
// one), `@every 30m`, `@daily` and the like, in the clock of the machine xbind
// runs on unless the line begins with CRON_TZ=<zone>. So the time in a line
// is a person's own only where the two clocks are the same: opts.zone is the
// machine's (GET /automations `zone`), opts.mine the person's. Where they
// differ, words name the zone, and what a form makes carries the person's.

const FIELDS = [[0, 59], [0, 23], [1, 31], [1, 12], [0, 6]];
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const NAMED = { '@hourly': '0 * * * *', '@daily': '0 0 * * *', '@midnight': '0 0 * * *', '@weekly': '0 0 * * 0', '@monthly': '0 0 1 * *',
  '@yearly': '0 0 1 1 *', '@annually': '0 0 1 1 *' };
const UNIT = { h: 3600, m: 60, s: 1 };
const DAY = 86400000;

const pad = (n) => String(n).padStart(2, '0');
const clock = (h, m) => `${pad(h)}:${pad(m)}`;
const list = (xs) => (xs.length < 2 ? xs.join('') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`);
const ordinal = (n) => n + (n % 100 > 10 && n % 100 < 14 ? 'th' : { 1: 'st', 2: 'nd', 3: 'rd' }[n % 10] || 'th');

// --- reading a line ---------------------------------------------------------------------

function number(s, i) {
  const names = i === 3 ? MONTHS : i === 4 ? DAYS : [];
  const n = names.findIndex((x) => x.slice(0, 3).toLowerCase() === s.toLowerCase());
  if (n >= 0) return i === 3 ? n + 1 : n;
  return /^\d{1,2}$/.test(s) ? Number(s) : NaN;
}

// field(s, i) → {star, any, values} — star: it says every value (* or ?), any: it lets every one through; null: not a field
function field(s, i) {
  const [lo, hi] = FIELDS[i];
  const on = new Set();
  let star = false;
  for (const part of s.split(',')) {
    const m = part.match(/^([^/]+)(?:\/(\d{1,2}))?$/);
    if (!m) return null;
    const step = m[2] === undefined ? 1 : Number(m[2]);
    if (step < 1) return null;
    let from, to;
    if (m[1] === '*' || m[1] === '?') {
      [from, to] = [lo, hi];
      if (step === 1) star = true;
    } else {
      const ends = m[1].split('-');
      if (ends.length > 2) return null;
      from = number(ends[0], i);
      to = ends.length === 2 ? number(ends[1], i) : m[2] === undefined ? from : hi; // N/s: from N to the end
    }
    if (!(from >= lo && to <= hi && from <= to)) return null;
    for (let n = from; n <= to; n += step) on.add(n);
  }
  return { star, any: on.size === hi - lo + 1, values: [...on].sort((a, b) => a - b) };
}

const zoneOk = (z) => { try { new Intl.DateTimeFormat('en-US', { timeZone: z }); return true; } catch { return false; } };

/**
 * parse(line) → {zone, every} (seconds between runs) or {zone, f: [minute,
 * hour, day, month, weekday]} (each {any, star, values}); null: no such line.
 */
export function parse(line) {
  let s = String(line ?? '').trim().replace(/\s+/g, ' ');
  let zone = '';
  const z = s.match(/^(?:CRON_)?TZ=(\S+) (.+)$/);
  if (z) {
    [, zone, s] = z;
    if (!zoneOk(zone)) return null;
  }
  const e = s.match(/^@every ((?:\d+(?:\.\d+)?[hms])+)$/);
  if (e) {
    const secs = [...e[1].matchAll(/(\d+(?:\.\d+)?)([hms])/g)].reduce((t, [, n, u]) => t + Number(n) * UNIT[u], 0);
    return secs >= 1 ? { zone, every: Math.floor(secs) } : null;
  }
  const parts = (NAMED[s] || s).split(' ');
  if (parts.length !== 5) return null;
  const f = parts.map(field);
  if (!f.every(Boolean)) return null;
  // both days given is either one: with every day of the one, that is every day
  if (!f[2].star && !f[4].star && (f[2].any || f[4].any)) [f[2], f[4]] = [field('*', 2), field('*', 4)];
  return { zone, f };
}

/** check(line) → '' when it is a schedule, else what is wrong with it. */
export function check(line) {
  const s = String(line ?? '').trim();
  if (!s) return 'Say when';
  if (parse(s)) return nextRun(s, { from: Date.UTC(2026, 0, 1), zone: 'UTC' }) ? '' : 'That day never comes';
  if (s.startsWith('@every')) return 'Such as @every 30m or @every 6h';
  if (s.startsWith('@')) return 'One of @hourly, @daily, @weekly, @monthly, @yearly';
  const n = s.replace(/^(CRON_)?TZ=\S+ /, '').split(/\s+/).length;
  return n === 5 ? 'One of the five is out of range' : 'Five parts: minute, hour, day, month, weekday';
}

// --- in words ---------------------------------------------------------------------------

function span(secs) {
  const h = Math.floor(secs / 3600), m = Math.floor((secs % 3600) / 60), s = secs % 60;
  const one = [h && [h, 'hour', 'hours'], m && [m, 'minute', 'min'], s && [s, 'second', 'seconds']].filter(Boolean);
  if (one.length === 1) return one[0][0] === 1 ? one[0][1] : `${one[0][0]} ${one[0][2]}`;
  return one.map(([n, , many]) => `${n} ${{ hours: 'h', seconds: 's' }[many] || many}`).join(' ');
}

// even(values, size) → the gap when they are 0, n, 2n… round the clock with no odd one at the end; else 0
const even = (v, size) => {
  const n = v.length > 1 ? v[1] - v[0] : size;
  return v[0] < n && size % n === 0 && v.length === size / n && v.every((x, i) => x === v[0] + i * n) ? n : 0;
};
const run = (v) => v.length > 2 && v.every((x, i) => !i || x === v[i - 1] + 1);
// what an interval's minutes add: nothing when they begin at the hour
const past = (m) => (m ? ` at :${pad(m)}` : '');

// time(f) → {at: 'at 09:00 and 18:00'} or {each: 'every hour from 09:00 to 17:00'}: when in a day (round: all day
// long, the same on any clock); null: not in words
function time([mi, h]) {
  const gap = even(mi.values, 60);
  const [m0] = mi.values;
  if (h.any) {
    if (gap === 60) return { each: `every hour${past(m0)}`, round: true };
    if (gap && !m0) return { each: gap === 1 ? 'every minute' : `every ${gap} min`, round: true };
    return mi.values.length <= 3 ? { each: `every hour at ${list(mi.values.map((m) => ':' + pad(m)))}`, round: true } : null;
  }
  if (mi.values.length === 1) {
    const hours = even(h.values, 24);
    if (hours && h.values.length > 3 && !h.values[0]) return { each: `every ${hours} hours${past(m0)}`, round: true };
    if (run(h.values)) return { each: `every hour from ${clock(h.values[0], m0)} to ${clock(h.values[h.values.length - 1], m0)}` };
    return h.values.length <= 4 ? { at: `at ${list(h.values.map((x) => clock(x, m0)))}` } : null;
  }
  if (h.values.length === 1 && mi.values.length <= 3) return { at: `at ${list(mi.values.map((m) => clock(h.values[0], m)))}` };
  if (gap && !m0 && (run(h.values) || h.values.length === 1)) { // */15 9-17
    const last = h.values[h.values.length - 1];
    return { each: `every ${gap} min from ${clock(h.values[0], 0)} to ${clock(last, mi.values[mi.values.length - 1])}` };
  }
  return null;
}

// days(f) → which days, as a line's beginning; '' every day; null: not in words
function days([, , dom, mon, dow]) {
  const week = dow.any ? '' : { '1,2,3,4,5': 'Weekdays', '0,6': 'Weekends' }[dow.values.join()]
    || (dow.values.length === 1 ? `Every ${DAYS[dow.values[0]]}`
      : list([...dow.values.filter(Boolean), ...dow.values.filter((d) => !d)].map((d) => (dow.values.length === 2 ? DAYS[d] + 's' : DAYS[d].slice(0, 3)))));
  if (dom.any && mon.any) return week;
  if (!dom.any && dom.values.length > 4 || !mon.any && mon.values.length > 4) return null;
  const months = mon.any ? '' : list(mon.values.map((m) => (mon.values.length > 2 ? MONTHS[m - 1].slice(0, 3) : MONTHS[m - 1])));
  if (dom.any) return `${week || 'Every day'} in ${months}`;
  const nth = list(dom.values.map(ordinal));
  if (!week && dom.values.length === 1 && mon.values.length === 1) return `Every year on ${dom.values[0]} ${months}`;
  // not every month has a 29th, 30th or 31st: such a month is left out
  const some = mon.any && dom.values.some((d) => d > 28);
  const month = `On the ${nth} of ${months || (some ? 'each month that has it' : 'each month')}`;
  return week ? `${month}, and ${week.startsWith('Every') ? 'every' + week.slice(5) : 'on ' + week.replace('Week', 'week')}` : month; // either one
}

const cap = (s) => s[0].toUpperCase() + s.slice(1);

/**
 * words(line, {zone, mine}) → "Every day at 03:00"; with another clock than
 * the person's, "Every day at 03:00, New York time". A line no words fit is
 * said as itself ("Custom: 3-59/7 * * * *"), never as something near it.
 */
export function words(line, opts = {}) {
  const raw = `Custom: ${String(line ?? '').trim()}`;
  const p = parse(line);
  if (!p) return raw;
  if (p.every) return `Every ${span(p.every)}`;
  const t = time(p.f), d = days(p.f);
  if (!t || d === null) return raw;
  const said = t.at ? `${d || 'Every day'} ${t.at}` : d ? `${d}, ${t.each}` : cap(t.each);
  const zone = p.zone || opts.zone || '';
  return (t.round && !d) || !zone || !opts.mine || sameClock(zone, opts.mine, opts.now) ? said : `${said}${zoneWords(zone)}`;
}

/** zoneWords(zone): " UTC", ", New York time". */
export function zoneWords(zone) {
  if (/^(Etc\/)?(UTC|GMT|Zulu|UCT)$/i.test(zone)) return ' UTC';
  return `, ${zone.split('/').pop().replace(/_/g, ' ')} time`;
}

// --- clocks -----------------------------------------------------------------------------

/** myZone(): the person's own zone, '' when the device says none. */
export function myZone() {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch { return ''; }
}

const formats = new Map();
// offset(ms, zone): how far the zone's clock is ahead of UTC at that moment, in ms
function offset(ms, zone) {
  let f = formats.get(zone);
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' });
    formats.set(zone, f);
  }
  const p = {};
  for (const x of f.formatToParts(ms)) p[x.type] = Number(x.value);
  return Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - Math.floor(ms / 1000) * 1000;
}

/** sameClock(a, b, now): the two zones show the same time, now and through the year (Warsaw and Berlin; not London and UTC). */
export function sameClock(a, b, now = Date.now()) {
  if (a === b) return true;
  try {
    return [0, 91, 182, 273].every((d) => offset(now + d * DAY, a) === offset(now + d * DAY, b));
  } catch { return false; }
}

// moments(y, m, d, h, mi, zone): when the zone's clock shows that — once, twice (the hour set back), or never (the hour skipped)
function moments(y, m, d, h, mi, zone) {
  const wall = Date.UTC(y, m, d, h, mi);
  const at = new Set([-DAY, DAY].map((x) => wall - offset(wall + x, zone)));
  return [...at].filter((t) => t + offset(t, zone) === wall).sort((a, b) => a - b);
}

/**
 * nextRun(line, {from, zone, mine}) → when it runs next after `from` (ms), as
 * the scheduler finds it: a time the clock skips is no run, one it shows
 * twice is two. 0: never, or no such line. An `@every` counts from `from`.
 */
export function nextRun(line, { from = Date.now(), zone = '', mine = '' } = {}) {
  const p = parse(line);
  if (!p) return 0;
  if (p.every) return from + p.every * 1000;
  const [mi, h, dom, mon, dow] = p.f;
  const z = p.zone || zone || mine || myZone() || 'UTC';
  const local = new Date(from + offset(from, z));
  const y = local.getUTCFullYear(), m0 = local.getUTCMonth(), d0 = local.getUTCDate();
  for (let i = 0; i < 366 * 5; i++) {
    const d = new Date(Date.UTC(y, m0, d0 + i));
    if (!mon.values.includes(d.getUTCMonth() + 1)) continue;
    const inMonth = dom.values.includes(d.getUTCDate()), inWeek = dow.values.includes(d.getUTCDay());
    if (!(dom.star || dow.star ? inMonth && inWeek : inMonth || inWeek)) continue;
    let best = 0;
    for (const hh of h.values) {
      for (const mm of mi.values) {
        for (const t of moments(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate(), hh, mm, z)) if (t > from && (!best || t < best)) best = t;
      }
      if (best) return best;
    }
  }
  return 0;
}

// --- a form's picks ---------------------------------------------------------------------

/** The kinds of schedule a form offers, in words of one. */
export const UNITS = [['day', 'Daily'], ['weekdays', 'Weekdays'], ['week', 'Weekly'], ['month', 'Monthly'], ['hours', 'Hourly'], ['minutes', 'Minutes'], ['custom', 'Custom']];
export const EVERY = { minutes: [5, 10, 15, 20, 30], hours: [1, 2, 3, 4, 6, 8, 12] };

const FRESH = { minutes: { every: 15 }, hours: { every: 1, minute: 0 }, day: {}, weekdays: {}, week: { days: [1] }, month: { date: 1 }, custom: {} };

/**
 * pickOf(line) → the picks that say the same: {unit, every?, minute?, time?
 * ('09:00'), days? ([1, 3]: Monday, Wednesday), date?, zone}; a line the
 * picks can't say has the unit 'custom' (and is edited as it is).
 */
export function pickOf(line) {
  const p = parse(line);
  const custom = { unit: 'custom', zone: p ? p.zone : '' };
  if (!p) return custom;
  const at = { zone: p.zone };
  if (p.every) {
    if (p.every % 3600 === 0 && EVERY.hours.includes(p.every / 3600)) return { ...at, unit: 'hours', every: p.every / 3600, minute: 0 };
    return p.every % 60 === 0 && EVERY.minutes.includes(p.every / 60) ? { ...at, unit: 'minutes', every: p.every / 60 } : custom;
  }
  const [mi, h, dom, mon, dow] = p.f;
  if (!mon.any) return custom;
  const all = dom.any && dow.any, [m0] = mi.values, one = mi.values.length === 1;
  if (all && h.any && !one) {
    const n = m0 ? 0 : even(mi.values, 60);
    return EVERY.minutes.includes(n) ? { ...at, unit: 'minutes', every: n } : custom;
  }
  if (!one) return custom;
  const hours = h.any ? 1 : h.values.length > 1 && !h.values[0] ? even(h.values, 24) : 0;
  if (all && EVERY.hours.includes(hours)) return { ...at, unit: 'hours', every: hours, minute: m0 };
  if (h.values.length !== 1) return custom;
  at.time = clock(h.values[0], m0);
  if (all) return { ...at, unit: 'day' };
  if (dom.any) return dow.values.join() === '1,2,3,4,5' ? { ...at, unit: 'weekdays' } : { ...at, unit: 'week', days: dow.values };
  return dow.any && dom.values.length === 1 ? { ...at, unit: 'month', date: dom.values[0] } : custom;
}

/** switchUnit(pick, unit): the picks for another unit, keeping the time of day. */
export const switchUnit = (pick, unit) => ({ ...FRESH[unit], ...(pick.unit === unit ? pick : {}), unit, zone: pick.zone || '', time: pick.time || '09:00' });

/**
 * lineOf(pick, {zone, mine}) → the line the picks say. A time of day is the
 * person's own (pick.zone when the line had one): where the machine's clock
 * is another, or isn't known, the line names the zone. '' for 'custom'.
 */
export function lineOf(pick, opts = {}) {
  const [hh, mm] = String(pick.time || '09:00').split(':').map(Number);
  const zone = pick.zone || (opts.mine && !(opts.zone && sameClock(opts.zone, opts.mine, opts.now)) ? opts.mine : '');
  const z = zone ? `CRON_TZ=${zone} ` : '';
  switch (pick.unit) {
    case 'minutes': return `*/${pick.every || 15} * * * *`;
    case 'hours': return `${pick.minute || 0} ${(pick.every || 1) === 1 ? '*' : `*/${pick.every}`} * * *`;
    case 'day': return `${z}${mm} ${hh} * * *`;
    case 'weekdays': return `${z}${mm} ${hh} * * 1-5`;
    case 'week': return `${z}${mm} ${hh} * * ${[...new Set(pick.days && pick.days.length ? pick.days : [1])].sort((a, b) => a - b).join(',')}`;
    case 'month': return `${z}${mm} ${hh} ${pick.date || 1} * *`;
    default: return '';
  }
}
