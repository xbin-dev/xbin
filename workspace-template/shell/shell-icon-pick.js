/**
 * shell-icon-pick.js — the emoji a screen, a tab group or a folder has before
 * its name (D348, D434), picked in xbind's picker (/vendor/bx-emoji.js), loaded
 * when it is first asked for. An xbind from before the picker gets a text field.
 */
import { html, nothing } from 'lit';
import { hasIcon } from '/vendor/bx-icons.js';
import { screenIcon } from './modes.js';

/** a tab group's own glyph, a tab with others behind it (an xbind from before it has none: a folder's) */
export const GROUP_ICON = hasIcon('tabs') ? 'tabs' : 'folder';

/** askIcon(s, {value, title, at: {anchor} | {x, y}}, set): set(emoji), or set('') for none; nothing when dismissed. */
export async function askIcon(s, { value = '', title = '', at = {} }, set) {
  const m = await import('/vendor/bx-emoji.js').catch(() => null);
  if (!m?.pickEmoji) { typed(s, { value, title }, set); return; }
  const v = await m.pickEmoji({ ...at, value, title, sheet: !!s._mobile });
  if (v != null && v !== value) set(v);
}

function typed(s, { value, title }, set, error = '') {
  s._iconEdit = { set, title, spec: { title: `Icon for ${title}`, error, fields: [{ name: 'icon', label: 'Emoji', value, placeholder: 'none' }],
    buttons: [{ label: 'Cancel', value: null }, { label: 'Save', value: 'save', primary: true }] } };
  s.requestUpdate();
}
function onTyped(s, { button, values }) {
  const e = s._iconEdit;
  s._iconEdit = null;
  s.requestUpdate();
  if (!e || button !== 'save') return;
  const v = String(values.icon ?? '').trim();
  if (v && !screenIcon({ icon: v })) typed(s, { value: v, title: e.title }, e.set, 'That is not one emoji.'); else e.set(v);
}
export const iconDialogTpl = (s) => (s._iconEdit ? html`<bx-dialog open .spec=${s._iconEdit.spec} @bx-dialog-resolve=${(ev) => onTyped(s, ev.detail)}></bx-dialog>` : nothing);
