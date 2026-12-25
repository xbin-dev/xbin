/**
 * xb/controls-model.js — the rules of the screens, menus and pickers that
 * don't draw (D419), the same in every renderer: a button's `shortcut`, a
 * field's or a search's focus token, a picker's options by section and by a
 * search, its chosen ones, and a pager's dots, pages built and keys. The
 * reference renderer draws with these and the runtime checks a `shortcut`
 * with parseShortcut; XbinRendererModel (KeyShortcut, FocusToken,
 * PickerModel, PagerModel) computes the same, and both answer
 * native/spec/controls-vectors.json (hack/xb-controls-model.test.mjs,
 * ControlsModelTests). Pure, no imports.
 */

// ── a button's `shortcut` ───────────────────────────────────────────────────
const MODS = ['cmd', 'shift', 'alt', 'ctrl'];
const NAMED = {
  return: '↩', escape: '⎋', delete: '⌫', tab: '⇥', space: 'Space', up: '↑', down: '↓', left: '←', right: '→',
  home: '↖', end: '↘', pageup: '⇞', pagedown: '⇟',
};
// what the system or the app does with these keys, whatever a tile says
const RESERVED = new Set(['cmd+h', 'cmd+tab', 'cmd+shift+tab', 'cmd+space', 'ctrl+space', 'cmd+shift+3', 'cmd+shift+4', 'cmd+shift+5',
  'cmd+shift+k', ...'123456789'.split('').map((d) => `cmd+${d}`)]);

/**
 * parseShortcut('cmd+shift+d') → {ok: {key, cmd, shift, alt, ctrl}} or
 * {error}: any of cmd, shift, alt, ctrl and one key — a character, or
 * return, escape, delete, tab, space, up, down, left, right, home, end,
 * pageup, pagedown — joined by +, in any case and order. Keys the system or
 * the app keeps for itself (cmd+h, cmd+tab, cmd+space…) are refused.
 */
export function parseShortcut(text) {
  const s = String(text ?? '').trim().toLowerCase();
  if (!s) return { error: 'no keys' };
  const plus = s === '+' || s.endsWith('++'); // the + key itself
  const parts = (plus ? s.slice(0, -1).replace(/\+$/, '') : s).split('+').map((x) => x.trim());
  if (plus) { if (parts.length === 1 && !parts[0]) parts.pop(); parts.push('+'); }
  const key = parts.pop();
  const ok = { key, cmd: false, shift: false, alt: false, ctrl: false };
  for (const m of parts) {
    if (!MODS.includes(m)) return { error: `unknown modifier "${m}" (cmd, shift, alt, ctrl)` };
    if (ok[m]) return { error: `${m} twice` };
    ok[m] = true;
  }
  if (MODS.includes(key)) return { error: 'no key after the modifiers' };
  if (!Object.hasOwn(NAMED, key) && !/^[!-~]$/.test(key)) return { error: `unknown key "${key}" (one character, or ${Object.keys(NAMED).join(', ')})` };
  const id = shortcutId(ok);
  if (RESERVED.has(id)) return { error: `${id} belongs to the system or the app` };
  return { ok };
}

/** shortcutId({key, cmd, …}) → its one spelling ("cmd+shift+d"): two buttons with the same one have the same keys. */
export const shortcutId = (k) => [...MODS.filter((m) => k[m]), k.key].join('+');

/** shortcutWords({key, cmd, …}) → as a menu shows it: "⇧⌘D", "⌘↩", "⌫". */
export const shortcutWords = (k) => `${k.ctrl ? '⌃' : ''}${k.alt ? '⌥' : ''}${k.shift ? '⇧' : ''}${k.cmd ? '⌘' : ''}${NAMED[k.key] ?? k.key.toUpperCase()}`;

// ── a focus token (`focus`, `searchFocus`) ──────────────────────────────────
/**
 * focusFires(last, value) → whether `value` puts the caret in: a first value
 * does, a changed one does, "" or none doesn't. `last` is the value seen
 * before (undefined at first); keep every value seen, "" too.
 */
export const focusFires = (last, value) => typeof value === 'string' && value !== '' && value !== last;

// ── a picker's options (rev 4) ──────────────────────────────────────────────
export const same = (a, b) => a === b || (a != null && b != null && typeof a === typeof b && JSON.stringify(a) === JSON.stringify(b));
export const optionLabel = (o) => String(o?.label ?? o?.value ?? '');

/** A list of more options than this has a search field over it. */
export const SEARCH_PAST = 12;

/** optionSections(options) → [{title, options}]: by `section`, each where its first option stands, in the options' order; '' for none. */
export function optionSections(options) {
  const out = [];
  for (const o of options) {
    const title = o.section == null ? '' : String(o.section);
    let s = out.find((x) => x.title === title);
    if (!s) out.push(s = { title, options: [] });
    s.options.push(o);
  }
  return out;
}

const fold = (s) => String(s ?? '').normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
/** filterOptions(options, query) → those with every word of the query in their label, detail or section, whatever the case and accents. */
export function filterOptions(options, query) {
  const words = fold(query).split(/\s+/).filter(Boolean);
  if (!words.length) return options;
  return options.filter((o) => { const t = `${fold(optionLabel(o))}\n${fold(o.detail)}\n${fold(o.section)}`; return words.every((w) => t.includes(w)); });
}

/** toggleValue(values, value, options) → the chosen ones with `value` added or taken out, in the options' order (one no option has stays, last). */
export function toggleValue(values, value, options) {
  const had = values.some((v) => same(v, value));
  const next = had ? values.filter((v) => !same(v, value)) : [...values, value];
  const at = (v) => { const i = options.findIndex((o) => same(o.value, v)); return i < 0 ? options.length : i; };
  return next.map((v, i) => [at(v), i, v]).sort((a, b) => a[0] - b[0] || a[1] - b[1]).map((x) => x[2]);
}

/** chosenWords(options, values) → what a row says of several: "None", "Work, Home", "3 chosen". */
export function chosenWords(options, values) {
  const on = options.filter((o) => values.some((v) => same(v, o.value)));
  return on.length === 0 ? 'None' : on.length <= 2 ? on.map(optionLabel).join(', ') : `${on.length} chosen`;
}

// ── a pager ─────────────────────────────────────────────────────────────────
/** tileKey(parent, child) → the tile's key= of a child, from the wire keys ("r.0.1:tue" in "r.0": "tue"); the wire key where it has none. */
export function tileKey(parent, child) {
  const rest = child.startsWith(`${parent}.`) ? child.slice(parent.length + 1) : child;
  const i = rest.indexOf(':');
  if (i < 0) return child;
  const key = rest.slice(i + 1), half = (key.length - 1) / 2;
  // repeat(…, (x) => x.id, (x) => html`<… key=${x.id}>`) says it twice
  return Number.isInteger(half) && key[half] === ':' && key.slice(0, half) === key.slice(half + 1) ? key.slice(0, half) : key;
}

/** pagerIndex(keys, selected) → the page in front: the child of that key= (or wire key), else the first. */
export function pagerIndex(keys, selected) {
  if (typeof selected !== 'string' || !selected) return 0;
  const i = keys.findIndex((k) => k === selected || k.endsWith(`:${selected}`));
  return i < 0 ? 0 : i;
}

/** pagerMarks(count, dots) → what stands under it: 'dots', 'count' ("3 of 40": more than ten and asked for) or 'none'. */
export function pagerMarks(count, dots) {
  if (count < 2 || dots === false) return 'none';
  return count <= 10 ? 'dots' : dots === true ? 'count' : 'none';
}

/** pagerBuilt(i, front) → whether page `i` is built while `front` shows: it and its neighbours. */
export const pagerBuilt = (i, front) => Math.abs(i - front) <= 1;

/** pagerWords(i, count) → "2 of 5". */
export const pagerWords = (i, count) => `${i + 1} of ${count}`;
