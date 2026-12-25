/**
 * xb/render-media.js — `files`, `player`, `map` and a button's `attach` in
 * the reference renderer (D419; docs/native-patterns.md). What they compute
 * is xb/media-format.js, the app's own rules.
 *
 * The viewer (`view.openFiles(files, index)`: a file tapped here, in a
 * message, or named by the tile's code) stands in for the app's viewer:
 * a picture, sound and film as the browser shows them, anything else its
 * name, kind and size. A map loads nothing from outside: a plain grid with
 * the places where they lie.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, svg, nothing, P, cls, icon, spinner, str, toneVar } from '/vendor/xb/render-base.js';
import { fileList, fileIcon, playTime, nextRate, rateWords, mapFit, mapMarkers, mapPlace } from '/vendor/xb/media-format.js';

const HEIGHTS = { xs: 48, s: 96, m: 160, l: 240, xl: 360 };
const gone = (e) => { e.currentTarget.hidden = true; }; // a picture that didn't load: the icon under it stays

// ── files ───────────────────────────────────────────────────────────────────

const faceTpl = (f, cx) => {
  const url = f.thumb ? cx.v.image(f.thumb) : '';
  return html`<span class="fl-face">${icon(f.error ? 'warning' : fileIcon(f.kind))}${url ? html`<img src=${url} alt="" @error=${gone}>` : nothing}</span>`;
};
const factsTpl = (f) => html`<span class=${cls('fl-facts', f.error && 'bad')}>${f.facts.map((x) => html`<span>${x}</span>`)}</span>`;
const barTpl = (f) => (f.progress === null ? nothing : html`<span class="fl-bar"><span style=${`width:${(f.progress * 100).toFixed(1)}%`}></span></span>`);

function files(n, cx) {
  const p = P(n);
  const style = ['chips', 'grid'].includes(p.style) ? p.style : 'list';
  const list = fileList(p.files);
  const listens = cx.on(n, 'open');
  const open = (f) => {
    if (listens) { cx.emit(n, 'open', { id: f.id }); return; }
    const those = list.filter((x) => x.there);
    cx.v.openFiles(those, those.indexOf(f));
  };
  const group = cx.place === 'group';
  const one = (f) => html`<div class=${cls('fl', style === 'list' && 'cell', f.error && 'failed')}>
    <button class="fl-open" ?disabled=${!(listens || f.there)} aria-label=${[f.name, ...f.facts].join(', ')} @click=${() => open(f)}>
      ${faceTpl(f, cx)}<span class="fl-words"><span class="fl-name">${f.name}</span>${factsTpl(f)}${barTpl(f)}</span></button>
    ${cx.on(n, 'remove') ? html`<button class="fl-x" aria-label=${`Remove ${f.name}`} @click=${() => cx.emit(n, 'remove', { id: f.id })}>${icon('xmark')}</button>` : nothing}</div>`;
  return html`<xb-files data-k=${n.k} class=${cls('files', `fl-${style}`, group && (style === 'list' ? 'in-group' : 'cell'))}>${
    style === 'list' && !group ? html`<div class="group">${list.map(one)}</div>` : list.map(one)}</xb-files>`;
}

// openFiles(view, files, index): the viewer, at one of them (XbView#openFiles)
export function openFiles(view, list, index = 0) {
  const all = fileList(list);
  if (!all.length) return;
  view._overlay = { kind: 'files', files: all, at: Math.min(all.length - 1, Math.max(0, Math.floor(index) || 0)) };
  view.requestUpdate();
}

export function fileViewer(view, o) {
  const f = o.files[o.at];
  const go = (d) => { o.at += d; view.requestUpdate(); };
  const url = ['image', 'audio', 'video'].includes(f.kind) ? view.image(f.src) : '';
  const about = html`<div class="fv-about">${icon(fileIcon(f.kind))}<div class="fv-name">${f.name}</div>${factsTpl(f)}</div>`;
  return html`<div class="ov fv" role="dialog" aria-label=${f.name}>
    <div class="fv-bar"><button class="btn fv-done" @click=${() => view.closeOverlay()}>Done</button><span class="fv-title">${f.name}</span>
      ${o.files.length > 1 ? html`<button class="btn" aria-label="Previous" ?disabled=${o.at === 0} @click=${() => go(-1)}>${icon('back')}</button>
        <button class="btn" aria-label="Next" ?disabled=${o.at === o.files.length - 1} @click=${() => go(1)}>${icon('forward')}</button>` : nothing}</div>
    <div class="fv-body">${url && f.kind === 'image' ? html`${about}<img src=${url} alt=${f.name} @error=${gone}>`
      : url && f.kind === 'video' ? html`<video src=${url} controls playsinline></video>`
        : url ? html`${about}<audio src=${url} controls></audio>` : about}</div></div>`;
}

// ── player ──────────────────────────────────────────────────────────────────

const media = (e) => e.currentTarget.closest('xb-player')?.querySelector('audio,video');

function player(n, cx) {
  const p = P(n);
  const u = cx.ui(n.k);
  if (u.src !== p.src) Object.assign(u, { src: p.src, want: false, over: false, playing: false, at: 0, long: null, failed: false });
  const url = u.want ? cx.v.image(p.src) : '';
  const title = str(p.title);
  const told = typeof p.duration === 'number' && p.duration > 0 ? p.duration : null;
  const long = u.long ?? told;
  const set = (o) => { Object.assign(u, o); cx.update(); };
  const ended = () => { set({ playing: false }); if (cx.on(n, 'ended')) cx.emit(n, 'ended', {}); };
  if (p.kind === 'video') {
    const box = p.w > 0 && p.h > 0 ? `aspect-ratio:${p.w}/${p.h}` : 'aspect-ratio:16/9';
    const poster = p.poster ? cx.v.image(p.poster) : '';
    // its poster until it plays, and again at its end, over the last picture
    const still = !url || u.over;
    const play = (e) => { const v = media(e); if (v) { v.currentTime = 0; v.play(); } set({ want: true, over: false }); };
    return html`<xb-player data-k=${n.k} class=${cls('player', 'video', cx.place === 'group' && 'cell')}>
      <div class="pv" role="group" style=${box} aria-label=${title || 'Film'}>${url ? html`<video src=${url} controls autoplay playsinline aria-label=${title || 'Film'} ?inert=${u.over}
          @play=${() => { if (u.over) set({ over: false }); }} @ended=${() => { u.over = true; ended(); }}></video>` : nothing}
        ${still ? html`${poster ? html`<img src=${poster} alt="" @error=${gone}>` : nothing}
          <button class="pv-play" aria-label=${`${u.over ? 'Play again' : 'Play'} ${title || 'film'}`} @click=${play}>${u.want && !url ? spinner() : icon(u.over ? 'refresh' : 'play')}</button>
          ${long ? html`<span class="pv-time">${playTime(long)}</span>` : nothing}` : nothing}</div>
      ${title ? html`<div class="pl-title">${title}</div>` : nothing}</xb-player>`;
  }
  const toggle = (e) => {
    const a = media(e);
    if (!u.want) set({ want: true, failed: false }); else if (a?.src) { if (a.paused) a.play(); else a.pause(); }
  };
  const speed = (e) => { const a = media(e); const r = nextRate(u.rate ?? 1); if (a) a.playbackRate = r; set({ rate: r }); };
  return html`<xb-player data-k=${n.k} class=${cls('player', cx.place === 'group' ? 'cell' : 'box')} role="group" aria-label=${title || 'Sound'}>
    <button class="pl-play" aria-label=${u.playing ? 'Pause' : 'Play'} @click=${toggle}>${u.want && !url && !u.failed ? spinner() : icon(u.playing ? 'pause' : 'play')}</button>
    <div class="pl-main">${title ? html`<div class="pl-title">${title}</div>` : nothing}
      <input class="pl-seek" type="range" min="0" max=${long ?? 1} step="0.1" .value=${String(u.at ?? 0)} ?disabled=${!u.long} aria-label="Position"
        style=${`--at:${long ? Math.min(100, ((u.at ?? 0) / long) * 100).toFixed(2) : 0}%`} @input=${(e) => { const a = media(e); if (a) a.currentTime = Number(e.target.value); }}>
      <div class="pl-foot">${u.failed ? html`<span class="pl-bad">It can't be played</span>` : html`<span>${playTime(u.at)}</span><span>${long ? playTime(long) : '–:––'}</span>`}
        <button class="pl-rate" aria-label=${`Speed, ${rateWords(u.rate ?? 1)}`} @click=${speed}>${rateWords(u.rate ?? 1)}</button></div></div>
    ${url ? html`<audio src=${url} autoplay @play=${() => set({ playing: true })} @pause=${() => set({ playing: false })} @ended=${ended}
      @timeupdate=${(e) => set({ at: e.target.currentTime })} @loadedmetadata=${(e) => { e.target.playbackRate = u.rate ?? 1; set({ long: Number.isFinite(e.target.duration) ? e.target.duration : told }); }}
      @error=${() => set({ failed: true, want: false, playing: false })}></audio>` : nothing}</xb-player>`;
}

// ── map ─────────────────────────────────────────────────────────────────────

const LINES = Array.from({ length: 40 }, (_, i) => i);
function mapPrim(n, cx) {
  const p = P(n);
  const H = HEIGHTS[p.height] ?? HEIGHTS.m, W = 360;
  const at = mapMarkers(p.markers);
  const fit = mapFit(at);
  const listens = cx.on(n, 'tap');
  const places = fit ? at.map((m) => { const c = mapPlace(fit, m, W, H); return [m, `left:${((c.x / W) * 100).toFixed(2)}%;top:${((c.y / H) * 100).toFixed(2)}%`]; }) : [];
  return html`<xb-map data-k=${n.k} class=${cls('map', cx.place === 'group' && 'cell')} style=${`height:${H}px`} role="group" aria-label="Map">
    <svg class="mp-grid" aria-hidden="true">${svg`${LINES.map((i) => svg`<path d=${`M${i * 40} 0V400M0 ${i * 40}H1600`}/>`)}`}</svg>
    <span class="mp-word" aria-hidden="true">Map</span>
    ${places.map(([m, at]) => (m.title ? html`<span class="mp-title" style=${at} aria-hidden="true">${str(m.title)}</span>` : nothing))}
    ${places.map(([m, at]) => html`<button class="mp-at" style=${`${at};--mk:${m.tone ? toneVar(m.tone) : 'var(--xb-accent-text)'}`} ?disabled=${!listens}
      aria-label=${str(m.title) || 'Place'} @click=${() => cx.emit(n, 'tap', { id: str(m.id ?? p.markers.indexOf(m)) })}>${icon(m.icon || 'pin')}</button>`)}</xb-map>`;
}

// ── attach ──────────────────────────────────────────────────────────────────

// attachTpl(n, cx): over a button with `attach`, the browser's own file
// chooser; each file goes up by the host's `onupload` (which reports
// `uploaded`), the button busy meanwhile.
export function attachTpl(n, cx) {
  const p = P(n), a = p.attach, u = cx.ui(n.k);
  if (!a || typeof a !== 'object' || p.disabled || p.busy || u.acting) return nothing;
  const from = Array.isArray(a.from) ? a.from : [];
  const accept = str(a.accept) || (from.length && from.every((x) => x === 'photos' || x === 'camera') ? 'image/*' : '');
  return html`<input class="b-attach" type="file" tabindex="-1" accept=${accept || nothing} ?multiple=${a.multiple !== false} aria-label=${str(p.label) || 'Attach'}
    @change=${(e) => { const list = [...e.target.files]; e.target.value = ''; attachFiles(n, cx, list); }}>`;
}

export async function attachFiles(n, cx, list) {
  const u = cx.ui(n.k);
  if (!list.length || typeof cx.v.onupload !== 'function') return;
  u.acting = true; cx.update();
  try { for (const f of list) await cx.v.onupload(n, f); } finally { u.acting = false; cx.update(); }
}

// pasteFiles(n, cx): the handlers of a text that takes files (a composer
// with `upload`; a multiline field in the screen or sheet of an `attach`
// button): a pasted or dropped file is uploaded there, text stays text.
export function pasteFiles(n, cx) {
  const to = n.t === 'composer' ? (P(n).upload ? n : null) : attachButton(cx.v.root, n.k);
  const take = (e, d) => {
    const list = [...(d?.files ?? [])];
    if (!to || !list.length || d.types.includes('text/plain')) return;
    e.preventDefault();
    attachFiles(to, cx, list);
  };
  return { paste: (e) => take(e, e.clipboardData), drop: (e) => take(e, e.dataTransfer), over: (e) => { if (to && e.dataTransfer?.types.includes('Files')) e.preventDefault(); } };
}

// the first `attach` button that can be pressed in the nearest screen or
// sheet around node k (the app's AttachTarget)
function attachButton(root, k) {
  const bounds = new Set(['screen', 'sheet']);
  const way = (x) => { if (x.k === k) return [x]; for (const c of x.c || []) { const w = way(c); if (w) return [x, ...w]; } return null; };
  const place = root && way(root)?.reverse().find((x) => bounds.has(x.t));
  const find = (x) => {
    for (const c of x.c || []) {
      if (c.t === 'button' && P(c).attach && !P(c).disabled && !P(c).busy) return c;
      const f = bounds.has(c.t) ? null : find(c);
      if (f) return f;
    }
    return null;
  };
  return place ? find(place) : null;
}

export const MEDIA = { files, player, map: mapPrim };

export const MEDIA_CSS = css`
  xb-files { display: block; min-width: 0; }
  xb-files.in-group { display: contents; }
  xb-files > .group { border-radius: var(--xb-radius); }
  .fl { display: flex; align-items: center; min-width: 0; }
  .fl.cell { padding: 0; min-height: 52px; --sep: 64px; }
  .fl-open { display: flex; align-items: center; gap: 12px; flex: 1; min-width: 0; text-align: left; }
  .fl.cell > .fl-open { padding: 8px 16px; min-height: 52px; }
  .fl-open:not(:disabled):active { background: var(--xb-fill); }
  .fl-face { position: relative; flex: none; display: flex; align-items: center; justify-content: center; width: 36px; height: 36px; overflow: hidden; border-radius: var(--xb-radius); background: var(--xb-fill); color: var(--xb-muted); }
  .fl-face img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .failed .fl-face { color: var(--xb-danger); }
  .fl-words { display: flex; flex-direction: column; flex: 1; min-width: 0; }
  .fl-name { overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
  .fl-facts { display: flex; flex-wrap: wrap; gap: 0 10px; font: var(--xb-font-footnote); color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .fl-facts.bad { color: var(--xb-danger); }
  .fl-bar { display: block; height: 3px; margin-top: 4px; background: var(--xb-fill); }
  .fl-bar > span { display: block; height: 100%; background: var(--xb-accent); }
  .fl-x { flex: none; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; color: var(--xb-muted); }
  .fl-x .ic { width: 16px; height: 16px; }
  xb-files.fl-chips { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; }
  .fl-chips > .fl { flex: none; max-width: 260px; border-radius: var(--xb-radius); background: var(--xb-surface); box-shadow: inset 0 0 0 1px var(--xb-border); }
  .fl-chips .fl-open { gap: 8px; padding: 5px 10px 5px 5px; min-height: 40px; }
  .fl-chips .fl-face { width: 30px; height: 30px; }
  .fl-chips .fl-name { display: block; text-overflow: ellipsis; white-space: nowrap; font: var(--xb-font-footnote); font-weight: 600; }
  .fl-chips .fl-facts { font: var(--xb-font-caption); flex-wrap: nowrap; white-space: nowrap; }
  .fl-chips .fl-x { width: 32px; height: 40px; }
  xb-files.fl-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(100px, 1fr)); gap: 12px 10px; }
  :host([text="large"]) xb-files.fl-grid { grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); }
  .fl-grid > .fl { position: relative; align-items: stretch; }
  .fl-grid .fl-open { flex-direction: column; align-items: stretch; gap: 5px; }
  .fl-grid .fl-face { width: 100%; height: auto; aspect-ratio: 1; }
  .fl-grid .fl-face .ic { width: 30px; height: 30px; }
  .fl-grid .fl-words { flex: none; }
  .fl-grid .fl-name { font: var(--xb-font-footnote); }
  .fl-grid .fl-facts { font: var(--xb-font-caption); }
  .fl-grid .fl-x { position: absolute; top: 0; right: 0; width: 36px; height: 36px; }
  .fl-grid .fl-x .ic { box-sizing: content-box; padding: 5px; border-radius: var(--xb-radius); background: var(--xb-surface); color: var(--xb-text); }

  .fv { display: flex; flex-direction: column; background: var(--xb-bg); }
  .fv-bar { display: flex; align-items: center; gap: 4px; padding: 8px 12px; background: var(--xb-surface); border-bottom: 0.5px solid var(--xb-separator); }
  .fv-bar .btn { min-width: 36px; min-height: 36px; color: var(--xb-accent-text); }
  .fv-title { flex: 1; min-width: 0; padding: 0 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--xb-font-headline); text-align: center; }
  .fv-body { position: relative; flex: 1; min-height: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 16px; padding: 16px; }
  .fv-body > img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; background: var(--xb-bg); }
  .fv-body > video { max-width: 100%; max-height: 100%; }
  .fv-about { display: flex; flex-direction: column; align-items: center; gap: 6px; text-align: center; overflow-wrap: anywhere; }
  .fv-about .ic { width: 48px; height: 48px; color: var(--xb-muted); }

  xb-player { display: block; min-width: 0; }
  xb-player:not(.video) { display: flex; align-items: center; gap: 12px; }
  xb-player.box { padding: 10px 12px; border-radius: var(--xb-radius); background: var(--xb-surface); box-shadow: inset 0 0 0 1px var(--xb-border); }
  xb-player.video.cell { padding-top: 12px; padding-bottom: 12px; }
  .pl-play { flex: none; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; border-radius: var(--xb-radius); background: var(--xb-accent); color: var(--xb-on-accent); }
  .pl-play .spin { color: currentColor; }
  .pl-main { display: flex; flex-direction: column; flex: 1; min-width: 0; gap: 4px; }
  .pl-title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--xb-font-subheadline); font-weight: 600; }
  .video > .pl-title { margin-top: 6px; }
  .pl-seek { appearance: none; width: 100%; height: 16px; margin: 0; background: linear-gradient(to right, var(--xb-accent) var(--at), var(--xb-fill) var(--at)) center / 100% 4px no-repeat; }
  .pl-seek::-webkit-slider-thumb { appearance: none; width: 12px; height: 16px; border-radius: var(--xb-radius); background: var(--xb-accent); }
  .pl-foot { display: flex; align-items: center; gap: 12px; font: var(--xb-font-footnote); color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .pl-foot > :first-child { flex: 1; }
  .pl-bad { color: var(--xb-danger); }
  .pl-rate { min-width: 40px; padding: 3px 6px; border-radius: var(--xb-radius); background: var(--xb-fill); color: var(--xb-text); font-weight: 600; }
  .pv { position: relative; display: flex; align-items: center; justify-content: center; width: 100%; max-height: 420px; overflow: hidden; border-radius: var(--xb-radius); background: var(--xb-term-bg); }
  .pv > img, .pv > video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; }
  .pv > img { object-fit: cover; }
  .pv-play { position: relative; display: flex; align-items: center; justify-content: center; width: 56px; height: 56px; border-radius: var(--xb-radius); background: var(--xb-accent); color: var(--xb-on-accent); }
  .pv-play .ic { width: 26px; height: 26px; }
  .pv-play .spin { color: currentColor; }
  .pv-time { position: absolute; right: 8px; bottom: 8px; padding: 2px 6px; border-radius: var(--xb-radius); background: var(--xb-surface); color: var(--xb-text); font: var(--xb-font-caption); font-variant-numeric: tabular-nums; }

  xb-map { display: block; position: relative; width: 100%; overflow: hidden; border-radius: var(--xb-radius); background: var(--xb-surface2); }
  xb-map.cell { padding: 0; border-radius: 0; }
  .mp-grid { position: absolute; inset: 0; width: 100%; height: 100%; stroke: var(--xb-border); stroke-width: 1; }
  .mp-word { position: absolute; left: 8px; bottom: 6px; font: var(--xb-font-caption); color: var(--xb-muted); }
  .mp-at { position: absolute; display: flex; align-items: center; justify-content: center; width: 28px; height: 28px; margin: -14px 0 0 -14px; border-radius: var(--xb-radius); background: var(--mk); color: var(--xb-surface); box-shadow: 0 0 0 2px var(--xb-surface); }
  .mp-at .ic { width: 17px; height: 17px; }
  .mp-title { position: absolute; max-width: 120px; margin-top: 16px; padding: 0 4px; transform: translateX(-50%); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; border-radius: var(--xb-radius); background: var(--xb-surface); font: var(--xb-font-caption); font-weight: 600; color: var(--xb-text); }

  xb-button:has(> .b-attach) { position: relative; }
  .b-attach { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: pointer; font-size: 0; }
`;
