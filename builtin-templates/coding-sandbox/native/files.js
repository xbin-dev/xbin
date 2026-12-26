// native/files.js — a sandbox's files: a directory a screen, each file with
// its size and when it changed; a tap goes in, reads a text or shows a
// picture, a document or a film in the app's viewer; a swipe shares or
// removes. Files are added from the phone (Photos, camera, scan, Files).
import { html, nothing, repeat, native } from '/vendor/xb-native.js';
import * as F from '../model/format.js';
import * as M from '../model/mine.js';
import { ui, ctx, act, said, push, blank, grey, can, fail } from './ui.js';
import { boxOf } from './boxes.js';
import { openSheet } from './sheets.js';

const content = (id, path) => `/api/${ctx.app.self}/sbx/sandboxes/${encodeURIComponent(id)}/files/content?path=${encodeURIComponent(path)}`;

// download hands a file to the share sheet: the app fetches it with the
// frame token from this tile's own route.
const download = (id, path) => Promise.resolve(native.share({ file: content(id, path) })).catch(fail);

// VIEWER: what the app's own viewer shows better than words on a screen.
const VIEWER = { png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp', heic: 'image/heic', pdf: 'application/pdf', mp4: 'video/mp4', mov: 'video/quicktime',
  mp3: 'audio/mpeg', wav: 'audio/wav', m4a: 'audio/mp4', docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' };
const mimeOf = (name) => VIEWER[String(name).split('.').pop().toLowerCase()] || '';

function open(s, e, list) {
  const app = ctx.app;
  if (e.dir) { push({ kind: 'files', id: s.id, path: e.path }); app.browse(s.id, e.path); return; }
  if (mimeOf(e.name) && can.preview()) {
    const seen = list.filter((x) => !x.dir && mimeOf(x.name));
    native.preview(seen.map((x) => ({ src: content(s.id, x.path), name: x.name, mime: mimeOf(x.name) })), seen.findIndex((x) => x.path === e.path)).catch(fail);
    return;
  }
  push({ kind: 'file', id: s.id, path: e.path });
  app.readFile(s.id, e.path);
}

const iconOf = (e) => (e.dir ? 'folder' : e.type === 'symlink' ? 'link' : /^image/.test(mimeOf(e.name)) ? 'photo' : /^video/.test(mimeOf(e.name)) ? 'video' : /^audio/.test(mimeOf(e.name)) ? 'music' : /\.(md|txt|pdf|docx?)$/i.test(e.name) ? 'doc' : 'file');

// filesScreen: a directory of sandbox s.id (the model's browser follows the
// screen on top: a pushed directory reads its own path).
export function filesScreen(s) {
  const app = ctx.app;
  const fs = app.files && app.files.id === s.id && app.files.asked === s.path ? app.files : null;
  const listing = fs && fs.listing && (!fs.busy || fs.listing.path === s.path) ? fs.listing : null;
  const all = M.fileRows(listing);
  const q = (s.query || '').trim().toLowerCase();
  const rows = q ? all.filter((e) => e.name.toLowerCase().includes(q)) : all;
  const entry = new Map(((listing && listing.entries) || []).map((e) => [e.name, e]));
  const change = !app.readOnly;
  const folder = () => openSheet('mkdir', { id: s.id, path: s.path });
  const box = boxOf(s.id);
  return html`<screen title=${F.baseName(s.path)} subtitle=${s.path} style="list" refreshable @refresh=${() => app.browse(s.id, s.path)}
      search=${all.length > 12 || q ? s.query || '' : nothing} searchPlaceholder="Name" @search=${(e) => { s.query = e.value; ctx.paint(); }}>
    ${change && fs && !fs.err ? html`<toolbar>
      <button icon="folder-plus" @tap=${folder}>New folder</button>
      ${can.attach() ? html`<button icon="plus" style="filled" attach=${{ method: 'PUT', path: `sbx/sandboxes/${encodeURIComponent(s.id)}/files/content?path=${encodeURIComponent(F.joinPath(s.path, ''))}{name}&mkdirs=1`, from: ['photos', 'camera', 'files', 'scan'] }}
        @uploaded=${(e) => { if (e.response && e.response.error) fail(`${e.name}: ${e.response.error}`); else { said(`${e.name} added`, 'upload'); app.browse(s.id, s.path); } }}>Add files</button>` : nothing}
    </toolbar>` : nothing}
    <list style="plain">
      ${ui.err ? html`<notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/>` : nothing}
      ${fs && fs.err ? html`<notice tone="danger" title="It can't be read" text=${fs.err}>${can.notice() ? html`<button icon="refresh" @tap=${() => app.browse(s.id, s.path)}>Try again</button>` : nothing}</notice>`
        : !listing ? html`<section>${box && box.state === 'stopped' ? html`<row title="Starting it to read its files" live="work"/>` : nothing}${grey(5)}</section>`
        : !rows.length ? blank('folder', q ? `Nothing for “${s.query}”` : 'Empty')
        : repeat(rows, (e) => e.name, (e) => html`<row title=${e.name} titleLines="2" icon=${iconOf(e)} subtitle=${e.detail || nothing} detailAt=${(entry.get(e.name) || {}).mtimeMs || nothing} detailPlace="title" nav=${e.dir} @tap=${() => open(s, e, all)}>
          ${e.dir ? nothing : html`<actions edge="leading" full menu="press"><button icon="share" tone="accent" @tap=${() => download(s.id, e.path)}>Share</button></actions>`}
          ${change ? html`<actions menu="press"><button icon="copy" place="menu" copy=${e.path}>Copy its path</button>
            <button icon="trash" role="destructive" confirm=${{ title: `Remove ${e.name}?`, message: e.dir ? 'It goes with everything in it.' : 'It can\'t be brought back.', label: 'Remove', destructive: true }}
              @tap=${async () => { if (await act('remove', () => app.remove(s.id, e.path, e.dir))) said(`${e.name} removed`, 'trash'); }}>Remove</button></actions>` : nothing}
        </row>`)}
    </list>
  </screen>`;
}

// fileScreen: a text file's first VIEW_MAX bytes.
export function fileScreen(s) {
  const app = ctx.app;
  const f = app.files && app.files.file && app.files.file.path === s.path ? app.files.file : null;
  const share = () => download(s.id, s.path);
  return html`<screen title=${F.baseName(s.path)} subtitle=${f && f.size != null ? F.bytes(f.size) : F.parentPath(s.path)} style="scroll">
    <toolbar><button icon="copy" copy=${f && !f.busy && !f.binary ? f.text : nothing} ?disabled=${!f || f.busy || f.binary}>Copy</button><button icon="share" @tap=${share}>Share</button></toolbar>
    ${!f || f.busy ? html`<skeleton kind="text" lines="12"/>`
      : f.err ? html`<notice tone="danger" text=${f.err}/>`
      : f.binary ? blank('file', 'Not a text', 'Share it', share)
      : html`<code text=${f.text}/>${f.truncated ? html`<text style="footnote" tone="muted" text=${`The first ${F.bytes(M.VIEW_MAX)} of ${F.bytes(f.size)}`}/>` : nothing}`}
  </screen>`;
}
