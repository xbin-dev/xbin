/**
 * trace/views3d/volume-draw.js — the context volume drawn: as WebGL2 layers
 * (each part group a sheet at its own depth, the provider's cache as a veil
 * in front) and as the 2D heat map (calls × token offset), from one
 * volume-model.js geometry. Colours come from the palette (gl/colors.js),
 * which reads the theme's tokens.
 */
import { packer } from '../gl/renderer.js';
import { rgba8, mix, css } from '../gl/colors.js';
import { planesOf } from './volume-model.js';
import { niceStep, fmtTok } from './lod.js';

export const WORLD = Object.freeze({ XW: 2.4, YH: 1, DEPTH: 0.9 });

/** The colour a mark of a severity takes. */
const sevColor = (pal, sev) => (sev === 'bad' ? pal.bad : sev === 'warn' ? pal.warn : pal.accent);

/** The world mapping of a volume: x, y, the depth of each group's plane, the front. */
export function worldOf(vol) {
  const planes = planesOf(vol);
  const z = new Float32Array(16).fill(0);
  const dz = WORLD.DEPTH / Math.max(1, planes.length);
  planes.forEach((g, i) => { z[g] = i * dz; });
  const front = planes.length * dz + 0.01;
  return { sx: WORLD.XW / Math.max(1, vol.L), sy: WORLD.YH / Math.max(1, vol.maxTok * 1.04), z, front, planes };
}

/**
 * The GL layers of a volume: {name: {kind, data, count, …}}.
 * @param {object} st  {focus: group | -1, sel: lane x | -1, part: hash | ''}
 */
export function glLayers(vol, pal, st) {
  const W = worldOf(vol);
  const R = vol.ribbons;
  const rib = packer('trap', R.count + 4);
  const dim = (c) => mix(c, pal.bg, 0.78);
  const cols = pal.groups.map((c) => rgba8(c));
  const dims = pal.groups.map((c) => rgba8(dim(c)));
  const hot = rgba8(pal.focus);
  const marked = st.marked || new Map();
  const outline = [];
  for (let i = 0; i < R.count; i++) {
    const g = R.g[i];
    const m = marked.get(R.hash[i]);
    const y = R.y[i] * W.sy, h = Math.max(R.h[i] * W.sy, m ? 0.008 : 0.0008);
    let c = st.focus >= 0 && g !== st.focus ? dims[g] : cols[g];
    if (st.part && R.hash[i] === st.part) c = hot;
    rib.push(R.xa[i] * W.sx, y, h, R.xb[i] * W.sx, y, h, W.z[g], c);
    if (m) outline.push([R.xa[i] * W.sx, y, R.xb[i] * W.sx, y + h, W.z[g] + 0.003, rgba8(sevColor(pal, m.sev))]);
  }
  // the cache: a veil in front over what the provider read from its cache
  const veil = packer('trap', vol.columns.length);
  const veilC = rgba8(pal.bg, 0.62);
  for (const c of vol.columns) {
    if (!(c.cached > 0)) continue;
    const h = Math.min(c.cached, c.total) * W.sy;
    veil.push(c.x0 * W.sx, 0, h, c.x1 * W.sx, 0, h, W.front, veilC);
  }
  const lines = packer('line', vol.columns.length * 4 + 64);
  const text = rgba8(pal.text), muted = rgba8(pal.muted), bad = rgba8(pal.bad), accent = rgba8(pal.accent), grid = rgba8(pal.border);
  const F = W.front + 0.002;
  // floor and axes
  const top = vol.maxTok * W.sy;
  lines.push(0, 0, F, WORLD.XW, 0, F, 1, grid);
  lines.push(0, 0, 0, 0, 0, F, 1, grid);
  lines.push(0, 0, F, 0, top, F, 1, grid);
  const step = niceStep(vol.maxTok / 5);
  for (let t = step; t <= vol.maxTok; t += step) lines.push(0, t * W.sy, 0, 0, t * W.sy, F, 1, grid), lines.push(0, t * W.sy, 0, WORLD.XW, t * W.sy, 0, 1, grid);
  // the envelope (the prompt's size) and the cache line, joined across calls
  let pe = null, pc = null;
  for (const c of vol.columns) {
    const ye = c.total * W.sy, yc = c.cached >= 0 ? Math.min(c.cached, c.total) * W.sy : null;
    const xa = c.x0 * W.sx, xb = c.x1 * W.sx;
    if (pe) lines.push(pe[0], pe[1], F, xa, ye, F, 1, muted);
    lines.push(xa, ye, F, xb, ye, F, 1, muted);
    pe = [xb, ye];
    if (yc != null) {
      if (pc) lines.push(pc[0], pc[1], F, xa, yc, F, 2, text);
      lines.push(xa, yc, F, xb, yc, F, 2, text);
      pc = [xb, yc];
    } else pc = null;
  }
  // where each request first differs from the one before
  const early = new Set(vol.callouts.map((k) => k.x));
  for (const c of vol.columns) {
    if (c.div == null) continue;
    const y = c.div * W.sy;
    const isBad = early.has(c.x0);
    lines.push(c.x0 * W.sx, y, F, Math.max(c.x1 * W.sx, c.x0 * W.sx + 0.004), y, F, isBad ? 3 : 1, isBad ? bad : muted);
    if (isBad) lines.push(c.x0 * W.sx, y, 0, c.x0 * W.sx, y, F, 3, bad); // through every sheet: all above it was sent anew
  }
  for (const m of vol.marks) {
    if (m.kind !== 'compaction') continue;
    const x = m.x * W.sx;
    lines.push(x, 0, F, x, top * 1.02, F, 1.5, muted);
  }
  for (const [x0, y0, x1, y1, z, c] of outline) {
    lines.push(x0, y0, z, x1, y0, z, 2, c); lines.push(x0, y1, z, x1, y1, z, 2, c);
    lines.push(x0, y0, z, x0, y1, z, 2, c); lines.push(x1, y0, z, x1, y1, z, 2, c);
  }
  // a request re-sent from early on: a red frame round what was sent anew
  for (const k of vol.callouts.slice(0, 3)) {
    const c = vol.columns.find((v) => v.x0 === k.x);
    if (!c) continue;
    const x0 = c.x0 * W.sx, x1 = Math.max(c.x1 * W.sx, x0 + 0.006), y0 = c.div * W.sy, y1 = c.total * W.sy;
    for (const [a, b, d, e] of [[x0, y0, x1, y0], [x0, y1, x1, y1], [x0, y0, x0, y1], [x1, y0, x1, y1]]) lines.push(a, b, F, d, e, F, 2, bad);
  }
  const sel = packer('line', 8);
  if (st.sel >= 0) {
    const x = (st.sel + 0.5) * W.sx;
    sel.push(x, 0, F + 0.004, x, top * 1.03, F + 0.004, 2, accent);
    sel.push(x, 0, 0, x, 0, F, 2, accent);
  }
  return {
    ribbons: { kind: 'trap', data: rib.data(), count: rib.count, order: 0 },
    veil: { kind: 'trap', data: veil.data(), count: veil.count, order: 5, blend: true, depthWrite: false, pickable: false },
    lines: { kind: 'line', data: lines.data(), count: lines.count, order: 6, blend: true, pickable: false },
    sel: { kind: 'line', data: sel.data(), count: sel.count, order: 7, blend: true, pickable: false, depthTest: false },
  };
}

/** Where each marked part's label goes: at the end of its last ribbon. [{x, y, h, text, sev}] */
export function markSpots(vol, st) {
  const out = [];
  const marked = st.marked;
  if (!marked?.size) return out;
  const R = vol.ribbons, best = new Map();
  for (let i = 0; i < R.count; i++) {
    const m = marked.get(R.hash[i]);
    if (!m) continue;
    const b = best.get(R.hash[i]);
    const near = (j) => Math.abs(R.xa[j] - m.x) + (R.xa[j] > m.x ? 0.5 : 0); // the copy that arrived at (or just before) the finding's calls
    const better = m.end ? b == null || R.xb[i] > R.xb[b] || (R.xb[i] === R.xb[b] && R.y[i] > R.y[b])
      : m.x != null ? b == null || near(i) < near(b) || (near(i) === near(b) && R.y[i] > R.y[b])
        : b == null || R.xa[i] < R.xa[b] || (R.xa[i] === R.xa[b] && R.y[i] > R.y[b]);
    if (better) best.set(R.hash[i], i);
  }
  for (const [h, i] of best) { const m = marked.get(h); out.push({ x: m.end ? R.xb[i] : R.xa[i], y: R.y[i] + R.h[i] / 2, g: R.g[i], text: m.title, sev: m.sev }); }
  return out;
}

/** The labels of the 3D drawing: axes, group planes, marks, callouts, the selection. */
export function glLabels(vol, st, words) {
  const W = worldOf(vol);
  const out = [];
  const L = vol.L;
  const xs = niceStep(L / 8);
  for (let i = 0; i < L; i += xs) out.push({ p: [(i + 0.5) * W.sx, -0.035, W.front], text: String(words.callAt(i)), cls: 'tick', anchor: 'c', prio: 1 });
  const step = niceStep(vol.maxTok / 5);
  for (let t = 0; t <= vol.maxTok; t += step) out.push({ p: [-0.02, t * W.sy, W.front], text: fmtTok(t), cls: 'tick', anchor: 'r', prio: 1 });
  for (const g of W.planes) out.push({ p: [WORLD.XW + 0.02, 0.01, W.z[g]], text: words.group(g), cls: 'group', anchor: 'l', prio: 2 });
  const top = vol.maxTok * W.sy;
  for (const m of vol.marks) out.push({ p: [m.x * W.sx, top * 1.06, W.front], text: m.text, cls: 'mark', anchor: 'c', prio: m.kind === 'compaction' ? 5 : 3 });
  for (const k of vol.callouts.slice(0, 3)) out.push({ p: [k.x * W.sx, k.div * W.sy, W.front], text: words.callout(k), cls: 'bad', anchor: 'l', dx: 8, prio: 8 });
  for (const m of markSpots(vol, st)) out.push({ p: [m.x * W.sx, m.y * W.sy, W.z[m.g]], text: m.text, cls: m.sev === 'bad' ? 'bad' : 'warn', anchor: 'l', dx: 6, prio: 7 });
  if (st.sel >= 0) out.push({ p: [(st.sel + 0.5) * W.sx, top * 1.12, W.front], text: words.sel(st.sel), cls: 'sel', anchor: 'c', prio: 9, always: true });
  return out;
}

/**
 * The 2D heat map on a canvas 2D: calls across, token offset up. `view`
 * is the visible window {x0, x1, y1} in lane positions and tokens.
 * @returns {{toScreen, fromScreen, plot}} the mapping, for labels and picking
 */
export function draw2d(ctx, w, h, vol, pal, st, view) {
  const plot = { l: 52, r: 10, t: 26, b: 22 };
  const pw = Math.max(10, w - plot.l - plot.r), ph = Math.max(10, h - plot.t - plot.b);
  const kx = pw / Math.max(1e-6, view.x1 - view.x0), ky = ph / Math.max(1, view.y1);
  const X = (x) => plot.l + (x - view.x0) * kx, Y = (y) => plot.t + ph - y * ky;
  ctx.fillStyle = css(pal.bg);
  ctx.fillRect(0, 0, w, h);
  ctx.save();
  ctx.beginPath();
  ctx.rect(plot.l, plot.t, pw, ph);
  ctx.clip();
  // grid
  ctx.strokeStyle = css(pal.border);
  ctx.lineWidth = 1;
  const step = niceStep(view.y1 / 5);
  ctx.beginPath();
  for (let t = step; t <= view.y1; t += step) { ctx.moveTo(plot.l, Math.round(Y(t)) + 0.5); ctx.lineTo(plot.l + pw, Math.round(Y(t)) + 0.5); }
  ctx.stroke();
  // the parts
  const R = vol.ribbons;
  const fills = pal.groups.map((c) => css(c));
  const dims = pal.groups.map((c) => css(mix(c, pal.bg, 0.78)));
  for (let i = 0; i < R.count; i++) {
    if (R.xb[i] < view.x0 || R.xa[i] > view.x1) continue;
    const g = R.g[i];
    ctx.fillStyle = st.part && R.hash[i] === st.part ? css(pal.focus) : st.focus >= 0 && g !== st.focus ? dims[g] : fills[g];
    const x = X(R.xa[i]), y = Y(R.y[i] + R.h[i]);
    ctx.fillRect(x, y, Math.max(0.6, X(R.xb[i]) - x), Math.max(0.6, R.h[i] * ky));
  }
  const marked = st.marked || new Map();
  if (marked.size) {
    for (let i = 0; i < R.count; i++) {
      const m = marked.get(R.hash[i]);
      if (!m || R.xb[i] < view.x0 || R.xa[i] > view.x1) continue;
      const x = X(R.xa[i]), hh = Math.max(4, R.h[i] * ky), y = Y(R.y[i]) - hh;
      ctx.fillStyle = fills[R.g[i]];
      ctx.fillRect(x, y, Math.max(2, X(R.xb[i]) - x), hh);
      ctx.strokeStyle = css(sevColor(pal, m.sev));
      ctx.lineWidth = 2;
      ctx.strokeRect(x, y, Math.max(2, X(R.xb[i]) - x), hh);
    }
  }
  // the cache veil, the envelope, the cache line, the divergence ticks
  ctx.fillStyle = css(pal.bg, 0.62);
  for (const c of vol.columns) if (c.cached > 0 && c.x1 >= view.x0 && c.x0 <= view.x1) {
    const yc = Y(Math.min(c.cached, c.total));
    ctx.fillRect(X(c.x0), yc, X(c.x1) - X(c.x0), Y(0) - yc);
  }
  const path = (get, color, width) => {
    ctx.strokeStyle = color;
    ctx.lineWidth = width;
    ctx.beginPath();
    let open = false;
    for (const c of vol.columns) {
      const v = get(c);
      if (v == null) { open = false; continue; }
      if (!open) ctx.moveTo(X(c.x0), Y(v)); else ctx.lineTo(X(c.x0), Y(v));
      ctx.lineTo(X(c.x1), Y(v));
      open = true;
    }
    ctx.stroke();
  };
  path((c) => c.total, css(pal.muted), 1);
  path((c) => (c.cached >= 0 ? Math.min(c.cached, c.total) : null), css(pal.text), 2);
  const early = new Set(vol.callouts.map((k) => k.x));
  for (const k of vol.callouts.slice(0, 3)) { // a red frame round what was sent anew
    const c = vol.columns.find((v) => v.x0 === k.x);
    if (!c || c.x1 < view.x0 || c.x0 > view.x1) continue;
    ctx.strokeStyle = css(pal.bad);
    ctx.lineWidth = 2;
    ctx.strokeRect(X(c.x0) - 1, Y(c.total), Math.max(3, X(c.x1) - X(c.x0)) + 2, Y(c.div) - Y(c.total));
  }
  for (const c of vol.columns) {
    if (c.div == null || c.x1 < view.x0 || c.x0 > view.x1) continue;
    const bad = early.has(c.x0);
    ctx.strokeStyle = bad ? css(pal.bad) : css(pal.muted);
    ctx.lineWidth = bad ? 3 : 1;
    ctx.beginPath();
    ctx.moveTo(X(c.x0), Y(c.div));
    ctx.lineTo(Math.max(X(c.x1), X(c.x0) + 2), Y(c.div));
    ctx.stroke();
  }
  // compactions, the selection
  ctx.setLineDash([4, 3]);
  ctx.strokeStyle = css(pal.muted);
  ctx.lineWidth = 1;
  for (const m of vol.marks) if (m.kind === 'compaction') { ctx.beginPath(); ctx.moveTo(Math.round(X(m.x)) + 0.5, plot.t); ctx.lineTo(Math.round(X(m.x)) + 0.5, plot.t + ph); ctx.stroke(); }
  ctx.setLineDash([]);
  if (st.sel >= 0) {
    ctx.strokeStyle = css(pal.accent);
    ctx.lineWidth = 2;
    ctx.strokeRect(X(st.sel), plot.t + 1, Math.max(2, X(st.sel + 1) - X(st.sel)), ph - 2);
  }
  ctx.restore();
  ctx.strokeStyle = css(pal.strong);
  ctx.lineWidth = 1;
  ctx.strokeRect(plot.l + 0.5, plot.t + 0.5, pw - 1, ph - 1);
  return {
    plot: { ...plot, pw, ph },
    toScreen: (x, y) => [X(x), Y(y)],
    fromScreen: (sx, sy) => [view.x0 + (sx - plot.l) / kx, (plot.t + ph - sy) / ky],
  };
}

/** The labels of the 2D drawing (in screen space: project is the identity). */
export function labels2d(vol, st, words, map, view) {
  const out = [];
  const { plot } = map;
  const span = view.x1 - view.x0;
  const xs = niceStep(span / Math.max(2, plot.pw / 90));
  for (let i = Math.ceil(view.x0 / xs) * xs; i < view.x1; i += xs) {
    const [sx] = map.toScreen(i + 0.5, 0);
    out.push({ p: [sx, plot.t + plot.ph + 11, 0.5], text: String(words.callAt(i)), cls: 'tick', anchor: 'c', prio: 1 });
  }
  const step = niceStep(view.y1 / 5);
  for (let t = 0; t <= view.y1; t += step) { const [, sy] = map.toScreen(0, t); out.push({ p: [plot.l - 6, sy, 0.5], text: fmtTok(t), cls: 'tick', anchor: 'r', prio: 1 }); }
  for (const m of vol.marks) {
    if (m.x < view.x0 || m.x > view.x1) continue;
    const [sx] = map.toScreen(m.x, 0);
    out.push({ p: [sx, plot.t - 12, 0.5], text: m.text, cls: 'mark', anchor: 'c', prio: m.kind === 'compaction' ? 5 : 3 });
  }
  for (const k of vol.callouts.slice(0, 3)) {
    if (k.x < view.x0 || k.x > view.x1) continue;
    const [sx, sy] = map.toScreen(k.x + 1, k.div);
    out.push({ p: [sx, sy, 0.5], text: words.callout(k), cls: 'bad', anchor: 'l', dx: 6, prio: 8 });
  }
  for (const m of markSpots(vol, st)) {
    if (m.x < view.x0 || m.x > view.x1 + 1) continue;
    const [sx, sy] = map.toScreen(m.x, m.y);
    const right = sx > plot.l + plot.pw - 260; // near the right edge: the text sits left of the point
    out.push({ p: [sx, sy, 0.5], text: m.text, cls: m.sev === 'bad' ? 'bad' : 'warn', anchor: right ? 'r' : 'l', dx: right ? -6 : 6, prio: 7 });
  }
  return out;
}
