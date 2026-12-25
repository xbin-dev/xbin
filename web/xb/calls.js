/**
 * xb/calls.js — what a tile's code may ask the app to do (D421, D422;
 * native/spec/tree.md §5 `call`): a toast, an undo, a tap of the haptics, a
 * choice, files in the system's viewer, a contact, a scanned code, a calendar
 * entry. The reference: the runtime checks a tile's arguments with it before
 * it sends them, the preview host and the node runner play them with it, and
 * XbinCore's NativeTileCall gives the same answers — the app checks every
 * call itself, whatever sent it (native/spec/action-vectors.json `calls`).
 *
 *   checkCall(what, args, {self, known})  → {ok: normalized args} | {error}
 *
 * Words a person reads are cut to a length and made one line; what a call
 * can't do without, a path that isn't the tile's own, or a thirteenth option
 * is refused with a sentence.
 */
import { assetPath } from '/vendor/xb/tile-resource.js';
import { checkOpen } from '/vendor/xb/actions.js';

// The calls, each a wire feature of its own (tree.md §8): `supports(name)`.
export const CALLS = ['toast', 'undo', 'haptic', 'choose', 'preview', 'contact', 'scan', 'addEvent'];
export const HAPTICS = ['success', 'warning', 'error', 'light', 'medium', 'heavy', 'selection'];
export const OPTIONS_MAX = 12;
export const FILES_MAX = 100;
// How many undos a tile may have waiting: a new one past it drops the oldest.
export const UNDO_MAX = 20;
const TONES = ['muted', 'accent', 'ok', 'warn', 'danger'];

const own = (o, k) => o != null && Object.prototype.hasOwnProperty.call(o, k);
const isObj = (v) => v != null && typeof v === 'object' && !Array.isArray(v);

// line(v, max) → a string as one line of at most max characters: control
// characters, line breaks and what turns the text around become a space.
export function line(v, max) {
  if (typeof v !== 'string' && typeof v !== 'number') return '';
  const s = String(v).replace(/[\u0000-\u001f\u007f-\u009f\u2028-\u202e\u2066-\u2069]+/g, ' ').replace(/ {2,}/g, ' ').trim();
  const c = [...s];
  return c.length > max ? `${c.slice(0, max - 1).join('').trimEnd()}…` : s;
}
// text(v, max) → words that may have line breaks, cut at max characters
function text(v, max) {
  if (typeof v !== 'string') return '';
  const c = [...v.replace(/\r\n?/g, '\n').replace(/[\u0000-\u0009\u000b-\u001f\u007f-\u009f]+/g, ' ').trim()];
  return c.length > max ? `${c.slice(0, max - 1).join('').trimEnd()}…` : c.join('');
}
const put = (o, k, v) => { if (v !== undefined && v !== null && v !== '') o[k] = v; return o; };

function toast(a) {
  const out = { text: line(a.text, 200) };
  if (!out.text) return { error: 'no text' };
  if (typeof a.undo === 'string') put(out, 'undo', a.undo);
  put(out, 'action', line(a.action, 30) || (out.undo ? 'Undo' : ''));
  put(out, 'icon', line(a.icon, 40));
  if (TONES.includes(a.tone)) out.tone = a.tone;
  if (typeof a.seconds === 'number' && Number.isFinite(a.seconds)) out.seconds = Math.min(30, Math.max(2, a.seconds));
  return { ok: out };
}

function undo(a) {
  if (typeof a.id !== 'string' || !a.id || a.id.length > 64) return { error: 'no id' };
  if (a.drop === true) return { ok: { id: a.id, drop: true } };
  const label = line(a.label, 60);
  return label ? { ok: { id: a.id, label } } : { error: 'no label (what is undone: “Archive”)' };
}

function choose(a) {
  if (!Array.isArray(a.options) || !a.options.length) return { error: 'no options' };
  if (a.options.length > OPTIONS_MAX) return { error: `at most ${OPTIONS_MAX} options (got ${a.options.length})` };
  const seen = new Set();
  const options = [];
  for (const o of a.options) {
    if (!isObj(o) || typeof o.id !== 'string' || !o.id || o.id.length > 200) return { error: 'an option is {id, label, icon, role, disabled}, its id a string' };
    if (seen.has(o.id)) return { error: `two options with the id ${JSON.stringify(line(o.id, 40))}` };
    seen.add(o.id);
    const label = line(o.label, 80);
    if (!label) return { error: `the option ${JSON.stringify(line(o.id, 40))} has no label` };
    const x = put({ id: o.id, label }, 'icon', line(o.icon, 40));
    if (o.role === 'destructive') x.role = 'destructive';
    if (o.disabled === true) x.disabled = true;
    options.push(x);
  }
  const out = put(put({}, 'title', line(a.title, 120)), 'message', text(a.message, 600));
  return { ok: { ...out, options, cancel: line(a.cancel, 30) || 'Cancel' } };
}

function preview(a, { self, known }) {
  const list = Array.isArray(a.files) ? a.files : a.files == null ? [] : [a.files];
  if (!list.length) return { error: 'no files' };
  if (list.length > FILES_MAX) return { error: `at most ${FILES_MAX} files (got ${list.length})` };
  const files = [];
  for (const f of list) {
    const src = typeof f === 'string' ? f : isObj(f) ? f.src : null;
    if (typeof src !== 'string' || !src) return { error: 'a file is a path of the tile, or {src, name, mime}' };
    const path = self ? assetPath(src, self, known) : src;
    if (!path) return { error: `${JSON.stringify(line(src, 80))} is not a file of this tile` };
    const x = put({ src: path }, 'name', isObj(f) ? line(f.name, 200) : '');
    files.push(isObj(f) && typeof f.mime === 'string' && /^[\w.+-]+\/[\w.+-]+$/.test(f.mime) ? put(x, 'mime', f.mime.toLowerCase()) : x);
  }
  const i = Number.isInteger(a.index) ? a.index : 0;
  return { ok: { files, index: i > 0 && i < files.length ? i : 0 } };
}

const contact = (a) => ({ ok: { kind: a.kind === 'tel' ? 'tel' : 'email', multiple: a.multiple === true } });
const haptic = (a) => (HAPTICS.includes(a.kind) ? { ok: { kind: a.kind } } : { error: `no such kind (${HAPTICS.join(', ')})` });

// A calendar entry's moments on the wire: milliseconds since the epoch, or a
// day by itself (`2026-12-25`) for one that lasts all day.
const DAY = /^\d{4}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01])$/;
const realDay = (d) => { if (+d.slice(0, 4) < 1900) return false; const ms = Date.UTC(+d.slice(0, 4), +d.slice(5, 7) - 1, +d.slice(8)); return inRange(ms) && new Date(ms).getUTCDate() === +d.slice(8); };
const two = (n) => String(n).padStart(2, '0');
const dayOf = (ms) => { const d = new Date(ms); return `${String(d.getFullYear()).padStart(4, '0')}-${two(d.getMonth() + 1)}-${two(d.getDate())}`; };
// From 1900 to 2200: what a calendar holds, and no overflow anywhere.
const MS_MIN = -2208988800000, MS_MAX = 7258118400000;
const inRange = (ms) => typeof ms === 'number' && Number.isFinite(ms) && ms >= MS_MIN && ms <= MS_MAX;
// moment(v) → ms or a day from what a tile writes: a Date, ms, an ISO time, a day
export function moment(v) {
  if (typeof v === 'string' && DAY.test(v)) return realDay(v) ? v : null;
  const ms = v instanceof Date ? v.getTime() : typeof v === 'number' ? v : typeof v === 'string' && v ? Date.parse(v) : NaN;
  return inRange(ms) ? Math.round(ms) : null;
}

function addEvent(a) {
  const title = line(a.title, 200);
  if (!title) return { error: 'no title' };
  let start = moment(a.start);
  if (start === null) return { error: 'start is a time (ISO, or milliseconds) or a day (2026-12-25)' };
  let end = a.end == null ? null : moment(a.end);
  if (a.end != null && end === null) return { error: 'end is a time (ISO, or milliseconds) or a day (2026-12-25)' };
  const allDay = a.allDay === true || typeof start === 'string';
  if (allDay) {
    if (typeof start === 'number') start = dayOf(start);
    if (end === null) end = start; else if (typeof end === 'number') end = dayOf(end);
  } else {
    if (end === null) end = start + 3600000;
    if (typeof end === 'string') return { error: 'end is a day, start a time' };
  }
  if (end < start) return { error: 'it ends before it starts' };
  const out = { title, start, end, allDay };
  put(out, 'location', line(a.location, 300));
  put(out, 'notes', text(a.notes, 8000));
  if (a.url != null && a.url !== '') {
    const u = checkOpen(a.url);
    if (u.error || !u.host) return { error: `url: ${u.error || 'https or http only'}` };
    out.url = u.url;
  }
  return { ok: out };
}

const CHECK = { toast, undo, haptic, choose, preview, contact, scan: () => ({ ok: {} }), addEvent };

export function checkCall(what, args, { self = '', known = [] } = {}) {
  if (!own(CHECK, what)) return { error: 'no such call' };
  return CHECK[what](isObj(args) ? args : {}, { self, known });
}
