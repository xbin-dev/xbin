// classes.js — agent classes (D116) on the web: the composer's class picker
// (icon + name; each class's description in its menu; only the classes you
// may use — GET /classes; your last pick is your default), the options of the
// "new chat with options" dialog, an automation's class. The managers' editor
// is Settings → Classes (settings-classes.js). What they say and send is
// model/classes.js; the native view draws the same from native/classes.js.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import * as C from './model/classes.js';

// hasIcon: the glyphs /vendor/bx-icons.js draws (D184); an xbind from before
// them serves none, and a class's emoji then shows as its admin typed it.
let hasIcon = () => false;
try { ({ hasIcon } = await import('/vendor/bx-icons.js')); } catch { /* an older xbind: emoji as typed */ }

// clsIcon: a class's icon before its name — the glyph its emoji names
// (model/classes.js glyph), else the emoji as its admin typed it; nothing
// for a class with neither. r: a row, a picker, a badge ({glyph, icon}).
export const clsIcon = (r) => (r && r.glyph && hasIcon(r.glyph) ? html`<bx-icon name=${r.glyph}></bx-icon>`
  : r && r.icon ? html`<span class="emo">${r.icon}</span> ` : nothing);
const warnIcon = html`<bx-icon name="warning"></bx-icon>`;

// --- the composer's picker -------------------------------------------------------------

/**
 * makeClassPicker draws the picker into host (the composer's #cpick): a
 * button (#tset — the old lane toggle's place) that opens the classes as a
 * menu. It shows at home only: a conversation's class is fixed, and the top
 * bar says it.
 */
export function makeClassPicker(app, host) {
  let open = false;
  let v = null;
  const act = {
    toggle: () => { open = !open; paint(v); },
    close: () => { open = false; paint(v); },
    pick: (id) => { open = false; app.pickClass(id); paint(v); },
  };
  function paint(view) {
    v = view;
    const p = C.classPicker(v, app.classes, app.classId);
    // a coding agent answering new chats resolves the class itself (D147; model/app.js newClassId)
    const shown = p.shown && !app.harness.picked();
    if (!shown) open = false;
    host.hidden = !shown;
    // the menu opens above the button, kept inside the window
    const w = Math.min(340, innerWidth - 16);
    const left = open ? Math.min(0, innerWidth - 8 - w - host.getBoundingClientRect().left) : 0;
    render(shown ? pickerTpl(p, open, act, `width:${w}px;left:${left}px`) : nothing, host);
  }
  return { paint, get open() { return open; }, close: () => { if (open) act.close(); } };
}

function pickerTpl(p, open, act, place) {
  return html`<button class="btn ghost clsbtn ${p.mixed ? 'mixed' : ''}" id="tset" title=${p.title}
      aria-haspopup="menu" aria-expanded=${open ? 'true' : 'false'} @click=${act.toggle}>
      <span class="ic">${clsIcon(p)}</span><span class="nm">${p.name}</span><span class="car"><bx-icon name="caret-down"></bx-icon></span></button>
    ${open ? html`<div class="mback" @click=${act.close}></div>
      <div class="clsmenu" role="menu" aria-label="Class for new chats" style=${place}>
        <div class="clshd">Class for new chats — fixed once a chat starts</div>
        ${p.rows.map((r) => html`<div class="mi ${r.on ? 'on' : ''}" role="menuitemradio" aria-checked=${r.on ? 'true' : 'false'}
            data-class=${r.value} @click=${() => act.pick(r.value)}>
          <span class="ic">${clsIcon(r)}</span>
          <span class="tx"><b>${r.name}</b>${r.managers ? html` <span class="badge">managers</span>` : nothing}
            ${r.description ? html`<span class="ds">${r.description}</span>` : nothing}
            ${r.mixed ? html`<span class="ds warn">${warnIcon}${C.MIXED}</span>` : nothing}</span>
          <span class="ck">${r.on ? html`<bx-icon name="check"></bx-icon>` : nothing}</span></div>`)}
      </div>` : nothing}`;
}

// classOptionsTpl: the classes as <option>s (the new-chat dialog's select).
export const classOptionsTpl = (app, value) => html`${C.pickerRows(app.classes, value).map((r) =>
  html`<option value=${r.value} ?selected=${r.on} title=${r.description}>${r.label}${r.mixed ? ` — ${C.MIXED}` : ''}</option>`)}`;

// classFieldTpl: an automation form's class select (model/classes.js choices
// rows; name tags it data-cls) with what the picked class is for under it.
export function classFieldTpl(label, rows, pick, { disabled = false, name = 'class', title = '' } = {}) {
  const cur = rows.find((r) => r.on);
  return html`<div class="field"><label>${label}</label>
    <select data-cls=${name} ?disabled=${disabled} title=${title} @change=${(e) => pick(e.target.value)}>
      ${rows.map((r) => html`<option value=${r.value} ?selected=${r.on} title=${r.description}>${r.label}</option>`)}</select>
    ${cur && (cur.description || cur.mixed) ? html`<div class="muted small">${cur.description}
      ${cur.mixed ? html`<span class="badge clswarn" title=${C.MIXED_WHY}>${warnIcon}${C.MIXED}</span>` : nothing}</div>` : nothing}</div>`;
}

// clsBadgeTpl: an automation's class on its card and detail (model/classes.js ofAutomation).
export const clsBadgeTpl = (c) => html`<span class="badge" data-cls=${c.id} title=${c.known ? `runs in the ${c.name} class` : `runs in ${c.id} (${c.lane} lane)`}>${clsIcon(c)}${c.name}</span>${
  c.mixed ? html` <span class="badge clswarn" title=${C.MIXED_WHY}>${warnIcon}${c.warn}</span>` : nothing}`;
