/**
 * trace/model/search.js — the calls a search's hits are in, and the
 * index's filters (/vendor/trace/model/search.js, D355; kit revision 2). Pure.
 *
 *   callMask(count, parts)   a part's `spans` are the calls holding it: the hits'
 *                            parts → a Uint8Array, 1 for a call that holds one
 *   filterCalls(calls, f)    a Uint8Array of the calls a filter keeps
 *                            ({purpose, model, run, status, flag})
 *   findText(text, q)        every place q occurs in text, case ignored
 */

/** @param {number} count  calls  @param {{spans?: number[][]}[]} parts */
export function callMask(count, parts) {
  const m = new Uint8Array(count + 1);
  for (const p of parts) for (const [a, b] of p?.spans || []) for (let n = Math.max(1, a); n <= Math.min(count, b); n++) m[n] = 1;
  return m;
}

/** The calls a filter keeps: every key given must match (a dict column's word, or a flag's name). */
export function filterCalls(calls, f = {}) {
  const m = new Uint8Array(calls.count + 1);
  const keys = ['purpose', 'model', 'run', 'status'].filter((k) => f[k]);
  for (let n = 1; n <= calls.count; n++) {
    let ok = true;
    for (const k of keys) if (calls.str(k, n) !== f[k]) { ok = false; break; }
    if (ok && f.flag && !calls.flag(n, f.flag)) ok = false;
    m[n] = ok ? 1 : 0;
  }
  return m;
}

/** Every place `q` occurs in `text`, case ignored: [[start, end]] in UTF-16 units. */
export function findText(text, q, max = 1000) {
  const out = [];
  if (!q || !text) return out;
  const hay = text.toLowerCase(), needle = q.toLowerCase();
  for (let at = hay.indexOf(needle); at >= 0 && out.length < max; at = hay.indexOf(needle, at + needle.length)) out.push([at, at + needle.length]);
  return out;
}
