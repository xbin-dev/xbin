// native/file.js — one of the conversation's files, to read and to write on
// a phone: markdown as it reads, a table as a table, code in its own type
// with lines that wrap or not; Edit puts the caret in it. What is typed is
// kept (on the phone, by run and path) until it is saved or dropped, so
// leaving the screen loses nothing. A save sends back the version it began
// from: a change the agent made meanwhile is said with the three ways on
// (compare, keep mine, take it), and neither side is lost. A save can be
// taken back, and the earlier versions are a list of their own: each against
// the one that is there now, whole, to share or to put back.
//
// The words and rules: model/files.js; the diff: model/patch.js. An app
// before `field` rev 3 writes in a box.
//
//   fileScreens        {file, versions, version}, for native/tools.js's stack
//   hasDraft(run, path)  something typed there isn't saved
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { cleanPath, codeKeys, counted, indentOf, isPage, isText, kindOf, meanwhile, pathProblem, tableOf, whoWrote } from '../model/files.js';
import { cut } from '../model/call.js';
import { patchOf } from '../model/patch.js';
import { ui, ctx, push, base, dl, raw, picture, IMAGE, draftOf, setDraft } from './ui.js';
import { act, again, asks, can, drop, failed, load, may, narrow, offerUndo, reading, refreshRun, runTitle, stale, told, uploadTo, waiting } from './screen-kit.js';
import { openRender } from './reader.js';
import { openPicture, side, tall, CARD } from './media.js';

const shaOf = (f) => String((f && f.sha256) || '').slice(0, 12);
const me = () => (ctx.app.me || {}).user || '';

// --- what is typed and not saved ------------------------------------------------------------

const drafts = new Map(); // `${run}:${path}` → {text, base (the version it began from), name (a new file's path)}
const keyOf = (run, path) => `${run}:${path || ''}`;
const KEPT = 'file:';
const store = () => { try { return native.store; } catch { return null; } };
let read = false, later = null;
function readDrafts() {
  if (read) return;
  read = true;
  const st = store();
  if (!st) return;
  st.keys(KEPT).then((keys) => Promise.all(keys.map((k) => st.get(k).then((d) => { const id = k.slice(KEPT.length); if (d && typeof d.text === 'string' && !drafts.has(id)) drafts.set(id, d); }))))
    .then(() => { if (drafts.size) ctx.paint(); }).catch(() => {});
}
function keep(id, d) {
  if (d) drafts.set(id, d); else drafts.delete(id);
  clearTimeout(later);
  const write = () => { const st = store(); if (st) (d ? st.set(KEPT + id, d) : st.delete(KEPT + id)).catch(() => {}); };
  if (d) later = setTimeout(write, 400); else write();
}
/** hasDraft(run, path): what was typed into it isn't saved. */
export function hasDraft(run, path) { readDrafts(); return drafts.has(keyOf(run, path)); }

// --- one file --------------------------------------------------------------------------------

const wrap = { on: true };
const STEP = 20000;
let typing = 0; // each opening of the editor asks for the caret with a word of its own

/** longText(s, text, o): a text of any length: its start, and more of it when asked. */
export function longText(s, text, { slot = 'n', copy = true, wrapped = wrap.on } = {}) {
  const { text: shown, left } = cut(text, s[slot] || STEP);
  return html`<code text=${shown} copy=${copy && !left} wrap=${wrapped}/>
    ${left ? html`<button icon="expand" @tap=${() => { s[slot] = (s[slot] || STEP) + 2 * STEP; ctx.paint(); }}>${`Show more, ${counted(Math.ceil(left / 1000), 'thousand')} characters left`}</button>` : nothing}`;
}

const facts = (s) => html`<stack axis="h" gap="m" wrap>
  ${s.updated ? html`<time at=${s.updated * 1000} format="relative" style="footnote" tone="muted"/>` : nothing}
  ${[whoWrote(s.source, me()), actions.fmtBytes(Number(s.bytes) || 0), s.version > 1 ? `Version ${s.version}` : ''].filter(Boolean).map((x) => html`<text style="footnote" tone="muted">${x}</text>`)}
</stack>`;

function quoteIt(run, path, text) {
  const was = draftOf(run), q = String(text).split('\n').map((l) => `> ${l}`).join('\n');
  setDraft(`${was}${was ? '\n\n' : ''}From \`${path}\`:\n${q}\n\n`, run);
  told('Added to your message', 'quote');
}

// a link in a file: a page of the web, or another file of the conversation
function follow(s, href) {
  if (/^https?:/i.test(href)) return Promise.resolve().then(() => native.open(href)).catch((e) => { s.err = e.message; ctx.paint(); });
  const dir = s.path.slice(0, -base(s.path).length), parts = [];
  for (const p of (href.startsWith('/') ? href : dir + href).split(/[?#]/)[0].split('/')) { if (p === '..') parts.pop(); else if (p && p !== '.') parts.push(p); }
  let to = parts.join('/');
  try { to = decodeURIComponent(to); } catch { /* as it is */ }
  if (to && to !== s.path) isPage(to) ? openRender(s.run, to, 0, false) : push({ kind: 'file', run: s.run, path: to });
  return null;
}

const SELECTION = [{ id: 'quote', label: 'Quote', icon: 'quote' }];
function readTpl(s) {
  const kind = kindOf(s.meta || { path: s.path }), text = s.text || '';
  const menu = may(s.run) ? { selectionMenu: SELECTION, selection: (e) => quoteIt(s.run, s.path, e.text) } : {};
  if (!text) return html`<text tone="muted">Empty</text>`;
  if (kind === 'writing' && /\.(md|markdown)$/i.test(s.path) && text.length < 100000) {
    return html`<markdown source=${text} selectable selectionMenu=${menu.selectionMenu || nothing} @selection=${menu.selection || nothing} @link=${(e) => follow(s, e.href)}/>`;
  }
  if (kind === 'table' && can('markdown.tables')) {
    const t = s.table && s.table.of === text ? s.table : (s.table = { of: text, t: tableOf(text, s.path) });
    if (t.t && !s.asText) {
      return html`<markdown source=${t.t.source} selectable/>
        <text style="footnote" tone="muted">${t.t.cut ? `The first rows of ${t.t.rows}` : counted(t.t.rows, 'row')}</text>`;
    }
  }
  return longText(s, text);
}

function fileTpl(s) {
  readDrafts();
  const id = keyOf(s.run, s.path);
  let d = drafts.get(id);
  if (s.path && !s.opened && d) s.editing = true; // it was left with something typed
  s.opened = true;
  load(s, async () => {
    if (!s.path) { s.files = await actions.files(s.run); s.text = ''; s.version = 0; return; }
    const f = await actions.file(s.run, s.path);
    Object.assign(s, { meta: f, text: f.content || '', version: f.version, bytes: f.bytes, updated: f.updated, source: f.source, moved: null });
  });
  s.check = () => actions.files(s.run).then((all) => { // (the agent wrote something: is it this one?)
    const f = all.find((x) => x.path === s.path) || null;
    d = drafts.get(id);
    if (!s.editing || !d) { if (f && f.version !== s.version) { s.loaded = false; ctx.paint(); } return; }
    s.moved = meanwhile({ base: d.base }, f);
    ctx.paint();
  }).catch(() => {});
  const m = s.meta;
  if (m && m.binary && m.content === undefined) return binaryTpl(s, m);

  const fresh = !s.path, writer = may(s.run) && !(m && m.binary), edit = writer && (fresh || !!s.editing);
  const now = d ? d.text : s.text || '', name = d && fresh ? d.name || '' : '', problem = fresh ? pathProblem(name, s.files) : '';
  const dirty = fresh ? !!cleanPath(name) && !problem : !!d && d.text !== s.text;
  const type = (o) => {
    const was = dirty, next = { text: now, base: s.version || 0, name, ...drafts.get(id), ...o };
    if (!fresh && next.text === s.text) { keep(id, null); } else keep(id, next);
    const p = fresh ? pathProblem(next.name, s.files) : '', will = fresh ? !!cleanPath(next.name) && !p : next.text !== s.text;
    if (will !== was || p !== problem) ctx.paint();
  };
  const stop = () => { s.editing = false; if (fresh) drop(s); };
  const discard = act(s, () => {
    const had = drafts.get(id);
    keep(id, null); s.moved = null; stop();
    if (had && (had.text !== s.text || fresh)) offerUndo(s, 'Changes dropped', () => { keep(id, had); if (fresh) push({ kind: 'file', run: s.run, path: null }); else s.editing = true; }, 'undo');
  });
  const save = (over = 0) => act(s, async () => {
    const draft = drafts.get(id) || { text: now, base: s.version || 0, name }, path = s.path || cleanPath(draft.name), before = s.text, from = over || draft.base;
    if (!path) return;
    s.saving = true; ctx.paint();
    let r;
    try { r = await actions.saveFile(s.run, { path, content: draft.text, version: s.path ? from : 0 }); } catch (e) {
      const f = ((await actions.files(s.run).catch(() => null)) || []).find((x) => x.path === path) || null; // written meanwhile (the backend's 409)
      s.moved = s.path ? meanwhile({ base: from }, f) : null;
      if (s.moved) return;
      throw e;
    } finally { s.saving = false; }
    keep(id, null);
    Object.assign(s, { path, text: draft.text, version: r.version, bytes: r.bytes, updated: Date.now() / 1000, source: { kind: 'person', by: me() }, meta: { ...(m || {}), path, version: r.version }, moved: null, editing: false, n: 0 });
    stale('files', s.run);
    for (const x of ui.stack) if (x.kind === 'render' && x.run === s.run && x.path === path) { x.ver = r.version; x.loaded = false; }
    refreshRun();
    if (fresh) told(`Saved ${base(path)}`, 'check');
    else {
      offerUndo(s, 'Saved', async () => {
        await actions.saveFile(s.run, { path, content: before, version: r.version });
        s.loaded = false; stale('files', s.run); stale('render', s.run);
      }, 'check');
    }
  })();
  const take = act(s, () => {
    const had = drafts.get(id);
    keep(id, null); s.moved = null; s.editing = false; s.loaded = false;
    if (had) offerUndo(s, 'Your changes dropped', () => { keep(id, had); s.editing = true; }, 'undo');
  });

  const movedTpl = () => (!s.moved ? nothing : html`<notice tone="warn" title=${s.moved.gone ? 'Deleted while you were writing' : `Version ${s.moved.version} came while you were writing`}>
    ${can('notice', 2) ? html`${s.moved.gone ? nothing : html`<button @tap=${() => push({ kind: 'version', run: s.run, path: s.path, v: s.moved.version, mine: true })}>Compare</button>`}
      <button role="primary" @tap=${() => save(s.moved.gone ? -1 : s.moved.version)}>Keep mine</button>
      ${s.moved.gone ? nothing : html`<button @tap=${take}>Take it</button>`}` : nothing}
  </notice>
  ${can('notice', 2) ? nothing : html`<stack axis="h" gap="s" wrap><button role="primary" @tap=${() => save(s.moved.gone ? -1 : s.moved.version)}>Keep mine</button><button @tap=${take}>Take it</button></stack>`}`);

  const kind = fresh ? kindOf({ path: name || 'x.md' }) : kindOf(m || { path: s.path }), prose = kind === 'writing', md = prose && /\.(md|markdown)$/i.test(s.path || name);
  const plain = can('field', 3);
  if (edit && s.focus === undefined) s.focus = `edit-${++typing}`;
  if (!edit) s.focus = undefined;
  const nested = can('menu', 3);
  const editor = () => html`
    ${fresh ? html`<field label="Name" ?inline=${plain} align=${plain ? 'start' : nothing} ?plain=${plain} placeholder="notes/plan.md" value=${name} error=${problem || nothing} capitalize="none" correct=${false} submit="next"
        focus=${`name-${s.focus}`} @input=${(e) => type({ name: e.value })} @submit=${() => { s.focus = `edit-${++typing}`; s.body = true; ctx.paint(); }}/><divider/>` : nothing}
    <field kind="multiline" label=${plain ? nothing : s.path || 'Content'} ?plain=${plain} maxLines=${plain ? 0 : nothing} minLines=${plain ? 16 : nothing} value=${now} placeholder=${fresh ? 'Write here' : nothing} format=${md ? 'markdown' : nothing}
      capitalize=${prose ? nothing : 'none'} correct=${prose ? nothing : false} focus=${!fresh || s.body ? s.focus : nothing} caret="start" ?mono=${!prose} insert=${s.insert || nothing} @input=${(e) => type({ text: e.value })}>
      ${plain && can('button', 6) ? html`<toolbar>${kind === 'code' || kind === 'page' ? keysOf(s, kind, now) : nothing}${addTo(s, md)}</toolbar>` : nothing}
    </field>`;
  return html`<screen title=${s.path ? base(s.path) : 'New file'} subtitle=${fresh ? runTitle(s.run) : s.path.includes('/') ? s.path.slice(0, -base(s.path).length - 1) : nothing} style="scroll" ?refreshable=${!edit} @refresh=${again(s)}>
    <toolbar>
      ${edit ? html`<button role="primary" shortcut="cmd+s" ?disabled=${!dirty} ?busy=${!!s.saving} @tap=${() => save()}>Save</button>`
        : writer && s.text !== undefined ? html`<button shortcut="cmd+e" @tap=${() => { s.editing = true; ctx.paint(); }}>Edit</button>` : nothing}
      ${fresh ? nothing : html`<menu icon="ellipsis" label="More">
        ${edit ? html`<button icon="undo" @tap=${discard}>${d ? 'Drop the changes' : 'Stop editing'}</button><divider/>` : nothing}
        ${isPage(s.path) ? html`<button icon="eye" @tap=${() => openRender(s.run, s.path, s.version, false)}>Open the page</button>` : nothing}
        <button icon="share" @tap=${act(s, () => native.share({ file: dl(s.run, s.path) }))}>Share</button>
        <button icon="copy" copy=${now}>Copy all of it</button>
        ${s.version > 1 ? html`<button icon="history" @tap=${() => push({ kind: 'versions', run: s.run, path: s.path })}>Versions</button>` : nothing}
        ${nested && !edit && kind === 'table' ? html`<toggle label="As text" value=${!!s.asText} @change=${(e) => { s.asText = !!e.value; ctx.paint(); }}/>` : nothing}
        ${nested && !edit && (kind === 'code' || s.asText || (prose && !md)) ? html`<toggle label="Wrap lines" value=${wrap.on} @change=${(e) => { wrap.on = !!e.value; ctx.paint(); }}/>` : nothing}
      </menu>`}
    </toolbar>
    ${failed(s, s.text === undefined ? again(s) : null)}
    ${movedTpl()}
    ${s.text === undefined && !fresh ? (s.err ? nothing : reading(12)) : edit ? editor() : html`${facts(s)}${readTpl(s)}`}
  </screen>`;
}

// keysOf(s, kind, now): what a phone's keyboard hides from who writes code, over it
const keysOf = (s, kind, now) => codeKeys(kind, indentOf(now, s.path || '')).map(([label, spoken, text, after]) => html`
  <button spoken=${spoken} @tap=${() => { s.insert = { id: String(++typing), text, ...(after ? { after } : {}) }; ctx.paint(); }}>${label}</button>`);

// addTo(s, md): a picture or a file into what is being written: it goes among the conversation's files, its name into the text
function addTo(s, md) {
  return html`<button icon="paperclip" attach=${uploadTo(s.run, ['photos', 'camera', 'files'])} @uploaded=${(e) => {
    const r = e.response || {};
    if (r.error || !r.path) s.err = `${e.name}: ${r.error || 'it was not added'}`;
    else { s.insert = { id: String(++typing), text: md ? `${/^image\//.test(r.mime || '') ? '!' : ''}[${base(r.path)}](${r.path})` : r.path }; stale('files', s.run); }
    ctx.paint();
  }}>Add a file</button>`;
}

// what isn't words, for an app without a viewer of its own (native/files.js look opens the app's)
function binaryTpl(s, m) {
  const img = IMAGE.test(m.mime || '') ? { run: s.run, path: s.path, version: m.version || 0, sha: shaOf(m), mime: m.mime, bytes: m.bytes || 0, w: m.w || 0, h: m.h || 0 } : null;
  const open = () => native.preview([{ src: img ? picture(img) : raw(s.run, s.path), name: base(s.path), mime: m.mime || '' }]).catch((e) => { s.err = e.message; ctx.paint(); });
  return html`<screen title=${base(s.path)} subtitle=${`${m.mime || 'binary'}, ${actions.fmtBytes(Number(m.bytes) || 0)}`} style="scroll">
    <toolbar><button icon="share" @tap=${act(s, () => native.share({ file: dl(s.run, s.path) }))}>Share</button></toolbar>
    ${failed(s)}
    ${img ? html`<image src=${picture(img, CARD)} w=${side(img.w)} h=${side(img.h)} alt=${base(s.path)} height=${tall(img, 'xl')} @tap=${() => (can('preview') ? open() : openPicture(img))}/>`
      : html`<empty icon="file" title=${can('preview') ? base(s.path) : 'No preview'}>${can('preview') ? html`<button @tap=${open}>Open</button>` : nothing}</empty>`}
  </screen>`;
}

// --- its versions -----------------------------------------------------------------------------

function versionsTpl(s) {
  load(s, async () => { s.list = (await actions.fileVersions(s.run, s.path)).versions || []; });
  const list = s.list || [], rich = can('row', 5);
  const open = (v) => (!isText(v) && can('preview')
    ? native.preview(list.map((x) => ({ src: `${raw(s.run, s.path)}&v=${x.version}`, name: `Version ${x.version}, ${base(s.path)}`, mime: x.mime || '' })), list.indexOf(v)).catch((e) => { s.err = e.message; ctx.paint(); })
    : push({ kind: 'version', run: s.run, path: s.path, v: v.version }));
  return html`<screen title="Versions" subtitle=${base(s.path)} style="list" refreshable @refresh=${again(s)}>
    ${failed(s, again(s))}
    ${!s.list ? (s.err ? nothing : waiting(4)) : html`<list style=${rich ? 'plain' : nothing}>${repeat(list, (v) => v.version, (v, i) => html`
      <row title=${whoWrote(v.source, me()) || `Version ${v.version}`} subtitle=${[whoWrote(v.source, me()) ? `Version ${v.version}` : '', actions.fmtBytes(Number(v.bytes) || 0)].filter(Boolean).join(', ')} icon=${v.source && v.source.kind === 'person' ? 'person' : 'agent'}
        detailAt=${v.updated ? v.updated * 1000 : nothing} detailPlace=${rich ? 'title' : nothing} badge=${i ? nothing : 'Current'} badgeTone=${rich ? 'ok' : nothing} nav @tap=${() => open(v)}/>`)}</list>`}
  </screen>`;
}

function versionTpl(s) {
  load(s, async () => {
    const [then, now] = await Promise.all([actions.file(s.run, s.path, s.v), s.mine ? null : actions.file(s.run, s.path)]);
    s.then = then;
    s.now = s.mine ? { content: (drafts.get(keyOf(s.run, s.path)) || {}).text || '', version: 0 } : now;
    s.diff = patchOf(then.content || '', s.now.content || '');
  });
  const cur = s.now && s.now.version === s.v && !s.mine, d = s.diff || { patch: '' }, same = !d.patch;
  const mode = s.mode || (cur || same ? 'text' : 'changes');
  const restore = act(s, async () => {
    const r = await actions.saveFile(s.run, { path: s.path, content: s.then.content || '', version: s.now.version });
    const was = s.now;
    stale('files', s.run); stale('render', s.run); stale('versions', s.run);
    for (const x of ui.stack) if (x.kind === 'file' && x.run === s.run && x.path === s.path) x.loaded = false;
    refreshRun();
    offerUndo(s, `Version ${s.v} is back`, async () => {
      await actions.saveFile(s.run, { path: s.path, content: was.content || '', version: r.version });
      for (const x of ui.stack) if (x.run === s.run && x.path === s.path) x.loaded = false;
      stale('files', s.run);
    }, 'history');
    drop(s);
  });
  return html`<screen title=${s.mine ? 'Yours and theirs' : `Version ${s.v}`} subtitle=${base(s.path)} style="scroll">
    <toolbar>
      ${!s.mine && s.then && !cur && may(s.run) ? html`<button role="primary" confirm=${asks({ title: `Put version ${s.v} back?`, label: 'Put it back' })} @tap=${restore}>Put back</button>` : nothing}
      ${s.then ? html`<button icon="share" @tap=${act(s, () => native.share({ file: `${raw(s.run, s.path)}&v=${s.v}` }))}>Share</button>` : nothing}
    </toolbar>
    ${failed(s, again(s))}
    ${!s.then ? (s.err ? nothing : reading(12)) : html`
      ${cur ? nothing : html`<picker style="segmented" value=${mode} options=${[{ value: 'changes', label: s.mine ? 'What you changed' : 'What changed since' }, { value: 'text', label: 'The whole file' }]}
        @change=${(e) => { s.mode = e.value; ctx.paint(); }}/>`}
      ${mode === 'changes' ? (same ? html`<empty icon="check" title="The same as now"/>` : html`<diff files=${[{ path: s.path, status: 'modified', add: d.add, del: d.del }]} patch=${d.patch} wrap=${narrow()}/>`)
        : longText(s, s.then.content || '')}`}
  </screen>`;
}

export const fileScreens = { file: fileTpl, versions: versionsTpl, version: versionTpl };
