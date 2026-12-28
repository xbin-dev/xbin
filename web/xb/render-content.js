/**
 * xb/render-content.js — content primitives of the reference renderer (text,
 * markdown, image, icon, badge, notice, progress, chart, code, empty) and the
 * escape hatches (terminal, canvas). In an inset group each is one cell.
 *
 * `text` is verbatim (a text binding — never markup); markup only ever comes
 * as markdown tokens. Images load through the view (the preview host fetches
 * tile-relative sources with the tile's own credentials); `data:` rasters
 * draw directly. A terminal is a placeholder here — previews never connect.
 */
import { css, keyed, ref, repeat } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, tone, icon, spinner, str } from '/vendor/xb/render-base.js';
import { mdBlocks, tokensOf } from '/vendor/xb/render-markdown.js';
import { worded, hitOf, selecting, offer, menuOf, SELECT_CSS } from '/vendor/xb/render-select.js';
import { fitPage } from '/vendor/xb/fit-page.js';

const TYPES = new Set(['largeTitle', 'title', 'title2', 'title3', 'headline', 'body', 'callout',
  'subheadline', 'footnote', 'caption', 'caption2', 'mono']);
const HEIGHTS = new Set(['xs', 's', 'm', 'l', 'xl']);
const cell = (cx) => cx.place === 'group' && 'cell';

function text(n, cx) {
  const p = P(n);
  const lines = Number(p.lines) > 0 ? Math.floor(Number(p.lines)) : 0;
  return html`<xb-text data-k=${n.k} style=${lines ? `-webkit-line-clamp:${lines}` : ''}
    class=${cls('text', `t-${TYPES.has(p.style) ? p.style : 'body'}`, tone(p.tone), p.mono && 'mono',
      (p.selectable || menuOf(n).length) && 'sel', lines && 'clamp', cell(cx))} @pointerup=${selecting(n, cx)}>${p.links || p.marks ? worded(p, link(n, cx), hitOf(n, cx)) : str(p.text)}</xb-text>`;
}

const link = (n, cx) => (href) => { if (cx.on(n, 'link')) cx.emit(n, 'link', { href }); };

function markdown(n, cx) {
  const p = P(n);
  return html`<xb-markdown data-k=${n.k} class=${cls('md', p.streaming && 'streaming', (p.selectable || menuOf(n).length) && 'sel', cell(cx))} @pointerup=${selecting(n, cx)}>${mdBlocks(tokensOf(p, 'source'), link(n, cx), hitOf(n, cx))}</xb-markdown>`;
}

// An image that fails to load shows the placeholder (as the native renderer
// does), not the browser's broken-image glyph with its alt text spilling out.
// `data-is` on what the box holds says which it is: there, failed or (none) on its way.
const state = (is) => (e) => { e.currentTarget.parentElement.dataset.is = is; };

// The box is the image's before it loads and after (D416): its height token,
// else its own shape from `w` and `h`, else the plate it has while it loads.
// `low`, a small copy, stands in it until `src` is there.
function image(n, cx) {
  const p = P(n);
  const url = cx.v.image(p.src), low = p.low ? cx.v.image(p.low) : '';
  const shown = url || low;
  const tappable = (p.preview && shown) || cx.on(n, 'tap');
  const tap = () => {
    if (p.preview && shown) cx.v.showImage(p.src, str(p.alt), p.low);
    if (cx.on(n, 'tap')) cx.emit(n, 'tap', {});
  };
  const own = p.w > 0 && p.h > 0;
  const box = HEIGHTS.has(p.height) ? `height:var(--xb-h-${p.height})` : own ? `aspect-ratio:${p.w}/${p.h};max-width:${p.w}px` : '';
  const fit = `object-fit:${p.aspect === 'fill' ? 'cover' : 'contain'}`;
  return html`<xb-image data-k=${n.k} class=${cls('image', !HEIGHTS.has(p.height) && !own && 'plain', tappable && 'tap', cell(cx))} style=${box}>
    ${keyed(str(p.src), html`<div class="img-in">${low ? html`<img class="low" src=${low} alt="" aria-hidden="true" style=${fit}>` : nothing}
    ${url ? html`<img class="full" src=${url} alt=${str(p.alt)} style=${fit} @click=${tap}
        @error=${state('failed')} @load=${state('there')}>` : nothing}
    <div class="img-ph" role=${url ? nothing : 'img'} aria-hidden=${url ? 'true' : nothing} aria-label=${url ? nothing : str(p.alt) || 'image'}>${icon('photo')}</div>
    ${low ? html`<span class="img-way" aria-hidden="true">Loading…</span><span class="img-not">The picture did not load</span>` : nothing}</div>`)}
  </xb-image>`;
}

const iconPrim = (n, cx) => html`<xb-icon data-k=${n.k} class=${cls('icon', tone(P(n).tone), cell(cx))}>${icon(P(n).name)}</xb-icon>`;

function badge(n, cx) {
  const p = P(n);
  return html`<xb-badge data-k=${n.k} class=${cls('badge', cell(cx))}><span class=${cls('pill', p.tone && `pill-${p.tone}`, p.pulse && 'pulse')}>${
    p.pulse ? html`<span class="pulse-dot"></span>` : nothing}${str(p.text)}</span></xb-badge>`;
}

const NOTICE_ICON = { info: 'info', muted: 'info', accent: 'info', ok: 'ui-circle-check', warn: 'warning', danger: 'ui-alert' };
// rev 2: buttons under its words, a tap on them, a close button (each only where the tile gave one or listens)
function notice(n, cx) {
  const p = P(n);
  const t = NOTICE_ICON[p.tone] ? p.tone : 'info';
  const buttons = (n.c || []).filter((c) => c.t === 'button');
  const tap = cx.on(n, 'tap') ? () => cx.emit(n, 'tap', {}) : null;
  const words = html`${p.title ? html`<div class="n-title">${p.title}</div>` : nothing}${p.text ? html`<div class="n-body">${p.text}</div>` : nothing}`;
  return html`<xb-notice data-k=${n.k} class=${cls('notice', `n-${t}`, cx.place === 'group' ? 'cell' : 'box')} role=${t === 'danger' || t === 'warn' ? 'alert' : 'status'}>
    <span class="n-ic">${icon(NOTICE_ICON[t])}</span>
    <div class="n-text">${tap ? html`<button class="n-tap" @click=${tap}>${words}</button>` : words}${
      buttons.length ? html`<div class="n-btns">${repeat(buttons, (c) => c.k, (c) => cx.in('banner').node(c))}</div>` : nothing}</div>
    ${cx.on(n, 'dismiss') ? html`<button class="n-x" aria-label="Close" @click=${() => cx.emit(n, 'dismiss', {})}>${icon('xmark')}</button>` : nothing}
  </xb-notice>`;
}

function progress(n, cx) {
  const p = P(n);
  const v = typeof p.value === 'number' && Number.isFinite(p.value) ? Math.min(1, Math.max(0, p.value)) : null;
  if (v === null) {
    return html`<xb-progress data-k=${n.k} class=${cls('progress', 'busy', cell(cx))} role="progressbar" aria-label=${str(p.label) || 'loading'}>
      ${spinner()}${p.label ? html`<span class="pg-label">${p.label}</span>` : nothing}</xb-progress>`;
  }
  return html`<xb-progress data-k=${n.k} class=${cls('progress', 'det', cell(cx))} role="progressbar"
    aria-valuemin="0" aria-valuemax="100" aria-valuenow=${Math.round(v * 100)}>
    ${p.label ? html`<div class="pg-row"><span class="pg-label">${p.label}</span><span class="pg-pct">${Math.round(v * 100)}%</span></div>` : nothing}
    <div class="pg-track"><div class="pg-fill" style=${`width:${(v * 100).toFixed(1)}%`}></div></div>
  </xb-progress>`;
}

const chart = (n, cx) => html`<xb-chart data-k=${n.k} class=${cls('chart', cell(cx))} .node=${n}></xb-chart>`;

function code(n, cx) {
  const p = P(n);
  const u = cx.ui(n.k);
  const copy = async () => {
    await cx.v.copy(str(p.text));
    u.copied = true; cx.update();
    setTimeout(() => { u.copied = false; cx.update(); }, 1200);
  };
  return html`<xb-code data-k=${n.k} class=${cls('code', cx.place === 'group' ? 'cell' : 'box', p.wrap && 'wrap', p.copy && 'has-copy')}>
    <pre>${str(p.text)}</pre>
    ${p.copy ? html`<button class="copy" aria-label="Copy" @click=${copy}>${icon(u.copied ? 'check' : 'copy')}</button>` : nothing}
  </xb-code>`;
}

function empty(n, cx) {
  const p = P(n);
  const big = cx.place !== 'group' && (p.icon || p.title);
  const buttons = (n.c || []).filter((c) => c.t === 'button'); // rev 2
  return html`<xb-empty data-k=${n.k} class=${cls('empty', big ? 'big' : 'small', cell(cx))}>
    ${big && p.icon ? html`<span class="e-ic">${icon(p.icon)}</span>` : nothing}
    ${p.title ? html`<div class="e-title">${p.title}</div>` : nothing}
    ${p.text ? html`<div class="e-text">${p.text}</div>` : nothing}
    ${buttons.length ? html`<div class="n-btns">${repeat(buttons, (c) => c.k, (c) => cx.in('banner').node(c))}</div>` : nothing}
  </xb-empty>`;
}

function terminal(n, cx) {
  const p = P(n);
  return html`<xb-terminal data-k=${n.k} class=${cls('terminal', cell(cx))} role="img" aria-label="terminal">
    <div class="term-bar">${icon('terminal')}<span>${str(p.title) || 'terminal'}</span></div>
    <pre class="term-body">${`# ${str(p.src) || 'pty'}\n$ `}<span class="term-cur"></span></pre>
  </xb-terminal>`;
}

// canvas: a WebView island. `html` is static (sandbox="" — no scripts, no
// same-origin) in the document the app wraps it in (CanvasDocument.wrap in
// XbinCore): a CSP that loads nothing, and a transparent page in the
// light/dark default colours — without it the island was an opaque white
// box in dark mode, and a preview loaded images the app refuses. `src` is
// a page of the tile's own (a relative URL — anything with a scheme or a
// host is not drawn), sandboxed like one. Rev 2 (D208): `fill` takes the
// rest of the screen, `zoom` scales the page (CSS zoom: it reflows, as the
// app's page zoom does), and `@link` gets a tapped link's href, which never
// navigates — the frame is then same-origin (still no scripts) so the view
// can catch the click, and the href is resolved as the app resolves it
// (canvasHref). Rev 3 (D419): `images="web"` lets pictures in from https and
// nothing else (CANVAS_CSP_WEB); `fit` makes the island as tall as its page
// (xb/fit-page.js; a `src` page's frame can't be looked into here: it keeps
// `height`); `selectionMenu` as in render-select.js.
const RELATIVE = (s) => s !== '' && !/^[a-z][a-z0-9+.-]*:/i.test(s) && !s.startsWith('//') && !s.startsWith('\\');
const CANVAS_CSP = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'";
const CANVAS_CSP_WEB = "default-src 'none'; img-src data: https:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'";
// The address the app gives a static island (CanvasDocument.base): a link's
// href is resolved against it, and comes back relative to it.
export const CANVAS_BASE = 'xbin-canvas://island/';
export function canvasHref(href) {
  let u;
  try { u = new URL(String(href ?? ''), CANVAS_BASE).href; } catch { return String(href ?? ''); }
  return u.startsWith(CANVAS_BASE) ? u.slice(CANVAS_BASE.length) : u;
}
// zoom: 0.5 to 3, 1 when absent or not a number (CanvasDocument.zoom)
export const canvasZoom = (z) => (typeof z === 'number' && Number.isFinite(z) && z > 0 ? Math.min(3, Math.max(0.5, z)) : 1);
// A <link> loads nothing here (the CSP), but some of them reach the network
// without being a load — preconnect, dns-prefetch: whoever wrote the letter
// would learn that it was opened. No tag is left for the parser to find
// (CanvasDocument.inert): `param` is as empty and as invisible.
export const canvasInert = (body) => body.replace(/<link(?=[\t\n\f\r />])/gi, '<param');
export const canvasDocument = (body, zoom, images) => '<!doctype html><html><head><meta charset="utf-8">'
  + `<meta http-equiv="Content-Security-Policy" content="${images === 'web' ? CANVAS_CSP_WEB : CANVAS_CSP}">`
  + '<meta http-equiv="x-dns-prefetch-control" content="off">'
  + '<meta name="viewport" content="width=device-width,initial-scale=1">'
  + '<meta name="color-scheme" content="light dark">'
  + '<meta name="referrer" content="no-referrer">'
  // -apple-system-body is WebKit's; elsewhere the declaration before it holds.
  // theme-ok: the island is the app's own WebView page (CanvasDocument.wrap, canvas-parity.test.mjs): the system body font (product-ui §10)
  + '<style>html,body{margin:0;padding:0;background:transparent;font:17px/1.29 -apple-system,BlinkMacSystemFont,system-ui,sans-serif;'
  + 'font:-apple-system-body;-webkit-text-size-adjust:100%}</style>'
  + (canvasZoom(zoom) !== 1 ? `<style>html{zoom:${canvasZoom(zoom)}}</style>` : '')
  + `</head><body>${canvasInert(body)}</body></html>`;
// The tallest island (CanvasFit.tallest); a longer page scrolls in it.
const TALLEST = 20000;
const PX = { xs: 48, s: 96, m: 160, l: 240, xl: 360 };
// A static island's page once it is parsed: links handed to the tile (nothing
// navigates), a selection offered the tile's menu, its height followed.
function enter(frame, n, cx, doc) {
  const u = cx.ui(n.k);
  u.entered = doc;
  doc.addEventListener('click', (ev) => {
    const a = ev.target?.closest?.('a[href]');
    if (!a) return;
    ev.preventDefault();
    cx.emit(n, 'link', { href: canvasHref(a.getAttribute('href')) });
  });
  if (menuOf(n).length) doc.addEventListener('pointerup', () => setTimeout(() => offer(n, cx, doc.getSelection(), frame.getBoundingClientRect())));
  if (u.fit) u.fit.stop();
  u.fit = P(n).fit && !P(n).fill ? fitPage(doc.defaultView, PX[P(n).height] ?? PX.m, (m) => {
    u.tall = Math.min(TALLEST, m.height);
    u.scroll = m.scroll || m.height > TALLEST;
    frame.style.overflow = ''; frame.scrolling = u.scroll ? 'auto' : 'no';
    frame.parentElement.style.height = `${u.tall}px`; // at once: the next frame is drawn at it
    cx.update();
  }) : null;
}
// Its document comes some time after the element, and is parsed long before
// its pictures are in (`load`): looked for at each frame until then.
const watch = (n, cx) => (frame) => {
  if (!frame) return;
  const u = cx.ui(n.k);
  if (u.frame === frame) return;
  u.frame = frame;
  let placed = false;
  const look = () => {
    const doc = frame.contentDocument;
    placed ||= frame.isConnected;
    if (placed && !frame.isConnected) return;
    if (!/^(about:srcdoc|blob:)/.test(doc?.URL) || doc.readyState === 'loading') requestAnimationFrame(look);
    else if (doc !== u.entered) enter(frame, n, cx, doc);
  };
  frame.addEventListener('load', look);
  look();
};
function blobOf(u, doc) {
  if (u.blob?.doc !== doc) {
    if (u.blob) URL.revokeObjectURL(u.blob.url);
    u.blob = { doc, url: URL.createObjectURL(new Blob([doc], { type: 'text/html' })) };
  }
  return u.blob.url;
}
function canvas(n, cx) {
  const p = P(n);
  const fill = p.fill === true, fit = p.fit === true && !fill;
  const u = cx.ui(n.k);
  if (u.html !== p.html) { u.html = p.html; u.tall = undefined; u.scroll = false; }
  const h = fill ? 'auto' : fit && p.html != null && u.tall ? `${u.tall}px` : HEIGHTS.has(p.height) ? `var(--xb-h-${p.height})` : 'var(--xb-h-m)';
  const src = str(p.src);
  const inside = p.html != null && (cx.on(n, 'link') || fit || menuOf(n).length > 0);
  const doc = p.html != null ? canvasDocument(str(p.html), p.zoom, p.images) : nothing;
  // With pictures from the web the page is a blob: a srcdoc's pictures may be
  // asked for with this page's own address as the referrer, if the letter says so.
  // And without the person's cookies, where the browser can (`credentialless`).
  const at = p.images === 'web' && p.html != null ? blobOf(u, doc) : nothing;
  return html`<xb-canvas data-k=${n.k} class=${cls('canvas', fill && 'fill', fit && 'fit', cell(cx))} style=${`height:${h}`}>${p.html != null
    ? inside
      ? html`<iframe sandbox="allow-same-origin" srcdoc=${at === nothing ? doc : nothing} src=${at} ?credentialless=${at !== nothing} title="canvas" scrolling=${fit && !u.scroll ? 'no' : nothing} ${ref(watch(n, cx))}></iframe>`
      : html`<iframe sandbox="" srcdoc=${at === nothing ? doc : nothing} src=${at} ?credentialless=${at !== nothing} title="canvas"></iframe>`
    : RELATIVE(src) ? html`<iframe sandbox="allow-scripts allow-forms" src=${src} title="canvas"></iframe>` : nothing}</xb-canvas>`;
}

export const CONTENT = { text, markdown, image, icon: iconPrim, badge, notice, progress, chart, code, empty, terminal, canvas };

export const CONTENT_CSS = css`
  ${SELECT_CSS}
  xb-text { display: block; white-space: pre-wrap; overflow-wrap: anywhere; min-width: 0; }
  xb-text.clamp { display: -webkit-box; -webkit-box-orient: vertical; overflow: hidden; }
  xb-text.cell { min-height: 0; }
  xb-stack.h > xb-text { flex: 0 1 auto; }

  xb-markdown { display: block; min-width: 0; overflow-wrap: anywhere; }
  .md > :first-child, .md-li > :first-child, blockquote > :first-child { margin-top: 0; }
  .md > :last-child, .md-li > :last-child, blockquote > :last-child { margin-bottom: 0; }
  .md p { margin: 0 0 10px; }
  .md-h { margin: 16px 0 6px; }
  .md-h1 { font: var(--xb-font-title-2); font-weight: 700; }
  .md-h2 { font: var(--xb-font-title-3); font-weight: 600; }
  .md-h3 { font: var(--xb-font-headline); }
  .md-h4, .md-h5, .md-h6 { font: var(--xb-font-subheadline); font-weight: 600; }
  .md-list { margin: 0 0 10px; padding-left: 24px; }
  .md-list li { margin: 2px 0; }
  .md-list.loose li { margin: 6px 0; }
  .md-list li.task { list-style: none; display: flex; gap: 6px; margin-left: -22px; }
  .md-li { min-width: 0; }
  .md-li > p { margin: 0; }
  .md-check { display: flex; color: var(--xb-muted); padding-top: 2px; }
  .md-check.on { color: var(--xb-ok); }
  .md-check .ic { width: 16px; height: 16px; }
  .md code { font-family: var(--xb-mono); font-variant-ligatures: none; font-size: 0.86em; background: var(--xb-fill); border-radius: 5px; padding: 1px 5px; } /* theme-ok: inline code at 0.86em of the app's 17pt body (14.6px), as the app draws it */
  .md-code { margin: 0 0 10px; border-radius: var(--xb-radius); background: var(--xb-surface2); overflow: hidden; }
  .md-lang { font: var(--xb-font-caption); color: var(--xb-muted); padding: 6px 12px 0; }
  .md-code pre { margin: 0; padding: 8px 12px 10px; overflow-x: auto; font-family: var(--xb-mono); font-variant-ligatures: none; font-size: calc(var(--xb-size-subheadline) * 0.93); line-height: 1.45; }
  .md blockquote { margin: 0 0 10px; padding: 2px 0 2px 12px; border-left: 3px solid var(--xb-border); color: var(--xb-muted); }
  .md hr { border: 0; border-top: 0.5px solid var(--xb-separator); margin: 14px 0; }
  .md a { color: var(--xb-accent-text); text-decoration: none; }
  .md del { color: var(--xb-muted); }
  .md-table { overflow-x: auto; margin: 0 0 10px; }
  .md table { border-collapse: collapse; font: var(--xb-font-subheadline); }
  .md th, .md td { border-bottom: 0.5px solid var(--xb-separator); padding: 6px 12px 6px 0; text-align: left; vertical-align: top; }
  .md th { font-weight: 600; }
  .md.streaming > :last-child::after { content: ''; display: inline-block; width: 8px; height: 1em; margin-left: 2px; vertical-align: -2px; border-radius: 2px; background: var(--xb-accent); animation: xb-blink 1s steps(2) infinite; }
  @keyframes xb-blink { 50% { opacity: 0; } }

  xb-image { display: block; position: relative; width: 100%; overflow: hidden; border-radius: var(--xb-radius); background: var(--xb-fill); }
  xb-image.plain { height: var(--xb-h-m); }
  xb-image.cell { border-radius: 0; background: none; padding: 0; }
  xb-image img { position: absolute; inset: 0; display: block; width: 100%; height: 100%; }
  xb-image.tap img { cursor: zoom-in; }
  .img-in { position: absolute; inset: 0; }
  .img-ph { display: flex; align-items: center; justify-content: center; height: 100%; color: var(--xb-muted); }
  /* images side by side share the row (thumbnails), as the native renderer's do */
  xb-stack.h > xb-image { flex: 1 1 0; min-width: 0; }
  /* the plate until it is there, or a small copy in its place; one that failed keeps what stood there */
  .img-in[data-is='there'] .img-ph, .img-in .low ~ .img-ph, .img-in[data-is='failed'] .full { display: none; }
  .img-in:not([data-is='there']) .full { opacity: 0; }
  .img-way, .img-not { position: absolute; right: 8px; bottom: 8px; padding: 3px 8px; border: 1px solid var(--xb-separator); border-radius: var(--xb-radius); background: var(--xb-surface); color: var(--xb-text); font: var(--xb-font-caption); }
  .img-not, .img-in[data-is] .img-way { display: none; }
  .img-in[data-is='failed'] .img-not { display: block; }
  .img-ph .ic { width: 32px; height: 32px; opacity: 0.6; }

  xb-icon { display: inline-flex; color: inherit; }
  xb-icon.cell { display: flex; }

  xb-badge { display: inline-flex; align-self: flex-start; }
  xb-badge.cell { display: flex; }
  .pill.pulse { display: inline-flex; align-items: center; gap: 6px; }
  .pulse-dot { width: 7px; height: 7px; border-radius: 4px; background: currentColor; animation: xb-pulse 1.6s ease-in-out infinite; }
  @keyframes xb-pulse { 50% { opacity: 0.3; } }

  xb-notice { display: flex; align-items: flex-start; gap: 10px; --n: var(--xb-muted); }
  xb-notice.box { padding: 12px 14px; border-radius: var(--xb-radius); background: color-mix(in srgb, var(--n) 13%, var(--xb-surface)); }
  xb-notice.cell { background: color-mix(in srgb, var(--n) 10%, var(--xb-surface)); }
  .n-accent { --n: var(--xb-accent); } .n-ok { --n: var(--xb-ok); } .n-warn { --n: var(--xb-warn); } .n-danger { --n: var(--xb-danger); }
  .n-info { --n: var(--xb-muted); }
  .n-ic { display: flex; color: var(--n); padding-top: 1px; }
  .n-accent .n-ic { color: var(--xb-accent-text); }
  .n-text { flex: 1; min-width: 0; font: var(--xb-font-subheadline); overflow-wrap: anywhere; }
  .n-title { font-weight: 600; }
  .n-title + .n-body { margin-top: 2px; }
  .n-tap { display: block; width: 100%; text-align: left; }
  .n-btns { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
  .n-x { flex: none; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; margin: -12px -14px -12px -6px; color: var(--xb-muted); }
  .n-x .ic { width: 16px; height: 16px; stroke-width: 2.4; }
  /* a banner's and an empty state's buttons: plates of their own size */
  .b-banner { min-height: 34px; padding: 5px 14px; border-radius: var(--xb-radius); font: var(--xb-font-subheadline); font-weight: 600;
    background: color-mix(in srgb, var(--xb-accent) 16%, transparent); color: var(--xb-accent-text); }
  .b-banner.r-primary { background: var(--xb-accent); color: var(--xb-on-accent); }
  .b-banner.r-destructive { background: color-mix(in srgb, var(--xb-danger) 14%, transparent); color: var(--xb-danger); }
  .b-banner.r-plain { background: none; padding: 5px 6px; }
  .b-banner .ic { width: 17px; height: 17px; }
  xb-empty > .n-btns { justify-content: center; }
  xb-empty.small > .n-btns { justify-content: flex-start; }

  xb-progress { display: flex; flex-direction: column; gap: 8px; }
  xb-progress.busy { flex-direction: row; align-items: center; gap: 10px; color: var(--xb-muted); }
  xb-progress.busy:not(.cell) { justify-content: center; padding: 12px 0; }
  .pg-label { font: var(--xb-font-subheadline); color: var(--xb-muted); }
  .pg-row { display: flex; justify-content: space-between; gap: 8px; }
  .pg-pct { font: var(--xb-font-subheadline); color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .pg-track { height: 4px; border-radius: 2px; background: var(--xb-fill); overflow: hidden; }
  .pg-fill { height: 100%; border-radius: 2px; background: var(--xb-accent); }

  xb-chart { display: block; min-width: 0; }
  xb-stack.h > xb-chart { flex: 1 1 0; } /* sized by the row, not its own SVG (a ResizeObserver loop otherwise) */

  xb-code { display: flex; align-items: center; gap: 4px; min-width: 0; }
  xb-code.box { border-radius: var(--xb-radius); background: var(--xb-surface2); }
  xb-code pre { flex: 1 1 auto; min-width: 0; margin: 0; padding: 10px 12px; overflow-x: auto; font-family: var(--xb-mono); font-variant-ligatures: none; font-size: calc(var(--xb-size-subheadline) * 0.93); line-height: 1.45; white-space: pre; }
  xb-code.cell { padding-right: 8px; }
  xb-code.cell pre { padding: 0; }
  xb-code.wrap pre { white-space: pre-wrap; overflow-wrap: anywhere; }
  xb-code.box.has-copy pre { padding-right: 0; }
  xb-code .copy { flex: none; align-self: flex-start; margin: 4px 4px 0 0; width: 34px; height: 34px; border-radius: 8px; display: flex; align-items: center; justify-content: center; color: var(--xb-accent-text); }
  xb-code.cell .copy { margin: -6px 0; align-self: center; }
  xb-code .copy .ic { width: 18px; height: 18px; }
  xb-code .copy:active { background: var(--xb-fill); }

  xb-empty { display: flex; flex-direction: column; }
  xb-empty.small { color: var(--xb-muted); }
  xb-empty.small .e-title { color: var(--xb-text); }
  xb-empty.big { align-items: center; text-align: center; padding: 48px 24px; gap: 6px; }
  .e-ic { color: var(--xb-muted); display: flex; margin-bottom: 8px; }
  .e-ic .ic { width: 52px; height: 52px; stroke-width: 1.5; }
  .big .e-title { font: var(--xb-font-title-2); font-weight: 700; }
  .big .e-text { font: var(--xb-font-callout); color: var(--xb-muted); max-width: 300px; }

  xb-terminal { display: block; border-radius: var(--xb-radius); overflow: hidden; background: var(--xb-term-bg); color: var(--xb-term-fg); min-height: var(--xb-h-m); }
  xb-terminal.cell { border-radius: 0; padding: 0; }
  .term-bar { display: flex; align-items: center; gap: 8px; padding: 8px 12px; font: var(--xb-font-caption); color: var(--xb-term-muted); background: var(--xb-term-bar); }
  .term-bar .ic { width: 16px; height: 16px; }
  .term-body { margin: 0; padding: 10px 12px; font-family: var(--xb-mono); font-variant-ligatures: none; font-size: 13px; line-height: 1.4; white-space: pre-wrap; }
  .term-cur { display: inline-block; width: 8px; height: 15px; background: var(--xb-term-cursor); vertical-align: -3px; animation: xb-blink 1s steps(2) infinite; }

  xb-canvas { display: block; border-radius: var(--xb-radius); overflow: hidden; background: var(--xb-surface); }
  xb-canvas.cell { border-radius: 0; padding: 0; }
  xb-canvas iframe { display: block; width: 100%; height: 100%; border: 0; }
`;
