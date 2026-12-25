/**
 * xb/text-links.js — what in plain text is a link (`links` on `text` and
 * `message`, D419): web addresses with and without their scheme, mail
 * addresses, phone numbers.
 *
 *   textLinks(text) → [{start, end, href}…], in order (UTF-16 units)
 *
 * The app asks the system (NSDataDetector) and keeps of its findings what
 * passes the same checks (XbinRendererModel TextLinks): both answer
 * native/spec/text-link-vectors.json. The rules: a sentence's punctuation and
 * a bracket opened outside are no part of an address; nothing inside an
 * identifier or a path is one; an address without a scheme needs `www.`, a
 * path or an ending that is seldom a file's; a number needs a `+` or to be
 * written in groups — an order number is not a phone.
 */

// Endings an address without a scheme may have, besides after `www.` or
// before a path. Not here: `md`, `py`, `rs`, `sh`, `so`, `cc`, `ps`, `zip`.
export const ENDINGS = 'com org net edu gov int info biz io dev app ai co me tv xyz site online shop store tech cloud blog news eu uk de fr es it nl be at ch li lu ie pt gr cz sk si hr hu ro bg pl lt lv ee fi se no dk is ua us ca mx br ar cl au nz jp cn hk tw kr sg in id th vn il tr za'.split(' ');

const HOST = '(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\\.){1,8}[a-z]{2,24}';
// what an address may go on with: no blank, no quote or angle bracket, no CJK punctuation
const REST = '[^\\s<>"“”„«»\\u3000-\\u303F\\uFF00-\\uFF65]';
// (each kind of candidate; which of them holds is decided below)
const FIND = new RegExp(`(https?://${REST}+)|((?<![a-z0-9._%+-])(?:mailto:)?[a-z0-9._%+-]{1,64}@${HOST})|((?<![a-z0-9.-])${HOST}(?::\\d{1,5})?(?:[/?#]${REST}*)?)|(\\+?\\(?\\d(?:[\\d()\\s./-]*\\d)?)`, 'giu');

// trim(s): an address without what the sentence put after it
export function trim(s) {
  const open = { ')': 0, ']': 0, '}': 0 }; // how many are closed and were never opened
  for (const c of s) { if (c in open) open[c]++; else if ('([{'.includes(c)) open[{ '(': ')', '[': ']', '{': '}' }[c]]--; }
  let e = s.length;
  for (; e > 0; e--) {
    const last = s[e - 1];
    if (/[.,;:!?'’*_~…]/.test(last)) continue;
    if (!(open[last] > 0)) break;
    open[last]--;
  }
  return s.slice(0, e);
}

// A character that makes what is beside it part of something longer.
const JOINS_BEFORE = /[a-z0-9_@/\\.$#&=%+~-]/i;
const JOINS_AFTER = /[a-z0-9_@\\]/i;

// web(s, before, after) → href or '': an address of its own, not a piece of an identifier or a path
export function web(s, before, after) {
  if (/^https?:\/\//i.test(s)) return /^https?:\/\/[^/?#\s]*[^/?#\s.:@]/i.test(s) && !/[a-z0-9_]/i.test(before) ? s : '';
  if (JOINS_BEFORE.test(before) || JOINS_AFTER.test(after) || after === '-') return '';
  const host = /^[^/?#:]+/.exec(s)?.[0].toLowerCase() ?? '';
  const known = ENDINGS.includes(host.slice(host.lastIndexOf('.') + 1));
  return host.startsWith('www.') || known || /^[^/?#]+\/\S/.test(s) ? `http://${s}` : '';
}

export function mail(s, before, after, next) {
  s = s.replace(/^mailto:/i, '');
  if (/[a-z0-9_@/\\=%]/i.test(before) || JOINS_AFTER.test(after) || after === '-' || after === '/') return '';
  if (after === ':' && /\S/.test(next)) return ''; // git@host:path
  return /^[._%+-]|[.]@|[.]{2}/.test(s) ? '' : `mailto:${s}`;
}

// phone(s, before, after) → href or ''
export function phone(s, before, after) {
  const digits = s.replace(/\D/g, ''), abroad = s.startsWith('+');
  if (/[a-z0-9_@/\\.$€£#&=%+:~*-]/i.test(before) || /[a-z0-9_@/\\%€$£:*-]/i.test(after)) return '';
  if (digits.length < (abroad ? 8 : 9) || digits.length > 15) return '';
  if (/[^\d()\s./+-]|\s{2}|\n/.test(s) || s.split('(').length !== s.split(')').length) return '';
  const groups = s.split(/\D+/).filter(Boolean);
  if (!abroad && (groups.length < 2 || groups.length > 5 || !(s[0] === '0' || s[0] === '(' || groups.length > 2))) return '';
  if (/^\d{4}[-./]\d{1,2}[-./]\d{1,2}|^\d{1,2}[-./]\d{1,2}[-./]\d{4}/.test(s)) return ''; // a date
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(s) || /^\d{1,3}(?:[. ]\d{3})+$/.test(s) && !/^0/.test(s)) return ''; // an address of the net, a sum
  if (groups.every((g) => g.length === 4) && groups.length === 4) return ''; // a card
  return `tel:${abroad ? '+' : ''}${(abroad ? s.replace(/\(0\)/, '') : s).replace(/\D/g, '')}`;
}

/** textLinks(text): the links in it, in order. */
export function textLinks(text) {
  const out = [];
  text = String(text ?? '');
  for (const m of text.matchAll(FIND)) {
    const s = m[4] !== undefined ? m[4] : trim(m[0]);
    if (!s) continue;
    const start = m.index, end = start + s.length;
    const before = text[start - 1] ?? '', after = text[end] ?? '';
    const href = m[1] !== undefined ? web(s, before, after) : m[2] !== undefined ? mail(s, before, after, text[end + 1] ?? '')
      : m[3] !== undefined ? web(s, before, after) : phone(s, before, after);
    if (href) out.push({ start, end, href });
  }
  return out;
}
