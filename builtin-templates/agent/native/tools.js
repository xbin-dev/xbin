// native/tools.js — the screens pushed over a conversation: its memory
// blocks, its session files (a viewer/editor, share/export, the render
// preview), the skill library, the run tree (cost, stop), and one tool
// call in full. The web shows these as agent.js's settings tabs, run
// tree and render pane; both make the same calls (model/actions.js). Each
// screen is an entry of ui.stack ({kind, …}); what it loaded lives on the entry.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { ui, ctx, push, fmtN, clip, base, when, picture, raw, dl, zip, IMAGE } from './ui.js';
import { renderDoc } from './render-doc.js';
import { liveLabel, probeWords } from '../model/live.js';
import { settingsScreens } from './settings.js';
import { sandboxScreens } from './sandboxes.js';
import { abovePlace, rev2 } from './nav.js';
import { whoReads } from '../model/docs.js';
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

// taskTpl: every request the conversation was given, verbatim, oldest first —
// its task ledger, read-only (the agent sees it pinned at the top of its
// context). The web unfolds the same list under its top bar.
function taskTpl(s) {
  load(s, async () => { s.asks = await actions.asks(s.run); });
  const head = (a, i) => `${i ? 'Then' : 'The request'} #${a.seq} (${ctx.app.rules.askFrom(a)})`;
  return html`<screen title="Task" subtitle=${`run ${s.run}`} style="form" refreshable @refresh=${reload(s)}>
    ${errTpl(s)}
    ${!s.asks ? html`<section><progress label="loading…"/></section>` : s.asks.length ? repeat(s.asks, (a) => a.id, (a, i) => html`
      <section title=${head(a, i)} footer=${new Date(a.at * 1000).toLocaleString() + (a.live ? '' : ', compacted — the agent sees it pinned')}>
        <text selectable>${a.text}</text>
      </section>`) : html`<section><empty title="no requests recorded"/></section>`}
    ${ctx.ext.task(s) || nothing}
  </screen>`;
}

// --- memory ------------------------------------------------------------------------------

function memoryTpl(s) {
  load(s, async () => { s.memory = await actions.memory(s.run); s.edit = {}; s.key = ''; s.value = ''; });
  const entries = Object.entries(s.memory || {});
  const put = (key, value) => act(s, async () => {
    await actions.setMemory(s.run, key, value);
    s.loaded = false; refreshView();
  });
  return html`<screen title="Memory" subtitle=${`run ${s.run}`} style="form" refreshable @refresh=${reload(s)}>
    ${errTpl(s)}
    ${!s.memory ? html`<section><progress label="loading…"/></section>` : entries.length ? repeat(entries, ([k]) => k, ([k, v]) => html`
      <section title=${k}>
        <field kind="multiline" value=${s.edit[k] ?? String(v)} @input=${(e) => { s.edit[k] = e.value; }}/>
        <button @tap=${() => put(k, s.edit[k] ?? String(v))()}>Set</button>
        <button role="destructive" confirm=${{ title: `Delete the block "${k}"?`, label: 'Delete', destructive: true }}
          @tap=${act(s, async () => { await actions.deleteMemory(s.run, k); s.loaded = false; refreshView(); })}>Delete</button>
      </section>`) : html`<section><empty title="no memory blocks yet"/></section>`}
    <section title="Add a block">
      <field label="Key" placeholder="new key" value=${s.key || ''} @input=${(e) => { s.key = e.value; }}/>
      <field label="Value" kind="multiline" value=${s.value || ''} @input=${(e) => { s.value = e.value; }}/>
      <button @tap=${() => { const k = (s.key || '').trim(); if (k) put(k, s.value || '')(); }}>Add</button>
    </section>
  </screen>`;
}

// --- files ---------------------------------------------------------------------------------

// filesTpl: the run's session files — each opens, renders (HTML) and shares
// from its row; Select picks several (all at once too) to share as one zip
// or delete with one confirmation (D207). The bulk actions sit in a bottom
// toolbar on an app of rev 2, above the list on one of rev 1.
function filesTpl(s) {
  load(s, async () => {
    s.files = await actions.files(s.run);
    if (s.picked) for (const p of [...s.picked]) if (!s.files.some((f) => f.path === p)) s.picked.delete(p); // gone since
  });
  const files = s.files || [];
  const pick = s.picked || null; // a Set of paths while selecting
  const n = pick ? pick.size : 0;
  const every = n > 0 && n === files.length;
  const chosen = () => files.map((f) => f.path).filter((p) => pick.has(p));
  const toggle = (p) => () => { if (pick.has(p)) pick.delete(p); else pick.add(p); ctx.paint(); };
  const bulk = pick ? [
    html`<button icon="share" ?disabled=${!n} @tap=${act(s, () => native.share({ file: zip(s.run, every ? [] : chosen()) }))}>Share as zip</button>`,
    html`<button icon="trash" role="destructive" ?disabled=${!n} confirm=${{ title: `Delete ${n} file${n === 1 ? '' : 's'}?`, label: 'Delete', destructive: true }}
      @tap=${act(s, async () => {
        const r = await actions.deleteFiles(s.run, chosen());
        closeRenders(s.run, r.deleted);
        s.picked = null; s.loaded = false; refreshView();
        if (r.failed.length) throw new Error(`${r.failed.length} not deleted: ${r.failed.map((f) => `${f.path} (${f.error})`).join(', ')}`);
      })}>Delete</button>`,
  ] : [];
  const bottom = rev2('toolbar');
  return html`<screen title=${pick ? (n ? `${n} selected` : 'Select files') : 'Files'} subtitle=${`run ${s.run}`} style="list" refreshable @refresh=${reload(s)}>
    <toolbar>${pick ? html`
      <button @tap=${() => { s.picked = new Set(every ? [] : files.map((f) => f.path)); ctx.paint(); }}>${every ? 'Select none' : 'Select all'}</button>
      <button role="primary" @tap=${() => { s.picked = null; ctx.paint(); }}>Done</button>` : html`
      <button icon="plus" @tap=${() => push({ kind: 'file', run: s.run, path: null })}>New file</button>
      ${files.length ? html`<button icon="check" @tap=${() => { s.picked = new Set(); ctx.paint(); }}>Select</button>` : nothing}`}</toolbar>
    ${pick && bottom ? html`<toolbar place="bottom">${bulk}</toolbar>` : nothing}
    ${errTpl(s)}
    ${pick && !bottom ? html`<section footer="Tap files to pick them.">${bulk}</section>` : nothing}
    <section title="Session files" footer="Text lives in this run's database; attachments in the tile's blob store. Deleting the run deletes both.">
      ${!s.files ? html`<progress label="loading…"/>` : files.length ? repeat(files, (f) => f.path, (f) => pick ? html`
        <row title=${f.path} mono="title" icon=${pick.has(f.path) ? 'check' : fileIcon(f)} ?selected=${pick.has(f.path)}
          subtitle=${`${f.binary ? f.mime : f.mime || 'text'}, ${fmtN(f.bytes)} B`} detail=${`v${f.version || 0}`} @tap=${toggle(f.path)}/>` : html`
        <row title=${f.path} mono="title" icon=${fileIcon(f)}
          subtitle=${`${f.binary ? f.mime : f.mime || 'text'}, ${fmtN(f.bytes)} B`} detail=${`v${f.version || 0}`} nav
          @tap=${() => push({ kind: 'file', run: s.run, path: f.path })}>
          <actions>
            ${isHtml(f.path) ? html`<button icon="eye" @tap=${() => openRender(s.run, f.path, f.version, false)}>Render</button>` : nothing}
            <button icon="share" @tap=${act(s, () => native.share({ file: dl(s.run, f.path) }))}>Share</button>
            <button icon="trash" role="destructive" confirm=${{ title: `Delete "${f.path}"?`, label: 'Delete', destructive: true }}
              @tap=${act(s, async () => {
                await actions.deleteFile(s.run, f.path);
                closeRenders(s.run, [f.path]);
                s.loaded = false; refreshView();
              })}>Delete</button>
          </actions>
        </row>`) : html`<empty title="no files yet" text="the agent writes these with its file tools; attach your own from the composer"/>`}
    </section>
  </screen>`;
}

const fileIcon = (f) => (f.binary ? (IMAGE.test(f.mime || '') ? 'photo' : 'file') : isHtml(f.path) ? 'code' : 'doc');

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
  if (m && m.binary) {
    const img = IMAGE.test(m.mime || '') ? { run: s.run, path: s.path, version: m.version || 0, sha: (m.sha256 || '').slice(0, 12), mime: m.mime, bytes: m.bytes || 0, w: m.w || 0, h: m.h || 0 } : null;
    return html`<screen title=${base(s.path)} subtitle="attachment" style="scroll">
      ${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}
      ${img ? html`<image src=${picture(img, CARD)} w=${side(img.w)} h=${side(img.h)} alt=${base(s.path)} height=${tall(img, 'xl')} @tap=${() => openPicture(img)}/>` : nothing}
      <text tone="muted">${`${m.mime || 'binary'}, ${fmtN(m.bytes)} B — the agent ${whoReads(s.path, m.mime, !!img)}.`}</text>
      <button icon="share" role="primary" @tap=${() => native.share({ file: raw(s.run, s.path) })}>Share / export</button>
    </screen>`;
  }
  const save = act(s, async () => {
    const path = s.path || (s.newPath || '').trim();
    if (!path) throw new Error('need a path');
    const r = await actions.saveFile(s.run, { path, content: s.text || '', version: s.path ? s.version : 0 });
    s.path = path; s.version = r.version; s.meta = { path }; s.saved = true;
    stale('files', s.run);
    for (const x of ui.stack) if (x.kind === 'render' && x.run === s.run && x.path === path) { x.ver = r.version; x.loaded = false; }
    refreshView();
  });
  return html`<screen title=${s.path ? base(s.path) : 'New file'} subtitle=${s.path ? `v${s.version || 0}${s.saved ? ', saved' : ''}` : nothing} style="form">
    <toolbar><button role="primary" @tap=${save}>Save</button></toolbar>
    ${errTpl(s)}
    <section>
      ${s.path ? html`<row title=${s.path} mono="title" subtitle="path"/>`
        : html`<field label="Path" placeholder="report.html" value=${s.newPath || ''} @input=${(e) => { s.newPath = e.value; }}/>`}
      <field label="Content" kind="multiline" value=${s.text ?? ''} @input=${(e) => { s.text = e.value; s.saved = false; }}/>
    </section>
    ${s.path ? html`<section>
      ${isHtml(s.path) ? html`<button icon="eye" @tap=${() => openRender(s.run, s.path, s.version, false)}>Render</button>` : nothing}
      <button icon="copy" copy=${s.text || ''}>Copy</button>
      <button icon="share" @tap=${() => native.share({ file: raw(s.run, s.path) })}>Share / export</button>
    </section>` : nothing}
  </screen>`;
}

// --- skills --------------------------------------------------------------------------------

function skillsTpl(s) {
  load(s, async () => { s.skills = await actions.skills(); });
  const list = s.skills || [];
  return html`<screen title="Skills" style="list" refreshable @refresh=${reload(s)}>
    <toolbar><button icon="plus" @tap=${() => push({ kind: 'skill', name: null })}>New skill</button></toolbar>
    ${errTpl(s)}
    <section title="The skill library">
      ${!s.skills ? html`<progress label="loading…"/>` : list.length ? repeat(list, (k) => k.name, (k) => html`
        <row title=${k.name} mono="title" subtitle=${clip(k.description, 120)}
          badge=${k.owner ? `${k.owner}'s` : k.lane ? (k.lane === 'web' ? 'web' : 'internal') : nothing}
          detail=${k.updated ? when(k.updated * 1000) : nothing} nav @tap=${() => push({ kind: 'skill', name: k.name, skill: k })}>
          <actions><button icon="trash" role="destructive" confirm=${{ title: `Delete skill "${k.name}"?`, label: 'Delete', destructive: true }}
            @tap=${act(s, async () => { await actions.deleteSkill(k.name); s.loaded = false; })}>Delete</button></actions>
        </row>`) : html`<empty title="no skills yet" text="the agent authors these (Learn skill on a conversation), or add one"/>`}
    </section>
  </screen>`;
}

function skillTpl(s) {
  if (!s.form) { const k = s.skill || {}; s.form = { name: k.name || '', description: k.description || '', content: k.content || '' }; }
  const f = s.form;
  const save = act(s, async () => {
    const name = f.name.trim();
    if (!name || !f.content.trim()) throw new Error('need a name and content');
    await actions.saveSkill({ name, description: f.description.trim(), content: f.content });
    s.name = name;
    for (const x of ui.stack) if (x.kind === 'skills') x.loaded = false;
    ui.stack.pop();
  });
  return html`<screen title=${s.name ? 'Edit skill' : 'New skill'} style="form">
    <toolbar><button role="primary" @tap=${save}>Save</button></toolbar>
    ${errTpl(s)}
    <section>
      ${s.name ? html`<row title=${s.name} mono="title" subtitle="name"/>` : html`<field label="Name" value=${f.name} @input=${(e) => { f.name = e.value; }}/>`}
      <field label="Description" value=${f.description} @input=${(e) => { f.description = e.value; }}/>
      <field label="Content" kind="multiline" value=${f.content} @input=${(e) => { f.content = e.value; }}/>
    </section>
  </screen>`;
}

// --- the run tree ---------------------------------------------------------------------

const WF_WORDS = { dep: 'waiting on', slot: 'queued — at the concurrency limit', human: 'waiting on you', sleeping: 'sleeping', cancelling: 'cancelling…' };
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
  return html`<screen title=${root ? root.title || 'run ' + t.root : 'Runs'} subtitle=${`${tot.nodes || 0} nodes: ${counts}`} style="list" refreshable @refresh=${reload(s)}>
    <toolbar><button icon="stop" role="destructive" confirm=${{ title: 'Stop this conversation and every run below it?', label: 'Stop all', destructive: true }}
      @tap=${act(s, async () => { await app.actions.cancelTree(s.root); s.loaded = false; })}>Stop</button></toolbar>
    ${errTpl(s)}
    <section title="Cost">
      <row title=${`Σ ${fmtN(tot.promptTokens)}↑ ${fmtN(tot.completionTokens)}↓`} subtitle=${`${fmtN(tot.llmCalls)} calls, ${tot.active || 0}/${tot.limit || 0} running`}/>
    </section>
    <section title="Runs">${rows.length ? repeat(rows, (n) => n.id, (n) => html`
      <row title=${INDENT.repeat(Math.min(Number(n.depth) || 0, 4)) + (n.engine === 'workflow' ? 'workflow ' : '') + (n.title || 'run ' + n.id)} subtitle=${clip(sub(n), 160) || nothing}
        tone=${DOT[n.status] || 'muted'} detail=${costOf(n) ? fmtN(costOf(n)) : nothing} nav
        @tap=${() => app.select(n.id)}>
        ${costOf(n) ? html`<progress value=${costOf(n) / maxCost}/>` : nothing}
      </row>`) : html`<empty title=${s.tree ? 'no background runs' : 'loading…'}/>`}</section>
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
  if (!b) return html`<screen title="Tool call" style="scroll"><empty title="gone"/></screen>`;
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
    <notice tone="info" text=${`The agent is serving ${d.path || '/'} live from port ${d.port} in the sandbox ${d.name || d.sandbox}. Its scripts run, so it opens only on the web, in an isolated frame: open this conversation in the browser to see it.`}/>
    <section title="Check" footer="What the page answers now, reached as whoever bound the sandbox — never the page itself.">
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
    if (!(port >= 1 && port <= 65535)) { s.probe = { ok: false, error: 'a port is a number from 1 to 65535' }; ctx.paint(); return; }
    s.probe = { busy: true }; ctx.paint();
    const sbx = sbxId(s.ref);
    try { s.probe = await actions.probePort(s.run, sbx, port, s.path || '/'); } catch (e) { s.probe = { ok: false, error: e.message }; }
    s.probe.target = { sandbox: sbx, name: s.name, port, path: s.probe.path || s.path || '/' };
    ctx.paint();
  };
  const done = s.probe && !s.probe.busy;
  return html`<screen title="Ports" subtitle=${s.name || nothing} style="form" refreshable @refresh=${reload(s)}>
    ${errTpl(s)}
    <section title="Live previews" footer="Each probed now, as whoever bound the sandbox reaches it. Open shows it again.">
      ${!s.list ? html`<progress label="probing…"/>` : !s.list.length
        ? html`<empty icon="globe" title="No live previews in this conversation yet" text="The agent's preview_port shows one."/>`
        : repeat(s.list, (p) => `${p.sandbox}:${p.port}${p.path}`, (p) => html`<row title=${`${p.name || p.sandbox}:${p.port}${p.path}`} mono="title"
            subtitle=${probeWords(p).text} tone=${probeWords(p).tone === 'ok' ? 'ok' : 'danger'} icon="globe" nav @tap=${() => openLive(s.run, p, false)}>
            <actions><button icon="external" @tap=${() => openLive(s.run, p, false)}>Open</button></actions></row>`)}
      ${s.list ? html`<button icon="refresh" @tap=${reload(s)}>Probe again</button>` : nothing}
    </section>
    <section title="Probe a port" footer=${`What a port of ${s.name || 'the sandbox'} answers now.`}>
      <field label="Port" kind="number" placeholder="8080" value=${s.port || ''} @input=${(e) => { s.port = String(e.value || '').trim(); }}/>
      <field label="Path" placeholder="/" value=${s.path || '/'} submit="go" @input=${(e) => { s.path = e.value; }} @submit=${probe}/>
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
    ${s.doc == null ? html`<progress label="loading…"/>`
      : reader ? html`<canvas html=${s.doc} fill zoom=${zoom} @link=${onLink}/>`
      : html`<canvas html=${s.doc} height="xl"/>`}
    ${!reader && s.doc != null && links.length ? html`<section title="Files linked from this report" footer="Tap one to share or save it.">
      ${repeat(links, (l) => l.href, (l) => html`<row title=${base(l.path)} subtitle=${l.path !== base(l.path) ? l.path : nothing} icon="share" mono="subtitle"
        @tap=${() => shareLinked(s, l)}/>`)}</section>` : nothing}
  </screen>`;
}
