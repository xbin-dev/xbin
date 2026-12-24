// native/tools.js — the screens pushed over a conversation: its memory
// blocks, its session files (a viewer/editor, share/export, the render
// preview), the skill library, the run tree (cost, stop), and one tool
// call in full. The web shows these in conv-panel.js, its settings, the run
// tree and the render pane; both make the same calls (model/actions.js). Each
// screen is an entry of ui.stack ({kind, …}); what it loaded lives on the entry.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { ui, ctx, push, fmtN, clip, base, when, picture, raw, dl, zip, IMAGE } from './ui.js';
import { fmtBytes } from '../model/actions.js';
import { renderDoc } from './render-doc.js';
import { liveLabel, probeWords } from '../model/live.js';
import { settingsScreens } from './settings.js';
import { docOf } from '../model/settings.js';
import { sandboxScreens } from './sandboxes.js';
import { abovePlace, rev2 } from './nav.js';
import { fileTree, hasDirs, toggled } from '../model/file-tree.js';
import { ZOOMS, stepZoom, zoomLabel, loadZoom, saveZoom } from '../model/preview-zoom.js';
import { linksOf } from '../model/report-links.js';
import { traceScreens } from './debug.js'; // Diagnose context: the instance's debug page in a canvas (D355)
import { flowKit } from '../model/flows.js';
import { flowScreens } from './flow.js'; // a workflow's agents, one of them, its script (D411)
import { whyScreens } from './why.js'; // an agent message's Why? (D356)
import { mediaScreens, openPicture, side, tall, CARD } from './media.js'; // the images its agents looked at (D398)

const isHtml = (p) => /\.html?$/i.test(p || '');

// load runs a screen's loader once (and again on refresh), saying why it failed.
function load(s, fn) {
  if (s.loaded) return;
  s.loaded = true;
  s.err = '';
  Promise.resolve().then(() => fn(s)).catch((e) => { s.err = e.message; }).finally(() => ctx.paint());
}
const reload = (s) => () => { s.loaded = false; ctx.paint(); };
const errTpl = (s) => (s.err ? html`<section><notice tone="danger" text=${s.err}/></section>` : nothing);

// act runs a change on a screen: its error stays on the screen.
const act = (s, fn) => async (...a) => {
  s.err = '';
  try { await fn(...a); } catch (e) { s.err = e.message; }
  ctx.paint();
};

// refreshView re-reads the open run's state after an edit the stream does not
// carry (memory blocks, session files) — the counts in the menu follow; the
// transcript held stays.
function refreshView() {
  const app = ctx.app;
  if (app.sel != null) app.session.refresh(app.sel).then(() => ctx.paint()).catch(() => {});
}
const stale = (kind, run) => { for (const s of ui.stack) if (s.kind === kind && s.run === run) s.loaded = false; };

const SCREENS = { task: taskTpl, memory: memoryTpl, files: filesTpl, file: fileTpl, skills: skillsTpl, skill: skillTpl, tree: treeTpl, call: callTpl, render: renderTpl, live: liveTpl, ports: portsTpl };

// toolScreen: a tool entry of the stack (native/nav.js) as its screen — over
// the conversation, a project, the list… (native/main.js draws the stack). opts:
// how it is shown — {close} when it sits beside its conversation (the render
// preview in halves, D208) rather than pushed.
export function toolScreen(s, opts = {}) {
  const tpl = SCREENS[s.kind] || settingsScreens[s.kind] || sandboxScreens[s.kind] || traceScreens[s.kind] || flowScreens[s.kind] || whyScreens[s.kind] || mediaScreens[s.kind];
  // a kind this file doesn't know is a seam's (ctx.ext.screen, native/ext.js)
  return tpl ? tpl(s, opts) : ctx.ext.screen(s) || html`<screen title="?"/>`;
}

// --- the task (D133) ------------------------------------------------------------------------

// titleOf(run): whose tool a screen is, under its title: the conversation's (nothing to say beside it on a wide screen)
const titleOf = (run) => { const v = ctx.app.session.merged(run); return (v && v.run.title) || (ctx.app.convs.find(run) || {}).title || nothing; };
// may(run): may this person change what is the conversation's? (a viewer reads)
const may = (run) => { const v = ctx.app.session.merged(run); return !v || ctx.app.rules.access(v).talk; };

// taskTpl: every request the conversation was given, verbatim, oldest first —
// its task ledger, read-only (the agent sees it pinned at the top of its
// context). The web unfolds the same list under its head.
function taskTpl(s) {
  load(s, async () => { s.asks = await actions.asks(s.run); });
  return html`<screen title="Task" subtitle=${titleOf(s.run)} style="form" refreshable @refresh=${reload(s)}>
    ${errTpl(s)}
    ${!s.asks ? html`<section><progress label="Loading…"/></section>` : s.asks.length ? repeat(s.asks, (a) => a.id, (a) => html`
      <section title=${`#${a.seq} ${ctx.app.rules.askFrom(a)}`} badge=${a.live ? nothing : 'compacted'} footer=${when(a.at * 1000)}>
        <text selectable>${a.text}</text>
      </section>`) : html`<section><empty title="No requests recorded"/></section>`}
    ${ctx.ext.task(s) || nothing}
  </screen>`;
}

// --- memory ------------------------------------------------------------------------------

// memoryTpl: the conversation's memory blocks, each saved when it is left (as on the web); one being typed when
// Back is tapped is saved too (s.flush: native/main.js)
function memoryTpl(s) {
  load(s, async () => { s.memory = await actions.memory(s.run); s.edit = s.edit || {}; });
  const entries = Object.entries(s.memory || {}), can = may(s.run);
  const put = (key, value) => act(s, async () => {
    await actions.setMemory(s.run, key, value);
    delete s.edit[key];
    s.saved = key;
    s.memory = await actions.memory(s.run);
    refreshView();
  })();
  s.flush = () => { for (const [k, v] of Object.entries(s.edit || {})) if (v !== String((s.memory || {})[k] ?? '')) put(k, v); };
  return html`<screen title="Memory" subtitle=${titleOf(s.run)} style="form" refreshable @refresh=${reload(s)}>
    ${errTpl(s)}
    ${!s.memory ? html`<section><progress label="Loading…"/></section>` : entries.length ? html`<section>${repeat(entries, ([k]) => k, ([k, v]) => html`
      <row title=${k} mono="title" badge=${s.saved === k ? 'saved' : nothing}>
        ${can ? html`<actions><button icon="trash" role="destructive" confirm=${{ title: `Delete "${k}" from its memory?`, label: 'Delete', destructive: true }}
          @tap=${act(s, async () => { await actions.deleteMemory(s.run, k); delete s.edit[k]; s.loaded = false; refreshView(); })}>Delete</button></actions>
          <field kind="multiline" value=${s.edit[k] ?? String(v)} @input=${(e) => { s.edit[k] = e.value; }} @change=${(e) => { if (e.value !== String(v)) put(k, e.value); else delete s.edit[k]; }}/>`
          : html`<text selectable>${String(v)}</text>`}
      </row>`)}</section>` : html`<section><empty icon="database" title="No memory yet"/></section>`}
    ${can ? html`<section title="Add">
      <field label="Key" inline value=${s.key || ''} @input=${(e) => { s.key = e.value; }}/>
      <field label="Value" kind="multiline" value=${s.value || ''} @input=${(e) => { s.value = e.value; }}/>
      <button icon="plus" @tap=${() => { const k = (s.key || '').trim(); if (k) { put(k, s.value || ''); s.key = ''; s.value = ''; } }}>Add</button>
    </section>` : nothing}
  </screen>`;
}

// --- files ---------------------------------------------------------------------------------

// filesTpl: the conversation's files as the tree of their directories
// (model/file-tree.js: a directory that holds only another is one row with
// it), or as one list, a pick kept per person (the ⋯; the web's, the same).
// A file opens, renders (HTML), shares and goes from its row; a directory
// folds, and shares as a zip or goes whole. Select picks several, a directory
// what it holds, to share as one zip or delete with one confirmation (D207).
// The bulk actions sit in a bottom toolbar on an app of rev 2, above the list
// on one of rev 1; an app before `row` rev 4 draws the caret as the icon and
// steps the names in with spaces.
let flat = null; // one list instead of the tree: the person's pick, read once
function filesTpl(s) {
  if (flat === null) { flat = false; actions.loadFilesFlat().then((on) => { flat = on; ctx.paint(); }).catch(() => {}); }
  load(s, async () => {
    s.files = await actions.files(s.run);
    if (s.picked) for (const p of [...s.picked]) if (!s.files.some((f) => f.path === p)) s.picked.delete(p); // gone since
  });
  s.folds = s.folds || { shut: new Set(), open: new Set() };
  const files = Array.isArray(s.files) ? s.files : [], can = may(s.run);
  const pick = s.picked || null; // a Set of paths while selecting
  const n = pick ? pick.size : 0;
  const every = n > 0 && n === files.length;
  const words = (k) => `${k} file${k === 1 ? '' : 's'}`;
  const share = (paths) => act(s, () => native.share({ file: zip(s.run, paths.length === files.length ? [] : paths) }));
  const remove = (paths) => act(s, async () => {
    const r = await actions.deleteFiles(s.run, paths);
    closeRenders(s.run, r.deleted);
    s.picked = null; s.loaded = false; refreshView();
    if (r.failed.length) throw new Error(`${r.failed.length} not deleted: ${r.failed.map((f) => `${f.path} (${f.error})`).join(', ')}`);
  });
  const ask = (k) => ({ title: `Delete ${words(k)}?`, label: 'Delete', destructive: true });
  const chosen = () => files.map((f) => f.path).filter((p) => pick.has(p));
  const bulk = pick ? [
    html`<button icon="share" ?disabled=${!n} @tap=${() => share(chosen())()}>Share as zip</button>`,
    can ? html`<button icon="trash" role="destructive" ?disabled=${!n} confirm=${ask(n)} @tap=${() => remove(chosen())()}>Delete</button>` : nothing,
  ] : [];
  const bottom = rev2('toolbar'), tree = can4('row');
  const box = (k, of) => (k && k === of ? 'check-square' : k ? 'minus-square' : 'square');
  const at = (depth, name) => (tree || !depth ? name : INDENT.repeat(Math.min(depth, 6)) + name);

  const dirRow = (d) => {
    const m = pick ? d.files.filter((p) => pick.has(p)).length : 0;
    const tap = pick ? () => { for (const p of d.files) if (m === d.files.length) pick.delete(p); else pick.add(p); ctx.paint(); }
      : () => { s.folds = toggled(s.folds, d); ctx.paint(); };
    return html`<row title=${at(d.depth, d.name)} level=${tree ? d.depth : nothing} open=${tree ? d.open : nothing} ?selected=${pick && m === d.files.length} icon=${pick ? box(m, d.files.length) : tree ? 'folder' : d.open ? 'expand' : 'forward'}
      detail=${d.open && !pick ? nothing : words(d.files.length)} @tap=${tap}>
      ${pick ? nothing : html`<actions><button icon="share" @tap=${share(d.files)}>Share as zip</button>
        ${can ? html`<button icon="trash" role="destructive" confirm=${{ ...ask(d.files.length), message: d.dir }} @tap=${remove(d.files)}>Delete</button>` : nothing}</actions>`}
    </row>`;
  };
  const fileRow = (f, depth) => {
    const name = depth == null ? base(f.path) : at(depth, base(f.path)), dir = depth == null ? f.path.slice(0, f.path.length - base(f.path).length) : '';
    const lead = { title: name, sub: dir || nothing, level: tree && depth != null && dirs ? depth : nothing };
    if (pick) return html`<row title=${lead.title} subtitle=${lead.sub} level=${lead.level} ?selected=${pick.has(f.path)} icon=${pick.has(f.path) ? 'check-square' : 'square'} detail=${fmtBytes(Number(f.bytes) || 0)}
      @tap=${() => { if (pick.has(f.path)) pick.delete(f.path); else pick.add(f.path); ctx.paint(); }}/>`;
    return html`<row title=${lead.title} subtitle=${lead.sub} level=${lead.level} icon=${fileIcon(f)} detail=${fmtBytes(Number(f.bytes) || 0)} nav @tap=${() => push({ kind: 'file', run: s.run, path: f.path })}>
      <actions>
        ${isHtml(f.path) ? html`<button icon="eye" @tap=${() => openRender(s.run, f.path, f.version, false)}>Render</button>` : nothing}
        <button icon="share" @tap=${act(s, () => native.share({ file: dl(s.run, f.path) }))}>Share</button>
        ${can ? html`<button icon="trash" role="destructive" confirm=${{ title: `Delete "${f.path}"?`, label: 'Delete', destructive: true }}
          @tap=${act(s, async () => {
            await actions.deleteFile(s.run, f.path);
            closeRenders(s.run, [f.path]);
            s.loaded = false; refreshView();
          })}>Delete</button>` : nothing}
      </actions>
    </row>`;
  };
  const dirs = hasDirs(files), asList = flat || !dirs;
  return html`<screen title=${pick ? (n ? `${n} selected` : 'Select files') : 'Files'} subtitle=${pick ? nothing : titleOf(s.run)} style="list" refreshable @refresh=${reload(s)}>
    <toolbar>${pick ? html`
      <button @tap=${() => { s.picked = new Set(every ? [] : files.map((f) => f.path)); ctx.paint(); }}>${every ? 'Select none' : 'Select all'}</button>
      <button role="primary" @tap=${() => { s.picked = null; ctx.paint(); }}>Done</button>` : html`
      ${can ? html`<button icon="plus" @tap=${() => push({ kind: 'file', run: s.run, path: null })}>New file</button>` : nothing}
      ${files.length ? html`<menu icon="ellipsis" label="More">
        <button icon="check" @tap=${() => { s.picked = new Set(); ctx.paint(); }}>Select</button>
        ${dirs ? html`<button icon=${flat ? 'folder' : 'list'} @tap=${() => { flat = !flat; actions.saveFilesFlat(flat).catch(() => {}); ctx.paint(); }}>${flat ? 'Show directories' : 'Show one list'}</button>` : nothing}
      </menu>` : nothing}`}</toolbar>
    ${pick && bottom ? html`<toolbar place="bottom">${bulk}</toolbar>` : nothing}
    ${errTpl(s)}
    ${pick && !bottom ? html`<section>${bulk}</section>` : nothing}
    <section>
      ${!s.files ? html`<progress label="Loading…"/>` : !files.length ? html`<empty icon="folder" title="No files yet"/>`
        : asList ? repeat(files, (f) => f.path, (f) => fileRow(f, dirs ? null : 0))
        : repeat(fileTree(files, s.folds), (r) => r.dir || r.file.path, (r) => (r.dir ? dirRow(r) : fileRow(r.file, r.depth)))}
    </section>
  </screen>`;
}
const can4 = (name) => { try { return !!native.supports?.(name, 4); } catch { return false; } };

const fileIcon = (f) => (/^image\//.test(f.mime || '') ? 'photo' : isHtml(f.path) ? 'globe' : /\.(js|mjs|ts|py|go|css|sh|json|sql)$/i.test(f.path) ? 'code' : f.binary ? 'file' : 'doc');

// closeRenders: a deleted file's render preview (and the file's own screen)
// come off the stack — the web closes its pane the same way.
function closeRenders(run, paths) {
  const gone = (x) => ['render', 'file', 'pic'].includes(x.kind) && x.run === run && paths.includes(x.path);
  for (let i = ui.stack.length - 1; i >= 0; i--) if (gone(ui.stack[i])) ui.stack.splice(i, 1);
}

function fileTpl(s) {
  load(s, async () => {
    s.meta = s.path ? (await actions.files(s.run)).find((f) => f.path === s.path) || { path: s.path } : null;
    if (s.meta && !s.meta.binary) {
      const f = await actions.file(s.run, s.path);
      s.text = f.content || '';
      s.version = f.version;
    } else if (s.meta && IMAGE.test(s.meta.mime || '') && !s.meta.w) { // (stored before its size was: read for this one)
      const f = await actions.file(s.run, s.path);
      s.meta = { ...s.meta, w: f.w, h: f.h };
    } else if (!s.meta) { s.text = s.text ?? ''; s.version = 0; s.newPath = s.newPath ?? ''; }
  });
  const m = s.meta;
  const shareBtn = html`<button icon="share" @tap=${() => native.share({ file: raw(s.run, s.path) })}>Share</button>`;
  if (m && m.binary) {
    const img = IMAGE.test(m.mime || '') ? { run: s.run, path: s.path, version: m.version || 0, sha: (m.sha256 || '').slice(0, 12), mime: m.mime, bytes: m.bytes || 0, w: m.w || 0, h: m.h || 0 } : null;
    return html`<screen title=${base(s.path)} subtitle=${`${m.mime || 'binary'}, ${fmtBytes(Number(m.bytes) || 0)}`} style="scroll">
      <toolbar>${shareBtn}</toolbar>
      ${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}
      ${img ? html`<image src=${picture(img, CARD)} w=${side(img.w)} h=${side(img.h)} alt=${base(s.path)} height=${tall(img, 'xl')} @tap=${() => openPicture(img)}/>`
        : html`<empty icon="file" title="No preview"/>`}
    </screen>`;
  }
  const can = may(s.run);
  const save = act(s, async () => {
    const path = s.path || (s.newPath || '').trim();
    if (!path) throw new Error('Name it first');
    let r;
    try { r = await actions.saveFile(s.run, { path, content: s.text || '', version: s.path ? s.version : 0 }); } catch (e) {
      // written meanwhile (the backend's 409): the way on is the file as it is now
      const f = ((await actions.files(s.run).catch(() => null)) || []).find((x) => x.path === path);
      s.stale = !!f && !!s.path && f.version > s.version;
      throw e;
    }
    s.stale = false;
    s.path = path; s.version = r.version; s.meta = { path }; s.saved = true;
    stale('files', s.run);
    for (const x of ui.stack) if (x.kind === 'render' && x.run === s.run && x.path === path) { x.ver = r.version; x.loaded = false; }
    refreshView();
  });
  return html`<screen title=${s.path ? base(s.path) : 'New file'} subtitle=${s.path ? `v${s.version || 0}${s.saved ? ', saved' : ''}` : nothing} style="form">
    <toolbar>
      ${s.path ? html`<menu icon="ellipsis" label="More">
        ${isHtml(s.path) ? html`<button icon="eye" @tap=${() => openRender(s.run, s.path, s.version, false)}>Render</button>` : nothing}
        <button icon="copy" copy=${s.text || ''}>Copy</button>${shareBtn}</menu>` : nothing}
      ${can ? html`<button role="primary" @tap=${save}>Save</button>` : nothing}
    </toolbar>
    ${errTpl(s)}
    ${s.stale ? html`<section><button icon="refresh" @tap=${() => { s.stale = false; s.saved = false; s.loaded = false; ctx.paint(); }}>Load the new version</button></section>` : nothing}
    <section>
      ${s.path ? nothing : html`<field label="Path" inline placeholder="report.html" value=${s.newPath || ''} @input=${(e) => { s.newPath = e.value; }}/>`}
      ${can ? html`<field label=${s.path || 'Content'} kind="multiline" value=${s.text ?? ''} @input=${(e) => { s.text = e.value; s.saved = false; }}/>` : html`<text mono selectable>${s.text ?? ''}</text>`}
    </section>
  </screen>`;
}

// --- skills --------------------------------------------------------------------------------

function skillsTpl(s) {
  load(s, async () => { s.skills = await actions.skills(); });
  const list = s.skills || [];
  return html`<screen title="Skills" style="list" refreshable @refresh=${reload(s)}>
    <toolbar><button icon="plus" @tap=${() => push({ kind: 'skill', name: null })}>New skill</button></toolbar>
    ${errTpl(s)}
    <section>
      ${!s.skills ? html`<progress label="Loading…"/>` : list.length ? repeat(list, (k) => k.name, (k) => html`
        <row title=${k.name} mono="title" subtitle=${clip(k.description, 120)}
          badge=${k.owner ? `${k.owner}'s` : k.lane ? (k.lane === 'web' ? 'web' : 'internal') : nothing}
          detail=${k.updated ? when(k.updated * 1000) : nothing} nav @tap=${() => push({ kind: 'skill', name: k.name, skill: k })}>
          <actions><button icon="trash" role="destructive" confirm=${{ title: `Delete skill "${k.name}"?`, label: 'Delete', destructive: true }}
            @tap=${act(s, async () => { await actions.deleteSkill(k.name); s.loaded = false; })}>Delete</button></actions>
        </row>`) : html`<empty icon="list" title="No skills yet"/>`}
    </section>
  </screen>`;
}

function skillTpl(s) {
  if (!s.form) { const k = s.skill || {}; s.form = { name: k.name || '', description: k.description || '', content: k.content || '' }; }
  const f = s.form;
  const save = act(s, async () => {
    const name = f.name.trim();
    if (!name) throw new Error('It needs a name.');
    if (!f.content.trim()) throw new Error('It needs content.');
    await actions.saveSkill({ name, description: f.description.trim(), content: f.content });
    s.name = name;
    for (const x of ui.stack) if (x.kind === 'skills') x.loaded = false;
    ui.stack.pop();
  });
  return html`<screen title=${s.name || 'New skill'} style="form">
    <toolbar><button role="primary" @tap=${save}>Save</button></toolbar>
    ${errTpl(s)}
    <section>
      ${s.name ? html`<row title=${s.name} mono="title"/>` : html`<field label="Name" placeholder="weekly-report" value=${f.name} @input=${(e) => { f.name = e.value; }}/>`}
      <field label="Description" tip=${{ text: 'What the agent chooses it by.', doc: docOf('skills') }} value=${f.description} @input=${(e) => { f.description = e.value; }}/>
      <field label="Content" kind="multiline" value=${f.content} @input=${(e) => { f.content = e.value; }}/>
    </section>
  </screen>`;
}

// --- the run tree ---------------------------------------------------------------------

const WF_WORDS = { dep: 'waiting on', slot: 'queued, at the concurrency limit', human: 'waiting for you', sleeping: 'sleeping', cancelling: 'cancelling…' };
// a run below another is indented by its depth: em spaces, never a glyph
const INDENT = '\u2003';
const DOT = { running: 'accent', queued: 'muted', blocked: 'warn', done: 'ok', error: 'danger', cancelled: 'muted' };
const costOf = (n) => (Number(n.promptTokens) || 0) + (Number(n.completionTokens) || 0);

// treeDirty re-reads an open tree after the stream said something changed:
// one request in flight, one more if anything changed meanwhile.
export function treeDirty(s) {
  if (s.busy) { s.again = true; return; }
  s.busy = true;
  ctx.app.actions.tree(s.root).then((t) => { s.tree = t; }).catch(() => {}).finally(() => {
    s.busy = false;
    ctx.paint();
    if (s.again) { s.again = false; treeDirty(s); }
  });
}

function treeTpl(s) {
  load(s, async () => { s.tree = await ctx.app.actions.tree(s.root); });
  const t = s.tree || { nodes: [], totals: {} };
  const nodes = t.nodes || [];
  const tot = t.totals || {};
  const by = tot.byStatus || {};
  const counts = ['running', 'queued', 'blocked', 'done', 'error', 'cancelled'].filter((k) => by[k]).map((k) => `${by[k]} ${k}`).join(', ') || 'idle';
  const root = nodes.find((n) => n.id === t.root);
  const maxCost = Math.max(1, ...nodes.map(costOf));
  const byParent = new Map();
  for (const n of nodes) {
    const k = n.id === t.root ? -1 : n.parentId;
    if (!byParent.has(k)) byParent.set(k, []);
    byParent.get(k).push(n);
  }
  const rows = [];
  const walk = (list) => { for (const n of (list || []).sort((a, b) => a.created - b.created)) { rows.push(n); walk(byParent.get(n.id)); } };
  walk(byParent.get(-1));
  const sub = (n) => {
    if (n.workflow && flowKit()) return flowKit().countWords(n.workflow);
    if (n.blockReason === 'dep' && (n.blockedOn || []).length) return `waiting on ${n.blockedOn.map((i) => '#' + i).join(', ')}`;
    if (n.blockReason) return WF_WORDS[n.blockReason] || n.blockReason;
    if (n.status === 'error') return n.result || 'failed';
    return n.lastStep || '';
  };
  const app = ctx.app;
  return html`<screen title="Runs" subtitle=${counts} style="list" refreshable @refresh=${reload(s)}>
    <toolbar><button icon="stop" role="destructive" confirm=${{ title: 'Stop this conversation and every run below it?', label: 'Stop all', destructive: true }}
      @tap=${act(s, async () => { await app.actions.cancelTree(s.root); s.loaded = false; })}>Stop</button></toolbar>
    ${errTpl(s)}
    <section>
      <row title="Tokens in" detail=${fmtN(tot.promptTokens)}/>
      <row title="Tokens out" detail=${fmtN(tot.completionTokens)}/>
      <row title="Model calls" detail=${fmtN(tot.llmCalls)}/>
    </section>
    <section title="Runs" badge=${String(tot.nodes || nodes.length)}>${rows.length ? repeat(rows, (n) => n.id, (n) => html`
      <row title=${INDENT.repeat(Math.min(Number(n.depth) || 0, 4)) + (n.engine === 'workflow' ? 'workflow ' : '') + (n.title || 'run ' + n.id)} subtitle=${clip(sub(n), 160) || nothing}
        tone=${DOT[n.status] || 'muted'} detail=${costOf(n) ? fmtN(costOf(n)) : nothing} nav
        @tap=${() => app.select(n.id)}>
        ${costOf(n) ? html`<progress value=${costOf(n) / maxCost}/>` : nothing}
      </row>`) : html`<empty title=${s.tree ? 'No runs' : 'Loading…'}/>`}</section>
  </screen>`;
}

// --- one tool call in full (a long result's ↗) ----------------------------------------------

function findBlock(blocks, id) {
  for (const b of blocks || []) {
    if (b.id === id) return b;
    const inner = b.blocks && findBlock(b.blocks, id);
    if (inner) return inner;
  }
  return null;
}

function callTpl(s) {
  const b = findBlock(ctx.app.session.shown().blocks, s.id) || s.last;
  if (b) s.last = b;
  if (!b) return html`<screen title="Tool call" style="scroll"><empty title="Gone"/></screen>`;
  return html`<screen title=${b.headline} subtitle=${b.name} style="scroll">
    <text style="caption" tone="muted">arguments</text>
    <code text=${b.args || '{}'} copy wrap/>
    <text style="caption" tone="muted">${`result, ${fmtN((b.result || '').length)} characters`}</text>
    <code text=${b.result || ''} copy wrap/>
  </screen>`;
}

// --- the render preview ------------------------------------------------------------------------

// openRender shows an HTML session file as a no-script island (render-doc.js);
// live: it follows the run's newest render. links: the files the report links
// to, as its render step names them ([{href, path}], #46) — else the newest
// render of that file in the open conversation says (renderLinks). A preview
// already open is reused.
export function openRender(run, path, ver, live, links) {
  const cur = abovePlace().find((x) => x.kind === 'render'); // the open conversation's preview, not one under it
  const at = { run, path, ver: Number(ver) || 0, live: !!live, links: Array.isArray(links) ? links : null };
  if (cur) Object.assign(cur, at, { loaded: false });
  else push({ kind: 'render', ...at });
  ctx.paint();
}

// openLive shows what a preview_port step made live (D135) — and, in the
// app, no more than that: its only WebView island (canvas src=) is a tile
// WebView with the tile's bridge and frame token, which an untrusted page
// must never get (the D135 review). The page itself opens on the web, in a
// sandboxed opaque-origin frame (live.js). live: it follows the run's newest
// one.
export function openLive(run, det, live) {
  const cur = abovePlace().find((x) => x.kind === 'live' || x.kind === 'render');
  const s = { kind: 'live', run, det, live: !!live, loaded: false, src: '' };
  if (cur) { for (const k of Object.keys(cur)) delete cur[k]; Object.assign(cur, s); } else push(s);
  ctx.paint();
}

// liveTpl: what is live, and Check — what the page answers now, probed as
// its binder reaches it (GET /runs/{id}/ports/{sbx}/{port}): the status,
// the type, a refusal and what to do about it (model/live.js probeWords).
function liveTpl(s) {
  const d = s.det || {};
  const check = async () => {
    s.probe = { busy: true }; ctx.paint();
    try { s.probe = await actions.probePort(s.run, d.sandbox, d.port, d.path || '/'); } catch (e) { s.probe = { ok: false, error: e.message }; }
    ctx.paint();
  };
  const w = s.probe && !s.probe.busy ? probeWords(s.probe) : null;
  return html`<screen title="Live preview" subtitle=${liveLabel(d)} style="form">
    <notice tone="info" text="Its scripts run, so it opens only on the web: open this conversation in the browser."/>
    <section title="Port">
      <row title=${`${d.name || d.sandbox}:${d.port}${d.path || '/'}`} mono="title" icon="globe"/>
      <button icon="refresh" ?busy=${!!(s.probe && s.probe.busy)} @tap=${check}>Check</button>
      ${w ? html`<text tone=${w.tone === 'ok' ? 'ok' : 'danger'} selectable>${w.text}</text>` : nothing}
      ${w && w.hint ? html`<text style="footnote" tone="muted">${w.hint}</text>` : nothing}
    </section>
  </screen>`;
}

// ports: the Ports screen (the ▣ Sandbox screen's Ports; the web's Ports
// section of the sandbox popover, ports.js) — the conversation's live
// previews, each probed now as its binder reaches it (GET /runs/{id}/ports),
// with Open (the live preview's screen); and a probe of any port of its
// sandbox (GET /runs/{id}/ports/{sbx}/{port}): the status, the type, a
// refusal and what to do (model/live.js probeWords) — never the page.
const sbxId = (ref) => String(ref || '').slice(String(ref || '').lastIndexOf('|') + 1);
function portsTpl(s) {
  load(s, async () => { s.list = null; s.list = await actions.ports(s.run); });
  const word = (p) => {
    const w = probeWords(p);
    return html`<text tone=${w.tone === 'ok' ? 'ok' : 'danger'} selectable>${w.text}</text>
      ${w.hint ? html`<text style="footnote" tone="muted">${w.hint}</text>` : nothing}`;
  };
  const probe = async () => {
    const port = Number(s.port);
    if (!(port >= 1 && port <= 65535)) { s.probe = { ok: false, error: '1 to 65535' }; ctx.paint(); return; }
    s.probe = { busy: true }; ctx.paint();
    const sbx = sbxId(s.ref);
    try { s.probe = await actions.probePort(s.run, sbx, port, s.path || '/'); } catch (e) { s.probe = { ok: false, error: e.message }; }
    s.probe.target = { sandbox: sbx, name: s.name, port, path: s.probe.path || s.path || '/' };
    ctx.paint();
  };
  const done = s.probe && !s.probe.busy;
  return html`<screen title="Ports" subtitle=${s.name || nothing} style="form" refreshable @refresh=${reload(s)}>
    ${errTpl(s)}
    <section title="Live previews">
      ${!s.list ? html`<progress label="Probing…"/>` : !s.list.length
        ? html`<empty icon="globe" title="No live previews yet"/>`
        : repeat(s.list, (p) => `${p.sandbox}:${p.port}${p.path}`, (p) => html`<row title=${`${p.name || p.sandbox}:${p.port}${p.path}`} mono="title"
            subtitle=${probeWords(p).text} tone=${probeWords(p).tone === 'ok' ? 'ok' : 'danger'} icon="globe" nav @tap=${() => openLive(s.run, p, false)}>
            <actions><button icon="external" @tap=${() => openLive(s.run, p, false)}>Open</button></actions></row>`)}
      ${s.list ? html`<button icon="refresh" @tap=${reload(s)}>Probe again</button>` : nothing}
    </section>
    <section title="Probe a port">
      <field label="Port" kind="number" inline placeholder="8080" value=${s.port || ''} @input=${(e) => { s.port = String(e.value || '').trim(); }}/>
      <field label="Path" inline placeholder="/" value=${s.path || '/'} submit="go" @input=${(e) => { s.path = e.value; }} @submit=${probe}/>
      <button role="primary" ?busy=${!!(s.probe && s.probe.busy)} @tap=${probe}>Probe</button>
      ${done ? word(s.probe) : nothing}
      ${done && s.probe.ok ? html`<button icon="globe" @tap=${() => openLive(s.run, s.probe.target, false)}>Open</button>` : nothing}
    </section>
  </screen>`;
}

// --- the render preview's screen (D208) ------------------------------------------------------
//
// An app with canvas rev 2 shows the report as a reader: the island fills the
// screen (on a phone, the whole of it under the bar), its own page scrolls
// and pinch-zooms, − / + in a bottom toolbar set the page zoom (the app keeps
// the reader's place), and a
// tapped link to one of the run's files (renderLinks) opens the share sheet
// for it — the PDF or the workbook to act on. Before rev 2: the island at its
// largest height, − / + re-render the page scaled by CSS, and the linked
// files are rows under it, each sharing its file. On a wide screen with split
// rev 3 the reader sits beside its conversation (native/main.js layout()), with a
// Close of its own (opts.close).

// The zoom is the web's (model/preview-zoom.js, D207): its steps, and kept
// per person and tile (prefs/preview-zoom) — read once, saved on a change.
const zoomAt = { z: 1, read: false };
function readZoom() {
  if (zoomAt.read) return;
  zoomAt.read = true;
  loadZoom().then((z) => { if (z !== zoomAt.z) { zoomAt.z = z; ctx.paint(); } });
}
const can = (name, rev) => { try { return !!native.supports?.(name, rev); } catch { return false; } };

// The address the app gives a static island: a tapped link's href comes back
// relative to it (docs/native.md, canvas `link`), resolved as a browser does —
// so a report's "./out/a.pdf" is reported as "out/a.pdf".
const ISLAND = 'xbin-canvas://island/';
const resolved = (h) => {
  try { const u = new URL(String(h), ISLAND).href; return u.startsWith(ISLAND) ? u.slice(ISLAND.length) : u; } catch { return String(h); }
};

// renderLinks: the run's files the report links to — its render step's
// (detail.links), else those of the newest render of the same file in the
// open conversation (a Render from Files).
function renderLinks(s) {
  let ls = s.links;
  if (!Array.isArray(ls)) {
    ls = [];
    const v = ctx.app.session.current();
    const steps = v && v.run.id === s.run ? v.steps || [] : [];
    for (let i = steps.length - 1; i >= 0; i--) {
      if (steps[i].kind !== 'render') continue;
      let d = steps[i].detail;
      try { if (typeof d === 'string') d = JSON.parse(d); } catch { continue; }
      if (d && d.path === s.path) { ls = linksOf(d); break; }
    }
  }
  const seen = new Set();
  return ls.filter((l) => l && typeof l.href === 'string' && l.href && typeof l.path === 'string' && l.path
    && !seen.has(l.href) && seen.add(l.href));
}

// shareLinked: the share sheet for a linked file (its own name: GET /dl/).
const shareLinked = (s, l) => act(s, () => native.share({ file: dl(s.run, l.path) }))();

function renderTpl(s, opts = {}) {
  const reader = can('canvas', 2);     // fill, zoom, @link
  const bottom = can('toolbar', 2);    // − / + in a bottom toolbar
  const links = renderLinks(s);
  readZoom();
  const zoom = zoomAt.z;
  load(s, async () => {
    const f = await actions.file(s.run, s.path);
    s.src = f.content; s.version = f.version; s.drawn = null;
  });
  // the document: rendered once per source, links and (before rev 2) zoom
  const sig = JSON.stringify([s.version, links.map((l) => l.href), reader ? 1 : zoom]);
  if (s.src != null && s.drawn !== sig) {
    const d = renderDoc(s.src, { links, zoom: reader ? 1 : zoom });
    s.doc = d.html; s.blocked = d.blocked; s.drawn = sig;
  }
  const staleV = s.ver && s.version && s.version !== s.ver;
  const warns = [];
  if (s.blocked) warns.push(`${s.blocked} external resource${s.blocked > 1 ? 's' : ''} blocked`);
  if (staleV) warns.push(`showing v${s.version} (the render was v${s.ver})`);
  const setZoom = (z) => { zoomAt.z = z; saveZoom(z); ctx.paint(); };
  const zoomBtns = html`<button icon="minus" ?disabled=${zoom <= ZOOMS[0]} @tap=${() => setZoom(stepZoom(zoom, -1))}>Zoom out</button>
    <button ?disabled=${zoom === 1} @tap=${() => setZoom(1)}>${zoomLabel(zoom)}</button>
    <button icon="plus" ?disabled=${zoom >= ZOOMS[ZOOMS.length - 1]} @tap=${() => setZoom(stepZoom(zoom, 1))}>Zoom in</button>`;
  const onLink = (e) => {
    const l = links.find((x) => x.href === e.href || resolved(x.href) === resolved(e.href));
    if (l) shareLinked(s, l);
  };
  return html`<screen title=${base(s.path)} subtitle=${s.version ? 'v' + s.version : nothing} style="scroll">
    ${opts.close ? html`<toolbar place="leading"><button icon="xmark" @tap=${opts.close}>Close</button></toolbar>` : nothing}
    <toolbar>
      ${reader && links.length ? html`<menu icon="paperclip" label="Linked files">${repeat(links, (l) => l.href, (l) => html`
        <button icon="share" @tap=${() => shareLinked(s, l)}>${base(l.path)}</button>`)}</menu>` : nothing}
      <button icon="doc" @tap=${() => push({ kind: 'file', run: s.run, path: s.path })}>Source</button>
      ${bottom ? nothing : zoomBtns}
    </toolbar>
    ${bottom ? html`<toolbar place="bottom">${zoomBtns}</toolbar>` : nothing}
    ${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}
    ${warns.length ? html`<notice tone="warn" text=${warns.join(', ')}/>` : nothing}
    ${s.doc == null ? html`<progress label="Loading…"/>`
      : reader ? html`<canvas html=${s.doc} fill zoom=${zoom} @link=${onLink}/>`
      : html`<canvas html=${s.doc} height="xl"/>`}
    ${!reader && s.doc != null && links.length ? html`<section title="Files linked from this report">
      ${repeat(links, (l) => l.href, (l) => html`<row title=${base(l.path)} subtitle=${l.path !== base(l.path) ? l.path : nothing} icon="share" mono="subtitle"
        @tap=${() => shareLinked(s, l)}/>`)}</section>` : nothing}
  </screen>`;
}
