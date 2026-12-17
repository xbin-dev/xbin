/**
 * trace/link.js — the debugger's deep-link state
 * (/vendor/trace/link.js, D355; kit revision 2). Pure.
 *
 * What a link restores: the view in front, the call, the part, a range of
 * the part's text, and any other ref selected (a finding, a tool call, a
 * compaction). As a string — the part of a host's URL after `#` — it is
 *
 *   view=inspector&call=12&part=<hash>&range=67-117&sel=tool:call_12
 *
 * The kit reads one from `createDebugger({state})` and tells the host the
 * current one through `DbgCtx.onState(state, text)` as it changes; a host
 * that offers Copy link turns a ref into a URL with `DbgCtx.link(ref)`
 * (encodeState({sel: ref}) is what a ref alone looks like).
 */

/** @typedef {{view?: string, call?: number, part?: string, range?: number[], sel?: string}} LinkState */

/** @param {LinkState} s @returns {string} */
export function encodeState(s = {}) {
  const q = [];
  if (s.view) q.push(`view=${encodeURIComponent(s.view)}`);
  if (s.call > 0) q.push(`call=${s.call | 0}`);
  if (s.part && /^[0-9a-f]{64}$/.test(s.part)) q.push(`part=${s.part}`);
  if (Array.isArray(s.range) && s.range.length === 2 && s.range.every((x) => Number.isSafeInteger(x) && x >= 0)) q.push(`range=${s.range[0]}-${s.range[1]}`);
  if (s.sel && !(s.call > 0 && s.sel === `call:${s.call}`) && !(s.part && s.sel === `part:${s.part}`)) q.push(`sel=${encodeURIComponent(s.sel)}`);
  return q.join('&');
}

/** @param {string} text  with or without a leading `#` @returns {LinkState} */
export function decodeState(text = '') {
  const out = {};
  for (const kv of String(text).replace(/^#/, '').split('&')) {
    const i = kv.indexOf('=');
    if (i < 0) continue;
    const k = kv.slice(0, i);
    let v;
    try { v = decodeURIComponent(kv.slice(i + 1)); } catch { continue; }
    if (k === 'view' && /^[\w.-]{1,64}$/.test(v)) out.view = v;
    else if (k === 'call' && /^\d{1,9}$/.test(v) && Number(v) > 0) out.call = Number(v);
    else if (k === 'part' && /^[0-9a-f]{64}$/.test(v)) out.part = v;
    else if (k === 'range' && /^\d{1,9}-\d{1,9}$/.test(v)) { const [a, b] = v.split('-').map(Number); if (b >= a) out.range = [a, b]; }
    else if (k === 'sel' && /^[a-z]+:[^\s]{1,200}$/.test(v)) out.sel = v;
  }
  return out;
}

/** The ref a state selects: `sel`, else the part, else the call. */
export function refOfState(s = {}) {
  if (s.sel) return s.sel;
  if (s.part) return `part:${s.part}`;
  if (s.call > 0) return `call:${s.call}`;
  return null;
}
