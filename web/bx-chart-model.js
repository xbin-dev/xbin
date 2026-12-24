/**
 * /vendor/bx-chart-model.js — the arithmetic of `<bx-chart>` (D389): units
 * and their words, the scales, the time axis, the bucket under a time,
 * stacking, and the paths. Pure: no DOM, so node tests and the element load
 * it alike. Tiles import `/vendor/bx-chart.js`, which re-exports what is
 * theirs (`formatValue`, `UNITS`, `nearestTenUnit`, `rescale`); the rest
 * here is the element's own and may change with it.
 *
 * Time is unix seconds. A chart's bucket i holds values[i] and starts at
 * t0 + i·step; on the x axis it is a slot of the width / n, and a line's
 * point sits in the middle of its slot, so lines, areas and bars line up.
 */

export const UNITS = ['bytes', 'percent', 'cores', 'count', 'ms', 'per-s', 'per-min', 'per-h', 'bytes-per-s'];

const RATE = { 'per-s': 1, 'per-min': 60, 'per-h': 3600 };
const RATE_WORD = { 'per-s': '/s', 'per-min': '/min', 'per-h': '/h' };

const finite = (v) => typeof v === 'number' && Number.isFinite(v);

// a magnitude as text: at most three figures (2 decimals under 1, 1 under
// 10, none from 10), trailing zeros dropped; never "0" for what isn't zero
function mant(a) {
  if (a === 0) return '0';
  if (a < 0.001) return '<0.001';
  const d = a < 0.1 ? 3 : a < 1 ? 2 : a < 10 ? 1 : 0;
  const s = a.toFixed(d);
  return d ? s.replace(/\.?0+$/, '') : s;
}

// what a mant() reads as ("<0.001" is no number, and less than any tier)
const size = (s) => (s.startsWith('<') ? 0 : parseFloat(s));

// v in tiers of `base` (1000 or 1024) with their suffixes; a value that
// rounds up to the next tier is written in it ("1 KB", never "1024 B")
function tiered(v, base, suffixes) {
  const neg = v < 0;
  let a = Math.abs(v), i = 0;
  while (a >= base && i < suffixes.length - 1) { a /= base; i++; }
  let s = mant(a);
  if (size(s) >= base && i < suffixes.length - 1) { a /= base; i++; s = mant(a); }
  return `${neg && s !== '0' ? '-' : ''}${s}${suffixes[i]}`;
}

const BYTES = [' B', ' KB', ' MB', ' GB', ' TB', ' PB'];
const COUNT = ['', 'k', 'M', 'G', 'T'];
const bytesText = (v) => tiered(v, 1024, BYTES);
const countText = (v) => tiered(v, 1000, COUNT);

function msText(v) {
  const a = Math.abs(v);
  // the tier is chosen after rounding: 999.6 ms is "1 s"
  if (size(mant(a)) < 1000) return `${v < 0 && a ? '-' : ''}${mant(a)} ms`;
  const s = a / 1000;
  if (size(mant(s)) < 60) return `${v < 0 ? '-' : ''}${mant(s)} s`;
  // 59.6 s is "1 min", 59.6 min "1 h": the rounding moved it up a tier
  const m = Math.max(1, s / 60);
  if (size(mant(m)) < 60) return `${v < 0 ? '-' : ''}${mant(m)} min`;
  return `${v < 0 ? '-' : ''}${countText(Math.max(1, m / 60))} h`;
}

/**
 * formatValue(unit, v) → the value as a person reads it: `bytes` "1.5 GB"
 * (1024s), `percent` "42%" (v is the percentage), `cores` "0.25 cores"
 * (1 = one core), `count` "1.2k", `ms` "12 ms" / "1.5 s" / "2 min",
 * `per-s` / `per-min` / `per-h` "12/s", `bytes-per-s` "3.4 MB/s"; an unknown
 * unit is a count. No value (null, NaN, ±Infinity) is "—".
 */
export function formatValue(unit, v) {
  if (!finite(v)) return '—';
  switch (unit) {
    case 'bytes': return bytesText(v);
    case 'bytes-per-s': return `${bytesText(v)}/s`;
    case 'percent': return `${countText(v)}%`;
    case 'cores': { const s = mant(Math.abs(v)); return `${v < 0 && s !== '0' ? '-' : ''}${s} ${s === '1' ? 'core' : 'cores'}`; }
    case 'ms': return msText(v);
    case 'per-s': case 'per-min': case 'per-h': return `${countText(v)}${RATE_WORD[unit]}`;
    default: return countText(v);
  }
}

/**
 * nearestTenUnit(avgPerSecond) → 'per-s' | 'per-min' | 'per-h': the rate
 * unit whose average is nearest 10, compared on a log scale (1/s and 100/s
 * are as far from 10/s); a tie goes to the finer unit. No rate (0, a
 * negative, not a number) is 'per-s'.
 */
export function nearestTenUnit(avgPerSecond) {
  const a = Number(avgPerSecond);
  if (!(a > 0) || !Number.isFinite(a)) return 'per-s';
  let best = 'per-s', far = Infinity;
  for (const u of ['per-s', 'per-min', 'per-h']) {
    const d = Math.abs(Math.log10(a * RATE[u]) - 1);
    if (d < far - 1e-9) { best = u; far = d; }
  }
  return best;
}

/**
 * rescale(values, step, unit) → bucket counts as that rate: a bucket of
 * `step` seconds that counted c is c / step per second, c·60 / step per
 * minute, c·3600 / step per hour. A null stays null; a unit that is no
 * rate leaves the counts as they are (a copy).
 */
export function rescale(values, step, unit) {
  const src = Array.isArray(values) ? values : [];
  const k = RATE[unit];
  if (!k || !(step > 0)) return src.slice();
  return src.map((v) => (finite(v) ? (v * k) / step : null));
}

// ---- the y scale ----------------------------------------------------------

const NICE = [1, 1.5, 2, 3, 4, 5, 6, 8, 10];

// niceTop(max, unit) → the top of the y scale: the first nice number at or
// above max (1, 1.5, 2, 3, 4, 5, 6, 8 a power of ten, of the unit's tier for
// bytes, so its half is a round number too); 1 when there is nothing above 0
export function niceTop(max, unit) {
  if (!(max > 0) || !Number.isFinite(max)) return 1;
  const bytes = unit === 'bytes' || unit === 'bytes-per-s';
  let tier = 1;
  if (bytes) while (max / tier >= 1024) tier *= 1024;
  const m = max / tier;
  const p = 10 ** Math.floor(Math.log10(m));
  for (const n of NICE) {
    const top = n * p;
    if (top >= m * (1 - 1e-12)) return top * tier;
  }
  return 10 * p * tier;
}

// yTicks(top, unit, height) → the values of the gridlines, bottom first:
// 0, the half and the top (two when the plot is under 72 px, or when a count's
// half would be a fraction)
export function yTicks(top, unit, height) {
  const half = top / 2;
  if (height < 72 || (unit === 'count' && !Number.isInteger(half))) return [0, top];
  return [0, half, top];
}

/**
 * domainOf(stacks, ceiling) → {top, max, ceilingOn}: the largest value drawn
 * (the stacked tops included), and the top of the scale. A ceiling shares
 * the scale when it is no more than four times the largest value (or nothing
 * is above 0): further up it would flatten what is drawn, and is said, not
 * drawn.
 */
export function domainOf(stacks, unit, ceiling) {
  let max = 0;
  for (const s of stacks) for (const v of s.hi) if (finite(v) && v > max) max = v;
  const c = ceiling && finite(ceiling.value) && ceiling.value > 0 ? ceiling.value : 0;
  const ceilingOn = c > 0 && (max === 0 || c <= 4 * max);
  const top = niceTop(ceilingOn ? Math.max(max, c) : max, unit);
  return { top, max, ceilingOn };
}

// ---- stacking --------------------------------------------------------------

/**
 * stackValues(series, n) → for each series {lo, hi}: where its marks start
 * and end at each bucket. A series without `stack` starts at 0; series that
 * name the same `stack` sit on one another in the order given. A missing
 * value is null in hi (a gap: nothing drawn there) and adds nothing to the
 * stack under the next series.
 */
export function stackValues(series, n) {
  const acc = new Map();
  return series.map((s) => {
    const vals = Array.isArray(s.values) ? s.values : [];
    const lo = new Array(n), hi = new Array(n);
    const base = s.stack ? (acc.get(s.stack) || (acc.set(s.stack, new Array(n).fill(0)), acc.get(s.stack))) : null;
    for (let i = 0; i < n; i++) {
      const v = vals[i];
      const b = base ? base[i] : 0;
      lo[i] = b;
      hi[i] = finite(v) ? b + v : null;
      if (base && finite(v)) base[i] = b + v;
    }
    return { lo, hi };
  });
}

// ---- time ------------------------------------------------------------------

/** bucketAt(t0, step, n, t) → the bucket that holds time t, -1 for none. */
export function bucketAt(t0, step, n, t) {
  if (!finite(t) || !finite(t0) || !(step > 0) || !(n > 0)) return -1;
  const i = Math.floor((t - t0) / step);
  return i >= 0 && i < n ? i : -1;
}

const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const p2 = (n) => String(n).padStart(2, '0');
const dateOf = (t) => new Date(t * 1000);
/** hm(t) "14:05", hms(t) "14:05:10", dm(t) "3 Dec" — local time. */
export const hm = (t) => { const d = dateOf(t); return `${p2(d.getHours())}:${p2(d.getMinutes())}`; };
export const hms = (t) => `${hm(t)}:${p2(dateOf(t).getSeconds())}`;
export const dm = (t) => { const d = dateOf(t); return `${d.getDate()} ${MON[d.getMonth()]}`; };
const offsetOf = (t) => -dateOf(t).getTimezoneOffset() * 60; // seconds east of UTC, at t

/**
 * formatTime(t, step, withDay) — a time (unix seconds) on the charts' clock,
 * the one of their axis and tooltip: "14:05:10" where a chart's buckets are
 * under a minute, "14:05" from a minute up; `withDay` puts the day first,
 * "3 Dec, 14:05". No time is "—". For words beside a chart that name a time
 * of it (a peak, "since …"), so a page has one clock.
 */
export function formatTime(t, step = 1, withDay = false) {
  if (!finite(t)) return '—';
  const c = step < 60 ? hms(t) : hm(t);
  return withDay ? `${dm(t)}, ${c}` : c;
}

// crossesDay(t0, span) — the range holds a local midnight
export const crossesDay = (t0, span) => {
  const a = dateOf(t0), b = dateOf(t0 + span);
  return a.getFullYear() !== b.getFullYear() || a.getMonth() !== b.getMonth() || a.getDate() !== b.getDate();
};

/**
 * bucketWords(t, step, withDay) — a bucket's time in the tooltip: "14:05:10"
 * for buckets under a minute; "14:05–14:10" for longer ones (what it covers);
 * "3 Dec, 14:00–16:00" from an hour up, or when the range crosses a day.
 */
export function bucketWords(t, step, withDay) {
  if (step < 60) return withDay ? `${dm(t)}, ${hms(t)}` : hms(t);
  const span = `${hm(t)}–${hm(t + step)}`;
  return withDay || step >= 3600 ? `${dm(t)}, ${span}` : span;
}

const IVALS = [10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200,
  86400, 172800, 345600, 604800, 1209600];
const CH = 8;    // a figure of the axis' type, px (14px Atkinson, tabular)
const GAP = 24;  // the least air between two labels, px

/**
 * timeTicks(t0, step, n, width) → the time axis' labels, [{t, x, text,
 * align}]: HH:MM over a range of up to two days (HH:MM:SS where the labels
 * come closer than a minute; a label on a local midnight is its day,
 * "21 Dec"), the day and month over a longer one ("3 Dec"); at local round
 * times (every 15 min, every hour, every day…), as many as fit `width` px
 * with room between them. `align` keeps the first and last inside the box.
 */
export function timeTicks(t0, step, n, width) {
  const span = n * step;
  if (!(span > 0) || !(width > 0) || !finite(t0)) return [];
  const days = span > 2 * 86400;
  let iv = 0, kind = '';
  for (const c of IVALS) {
    if (days && c < 86400) continue;
    const k = days ? 'dm' : c < 60 ? 'hms' : 'hm';
    const chars = k === 'hms' ? 8 : 6;
    if ((c / span) * width >= chars * CH + GAP) { iv = c; kind = k; break; }
  }
  if (!iv) return [];
  const out = [];
  const end = t0 + span;
  // local round times; a week's ticks are Mondays (the epoch was a Thursday)
  const off = offsetOf(t0) - (iv % 604800 === 0 ? 4 * 86400 : 0);
  for (let t = Math.ceil((t0 + off) / iv) * iv - off; t <= end; t += iv) {
    // a day's ticks follow the clock across a change of the offset (DST)
    const tt = iv >= 86400 ? t + (offsetOf(t0) - offsetOf(t)) : t;
    if (tt < t0 || tt > end) continue;
    const x = ((tt - t0) / span) * width;
    const midnight = hm(tt) === '00:00';
    const text = kind === 'dm' ? dm(tt) : kind === 'hms' ? hms(tt) : midnight ? dm(tt) : hm(tt);
    const half = ((kind === 'hms' ? 8 : 6) * CH) / 2;
    out.push({ t: tt, x, text, align: x < half ? 'start' : x > width - half ? 'end' : 'middle' });
  }
  return out;
}

/** spanWords(seconds) — "1 hour", "24 hours", "30 days", "3 minutes". */
export function spanWords(s) {
  const w = (n, one) => `${Math.round(n)} ${one}${Math.round(n) === 1 ? '' : 's'}`;
  if (s >= 2 * 86400) return w(s / 86400, 'day');
  if (s >= 3600) return w(s / 3600, 'hour');
  if (s >= 60) return w(s / 60, 'minute');
  return w(s, 'second');
}

// ---- paths -----------------------------------------------------------------
// One path a series, whatever the bucket count: a run of values between gaps
// is one subpath; a value alone between gaps is drawn across its slot, so it
// shows. Coordinates to a tenth of a pixel.

const f1 = (v) => (Math.round(v * 10) / 10).toString();

/** geometry(width, height, n, top) → {x(i), y(v), slot}: slot centres, values to pixels. */
export function geometry(width, height, n, top) {
  const slot = n > 0 ? width / n : width;
  const h = Math.max(1, height - 2);
  return {
    slot,
    x: (i) => (i + 0.5) * slot,
    y: (v) => height - 1 - (Math.max(0, v) / top) * h,
  };
}

// the runs of non-null values: [[from, to], …], inclusive
export function runsOf(vals) {
  const out = [];
  let a = -1;
  for (let i = 0; i <= vals.length; i++) {
    const on = i < vals.length && vals[i] !== null && vals[i] !== undefined;
    if (on && a < 0) a = i;
    else if (!on && a >= 0) { out.push([a, i - 1]); a = -1; }
  }
  return out;
}

/** linePath(hi, g) — the line through the tops; broken at every gap. */
export function linePath(hi, g) {
  let d = '';
  const half = Math.max(1, g.slot / 2);
  for (const [a, b] of runsOf(hi)) {
    if (a === b) { d += `M${f1(g.x(a) - half)} ${f1(g.y(hi[a]))}H${f1(g.x(a) + half)}`; continue; }
    d += `M${f1(g.x(a))} ${f1(g.y(hi[a]))}`;
    for (let i = a + 1; i <= b; i++) d += `L${f1(g.x(i))} ${f1(g.y(hi[i]))}`;
  }
  return d;
}

/** areaPath(lo, hi, g) — the area between lo and hi; broken at every gap. */
export function areaPath(lo, hi, g) {
  let d = '';
  const half = Math.max(1, g.slot / 2);
  for (const [a, b] of runsOf(hi)) {
    if (a === b) {
      const x0 = f1(g.x(a) - half), x1 = f1(g.x(a) + half);
      d += `M${x0} ${f1(g.y(hi[a]))}H${x1}V${f1(g.y(lo[a]))}H${x0}Z`;
      continue;
    }
    d += `M${f1(g.x(a))} ${f1(g.y(hi[a]))}`;
    for (let i = a + 1; i <= b; i++) d += `L${f1(g.x(i))} ${f1(g.y(hi[i]))}`;
    for (let i = b; i >= a; i--) d += `L${f1(g.x(i))} ${f1(g.y(lo[i]))}`;
    d += 'Z';
  }
  return d;
}

/**
 * barPath(lo, hi, g) — bars from lo to hi. A slot of 4 px or more: a bar a
 * bucket, as wide as its slot (at most 24 px) less a pixel of air. A
 * narrower slot has no room for air, and bars side by side would only alias
 * into stripes: the run is one stepped area instead (a step a bucket), the
 * same shape as the bars it stands for. Either way a mark on another one
 * starts a pixel above it, and a value above its base is at least a pixel
 * high, so 1 request never reads as none.
 */
export function barPath(lo, hi, g) {
  let d = '';
  const bot = (i) => g.y(lo[i]) - (lo[i] > 0 ? 1 : 0);
  const top = (i) => (hi[i] > lo[i] ? Math.min(g.y(hi[i]), bot(i) - 1) : bot(i));
  if (g.slot < 4) {
    const x = (i) => f1(i * g.slot);
    for (const [a, b] of runsOf(hi)) {
      d += `M${x(a)} ${f1(top(a))}H${x(a + 1)}`;
      for (let i = a + 1; i <= b; i++) d += `V${f1(top(i))}H${x(i + 1)}`;
      d += `V${f1(bot(b))}H${x(b)}`;
      for (let i = b - 1; i >= a; i--) d += `V${f1(bot(i))}H${x(i)}`;
      d += 'Z';
    }
    return d;
  }
  const w = Math.min(24, g.slot - 1);
  for (let i = 0; i < hi.length; i++) {
    const v = hi[i];
    if (v === null || v === undefined || !(v > lo[i])) continue;
    const x0 = g.x(i) - w / 2;
    d += `M${f1(x0)} ${f1(top(i))}h${f1(w)}V${f1(bot(i))}h${f1(-w)}Z`;
  }
  return d;
}

/** bandPath(values, g, height) — the shade where a band's value is above 0, slot edge to slot edge. */
export function bandPath(values, g, height) {
  const on = (values || []).map((v) => (finite(v) && v > 0 ? v : null));
  let d = '';
  for (const [a, b] of runsOf(on)) {
    d += `M${f1(a * g.slot)} 0H${f1((b + 1) * g.slot)}V${f1(height)}H${f1(a * g.slot)}Z`;
  }
  return d;
}

// ---- the tooltip ------------------------------------------------------------

const hits = (r, o) => r.left < o.right && o.left < r.right && r.top < o.bottom && o.top < r.bottom;

/**
 * placeTip({x, w, h, bw, bh, top}, labels) → {left, top, hide}: where the
 * tooltip (w × h) goes beside the cursor at x, inside the box (bw × bh),
 * never over a label of the chart (labels: {left, top, right, bottom,
 * below?}, the box's coordinates). Tried in order: right of the line, then
 * left of it, at `top`, then under each label that is `below` (a y value,
 * the ceiling's words), lowest last. Where no place is clear, the first
 * one, and `hide` names the labels it covers (indexes): they step aside
 * while it is there, so none is ever half covered.
 */
export function placeTip({ x, w, h, bw, bh, top }, labels) {
  const sides = [];
  if (x + 12 + w <= bw) sides.push(x + 12);
  if (x - 12 - w >= 0) sides.push(x - 12 - w);
  if (!sides.length) sides.push(Math.max(0, Math.min(bw - w, x + 12)));
  const t0 = Math.max(0, Math.min(bh - h, top));
  const tops = [t0, ...labels.filter((o) => o.below).map((o) => o.bottom + 2).filter((t) => t > t0 && t + h <= bh).sort((p, q) => p - q)];
  for (const t of tops) {
    for (const left of sides) {
      const r = { left, right: left + w, top: t, bottom: t + h };
      if (!labels.some((o) => hits(r, o))) return { left, top: t, hide: [] };
    }
  }
  const r = { left: sides[0], right: sides[0] + w, top: t0, bottom: t0 + h };
  return { left: sides[0], top: t0, hide: labels.map((o, i) => (hits(r, o) ? i : -1)).filter((i) => i >= 0) };
}

/** latestOf(values) → the index of the last value there is, -1 for none. */
export function latestOf(values) {
  for (let i = (values?.length || 0) - 1; i >= 0; i--) if (finite(values[i])) return i;
  return -1;
}
