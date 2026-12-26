// native/document.js — a rendered page of the conversation's files (a report:
// render_html's output, any HTML file) as a document to read (D208): the page
// fills the screen, pinches and scrolls by itself, with its zoom at the foot
// of it, Share in the bar, and behind the ⋯ its earlier versions, the files
// it links to, and its source. On a wide screen it stands beside its
// conversation, half each (native/main.js layout()), with a Close of its own
// (opts.close). native/render-doc.js makes the page safe to show: no scripts,
// nothing loaded from outside.
//
//   openRender(run, path, ver, live, links)  show one: the preview already open is reused
//   documentScreens                          {render}, for native/tools.js's stack
//
// An app before canvas rev 2 shows the page at its largest height with the
// zoom in the bar and the linked files as rows under it.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { ZOOMS, stepZoom, zoomLabel, loadZoom, saveZoom } from '../model/preview-zoom.js';
import { linksOf } from '../model/report-links.js';
import { counted, whoWrote } from '../model/files.js';
import { ui, ctx, push, base, dl } from './ui.js';
import { can, load, act, failed, again, reading } from './screen-kit.js';
import { renderDoc } from './render-doc.js';
import { abovePlace } from './nav.js';

/**
 * openRender: `live`: it follows the run's newest render. links: the files
 * the report links to, as its render step names them ([{href, path}], #46)
 * — else the newest render of that file in the open conversation says.
 */
export function openRender(run, path, ver, live, links) {
  const cur = abovePlace().find((x) => x.kind === 'render' || x.kind === 'live'); // the open conversation's preview, not one under it
  const at = { kind: 'render', run, path, ver: Number(ver) || 0, live: !!live, links: Array.isArray(links) ? links : null };
  if (cur) { const id = cur.id; for (const k of Object.keys(cur)) delete cur[k]; Object.assign(cur, at, { id }); } else push(at);
  ctx.paint();
}

// The zoom is the web's (model/preview-zoom.js, D207): its steps, and kept
// per person and tile (prefs/preview-zoom) — read once, saved on a change.
const zoomAt = { z: 1, read: false };
function readZoom() {
  if (zoomAt.read) return;
  zoomAt.read = true;
  loadZoom().then((z) => { if (z !== zoomAt.z) { zoomAt.z = z; ctx.paint(); } });
}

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

// the versions kept of the page: read when it is on the screen, quietly (an instance from before them has none)
function readVersions(s) {
  if (s.versionsOf === s.version) return;
  s.versionsOf = s.version;
  actions.fileVersions(s.run, s.path).then((r) => { s.versions = r.versions; ctx.paint(); }, () => { s.versions = []; });
}

function renderTpl(s, opts = {}) {
  const reader = can('canvas', 2);     // fill, zoom, @link
  const bottom = can('toolbar', 2);    // − / + at the foot
  const links = renderLinks(s);
  readZoom();
  const zoom = zoomAt.z;
  load(s, async () => {
    const f = await actions.file(s.run, s.path, s.v || 0);
    s.src = f.content; s.shown = f.version; s.drawn = null;
    if (!s.v) s.version = f.version;
    readVersions(s);
  });
  // the document: rendered once per source, links and (before rev 2) zoom
  const sig = JSON.stringify([s.shown, links.map((l) => l.href), reader ? 1 : zoom]);
  if (s.src != null && s.drawn !== sig) {
    const d = renderDoc(s.src, { links, zoom: reader ? 1 : zoom });
    s.doc = d.html; s.blocked = d.blocked; s.drawn = sig;
  }
  const old = (s.versions || []).filter((v) => v.version !== s.version && !v.binary);
  const moved = !s.v && s.ver && s.version && s.version !== s.ver;
  const setZoom = (z) => { zoomAt.z = z; saveZoom(z); ctx.paint(); };
  const show = (v) => { const to = v === s.version ? 0 : v; if (to === (s.v || 0)) return; s.v = to; s.loaded = false; ctx.paint(); };
  const zoomBtns = html`<button icon="minus" ?disabled=${zoom <= ZOOMS[0]} shortcut="cmd+-" @tap=${() => setZoom(stepZoom(zoom, -1))}>Zoom out</button>
    <button ?disabled=${zoom === 1} shortcut="cmd+0" @tap=${() => setZoom(1)}>${zoomLabel(zoom)}</button>
    <button icon="plus" ?disabled=${zoom >= ZOOMS[ZOOMS.length - 1]} shortcut="cmd+=" @tap=${() => setZoom(stepZoom(zoom, 1))}>Zoom in</button>`;
  const onLink = (e) => {
    const l = links.find((x) => x.href === e.href || resolved(x.href) === resolved(e.href));
    if (l) shareLinked(s, l);
  };
  const who = (v) => [`Version ${v.version}`, whoWrote(v.source, (ctx.app.me || {}).user)].filter(Boolean).join(', ');
  const nested = can('menu', 2);
  return html`<screen title=${base(s.path)} subtitle=${s.v ? `Version ${s.v} of ${s.version}` : s.version > 1 ? `Version ${s.version}` : nothing} style="scroll">
    ${opts.close ? html`<toolbar place="leading"><button icon="xmark" shortcut="escape" @tap=${opts.close}>Close</button></toolbar>` : nothing}
    <toolbar>
      <button icon="share" ?disabled=${s.doc == null} @tap=${act(s, () => native.share({ file: dl(s.run, s.path) }))}>Share</button>
      <menu icon="ellipsis" label="More">
        ${old.length && nested ? html`<menu icon="history" label="Versions">
          <button icon=${s.v ? nothing : 'check'} @tap=${() => show(s.version)}>${`Version ${s.version}, now`}</button>
          ${repeat(old, (v) => v.version, (v) => html`<button icon=${s.v === v.version ? 'check' : nothing} @tap=${() => show(v.version)}>${who(v)}</button>`)}
        </menu>` : nothing}
        ${links.length && nested ? html`<menu icon="paperclip" label="Linked files">${repeat(links, (l) => l.href, (l) => html`
          <button icon="share" @tap=${() => shareLinked(s, l)}>${base(l.path)}</button>`)}</menu>` : nothing}
        <button icon="code" @tap=${() => push({ kind: 'file', run: s.run, path: s.path })}>Source</button>
      </menu>
      ${bottom ? nothing : zoomBtns}
    </toolbar>
    ${bottom ? html`<toolbar place="bottom">${zoomBtns}</toolbar>` : nothing}
    ${failed(s, again(s))}
    ${s.blocked && !s.quiet ? html`<notice tone="warn" text=${`${counted(s.blocked, 'thing')} from the web not loaded`} @dismiss=${can('notice', 2) ? () => { s.quiet = true; ctx.paint(); } : nothing}/>` : nothing}
    ${moved ? html`<notice tone="info" text=${`Version ${s.version}. The conversation showed version ${s.ver}.`}>
      ${can('notice', 2) && old.some((v) => v.version === s.ver) ? html`<button @tap=${() => show(s.ver)}>Show it</button>` : nothing}</notice>` : nothing}
    ${s.doc == null ? (s.err ? nothing : reading(12))
      : reader ? html`<canvas html=${s.doc} fill zoom=${zoom} @link=${onLink}/>`
      : html`<canvas html=${s.doc} height="xl"/>`}
    ${!reader && s.doc != null && links.length ? html`<section title="Files linked from this report">
      ${repeat(links, (l) => l.href, (l) => html`<row title=${base(l.path)} subtitle=${l.path !== base(l.path) ? l.path : nothing} icon="share" mono="subtitle"
        @tap=${() => shareLinked(s, l)}/>`)}</section>` : nothing}
  </screen>`;
}

export const documentScreens = { render: renderTpl };
void ui;
