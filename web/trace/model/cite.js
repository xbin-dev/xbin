/**
 * trace/model/cite.js — the citation check (/vendor/trace/model/cite.js,
 * D356): an analysis's words are shown only where they point at words that
 * were really in front of the model. The host checks every citation; the
 * kit checks again on display. The rules are docs/protocol/trace.md's
 * "Citation checks" (normative: the analyst's Go host implements the same,
 * against sdk/acp/testdata/trace/cites.json):
 *
 *   1. The part's text at [start, end) (UTF-16 units) must equal the quote,
 *      runs of whitespace taken as one space and both ends trimmed.
 *   2. Else the quote is looked for in the part — its words in order, any
 *      run of whitespace between them — and the range moved there when it
 *      occurs exactly once (`fixed`).
 *   3. Else, when it occurs nowhere in the part (or the part is unknown),
 *      in the whole request — every part of it — and the part and range
 *      moved when it occurs exactly once there.
 *   4. Else the citation is rejected, with why; a claim left with no
 *      verified citation is "not supported by the request".
 *
 * A part is read in ranges only (a part of megabytes costs a few reads,
 * never a whole copy). Pure: no DOM, no clock.
 *
 *   const { answer, rejected, repair } = await verifyCites(analysis.answer, partReader(source), { request: hashes });
 *   repair.text   → what the analyst gets for its one repair round
 */
import { LIMITS } from './shapes.js';

/**
 * Whitespace, for the check: JavaScript's \s and U+0085 (Go's unicode.IsSpace
 * and U+FEFF) — the same set in every implementation.
 */
export const WS = '\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000\\ufeff';
const WS_RUN = new RegExp(`[${WS}]+`, 'g');
const WS_ONE = new RegExp(`[${WS}]`);
const isWs = (c) => WS_ONE.test(c);

/** A text with each run of whitespace one space, and no space at either end. */
export function normWs(s) {
  const t = String(s ?? '').replace(WS_RUN, ' ');
  return t.replace(/^ /, '').replace(/ $/, '');
}

/** Why a citation is rejected — the words every host uses. */
export const WHY = Object.freeze({
  empty: 'the quote is empty',
  twicePart: 'the quote occurs more than once in the part: give the range of the one you mean',
  twiceRequest: 'the quote occurs more than once in the request: name the part and the range of the one you mean',
  nowhere: 'the quote occurs nowhere in the part or in the request',
  nowherePart: 'the quote occurs nowhere in the part',
});

/**
 * A ranged reader of parts' text over a TraceSource's `parts` read:
 * (hash, offset, limit) → {text, offset, end, units, enc} or null when the
 * source does not hold the part (or it has no text). A range that did not
 * fit an answer is asked for again, smaller.
 * @param {object} source
 */
export function partReader(source) {
  return async (h, offset, limit) => {
    let lim = Math.max(1, Math.min(limit, LIMITS.partRange));
    for (;;) {
      const ans = await source.parts({ hashes: [h], offset, limit: lim });
      const p = ans.parts[0];
      if (!p || p.enc === 'b64') return null;
      if (p.cut || p.text === undefined) { if (lim <= 64) return null; lim = Math.floor(lim / 2); continue; }
      return { text: p.text, offset: p.offset ?? offset, end: p.end ?? offset + p.text.length, units: p.units, enc: p.enc };
    }
  };
}

/** The text of a part at [start, end), read range by range; null when the part is unknown or the range does not hold whole characters. */
async function textAt(read, h, start, end, window) {
  let out = '', at = start;
  while (at < end) {
    const r = await read(h, at, Math.min(window, end - at));
    if (!r) return null;
    if (r.offset !== at) return null; // the range began inside a character
    if (r.end <= at) return null; // past the part's end
    out += r.text;
    at = r.end;
    if (at < end && at >= r.units) return null;
  }
  return out;
}

/**
 * Where the quote's words occur in a part, in order with whitespace between
 * them: every start counted (overlapping ones too), stopping at the second.
 * @returns {Promise<{count: number, first: [number, number]|null}|null>} null: the part is unknown
 */
export async function findQuote(read, h, words, window = LIMITS.partText) {
  const w0 = words[0];
  let buf = '', base = 0, offset = 0, done = false, from = 0, count = 0, first = null;
  /** The end of a match at i, -1 none, -2 needs more text. */
  const matchAt = (i) => {
    let p = i;
    for (let k = 0; k < words.length; k++) {
      const w = words[k];
      if (k > 0) {
        if (p >= buf.length) return done ? -1 : -2;
        if (!isWs(buf[p])) return -1;
        while (p < buf.length && isWs(buf[p])) p++;
        if (p >= buf.length) return done ? -1 : -2;
      }
      const left = buf.length - p;
      if (left < w.length) return !done && buf.slice(p) === w.slice(0, left) ? -2 : -1;
      if (!buf.startsWith(w, p)) return -1;
      p += w.length;
    }
    return p;
  };
  for (;;) {
    if (!done) {
      const r = await read(h, offset, window);
      if (!r) return offset === 0 ? null : { count, first };
      buf += r.text;
      done = r.end >= r.units || r.end <= offset;
      offset = r.end;
    }
    let keep = -1;
    for (let i = buf.indexOf(w0, from); i >= 0; i = buf.indexOf(w0, i + 1)) {
      const e = matchAt(i);
      if (e === -2) { keep = i; break; }
      if (e >= 0) {
        if (++count === 1) first = [base + i, base + e];
        if (count >= 2) return { count, first };
      }
    }
    if (done) return { count, first };
    // keep what a match may still start in: from the first undecided start, else the tail a first word could begin in
    const cut = keep >= 0 ? keep : Math.max(0, buf.length - w0.length + 1);
    buf = buf.slice(cut);
    base += cut;
    from = 0;
  }
}

/**
 * Check one citation. Returns a new cite: `ok`, and `fixed` with the range
 * (and part) moved, or `why` it was rejected.
 * @param {object} cite  {part, start, end, quote, bytes?}
 * @param {function} read  a partReader
 * @param {string[]} request  the request's part hashes, in order ([] none)
 * @param {number} [window]  units per ranged read
 */
export async function checkCite(cite, read, request = [], window = LIMITS.partText) {
  const c = { part: cite.part, start: cite.start, end: cite.end, quote: cite.quote, ...(cite.bytes ? { bytes: cite.bytes } : {}), ok: false };
  const norm = normWs(cite.quote);
  if (!norm) return { ...c, why: WHY.empty };
  const words = norm.split(' ');
  // 1. the range as given
  if (Number.isSafeInteger(cite.start) && Number.isSafeInteger(cite.end) && cite.start >= 0 && cite.end > cite.start) {
    const at = await textAt(read, cite.part, cite.start, cite.end, window);
    if (at !== null && normWs(at) === norm) return { ...c, ok: true };
  }
  const moved = (part, [start, end]) => {
    const x = { part, start, end, quote: cite.quote, ok: true, fixed: true };
    return x; // the bytes of a moved range are not known here: left out
  };
  // 2. the part
  const inPart = await findQuote(read, cite.part, words, window);
  if (inPart && inPart.count === 1) return moved(cite.part, inPart.first);
  if (inPart && inPart.count > 1) return { ...c, why: WHY.twicePart };
  // 3. the whole request
  const others = [...new Set(request)].filter((h) => h && h !== cite.part);
  if (!request.length) return { ...c, why: WHY.nowherePart };
  let hit = null, n = 0;
  for (const h of others) {
    const f = await findQuote(read, h, words, window);
    if (!f || !f.count) continue;
    n += f.count;
    if (n > 1) return { ...c, why: WHY.twiceRequest };
    hit = [h, f.first];
  }
  if (n === 1) return moved(hit[0], hit[1]);
  return { ...c, why: WHY.nowhere };
}

/** Where the cites of an answer, an overview or an analysis are: [path, item] for each item holding `cites`. */
function holders(x) {
  const out = [];
  const add = (list, name) => (Array.isArray(list) ? list : []).forEach((it, i) => { if (it && Array.isArray(it.cites)) out.push([`${name}[${i}]`, it]); });
  const a = x?.answer || (Array.isArray(x?.claims) ? x : null);
  const o = x?.overview || (Array.isArray(x?.decisions) || Array.isArray(x?.problems) ? x : null);
  if (a) add(a.claims, 'claims');
  if (o) { add(o.decisions, 'decisions'); add(o.problems, 'problems'); }
  return out;
}

/**
 * Check every citation of an analysis's output, the contract's way.
 *
 * @param {object} answer  an Answer ({claims}), an Overview ({decisions, problems}) or an Analysis (its `answer` or `overview`)
 * @param {function(string, number, number): Promise<object|null>} readPart  a ranged reader (partReader(source))
 * @param {object} [opts]
 * @param {string[]|function(object, string): (string[]|Promise<string[]>)} [opts.request]
 *   the request the citations are of — its part hashes in order — or, per item (a decision of call 12, a problem of
 *   calls 30–34), a function of the item and its path giving them (default none: the part alone is searched)
 * @param {boolean} [opts.drop]  take rejected citations out of their items (the form an Analysis keeps after its last round)
 * @param {number} [opts.window]  UTF-16 units per ranged read (default LIMITS.partText)
 * @returns {Promise<{answer: object, rejected: object[], repair: {count: number, items: object[], text: string}}>}
 *   `answer` a copy, each cite with `ok` and `fixed` or `why`, each claim's `supported` said again
 */
export async function verifyCites(answer, readPart, opts = {}) {
  const out = structuredClone(answer);
  const rejected = [], items = [];
  const window = opts.window || LIMITS.partText;
  for (const [path, it] of holders(out)) {
    const req = typeof opts.request === 'function' ? (await opts.request(it, path)) || [] : opts.request || [];
    const kept = [];
    for (let i = 0; i < it.cites.length; i++) {
      const c = await checkCite(it.cites[i], readPart, req, window);
      if (c.ok) { kept.push(c); continue; }
      rejected.push(c);
      items.push({ where: `${path}.cites[${i}]`, part: c.part, start: c.start, end: c.end, quote: c.quote, why: c.why });
      if (!opts.drop) kept.push(c);
    }
    it.cites = kept;
    if ('supported' in it || path.startsWith('claims')) it.supported = kept.some((c) => c.ok);
  }
  if (out && typeof out === 'object' && ('rejected' in out || 'rounds' in out)) out.rejected = rejected;
  return { answer: out, rejected, repair: { count: items.length, items, text: repairText(items) } };
}

/** What the analyst reads in its repair round. */
export function repairText(items) {
  if (!items.length) return '';
  const lines = items.map((x) => `- ${x.where}: part ${x.part}, range [${x.start}, ${x.end}), quote ${JSON.stringify(x.quote)}: ${x.why}.`);
  return `${items.length === 1 ? 'One citation' : `${items.length} citations`} could not be verified against the request. ` +
    'For each, quote the request\'s words exactly, with the part\'s hash and the range of its text in UTF-16 units — or drop it. ' +
    'A claim left with no verified citation is shown as "not supported by the request"; this is your one round to repair them.\n' + lines.join('\n');
}
