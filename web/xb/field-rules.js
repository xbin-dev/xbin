/**
 * xb/field-rules.js — the rules of `field` rev 3 and `tokenfield` (D419) that
 * draw nothing: what a paste of addresses holds, what is long enough to be
 * one, the limit of `max`, a date's bounds, when `focus` asks; and rev 4's:
 * the marks under a calendar's days, what `insert` puts round the caret, the
 * indentation Return keeps in code. The app has them in Swift
 * (XbinRendererModel: TokenText, TextLimit, FieldValue, FocusToken, DayMark,
 * CodeText); native/spec/field-vectors.json holds both.
 */

// ── tokens ──────────────────────────────────────────────────────────────────

const SEP = /[,;\n\r，；、]/;
const ADDRESS = /^[^\s@<>(),;:"\\[\]]+@[^\s@<>(),;:"\\[\]]+\.[^\s@<>(),;:"\\[\]]*[^\s@<>(),;:"\\[\].]$/;
const PHONE = /^[+]?[\d\s().\-–/*#]+$/;

// looksWhole(text, kind): whether what was typed is one already, so leaving
// the field adds it.
export function looksWhole(text, kind) {
  const t = text.trim();
  if (kind === 'email') return entry(t, kind)?.whole === true;
  if (kind === 'tel') return entry(t, kind)?.whole === true;
  return t !== '';
}

const isOne = (t, kind) => (kind === 'email' ? t.length <= 254 && ADDRESS.test(t) : kind === 'tel' ? PHONE.test(t) && t.replace(/\D/g, '').length >= 3 : t !== '');

function unquote(s) {
  let t = s.trim();
  if (t.length > 1 && t[0] === '"' && t.endsWith('"')) t = t.slice(1, -1).replace(/\\(.)/g, '$1').trim();
  if (t.length > 1 && t[0] === "'" && t.endsWith("'")) t = t.slice(1, -1).trim(); // (Outlook's)
  return t;
}

// entry('Ada <ada@x.org>', 'email') → {text: 'ada@x.org', name: 'Ada', whole: true}
function entry(piece, kind) {
  const t = piece.trim();
  if (!t) return null;
  if (kind === 'email' || kind === 'tel') {
    const at = t.lastIndexOf('<');
    if (at >= 0) {
      const inside = t.slice(at + 1).replace(/>.*$/s, '').trim().replace(/^(mailto|tel):/i, '');
      if (inside) {
        const name = unquote(t.slice(0, at));
        return { text: inside, ...(name && name !== inside ? { name } : {}), whole: isOne(inside, kind) };
      }
    }
    const bare = t.replace(/^(mailto|tel):/i, '');
    return { text: bare, whole: isOne(bare, kind) };
  }
  return { text: t, whole: true };
}

// pieces('"Love, Ada" <a@x.org>, b') → the text cut at commas, semicolons and
// line ends — not within quotes or <…> of a letter's addresses.
function pieces(text, kind) {
  // a lone " (5" pipes) quotes nothing
  const quotes = kind === 'email' && (text.replace(/\\./gs, '').split('"').length - 1) % 2 === 0;
  const out = [];
  let from = 0, quoted = false, angle = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) { if (c === '\\') i++; else if (c === '"') quoted = false; continue; }
    if (quotes && c === '"') quoted = true;
    else if (kind === 'email' && c === '<') angle = text.indexOf('>', i) > 0;
    else if (c === '>') angle = false;
    else if (SEP.test(c) && !(angle && c !== '\n' && c !== '\r')) { out.push(text.slice(from, i)); from = i + 1; angle = false; }
  }
  return { done: out, rest: text.slice(from) };
}

const strip = (e) => { const { whole, ...rest } = e; return rest; };

/**
 * typed(text, kind): what is in the field after a change, by typing — each
 * piece ended by a comma, a semicolon or a line end becomes one `add`; the
 * rest stays. A quote still open waits for its end.
 */
export function typed(text, kind) {
  if (!SEP.test(text)) return { add: [], rest: text };
  if (kind === 'email' && (text.replace(/\\./gs, '').split('"').length - 1) % 2 === 1 && !/[\n\r]/.test(text)) return { add: [], rest: text };
  const { done, rest } = pieces(text, kind);
  return { add: done.map((x) => entry(x, kind)).filter(Boolean).map(strip), rest: rest.replace(/^\s+/, '') };
}

/** ended(text, kind): the typed text as one `add` (return), or null. */
export function ended(text, kind) {
  const e = entry(text, kind);
  return e && strip(e);
}

/**
 * pasted(text, kind): one `add` for each thing in a paste; `rest` is a last
 * piece that isn't whole yet. null: nothing to take apart, an ordinary paste.
 */
export function pasted(text, kind) {
  let { done, rest } = pieces(text, kind);
  if (kind === 'email') { // "a@x.org b@y.org": addresses with only spaces between
    const words = (s) => { const w = s.trim().split(/\s+/); return w.length > 1 && w.every((x) => ADDRESS.test(x)) ? w : [s]; };
    done = done.flatMap(words);
    const last = words(rest);
    rest = last.pop();
    done.push(...last);
  }
  const add = done.map((x) => entry(x, kind)).filter(Boolean);
  const last = entry(rest, kind);
  if (!add.length && (!last || !last.whole || (kind !== 'email' && kind !== 'tel'))) return null;
  if (last?.whole) { add.push(last); rest = ''; }
  return { add: add.map(strip), rest: rest.trim() };
}

// ── the limit (`max`) ───────────────────────────────────────────────────────

const seg = new Intl.Segmenter(undefined, { granularity: 'grapheme' });
const chars = (s) => Array.from(seg.segment(s), (x) => x.segment);
/** count(text): characters as a person counts them (an emoji is one). */
export const count = (text) => chars(text).length;

/**
 * fit(before, after, max): `after` (the text now) with what was put into
 * `before` cut so that at most `max` characters stay: {text, caret, cut}.
 * A text that was over the limit already (the tile's) may only get shorter.
 */
export function fit(before, after, max) {
  const b = chars(after);
  if (!(max > 0) || b.length <= max) return { text: after, caret: null, cut: false };
  const a = chars(before);
  let p = 0, q = 0;
  while (p < a.length && p < b.length && a[p] === b[p]) p++;
  while (q < a.length - p && q < b.length - p && a[a.length - 1 - q] === b[b.length - 1 - q]) q++;
  const allow = max - p - q;
  if (allow < 0) return b.length <= a.length ? { text: after, caret: null, cut: false } : { text: before, caret: b.slice(0, p).join('').length, cut: true };
  const head = b.slice(0, p + allow).join('');
  return { text: head + b.slice(b.length - q).join(''), caret: head.length, cut: true };
}

/** counter(text, max) → {n, max, full} from four fifths of it on, else null. */
export function counter(text, max) {
  if (!(max > 0)) return null;
  const n = count(text);
  return n * 5 >= max * 4 ? { n, max, full: n >= max } : null;
}

// ── dates and colours ───────────────────────────────────────────────────────

const DAY = /^(\d{4})-(\d{2})-(\d{2})$/;
const TIME = /^(\d{2}):(\d{2})(?::\d{2}(?:\.\d+)?)?$/;
/** moment(value, kind): the value in its plain form (`2026-12-25`, `14:30`, `2026-12-25T14:30`), or '' when it is none. */
export function moment(value, kind) {
  const v = String(value ?? '').trim();
  const [d, t] = kind === 'time' ? ['', v] : kind === 'date' ? [v, ''] : v.split(/[T ]/);
  if (kind !== 'time') {
    const m = DAY.exec(d || '');
    const days = m ? new Date(Date.UTC(Number(m[1]), Number(m[2]), 0)).getUTCDate() : 0;
    if (!m || m[2] < '01' || m[2] > '12' || m[3] < '01' || Number(m[3]) > days) return '';
    if (kind === 'date') return d;
  }
  const m = TIME.exec(t || '');
  if (!m || m[1] > '23' || m[2] > '59') return '';
  return kind === 'time' ? `${m[1]}:${m[2]}` : `${d}T${m[1]}:${m[2]}`;
}

/** within(value, from, to, kind): the value inside its bounds (bounds that aren't moments, or stand the wrong way round, bind nothing). */
export function within(value, from, to, kind) {
  let lo = moment(from, kind), hi = moment(to, kind);
  if (lo && hi && lo > hi) lo = hi = '';
  return lo && value < lo ? lo : hi && value > hi ? hi : value;
}

/**
 * dayMarks(days) → Map(day → {dots, words}): one to three tones for the dots
 * under each day of a calendar, and what is read out after it. A day named
 * twice has both; one that is no day, or with a count below one, has none.
 */
export function dayMarks(days) {
  const out = new Map();
  for (const d of Array.isArray(days) ? days : []) {
    const day = moment(d?.day, 'date'), n = typeof d?.count === 'number' ? Math.floor(d.count) : 1;
    if (!day || !(n >= 1)) continue;
    const had = out.get(day) ?? { dots: [], count: 0, said: [] };
    had.dots.push(...Array.from({ length: Math.min(n, 3 - had.dots.length) }, () => (TONES.includes(d.tone) ? d.tone : 'accent')));
    if (d.label) had.said.push(String(d.label)); else had.count += n;
    out.set(day, had);
  }
  for (const [day, { dots, count, said }] of out) out.set(day, { dots, words: [...said, ...(count ? [String(count)] : [])].join(', ') });
  return out;
}
const TONES = ['muted', 'accent', 'ok', 'warn', 'danger'];

const monthOf = (v) => (moment(`${v ?? ''}-01`, 'date') ? String(v) : '');

/**
 * monthShown(seen, {month, day, first}) → {month, turned, seen}: the month a
 * calendar shows — the one asked for (`month`: the tile's, or where the
 * person turned to), else it stays, but a `day` (the value) that has changed
 * to one in another month turns it there: `turned`, and the tile is to hear.
 * `first`: a day of the month to begin with when there is neither. `seen` is
 * what the last answer gave.
 */
export function monthShown(seen, { month, day, first }) {
  const asked = monthOf(month), of = (day || first).slice(0, 7);
  const next = !seen ? asked || of : asked && asked !== seen.asked ? asked : day && day !== seen.day ? of : seen.month;
  return { month: next, turned: !!seen && next !== seen.month && next !== asked, seen: { asked, day, month: next } };
}

/** colour('#1F3DFF') → '#1f3dff'; '#abc' → '#aabbcc'; '' when it is none. */
export function colour(v) {
  const t = String(v ?? '').trim().toLowerCase();
  if (/^#[0-9a-f]{6}$/.test(t)) return t;
  return /^#[0-9a-f]{3}$/.test(t) ? `#${[...t.slice(1)].map((c) => c + c).join('')}` : '';
}

// ── code (`mono`), and what is put in at the caret ─────────────────────────

/** inserted(text, [a, b], put, after) → {text, sel}: `put` in place of what is selected — with an `after`, before it and `after` behind it. */
export function inserted(text, [a, b], put, after = '') {
  const kept = after ? text.slice(a, b) : '';
  return { text: text.slice(0, a) + put + kept + after + text.slice(b), sel: [a + put.length, a + put.length + kept.length] };
}

/** indented(text, [a, b]) → {text, sel}: Return in code: the next line starts where this one does. Null: an ordinary line break. */
export function indented(text, [a, b]) {
  const lead = /^[ \t]*/.exec(text.slice(text.lastIndexOf('\n', a - 1) + 1, a))[0];
  return lead && a > 0 ? inserted(text, [a, b], `\n${lead}`) : null;
}

// ── asked once ──────────────────────────────────────────────────────────────

/**
 * asks(seen, token): whether a prop like `focus` asks now — a token that
 * isn't the one seen last; '' or none asks nothing (but the same one after
 * it does again). Returns {ask, seen}.
 */
export function asks(seen, token) {
  const t = token == null ? '' : String(token);
  return { ask: t !== '' && t !== (seen ?? ''), seen: t };
}
