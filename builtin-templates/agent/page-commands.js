// page-commands.js — the slash menu over the web's composer, and xbin's own
// commands run from it (D316): typing "/" offers xbin's commands for where
// you are (model/commands.js offerOf: Compact, a new chat like this one,
// Stop, the model and effort pickers, Retry, Learn skill; on a coding
// agent's run its mode and options too) and, on a coding agent's run, the
// commands it advertises — its own command of the same name wins (its
// /compact is sent to it, as before). ↑↓ move, Enter or Tab puts the
// command in the box (as the menu always did), Esc dismisses; Enter on a
// typed command runs it here and sends nothing; "//" or a leading space sends
// the line as a message. What a command came to is said over the composer
// (#cmdsaid, a polite live region); /help draws the list there (#cmdhelp).
//
// The rules and the words are xbind's chat kit's (/vendor/chat/commands.js,
// kit revision 6), loaded guarded (model/commands.js loadKit): on an older
// xbind there are no xbin commands — the menu offers a coding agent's own,
// and a typed "/compact" is a message, exactly as before.
//
// agent.js's send() asks typed(text, clear) first; harness-controls.js's
// ⌘/Ctrl+Enter does too (through ctx.typed). #hctl opens through
// ctx.openHarness (harness-controls.js).
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { matchCommands, slashQuery } from '/vendor/chat/ask.js';
import { ext, ctx } from './web-ext.js';
import { harnessOf, nameOf } from './model/harness.js';
import { slashCommands, slashMatches, slashText, modeConfirm } from './model/harness-ask.js';
import { access } from './model/rules.js';
import { offerOf, agentCommands, run, loadKit } from './model/commands.js';
import { pageComposer } from './page-composer.js';

const $ = (id) => document.getElementById(id);
const MENU_MAX = 12;
const ICON = { ok: 'ok', bad: 'warning', '': 'info' };
const st = { sel: 0, dismissed: null, shown: null, said: null, help: null };
let K = null; // the kit's commands module, once loaded (null: none here)
let slash, said, help;

loadKit().then((m) => { K = m; if (m && ctx.app) ctx.paint(); });

const view = () => ctx.app && ctx.app.session.current();
// the commands where the composer is: none while a page gives the bar a job of its own (a project's coordinator)
const offer = (v) => (K && ctx.app && pageComposer(ctx.app, v) === undefined ? offerOf(ctx.app, v) : []);
const agentOf = (v) => (v ? agentCommands(v) : []);
const menuOf = (v) => (K ? K.commandMenu(offer(v), agentOf(v), { thing: 'conversation' }) : []);

function mount() {
  if (slash) return;
  slash = Object.assign(document.createElement('div'), { id: 'slash', className: 'hslash', hidden: true });
  slash.setAttribute('role', 'listbox');
  slash.setAttribute('aria-label', 'commands');
  said = Object.assign(document.createElement('div'), { id: 'cmdsaid', className: 'cmdsaid' });
  said.setAttribute('role', 'status');
  help = Object.assign(document.createElement('div'), { id: 'cmdhelp', className: 'cmdhelp bxc-help bxc-notice', hidden: true });
  help.setAttribute('role', 'region');
  help.setAttribute('aria-label', 'Commands here');
  document.body.append(slash, said, help);
  $('msg').addEventListener('input', () => { if (st.said) { st.said = null; drawSaid(); } sync(); });
  $('msg').addEventListener('blur', () => setTimeout(() => { if (document.activeElement !== $('msg')) hide(); }, 150));
}

ext.register({
  paint() {
    if (!ctx.app) return;
    mount();
    sync();
    drawSaid();
    drawHelp();
  },
});

// --- the menu ----------------------------------------------------------------------------

function sync() {
  if (!slash) return;
  const v = view();
  const text = $('msg').value;
  let list = null;
  if (K) {
    const q = slashQuery(text);
    list = q == null || $('msg').disabled ? null : matchCommands(menuOf(v), q, MENU_MAX);
  } else { // an xbind before the commands: a coding agent's own, as before
    const h = v ? harnessOf(v) : null;
    list = h && access(v).talk ? slashMatches(slashCommands(h), text) : null;
  }
  if (text !== st.dismissed) st.dismissed = null;
  st.shown = list && list.length && st.dismissed == null ? list : null;
  if (!st.shown) { hide(); return; }
  st.sel = Math.min(st.sel, st.shown.length - 1);
  // over the box, from the composer's left edge: the box itself is narrow beside the pickers on a phone
  const r = $('msg').getBoundingClientRect(), bar = document.querySelector('.composer').getBoundingClientRect();
  const width = Math.max(220, Math.min(bar.width - 24, 560));
  slash.hidden = false;
  slash.style.left = Math.max(8, Math.min(r.left, innerWidth - width - 8)) + 'px';
  slash.style.bottom = (innerHeight - r.top + 4) + 'px';
  slash.style.width = width + 'px';
  render(html`${st.shown.map((c, i) => html`<div class="hsl ${i === st.sel ? 'on' : ''} ${c.disabled ? 'off' : ''}" role="option" aria-selected=${i === st.sel ? 'true' : 'false'}
      aria-disabled=${c.disabled ? 'true' : nothing} data-cmd=${c.name} data-by=${c.xbin ? 'xbin' : 'agent'} @mousedown=${(e) => { e.preventDefault(); pick(c); }}>
    <span class="mono">/${c.name}</span>${c.xbin ? html`<span class="bxc-xb" title="xbin runs this here: it is not sent to the agent">xbin</span>` : nothing}${c.hint ? html` <span class="muted">${c.hint}</span>` : nothing}
    <span class="muted small hsd">${c.disabled ? `not now: ${c.disabled}` : c.description || ''}</span></div>`)}`, slash);
  slash.querySelector('.hsl.on')?.scrollIntoView?.({ block: 'nearest' });
}
function hide() {
  if (!slash || slash.hidden) return;
  slash.hidden = true; st.shown = null; st.sel = 0;
  render(nothing, slash);
}
function pick(c) {
  const m = $('msg');
  m.value = slashText(c);
  m.focus();
  m.setSelectionRange(m.value.length, m.value.length);
  m.dispatchEvent(new Event('input')); // the composer grows; the menu closes (a space follows the name)
}

// The menu's keys, before the composer's own (capture, on the document).
document.addEventListener('keydown', (e) => {
  if (e.target !== $('msg') || e.isComposing || e.keyCode === 229) return;
  const eat = () => { e.preventDefault(); e.stopPropagation(); };
  if (st.shown) {
    const n = st.shown.length;
    if (e.key === 'ArrowDown') { eat(); st.sel = (st.sel + 1) % n; sync(); return; }
    if (e.key === 'ArrowUp') { eat(); st.sel = (st.sel + n - 1) % n; sync(); return; }
    if ((e.key === 'Enter' && !e.shiftKey && !e.metaKey && !e.ctrlKey) || e.key === 'Tab') { eat(); pick(st.shown[st.sel]); return; }
    if (e.key === 'Escape') { eat(); st.dismissed = $('msg').value; hide(); return; }
  }
  if (e.key === 'Escape' && (st.help || st.said)) { eat(); st.help = null; st.said = null; drawHelp(); drawSaid(); }
}, true);

// --- running one -------------------------------------------------------------------------

/**
 * typed(text, clear) → true when the text is an exact xbin command here: it
 * runs (a disabled one is said, /help drawn) and nothing is sent; false —
 * a message (a coding agent's own command too): send it as ever.
 */
export function typed(text, clear = () => {}) {
  const app = ctx.app, v = view();
  if (!K || !app) return false;
  const c = K.commandOf(text, offer(v), agentOf(v));
  if (!c || c.by !== 'xbin') return false;
  st.help = null;
  if (app.attach && app.attach.here(app.place).length) { say(K.SAY.files, 'bad'); return true; }
  if (c.disabled) { say(`/${c.name}: ${c.disabled}`); return true; }
  clear();
  hide();
  if (c.name === 'help') {
    say('');
    st.help = K.helpOf(menuOf(v), { agentName: v && harnessOf(v) ? nameOf(harnessOf(v)) : 'the agent' });
    drawHelp();
    return true;
  }
  say('');
  let opened = false; // a picker took the focus: it keeps it
  run(K, app, v, c, {
    open: (kind) => { opened = openPicker(kind, v); },
    returned: (t) => { const m = $('msg'); m.value = [t, m.value].filter(Boolean).join('\n\n'); m.dispatchEvent(new Event('input')); },
    sure: async (name, mode) => confirm(modeConfirm(name, mode)),
  }).then((r) => { if (r.text) say(r.text, r.tone); ctx.paint(); if (!opened) $('msg').focus(); });
  return true;
}
ctx.typed = typed;

// /model, /effort, /mode without a name: the picker opens where it is — the model's <select>, the effort chip,
// a coding agent's #hctl (its mode and options)
// (→ whether one opened)
function openPicker(kind, v) {
  if (v && harnessOf(v)) { if (ctx.openHarness) ctx.openHarness(); return !!ctx.openHarness; }
  if (kind === 'effort') { const b = $('echip')?.querySelector('button'); if (b) b.click(); return !!b; }
  const sel = $('msel');
  if (!sel || sel.hidden) return false;
  sel.focus();
  try { sel.showPicker?.(); } catch { /* no gesture to open it from: focused, the arrow keys pick */ }
  return true;
}

function say(text, tone = '') { st.said = text ? { text, tone } : null; drawSaid(); }

// where the floating lines sit: over the composer, from its left edge
function place(el) {
  const r = document.querySelector('.composer').getBoundingClientRect();
  el.style.left = (r.left + 12) + 'px';
  el.style.bottom = (innerHeight - r.top + 4) + 'px';
  el.style.maxWidth = Math.max(220, r.width - 24) + 'px';
}

function drawSaid() {
  if (!said) return;
  const s = st.said;
  if (!s) { render(nothing, said); said.classList.remove('on'); return; }
  place(said);
  said.classList.add('on');
  render(html`<div class="bxc-notice bxc-line ${s.tone === 'bad' ? 'bxc-bad' : ''}" data-tone=${s.tone || 'info'}><bx-icon class="bxc-ng" name=${ICON[s.tone] || 'info'}></bx-icon><span>${s.text}</span></div>`, said);
}

function drawHelp() {
  if (!help) return;
  const h = st.help;
  help.hidden = !h;
  if (!h) { render(nothing, help); return; }
  place(help);
  render(html`<div class="bxc-hh"><b>${h.title}</b><button class="bxc-qx" type="button" title="close the list (Esc)" aria-label="close the list"
      @click=${() => { st.help = null; drawHelp(); $('msg').focus(); }}><bx-icon name="xmark"></bx-icon></button></div>
    <dl>${h.rows.map((r) => html`<dt data-cmd=${r.name} data-by=${r.by === 'xbin' ? 'xbin' : 'agent'} class=${r.disabled ? 'bxc-off' : ''}><b>/${r.name}</b>${r.also.map((a) => html`<b class="bxc-also">/${a}</b>`)}${r.by === 'xbin' ? html`<span class="bxc-xb">xbin</span>` : nothing}</dt>
      <dd>${r.text}${r.disabled ? html`<span class="bxc-why">Not now: ${r.disabled}.</span>` : nothing}</dd>`)}</dl>
    ${h.others ? html`<div class="bxc-hesc">${h.others}</div>` : nothing}<div class="bxc-hesc">${h.escape}</div>`, help);
}

/** commandsTestApi(): what the browser tests read. */
export const commandsTestApi = () => ({ kit: !!K, said: st.said ? st.said.text : '', help: st.help ? st.help.rows.map((r) => r.name) : null, menu: st.shown ? st.shown.map((c) => c.name) : null });
globalThis.agentCommands = { testApi: commandsTestApi };

const style = document.createElement('style');
style.textContent = `
  .hslash { position: fixed; z-index: 30; background: var(--bx-panel); border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); padding: 4px 0;
    box-shadow: var(--bx-shadow-pop); max-height: 40vh; overflow: auto; }
  .hslash .hsl { padding: 4px 12px; cursor: pointer; display: flex; gap: 8px; align-items: baseline; white-space: nowrap; }
  .hslash .hsl.on { background: var(--bx-selection); color: var(--bx-selection-text); }
  .hslash .hsl.off .mono { color: var(--bx-muted); }
  .hslash .hsl .bxc-xb { align-self: center; }
  .hslash .hsd { overflow: hidden; text-overflow: ellipsis; }
  .cmdsaid, .cmdhelp { position: fixed; z-index: 29; box-sizing: border-box; }
  .cmdsaid:not(.on) { display: none; }
  .cmdsaid .bxc-notice { margin: 0; padding: 2px 8px; background: var(--bx-panel-2); border: 1px solid var(--bx-border); border-radius: var(--bx-radius); }
  .cmdhelp { width: min(560px, calc(100vw - 24px)); box-shadow: var(--bx-shadow-pop); }
  .cmdhelp[hidden] { display: none; }
`;
document.head.append(style);
