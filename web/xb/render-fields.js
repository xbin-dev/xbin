/**
 * xb/render-fields.js — `field` and `tokenfield` in the reference renderer
 * (D419; docs/native-patterns.md → Fields and writing).
 *
 * Controlled props follow native/spec/tree.md §6 through the view: a field
 * shows the tile's `value` while it is bound, reports every keystroke as
 * `input {value}` (the view writes it into its copy first, so re-renders
 * never fight the typing) and applies a tile `set` whenever it differs from
 * what the field shows — that is how `draft = ''` resets work. A text being
 * composed is left alone (render-base.js `composing`).
 *
 * What is decided is not decided here: the markdown bar's edits are
 * xb/markdown-edit.js, addresses, the limit, dates and `focus` are
 * xb/field-rules.js — the app's rules, held to the same vectors.
 *
 * The bar over the keyboard (a `toolbar` child, `format="markdown"`) stands
 * at the foot of the view while the field has the caret: there is no
 * keyboard here to stand on.
 */
import { css, ref } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, icon, str, tone, toneVar, composing } from '/vendor/xb/render-base.js';
import { tipTpl } from '/vendor/xb/render-controls.js';
import { pasteFiles } from '/vendor/xb/render-media.js';
import { MARKS, applyMark, newline, activeMarks } from '/vendor/xb/markdown-edit.js';
import { asks, colour, counter, dayMarks, ended, fit, indented, inserted, looksWhole, moment, monthShown, pasted, typed, within } from '/vendor/xb/field-rules.js';
import { initials } from '/vendor/xb/kit-format.js';

const INPUT = { text: 'text', secure: 'password', number: 'text', email: 'email', url: 'url', search: 'search', date: 'date', time: 'time',
  datetime: 'datetime-local', tel: 'tel', code: 'text', color: 'color' };
const FILL = { none: 'off', name: 'name', email: 'email', tel: 'tel', address: 'street-address', organization: 'organization', username: 'username',
  password: 'current-password', 'new-password': 'new-password', 'one-time-code': 'one-time-code', url: 'url' };
const stay = (e) => e.preventDefault(); // (a press here leaves the caret where it is)

// ── what both have ──────────────────────────────────────────────────────────

// take(n, cx, el, caret): the caret in `el` when the node's `focus` asks — once
// for each value, on the next turn (the element is on the page then).
function take(n, cx, el, caret = 'end') {
  const u = cx.ui(n.k);
  const { ask, seen } = asks(u.focusSeen, P(n).focus);
  u.focusSeen = seen;
  if (ask) queueMicrotask(() => place(el, caret));
}

function place(el, caret) {
  if (!el.isConnected || el.disabled) return;
  el.focus({ preventScroll: caret === 'start' });
  select(el, ...(caret === 'start' ? [0, 0] : caret === 'all' ? [0, el.value.length] : [el.value.length, el.value.length]));
}

// (a day has no caret, nor has an input type=email one that a page may know)
function select(el, a, b) { try { el.setSelectionRange(a, b); } catch { /* the end */ } }
const selection = (el) => [el.selectionStart ?? el.value.length, el.selectionEnd ?? el.value.length];

// put(el, text, sel): a text and a selection set by a rule, reported as typing is
function put(el, text, sel) {
  el.value = text;
  if (sel) select(el, ...sel);
  el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
}

function face(p, size) {
  if (!p || typeof p !== 'object') return nothing;
  return html`<span class="face" style=${`width:${size}px;height:${size}px;font-size:${Math.round(size * 0.42)}px;--av:${toneVar(p.tone || 'accent')}`} aria-hidden="true">${
    initials(p.name) || icon('person')}</span>`;
}

const offered = (p) => (Array.isArray(p.suggestions) ? p.suggestions : []).filter((s) => s && typeof s === 'object').slice(0, 8);
const suggestions = (list, choose) => html`<div class="sugg" role="listbox" aria-label="Suggestions" @mousedown=${stay}>${list.map((s) => html`
  <button type="button" role="option" class="sg" @click=${() => choose(s)}>${s.avatar ? face(s.avatar, 28) : s.icon ? html`<span class="sg-ic">${icon(s.icon)}</span>` : nothing}
    <span class="sg-w"><span>${str(s.label ?? s.value)}</span>${s.detail && s.detail !== s.label ? html`<span class="sg-d">${s.detail}</span>` : nothing}</span></button>`)}</div>`;

// foot(p, c): the error or the hint, and near the limit the count
function foot(p, c) {
  const words = p.error ? html`<div class="f-error">${p.error}</div>` : p.hint ? html`<div class="f-hint">${p.hint}</div>` : nothing;
  if (!c) return words;
  return html`<div class="f-foot">${words}<div class=${cls('f-count', c.full && 'full')} role="status"
    aria-label=${`${c.n} of ${c.max} characters${c.full ? ', the limit' : ''}`}>${c.n}/${c.max}</div></div>`;
}

// ── field ───────────────────────────────────────────────────────────────────

const MARK = { bold: ['bold', 'Bold'], italic: ['italic', 'Italic'], strike: ['', 'Strikethrough'], link: ['link', 'Link'], list: ['list', 'Bulleted list'],
  numbers: ['list-numbers', 'Numbered list'], quote: ['quote', 'Quote'], code: ['code', 'Code'] };

function field(n, cx) {
  const p = P(n);
  const u = cx.ui(n.k);
  const kind = Object.hasOwn(INPUT, p.kind) || p.kind === 'multiline' ? p.kind : 'text';
  const v = str(cx.val(n, 'value', ''));
  if ((kind === 'date' || kind === 'datetime') && p.calendar) return calendar(n, cx, kind, v);
  const report = (type) => (e) => cx.emit(n, type, { value: e.target.value });
  const ime = composing(n, cx);
  const multi = kind === 'multiline';
  const markdown = multi && p.format === 'markdown';
  const mono = !!p.mono && (multi || kind === 'text'); // rev 4: code
  const bar = (n.c || []).find((c) => c.t === 'toolbar' && c.c?.length);
  const max = Number(p.max) || 0;

  const input = (e) => {
    const el = e.target;
    if (max && !e.isComposing && !u.composing) {
      const cut = fit(u.before ?? v, el.value, max);
      if (cut.cut) { el.value = cut.text; select(el, cut.caret, cut.caret); }
    }
    u.before = el.value;
    if (u.offer !== undefined && u.offer !== el.value) u.offer = undefined;
    if (markdown) u.on = activeMarks(el.value, selection(el));
    ime.input(e);
  };
  const key = (e) => {
    if (e.key !== 'Enter' || e.isComposing) return;
    if (!multi) { e.preventDefault(); cx.emit(n, 'submit', { value: e.target.value }); } else if (markdown || mono) {
      const r = (markdown ? newline : indented)(e.target.value, selection(e.target));
      if (r) { e.preventDefault(); put(e.target, r.text, r.sel); }
    }
  };
  const caret = (e) => {
    u.sel = selection(e.target);
    if (!markdown) return;
    const on = activeMarks(e.target.value, u.sel);
    if (String(on) !== String(u.on)) { u.on = on; cx.update(); }
  };
  const focused = (now) => () => { u.focused = now; if (now) u.before = undefined; cx.emit(n, 'focus', { value: now }); cx.update(); };
  // after the element is drawn: the caret it is asked to take, the text it is asked to take in
  const drawn = (el) => {
    if (!el) return;
    u.el = el;
    take(n, cx, el, p.caret);
    const id = str(p.insert?.id);
    const had = u.inserted;
    u.inserted = id;
    if (had === undefined || had === id || !id || !p.insert.text) return;
    queueMicrotask(() => {
      const r = inserted(el.value, u.sel ?? [el.value.length, el.value.length], p.insert.text, str(p.insert.after));
      put(el, r.text, r.sel);
    });
  };
  const choose = (s) => {
    u.offer = str(s.value ?? s.label);
    cx.emit(n, 'input', { value: u.offer });
    cx.emit(n, 'change', { value: u.offer });
    cx.emit(n, 'suggestion', { value: u.offer });
  };

  const ph = str(p.placeholder) || nothing;
  const fill = p.autofill ? FILL[p.autofill] ?? 'off' : kind === 'secure' ? 'new-password' : kind === 'code' ? 'one-time-code' : 'off';
  const least = Number(p.minLines) || 0, most = p.maxLines === undefined ? undefined : Number(p.maxLines) || 0;
  const tall = most === undefined && !least ? nothing
    : `min-height:${(least || Math.min(3, most || 3)) * 1.3}em;max-height:${most === 0 ? 'none' : `${(most ?? Math.max(8, least)) * 1.3}em`}`;
  const caps = { none: 'off', words: 'words', sentences: 'sentences', characters: 'characters' }[p.capitalize] ?? (mono ? 'off' : undefined);
  const correct = p.correct === false || mono ? 'off' : nothing;
  const files = multi ? pasteFiles(n, cx) : null; // a pasted or dropped file goes to the screen's `attach` button
  const box = multi
    ? html`<textarea class="f-input" rows="3" style=${tall} placeholder=${ph} ?disabled=${!!p.disabled} .value=${ime.value(v)}
        autocapitalize=${caps ?? nothing} spellcheck=${correct === 'off' ? 'false' : nothing} autocorrect=${correct} @keydown=${key} @select=${caret} @keyup=${caret} @click=${caret}
        @focus=${focused(true)} @blur=${focused(false)} ${ref(drawn)}
        @input=${input} @compositionstart=${ime.start} @compositionend=${ime.end} @change=${report('change')}
        @paste=${files.paste} @drop=${files.drop} @dragover=${files.over}></textarea>`
    : html`<input class="f-input" type=${INPUT[kind]} placeholder=${ph} ?disabled=${!!p.disabled} .value=${ime.value(kind === 'color' ? colour(v) || undefined : v)}
        inputmode=${kind === 'number' ? 'decimal' : kind === 'code' ? 'numeric' : nothing} enterkeyhint=${p.submit ? str(p.submit) : nothing}
        autocomplete=${fill} spellcheck="false" autocorrect=${correct} autocapitalize=${caps ?? 'off'}
        min=${moment(p.from, kind) || nothing} max=${moment(p.to, kind) || nothing}
        @focus=${focused(true)} @blur=${focused(false)} @select=${caret} @keyup=${caret} ${ref(drawn)}
        @input=${input} @compositionstart=${ime.start} @compositionend=${ime.end} @change=${report('change')} @keydown=${key}>`;
  const clear = p.clear && v && !p.disabled ? html`<button type="button" class="f-clear" aria-label="Clear text" @mousedown=${stay}
    @click=${(e) => { e.preventDefault(); put(u.el, '', [0, 0]); }}>${icon('xmark')}</button>` : nothing;
  const inline = (!!p.inline || kind === 'color') && !multi; // rev 2
  const list = u.focused && u.offer !== v ? offered(p) : [];
  return html`<xb-field data-k=${n.k} class=${cls('field', cx.place === 'group' ? 'cell' : 'free', inline && 'inline', inline && p.align === 'start' && 'start', p.plain && 'bare', mono && 'mono',
    p.error && 'invalid', p.disabled && 'disabled', `k-${kind}`)}>
    <label class="f-wrap">${p.label ? html`<span class="f-label"><span>${p.label}</span>${tipTpl(p.tip, str(p.label), cx)}</span>` : nothing}
      <span class="f-box">${kind === 'search' ? icon('search') : nothing}${kind === 'color' && colour(v) ? html`<span class="f-hex">${colour(v)}</span>` : nothing}${box}${clear}</span></label>
    ${foot(p, counter(v, max))}
    ${list.length ? suggestions(list, choose) : nothing}
    ${u.focused && (markdown || bar) ? overKeyboard(n, cx, bar, markdown) : nothing}
  </xb-field>`;
}

// overKeyboard(): the tile's own items, the marks, Hide keyboard
function overKeyboard(n, cx, bar, markdown) {
  const u = cx.ui(n.k);
  const press = (m) => { const r = applyMark(u.el.value, selection(u.el), m); put(u.el, r.text, r.sel); };
  return html`<div class="ibar" role="toolbar" @mousedown=${stay}><div class="ib-items">
    ${bar ? cx.in('toolbar').kids(bar) : nothing}${bar && markdown ? html`<span class="ib-line"></span>` : nothing}
    ${markdown ? MARKS.map((m) => html`<button type="button" class=${cls('ib-m', u.on?.includes(m) && 'on')} aria-pressed=${u.on?.includes(m) ? 'true' : 'false'}
      aria-label=${MARK[m][1]} @click=${() => press(m)}>${MARK[m][0] ? icon(MARK[m][0]) : html`<s>S</s>`}</button>`) : nothing}</div>
    <button type="button" class="ib-m" aria-label="Hide keyboard" @click=${() => u.el.blur()}>${icon('expand')}</button></div>`;
}

// calendar(): the month in place (`calendar`): a day chosen or none, the days
// out of bounds grey; a `datetime` has its time under it. Rev 4: dots under the
// days that have something on (`days`), and `month` when it is another one.
function calendar(n, cx, kind, v) {
  const p = P(n);
  const u = cx.ui(n.k);
  const full = moment(v, kind);
  const day = full.slice(0, 10), time = full.slice(11);
  const now = new Date(cx.v.clock());
  const two = (x) => String(x).padStart(2, '0');
  const today = `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`;
  const { month, turned, seen } = monthShown(u.seen, { month: cx.val(n, 'month', ''), day, first: within(day || today, moment(p.from, kind).slice(0, 10), moment(p.to, kind).slice(0, 10), 'date') });
  u.seen = seen;
  if (turned) queueMicrotask(() => cx.emit(n, 'month', { value: month }));
  const [y, m] = month.split('-').map(Number);
  const marks = Array.isArray(p.days) ? dayMarks(p.days) : null;
  const first = new Date(Date.UTC(y, m - 1, 1)).getUTCDay(), days = new Date(Date.UTC(y, m, 0)).getUTCDate();
  const lo = moment(p.from, kind).slice(0, 10), hi = moment(p.to, kind).slice(0, 10);
  const set = (value) => { const x = within(value, p.from, p.to, kind); cx.emit(n, 'input', { value: x }); cx.emit(n, 'change', { value: x }); };
  const go = (by) => () => { const d = new Date(Date.UTC(y, m - 1 + by, 1)); cx.emit(n, 'month', { value: `${d.getUTCFullYear()}-${two(d.getUTCMonth() + 1)}` }); cx.update(); };
  const words = (o) => new Intl.DateTimeFormat(cx.v.locale || undefined, { ...o, timeZone: 'UTC' });
  const dows = Array.from({ length: 7 }, (_, i) => words({ weekday: 'short' }).format(Date.UTC(2023, 0, 1 + i)));
  return html`<xb-field data-k=${n.k} class=${cls('field k-cal', cx.place === 'group' ? 'cell' : 'free', p.plain && 'bare', p.disabled && 'disabled')}>
    ${p.label ? html`<div class="cal-label">${p.label}</div>` : nothing}
    <div class="cal"><div class="cal-head"><span>${words({ month: 'long', year: 'numeric' }).format(Date.UTC(y, m - 1, 1))}</span>
      <button type="button" aria-label="Previous month" @click=${go(-1)}>${icon('back')}</button><button type="button" aria-label="Next month" @click=${go(1)}>${icon('forward')}</button></div>
      <div class="cal-grid ${marks ? 'marked' : ''}">${dows.map((d) => html`<span class="cal-dow">${d}</span>`)}${Array.from({ length: first }, () => html`<span></span>`)}${Array.from({ length: days }, (_, i) => {
        const d = `${month}-${two(i + 1)}`;
        const mark = marks?.get(d);
        return html`<button type="button" class=${cls('cal-d', d === day && 'on', d === today && 'today')} aria-label=${[words({ day: 'numeric', month: 'long' }).format(Date.UTC(y, m - 1, i + 1)), mark?.words].filter(Boolean).join(', ')} aria-pressed=${d === day ? 'true' : 'false'}
          ?disabled=${!!p.disabled || (lo && d < lo) || (hi && d > hi)} @click=${() => set(kind === 'date' ? d : `${d}T${time || '09:00'}`)}>${i + 1}${mark ? html`<span class="cal-dots" aria-hidden="true">${mark.dots.map((t) => html`<i style=${`background:${toneVar(t)}`}></i>`)}</span>` : nothing}</button>`;
      })}</div>
      ${kind === 'datetime' ? html`<label class="cal-time"><span>Time</span><input type="time" .value=${time} ?disabled=${!!p.disabled}
        @change=${(e) => { if (e.target.value) set(`${day || today}T${e.target.value}`); }}></label>` : nothing}</div>
    ${foot(p, null)}</xb-field>`;
}

// ── tokenfield ──────────────────────────────────────────────────────────────

function tokenfield(n, cx) {
  const p = P(n);
  const u = cx.ui(n.k);
  const kind = ['email', 'tel'].includes(p.kind) ? p.kind : 'text';
  const seen = new Set();
  const tokens = (Array.isArray(p.value) ? p.value : []).filter((t) => t && typeof t === 'object').map((t) => ({ ...t, id: str(t.id ?? t.text), text: str(t.text ?? t.id) }))
    .filter((t) => t.id && !seen.has(t.id) && seen.add(t.id));
  if (!tokens.some((t) => t.id === u.token)) u.token = undefined;
  const query = str(cx.val(n, 'query', ''));
  const ime = composing(n, cx, 'query');
  const pick = (id) => { u.token = id; cx.update(); };
  const add = (list) => { for (const a of list) cx.emit(n, 'add', a); };
  const leave = (rest) => { if (u.el) u.el.value = rest; if (rest !== query) cx.emit(n, 'input', { value: rest }); };
  const remove = (id) => { u.token = undefined; cx.emit(n, 'remove', { id }); cx.update(); };
  const end = (text) => { const e = ended(text, kind); if (e) { add([e]); leave(''); } };
  const input = (e) => {
    if (u.token !== undefined) pick(undefined);
    if (e.isComposing || u.composing) { ime.input(e); return; }
    const r = typed(e.target.value, kind);
    if (!r.add.length && r.rest === e.target.value) { ime.input(e); return; }
    add(r.add);
    leave(r.rest);
  };
  const key = (e) => {
    if (e.isComposing) return;
    const el = e.target;
    if (e.key === 'Enter') { e.preventDefault(); end(el.value); } else if (e.key === 'Backspace') {
      if (u.token !== undefined) { e.preventDefault(); remove(u.token); } else if (el.selectionStart === 0 && el.selectionEnd === 0 && tokens.length) { e.preventDefault(); pick(tokens[tokens.length - 1].id); }
    }
  };
  const paste = (e) => {
    const r = pasted(e.clipboardData?.getData('text/plain') ?? '', kind);
    if (!r) return;
    e.preventDefault();
    add(r.add);
    if (r.rest) put(e.target, e.target.value + r.rest);
  };
  const blur = (e) => {
    u.focused = false;
    u.token = undefined;
    if (looksWhole(e.target.value, kind)) end(e.target.value);
    cx.emit(n, 'focus', { value: false });
    cx.update();
  };
  const contacts = async () => { for (const c of (await cx.v.pickContacts?.(p.contacts)) ?? []) add([{ text: c.value, ...(c.name ? { name: c.name } : {}) }]); };
  const token = (t) => {
    const on = t.id === u.token, wrong = t.tone === 'danger';
    return html`<span class=${cls('tok', on && 'on', !on && tone(t.tone), t.tone && 'toned')} style=${t.tone ? `--tk:${toneVar(t.tone)}` : nothing}>
      <button type="button" class="tk-w" aria-pressed=${on ? 'true' : 'false'} aria-label=${[t.text, t.detail !== t.text && t.detail, wrong && 'not valid'].filter(Boolean).join(', ')} ?disabled=${!!p.disabled}
        @mousedown=${stay} @click=${() => { pick(on ? undefined : t.id); cx.emit(n, 'tap', { id: t.id }); }}>${wrong ? icon('error') : t.avatar ? face(t.avatar, 20) : t.icon ? icon(t.icon) : nothing}<span class="tk-t"
        ><span class="tk-a">${[...t.text].slice(0, -6).join('')}</span><span>${[...t.text].slice(-6).join('')}</span></span></button>${on ? html`<button type="button" class="tk-x" aria-label=${`Remove ${t.text}`} @mousedown=${stay} @click=${() => remove(t.id)}>${icon('xmark')}</button>` : nothing}</span>`;
  };
  const list = u.focused && query ? offered(p) : [];
  const detail = tokens.find((t) => t.id === u.token)?.detail;
  return html`<xb-tokenfield data-k=${n.k} class=${cls(cx.place === 'group' ? 'cell' : 'free', p.disabled && 'disabled')}>
    <div class="tf"><div class="tf-l" @click=${(e) => { if (e.target === e.currentTarget) u.el?.focus(); }}>${p.label ? html`<span class="tf-label">${p.label}</span>` : nothing}${tokens.map(token)}<input class=${cls('tf-in', tokens.length && !query && !u.focused && 'idle')}
      type="text" inputmode=${kind === 'text' ? nothing : kind} autocomplete="off" autocapitalize="off" spellcheck="false" aria-label=${str(p.label || p.placeholder) || nothing}
      placeholder=${tokens.length ? nothing : str(p.placeholder) || nothing} ?disabled=${!!p.disabled} .value=${ime.value(query)} ${ref((el) => { if (el) { u.el = el; take(n, cx, el); } })}
      @input=${input} @compositionstart=${ime.start} @compositionend=${ime.end} @keydown=${key} @paste=${paste}
      @focus=${() => { u.focused = true; cx.emit(n, 'focus', { value: true }); cx.update(); }} @blur=${blur}></div>
      ${p.contacts ? html`<button type="button" class="tf-c" aria-label="Contacts" ?disabled=${!!p.disabled} @mousedown=${stay} @click=${contacts}>${icon('person-plus')}</button>` : nothing}</div>
    ${detail ? html`<div class="tf-d">${detail}</div>` : nothing}${foot(p, null)}
    ${list.length ? suggestions(list, (s) => { cx.emit(n, 'add', { text: str(s.label ?? s.value), value: str(s.value) }); leave(''); }) : nothing}</xb-tokenfield>`;
}

export const FIELDS = { field, tokenfield };

export const FIELDS_CSS = css`
  xb-field { display: block; }
  xb-field.cell { padding-top: 8px; padding-bottom: 9px; }
  .f-wrap { display: flex; flex-direction: column; gap: 2px; }
  .f-label { font: var(--xb-font-footnote); color: var(--xb-muted); }
  .f-box { display: flex; align-items: center; gap: 6px; min-width: 0; color: var(--xb-muted); }
  .f-box .ic { width: 18px; height: 18px; }
  .f-input { flex: 1; min-width: 0; width: 100%; border: 0; outline: 0; background: none; padding: 2px 0; font: var(--xb-font-body); color: var(--xb-text); }
  textarea.f-input { resize: none; field-sizing: content; min-height: 66px; max-height: 240px; line-height: 1.3; }
  .f-input::placeholder { color: color-mix(in srgb, var(--xb-muted) 70%, transparent); }
  .f-input:disabled { color: var(--xb-muted); }
  xb-field.inline .f-wrap { flex-direction: row; align-items: center; justify-content: space-between; gap: 12px; }
  xb-field.inline .f-label { flex: 0 1 auto; min-width: 0; padding: 0; font: var(--xb-font-body); color: var(--xb-text); }
  xb-field.inline .f-box { flex: 1 1 96px; min-width: 96px; }
  xb-field.inline .f-input { text-align: right; font-variant-numeric: tabular-nums; }
  xb-field.mono .f-input { font: var(--xb-font-mono); font-variant-ligatures: none; tab-size: 4; }
  .k-secure .f-input:not(:placeholder-shown) { letter-spacing: 1.5px; }
  xb-field.free .f-label { padding: 0 4px 4px; }
  xb-field.free .f-box { background: var(--xb-surface); border-radius: var(--xb-radius); padding: 11px 12px; box-shadow: inset 0 0 0 0.5px var(--xb-separator); }
  xb-field.invalid .f-box { box-shadow: inset 0 0 0 1px var(--xb-danger); }
  xb-field.cell.invalid .f-box { box-shadow: none; }
  .f-hint, .f-error { font: var(--xb-font-footnote); color: var(--xb-muted); margin-top: 4px; }
  .f-error { color: var(--xb-danger); }
  xb-field.free .f-hint, xb-field.free .f-error { padding: 0 4px; }

  /* rev 3: a value right after its label, a page to write on, the count */
  xb-field.inline.start .f-wrap { justify-content: flex-start; gap: 8px; }
  xb-field.inline.start .f-label { flex: none; max-width: 60%; color: var(--xb-muted); }
  xb-field.inline.start .f-input { text-align: start; }
  xb-field.bare .f-box, xb-field.bare.invalid .f-box { background: none; box-shadow: none; padding: 0; }
  xb-field.bare .f-label, xb-field.bare .f-hint, xb-field.bare .f-error { padding-left: 0; padding-right: 0; }
  xb-field.bare .f-input:focus-visible, .tf-in:focus-visible { outline: 0; }
  xb-field.cell.bare { background: var(--xb-bg); }
  xb-field.cell.bare::before, .group > .cell.bare + *::before { display: none; }
  .k-multiline .f-clear { align-self: flex-start; }
  .f-clear { flex: none; display: flex; align-items: center; justify-content: center; width: 18px; height: 18px; border-radius: 50%; background: var(--xb-muted); color: var(--xb-surface); }
  .f-box .f-clear .ic { width: 10px; height: 10px; stroke-width: 4; }
  .f-foot { display: flex; align-items: baseline; gap: 8px; }
  .f-count { margin-left: auto; padding: 0 4px; margin-top: 4px; font: var(--xb-font-footnote); font-variant-numeric: tabular-nums; color: var(--xb-muted); }
  .cell .f-count, .bare .f-count { padding: 0; }
  .f-count.full { color: var(--xb-danger); }
  .f-hex { margin-left: auto; font: var(--xb-font-mono); font-size: var(--xb-size-footnote); }
  .k-color .f-input { flex: none; width: 28px; height: 28px; padding: 0; }
  xb-field.free.k-color .f-box { padding: 8px 12px; }
  .k-date .f-input, .k-time .f-input, .k-datetime .f-input { font-variant-numeric: tabular-nums; }

  .sugg { display: flex; flex-direction: column; margin-top: 6px; }
  .free > .sugg { background: var(--xb-surface); border-radius: var(--xb-radius); box-shadow: inset 0 0 0 1px var(--xb-border); padding: 0 10px; }
  .sg { display: flex; width: 100%; align-items: center; gap: 10px; min-height: 44px; text-align: left; }
  .sg + .sg { border-top: 0.5px solid var(--xb-separator); }
  .sg-ic { display: flex; justify-content: center; width: 28px; color: var(--xb-accent-text); }
  .sg-w { display: flex; flex-direction: column; min-width: 0; }
  .sg-d { font: var(--xb-font-footnote); color: var(--xb-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .face { display: inline-flex; flex: none; align-items: center; justify-content: center; overflow: hidden; border-radius: var(--xb-radius); font-weight: 600; line-height: 1;
    letter-spacing: 0; background: color-mix(in srgb, var(--av) 16%, var(--xb-surface)); color: var(--av); }
  .face .ic { width: 60%; height: 60%; }

  .ibar { position: fixed; z-index: 40; left: 0; right: 0; bottom: 0; display: flex; align-items: center; height: 44px; padding: 0 8px; background: var(--xb-surface2);
    border-top: 0.5px solid var(--xb-separator); color: var(--xb-text); }
  .ib-items { flex: 1; min-width: 0; display: flex; align-items: center; overflow-x: auto; scrollbar-width: none; }
  .ib-items > * { flex: none; }
  .ib-line { width: 1px; height: 22px; margin: 0 6px; background: var(--xb-border); }
  .ib-m { flex: none; display: flex; align-items: center; justify-content: center; width: 38px; height: 34px; border-radius: var(--xb-radius); }
  .ib-m.on { background: color-mix(in srgb, var(--xb-accent) 16%, transparent); color: var(--xb-accent-text); font-weight: 700; }

  .cal-label { padding: 0 0 6px; }
  .cal { max-width: 360px; margin: 0 auto; }
  .free .cal { background: var(--xb-surface); border-radius: var(--xb-radius); padding: 10px 12px; max-width: none; }
  .cal-head { display: flex; align-items: center; font: var(--xb-font-headline); padding: 4px 0 8px; }
  .cal-head span { margin-right: auto; }
  .cal-head button { display: flex; align-items: center; justify-content: center; width: 40px; height: 32px; color: var(--xb-accent-text); }
  .cal-grid { display: grid; grid-template-columns: repeat(7, 1fr); justify-items: center; row-gap: 2px; }
  .cal-dow { font: var(--xb-font-caption); color: var(--xb-muted); padding-bottom: 4px; }
  .cal-grid.marked { row-gap: 8px; padding-bottom: 8px; } /* (room for the dots, there before they are) */
  .cal-d { position: relative; width: 40px; height: 40px; border-radius: 50%; font: var(--xb-font-title-3); font-variant-numeric: tabular-nums; }
  .cal-d.today { color: var(--xb-accent-text); }
  .cal-dots { position: absolute; left: 0; right: 0; top: 100%; margin-top: 1px; display: flex; justify-content: center; gap: 3px; }
  .cal-dots i { width: 5px; height: 5px; border-radius: 50%; }
  .cal-d:disabled .cal-dots { opacity: 0.45; }
  .cal-d.on { background: var(--xb-accent); color: var(--xb-on-accent); font-weight: 600; }
  .cal-d:disabled { color: color-mix(in srgb, var(--xb-muted) 45%, transparent); }
  .cal-time { display: flex; align-items: center; justify-content: space-between; padding-top: 10px; }
  .cal-time input { border: 0; background: var(--xb-fill); border-radius: var(--xb-radius); padding: 6px 10px; }

  xb-tokenfield { display: block; }
  xb-tokenfield.cell { padding-top: 8px; padding-bottom: 8px; }
  .tf { display: flex; align-items: flex-start; gap: 8px; }
  .tf-l { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; cursor: text; min-height: 28px; }
  .tf-label { color: var(--xb-muted); }
  .tf-in { flex: 1 1 96px; min-width: 60px; border: 0; outline: 0; background: none; padding: 2px 0; font: var(--xb-font-body); color: var(--xb-text); }
  .tf-in.idle { flex: 1 1 0; min-width: 0; margin-left: -6px; } /* (nothing typed: no line of its own) */
  .tf-in::placeholder { color: color-mix(in srgb, var(--xb-muted) 70%, transparent); }
  .tf-c { display: flex; align-items: center; justify-content: center; width: 32px; height: 28px; color: var(--xb-accent-text); }
  .tf-d { margin-top: 6px; font: var(--xb-font-footnote); color: var(--xb-muted); overflow-wrap: anywhere; }
  .tok { display: inline-flex; align-items: center; min-width: 0; max-width: 100%; border-radius: var(--xb-radius); background: var(--xb-fill); color: var(--xb-text); font: var(--xb-font-subheadline); }
  .tok.toned { background: color-mix(in srgb, var(--tk) 15%, transparent); color: var(--tk); }
  .tok.on { background: var(--xb-accent); color: var(--xb-on-accent); }
  .tk-w { display: flex; align-items: center; gap: 5px; min-width: 0; padding: 4px 8px; }
  .tk-w:has(.face) { padding-left: 4px; }
  .tk-w .ic { width: 15px; height: 15px; }
  .tk-w .face .ic { width: 60%; height: 60%; }
  .tk-t { display: flex; min-width: 0; white-space: pre; }
  .tk-a { overflow: hidden; text-overflow: ellipsis; }
  .tk-x { display: flex; padding: 7px 8px 7px 0; }
  .tk-x .ic { width: 12px; height: 12px; stroke-width: 3; }
`;
