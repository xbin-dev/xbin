// native/files.js — a conversation's files on a phone: the tree of their
// directories, a folder of pictures as a grid, a search by name and the kinds
// there are; New file and what the phone has (photos, the camera, paper,
// Files) to add; swipes to share and to delete, picking many of them; and the
// app's own viewer for what isn't words. What a file is and which rows there
// are is model/file-tree.js and model/files.js; reading and writing one is
// native/file.js. The web's half: conv-files.js.
//
// A delete happens at once and offers Undo (DELETE …/file?undo=1); an app
// that can't offer it asks first. An app before `list` rev 3 picks with boxes
// of the screen's own, one before `row` rev 4 steps the names in with spaces,
// one before `files` shows a folder of pictures as rows.
//
//   filesScreens      {files}, for native/tools.js's stack
//   look(run, f, all) open one: the reader and editor (words), the page (HTML), else the app's viewer among `all`
//   fileGone(run, paths)   what showed a deleted file leaves the stack
//   seenWrites()      after each draw: the agent wrote a file meanwhile: read again
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { hasDirs, toggled } from '../model/file-tree.js';
import { autoPreviews } from '../model/shown.js';
import { KIND_ICON, counted, filesRows, filtersOf, isPage, isText, kindOf, writesSeen } from '../model/files.js';
import { ui, ctx, push, base, dl, raw, zip, picture, IMAGE, setDraft, draftOf } from './ui.js';
import { act, again, asks, can, failed, load, may, narrow, full, held, offerUndo, refreshRun, runTitle, told, uploadTo, waiting } from './screen-kit.js';
import { openRender } from './reader.js';
import { openPicture } from './media.js';
import { hasDraft } from './file.js';
import { cut as cutStack } from './nav.js';

const size = (f) => actions.fmtBytes(Number(f.bytes) || 0);
const shaOf = (f) => String(f.sha256 || '').slice(0, 12);
const imageOf = (run, f) => ({ run, path: f.path, version: f.version || 0, sha: shaOf(f), mime: f.mime, bytes: f.bytes || 0, w: f.w || 0, h: f.h || 0 });

/** fileItem(run, f): a session file as the app's `files` and its viewer take one: its bytes when it is opened, a small copy until then. */
export function fileItem(run, f, wide = 256) {
  const img = IMAGE.test(f.mime || '') ? imageOf(run, f) : null;
  return { id: f.path, name: base(f.path), mime: f.mime || 'text/plain', size: Number(f.bytes) || 0, src: img ? picture(img) : raw(run, f.path),
    ...(img ? { low: picture(img, wide), ...(img.w > 0 && img.h > 0 ? { w: img.w, h: img.h } : {}) } : {}) };
}

// a picture's square in its row: a copy of its own size, never the file
const square = (run, f) => (IMAGE.test(f.mime || '') && (f.mime !== 'image/webp' || autoPreviews()) ? { src: picture(imageOf(run, f), 128) } : {});

/** look(run, f, all): open one file. all: the files beside it, for the viewer's swipe. */
export function look(run, f, all = [f]) {
  if (isPage(f.path) && (isText(f) || f.bytes <= 2 << 20)) return openRender(run, f.path, f.version, false);
  if (isText(f)) return push({ kind: 'file', run, path: f.path });
  if (!can('preview')) return IMAGE.test(f.mime || '') ? openPicture(imageOf(run, f)) : push({ kind: 'file', run, path: f.path });
  // the viewer: this file among its like (pictures among pictures), at most a hundred around it
  const kind = kindOf(f), like = all.filter((x) => !isText(x) && (kindOf(x) === 'picture') === (kind === 'picture'));
  const i = Math.max(0, like.findIndex((x) => x.path === f.path)), from = Math.max(0, Math.min(i - 50, like.length - 100)), some = like.length ? like.slice(from, from + 100) : [f];
  return native.preview(some.map((x) => { const { src, name, mime } = fileItem(run, x); return { src, name, mime }; }), Math.max(0, i - from)).catch((e) => ctx.app.fail(e));
}

/** fileGone(run, paths): a deleted file's page, its editor and its picture come off the stack, as the web closes its pane. */
export function fileGone(run, paths) {
  const gone = (x) => ['render', 'file', 'pic', 'versions', 'version'].includes(x.kind) && x.run === run && paths.includes(x.path);
  for (let i = ui.stack.length - 1; i >= 0; i--) if (gone(ui.stack[i])) ui.stack.splice(i, 1);
}

/** deleteThem(s, run, paths, after): delete at once, and offer it back. */
export const deleteThem = (s, run, paths, after = () => {}) => act(s, async () => {
  const r = await actions.putAside(run, paths);
  fileGone(run, r.deleted);
  for (const x of ui.stack) if (x.kind === 'files' && x.run === run) { x.loaded = false; if (Array.isArray(x.files)) x.files = x.files.filter((f) => !r.deleted.includes(f.path)); }
  after();
  refreshRun();
  if (r.failed.length) throw new Error(`${counted(r.failed.length, 'file')} not deleted: ${r.failed.map((f) => `${f.path} (${f.error})`).join(', ')}`);
  if (r.undo.length) {
    offerUndo(s, r.deleted.length === 1 ? `Deleted ${base(r.deleted[0])}` : `Deleted ${counted(r.deleted.length, 'file')}`, async () => {
      try { await actions.bringBack(run, r.undo); } finally { for (const x of ui.stack) if (x.kind === 'files' && x.run === run) x.loaded = false; refreshRun(); }
    }, 'trash');
  }
});
export const askDelete = (paths) => asks({ title: `Delete ${paths.length === 1 ? base(paths[0]) : counted(paths.length, 'file')}?`, label: 'Delete', destructive: true });

/** askAbout(run, path): the message box with the file named in it. */
function askAbout(run, path) {
  const i = ui.stack.findIndex((x) => x.kind === 'chat' && x.run === run);
  const was = draftOf(run);
  setDraft(`${was}${was && !/\s$/.test(was) ? ' ' : ''}\`${path}\` `, run);
  if (i >= 0) cutStack(i + 1); else ctx.app.select(run);
}

/** addButtons(run, done): what the phone has to add, a button for each place it comes from. */
export function addButtons(run, done) {
  if (!can('button', 6)) return nothing;
  return [['photos', 'Photos', 'photo'], ['camera', 'Take a photo', 'camera'], ['scan', 'Scan paper', 'scan'], ['files', 'Files', 'folder']]
    .map(([from, label, icon]) => html`<button icon=${icon} attach=${uploadTo(run, [from])} @uploaded=${done}>${label}</button>`);
}
const added = (s) => (e) => {
  const r = e.response || {};
  if (r.error || !r.path) s.err = `${e.name}: ${r.error || 'it was not added'}`;
  else { s.loaded = false; refreshRun(); told(`Added ${base(r.path)}`, 'check'); }
  ctx.paint();
};

const INDENT = '\u2003'; // a name below a directory, on an app that has no `level`
let flat = null; // one list instead of the tree: the person's pick, read once

function filesTpl(s) {
  if (flat === null) { flat = false; actions.loadFilesFlat().then((on) => { if (on) { flat = on; ctx.paint(); } }).catch(() => {}); }
  load(s, async () => {
    s.files = await actions.files(s.run);
    if (s.picked) s.picked = s.picked.filter((p) => s.files.some((f) => f.path === p)); // gone since
  });
  s.folds = s.folds || { shut: new Set(), open: new Set() };
  const files = Array.isArray(s.files) ? s.files : [], writer = may(s.run);
  const picks = can('list', 3), picked = s.picked || null, on = !!picked, n = on ? picked.length : 0; // (picks: the app's own circles)
  const kinds = filtersOf(files);
  if (s.filter && !kinds.some((k) => k.value === s.filter)) s.filter = '';
  const q = String(s.q || '').trim();
  const { rows, list } = filesRows(files, { q, filter: s.filter, flat, folds: s.folds, grids: can('files') && !on });
  const dirs = hasDirs(files), tree = can('row', 4), rich = can('row', 5);
  const set = (o) => { Object.assign(s, o); ctx.paint(); };
  const at = (depth, name) => (tree || !depth ? name : INDENT.repeat(Math.min(depth, 6)) + name);
  const share = (paths) => act(s, () => native.share({ file: paths.length === 1 ? dl(s.run, paths[0]) : zip(s.run, paths.length === files.length ? [] : paths) }));
  const flip = (paths) => { const have = new Set(picked), all = paths.every((p) => have.has(p)); for (const p of paths) if (all) have.delete(p); else have.add(p); set({ picked: files.map((f) => f.path).filter((p) => have.has(p)) }); };
  const box = (k, of) => (on && !picks ? (k && k === of ? 'check-square' : k ? 'minus-square' : 'square') : '');
  // the app's circles stand before every row: a folder's picks what it holds (its key: dir:…)
  const keysOf = (keys) => keys.flatMap((k) => (k.startsWith('dir:') ? files.filter((f) => f.path.startsWith(k.slice(4))).map((f) => f.path) : [k]));
  const chosen = on ? [...picked, ...rows.filter((r) => r.dir && r.files.every((p) => picked.includes(p))).map((r) => `dir:${r.dir}`)] : [];
  const choose = (e) => {
    const was = new Set(chosen), now = new Set(e.keys), off = keysOf([...was].filter((k) => !now.has(k))), up = keysOf([...now].filter((k) => !was.has(k)));
    const have = new Set([...picked, ...up].filter((p) => !off.includes(p)));
    set({ picked: files.map((f) => f.path).filter((p) => have.has(p)) });
  };

  const shareTpl = (paths) => html`<button icon="share" tone="accent" @tap=${share(paths)}>${paths.length > 1 ? 'Share as zip' : 'Share'}</button>`, two = can('actions', 2);
  const acts = (paths, more = nothing) => html`
    ${two ? html`<actions edge="leading" full menu=${held()}>${shareTpl(paths)}</actions>` : nothing}
    <actions full=${full()} menu=${held()}>
      ${two ? nothing : shareTpl(paths)}
      ${writer ? html`<button icon="trash" role="destructive" confirm=${askDelete(paths)} @tap=${deleteThem(s, s.run, paths)}>Delete</button>` : nothing}
      ${more}
    </actions>`;
  const only = (tpl) => (can('button', 6) && can('actions', 3) ? tpl : nothing); // (`place`: an item of the long press alone)
  // beside a picture every file has the square, so the names stand in line; elsewhere none has
  const beside = (r) => (tree && !r.where ? r.file.path.slice(0, -base(r.file.path).length) : ''), squares = new Set(rows.filter((r) => r.file && IMAGE.test(r.file.mime || '')).map(beside));
  const dirRow = (r) => {
    const m = on ? r.files.filter((p) => picked.includes(p)).length : 0;
    return html`<row title=${at(r.depth, r.name)} titleLines=${rich ? 1 : nothing} level=${tree ? r.depth : nothing} open=${tree ? r.open : nothing} ?selected=${on && !picks && m === r.files.length}
      icon=${box(m, r.files.length) || (tree ? 'folder' : r.open ? 'expand' : 'forward')} detail=${r.open && !on ? nothing : counted(r.files.length, 'file')}
      @tap=${on && !picks ? () => flip(r.files) : () => set({ folds: toggled(s.folds, r) })}>
      ${on ? nothing : acts(r.files)}
      ${r.grid ? html`<files style="grid" files=${r.grid.map((f) => fileItem(s.run, f))}/>` : nothing}
    </row>`;
  };
  const fileRow = (r) => {
    const f = r.file, draft = hasDraft(s.run, f.path), k = kindOf(f);
    const facts = [r.where, size(f), f.version > 1 ? `version ${f.version}` : '', f.access === 'ro' ? 'read only' : ''].filter(Boolean).join(', ');
    return html`<row title=${at(r.depth, r.name)} titleLines=${rich ? 2 : nothing} subtitle=${rich ? facts : r.where || nothing} subtitleLines=${rich ? 1 : nothing} level=${tree && dirs && !r.where ? r.depth : nothing}
      picture=${squares.has(beside(r)) ? square(s.run, f) : nothing} icon=${box(picked && picked.includes(f.path) ? 1 : 0, 1) || KIND_ICON[k]} ?selected=${on && !picks && picked.includes(f.path)}
      detail=${rich ? nothing : size(f)} detailAt=${rich && f.updated ? f.updated * 1000 : nothing} detailPlace=${rich ? 'title' : nothing} chips=${draft ? [{ text: 'Not saved', tone: 'warn' }] : nothing}
      nav=${!on} @tap=${on && !picks ? () => flip([f.path]) : () => look(s.run, f, list)}>
      ${on ? nothing : acts([f.path], only(html`<divider/>
        ${isPage(f.path) ? html`<button icon="code" place="menu" @tap=${() => push({ kind: 'file', run: s.run, path: f.path })}>Source</button>` : nothing}
        ${writer ? html`<button icon="chat" place="menu" @tap=${() => askAbout(s.run, f.path)}>Ask about it</button>` : nothing}
        <button icon="copy" place="menu" copy=${f.path}>Copy its path</button>
        <button icon="check-circle" place="menu" @tap=${() => set({ picked: [f.path] })}>Select</button>`))}
    </row>`;
  };
  const key = (r) => (r.dir ? `dir:${r.dir}` : r.file.path);
  const every = n > 0 && n === files.length;
  const newFile = () => push({ kind: 'file', run: s.run, path: null, editing: true });
  const bulk = on ? html`<button icon="share" ?disabled=${!n} @tap=${() => share(picked)()}>${n === 1 ? 'Share' : 'Share as zip'}</button>
    ${writer ? html`<button icon="trash" role="destructive" ?disabled=${!n} confirm=${askDelete(picked)} @tap=${() => deleteThem(s, s.run, picked, () => { s.picked = null; })()}>Delete</button>` : nothing}` : nothing;
  const total = files.length > 1 ? `${counted(files.length, 'file')}, ${actions.fmtBytes(files.reduce((t, f) => t + (Number(f.bytes) || 0), 0))}` : '';
  const nested = can('menu', 2);
  const allBtn = html`<button @tap=${() => set({ picked: every ? [] : files.map((f) => f.path) })} spoken=${every ? 'Select none' : 'Select all'}>${every ? 'None' : 'All'}</button>`;
  const body = !s.files ? (s.err ? nothing : waiting(7)) : !rows.length ? (q || s.filter
    ? html`<empty icon="search" title="No file is called that">${can('empty', 2) ? html`<button @tap=${() => set({ q: '', filter: '' })}>Show all</button>` : nothing}</empty>`
    : html`<empty icon="folder" title="No files yet">${writer && can('empty', 2) ? html`<button icon="plus" @tap=${newFile}>New file</button>` : nothing}</empty>`) : html`<list style=${rich ? 'plain' : nothing} density="compact" selecting=${picks ? on : nothing} selected=${picks && on ? chosen : nothing}
      @selecting=${(e) => set({ picked: e.value ? [] : null })} @select=${choose}>
    <section footer=${q || s.filter || !total ? nothing : total}>${repeat(rows, key, (r) => (r.dir ? dirRow(r) : fileRow(r)))}</section>
  </list>`;
  return html`<screen title=${on ? (n ? `${n} selected` : 'Select files') : 'Files'} subtitle=${on ? nothing : runTitle(s.run)} style="list" ?refreshable=${!on} refreshing=${can('screen', 2) ? !!s.refreshing : nothing} @refresh=${again(s)}
      search=${files.length > 1 ? s.q || '' : nothing} searchPlaceholder="Search files" @search=${(e) => set({ q: e.value })}>
    ${on && can('toolbar', 2) ? html`<toolbar place="leading">${allBtn}</toolbar>` : nothing}
    <toolbar>${on ? html`${can('toolbar', 2) ? nothing : allBtn}
      <button role="primary" @tap=${() => set({ picked: null })}>Done</button>` : html`
      ${writer ? (nested && can('button', 6) ? html`<menu icon="plus" label="Add"><button icon="compose" @tap=${newFile}>New file</button><divider/>${addButtons(s.run, added(s))}</menu>`
        : html`<button icon="plus" @tap=${newFile}>New file</button>`) : nothing}
      ${files.length ? html`<menu icon="ellipsis" label="More">
        <button icon="check-circle" @tap=${() => set({ picked: [] })}>Select</button>
        ${dirs ? html`<button icon=${flat ? 'folder' : 'list'} @tap=${() => { flat = !flat; actions.saveFilesFlat(flat).catch(() => {}); ctx.paint(); }}>${flat ? 'Show directories' : 'Show one list'}</button>` : nothing}
        ${files.length > 1 ? html`<button icon="share" @tap=${share(files.map((f) => f.path))}>Share all as zip</button>` : nothing}
      </menu>` : nothing}`}</toolbar>
    ${on && can('toolbar', 2) ? html`<toolbar place="bottom">${bulk}</toolbar>` : nothing}
    ${kinds.length && can('picker', 4) && !on ? html`<picker style="chips" value=${s.filter || 'all'} options=${[{ value: 'all', label: 'All', badge: String(files.length) }, ...kinds.map((k) => ({ value: k.value, label: k.label, icon: k.icon, badge: String(k.n) }))]}
      @change=${(e) => set({ filter: e.value === 'all' ? '' : e.value })}/>` : nothing}
    ${failed(s, again(s))}
    ${on && !can('toolbar', 2) ? html`<section>${bulk}</section>` : nothing}
    ${s.filter === 'pictures' && !q && !on && can('files') ? html`<list style=${rich ? 'plain' : nothing}><section><files style="grid" files=${rows.map((r) => fileItem(s.run, r.file, narrow() ? 256 : 384))}/></section></list>` : body}
  </screen>`;
}

// The stream says nothing of a file: a write shows as the result of the call
// that made it. What shows the files then reads them again, once it settled.
let seen = 0, soon = null;
export function seenWrites() {
  const shows = ui.stack.filter((s) => ['files', 'file', 'render'].includes(s.kind) && s.loaded);
  if (!shows.length) return;
  const v = ctx.app.session.current(), n = v ? v.run.id * 1e9 + writesSeen(v) : 0;
  if (n === seen) return;
  const first = !seen || Math.floor(n / 1e9) !== Math.floor(seen / 1e9);
  seen = n;
  if (first) return;
  clearTimeout(soon);
  soon = setTimeout(() => {
    for (const s of ui.stack) {
      if (s.kind === 'files') s.loaded = false;
      if (s.kind === 'file' && s.path) s.check?.();
      if (s.kind === 'render' && !s.v && !s.live) s.loaded = false; // (a live one follows its render step: native/main.js)
    }
    ctx.paint();
  }, 300);
}

export const filesScreens = { files: filesTpl };

