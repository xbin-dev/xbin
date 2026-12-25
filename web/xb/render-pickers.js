/**
 * xb/render-pickers.js — a picker's rev 4 in the reference renderer (D419;
 * docs/native-patterns.md "Screens, menus and pickers"): `chips` (a line
 * that scrolls sideways: a list's filters), `sheet` (a row that opens its
 * options, with a search over more than twelve), `wheel` (a drum), several
 * chosen at once (`multiple`, reported by `select`), an option's detail,
 * badge, tone and section — and a picker's and a toggle's items inside a
 * menu, ticked. render-controls.js draws the styles from before and hands
 * the rest here. What decides (sections, the search, the words of several)
 * is xb/controls-model.js, the app's PickerModel the same.
 */
import { css, live, repeat } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, icon, str, tone } from '/vendor/xb/render-base.js';
import { same, optionLabel, optionSections, filterOptions, toggleValue, chosenWords, SEARCH_PAST } from '/vendor/xb/controls-model.js';

const optionsOf = (p) => (Array.isArray(p.options) ? p.options : []).filter((o) => o && typeof o === 'object' && o.value != null);

// pickerState(n, cx, inMenu) → its options, which are chosen, and what a tap on one sends
export function pickerState(n, cx, inMenu = false) {
  const p = P(n);
  const options = optionsOf(p);
  const multiple = p.multiple === true && (inMenu || ['chips', 'sheet', 'inline'].includes(p.style));
  const v = multiple ? cx.val(n, 'values', []) : cx.val(n, 'value', undefined);
  const chosen = multiple ? (Array.isArray(v) ? v : []) : v == null ? [] : [v];
  const on = (o) => chosen.some((x) => same(x, o.value));
  const tap = (o) => {
    if (p.disabled || cx.ui(n.k).acting) return;
    if (multiple) cx.act(n, 'select', { values: toggleValue(chosen, o.value, options) });
    else if (!on(o)) cx.act(n, 'change', { value: o.value });
  };
  return { p, options, multiple, chosen, on, tap };
}
// needsRows(n): an inline picker the old one can't draw (a detail, a tone, sections, several)
export const needsRows = (p) => p.multiple === true || optionsOf(p).some((o) => o.detail || o.tone || o.section);

const words = (o) => html`<span class="pk-ot">${optionLabel(o)}${o.detail ? html`<span class="pk-od">${str(o.detail)}</span>` : nothing}</span>`;

// one option as a row: icon, label over its detail, its count, a tick
const row = (o, on, multiple, tap, extra = nothing) => html`<button class="cell pk-opt" role=${multiple ? 'checkbox' : 'radio'} aria-checked=${on ? 'true' : 'false'} @click=${tap}>
  ${o.icon ? icon(o.icon, cls('pk-oic', tone(o.tone))) : nothing}${words(o)}${o.badge ? html`<span class="pk-count">${str(o.badge)}</span>` : nothing}
  ${on ? icon('check', 'pk-check') : nothing}${extra}</button>`;

export function chips(n, cx, label) {
  const s = pickerState(n, cx);
  const group = cx.place === 'group';
  return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-chips', group ? 'cell' : 'free')}>
    ${label}
    <div class="fchips" role=${s.multiple ? 'group' : 'radiogroup'} aria-label=${str(s.p.label) || nothing}>${repeat(s.options, (o) => JSON.stringify(o.value), (o) => {
      const on = s.on(o);
      return html`<button class=${cls('fchip', on && 'on', o.tone && `c-${o.tone}`)} role=${s.multiple ? 'checkbox' : 'radio'} aria-checked=${on ? 'true' : 'false'}
        @click=${(e) => { s.tap(o); e.currentTarget.scrollIntoView({ inline: 'nearest', block: 'nearest', behavior: 'smooth' }); }}>
        ${o.icon ? icon(o.icon) : nothing}<span>${optionLabel(o)}</span>${o.badge ? html`<span class="fchip-n">${str(o.badge)}</span>` : nothing}</button>`;
    })}</div></xb-picker>`;
}

export function inlineRows(n, cx, label) {
  const s = pickerState(n, cx);
  const group = cx.place === 'group';
  const secs = optionSections(s.options);
  const rows = secs.map((sec) => html`${sec.title ? html`<div class=${cls('pk-sec', 'cell')}>${sec.title}</div>` : nothing}${
    sec.options.map((o) => row(o, s.on(o), s.multiple, () => s.tap(o)))}`);
  return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-inline', group ? 'in-group' : 'free')}>
    ${label}${group ? rows : html`<div class="group" role=${s.multiple ? 'group' : 'radiogroup'}>${rows}</div>`}</xb-picker>`;
}

export function wheel(n, cx, label) {
  const s = pickerState(n, cx);
  const i = s.options.findIndex(s.on);
  return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-wheel', cx.place === 'group' ? 'cell' : 'free')}>
    ${label}<div class="drum">${[-2, -1, 0, 1, 2].map((d) => {
      const o = s.options[i + d];
      return html`<button class=${cls('drum-o', `d${Math.abs(d)}`)} ?disabled=${!o || !!s.p.disabled} aria-hidden=${d ? 'true' : nothing} tabindex="-1"
        @click=${() => o && s.tap(o)}>${o ? optionLabel(o) : ''}</button>`;
    })}
    <select class="pk-native" aria-label=${str(s.p.label) || 'choose'} ?disabled=${!!s.p.disabled} @change=${(e) => { const o = s.options[Number(e.target.value)]; if (o) s.tap(o); }}
      @wheel=${(e) => { e.preventDefault(); const o = s.options[i + Math.sign(e.deltaY)]; if (o) s.tap(o); }}>
      ${s.options.map((o, j) => html`<option value=${j} .selected=${live(j === i)}>${optionLabel(o)}</option>`)}</select></div></xb-picker>`;
}

export function sheetRow(n, cx, label) {
  const s = pickerState(n, cx);
  const place = ['group', 'toolbar', 'controls'].includes(cx.place) ? cx.place : 'free';
  const cur = s.multiple ? null : s.options.find(s.on);
  const open = () => { if (!s.p.disabled) cx.v.openPick(n, s.chosen); };
  const shown = s.multiple ? chosenWords(s.options, s.chosen) : cur ? optionLabel(cur) : '—';
  return html`<xb-picker data-k=${n.k} class=${cls('picker', 'pk-menu', 'pk-sheet', `in-${place}`, place === 'group' && 'cell', s.p.disabled && 'disabled')}>
    ${place === 'toolbar' || place === 'controls' ? nothing : label}
    <span class="pk-val">${cur?.icon ? icon(cur.icon) : nothing}<span>${shown}</span>${icon(place === 'group' || place === 'free' ? 'forward' : 'ui-updown', 'pk-ud')}</span>
    <button class="pk-native" aria-haspopup="dialog" aria-label=${`${str(s.p.label) ? `${str(s.p.label)}: ` : ''}${shown}`} ?disabled=${!!s.p.disabled} @click=${open}></button>
  </xb-picker>`;
}

// pickSheet(view, o): the options of a `sheet` picker over everything. One:
// a tap chooses and closes. Several: ticked as they are tapped, reported
// once by `select` when it closes (Done, or the tap outside).
export function pickSheet(view, o) {
  const n = view.find(o.n.k) || o.n;
  const p = P(n);
  const options = optionsOf(p);
  const multiple = p.multiple === true;
  const on = (x) => o.chosen.some((v) => same(v, x.value));
  const close = () => {
    view.closeOverlay();
    if (multiple && !same(o.chosen, o.from)) view.act(n, 'select', { values: o.chosen });
  };
  const tap = (x) => () => {
    if (multiple) { o.chosen = toggleValue(o.chosen, x.value, options); view.requestUpdate(); return; }
    view.closeOverlay();
    if (!on(x)) view.act(n, 'change', { value: x.value });
  };
  const hits = filterOptions(options, o.q || '');
  return html`<div class="ov pick-layer" @keydown=${(e) => { if (e.key === 'Escape') close(); }}>
    <div class="ov-scrim" @click=${close}></div>
    <div class="sheet pick-sheet" role="dialog" aria-modal="true" aria-label=${str(p.label) || nothing}>
      <div class="grabber"></div>
      <div class="sheet-bar"><div class="bar-lead">${multiple ? nothing : html`<button class="sheet-x" aria-label="Close" @click=${close}>${icon('xmark')}</button>`}</div>
        <div class="bar-title"><div class="bt">${str(p.label)}</div></div>
        <div class="bar-trail">${multiple ? html`<button class="btn b-toolbar r-primary" @click=${close}>Done</button>` : nothing}</div></div>
      <div class="sheet-body">
        ${options.length > SEARCH_PAST ? html`<div class="search">${icon('search')}<input type="search" placeholder="Search" aria-label="Search" .value=${live(o.q || '')}
          @input=${(e) => { o.q = e.target.value; view.requestUpdate(); }}></div>` : nothing}
        ${optionSections(hits).map((sec) => html`<div class="pick-sec">${sec.title ? html`<div class="sec-head"><div class="sec-title">${sec.title}</div></div>` : nothing}
          <div class="group" role=${multiple ? 'group' : 'radiogroup'}>${sec.options.map((x) => row(x, on(x), multiple, tap(x)))}</div></div>`)}
        ${hits.length ? nothing : html`<div class="pick-none">No matches</div>`}
      </div></div></div>`;
}

// menuPicker(n, cx): a picker's options as a menu's items, ticked, under its
// label; `style="menu"` said in words: a submenu of them.
export function menuPicker(n, cx, inside = false) {
  const s = pickerState(n, cx, true);
  if (s.p.style === 'menu' && !inside) {
    const cur = s.options.find(s.on);
    return html`<xb-picker data-k=${n.k} class="picker in-menu"><button class="btn b-menu r-default menu-btn" aria-haspopup="menu" @click=${(e) => cx.v.openMenu(n, e.currentTarget, true)}>
      <span class="b-label">${str(s.p.label)}${cur ? html`<span class="pk-od">${optionLabel(cur)}</span>` : nothing}</span>${icon('forward')}</button></xb-picker>`;
  }
  return html`<xb-picker data-k=${n.k} class="picker in-menu" role="group" aria-label=${str(s.p.label) || nothing}>
    ${s.p.label ? html`<div class="pop-head">${s.p.label}</div>` : nothing}
    ${optionSections(s.options).map((sec) => html`${sec.title ? html`<div class="pop-head">${sec.title}</div>` : nothing}${sec.options.map((o) => html`<button
      class="btn b-menu r-default tick" role=${s.multiple ? 'menuitemcheckbox' : 'menuitemradio'} aria-checked=${s.on(o) ? 'true' : 'false'}
      @click=${() => { cx.v.closeOverlay(); s.tap(o); }}><span class="tick-i">${s.on(o) ? icon('check') : nothing}</span><span class="b-label">${optionLabel(o)}</span>${o.icon ? icon(o.icon) : nothing}</button>`)}`)}
  </xb-picker>`;
}

// menuToggle(n, cx): a toggle as a menu's item, ticked while it is on.
export function menuToggle(n, cx) {
  const p = P(n);
  const on = !!cx.val(n, 'value', false);
  return html`<xb-toggle data-k=${n.k} class="in-menu"><button class="btn b-menu r-default tick" role="menuitemcheckbox" aria-checked=${on ? 'true' : 'false'} ?disabled=${!!p.disabled}
    @click=${() => { cx.v.closeOverlay(); cx.act(n, 'change', { value: !on }); }}><span class="tick-i">${on ? icon('check') : nothing}</span><span class="b-label">${str(p.label)}</span></button></xb-toggle>`;
}

export const PICKERS_CSS = css`
  /* chips: one line, to the screen's edges, sideways; the chosen one filled */
  .fchips { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; padding: 6px 0; }
  .fchips::-webkit-scrollbar { display: none; }
  .fchip { flex: none; display: flex; align-items: center; gap: 6px; min-height: 32px; padding: 4px 12px; border-radius: var(--xb-radius); white-space: nowrap;
    font: var(--xb-font-subheadline); font-weight: 500; background: var(--xb-surface); color: var(--xb-text); box-shadow: inset 0 0 0 1px var(--xb-border); position: relative; }
  .fchip::after { content: ''; position: absolute; inset: -6px 0; } /* 44 px to a finger */
  .fchip .ic { width: 16px; height: 16px; }
  .fchip-n { font: var(--xb-font-footnote); font-weight: 600; color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .fchip.on { background: var(--c, var(--xb-accent)); color: var(--xb-on-accent); box-shadow: none; font-weight: 600; }
  .fchip.on .fchip-n { color: inherit; }
  .c-ok { --c: var(--xb-ok); } .c-warn { --c: var(--xb-warn); } .c-danger { --c: var(--xb-danger); } .c-muted { --c: var(--xb-muted); }
  .fchip:not(.on) .ic { color: var(--c, var(--xb-accent-text)); }
  .body > xb-picker.pk-chips > .fchips, .body.free > xb-stack.v > xb-picker.pk-chips > .fchips { margin: 0 calc(-1 * var(--xb-margin)); padding-left: var(--xb-margin); padding-right: var(--xb-margin); }
  .body.grouped > xb-picker.pk-chips { margin-bottom: -10px; }
  .pk-chips.cell { padding: 5px 0; }
  .pk-chips.cell > .fchips { padding-left: 16px; padding-right: 16px; }
  .pk-chips > .pk-label { font: var(--xb-font-footnote); color: var(--xb-muted); padding: 0 4px; display: block; }
  .pk-chips.cell > .pk-label { padding: 4px 16px 0; }

  .pk-ot { display: flex; flex-direction: column; }
  .pk-od { display: block; font: var(--xb-font-footnote); color: var(--xb-muted); }
  .pk-count { flex: none; font: var(--xb-font-subheadline); color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .pk-sec.cell { min-height: 0; padding: 12px 16px 4px; font: var(--xb-font-footnote); color: var(--xb-muted); }

  .pk-sheet .pk-ud { width: 16px; height: 16px; }
  button.pk-native { border-radius: 0; }
  .picker.disabled { opacity: 0.5; }
  .pick-layer { display: flex; flex-direction: column; justify-content: flex-end; }
  .pick-sheet { max-height: calc(100% - 12px); }
  .pick-sheet .search { flex: none; }
  .pick-none { text-align: center; padding: 24px 0; color: var(--xb-muted); }

  .pk-wheel > .pk-label { font: var(--xb-font-footnote); color: var(--xb-muted); padding: 0 4px 6px; display: block; }
  .pk-wheel.cell > .pk-label { padding: 0 0 6px; }
  .drum { position: relative; display: flex; flex-direction: column; align-items: stretch; }
  .drum-o { height: 34px; font: var(--xb-font-title-3); color: var(--xb-text); }
  .drum-o.d0 { background: var(--xb-fill); border-radius: var(--xb-radius); }
  .drum-o.d1 { opacity: 0.55; transform: scaleY(0.92); } .drum-o.d2 { opacity: 0.25; transform: scaleY(0.78); }
  .drum > .pk-native { top: 68px; bottom: 68px; height: 34px; }

  .pop-head { padding: 10px 16px 4px; font: var(--xb-font-footnote); color: var(--xb-muted); }
  .b-menu.tick { justify-content: flex-start; gap: 10px; }
  .b-menu.tick > .ic { margin-left: auto; }
  .tick-i { flex: none; width: 18px; height: 18px; } .tick-i .ic { width: 18px; height: 18px; stroke-width: 2.6; }
  .b-menu .pk-od { font: var(--xb-font-footnote); }
  .b-keys { margin-left: auto; color: var(--xb-muted); font: var(--xb-font-subheadline); }
  .pop > :is(xb-button, xb-menu, xb-picker, xb-toggle) + :is(xb-picker, xb-toggle), .pop > :is(xb-picker, xb-toggle) + :is(xb-button, xb-menu) { border-top: 0.5px solid var(--xb-separator); }
  .pop > xb-picker button + button { border-top: 0.5px solid var(--xb-separator); }
`;
