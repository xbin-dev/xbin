// conv-panel.js — This conversation: what belongs to the open conversation
// and to no other (D413), its Files and its Memory, in a panel of its own at
// the page's right edge under the head. Beside the transcript from 920 px
// (it takes room, never covers the composer or an approval), over it on a
// narrower page, the page's whole width on a phone.
//
// It follows the open conversation and closes with it (going home, a page,
// its deletion). Who shares the room with it:
//   - the Coding agents dock (harness-board.js) is the same side of the
//     page: one of the two at a time, the last one opened;
//   - the render pane and the runs view are the transcript's column: they
//     share it between themselves and never the panel's, and where the panel
//     lies over that column it goes when one of them is opened.
//
//   makePanel({app, session, rawBlob, openPreview, openLarge, written, closePreview, preview, paint})
//     open(tab, from) · toggle(tab, from) · close() · openFile(path)
//     focus(path)  the keys are the panel's: on that file in its list, else on
//                  its tab; closed: on what opened it
//     shown, tab, over; draw(v) with the page's paint
import { html, nothing, render, repeat } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { access, topBar } from './model/rules.js';
import { busy } from './model/fold.js';
import { runApi } from './model/home-api.js';
import { makeFiles } from './conv-files.js';
import { keeping } from './file-says.js';
import { closeDock, dockTab } from './harness-board.js';

const narrow = globalThis.matchMedia ? matchMedia('(max-width: 919px)') : { matches: false };
const REREAD = 700; // ms: what the agent does is read again at most this often

export function makePanel({ app, session, rawBlob, openPreview, openLarge, written, closePreview, preview, paint }) {
  const el = document.getElementById('conv');
  let shown = false, tab = 'files', run = null, from = null;
  let mem = null, memErr = '', saved = ''; // the memory blocks, null until read; the key just saved
  let seen = '', timer = 0, wasBusy = null; // what the open run had done when it was last read

  const files = makeFiles({ app, rawBlob, closePreview, preview, written,
    openPreview: (...a) => { if (over()) close(); openPreview(...a); },
    // (the panel goes once the view has moved out of it: a document's frame that is out of the page begins anew)
    openLarge: (f, view, draft) => { const lies = over(); openLarge(f, run, view, draft); if (lies) close(); },
    // (a list just read is the head's count too)
    changed: (list) => { if (list && run != null) session.tell(run, { files: list }); else paint(); } });
  const over = () => shown && narrow.matches;

  function follow(id) {
    run = id; mem = null; memErr = ''; saved = ''; seen = '';
    files.reset(id);
  }
  async function readMemory() {
    const id = run;
    let m = null, err = '';
    try { m = (await actions.memory(id)) || {}; } catch (e) { err = e.message; }
    if (run !== id) return;
    memErr = err;
    if (m) { mem = m; session.tell(id, { memory: m }); } else paint();
  }
  const read = () => (tab === 'memory' ? readMemory() : files.load());

  function open(t = tab, by = null) {
    const v = session.current();
    if (!v) return;
    closeDock();
    if (!shown) from = by || document.activeElement;
    shown = true; tab = t;
    if (run !== v.run.id) follow(v.run.id);
    paint();
    read();
    el.querySelector('[role=tab][aria-selected=true]')?.focus({ preventScroll: true });
  }
  function close() {
    if (!shown) return;
    shown = false;
    const back = el.contains(document.activeElement) ? from : null;
    paint();
    back?.focus?.({ preventScroll: true });
  }

  // --- memory ------------------------------------------------------------------------------------

  const setKey = async (k, value) => {
    try { await actions.setMemory(run, k, value); saved = k; } catch (e) { memErr = e.message; paint(); return; }
    await readMemory();
  };
  async function del(k) {
    if (!confirm(`Delete "${k}" from its memory?`)) return;
    try { await actions.deleteMemory(run, k); } catch (e) { alert(e.message); return; }
    readMemory();
  }
  function add() {
    const k = el.querySelector('#mk'), v = el.querySelector('#mv');
    if (!k.value.trim()) { k.focus(); return; }
    setKey(k.value.trim(), v.value).then(() => { k.value = v.value = ''; });
  }
  function memoryTpl(can) {
    if (!mem) return memErr ? html`<div class="err cvpad">${memErr}</div>` : html`<div class="empty cvload">Loading…</div>`;
    const keys = Object.keys(mem);
    return html`<div class="cvmem">
      ${memErr ? html`<div class="err">${memErr}</div>` : nothing}
      ${keys.length ? repeat(keys, (k) => k, (k) => html`<div class="mrow" data-key=${k}>
        <label class="mono">${k}</label>${saved === k ? html`<span class="msaved" role="status"><bx-icon name="check" label="saved"></bx-icon></span>` : nothing}<span class="hsp"></span>
        ${can ? html`<button class="btn ghost btnsm icon" data-del aria-label=${`Delete ${k}`} data-tip="Delete" @click=${() => del(k)}><bx-icon name="trash"></bx-icon></button>` : nothing}
        <textarea data-v rows="1" aria-label=${k} ?readonly=${!can} .value=${String(mem[k] ?? '')} @change=${(e) => setKey(k, e.target.value)}></textarea></div>`)
        : html`<div class="empty">No memory yet</div>`}
      ${can ? html`<div class="madd"><input id="mk" class="mono" placeholder="key" aria-label="New key"><input id="mv" placeholder="value" aria-label="New value" @keydown=${(e) => { if (e.key === 'Enter' && !e.isComposing) add(); }}>
        <button class="btn ghost btnsm icon" id="madd" aria-label="Add" data-tip="Add" @click=${add}><bx-icon name="plus"></bx-icon></button></div>` : nothing}
    </div>`;
  }

  // --- the panel -----------------------------------------------------------------------------------

  function tpl(v) {
    const t = topBar(v, app.convs.find(v.run.rootId || v.run.id), app.me);
    const can = access(v).talk;
    const go = (k) => { if (tab !== k) open(k); };
    const tabTpl = (k, icon, word, n) => html`<button class="cvtab" role="tab" data-conv=${k} aria-selected=${tab === k ? 'true' : 'false'} tabindex=${tab === k ? '0' : '-1'} @click=${() => go(k)}
      @keydown=${(e) => { if (/^Arrow(Left|Right)$/.test(e.key)) { const o = e.currentTarget.parentElement.querySelector('[role=tab][aria-selected=false]'); if (o) { e.preventDefault(); go(o.dataset.conv); } } }}><bx-icon name=${icon}></bx-icon>${word}${n ? html`<span class="n"> ${n}</span>` : nothing}</button>`;
    // (the files stay in the page under the memory: a document's frame that is taken out begins anew, and what was typed
    // in a text can't be undone any more)
    return html`<div class="cvhd"><b class="cvt">${t.title}</b><button class="btn ghost btnsm icon" id="conv-close" aria-label="Close" @click=${close}><bx-icon name="xmark"></bx-icon></button></div>
      <div class="cvtabs" role="tablist">${tabTpl('files', 'file', 'Files', t.files)}${t.memory == null ? nothing : tabTpl('memory', 'database', 'Memory', t.memory)}</div>
      <div class="cvbd" role="tabpanel" data-conv="files" ?hidden=${tab !== 'files'}>${files.tpl(can)}</div>
      ${tab === 'memory' ? html`<div class="cvbd" role="tabpanel" data-conv="memory">${memoryTpl(can)}</div>` : nothing}`;
  }

  // recount: how many files and memory blocks it has now, for the head (nothing else of the view is taken)
  async function recount(id) {
    const p = await runApi(`/runs/${id}/view?limit=1`).catch(() => null);
    if (p && p.files) session.tell(id, { files: p.files, memory: p.memory || {} });
  }

  // draw: with the page's paint. The agent writes files and memory while it works and the stream doesn't say so:
  // what is shown is read again when the run has done something; the head's counts when its turn is over
  function draw(v) {
    if (shown && (!v || dockTab())) { shown = false; follow(null); }
    if (v) {
      const b = busy(v.run.status), k = v.run.id;
      if (wasBusy && wasBusy.id === k && wasBusy.b && !b && !shown) recount(k);
      wasBusy = { id: k, b };
    }
    if (shown) {
      if (run !== v.run.id) { follow(v.run.id); if (tab === 'memory' && topBar(v, null, app.me).memory == null) tab = 'files'; read(); }
      const at = `${v.run.status}:${(v.messages.at(-1) || {}).id}:${(v.steps.at(-1) || {}).seq}`;
      if (seen && at !== seen && !timer) timer = setTimeout(() => { timer = 0; if (shown) read(); }, REREAD);
      seen = at;
    }
    const on = shown && tab === 'files', box = () => el.querySelector('.cvbd');
    files.leaving(box(), on);
    el.hidden = !shown;
    // (what the keys were on may go with what is drawn now: a file's row, the button that was pressed)
    keeping(el, () => { render(shown ? tpl(v) : nothing, el); files.placed(on ? box() : null); }, () => { if (on) files.keysOn(); });
  }

  // Escape in the panel is the panel's; elsewhere the page asks (agent.js: closed first where it lies over the chat)
  el.addEventListener('keydown', (e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); } });

  return {
    open, close, draw,
    toggle: (t, by) => (shown && tab === t ? close() : open(t, by)),
    openFile: (path) => { open('files'); files.open(path); },
    focus(path = '') { if (!shown) from?.focus?.({ preventScroll: true }); else if (!(tab === 'files' && files.rowTo(path))) el.querySelector('[role=tab][aria-selected=true]')?.focus({ preventScroll: true }); },
    get shown() { return shown; }, get tab() { return tab; }, get over() { return over(); },
  };
}
