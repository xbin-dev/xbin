// conv-files.js — the Files of the open conversation, in its panel
// (conv-panel.js): its session files, the store the agent's file_* tools
// write. The tree of their directories (model/file-tree.js), or one list, a
// switch kept per person; a click opens a file in place of it, with the way
// back; and, for several picked or a directory, one zip and one Delete
// (D207).
//
// A file opens as what it is (file-view.js, D442): a workbook as its sheets, a
// PDF as its pages, a picture; large, in the pane beside the chat, which takes
// the view as it stands here. A text that has a view too (a table, a drawing,
// Markdown) goes from one to the other; a view reads its file itself, so the
// text is asked for when it is what one wants to see. What doesn't come says
// why, and is asked for again by itself (file-says.js).
//
// Editable on purpose: fixing a typo and Render is the fastest debug loop
// there is. A save sends back the version that was read, so a write the
// agent made in between comes back as a 409, said with the way on, and
// neither side is lost; what is typed and not saved is kept while the page
// is open, and Save stays beside its view: a table is read by the backend, so
// it shows what was saved, and the words say so. A viewer reads and downloads.
import { html, nothing, repeat } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { dropped, makeAsks } from './model/asks.js';
import { whoReads } from './model/docs.js';
import { zipName } from './model/report-links.js';
import { openMenu, SEP } from './menu.js';
import { fileTree, hasDirs, toggled } from './model/file-tree.js';
import { loadImage } from './page-media.js';
import { both, fileIcon, pause, said, scaled, viewOf } from './model/file-views.js';
import { BROKEN, ground, makeView, style } from './file-view.js';
import { ended, failure, saysTpl, staleWords } from './file-says.js';
import { WIDTHS, PREVIEW } from './model/shown.js';
import { ctx as page } from './web-ext.js';

const isHtml = (p) => /\.html?$/i.test(p || '');
const isImg = scaled;
const baseName = (p) => String(p).split('/').pop();
const dirName = (p) => String(p).slice(0, String(p).length - baseName(p).length);
/** pathTpl(path): a file in a head: its own name first to the eye, whole; its directory after it, muted, which is what is cut (index.html .fpath). In the page the path is in its order. */
export const pathTpl = (path) => html`<span class="fdir">${dirName(path)}</span><span class="fn">${baseName(path)}</span>`;
const iconOf = (f) => fileIcon(f) || (isHtml(f.path) ? 'window' : /\.(js|mjs|ts|py|go|css|sh|json|sql)$/i.test(f.path) ? 'code' : f.binary ? 'file' : 'doc');
const iconTpl = (f) => html`<bx-icon name=${iconOf(f)} class=${iconOf(f) === 'play' ? 'fplay' : nothing}></bx-icon>`;
// a picture's box in the panel: its own shape, never enlarged, at most TALL; not known: a fixed one it is fitted into
const TALL = 360;
const boxOf = (f) => (f.w && f.h ? [Math.max(24, Math.round(f.w * Math.min(1, TALL / f.h))), `${f.w} / ${f.h}`] : [TALL, '4 / 3']);
const isNew = (sel) => !!sel && sel.path == null;
// asItWas: a text as it was typed, with the line ends of the file it was (Windows'): the box it is typed in has none but \n
const asItWas = (text, was) => (/\r\n/.test(was || '') && !/(^|[^\r])\n/.test(was) ? text.replace(/\r?\n/g, '\r\n') : text);

/**
 * makeFiles({app, rawBlob, openPreview, openLarge, written, closePreview, preview, changed}):
 * preview() is the open render pane; openLarge(file, view, draft) shows one in
 * it, with the view it has here (draft: of what is typed and not saved);
 * written(run, file) tells it that one was saved; changed() draws the panel again.
 * Answers {tpl(can), open(path | null, {text}), load(), reset(run), list} and,
 * for the panel around it, where its list is, leaving(el, on), placed(el), and who
 * has the keys: rowTo(path), a file's row; keysOn(), whatever is there now.
 */
export function makeFiles({ app, rawBlob, openPreview, openLarge, written, closePreview, preview, changed }) {
  let run = null;
  let list = null;          // the files, null until read
  let late = null;          // why they aren't here, or aren't those there are now (failure)
  let err = '';             // what else went wrong
  let sel = null;           // the one open: {path (null: a new one), file, name, img (its preview), word (instead of it, or of a newer one), pic (which was asked for last), busy, err, stale, late (failure: why its text isn't here), view, there (a promise: it was loaded, or wasn't), text (shown as its text), at (where one was in that)}
  let folds = { shut: new Set(), open: new Set() }; // the directories the reader closed and opened, in this conversation
  let flat = false;         // one list instead of the tree: the person's pick
  actions.loadFilesFlat().then((on) => { if (on !== flat) { flat = on; changed(); } }).catch(() => {});
  let top = 0, drawn = '';  // where the list is scrolled to; what is drawn: 'list', 'view', 'text' (or what stands for it), ''
  const picked = new Set(); // ticked, for one zip or one Delete (paths)
  const drafts = new Map(); // `${run}:${path}` → what is typed and not saved: {text, base: the version it was typed over}
  const key = (p) => `${run}:${p ?? ''}`;
  const asks = makeAsks();

  const shut = () => { if (sel) { asks.drop('text'); ended(sel.late); clearTimeout(sel.again); if (sel.view) sel.view.close(); if (sel.img) URL.revokeObjectURL(sel.img); } sel = null; };
  function reset(id) {
    shut(); ended(late);
    run = id; list = late = null; err = ''; top = 0; drawn = ''; picked.clear(); folds = { shut: new Set(), open: new Set() };
  }

  let asked = 0, taken = 0; // (several may be on their way: one that comes after that to a later question isn't taken)
  async function load(n = 1) {
    const id = run, mine = ++asked;
    if (id == null) return;
    ended(late); // (what it says stays until there is an answer)
    let l = null, e = null;
    try { l = (await actions.files(id)) || []; } catch (x) { e = x; }
    if (run !== id || mine < taken) return;
    taken = mine;
    ended(late); // (of another question that didn't come meanwhile)
    late = e && failure(e, () => load(n + 1), n);
    err = '';
    if (l) {
      list = l;
      for (const p of [...picked]) if (!l.some((f) => f.path === p)) picked.delete(p); // gone since
      // the one open changed under us: as it is now, where nothing is typed in it or its view is what is shown
      const f = sel && !isNew(sel) && l.find((x) => x.path === sel.path);
      if (f && sel.file && f.version > sel.file.version && (!drafts.has(key(sel.path)) || (sel.view && !sel.text))) read(sel);
    }
    changed(l);
  }

  // Where one is: noted when something else is about to be drawn there, and it is so again when it is drawn after that: the
  // list after a file, a text after its view. (el: the box all of it stands in; on: are the files what is drawn next?)
  const whatIs = (on) => (!on ? '' : !sel ? (list ? 'list' : '') : sel.view && !sel.text ? 'view' : 'text');
  function leaving(el, on) {
    if (!el || drawn === whatIs(on)) return;
    const t = drawn === 'text' && sel && el.querySelector('#fl-body');
    if (drawn === 'list') top = el.scrollTop; else if (t) sel.at = [t.scrollTop, t.selectionStart, t.selectionEnd];
  }
  function placed(el) {
    const is = whatIs(!!el), t = is === 'text' && el.querySelector('#fl-body');
    if (is !== drawn) {
      if (is === 'list') el.scrollTop = top; else if (is === 'view') sel.view.moved(); else if (t && sel.at) { t.setSelectionRange(sel.at[1], sel.at[2]); t.scrollTop = sel.at[0]; }
    }
    drawn = is;
  }

  // open: one of them (null: a new one), as its view where it has one; text: to be edited
  async function open(path, { text } = {}) {
    shut();
    const s = sel = { path, file: null, name: '', img: '', busy: false, err: '', stale: false, text };
    changed();
    keysTo(path == null ? '#fl-path' : '#fl-back');
    if (path == null) return;
    const there = read(s);
    if (list) load(); // (somebody else may have written it since the list was read, and the page isn't told of that)
    await there;
    if (sel !== s || !keysHere()) return;
    if (s.view && !s.text) {
      // (one that takes no keys before it is there: then, where one goes by the keys and they are still on the way back)
      if (!s.view.focus()) s.there.then(() => { if (sel === s && s.view && document.activeElement?.matches('#fl-back:focus-visible')) s.view.focus(); });
    } else if (text) { keysTo('#fl-body'); document.querySelector('#conv #fl-body')?.setSelectionRange(0, 0); }
  }
  // The keys: what was pressed is gone from the panel, and they go on at what took its place, unless they are elsewhere
  // on the page by now (someone is typing)
  const keysHere = () => { const a = document.activeElement; return !a || a === document.body || !!a.closest('#conv'); };
  const keysTo = (at) => { if (keysHere()) document.querySelector(`#conv ${at}`)?.focus({ preventScroll: true }); };
  // keysOn: what they were on is gone from the panel: on the way back, or in the list on the first row that is seen
  function keysOn() {
    const top = document.querySelector('#conv .cvbd')?.getBoundingClientRect().top || 0;
    if (sel) keysTo('#fl-back'); else [...document.querySelectorAll('#conv .fopen')].find((e) => e.getBoundingClientRect().top >= top)?.focus({ preventScroll: true });
  }
  // words: is it its text that is shown?
  const words = (s, f) => !both(f) || (s.text ?? (both(f) === 'text' || drafts.has(key(s.path))));
  async function read(s, n = 1) {
    const id = run;
    ended(s.late); // (what it says stays until there is an answer)
    try {
      if (!list) { list = (await actions.files(id)) || []; if (run !== id) return; }
      const f = list.find((x) => x.path === s.path);
      if (f && !f.binary && !s.file) { s.file = { ...f }; changed(); } // (what the list knows of it is there at once: the head is whole)
      // (a picture stored before its size was: this one's is read)
      const full = f && (f.binary ? f.w || !isImg(f) : !words(s, f)) ? f : await actions.file(id, s.path, 0, asks.one('text'));
      if (sel !== s) return;
      s.file = { ...(f || {}), ...full, path: s.path };
      s.err = ''; s.stale = false; s.late = null;
      if (isImg(s.file)) picture(s, id, false); else see(s);
    } catch (e) {
      if (sel !== s || dropped(e)) return;
      s.late = failure(e, () => read(s, n + 1), n);
    }
    changed();
  }
  // now: the open file as it is now, where the version that was read isn't kept any more
  async function now(s) {
    try { const l = await actions.files(run); if (sel !== s) return; list = l || []; } catch (e) { if (sel === s) { s.err = said(e); changed(); } return; }
    read(s);
  }
  // see: the open file's view, where it has one and isn't shown as its text; what is typed and not saved is what is seen,
  // but in a table
  function see(s) {
    const k = viewOf(s.file), d = drafts.get(key(s.path));
    if (s.text === undefined) s.text = both(s.file) === 'text' || !!d;
    if (s.view && s.view.kind !== k) { s.view.close(); s.view = null; }
    if (!k || s.text) return;
    if (!s.view) s.view = makeView(run, s.file, { current: () => now(s), keys: () => keysTo('#fl-back') });
    s.there = s.view.load(d ? { ...s.file, content: d.text } : s.file);
  }
  // picture: the open file as a preview for its box; whole: the file itself, in its place
  const imgOf = (id, f) => ({ run: id, path: f.path, version: f.version || 0, sha: (f.sha256 || '').slice(0, 12), mime: f.mime || '', bytes: f.bytes || 0, w: f.w || 0, h: f.h || 0, standing: 'now' });
  function picture(s, id, whole, n = 1) {
    const w = whole ? 0 : WIDTHS.find((x) => x === PREVIEW || x >= boxOf(s.file)[0] * (globalThis.devicePixelRatio || 1)); // (one picture, looked at: never less than its pixels)
    const mine = s.pic = {}, on = () => sel === s && s.pic === mine; // (an older one may come after a newer)
    const show = (url, word) => { if (s.img) URL.revokeObjectURL(s.img); s.img = url; s.word = word; };
    clearTimeout(s.again);
    loadImage(imgOf(id, s.file), w ? { w } : {}).then((b) => { if (on()) { show(URL.createObjectURL(b), ''); changed(); } })
      .catch((e) => {
        if (!on()) return;
        // (what there is stays while the newer one may still come)
        if (e.again) { s.word = e.word || said(e); s.again = setTimeout(() => picture(s, id, whole, n + 1), pause(n)); } else show('', e.word || said(e));
        changed();
      });
  }
  const large = (s) => { if (!(page.media && page.media.openFile(imgOf(run, s.file)))) picture(s, run, true); }; // (an older xbind has no large view)
  // openBig: large, with the view it has here; the panel goes back to its list then
  function openBig(f) {
    if (isImg(f) && page.media && page.media.openFile(imgOf(run, f))) return;
    const s = sel && sel.path === f.path ? sel : null, view = s && !s.text ? s.view : null;
    if (view) s.view = null;
    openLarge(s ? s.file : f, view, !!view && view.kind !== 'sheet' && drafts.has(key(f.path)));
    if (s) back(); else load(); // (as in open: the pane says so where there is a newer one)
  }
  function back() {
    const at = sel && sel.path;
    shut(); changed();
    if (keysHere()) rowTo(at);
  }
  // rowTo: the keys are on the row of a file, which is in sight; false: the list isn't shown, or it isn't in it
  function rowTo(path) {
    const r = [...document.querySelectorAll('#conv .frow')].find((x) => x.dataset.path === path);
    r?.scrollIntoView({ block: 'nearest' });
    r?.querySelector('.fopen')?.focus({ preventScroll: true });
    return !!r;
  }

  async function save() {
    const s = sel, id = run, path = isNew(s) ? s.name.trim() : s.path;
    if (!path) { s.err = 'Name it first'; changed(); return; }
    s.busy = true; s.err = ''; changed();
    const d = drafts.get(key(s.path)) || { text: (s.file && s.file.content) || '', base: s.file ? s.file.version : 0 };
    try {
      const content = asItWas(d.text, s.file && s.file.content);
      const r = await actions.saveFile(id, { path, content, version: d.base });
      const typed = drafts.get(key(s.path));
      drafts.delete(key(s.path));
      if (typed && typed.text !== d.text) drafts.set(key(path), { text: typed.text, base: r.version }); // (typed while it was saved)
      const f = { ...(s.file || {}), path, content, version: r.version };
      if (sel === s) {
        if (isNew(s)) s.text = true; // (it was typed: that is what is on the screen)
        s.path = path; s.file = f;
        if (s.view && !s.text) see(s);
      }
      s.busy = false;
      changed();
      written(id, f);
      await load();
    } catch (e) {
      s.busy = false; s.err = said(e);
      changed();
      // written meanwhile (the backend's 409): the way on is the file as it is now
      const f = ((await actions.files(id).catch(() => null)) || []).find((x) => x.path === path);
      if (sel === s) { s.stale = !!f && !isNew(s) && f.version > d.base; changed(); }
    }
  }

  const download = async (f) => { try { globalThis.xbin.download(baseName(f.path), await rawBlob(run, f.path)); } catch (e) { alert(said(e)); } };
  // gone: files just deleted: the pane closes when it showed one of them
  function gone(paths) {
    for (const p of paths) { picked.delete(p); drafts.delete(key(p)); }
    if (sel && paths.includes(sel.path)) shut();
    const pv = preview();
    if (pv && pv.kind !== 'live' && pv.run === run && paths.includes(pv.path)) closePreview();
  }
  async function remove(f) {
    if (!confirm(`Delete "${f.path}"?`)) return;
    try { await actions.deleteFile(run, f.path); } catch (e) { alert(said(e)); return; }
    gone([f.path]);
    await load();
    if (!sel && document.activeElement === document.body) keysOn(); // (the menu it was chosen in is closed)
  }
  async function zip(paths) {
    const all = paths.length === list.length;
    err = '';
    try { globalThis.xbin.download(zipName(run), await actions.zipFiles(`/api/${globalThis.xbin.self}`, run, all ? [] : paths)); } catch (e) { err = said(e); }
    changed();
  }
  async function removeAll(paths) {
    const names = paths.slice(0, 12).join('\n') + (paths.length > 12 ? `\n… and ${paths.length - 12} more` : '');
    if (!paths.length || !confirm(`Delete ${paths.length} file${paths.length > 1 ? 's' : ''}?\n\n${names}`)) return;
    const r = await actions.deleteFiles(run, paths);
    gone(r.deleted);
    await load();
    if (r.failed.length) { err = `${r.failed.length} not deleted: ${r.failed.map((f) => `${f.path} (${f.error})`).join(', ')}`; changed(); }
  }

  // --- drawing ---------------------------------------------------------------------------------

  const factsOf = (f) => `${f.path}. ${[f.binary || f.mime ? f.mime : 'text', actions.fmtBytes(Number(f.bytes) || 0), f.version && `version ${f.version}`].filter(Boolean).join(', ')}.`;

  function menuOf(f, at, can) {
    const edit = !f.binary && can, view = both(f) === 'view'; // (what a click opens isn't the text)
    openMenu(at, [
      (view || !edit) && { label: 'Open', icon: iconOf(f), action: 'open', run: () => open(f.path) },
      edit && { label: 'Edit', icon: 'edit', action: view ? 'edit' : 'open', run: () => open(f.path, { text: true }) },
      isHtml(f.path) && { label: 'Render', icon: 'eye', action: 'render', run: () => openPreview(f.path, f.version, false) },
      viewOf(f) && { label: 'Show large', icon: 'maximize', action: 'large', run: () => openBig(f) },
      { label: 'Download', icon: 'download', action: 'download', run: () => download(f) },
      SEP,
      can && { label: 'Delete', icon: 'trash', action: 'delete', danger: true, run: () => remove(f) },
    ], { label: f.path });
  }

  // (the names step in, the boxes stay one column; a file stands under its directory's name, past the caret)
  const indent = (depth, caret = 0) => (depth == null || !(depth || caret) ? nothing : `padding-left:${depth * 16 + caret}px`);

  function dirTpl(d, can) {
    const n = d.files.filter((p) => picked.has(p)).length;
    const fold = () => { folds = toggled(folds, d); changed(); };
    const more = (at) => openMenu(at, [
      { label: 'Download as zip', icon: 'download', action: 'zip', run: () => zip(d.files) },
      SEP,
      can && { label: 'Delete', icon: 'trash', action: 'delete', danger: true, run: () => removeAll(d.files) },
    ], { label: d.dir });
    const pick = (e) => { for (const p of d.files) if (e.target.checked) picked.add(p); else picked.delete(p); changed(); };
    return html`<div class="frow fdirow" data-dir=${d.dir} @contextmenu=${(e) => { e.preventDefault(); more(e); }}>
      <input type="checkbox" data-fp aria-label=${`Select ${d.dir}`} .checked=${n > 0 && n === d.files.length} .indeterminate=${n > 0 && n < d.files.length} @change=${pick}>
      <button class="fopen" data-fd style=${indent(d.depth)} aria-expanded=${d.open ? 'true' : 'false'} aria-label=${`${d.name}, ${d.files.length} file${d.files.length === 1 ? '' : 's'}`} @click=${fold}><bx-icon name=${d.open ? 'caret-down' : 'caret-right'}></bx-icon><bx-icon name="folder"></bx-icon><span class="fn">${d.name}</span>${d.open ? nothing : html`<span class="fdir">${d.files.length}</span>`}</button>
      <span class="fsz">${actions.fmtBytes(d.bytes)}</span>
      <button class="btn ghost btnsm icon" data-fdl aria-label=${`Download ${d.dir}`} data-tip="Download as zip" @click=${() => zip(d.files)}><bx-icon name="download"></bx-icon></button>
      <button class="btn ghost btnsm icon" data-fm aria-label=${`More for ${d.dir}`} aria-haspopup="menu" @click=${(e) => more(e.currentTarget)}><bx-icon name="ellipsis"></bx-icon></button></div>`;
  }

  // ↑ ↓ from row to row, → opens a directory, ← closes it or goes to the one a row is in
  function arrows(e) {
    const at = e.target.closest?.('.fopen');
    if (!at || !/^Arrow/.test(e.key) || e.altKey || e.ctrlKey || e.metaKey) return;
    const all = [...e.currentTarget.querySelectorAll('.fopen')], i = all.indexOf(at), is = at.getAttribute('aria-expanded');
    let to = null;
    if (e.key === 'ArrowDown') to = all[i + 1]; else if (e.key === 'ArrowUp') to = all[i - 1];
    else if (e.key === 'ArrowRight') { if (is === 'false') at.click(); else if (is) to = all[i + 1]; }
    else if (is === 'true') at.click();
    else { const row = at.closest('.frow'), path = row.dataset.dir || row.dataset.path; to = all.slice(0, i).findLast((x) => { const d = x.closest('.frow').dataset.dir; return d && path !== d && path.startsWith(d); }); }
    e.preventDefault();
    to?.focus();
  }

  function rowTpl(f, can, depth = null) {
    const more = (at) => menuOf(f, at, can);
    return html`<div class="frow" data-path=${f.path} @contextmenu=${(e) => { e.preventDefault(); more(e); }}>
      <input type="checkbox" data-fp aria-label=${`Select ${f.path}`} .checked=${picked.has(f.path)} @change=${(e) => { if (e.target.checked) picked.add(f.path); else picked.delete(f.path); changed(); }}>
      <button class="fopen" data-fe style=${indent(depth, hasDirs(list) ? 18 : 4)} data-tip=${factsOf(f)} @click=${() => open(f.path)}>${iconTpl(f)}<span class="fn">${baseName(f.path)}</span>${depth == null && dirName(f.path) ? html`<span class="fdir">${dirName(f.path)}</span>` : nothing}</button>
      <span class="fsz">${actions.fmtBytes(Number(f.bytes) || 0)}</span>
      <button class="btn ghost btnsm icon" data-fdl aria-label=${`Download ${f.path}`} data-tip="Download" @click=${() => download(f)}><bx-icon name="download"></bx-icon></button>
      <button class="btn ghost btnsm icon" data-fm aria-label=${`More for ${f.path}`} aria-haspopup="menu" @click=${(e) => more(e.currentTarget)}><bx-icon name="ellipsis"></bx-icon></button></div>`;
  }

  const whyTpl = (e, again) => { style(); return saysTpl(e, { again }); };

  function listTpl(can) {
    if (!list) return late ? whyTpl(late.e, () => load()) : html`<div class="empty cvload">Loading…</div>`;
    const n = picked.size, bad = err || (late && late.n > 2 ? said(late.e) : ''); // (the list there is stays: most often it is only a moment)
    const all = (e) => { picked.clear(); if (e.target.checked) for (const f of list) picked.add(f.path); changed(); };
    return html`<div class="cvbar">
        ${list.length ? html`<input type="checkbox" id="fl-all" aria-label="Select all files" .checked=${n > 0 && n === list.length} .indeterminate=${n > 0 && n < list.length} @change=${all}>
          <span class="muted" id="fl-n">${n ? `${n} of ${list.length} selected` : `${list.length} file${list.length === 1 ? '' : 's'}`}</span>` : nothing}
        <span class="hsp"></span>
        ${n ? html`<button class="btn ghost btnsm" id="fl-zip" data-tip="Download them as one zip" @click=${() => zip([...picked])}><bx-icon name="download"></bx-icon>Zip</button>
          ${can ? html`<button class="btn rm btnsm" id="fl-bdel" @click=${() => removeAll(list.map((f) => f.path).filter((p) => picked.has(p)))}>Delete</button>` : nothing}`
        : can ? html`<button class="btn ghost btnsm" id="fl-new" @click=${() => open(null)}><bx-icon name="plus"></bx-icon>New file</button>` : nothing}
        ${hasDirs(list) ? html`<button class="btn ghost btnsm icon" id="fl-flat" aria-label=${flat ? 'Show directories' : 'Show one list'} data-tip=${flat ? 'Show directories' : 'Show one list'} @click=${() => { flat = !flat; actions.saveFilesFlat(flat).catch(() => {}); changed(); }}><bx-icon name=${flat ? 'folder' : 'list'}></bx-icon></button>` : nothing}</div>
      ${bad ? html`<div class="err cvpad" id="fl-berr">${bad}</div>` : nothing}
      ${list.length ? html`<div class="flist" @keydown=${arrows}>${flat ? repeat(list, (f) => f.path, (f) => rowTpl(f, can))
        : repeat(fileTree(list, folds), (r) => r.dir || r.file.path, (r) => (r.dir ? dirTpl(r, can) : rowTpl(r.file, can, r.depth)))}</div>` : html`<div class="empty">No files yet</div>`}`;
  }

  function fileTpl(can) {
    const s = sel, f = s.file, bin = f && f.binary;
    const draft = drafts.get(key(s.path));
    const here = isNew(s) || !!(f && (bin || draft || f.content != null)); // (its text may be on its way)
    const text = draft ? draft.text : (f && f.content) ?? '';
    const dirty = isNew(s) ? !!(text || s.name) : !!draft && draft.text !== (f && f.content);
    const seen = !!s.view && !s.text, other = f && both(f); // the view is what is drawn; there is a text beside it
    const turn = () => {
      s.text = !s.text;
      if (!s.text) { asks.drop('text'); s.late = ended(s.late); }
      see(s); changed();
      // (its text isn't here yet; or it was written meanwhile, while something was typed: a table is as it is now)
      const now = viewOf(f) === 'sheet' && (list || []).find((x) => x.path === s.path);
      if (s.text ? f.content == null : now && now.version > f.version) read(s);
    };
    const say = s.err || (here && s.late ? staleWords(s.late.e) : s.img && s.word ? 'A newer version didn’t load' : '');
    const type = (e) => { drafts.set(key(s.path), { text: e.target.value, base: draft ? draft.base : f ? f.version : 0 }); changed(); };
    return html`<div class="cvbar">
        <button class="btn ghost btnsm icon" id="fl-back" aria-label="All files" data-tip="All files" @click=${back}><bx-icon name="arrow-left"></bx-icon></button>
        ${isNew(s) ? html`<input id="fl-path" class="mono" aria-label="Path" placeholder="report.html" .value=${s.name} @input=${(e) => { s.name = e.target.value; changed(); }}>`
      : html`<span class="mono fpath" id="fl-name" data-tip=${f ? factsOf(f) : nothing}>${pathTpl(s.path)}</span><span class="hsp"></span>
          ${f && isHtml(s.path) ? html`<button class="btn ghost btnsm" id="fl-render" @click=${() => openPreview(s.path, f.version, false)}>Render</button>` : nothing}
          ${other ? html`<button class="btn ghost btnsm" id="fl-view" @click=${turn}><bx-icon name=${seen ? 'edit' : 'eye'}></bx-icon>${seen ? (can ? 'Edit' : 'Text') : 'Preview'}</button>` : nothing}
          ${seen || isImg(f) ? html`<button class="btn ghost btnsm icon" id="fl-large" aria-label="Show large" data-tip="Show large" @click=${() => openBig(f)}><bx-icon name="maximize"></bx-icon></button>` : nothing}
          ${f ? html`<button class="btn ghost btnsm icon" id="fl-dl" aria-label="Download" data-tip="Download" @click=${() => download(f)}><bx-icon name="download"></bx-icon></button>` : nothing}
          ${f && can ? html`<button class="btn ghost btnsm icon" id="fl-del" aria-label="Delete" data-tip="Delete" @click=${() => remove(f)}><bx-icon name="trash"></bx-icon></button>` : nothing}`}
      </div>
      ${seen ? s.view.el : bin ? html`<div class="cvpad">${isImg(f) ? html`<button class="fprev" id="fl-pic" style=${`width:${boxOf(f)[0]}px;aspect-ratio:${boxOf(f)[1]}`} data-tip="Show it large" aria-label="Show it large" @click=${() => large(s)}>${s.img ? html`<img id="fl-img" alt=${s.path} src=${s.img} @load=${ground} @error=${() => { URL.revokeObjectURL(s.img); s.img = ''; s.word = f.bytes ? BROKEN : 'Empty'; changed(); }}>` : s.word || nothing}</button>` : nothing}
          <div class="muted" data-tip=${`The agent ${whoReads(s.path, f.mime, isImg(f))}.`}>${f.mime || 'binary'}, ${actions.fmtBytes(Number(f.bytes) || 0)}</div></div>`
      : !here ? (s.late ? whyTpl(s.late.e, () => read(s)) : html`<div class="empty cvload">Loading…</div>`)
      : html`<textarea id="fl-body" class="mono" aria-label="Content" spellcheck="false" ?readonly=${!can} .value=${text} @input=${type}></textarea>`}
      ${say || (can && !bin && here && (!seen || dirty)) ? html`<div class="cvbar cvft"><span class="err" id="fl-err">${say}</span>${seen && dirty && !say ? html`<span class="muted" id="fl-draft">Not saved</span>` : nothing}${s.stale ? html`<button class="btn ghost btnsm" id="fl-theirs" @click=${() => { drafts.delete(key(s.path)); read(s); }}>Load the new version</button>` : nothing}<span class="hsp"></span>
        ${can && !bin && here ? html`<button class="btn btnsm" id="fl-save" ?disabled=${!dirty || s.busy} @click=${save}>${s.busy ? 'Saving…' : 'Save'}</button>` : nothing}</div>` : nothing}`;
  }

  return { tpl: (can) => (sel ? fileTpl(can) : listTpl(can)), open, load, reset, leaving, placed, rowTo, keysOn, get list() { return list; } };
}
