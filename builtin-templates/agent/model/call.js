// model/call.js — one tool call in full, taken apart for a screen a phone can
// read: what was asked (short values as facts, a command, a file's text, an
// edit as a diff, nested values as a tree) and what came back (an HTTP answer's
// status and its JSON as a tree, a command's output without its footer, a
// coding agent's record). Pure: no DOM, no calls.
//
//   callOf(b)            {name, state: {text, tone, live}, at (ms, 0), asked: [part], got: [part], copy: {asked, got}}
//     part = {kind: 'kv', rows: [{label, value}]} (short ones) | {kind: 'lines', rows} (a line or two each) | {kind: 'text', title?, text, code} | {kind: 'diff', files, patch, note?}
//          | {kind: 'json', title?, value} | {kind: 'words', text, tone?}
//   jsonRows(value, {turned, limits})   the rows of a tree of it: [{id, level, name, text?, words?, n?, open?, more?, long?}]
//   cut(text, n)         {text, left}: its start, ended at a line, and how much is left
import { parseArgs } from './tool-heads.js';
import { commandOf, isAcp, joinPatches, outputTail, placesOf, resultText } from './harness-heads.js';
import { patchOf } from './patch.js';

const SHORT = 30, LINE = 160; // characters: beside its label on a phone; under it
const isObj = (v) => v !== null && typeof v === 'object';
const words = (v) => (typeof v === 'string' ? v : v === null ? 'none' : typeof v === 'boolean' ? (v ? 'yes' : 'no') : String(v));
/** plainName(k): an argument's name as a label: "old_string" → "Old string", "timeout_s" → "Timeout (s)". */
export const plainName = (k) => { const s = String(k).replace(/_(s|ms)$/, ' ($1)').replace(/[_-]+/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase().trim(); return s ? s[0].toUpperCase() + s.slice(1) : String(k); };

// What an argument that is a long text holds, by its name: set as text or as code.
const PROSE = /^(task|goal|text|question|prompt|instructions|message|body|summary|description|note)$/i;

const STATES = { running: ['Working', 'accent', true], writing: ['Being written', 'accent', true], waiting: ['Waiting', 'muted', true], approval: ['Needs your approval', 'warn', false],
  error: ['Failed', 'danger', false], stopped: ['Stopped', 'warn', false], done: ['Done', 'ok', false] };
const TONE = { ok: 'ok', bad: 'danger', warn: 'warn', run: 'accent' };

/** parse(text): the JSON a text is, or undefined. Only an object or a list. */
export function parse(text) {
  const s = String(text ?? '').trim();
  if (!/^[[{]/.test(s) || !/[\]}]$/.test(s)) return undefined;
  try { const v = JSON.parse(s); return isObj(v) ? v : undefined; } catch { return undefined; }
}

const EDITS = [['old_string', 'new_string'], ['oldText', 'newText'], ['old_str', 'new_str']];
// an edit's two texts as a diff, when a call's arguments hold one
function editOf(a) {
  const pair = EDITS.find(([x, y]) => typeof a[x] === 'string' && typeof a[y] === 'string');
  if (!pair) return null;
  const path = String(a.path || a.file_path || a.name || 'text'), { patch, add, del } = patchOf(a[pair[0]], a[pair[1]]);
  return patch ? { part: { kind: 'diff', files: [{ path, status: 'modified', add, del }], patch }, used: new Set([...pair, 'path', 'file_path']) } : null;
}

// partsOf(args): what was asked: the diff or the command first, then the short values, then each long one
function partsOf(name, a) {
  const out = [], used = new Set(['summary']);
  const edit = editOf(a);
  if (edit) { out.push(edit.part); for (const k of edit.used) used.add(k); }
  if (typeof a.command === 'string' && !used.has('command')) { out.push({ kind: 'text', text: a.command, code: true }); used.add('command'); }
  const facts = [], lines = [], long = [];
  for (const [k, v] of Object.entries(a)) {
    if (used.has(k) || v === undefined || v === '') continue;
    if (isObj(v) && !(Array.isArray(v) && v.length && v.every((x) => !isObj(x)) && v.join(', ').length <= LINE)) long.push({ kind: 'json', title: plainName(k), value: v });
    else {
      const s = isObj(v) ? v.map(words).join(', ') : words(v);
      if (s.length <= LINE && !s.includes('\n')) (s.length <= SHORT ? facts : lines).push({ label: plainName(k), value: s });
      else { const j = parse(s); long.push(j === undefined ? { kind: 'text', title: plainName(k), text: s, code: !PROSE.test(k) } : { kind: 'json', title: plainName(k), value: j }); }
    }
  }
  if (facts.length) out.push({ kind: 'kv', rows: facts });
  if (lines.length) out.push({ kind: 'lines', rows: lines });
  return [...out, ...long];
}

const FOOTER = /\n?\[(exit -?\d+|still running|job \d+ stopped|interrupted by the owner|cancelled|stopped)[^\n]*\]\s*$/;
const HTTP = /^HTTP (\d{3})([^\n]*)\n?/;

// what a plain call's result is
function gotOf(b) {
  const text = String(b.result || '');
  if (!text || b.state === 'running' || b.state === 'writing') return { parts: [], says: null };
  let body = text, says = b.outcome ? { text: b.outcome.text, tone: TONE[b.outcome.tone] || '' } : null;
  const http = HTTP.exec(body);
  if (http) { const n = +http[1]; says = { text: `HTTP ${n}${http[2]}`.trim(), tone: n < 300 ? 'ok' : n < 400 ? '' : 'danger' }; body = body.slice(http[0].length); }
  if (b.outcome) body = body.replace(FOOTER, '');
  if (b.state === 'error') body = body.replace(/^error:\s*/, '');
  const j = parse(body);
  if (j !== undefined) return { parts: [{ kind: 'json', value: j, text: body }], says };
  if (/^--- .*\n\+\+\+ /m.test(body.slice(0, 2000)) && /^@@ /m.test(body)) return { parts: [{ kind: 'diff', files: [], patch: body.slice(body.search(/^--- /m)) }], says };
  return { parts: body.trim() ? [{ kind: 'text', text: body.replace(/\s+$/, ''), code: true }] : [], says };
}

// a coding agent's call (its record: model/harness-heads.js)
function acpCall(b, a) {
  const acp = b.acp || {}, asked = [], got = [];
  const cmd = commandOf(a) || '';
  if (cmd) asked.push({ kind: 'text', text: cmd, code: true });
  const { patch, files } = joinPatches(acp, Infinity);
  if (files.length) got.push({ kind: 'diff', files: files.map(({ path, status, add, del }) => ({ path, status, add, del })), patch });
  const places = placesOf(acp);
  const rest = Object.fromEntries(Object.entries(a).filter(([k]) => k !== 'command' && !(files.length && /^(old|new)_?(string|text|str)$/i.test(k)) && !(files.length && k === 'content')));
  if (!files.length || Object.keys(rest).length) asked.push(...partsOf(b.name, rest).filter((p) => !(cmd && p.kind === 'text' && p.text === cmd)));
  if (places.length && !asked.some((p) => p.rows && p.rows.some((r) => places.includes(r.value)))) asked.push({ kind: 'lines', rows: places.slice(0, 20).map((p) => ({ label: 'File', value: p })) });
  if (typeof acp.output === 'string') {
    const o = outputTail(acp, Infinity);
    if (o.text) got.push({ kind: 'text', text: o.text, code: true });
    if (o.dropped) got.push({ kind: 'words', text: 'Its start was not kept: the last 64 KB are' });
  } else {
    const t = resultText(b), j = parse(t);
    if (j !== undefined) got.push({ kind: 'json', value: j, text: t }); else if (t) got.push({ kind: 'text', text: t, code: true });
  }
  const code = acp.exitCode;
  return { asked, got, says: code != null ? { text: `exit ${code}`, tone: Number(code) === 0 ? 'ok' : 'danger' } : b.outcome ? { text: b.outcome.text, tone: TONE[b.outcome.tone] || '' } : null };
}

const memo = new WeakMap(); // a block (the fold hands the same one back until it changes) → its call
/** callOf(b): one call's block (model/fold.js), taken apart. */
export function callOf(b) {
  const had = memo.get(b);
  if (had) return had;
  const a = parseArgs(b.args), [text, tone, live] = STATES[b.state] || STATES.done;
  const x = b.acp || isAcp(b.name) ? acpCall(b, a) : { asked: partsOf(b.name, a), ...(({ parts, says }) => ({ got: parts, says }))(gotOf(b)) };
  const saidGot = x.got.map((p) => (p.kind === 'json' ? p.text || JSON.stringify(p.value, null, 2) : p.patch || p.text || '')).filter(Boolean).join('\n\n');
  // (a call that ran and ended badly — exit 1, HTTP 500 — is no ✓)
  const bad = b.state === 'done' && x.says && x.says.tone === 'danger';
  const out = { name: b.name + (b.acp && b.acp.tool ? ` (${b.acp.tool})` : ''), at: (b.created || 0) * 1000, state: { text, tone: bad ? 'danger' : tone, live }, says: x.says && x.says.text !== text ? x.says : null,
    asked: x.asked, got: x.got, copy: { asked: b.args && b.args !== '{}' ? b.args : '', got: saidGot } };
  memo.set(b, out);
  return out;
}

// --- a value as a tree ----------------------------------------------------------------------

/** How many of a list's or an object's entries show before "more". */
export const ENTRIES = 50;
const LONG = 160;
const nameOfItem = (v) => { if (!isObj(v) || Array.isArray(v)) return ''; const k = ['title', 'name', 'label', 'path', 'subject', 'summary', 'id', 'key', 'url'].find((x) => typeof v[x] === 'string' || typeof v[x] === 'number'); return k ? String(v[k]) : ''; };
const holds = (v) => (Array.isArray(v) ? `${v.length} ${v.length === 1 ? 'item' : 'items'}` : `${Object.keys(v).length} ${Object.keys(v).length === 1 ? 'field' : 'fields'}`);
const sizeOf = (v, max) => { let n = 0; const go = (x) => { if (n > max || !isObj(x)) { n++; return; } n++; for (const y of Object.values(x)) { go(y); if (n > max) return; } }; go(v); return n; };

/**
 * jsonRows(value, {turned: Set, limits: Map}): the tree of a value, row by
 * row. What is small starts open, the rest shut; `turned` are the ids the
 * reader pressed; `limits` how many entries of one show (ENTRIES).
 */
export function jsonRows(value, { turned = new Set(), limits = new Map(), max = 2000 } = {}) {
  const rows = [], small = sizeOf(value, 40) <= 40;
  const walk = (v, id, level) => {
    const list = Array.isArray(v), all = list ? v.map((x, i) => [String(i), x]) : Object.entries(v), n = limits.get(id) || ENTRIES;
    for (const [k, x] of all.slice(0, n)) {
      if (rows.length >= max) return;
      const at = `${id}/${k}`, name = list ? String(+k + 1) : k, lv = Math.min(level, 8);
      if (isObj(x)) {
        const empty = !Object.keys(x).length, open = !empty && (small || (level < 1 && all.length <= 3 && sizeOf(x, 12) <= 12)) !== turned.has(at);
        rows.push({ id: at, level: lv, name, ...(empty ? { text: Array.isArray(x) ? 'none' : 'empty' } : { open, n: holds(x), words: open ? '' : nameOfItem(x) }) });
        if (open) walk(x, at, level + 1);
      } else {
        const s = typeof x === 'string' ? x : String(x), long = s.length > 28 || s.includes('\n');
        rows.push({ id: at, level: lv, name, ...(long ? { words: !turned.has(at) && s.length > LONG ? `${s.slice(0, LONG)}…` : s, long: s.length > LONG } : { text: s === '' ? 'empty' : s }) });
      }
    }
    if (all.length > n && rows.length < max) rows.push({ id: `${id}/…`, level: Math.min(level, 8), name: '', more: { of: id, n: n * 4, left: all.length - n } });
  };
  walk(value, '', 0);
  return rows;
}

/** cut(text, n): the start of a long text, ended at a line where one is near: {text, left}. */
export function cut(text, n) {
  const s = String(text ?? '');
  if (s.length <= n * 1.1) return { text: s, left: 0 };
  const at = s.lastIndexOf('\n', n), end = at > n * 0.8 ? at : n;
  return { text: s.slice(0, end), left: s.length - end };
}
