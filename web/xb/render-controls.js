/**
 * xb/render-controls.js — controls of the reference renderer (button, toggle,
 * field, picker, menu) and the view's overlays (a button's confirmation
 * dialog, a menu's popover, an image preview).
 *
 * Controlled props follow native/spec/tree.md §6 through the view: a field
 * shows the tile's `value` while it is bound, reports every keystroke as
 * `input {value}` (the view writes it into its copy first, so re-renders
 * never fight the typing) and applies a tile `set` whenever it differs from
 * what the field shows — that is how `draft = ''` resets work.
 *
 * Buttons look like their place: prominent full-width buttons in a free
 * layout (sheet, scroll screen), accent-text cells in an inset group, bare
 * items in a toolbar, compact pills among a row's actions, rows in a menu.
 * Rev 3 (D350): `style` (filled, tinted, bordered, plain) overrides the
 * place's look and `size` s makes a compact one; an `action` runs through
 * the view (its act(): the tile's handler while live, else the app's).
 * A toggle's and a picker's `action` follows their change.
 *
 * D414: a `tip` is an info button after a label (tipTpl: the words and Learn
 * more in the view's overlay), a button's `gauge` a ring in place of its
 * icon, a field's `inline` its value at its label's line. A composer's own
 * row of controls is the place 'controls' (small, words beside the icon).
 *
 * D419: a button's `shortcut` (pressKeys: the first one on screen), a menu
 * whose tap is a button's and that opens on a long press, a picker and a
 * toggle inside a menu; a picker's newer styles are xb/render-pickers.js.
 */
import { css, live } from '/vendor/lit-all.min.js';
import { html, svg, nothing, P, cls, icon, spinner, str, composing, toneVar } from '/vendor/xb/render-base.js';
import { atMs, timeText, fillTime } from '/vendor/xb/kit-format.js';
import { attachTpl, pasteFiles, fileViewer } from '/vendor/xb/render-media.js';
import { linkPlace, linkWords } from '/vendor/xb/actions.js';
import { same, parseShortcut, shortcutId, shortcutWords } from '/vendor/xb/controls-model.js';
import { chips, inlineRows, needsRows, wheel, sheetRow, menuPicker, menuToggle, pickSheet } from '/vendor/xb/render-pickers.js';
import { choicesTpl } from '/vendor/xb/render-lists.js';

// press(n, view): a button's tap — its confirmation first, then the native
// copy, then the tile's `tap`.
export async function press(n, view) {
  const p = P(n);
  if (p.disabled || p.busy || p.attach) return; // (rev 6: a tap on an `attach` button is the file chooser's, attachTpl)
  if (p.confirm && typeof p.confirm === 'object') {
    const ok = await view.confirm({ label: p.label, ...p.confirm });
    if (!ok) return;
  }
  if (p.copy != null) {
    await view.copy(str(p.copy));
    const u = view.uiOf(n.k); u.copied = true; view.requestUpdate();
    setTimeout(() => { u.copied = false; view.requestUpdate(); }, 1200);
  }
  if ((Array.isArray(n.e) && n.e.includes('tap')) || p.action) view.act(n, 'tap', {});
}

// a button's `shortcut` (rev 6): {id, words, aria} or null
const ARIA = { cmd: 'Meta', shift: 'Shift', alt: 'Alt', ctrl: 'Control', return: 'Enter', escape: 'Escape', delete: 'Backspace', tab: 'Tab', space: 'Space',
  up: 'ArrowUp', down: 'ArrowDown', left: 'ArrowLeft', right: 'ArrowRight', home: 'Home', end: 'End', pageup: 'PageUp', pagedown: 'PageDown' };
function keysOf(p) {
  const { ok } = p.shortcut ? parseShortcut(p.shortcut) : {};
  if (!ok) return null;
  const aria = [...['ctrl', 'alt', 'shift', 'cmd'].filter((m) => ok[m]).map((m) => ARIA[m]), ARIA[ok.key] ?? ok.key.toUpperCase()].join('+');
  return { id: shortcutId(ok), words: shortcutWords(ok), aria };
}

/**
 * pressKeys(view, event): a key pressed on a hardware keyboard — the first
 * button on screen whose `shortcut` it is gets its tap (in the sheet in
 * front, where one is up; not on a pager's page out of sight; nothing while
 * it is disabled). What a person
 * types in a field stays theirs: there only keys with ⌘ or ⌃ count, and not
 * the ones that edit text.
 */
export function pressKeys(view, e) {
  if (e.defaultPrevented || e.isComposing || !view.isConnected) return;
  const named = Object.keys(ARIA).find((k) => ARIA[k] === e.key || (k === 'space' && e.key === ' '));
  const code = /^(?:Key([A-Z])|Digit(\d))$/.exec(e.code || '');
  const key = named ?? (code ? (code[1] ?? code[2]).toLowerCase() : e.key.length === 1 ? e.key.toLowerCase() : '');
  if (!key) return;
  const t = e.composedPath()[0];
  const typing = t instanceof HTMLElement && (t.matches('input, textarea, select') || t.isContentEditable);
  if (typing && (!(e.metaKey || e.ctrlKey) || 'acvxz'.includes(key))) return;
  const id = shortcutId({ key, cmd: e.metaKey, shift: e.shiftKey, alt: e.altKey, ctrl: e.ctrlKey });
  const layers = [...view.renderRoot.querySelectorAll('.sheet-layer, .ov')];
  const top = layers[layers.length - 1] ?? view.renderRoot;
  const b = [...top.querySelectorAll('[data-keys]')].find((x) => x.dataset.keys === id && x.getClientRects().length && !x.closest('[inert]'));
  if (!b || b.disabled) return;
  e.preventDefault();
  b.click();
}

// tipTpl(tip, label, cx): the info button of a prop `tip` (nothing without one).
export function tipTpl(tip, label, cx) {
  const text = tip && typeof tip === 'object' ? str(tip.text) : '';
  if (!text) return nothing;
  return html`<button class="tipb" type="button" aria-label=${label ? `About ${label}` : 'About this'} @click=${(e) => { e.preventDefault(); e.stopPropagation(); cx.v.openTip({ ...tip, label }, e.currentTarget); }}>${icon('info')}</button>`;
}

// ringTpl(gauge): how full, as a 16 px ring (chat/gauge.js's); its colour the tile's, else by how full it is.
export function ringTpl(g) {
  const v = Math.min(1, Math.max(0, Number(g.value) || 0));
  const col = toneVar(g.tone || (v >= 0.9 ? 'danger' : v >= 0.7 ? 'warn' : 'accent'));
  const r = 6.5, c = 2 * Math.PI * r;
  return html`<svg class="ic ring" viewBox="0 0 16 16" fill="none" stroke-width="3" aria-hidden="true" data-value=${v.toFixed(2)}>${svg`<circle cx="8" cy="8" r=${r} stroke="var(--xb-border)"/>
    <circle cx="8" cy="8" r=${r} stroke=${col} stroke-dasharray=${`${((v > 0 ? Math.max(v, 0.04) : 0) * c).toFixed(2)} ${c.toFixed(2)}`} transform="rotate(-90 8 8)"/>`}</svg>`;
}

function button(n, cx) {
  const p = P(n);
  const place = cx.place === 'screen' ? 'free' : cx.place;
  const role = ['primary', 'secondary', 'destructive', 'plain'].includes(p.role) ? p.role : 'default';
  const u = cx.ui(n.k);
  const copied = u.copied;
  const busy = !!p.busy || !!u.acting;
  // rev 4 (D350): the label's {time} is a moment the app formats
  const at = atMs(p.labelAt) !== null;
  const text = at ? fillTime(str(p.label), timeText({ at: p.labelAt, format: p.labelFormat, hour12: typeof p.hour12 === 'boolean' ? p.hour12 : undefined },
    cx.v.clock(), cx.v.locale || undefined, undefined, 'time')) : str(p.label);
  const label = copied ? 'Copied' : text;
  // a link action leaves the app: the external glyph, and where it goes named (tree.md §14)
  const host = linkPlace(p.action);
  const gauge = p.gauge && typeof p.gauge === 'object' && !['menu', 'group'].includes(place) ? p.gauge : null; // rev 5
  const ic = busy ? spinner() : copied ? icon('check') : gauge ? ringTpl(gauge) : p.icon ? icon(p.icon) : host ? icon('external') : nothing;
  const iconOnly = (place === 'toolbar' && (p.icon || busy || gauge) && label) || (place === 'controls' && gauge && label);
  const keys = keysOf(p);
  const inner = place === 'menu'
    ? html`<span class="b-label">${label}</span>${keys ? html`<span class="b-keys">${keys.words}</span>` : nothing}${ic}`
    : html`${ic}${iconOnly ? nothing : label ? html`<span class="b-label">${label}</span>` : nothing}`;
  // rev 6: a colour of its own (a `destructive` one stays danger; a menu's words are the system's)
  const tn = ['muted', 'accent', 'ok', 'warn', 'danger'].includes(p.tone) && role !== 'destructive' && place !== 'menu' ? `tn tn-${p.tone}` : '';
  const look = ['filled', 'tinted', 'bordered', 'plain'].includes(p.style) && place !== 'menu' ? `s-${p.style}` : '';
  return html`<xb-button data-k=${n.k} class=${cls('button', `in-${place}`, place === 'group' && 'cell', p.size === 's' && 'small', gauge && 'gauged')}>
    <button class=${cls('btn', `b-${place}`, `r-${role}`, look, tn, p.size === 's' && 'z-s', busy && 'busy')} ?disabled=${!!p.disabled || busy}
      aria-label=${host ? `${label}, ${linkWords(p.action)}` : p.spoken && !copied ? str(p.spoken) : iconOnly ? label : nothing} aria-busy=${busy ? 'true' : nothing}
      title=${host || (keys && place !== 'menu' ? `${label} (${keys.words})` : nothing)} data-ticks=${at ? '' : nothing}
      data-keys=${keys?.id ?? nothing} aria-keyshortcuts=${keys?.aria ?? nothing}
      @click=${() => { if (place === 'menu') cx.v.closeOverlay(); press(n, cx.v); }}>${inner}</button>${attachTpl(n, cx)}
  </xb-button>`;
}

function toggle(n, cx) {
  if (cx.place === 'menu') return menuToggle(n, cx);
  const p = P(n);
  const on = !!cx.val(n, 'value', false);
  const acting = !!cx.ui(n.k).acting;
  const flip = () => { if (!p.disabled && !acting) cx.act(n, 'change', { value: !on }); };
  return html`<xb-toggle data-k=${n.k} class=${cls('toggle', cx.place === 'group' ? 'cell' : 'free', (p.disabled || acting) && 'disabled')}>
    <span class="tg-label" @click=${flip}>${str(p.label)}</span>${tipTpl(p.tip, str(p.label), cx)}
    <button role="switch" aria-checked=${on ? 'true' : 'false'} aria-label=${str(p.label) || nothing}
      class=${cls('switch', on && 'on')} ?disabled=${!!p.disabled || acting} @click=${flip}><span class="knob"></span></button>
  </xb-toggle>`;
}

const INPUT = { text: 'text', secure: 'password', number: 'text', email: 'email', url: 'url', search: 'search', date: 'date', time: 'time' };

function field(n, cx) {
  const p = P(n);
  const kind = Object.hasOwn(INPUT, p.kind) || p.kind === 'multiline' ? p.kind : 'text';
  const v = str(cx.val(n, 'value', ''));
  const report = (type) => (e) => cx.emit(n, type, { value: e.target.value });
  const ime = composing(n, cx);
  const key = (e) => {
    if (e.key === 'Enter' && !e.isComposing && kind !== 'multiline') { e.preventDefault(); cx.emit(n, 'submit', { value: e.target.value }); }
  };
  const ph = str(p.placeholder) || nothing;
  const common = { dis: !!p.disabled };
  const files = kind === 'multiline' ? pasteFiles(n, cx) : null; // D419: a pasted or dropped file goes to the screen's `attach` button
  const input = kind === 'multiline'
    ? html`<textarea class="f-input" rows="3" placeholder=${ph} ?disabled=${common.dis} .value=${ime.value(v)}
        @input=${ime.input} @compositionstart=${ime.start} @compositionend=${ime.end} @change=${report('change')}
        @paste=${files.paste} @drop=${files.drop} @dragover=${files.over}></textarea>`
    : html`<input class="f-input" type=${INPUT[kind]} placeholder=${ph} ?disabled=${common.dis} .value=${ime.value(v)}
        inputmode=${kind === 'number' ? 'decimal' : nothing} enterkeyhint=${p.submit ? str(p.submit) : nothing}
        autocomplete=${kind === 'secure' ? 'new-password' : 'off'} spellcheck="false" autocapitalize="off"
        @input=${ime.input} @compositionstart=${ime.start} @compositionend=${ime.end} @change=${report('change')} @keydown=${key}>`;
  const inline = !!p.inline && kind !== 'multiline'; // rev 2
  return html`<xb-field data-k=${n.k} class=${cls('field', cx.place === 'group' ? 'cell' : 'free', inline && 'inline', p.error && 'invalid', p.disabled && 'disabled', `k-${kind}`)}>
    <label class="f-wrap">${p.label ? html`<span class="f-label"><span>${p.label}</span>${tipTpl(p.tip, str(p.label), cx)}</span>` : nothing}
      <span class="f-box">${kind === 'search' ? icon('search') : nothing}${input}</span></label>
    ${p.error ? html`<div class="f-error">${p.error}</div>` : p.hint ? html`<div class="f-hint">${p.hint}</div>` : nothing}
  </xb-field>`;
}

function picker(n, cx) {
  const p = P(n);
  if (cx.place === 'menu') return menuPicker(n, cx);
  const named = p.label ? html`<span class="pk-label">${p.label}${tipTpl(p.tip, str(p.label), cx)}</span>` : nothing;
  if (p.style === 'chips') return chips(n, cx, named);
  if (p.style === 'wheel') return wheel(n, cx, named);
  if (p.style === 'sheet') return sheetRow(n, cx, named);
  if (p.style === 'inline' && needsRows(p)) return inlineRows(n, cx, p.label ? html`<div class=${cls('pk-label', cx.place === 'group' && 'cell pk-head')}>${p.label}${tipTpl(p.tip, str(p.label), cx)}</div>` : nothing);
  const opts = (Array.isArray(p.options) ? p.options : []).filter((o) => o && typeof o === 'object');
  const val = cx.val(n, 'value', undefined);
  const idx = opts.findIndex((o) => same(o.value, val));
  const lbl = (o) => str(o.label ?? o.value);
  const choose = (i) => { const o = opts[i]; if (o && !same(o.value, val) && !cx.ui(n.k).acting) cx.act(n, 'change', { value: o.value }); };
  const style = ['menu', 'segmented', 'inline'].includes(p.style) ? p.style : 'menu';
  const place = ['group', 'toolbar', 'controls'].includes(cx.place) ? cx.place : 'free';
  const group = place === 'group';
  if (style === 'segmented') {
    return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-seg', group ? 'cell' : 'free')}>
      ${p.label ? html`<div class="pk-label">${p.label}${tipTpl(p.tip, str(p.label), cx)}</div>` : nothing}
      <div class="seg" role="radiogroup">${opts.map((o, i) => html`<button role="radio" aria-checked=${i === idx ? 'true' : 'false'}
        class=${cls('seg-item', i === idx && 'on')} @click=${() => choose(i)}>${o.icon ? icon(o.icon) : nothing}<span>${lbl(o)}</span></button>`)}</div>
    </xb-picker>`;
  }
  if (style === 'inline') {
    const rows = opts.map((o, i) => html`<button class="cell pk-opt" role="radio" aria-checked=${i === idx ? 'true' : 'false'} @click=${() => choose(i)}>
      ${o.icon ? icon(o.icon, 'pk-oic') : nothing}<span class="pk-ot">${lbl(o)}</span>${i === idx ? icon('check', 'pk-check') : nothing}</button>`);
    return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-inline', group ? 'in-group' : 'free')}>
      ${p.label ? html`<div class=${cls('pk-label', group && 'cell pk-head')}>${p.label}${tipTpl(p.tip, str(p.label), cx)}</div>` : nothing}
      ${group ? rows : html`<div class="group">${rows}</div>`}</xb-picker>`;
  }
  const cur = idx >= 0 ? opts[idx] : null;
  // (.selected, checked against the page: once a person picked, the browser no longer follows the attribute, and an
  // option that goes leaves the first one shown)
  const select = html`<select class="pk-native" aria-label=${str(p.label) || 'choose'} @change=${(e) => choose(Number(e.target.value))}>
    ${idx < 0 ? html`<option value="-1" .selected=${live(true)} hidden></option>` : nothing}
    ${opts.map((o, i) => html`<option value=${i} .selected=${live(i === idx)}>${lbl(o)}</option>`)}</select>`;
  return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-menu', `in-${place}`, group && 'cell')}>
    ${p.label && place !== 'toolbar' && place !== 'controls' ? html`<span class="pk-label">${p.label}${tipTpl(p.tip, str(p.label), cx)}</span>` : nothing}
    <span class="pk-val">${cur?.icon ? icon(cur.icon) : nothing}<span>${cur ? lbl(cur) : '—'}</span>${icon('ui-updown', 'pk-ud')}</span>
    ${select}
  </xb-picker>`;
}

function menu(n, cx) {
  const p = P(n);
  const place = cx.place === 'screen' ? 'free' : cx.place;
  const label = str(p.label);
  const iconOnly = place === 'toolbar' && p.icon;
  if (cx.on(n, 'tap') && place !== 'menu') return pressMenu(n, cx, place, label, iconOnly);
  if (place === 'menu') { // rev 2: a submenu — its items replace the popover's
    return html`<xb-menu data-k=${n.k} class="menu in-menu">
      <button class="btn b-menu r-default menu-btn" aria-haspopup="menu" ?disabled=${!!p.disabled} @click=${(e) => cx.v.openMenu(n, e.currentTarget, true)}>
        <span class="b-label">${label}</span>${icon(p.icon || 'forward')}</button></xb-menu>`;
  }
  return html`<xb-menu data-k=${n.k} class=${cls('menu', `in-${place}`, place === 'group' && 'cell')}>
    <button class=${cls('btn', `b-${place}`, menuLook(p), 'menu-btn')} ?disabled=${!!p.disabled} aria-haspopup="menu" aria-label=${iconOnly ? label || 'More' : nothing}
      @click=${(e) => cx.v.openMenu(n, e.currentTarget)}>
      ${p.icon ? icon(p.icon) : nothing}${iconOnly || !label ? nothing : html`<span class="b-label">${label}</span>`}
      ${place === 'toolbar' ? nothing : icon('ui-updown', 'menu-ud')}
    </button></xb-menu>`;
}

// rev 3: a menu's `role` and `style`, as a button's
const menuLook = (p) => cls(`r-${['primary', 'secondary'].includes(p.role) ? p.role : 'default'}`, ['filled', 'tinted', 'bordered', 'plain'].includes(p.style) && `s-${p.style}`);

// pressMenu: a menu the tile hears taps on (rev 3) — a tap is a button's, a
// press held (or the other mouse button) opens the menu.
function pressMenu(n, cx, place, label, iconOnly) {
  const p = P(n), u = cx.ui(n.k);
  const open = (el) => { u.held = true; cx.v.openMenu(n, el); };
  const stop = () => { clearTimeout(u.press); };
  return html`<xb-menu data-k=${n.k} class=${cls('menu', 'taps', `in-${place}`, place === 'group' && 'cell')}>
    <button class=${cls('btn', `b-${place}`, menuLook(p))} ?disabled=${!!p.disabled} aria-haspopup="menu" aria-label=${iconOnly ? label || 'More' : nothing}
      @pointerdown=${(e) => { const el = e.currentTarget; u.held = false; stop(); if (!e.button) u.press = setTimeout(() => open(el), 450); }}
      @pointerup=${stop} @pointerleave=${stop} @contextmenu=${(e) => { e.preventDefault(); stop(); open(e.currentTarget); }}
      @click=${() => { stop(); if (u.held) u.held = false; else cx.emit(n, 'tap', {}); }}>
      ${p.icon ? icon(p.icon) : nothing}${iconOnly || !label ? nothing : html`<span class="b-label">${label}</span>`}
    </button></xb-menu>`;
}

export const CONTROLS = { button, toggle, field, picker, menu };

// overlays(view): the view's one transient overlay, drawn above everything.
export function overlays(view) {
  const o = view._overlay;
  if (!o) return nothing;
  if (o.kind === 'confirm') {
    const c = o.opts;
    return html`<div class="ov">
      <div class="ov-scrim" @click=${() => view.closeOverlay(false)}></div>
      <div class="as" role="alertdialog" aria-label=${str(c.title) || 'Confirm'}>
        <div class="as-group">
          ${c.title || c.message ? html`<div class="as-head">${c.title ? html`<div class="as-t">${c.title}</div>` : nothing}${c.message ? html`<div class="as-m">${c.message}</div>` : nothing}</div>` : nothing}
          <button class=${cls('as-btn', c.destructive && 'danger')} @click=${() => view.closeOverlay(true)}>${str(c.label) || 'OK'}</button>
        </div>
        <button class="as-btn as-cancel" @click=${() => view.closeOverlay(false)}>Cancel</button>
      </div></div>`;
  }
  if (o.kind === 'choices') return choicesTpl(view, o); // a swiped menu (render-lists.js)
  if (o.kind === 'menu') {
    const n = view.find(o.n.k) || o.n;
    const cx = view.cx('menu');
    const pos = o.at.left > o.at.right ? `right:${Math.max(8, o.at.right)}px` : `left:${Math.max(8, o.at.left)}px`;
    return html`<div class="ov">
      <div class="ov-catch" @click=${() => view.closeOverlay()}></div>
      <div class="pop" role="menu" style=${o.at.up ? `bottom:${o.at.up}px;${pos}` : `top:${o.at.top}px;${pos}`}>${n.t === 'picker' ? menuPicker(n, cx, true) : (n.c || []).map((c) => (c.t === 'divider'
        ? html`<div class="pop-sep"></div>` : cx.node(c)))}</div></div>`;
  }
  if (o.kind === 'pick') return pickSheet(view, o);
  if (o.kind === 'tip') { // a `tip`'s words, under its info button (the app's popover)
    const doc = /^\/docs\/[\w./-]+(#[\w-]*)?$/.test(str(o.tip.doc)) ? o.tip.doc : '';
    return html`<div class="ov">
      <div class="ov-catch" @click=${() => view.closeOverlay()}></div>
      <div class="pop poptip" role="note" style=${`top:${o.at.top}px;left:${Math.max(8, Math.min(o.at.left, o.at.width - 288))}px`}>${str(o.tip.text)}
        ${doc ? html`<a href=${doc} target="_blank" rel="noopener noreferrer">Learn more</a>` : nothing}</div></div>`;
  }
  if (o.kind === 'files') return fileViewer(view, o); // D419: a file of the tile's, large
  if (o.kind === 'image') {
    const url = view.image(o.src), low = o.low ? view.image(o.low) : '';
    return html`<div class="ov ov-img" @click=${() => view.closeOverlay()}>${low && !o.there ? html`<img class="low" src=${low} alt="">` : nothing}${url
      ? html`<img class="full" src=${url} alt=${o.alt || ''} style=${low && !o.there ? 'visibility:hidden' : nothing} @load=${() => { o.there = true; view.requestUpdate(); }}>` : nothing}</div>`;
  }
  return nothing;
}

export const CONTROLS_CSS = css`
  xb-button { display: block; min-width: 0; }
  xb-button.cell { padding: 0; }
  .btn { display: flex; align-items: center; justify-content: center; gap: 8px; min-width: 0; text-align: center; }
  .btn:disabled { opacity: 0.4; }
  .btn.busy:disabled { opacity: 0.75; }
  .btn .spin { color: currentColor; }
  .b-label { overflow: hidden; text-overflow: ellipsis; }
  /* free: prominent, full width */
  .b-free { width: 100%; min-height: 50px; padding: 0 20px; border-radius: var(--xb-radius); font: var(--xb-font-headline);
    background: color-mix(in srgb, var(--xb-accent) 16%, transparent); color: var(--xb-accent-text); }
  .b-free.r-primary { background: var(--xb-accent); color: var(--xb-on-accent); }
  .b-free.r-destructive { background: color-mix(in srgb, var(--xb-danger) 14%, transparent); color: var(--xb-danger); }
  .b-free.r-plain { background: none; min-height: 44px; }
  .b-free:not(:disabled):active { filter: brightness(0.92); }
  xb-stack.h > xb-button, xb-stack.h > xb-menu { flex: 0 1 auto; }
  xb-stack.h .b-free { width: auto; min-height: 36px; padding: 0 14px; border-radius: var(--xb-radius); font: var(--xb-font-subheadline); font-weight: 600; }
  /* group: a cell */
  .b-group { width: 100%; justify-content: flex-start; min-height: 44px; padding: 11px 16px; color: var(--xb-accent-text); text-align: left; }
  .b-group.r-primary { font-weight: 600; }
  .b-group.r-destructive { color: var(--xb-danger); }
  .b-group.r-secondary, .b-group.r-plain, .b-group.r-default { font-weight: 400; }
  .b-group:not(:disabled):active { background: var(--xb-fill); }
  .b-group .spin { margin-left: auto; order: 2; }
  /* toolbar: bare */
  .b-toolbar { min-width: 36px; height: 36px; padding: 0 8px; border-radius: 18px; color: var(--xb-accent-text); font: var(--xb-font-body); }
  .b-toolbar.r-primary { font-weight: 600; }
  .b-toolbar.r-destructive { color: var(--xb-danger); }
  .b-toolbar .ic { width: calc(var(--xb-icon) + 2px); height: calc(var(--xb-icon) + 2px); }
  /* actions: compact pills */
  .b-actions { height: 32px; padding: 0 13px; border-radius: 16px; font: var(--xb-font-subheadline); font-weight: 600; background: var(--xb-fill); color: var(--xb-text); gap: 5px; }
  .b-actions .ic { width: 16px; height: 16px; stroke-width: 2.4; }
  .b-actions.r-primary { background: var(--xb-accent); color: var(--xb-on-accent); }
  .b-actions.r-destructive { background: color-mix(in srgb, var(--xb-danger) 15%, transparent); color: var(--xb-danger); }
  .b-actions.r-secondary { background: color-mix(in srgb, var(--xb-accent) 16%, transparent); color: var(--xb-accent-text); }
  /* menu items */
  .b-menu { width: 100%; justify-content: space-between; padding: 11px 16px; min-height: 44px; text-align: left; }
  .b-menu.r-destructive { color: var(--xb-danger); }
  .b-menu:active { background: var(--xb-fill); }
  /* rev 3 (D350): a look of its own, whatever the place; s: compact */
  .btn.s-filled { background: var(--xb-accent); color: var(--xb-on-accent); box-shadow: none; }
  .btn.s-filled.r-destructive { background: var(--xb-danger); color: var(--xb-on-danger); }
  .btn.s-tinted { background: color-mix(in srgb, var(--xb-accent) 16%, transparent); color: var(--xb-accent-text); box-shadow: none; }
  .btn.s-tinted.r-destructive { background: color-mix(in srgb, var(--xb-danger) 14%, transparent); color: var(--xb-danger); }
  .btn.s-bordered { background: none; color: var(--xb-accent-text); box-shadow: inset 0 0 0 1px currentColor; }
  .btn.s-bordered.r-destructive { color: var(--xb-danger); }
  .btn.s-plain { background: none; color: var(--xb-accent-text); box-shadow: none; }
  .btn.s-plain.r-destructive { color: var(--xb-danger); }
  .btn.z-s { min-height: 28px; height: auto; padding: 3px 10px; font: var(--xb-font-footnote); font-weight: 600; gap: 5px; border-radius: var(--xb-radius); }
  .btn.z-s .ic, .btn.z-s .spin { width: 14px; height: 14px; }
  /* rev 6: \`tone\` */
  .tn-muted { --tn: var(--xb-muted); } .tn-accent { --tn: var(--xb-accent); } .tn-ok { --tn: var(--xb-ok); } .tn-warn { --tn: var(--xb-warn); } .tn-danger { --tn: var(--xb-danger); }
  .btn.tn { color: var(--tn); }
  .btn.tn.b-free, .btn.tn.s-tinted { background: color-mix(in srgb, var(--tn) 16%, transparent); }
  .btn.tn.b-free.r-primary, .btn.tn.b-actions.r-primary, .btn.tn.s-filled { background: var(--tn); color: var(--xb-on-accent); }
  .btn.tn.b-free.r-plain, .btn.tn.s-plain, .btn.tn.s-bordered { background: none; color: var(--tn); }
  /* a small button stays small beside other things too (the app's .small control: 28 pt) */
  xb-stack.h .b-free.z-s { min-height: 28px; padding: 3px 10px; font: var(--xb-font-footnote); font-weight: 600; }
  xb-button.small { align-self: flex-start; }
  xb-stack.h > xb-button.small .b-free, xb-grid > xb-button.small .b-free { width: auto; }
  /* dock chips (composer) */
  .b-dock, .b-chips { height: 30px; padding: 0 12px; border-radius: var(--xb-radius); font: var(--xb-font-footnote); font-weight: 600; background: var(--xb-surface2); color: var(--xb-text); }

  /* a composer's own controls (composer rev 3): small, on one line, the ring at the end */
  .b-controls { min-height: 32px; padding: 0 6px; gap: 5px; font: var(--xb-font-footnote); font-weight: 500; color: var(--xb-muted); white-space: nowrap; }
  .b-controls .ic, .pk-menu.in-controls .pk-val .ic { width: 15px; height: 15px; }
  .btn .ring { width: 18px; height: 18px; }
  xb-button.gauged.in-controls { margin-left: auto; }
  .tipb { display: inline-flex; align-items: center; justify-content: center; flex: none; width: 28px; height: 28px; margin: -6px 0; color: var(--xb-muted); vertical-align: middle; }
  .tipb .ic { width: 16px; height: 16px; }

  xb-toggle { display: flex; align-items: center; gap: 12px; }
  xb-toggle.cell { padding-top: 7px; padding-bottom: 7px; }
  xb-toggle.free { padding: 4px 0; }
  xb-toggle > .tipb { margin-left: -8px; margin-right: auto; }
  xb-toggle:has(> .tipb) > .tg-label { flex: 0 1 auto; }
  .tg-label { flex: 1; min-width: 0; cursor: pointer; overflow-wrap: anywhere; }
  .switch { position: relative; flex: none; width: 51px; height: 31px; border-radius: 16px; background: var(--xb-fill); transition: background 0.2s; }
  .switch.on { background: var(--xb-ok); }
  .knob { position: absolute; top: 2px; left: 2px; width: 27px; height: 27px; border-radius: 50%; background: var(--xb-knob);
    box-shadow: var(--xb-knob-shadow); transition: transform 0.2s; }
  .switch.on .knob { transform: translateX(20px); }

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
  .k-secure .f-input:not(:placeholder-shown) { letter-spacing: 1.5px; }
  xb-field.free .f-label { padding: 0 4px 4px; }
  xb-field.free .f-box { background: var(--xb-surface); border-radius: var(--xb-radius); padding: 11px 12px; box-shadow: inset 0 0 0 0.5px var(--xb-separator); }
  xb-field.invalid .f-box { box-shadow: inset 0 0 0 1px var(--xb-danger); }
  xb-field.cell.invalid .f-box { box-shadow: none; }
  .f-hint, .f-error { font: var(--xb-font-footnote); color: var(--xb-muted); margin-top: 4px; }
  .f-error { color: var(--xb-danger); }
  xb-field.free .f-hint, xb-field.free .f-error { padding: 0 4px; }

  xb-picker { display: block; min-width: 0; }
  .pk-menu { position: relative; display: flex; align-items: center; gap: 12px; }
  /* the label wraps between words, never inside one; the value gives way first (ellipsis), as iOS does */
  .pk-menu .pk-label { flex: 0 1 auto; min-width: min-content; max-width: 62%; overflow-wrap: break-word; }
  .pk-val { display: flex; flex: 1 1 0; justify-content: flex-end; align-items: center; gap: 4px; min-width: 0; margin-left: auto; color: var(--xb-muted); text-align: right; }
  .pk-val > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pk-ud { width: 15px; height: 15px; flex: none; }
  .pk-native { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: pointer; font-size: 16px; }
  .pk-menu.in-free { background: var(--xb-surface); border-radius: var(--xb-radius); padding: 11px 12px; }
  .pk-menu.in-toolbar { padding: 0 8px; height: 36px; }
  .pk-menu.in-controls { padding: 0 6px; height: 32px; }
  .pk-menu.in-controls .pk-val { flex: 0 1 auto; margin: 0; font: var(--xb-font-footnote); font-weight: 500; }
  .pk-menu.in-toolbar .pk-val { color: var(--xb-accent-text); font-weight: 600; max-width: 204px; } /* 170px before D305's wider type */
  .pk-label { font: inherit; letter-spacing: inherit; }
  .pk-seg .pk-label, .pk-inline .pk-label { font: var(--xb-font-footnote); color: var(--xb-muted); padding: 0 4px 6px; }
  .pk-seg.cell .pk-label { padding: 0 0 6px; }
  .pk-inline .pk-label.pk-head { min-height: 0; padding: 10px 16px 6px; }
  .pk-seg.cell { padding-top: 8px; padding-bottom: 8px; }
  .pk-seg .seg-item .ic { width: 16px; height: 16px; }
  .pk-inline.in-group { display: contents; }
  .pk-opt { display: flex; align-items: center; gap: 12px; width: 100%; text-align: left; }
  .pk-ot { flex: 1; min-width: 0; }
  .pk-oic { color: var(--xb-accent-text); }
  .pk-check { color: var(--xb-accent-text); stroke-width: 2.6; }

  xb-menu { display: block; min-width: 0; }
  xb-menu.cell { padding: 0; }
  .menu-ud { width: 15px; height: 15px; opacity: 0.8; }
  .b-group.menu-btn { justify-content: flex-start; }
  .b-group.menu-btn .menu-ud { margin-left: auto; }
`;

export const OVERLAY_CSS = css`
  .ov { position: absolute; inset: 0; z-index: 50; }
  .ov-scrim { position: absolute; inset: 0; background: var(--xb-scrim); animation: xb-fade 0.18s ease-out; }
  .ov-catch { position: absolute; inset: 0; }
  .as { position: absolute; left: 8px; right: 8px; bottom: 12px; display: flex; flex-direction: column; gap: 8px; animation: xb-rise 0.22s cubic-bezier(0.2, 0.9, 0.3, 1); }
  .as-group { background: var(--xb-surface); border-radius: 14px; overflow: hidden; }
  .as-head { padding: 14px 16px 12px; text-align: center; border-bottom: 0.5px solid var(--xb-separator); }
  .as-t { font: var(--xb-font-footnote); font-weight: 600; color: var(--xb-muted); }
  .as-m { font: var(--xb-font-footnote); color: var(--xb-muted); margin-top: 2px; }
  .as-btn { width: 100%; min-height: 56px; font: var(--xb-font-title-3); color: var(--xb-accent-text); }
  .as-btn.danger { color: var(--xb-danger); }
  .as-cancel { background: var(--xb-surface); border-radius: 14px; font-weight: 600; }
  .pop { position: absolute; min-width: 220px; max-width: calc(100% - 16px); background: var(--xb-surface); border-radius: 13px;
    box-shadow: var(--xb-shadow), 0 0 0 0.5px var(--xb-separator); overflow: hidden; animation: xb-fade 0.12s ease-out; }
  .pop xb-button + xb-button { border-top: 0.5px solid var(--xb-separator); }
  .poptip { width: 280px; padding: 10px 12px; font: var(--xb-font-footnote); color: var(--xb-text); }
  .poptip a { display: block; margin-top: 6px; color: var(--xb-accent-text); font-weight: 600; text-decoration: none; }
  .pop-sep { height: 8px; background: var(--xb-fill); }
  .ov-img { background: var(--xb-lightbox); display: flex; align-items: center; justify-content: center; cursor: zoom-out; }
  .ov-img img { max-width: 100%; max-height: 100%; object-fit: contain; }
  .ov-img .low { position: absolute; inset: 0; width: 100%; height: 100%; }
`;
