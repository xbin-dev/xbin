// file-view.js — a session file to look at, whatever it is (D442): in the
// panel This conversation (conv-files.js) and, large, in the pane beside the
// chat (file-pane.js). Which view a file has is model/file-views.js'.
//
// What reads a file runs in the backend's sandbox (a workbook, a Word
// document, a deck: in a process of its own there, _backend/docproc.go; a
// PDF: as WebAssembly) and answers with text, places and pictures; or it is
// the browser's own (a picture, sound, film). A drawn document is a page in a
// frame that runs nothing and loads nothing.
//
//   makeView(run, f) → {el, kind, load(f), close()} | null (it has none)
//     load(f): (again), f as it is now: a grid keeps its sheet and its place
import { html, render, unsafeHTML } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { homeFetch } from './model/home-api.js';
import { md } from './chat-md.js';
import { pictureType, said, viewOf } from './model/file-views.js';
import { makeSheet, SHEET_CSS } from './sheet-view.js';
import { makePages, PAGES_CSS } from './pages-view.js';

const CSS = `
.fvw { flex: 1; min-height: 0; min-width: 0; display: flex; flex-direction: column; border-top: 1px solid var(--bx-border); }
.fvw[aria-busy=true] { background: linear-gradient(var(--bx-panel-2), var(--bx-panel-2)) 12px 12px / calc(100% - 24px) 40% no-repeat; }
.fvw iframe { flex: 1; width: 100%; min-height: 0; border: 0; background: #fff; color-scheme: light; } /* theme-ok: a document is white paper in either theme */
.fvw .fvpic { flex: 1; min-height: 0; overflow: auto; display: flex; padding: 12px; box-sizing: border-box; }
.fvw .fvpic img { margin: auto; max-width: 100%; max-height: 100%; object-fit: contain; }
.fvw audio { width: calc(100% - 24px); margin: 12px; }
.fvw video { flex: 1; min-height: 0; width: 100%; background: #000; } /* theme-ok: a film's own black */
.fvw .fvmd { flex: 1; min-height: 0; overflow: auto; padding: 8px 12px 16px; font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); overflow-wrap: anywhere; }
.bx .fvw > textarea { flex: 1; min-height: 120px; margin: 0; padding: 8px 12px; border: 0; border-radius: 0; resize: none; }
`;

let styled = false;
function style() {
  if (styled) return;
  styled = true;
  const s = document.createElement('style');
  s.textContent = CSS + SHEET_CSS + PAGES_CSS;
  document.head.append(s);
}

// What a drawn document's frame may do: show its own styles and pictures. (The
// page is the backend's, from a stranger's file; it has no script, and none
// would run.)
const FRAME = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; form-action 'none'; base-uri 'none'";

const route = (run, path, f, q = {}) => `/runs/${run}/${path}?${new URLSearchParams({ path: f.path, ...(f.version ? { v: f.version } : {}), ...q })}`;
async function bytes(run, path, f, q) {
  const r = await homeFetch(`/api/${globalThis.xbin.self}${route(run, path, f, q)}`);
  if (r.ok) return r.blob();
  let why = `HTTP ${r.status}`;
  try { why = (await r.json()).error || why; } catch { /* not JSON */ }
  throw new Error(why);
}

export function makeView(run, file) {
  const kind = viewOf(file);
  if (!kind) return null;
  style();
  let f = file;
  if (kind === 'sheet') {
    const v = makeSheet((q) => actions.sheet(run, f.path, { ...(f.version ? { v: f.version } : {}), ...q }));
    return { ...v, kind, load: (now) => { f = now || f; return v.load(); } };
  }
  if (kind === 'pages') {
    const v = makePages({ pages: () => actions.pdfPages(run, f.path, f.version), page: (n, w) => bytes(run, 'page', f, { n, w }) });
    return { ...v, kind, load: (now) => { f = now || f; return v.load(); } };
  }

  const el = document.createElement('div');
  el.className = 'fvw';
  let gen = 0, url = '';
  const free = () => { if (url) URL.revokeObjectURL(url); url = ''; };
  const say = (word) => render(html`<div class="shsay err">${word}</div>`, el);
  const cannot = () => say('This browser can’t show it');
  const show = {
    async drawn() {
      const d = await actions.drawn(run, f.path, f.version);
      return () => {
        const fr = document.createElement('iframe');
        fr.setAttribute('sandbox', '');
        fr.setAttribute('referrerpolicy', 'no-referrer');
        fr.title = f.path;
        fr.srcdoc = `<!doctype html><meta http-equiv="Content-Security-Policy" content="${FRAME}">${String(d.html || '').replace(/^\s*<!doctype[^>]*>/i, '')}`;
        render(fr, el);
      };
    },
    async picture() {
      const b = f.binary ? await bytes(run, 'raw', f) : new Blob([(f.content ?? (await actions.file(run, f.path)).content) || '']);
      return () => { free(); url = URL.createObjectURL(b.slice(0, b.size, pictureType(f))); render(html`<div class="fvpic"><img alt=${f.path} src=${url} @error=${cannot}></div>`, el); };
    },
    async sound() { const b = await bytes(run, 'raw', f); return () => { free(); url = URL.createObjectURL(b); render(html`<audio controls src=${url} aria-label=${f.path} @error=${cannot}></audio>`, el); }; },
    async film() { const b = await bytes(run, 'raw', f); return () => { free(); url = URL.createObjectURL(b); render(html`<video controls playsinline src=${url} aria-label=${f.path} @error=${cannot}></video>`, el); }; },
    async prose() { const t = f.content ?? (await actions.file(run, f.path)).content; return () => render(html`<div class="fvmd md">${unsafeHTML(md(t || ''))}</div>`, el); },
    async words() { const t = (await actions.file(run, f.path)).content || ''; return () => render(html`<textarea class="mono" readonly spellcheck="false" aria-label=${f.path} .value=${t}></textarea>`, el); },
  }[kind];
  return {
    el, kind,
    async load(now) {
      f = now || f;
      const g = ++gen;
      el.setAttribute('aria-busy', 'true');
      try { const put = await show(); if (g === gen) put(); } catch (e) { if (g === gen) say(said(e)); }
      if (g === gen) el.setAttribute('aria-busy', 'false');
    },
    close() { gen++; free(); render(html``, el); },
  };
}
