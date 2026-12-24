// conv-files.js — the Files of the open conversation, in its panel
// (conv-panel.js): its session files, the store the agent's file_* tools
// write. A list — a click opens one in place of it, with the way back —
// and, for several picked, one zip and one Delete (D207).
//
// Editable on purpose: fixing a typo and Render is the fastest debug loop
// there is. A save sends back the version that was read, so a write the
// agent made in between comes back as a 409, said with the way on, and
// neither side is lost; what is typed and not saved is kept while the page
// is open. A viewer reads and downloads.
import { html, nothing, repeat } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { whoReads } from './model/docs.js';
import { zipName } from './model/report-links.js';
import { openMenu, SEP } from './menu.js';

const isHtml = (p) => /\.html?$/i.test(p || '');
const isImg = (f) => !!f && f.binary && /^image\/(png|jpeg|gif|webp)$/.test(f.mime || '');
const baseName = (p) => String(p).split('/').pop();
const dirName = (p) => String(p).slice(0, String(p).length - baseName(p).length);
const iconOf = (f) => (/^image\//.test(f.mime || '') ? 'photo' : isHtml(f.path) ? 'window' : /\.(js|mjs|ts|py|go|css|sh|json|sql)$/i.test(f.path) ? 'code' : f.binary ? 'file' : 'doc');
const isNew = (sel) => !!sel && sel.path == null;

/**
 * makeFiles({app, rawBlob, openPreview, closePreview, preview, changed}):
 * preview() is the open render pane; changed() draws the panel again.
 * Answers {tpl(can), open(path | null), load(), reset(run), list}.
 */
export function makeFiles({ app, rawBlob, openPreview, closePreview, preview, changed }) {
  let run = null;
  let list = null;          // the files, null until read
  let err = '';
  let sel = null;           // the one open: {path (null: a new one), file, name, img, busy, err, stale}
  const picked = new Set(); // ticked, for one zip or one Delete (paths)
  const drafts = new Map(); // `${run}:${path}` → what is typed and not saved: {text, base: the version it was typed over}
  const key = (p) => `${run}:${p ?? ''}`;

  function reset(id) {
    run = id; list = null; err = ''; sel = null; picked.clear();
  }

  async function load() {
    const id = run;
    if (id == null) return;
    let l = null, e = '';
    try { l = (await actions.files(id)) || []; } catch (x) { e = x.message; }
    if (run !== id) return;
    err = e;
    if (l) {
      list = l;
      for (const p of [...picked]) if (!l.some((f) => f.path === p)) picked.delete(p); // gone since
      // the one open changed under us and nothing is typed in it: as it is now
      const f = sel && !isNew(sel) && l.find((x) => x.path === sel.path);
      if (f && sel.file && !sel.file.binary && f.version > sel.file.version && !drafts.has(key(sel.path))) read(sel);
    }
    changed(l);
  }

  // open: one of them (null: a new one); it is read when it is text
  function open(path) {
    sel = { path, file: null, name: '', img: '', busy: false, err: '', stale: false };
    changed();
    if (path != null) read(sel);
  }
  async function read(s) {
    const id = run;
    try {
      if (!list) { list = (await actions.files(id)) || []; if (run !== id) return; }
      const f = list.find((x) => x.path === s.path);
      const full = f && f.binary ? f : await actions.file(id, s.path);
      if (sel !== s) return;
      s.file = { ...(f || {}), ...full, path: s.path };
      s.err = ''; s.stale = false;
      if (isImg(s.file)) rawBlob(id, s.path).then((b) => { if (sel === s) { s.img = URL.createObjectURL(b); changed(); } }).catch((e) => { s.err = e.message; changed(); });
    } catch (e) { s.err = e.message; }
    changed();
  }
  const back = () => { if (sel && sel.img) URL.revokeObjectURL(sel.img); sel = null; changed(); };

  async function save() {
    const s = sel, id = run, path = isNew(s) ? s.name.trim() : s.path;
    if (!path) { s.err = 'Name it first'; changed(); return; }
    s.busy = true; s.err = ''; changed();
    const d = drafts.get(key(s.path)) || { text: (s.file && s.file.content) || '', base: s.file ? s.file.version : 0 };
    try {
      const content = d.text;
      const r = await actions.saveFile(id, { path, content, version: d.base });
      drafts.delete(key(s.path));
      if (sel === s) { s.path = path; s.file = { ...(s.file || {}), path, content, version: r.version }; }
      // an open pane showing this file repaints: at its new version
      const pv = preview();
      if (pv && pv.path === path) openPreview(path, r.version, pv.live);
      s.busy = false;
      await load();
    } catch (e) {
      s.busy = false; s.err = e.message;
      changed();
      // written meanwhile (the backend's 409): the way on is the file as it is now
      const f = ((await actions.files(id).catch(() => null)) || []).find((x) => x.path === path);
      if (sel === s) { s.stale = !!f && !isNew(s) && f.version > d.base; changed(); }
    }
  }

  const download = async (f) => { try { globalThis.xbin.download(baseName(f.path), await rawBlob(run, f.path)); } catch (e) { alert(e.message); } };
  // gone: files just deleted: the pane closes when it showed one of them
  function gone(paths) {
    for (const p of paths) { picked.delete(p); drafts.delete(key(p)); }
    if (sel && paths.includes(sel.path)) sel = null;
    const pv = preview();
    if (pv && pv.kind !== 'live' && pv.run === run && paths.includes(pv.path)) closePreview();
  }
  async function remove(f) {
    if (!confirm(`Delete "${f.path}"?`)) return;
    try { await actions.deleteFile(run, f.path); } catch (e) { alert(e.message); return; }
    gone([f.path]);
    load();
  }
  async function zip() {
    const all = picked.size === list.length;
    err = '';
    try { globalThis.xbin.download(zipName(run), await actions.zipFiles(`/api/${globalThis.xbin.self}`, run, all ? [] : [...picked])); } catch (e) { err = e.message; }
    changed();
  }
  async function removePicked() {
    const paths = list.map((f) => f.path).filter((p) => picked.has(p));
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
    openMenu(at, [
      { label: f.binary || !can ? 'Open' : 'Edit', icon: iconOf(f), action: 'open', run: () => open(f.path) },
      isHtml(f.path) && { label: 'Render', icon: 'eye', action: 'render', run: () => openPreview(f.path, f.version, false) },
      { label: 'Download', icon: 'download', action: 'download', run: () => download(f) },
      SEP,
      can && { label: 'Delete', icon: 'trash', action: 'delete', danger: true, run: () => remove(f) },
    ], { label: f.path });
  }

  function rowTpl(f, can) {
    const more = (at) => menuOf(f, at, can);
    return html`<div class="frow" data-path=${f.path} @contextmenu=${(e) => { e.preventDefault(); more(e); }}>
      <input type="checkbox" data-fp aria-label=${`Select ${f.path}`} .checked=${picked.has(f.path)} @change=${(e) => { if (e.target.checked) picked.add(f.path); else picked.delete(f.path); changed(); }}>
      <button class="fopen" data-fe data-tip=${factsOf(f)} @click=${() => open(f.path)}><bx-icon name=${iconOf(f)}></bx-icon><span class="fn">${baseName(f.path)}</span>${dirName(f.path) ? html`<span class="fdir">${dirName(f.path)}</span>` : nothing}</button>
      <span class="fsz">${actions.fmtBytes(Number(f.bytes) || 0)}</span>
      <button class="btn ghost btnsm icon" data-fdl aria-label=${`Download ${f.path}`} data-tip="Download" @click=${() => download(f)}><bx-icon name="download"></bx-icon></button>
      <button class="btn ghost btnsm icon" data-fm aria-label=${`More for ${f.path}`} aria-haspopup="menu" @click=${(e) => more(e.currentTarget)}><bx-icon name="ellipsis"></bx-icon></button></div>`;
  }

  function listTpl(can) {
    if (!list) return err ? html`<div class="err cvpad">${err}</div>` : html`<div class="empty">Loading…</div>`;
    const n = picked.size;
    const all = (e) => { picked.clear(); if (e.target.checked) for (const f of list) picked.add(f.path); changed(); };
    return html`<div class="cvbar">
        ${list.length ? html`<input type="checkbox" id="fl-all" aria-label="Select all files" .checked=${n > 0 && n === list.length} .indeterminate=${n > 0 && n < list.length} @change=${all}>
          <span class="muted" id="fl-n">${n ? `${n} of ${list.length} selected` : `${list.length} file${list.length === 1 ? '' : 's'}`}</span>` : nothing}
        <span class="hsp"></span>
        ${n ? html`<button class="btn ghost btnsm" id="fl-zip" data-tip="Download them as one zip" @click=${zip}><bx-icon name="download"></bx-icon>Zip</button>
          ${can ? html`<button class="btn rm btnsm" id="fl-bdel" @click=${removePicked}>Delete</button>` : nothing}`
        : can ? html`<button class="btn ghost btnsm" id="fl-new" @click=${() => open(null)}><bx-icon name="plus"></bx-icon>New file</button>` : nothing}</div>
      ${err ? html`<div class="err cvpad" id="fl-berr">${err}</div>` : nothing}
      ${list.length ? html`<div class="flist">${repeat(list, (f) => f.path, (f) => rowTpl(f, can))}</div>` : html`<div class="empty">No files yet</div>`}`;
  }

  function fileTpl(can) {
    const s = sel, f = s.file, bin = f && f.binary;
    const draft = drafts.get(key(s.path));
    const text = draft ? draft.text : (f && f.content) ?? '';
    const dirty = isNew(s) ? !!(text || s.name) : !!draft && draft.text !== (f && f.content);
    const type = (e) => { drafts.set(key(s.path), { text: e.target.value, base: draft ? draft.base : f ? f.version : 0 }); changed(); };
    return html`<div class="cvbar">
        <button class="btn ghost btnsm icon" id="fl-back" aria-label="All files" data-tip="All files" @click=${back}><bx-icon name="arrow-left"></bx-icon></button>
        ${isNew(s) ? html`<input id="fl-path" class="mono" aria-label="Path" placeholder="report.html" .value=${s.name} @input=${(e) => { s.name = e.target.value; changed(); }}>`
      : html`<span class="mono fpath" id="fl-name" data-tip=${f ? factsOf(f) : nothing}>${s.path}</span><span class="hsp"></span>
          ${f && isHtml(s.path) ? html`<button class="btn ghost btnsm" id="fl-render" @click=${() => openPreview(s.path, f.version, false)}>Render</button>` : nothing}
          ${f ? html`<button class="btn ghost btnsm icon" id="fl-dl" aria-label="Download" data-tip="Download" @click=${() => download(f)}><bx-icon name="download"></bx-icon></button>` : nothing}
          ${f && can ? html`<button class="btn ghost btnsm icon" id="fl-del" aria-label="Delete" data-tip="Delete" @click=${() => remove(f)}><bx-icon name="trash"></bx-icon></button>` : nothing}`}
      </div>
      ${bin ? html`<div class="cvpad">${s.img ? html`<img id="fl-img" class="fprev" alt=${s.path} src=${s.img}>` : nothing}
          <div class="muted" data-tip=${`The agent ${whoReads(s.path, f.mime, isImg(f))}.`}>${f.mime || 'binary'}, ${actions.fmtBytes(Number(f.bytes) || 0)}</div></div>`
      : !f && !isNew(s) ? (s.err ? nothing : html`<div class="empty">Loading…</div>`)
      : html`<textarea id="fl-body" class="mono" aria-label="Content" spellcheck="false" ?readonly=${!can} .value=${text} @input=${type}></textarea>`}
      ${s.err || (can && !bin && (f || isNew(s))) ? html`<div class="cvbar cvft"><span class="err" id="fl-err">${s.err}</span>${s.stale ? html`<button class="btn ghost btnsm" id="fl-theirs" @click=${() => { drafts.delete(key(s.path)); read(s); }}>Load the new version</button>` : nothing}<span class="hsp"></span>
        ${can && !bin && (f || isNew(s)) ? html`<button class="btn btnsm" id="fl-save" ?disabled=${!dirty || s.busy} @click=${save}>${s.busy ? 'Saving…' : 'Save'}</button>` : nothing}</div>` : nothing}`;
  }

  return { tpl: (can) => (sel ? fileTpl(can) : listTpl(can)), open, load, reset, get list() { return list; } };
}
