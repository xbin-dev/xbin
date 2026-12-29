// file-view.js — a session file to look at, whatever it is (D442): in the
// panel This conversation (conv-files.js) and, large, in the pane beside the
// chat (file-pane.js). Which view a file has is model/file-views.js'.
//
// What reads a file runs in the backend's sandbox (a workbook, a Word
// document, a deck, a scan: in a process of its own there,
// _backend/docproc.go; a PDF: as WebAssembly) and answers with text, places
// and pictures; or it is the browser's own (a picture, sound, film). A drawn
// document is a page in a frame that runs nothing and loads nothing.
//
//   makeView(run, f, host) → {el, kind, load(f), moved(), focus(), close()} | null (it has none)
//     host.current?()  the version there is now, where the one shown isn't kept
//                      any more
//     host.keys?()     takes the keys: what they were on in the view is gone,
//                      and nothing there takes them now
//                      (host is who shows it: another one may take the view
//                      over, el and all, and sets its own then)
//     load(f)   (again), f as it is now: a grid keeps its sheet and its place,
//               and what is shown stays until that is here, and says so where it
//               doesn't come; → a promise of why it isn't there, null when it
//               is. Where it may be the next time it is asked for by itself
//     moved()   el stands somewhere else on the page now
//     focus()   the keys are its own; false: it takes none (yet)
//     close()   it is over: what it still waits for is given up (model/asks.js)
import { html, nothing, render, unsafeHTML } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { makeAsks } from './model/asks.js';
import { md } from './chat-md.js';
import { lasts, pale, pictureType, scan, viewOf } from './model/file-views.js';
import { makeSheet } from './sheet-view.js';
import { SHEET_CSS } from './sheet-css.js';
import { makePages, PAGES_CSS } from './pages-view.js';
import { ended, failure, keeping, saysTpl, staleTpl, SAYS_CSS } from './file-says.js';

const CSS = `
.fvw { flex: 1; min-height: 0; min-width: 0; position: relative; display: flex; flex-direction: column; border-top: 1px solid var(--bx-border); }
.fvw[aria-busy=true]:empty { background: linear-gradient(var(--bx-panel-2), var(--bx-panel-2)) 12px 12px / calc(100% - 24px) 40% no-repeat; }
.fvw .fvdoc { flex: 1; min-height: 0; position: relative; background: var(--bx-bg); }
.fvdoc iframe { position: absolute; inset: 0; width: 100%; height: 100%; border: 0; background: var(--bx-bg); color-scheme: light; }
.fvdoc iframe:not(:first-child) { visibility: hidden; } /* (as it is written now: seen once it is loaded and the one before is gone) */
.fvw .fvpic { flex: 1; min-height: 0; overflow: auto; display: flex; padding: 12px; box-sizing: border-box; }
.fvw .fvpic img { margin: auto; max-width: 100%; max-height: 100%; object-fit: contain; }
.fvw audio { width: calc(100% - 24px); margin: 12px; }
.fvw video { flex: 1; min-height: 0; width: 100%; background: #000; } /* theme-ok: a film's own black */
.bx .fvw .fvmd:focus-visible, .bx .fvw .fvpic:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width)); box-shadow: none; }
.fvw .fvmd { flex: 1; min-height: 0; overflow: auto; padding: 8px 12px 16px; font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); overflow-wrap: anywhere; }
.bx .fvw > textarea { flex: 1; min-height: 120px; margin: 0; padding: 8px 12px; border: 0; border-radius: 0; resize: none; }
`;

let styled = false;
/** style(): how the views look, once in the page. */
export function style() {
  if (styled) return;
  styled = true;
  const s = document.createElement('style');
  s.textContent = SAYS_CSS + CSS + SHEET_CSS + PAGES_CSS;
  document.head.append(s);
}

/**
 * ground(e): a picture is there (its load event). What isn't drawn in it is
 * paper, white in either theme (index.html .fvpic img): a drawing has black
 * figures and no ground of its own. One that is lost on that, a white logo,
 * has a dark sheet.
 */
export function ground({ target: img }) {
  const c = document.createElement('canvas'), x = c.getContext('2d'), w = c.width = c.height = 128;
  let on = false;
  // (each of so many of its pixels as it is, not what they come to together: a thin line would be grey)
  try { x.imageSmoothingEnabled = false; x.drawImage(img, 0, 0, w, w); on = pale(x.getImageData(0, 0, w, w).data, w); } catch { /* it may not be looked at here */ }
  img.classList.toggle('fvnight', on);
}

/** BROKEN: what is said of a picture of a kind that every browser draws, where this one doesn't. */
export const BROKEN = 'Damaged: it can’t be drawn';

// What a drawn document's frame may do: show its own styles and pictures. (The
// page is the backend's, from a stranger's file; it has no script, and none
// would run.)
const FRAME = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; form-action 'none'; base-uri 'none'";
// What it lies on, and is written on that, in this page's colours: the paper is white in either theme, the desk around it
// isn't. (As they are when it is opened: a frame that runs nothing can't be told of another theme.)
function desk() {
  const s = getComputedStyle(document.documentElement), of = (name) => s.getPropertyValue(name).trim();
  return `<style>:root{${[['--desk', of('--bx-bg')], ['--desk-ink', of('--bx-muted')]].filter(([, c]) => /^[#\w(),.%/ -]+$/.test(c)).map(([k, c]) => `${k}:${c}`).join(';')}}</style>`;
}

export function makeView(run, file, host = {}) {
  const kind = viewOf(file);
  if (!kind) return null;
  style();
  let f = file;
  const base = `/api/${globalThis.xbin.self}`, own = (v) => ({ ...v, kind, host, load: (now) => { f = now || f; return v.load(); } });
  if (kind === 'sheet') return own(makeSheet((q, signal) => actions.sheet(run, f.path, { ...(f.version ? { v: f.version } : {}), ...q }, signal), host));
  if (kind === 'pages') {
    return own(makePages({ pages: (signal) => actions.pdfPages(run, f.path, f.version, signal), page: (n, w, v, signal) => actions.pdfPage(base, run, f.path, v || f.version, { n, w }, signal),
      scan: scan(f) && ((signal) => actions.rawFile(base, run, f.path, f.version, signal)) }, host));
  }

  const el = document.createElement('div'), doc = document.createElement('div'); // (doc: a drawn document's frames)
  el.className = 'fvw'; doc.className = 'fvdoc';
  const asks = makeAsks(), way = { again: () => load(), get current() { return host.current; } };
  let gen = 0, url = '', body = null, late = null; // body: what is shown of it; late: why there is none, or isn't the newest
  const free = () => { if (url) URL.revokeObjectURL(url); url = ''; };
  const full = (b) => { if (!b.size) throw Object.assign(new Error('empty'), { status: 422 }); return b; }; // (as the backend says of the others)
  const raw = async (signal) => full(await actions.rawFile(base, run, f.path, f.version, signal));
  const text = async (signal) => f.content ?? (await actions.file(run, f.path, f.version, signal)).content ?? '';
  const draw = () => keeping(el, () => render(late && !body ? saysTpl(late.e, way) : html`${body}${late ? staleTpl(late.e, way) : nothing}`, el), () => { if (!focus()) host.keys?.(); });
  const cannot = (why = 'This browser can’t show it') => { body = html`<div class="shsay">${why}</div>`; draw(); };
  let at = null; // what was scrolled last, and where to: an element that is put elsewhere forgets it
  el.addEventListener('scroll', (e) => { at = [e.target, e.target.scrollTop, e.target.scrollLeft]; }, true);
  // (each asks for what it is made of, and answers what makes it, once that is here)
  const show = {
    async drawn(signal) {
      const d = await actions.drawn(run, f.path, f.version, signal), fr = document.createElement('iframe');
      fr.setAttribute('sandbox', '');
      fr.setAttribute('referrerpolicy', 'no-referrer');
      fr.title = f.path;
      fr.srcdoc = `<!doctype html><meta http-equiv="Content-Security-Policy" content="${FRAME}">${desk()}${String(d.html || '').replace(/^\s*<!doctype[^>]*>/i, '')}`;
      const was = [...doc.children];
      doc.append(fr);
      if (was.length) await new Promise((ok) => { fr.addEventListener('load', ok); signal.addEventListener('abort', () => { fr.remove(); ok(); }); }); // (one sees the one before until then)
      return () => { for (const x of was) x.remove(); return doc; };
    },
    async picture(signal) {
      const b = f.binary ? await raw(signal) : full(new Blob([await text(signal)])), type = pictureType(f);
      return () => { free(); url = URL.createObjectURL(b.slice(0, b.size, type)); return html`<div class="fvpic" tabindex="0"><img alt=${f.path} src=${url} @load=${ground} @error=${() => cannot(/svg/.test(type) ? BROKEN : undefined)}></div>`; };
    },
    async sound(signal) { const b = await raw(signal); return () => { free(); url = URL.createObjectURL(b); return html`<audio controls src=${url} aria-label=${f.path} @error=${() => cannot()}></audio>`; }; },
    async film(signal) { const b = await raw(signal); return () => { free(); url = URL.createObjectURL(b); return html`<video controls playsinline src=${url} aria-label=${f.path} @error=${() => cannot()}></video>`; }; },
    async prose(signal) { const t = await text(signal); return () => html`<div class="fvmd md" tabindex="0">${unsafeHTML(md(t))}</div>`; },
    async words(signal) { const t = await text(signal); return () => html`<textarea class="mono" readonly spellcheck="false" aria-label=${f.path} .value=${t}></textarea>`; },
  }[kind];
  async function load(now, n = 1) {
    f = now || f;
    const g = ++gen;
    if (!late) el.setAttribute('aria-busy', 'true');
    ended(late); // (what it says stays until there is an answer)
    try {
      const made = await show(asks.one());
      if (g !== gen) return null;
      late = null; body = made();
    } catch (e) {
      if (g !== gen) return null;
      late = failure(e, () => load(null, n + 1), n);
      if (lasts(e)) { body = null; doc.replaceChildren(); free(); } // (what is shown isn't the file any more)
    }
    draw();
    el.setAttribute('aria-busy', 'false');
    return late && late.e;
  }
  // (not a page's frame: it would keep Escape to itself)
  function focus() { const x = el.querySelector('.fvmd, .fvpic, textarea, audio, video, [data-way]'); x?.focus({ preventScroll: true }); return !!x; }
  return {
    el, kind, host, load, focus,
    moved() { if (at && el.contains(at[0])) [at[0].scrollTop, at[0].scrollLeft] = at.slice(1); },
    close() { gen++; ended(late); asks.end(); free(); render(html``, el); },
  };
}
