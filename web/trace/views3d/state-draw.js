/**
 * trace/views3d/state-draw.js — the state path drawn: as WebGL2 layers (3D),
 * on a canvas 2D (the path in two dimensions; the recurrence plot), from the
 * states' projection (state-model.js embed) and their similarity matrix.
 */
import { packer } from '../gl/renderer.js';
import { rgba8, mix, css } from '../gl/colors.js';
import { niceStep } from './lod.js';

const sevColor = (pal, sev) => (sev === 'bad' ? pal.bad : sev === 'warn' ? pal.warn : pal.accent);

/** Each item's colour: the main run from blue to magenta over time, other runs yellow. */
export function itemColors(m, pal) {
  const out = new Array(m.N);
  const main = m.runOf.length ? 0 : 0;
  let last = 0;
  for (let i = 0; i < m.N; i++) if (m.runOf[i] === main) last = i;
  for (let i = 0; i < m.N; i++) out[i] = m.runOf[i] === main ? mix(pal.blue, pal.magenta, last ? i / last : 0) : pal.yellow;
  return out;
}

/** World positions of the items: the projection, each axis by its share of the spread. */
export function positions(m, emb) {
  const s = emb.vals.map((v) => Math.sqrt(Math.max(v, 1e-9) / Math.max(emb.vals[0], 1e-9)));
  const P = new Float32Array(m.N * 3);
  for (let i = 0; i < m.N; i++) for (let c = 0; c < 3; c++) P[i * 3 + c] = emb.xyz[i * 3 + c] * (c === 0 ? 1.2 : 0.9) * s[c];
  return P;
}

/** The GL layers of the path. `st`: {sel (item), marks: Map item → {sev}}. */
export function pathLayers(m, P, pal, st) {
  const cols = itemColors(m, pal);
  const big = m.N > 2000;
  const pts = packer('point', m.N), path = packer('line', m.N), jumps = packer('line', 32), rings = packer('point', 64), sel = packer('point', 2);
  const inRepeat = new Uint8Array(m.N);
  for (const x of st.repeats || []) for (let i = x.a + 1; i <= x.b; i++) inRepeat[i] = 1;
  const lastOf = new Map();
  for (let i = 0; i < m.N; i++) {
    const r = m.runOf[i];
    pts.push(P[i * 3], P[i * 3 + 1], P[i * 3 + 2], big ? 4 : 7, 0, rgba8(cols[i]));
    const j = lastOf.get(r);
    if (j != null) {
      const seg = [P[j * 3], P[j * 3 + 1], P[j * 3 + 2], P[i * 3], P[i * 3 + 1], P[i * 3 + 2]];
      if (m.after[i]) jumps.push(...seg, 1.5, rgba8(pal.muted, 0.8));
      else if (inRepeat[i]) jumps.push(...seg, 5, rgba8(pal.warn));
      else path.push(...seg, big ? 1 : 2, rgba8(mix(cols[i], pal.bg, 0.25), 0.85));
    }
    lastOf.set(r, i);
    const mk = st.marks?.get(i);
    if (mk) rings.push(P[i * 3], P[i * 3 + 1], P[i * 3 + 2], big ? 12 : 16, 2, rgba8(sevColor(pal, mk.sev)));
  }
  if (st.sel >= 0) sel.push(P[st.sel * 3], P[st.sel * 3 + 1], P[st.sel * 3 + 2], 22, 2, rgba8(pal.focus));
  // a floor grid under the cloud, for depth
  const grid = packer('line', 32);
  const lo = [Infinity, Infinity, Infinity], hi = [-Infinity, -Infinity, -Infinity];
  for (let i = 0; i < m.N; i++) for (let d = 0; d < 3; d++) { lo[d] = Math.min(lo[d], P[i * 3 + d]); hi[d] = Math.max(hi[d], P[i * 3 + d]); }
  if (m.N) {
    const y = lo[1] - 0.08;
    for (let g = 0; g <= 8; g++) {
      const tx = lo[0] + (hi[0] - lo[0]) * g / 8, tz = lo[2] + (hi[2] - lo[2]) * g / 8;
      grid.push(tx, y, lo[2], tx, y, hi[2], 1, rgba8(pal.border));
      grid.push(lo[0], y, tz, hi[0], y, tz, 1, rgba8(pal.border));
    }
  }
  return {
    grid: { kind: 'line', data: grid.data(), count: grid.count, order: 0, pickable: false, blend: true },
    path: { kind: 'line', data: path.data(), count: path.count, order: 1, pickable: false, blend: true },
    jumps: { kind: 'line', data: jumps.data(), count: jumps.count, order: 2, pickable: false, blend: true },
    pts: { kind: 'point', data: pts.data(), count: pts.count, order: 3, pickPad: 6, blend: true },
    rings: { kind: 'point', data: rings.data(), count: rings.count, order: 4, pickable: false, blend: true },
    sel: { kind: 'point', data: sel.data(), count: sel.count, order: 5, pickable: false, blend: true, depthTest: false },
  };
}

/** Labels of the path: its ends, compactions, findings, the selection. `toP(i)` → the point to place at. */
export function pathLabels(m, st, words, toP) {
  const out = [];
  if (!m.N) return out;
  out.push({ p: toP(0), text: `start: ${words.item(0)}`, cls: 'node', anchor: 'l', dx: 10, prio: 6 });
  out.push({ p: toP(m.N - 1), text: `end: ${words.item(m.N - 1)}`, cls: 'node', anchor: 'l', dx: 10, prio: 6 });
  for (let i = 0; i < m.N; i++) if (m.after[i]) out.push({ p: toP(i), text: `after a compaction: ${words.item(i)}`, cls: 'mark', anchor: 'l', dx: 10, prio: 5 });
  for (const f of st.findingSpots || []) out.push({ p: toP(f.i), text: f.title, cls: f.sev === 'bad' ? 'bad' : 'warn', anchor: 'r', dx: -12, prio: 7 });
  for (const x of st.repeats || []) out.push({ p: toP(x.b), text: `${words.item(x.a)} to ${m.items[x.b].n}: ${x.text}`, cls: 'warn', anchor: 'l', dx: 12, prio: 8 });
  const runsSeen = new Set([m.runOf[0]]);
  for (let i = 0; i < m.N; i++) if (!runsSeen.has(m.runOf[i])) { runsSeen.add(m.runOf[i]); out.push({ p: toP(i), text: `run ${m.runs[m.runOf[i]]}`, cls: 'mark', anchor: 'l', dx: 10, prio: 5 }); }
  if (st.sel >= 0) out.push({ p: toP(st.sel), text: words.item(st.sel), cls: 'sel', anchor: 'l', dx: 14, dy: -14, prio: 9, always: true });
  return out;
}

/** The 2D path on a canvas: the first two components. Returns the mapping. */
export function drawPath2d(ctx, w, h, m, P, pal, st, view) {
  ctx.fillStyle = css(pal.bg);
  ctx.fillRect(0, 0, w, h);
  const pad = 40;
  const s = Math.min(w - 2 * pad, h - 2 * pad) / 2.8 * view.zoom;
  const cx = w / 2 + view.px, cy = h / 2 + view.py;
  const X = (i) => cx + P[i * 3] * s, Y = (i) => cy - P[i * 3 + 1] * s;
  const cols = itemColors(m, pal).map((c) => css(c));
  ctx.strokeStyle = css(pal.border);
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(pad / 2, cy); ctx.lineTo(w - pad / 2, cy); ctx.moveTo(cx, pad / 2); ctx.lineTo(cx, h - pad / 2);
  ctx.stroke();
  const lastOf = new Map();
  for (let i = 0; i < m.N; i++) {
    const r = m.runOf[i], j = lastOf.get(r);
    if (j != null) {
      const rep = (st.repeats || []).some((x) => i > x.a && i <= x.b);
      ctx.strokeStyle = m.after[i] ? css(pal.muted) : rep ? css(pal.warn) : cols[i];
      ctx.lineWidth = m.after[i] ? 1 : rep ? 5 : m.N > 2000 ? 0.8 : 1.6;
      ctx.setLineDash(m.after[i] ? [4, 3] : []);
      ctx.beginPath(); ctx.moveTo(X(j), Y(j)); ctx.lineTo(X(i), Y(i)); ctx.stroke();
    }
    lastOf.set(r, i);
  }
  ctx.setLineDash([]);
  const rad = m.N > 2000 ? 1.8 : 3.2;
  for (let i = 0; i < m.N; i++) { ctx.fillStyle = cols[i]; ctx.beginPath(); ctx.arc(X(i), Y(i), rad, 0, Math.PI * 2); ctx.fill(); }
  for (const [i, mk] of st.marks || []) { ctx.strokeStyle = css(sevColor(pal, mk.sev)); ctx.lineWidth = 2; ctx.beginPath(); ctx.arc(X(i), Y(i), rad + 5, 0, Math.PI * 2); ctx.stroke(); }
  if (st.sel >= 0) { ctx.strokeStyle = css(pal.focus); ctx.lineWidth = 2.5; ctx.beginPath(); ctx.arc(X(st.sel), Y(st.sel), rad + 8, 0, Math.PI * 2); ctx.stroke(); }
  return { toScreen: (i) => [X(i), Y(i), 0.5], nearest(px, py) {
    let best = -1, bd = 14 * 14;
    for (let i = 0; i < m.N; i++) { const dx = X(i) - px, dy = Y(i) - py, d = dx * dx + dy * dy; if (d < bd) { bd = d; best = i; } }
    return best;
  } };
}

/** A 256-step colour ramp for similarity: the panel, through the accent, to the text colour. */
export function ramp(pal) {
  const lut = new Uint8ClampedArray(256 * 4);
  for (let v = 0; v < 256; v++) {
    const t = v / 255;
    const c = t < 0.6 ? mix(pal.bg, pal.accent, t / 0.6) : mix(pal.accent, pal.text, (t - 0.6) / 0.4);
    lut.set([c[0] * 255, c[1] * 255, c[2] * 255, 255], v * 4);
  }
  return lut;
}

/**
 * The recurrence plot on a canvas 2D: rec {B, a, b, cells}; similarity below
 * `lo` is the background. Returns the mapping (screen ↔ items).
 */
export function drawRec(ctx, w, h, rec, pal, st, words, lo = 0.3) {
  ctx.fillStyle = css(pal.bg);
  ctx.fillRect(0, 0, w, h);
  const pad = { l: 56, t: 24, r: 16, b: 24 };
  const side = Math.max(40, Math.min(w - pad.l - pad.r, h - pad.t - pad.b));
  const ox = pad.l, oy = pad.t;
  const lut = st.lut;
  const img = new ImageData(rec.B, rec.B);
  for (let i = 0; i < rec.B * rec.B; i++) {
    const v = Math.max(0, Math.min(1, (rec.cells[i] - lo) / (1 - lo)));
    const k = Math.round(v * 255) * 4;
    img.data[i * 4] = lut[k]; img.data[i * 4 + 1] = lut[k + 1]; img.data[i * 4 + 2] = lut[k + 2]; img.data[i * 4 + 3] = 255;
  }
  const off = st.offscreen || (st.offscreen = offscreen(rec.B));
  off.width = rec.B; off.height = rec.B;
  off.getContext('2d').putImageData(img, 0, 0);
  ctx.imageSmoothingEnabled = false;
  ctx.drawImage(off, ox, oy, side, side);
  const span = rec.b - rec.a;
  const toS = (i) => ox + ((i - rec.a) / span) * side; // across
  const toY = (i) => oy + ((i - rec.a) / span) * side; // down
  ctx.strokeStyle = css(pal.strong);
  ctx.lineWidth = 1;
  ctx.strokeRect(ox - 0.5, oy - 0.5, side + 1, side + 1);
  // compactions and run changes
  // compactions and runs apart: lines across while there are few in view, ticks on the edges past that
  const cuts = (st.cuts || []).filter((i) => i > rec.a && i < rec.b);
  ctx.strokeStyle = css(pal.muted);
  ctx.lineWidth = 1;
  if (cuts.length <= 24) ctx.setLineDash([4, 3]);
  for (const i of cuts) {
    const s = Math.round(toS(i)) + 0.5, t = Math.round(toY(i)) + 0.5;
    ctx.beginPath();
    if (cuts.length <= 24) { ctx.moveTo(s, oy); ctx.lineTo(s, oy + side); ctx.moveTo(ox, t); ctx.lineTo(ox + side, t); } else { ctx.moveTo(s, oy + side); ctx.lineTo(s, oy + side + 5); ctx.moveTo(ox - 5, t); ctx.lineTo(ox, t); }
    ctx.stroke();
  }
  ctx.setLineDash([]);
  // findings as brackets on the top edge
  for (const f of st.findingSpans || []) {
    if (f.b < rec.a || f.a > rec.b) continue;
    ctx.strokeStyle = css(sevColor(pal, f.sev));
    ctx.lineWidth = 3;
    ctx.beginPath(); ctx.moveTo(toS(Math.max(f.a, rec.a)), oy - 4); ctx.lineTo(Math.max(toS(Math.max(f.a, rec.a)) + 3, toS(Math.min(f.b + 1, rec.b))), oy - 4); ctx.stroke();
  }
  if (st.sel >= rec.a && st.sel < rec.b) {
    ctx.strokeStyle = css(pal.focus);
    ctx.lineWidth = 1.5;
    const s = toS(st.sel + 0.5), t = toY(st.sel + 0.5);
    ctx.beginPath(); ctx.moveTo(s, oy); ctx.lineTo(s, oy + side); ctx.moveTo(ox, t); ctx.lineTo(ox + side, t); ctx.stroke();
  }
  const labels = [];
  const step = niceStep(span / 8);
  for (let i = Math.ceil(rec.a / step) * step; i < rec.b; i += step) {
    labels.push({ p: [toS(i + 0.5), oy + side + 11, 0.5], text: words.num(i), cls: 'tick', anchor: 'c', prio: 1 });
    labels.push({ p: [ox - 6, toY(i + 0.5), 0.5], text: words.num(i), cls: 'tick', anchor: 'r', prio: 1 });
  }
  for (const f of st.findingSpans || []) if (f.a >= rec.a && f.a < rec.b) labels.push({ p: [toS(f.a), oy - 12, 0.5], text: f.title, cls: f.sev === 'bad' ? 'bad' : 'warn', anchor: 'l', prio: 6 });
  for (const x of st.repeats || []) {
    if (x.b < rec.a || x.a >= rec.b) continue;
    const a = toS(Math.max(x.a, rec.a)), b = toS(Math.min(x.b + 1, rec.b)), ay = toY(Math.max(x.a, rec.a));
    ctx.strokeStyle = css(pal.warn);
    ctx.lineWidth = 2;
    ctx.strokeRect(a - 3, ay - 3, Math.max(4, b - a) + 6, Math.max(4, b - a) + 6);
    labels.push({ p: [b + 8, ay + (b - a) / 2, 0.5], text: `${words.item(x.a)} to ${words.num(x.b)}: ${x.text}`, cls: 'warn', anchor: 'l', prio: 8 });
  }
  return {
    labels,
    side, ox, oy,
    at(px, py) {
      if (px < ox || py < oy || px >= ox + side || py >= oy + side) return null;
      return [Math.floor(rec.a + ((py - oy) / side) * span), Math.floor(rec.a + ((px - ox) / side) * span)]; // [row, column]
    },
  };
}

/** An offscreen canvas for the plot's image (a DOM canvas where OffscreenCanvas is missing). */
function offscreen(n) {
  if (typeof OffscreenCanvas === 'function') return new OffscreenCanvas(n, n);
  const c = document.createElement('canvas');
  c.width = c.height = n;
  return c;
}
