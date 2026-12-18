/**
 * trace/views/graph-main.js — the graph's main lane, the context (split
 * from graph-draw.js, which draws the other lanes and calls this one), and
 * the painting helpers both share.
 *
 * A column per call, its height the prompt's tokens, stacked by group in
 * the order a provider reads the prompt (STACK: the system prompt at the
 * bottom, the tool definitions, the conversation above); wide enough, a
 * column is its recipe, each part a segment in that order. The prompt cache over it (model/cache.js, D366),
 * across the whole width of every column: the cached part muted and
 * hatched under a line (the provider's count), the new input above it at
 * full colour, a miss's span — what could have been cached and was not —
 * in caution stripes of the warn colour, what a break made the call send
 * again in stripes of the danger colour, and a mark above the column for
 * each (● a miss, ◆ a break, ○ a drop whose two requests are still being
 * read), with its words where there is room. A compaction is a fold where every group's band flows from the
 * stack before to the stack after; an error a red cap.
 *
 * The token axis has a scale the person controls (G.vz: k the
 * magnification, v0 the bottom of the view as a share of the axis, linear
 * or logarithmic): the ticks follow it.
 */
import { GROUPS, groupOf } from '../model/index.js';
import { representatives } from '../model/lod.js';
import { promptOrder } from '../model/order.js';
import { tok } from '../words.js';

/**
 * The groups of a column's stack, bottom to top, in the order a provider
 * reads a request (model/order.js): the system prompt (its sections, the
 * instruction files, the summaries), the tool definitions, then the
 * conversation — so the cached part, a prefix of that order, is the
 * column's bottom. (The body's order differs: our engine's chat request
 * sends the tools after the messages.) A reminder, grouped with the system
 * prompt, really sits at the conversation's end: a few tokens drawn low.
 */
export const STACK = Object.freeze(['sys', 'instr', 'summary', 'tools', 'stub', 'user', 'asst', 'result', 'media', 'other']);

/** px of a unit. */
export const px = (G, u) => G.plot.x0 + (u - G.view.u0) * G.view.k;

/** Words over the drawing: on a patch of the lane's colour so they stay legible. */
export function tag(ctx, C, text, x, y, col) {
  const w = ctx.measureText(text).width;
  ctx.fillStyle = C.code;
  ctx.globalAlpha = 0.85;
  ctx.fillRect(x - 2, y - 1, w + 4, 16);
  ctx.globalAlpha = 1;
  ctx.fillStyle = col;
  ctx.fillText(text, x, y);
}

/** Text cut with an ellipsis to fit w px. */
export function fit(ctx, text, w) {
  if (ctx.measureText(text).width <= w) return text;
  let lo = 0, hi = text.length;
  while (lo < hi) { const m = (lo + hi + 1) >> 1; if (ctx.measureText(`${text.slice(0, m)}…`).width <= w) lo = m; else hi = m - 1; }
  return lo ? `${text.slice(0, lo)}…` : '';
}

/** The lane's band the token axis spans: the top 16 px hold labels and the cache's marks. */
const BAND = 16;

/**
 * The token axis of a lane: Y(tokens) → px, with the person's vertical
 * scale (G.vz), and its inverse. `top` is the token count the whole axis
 * spans at k = 1.
 */
export function makeY(G, l, top) {
  const y0 = l.y + BAND, base = l.y + l.h - 2, span = base - y0;
  const vz = G.vz || { k: 1, v0: 0 };
  const log = !!G.opts.log, lm = Math.log10(1 + Math.max(1, top));
  const f = log ? (t) => Math.log10(1 + Math.max(0, t)) / lm : (t) => Math.max(0, t) / Math.max(1, top);
  const inv = log ? (v) => 10 ** (v * lm) - 1 : (v) => v * Math.max(1, top);
  const Y = (t) => base - (f(t) - vz.v0) * vz.k * span;
  Y.inv = (y) => inv(vz.v0 + (base - y) / (vz.k * span));
  Y.lo = inv(vz.v0); Y.hi = inv(vz.v0 + 1 / vz.k);
  Y.base = base; Y.top = y0;
  return Y;
}

/** Ticks over [lo, hi]: about n nice steps (linear), or the powers of ten and their 2 and 5 (logarithmic). */
export function ticksOf(G, Y, n = 4) {
  const lo = Math.max(0, Y.lo), hi = Y.hi;
  if (hi <= lo) return [];
  if (G.opts.log) {
    const out = [];
    for (let p = 1; p <= hi * 10; p *= 10) for (const m of [1, 2, 5]) { const t = p * m; if (t >= lo && t <= hi && (m === 1 || hi / Math.max(1, lo) < 300)) out.push(t); }
    return out;
  }
  const raw = (hi - lo) / n, p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((m) => m * p).find((s) => s >= raw) || p * 10;
  const out = [];
  for (let t = Math.max(step, Math.ceil(lo / step) * step); t <= hi * 1.001; t += step) out.push(t);
  return out;
}

export const groupTok = (M, g, n) => {
  if (!n) return 0;
  if (!M.hasGroups) return g === 'sys' ? Math.max(0, M.calls.num('in', n)) : 0;
  if (g !== 'other') return Math.max(0, M.calls.group(g, n));
  let s = 0;
  for (const x of GROUPS) if (x !== 'other') s += Math.max(0, M.calls.group(x, n));
  return Math.max(0, M.calls.num('in', n) - s);
};

/** The tokens the top of the axis spans at k = 1: the largest prompt, or the window or budget when close above it. */
export function axisTop(M) {
  const max = Math.max(M.maxIn, 1);
  const yMax = M.window && M.window <= max * 1.3 ? M.window : M.budget && M.budget <= max * 1.4 ? Math.max(max, M.budget) : max;
  return yMax * 1.04;
}

export function drawMain(G, l) {
  const { ctx, C, M } = G;
  const Y = makeY(G, l, axisTop(M));
  G.Y = (t, lane) => (lane === l ? Y(t) : 0);
  G.Yl = Y;
  G.yTicks = ticksOf(G, Y);
  const base = Y.base;
  ctx.fillStyle = C.code;
  ctx.fillRect(G.plot.x0, l.y, G.plot.w, l.h);
  // turns: every other one a shade lighter, when they are wide enough to see
  const tw = M.turns.length ? (M.x.total / M.turns.length) * G.view.k : 0; // a turn's mean width, px
  if (tw >= 8 && G.M.x.mode === 'calls') {
    ctx.fillStyle = C.panel;
    M.turns.forEach((t, i) => { if (i % 2) { const a = px(G, M.x.u0(t.from)), b = px(G, M.x.u1(t.to)); if (b >= G.plot.x0 && a <= G.plot.x0 + G.plot.w) ctx.fillRect(a, l.y, b - a, l.h); } });
  }
  // the token grid
  ctx.strokeStyle = C.border;
  ctx.lineWidth = 1;
  ctx.beginPath();
  for (const t of G.yTicks) { const y = Math.round(Y(t)) + 0.5; if (y < Y.top) continue; ctx.moveTo(G.plot.x0, y); ctx.lineTo(G.plot.x0 + G.plot.w, y); }
  ctx.stroke();
  // the stacks, clipped to the axis's band (a stack taller than the view runs out of it)
  ctx.save();
  ctx.beginPath(); ctx.rect(G.plot.x0, Y.top, G.plot.w, l.y + l.h - Y.top); ctx.clip();
  const reps = repsOfRun(G, M.rootIx);
  G.reps = reps.length;
  const k = G.view.k;
  const recipes = G.recipes;
  const paths = STACK.map(() => new Path2D());
  const faint = STACK.map(() => new Path2D()); // calls made for something else than the run's turns (the summariser, the titler): drawn faint
  const turnIx = new Set(['turn', 'harness'].map((w) => M.calls.words('purpose').indexOf(w)).filter((i) => i >= 0));
  const errP = new Path2D(), hitP = new Path2D();
  const veil = new Path2D(), edge = new Path2D(), line = new Path2D();
  let lineOn = false;
  const segs = [];
  for (const n of reps) {
    const a = px(G, M.x.u0(n));
    let w = Math.max(1, (M.x.u1(n) - M.x.u0(n)) * k);
    if (w > 3) w -= 1;
    if (a + w < G.plot.x0 || a > G.plot.x0 + G.plot.w) continue;
    const inn = M.calls.num('in', n);
    const rc = recipes?.get(n);
    if (rc && w >= 10) segs.push([n, a, w, rc]);
    else if (M.hasGroups) {
      const into = turnIx.size && !turnIx.has(M.calls.ixOf('purpose', n)) ? faint : paths;
      let cum = 0, y0 = base;
      for (let gi = 0; gi < STACK.length; gi++) {
        // `other` last: the group's own parts and the JSON around every part (in − the rest)
        const t = STACK[gi] === 'other' ? Math.max(0, inn - cum) : Math.max(0, M.calls.group(STACK[gi], n));
        if (t <= 0) continue;
        cum += t;
        const y1 = Y(cum);
        if (y0 - y1 >= 0.35) into[gi].rect(a, y1, w, y0 - y1);
        y0 = y1;
      }
    } else if (inn > 0) paths[0].rect(a, Y(inn), w, base - Y(inn));
    // the cache: the cached part veiled over the column's whole width, a line where it ends (not known: neither)
    const cached = M.calls.num('cached', n);
    if (cached >= 0) {
      const y = Y(cached);
      if (cached > 0) veil.rect(a, y, w, base - y);
      if (w >= 3) { edge.moveTo(a, Math.round(y) + 0.5); edge.lineTo(a + w, Math.round(y) + 0.5); }
      else if (lineOn) { line.lineTo(a, y); line.lineTo(a + w, y); } else { line.moveTo(a, y); line.lineTo(a + w, y); lineOn = true; }
    } else lineOn = false;
    const st = M.calls.str('status', n);
    if (st === 'error' || st === 'cancelled') errP.rect(a, Y(Math.max(inn, 0)) - 4, w, 4);
    if (G.search && G.search[n]) hitP.rect(a, base + 0, w, 2);
  }
  STACK.forEach((g, gi) => { ctx.fillStyle = C.g[g]; ctx.fill(paths[gi]); });
  ctx.globalAlpha = 0.4;
  STACK.forEach((g, gi) => { ctx.fillStyle = C.g[g]; ctx.fill(faint[gi]); });
  ctx.globalAlpha = 1;
  for (const s of segs) drawRecipe(G, l, Y, base, ...s);
  // cached: muted and hatched; the new input above it keeps its full colour
  ctx.fillStyle = C.bg; ctx.globalAlpha = 0.55; ctx.fill(veil); ctx.globalAlpha = 1;
  if (G.pat?.cached) { ctx.fillStyle = G.pat.cached; ctx.fill(veil); }
  ctx.strokeStyle = C.text; ctx.lineWidth = 1.5; ctx.globalAlpha = 0.9;
  ctx.stroke(edge);
  ctx.stroke(line);
  ctx.globalAlpha = 1; ctx.lineWidth = 1;
  drawCacheSpans(G, Y, base);
  ctx.restore();
  ctx.fillStyle = C.danger;
  ctx.fill(errP);
  ctx.fillStyle = C.accent;
  ctx.fill(hitP);
  drawCacheMarks(G, l);
  // the window and the budget
  ctx.setLineDash([4, 4]);
  ctx.font = G.F.meta;
  ctx.textBaseline = 'bottom';
  for (const [v, label, col] of [[M.window, `window ${tok(M.window)}`, C.danger], [M.budget, `budget ${tok(M.budget)}`, C.muted]]) {
    if (!v || v > Y.hi || v < Y.lo) continue;
    const y = Math.round(Y(v)) + 0.5;
    ctx.strokeStyle = col;
    ctx.beginPath(); ctx.moveTo(G.plot.x0, y); ctx.lineTo(G.plot.x0 + G.plot.w, y); ctx.stroke();
    ctx.textBaseline = 'top';
    tag(ctx, C, label, G.plot.x0 + 4, y + 2, col);
  }
  ctx.setLineDash([]);
  drawFolds(G, l, Y, base);
  // a switch of model or wire: a line through the context
  ctx.strokeStyle = C.accent;
  ctx.setLineDash([2, 3]);
  const ends = [-Infinity, -Infinity];
  for (const e of M.events) {
    if (e.s.kind !== 'switch') continue;
    const x = Math.round(px(G, e.u)) + 0.5;
    if (x < G.plot.x0 || x > G.plot.x0 + G.plot.w) continue;
    ctx.beginPath(); ctx.moveTo(x, l.y + 14); ctx.lineTo(x, base); ctx.stroke();
    ctx.fillStyle = C.accent;
    ctx.textBaseline = 'top';
    const label = `${e.s.reason}: ${e.s.from} → ${e.s.to}`;
    const w = ctx.measureText(label).width;
    const lx = Math.min(x + 4, G.plot.x0 + G.plot.w - w - 4);
    // the top row also holds the cache's marks: a label there must not cover one
    const row = ends.findIndex((end, r) => x + 4 > end + 8 && (r > 0 || !(G.markSpans || []).some(([a, b]) => a < lx + w + 4 && b > lx - 4)));
    if (row < 0) continue;
    tag(ctx, C, label, lx, l.y + 2 + row * 16, C.accent);
    ends[row] = lx + w;
  }
  ctx.setLineDash([]);
}

/** A call's column on the axis: [x, w], or null out of view. */
function colOf(G, n) {
  const M = G.M;
  const a = px(G, M.x.u0(n));
  let w = Math.max(1, (M.x.u1(n) - M.x.u0(n)) * G.view.k);
  if (w > 3) w -= 1;
  return a + w < G.plot.x0 || a > G.plot.x0 + G.plot.w ? null : [a, w];
}

/** A miss's span (could → cached) in warn stripes; what a break sent again (could → the call before's prompt) in danger stripes, its line at the change. */
function drawCacheSpans(G, Y, base) {
  const { ctx, C } = G;
  const L = G.cache;
  if (!L) return;
  const miss = new Path2D(), lost = new Path2D(), cut = new Path2D();
  for (const v of L.notable()) {
    const c = colOf(G, v.n);
    if (!c) continue;
    const [a, w] = c;
    if (v.kind === 'miss' && v.cached !== null) { const y0 = Y(v.cached), y1 = Y(v.could); if (y0 - y1 >= 1) miss.rect(a, y1, w, y0 - y1); }
    else if (v.kind === 'break' && v.exact) {
      const y0 = Y(v.could), y1 = Y(v.could + v.lost);
      if (y0 - y1 >= 1) lost.rect(a, y1, w, y0 - y1);
      cut.rect(a, Math.round(y0) - 1, w, 2);
    }
  }
  ctx.fillStyle = G.pat?.miss || C.warn; ctx.fill(miss);
  ctx.strokeStyle = C.warn; ctx.lineWidth = 1; ctx.stroke(miss);
  ctx.fillStyle = G.pat?.lost || C.danger; ctx.fill(lost);
  ctx.fillStyle = C.danger; ctx.fill(cut);
}

/**
 * The marks above the columns, in the lane's top band: ● a miss (the warn
 * colour), ◆ a break (the danger colour), ○ a drop whose two requests are
 * still being read; with their words and tokens where there is room. Each
 * selects its call (a break: the part where it broke, the request opens
 * there).
 */
function drawCacheMarks(G, l) {
  const { ctx, C } = G;
  const L = G.cache;
  if (!L) return;
  const y = l.y + 7;
  const list = [];
  G.markSpans = [];
  let last = -Infinity;
  for (const v of L.notable()) {
    const c = colOf(G, v.n);
    if (!c) continue;
    const x = Math.round(c[0] + c[1] / 2);
    if (x - last < 9) continue; // crowded: one mark where they meet; the hover and the inspector say the rest
    last = x;
    list.push([x, v]);
  }
  ctx.font = G.F.meta;
  ctx.textBaseline = 'middle';
  list.forEach(([x, v], i) => {
    const col = v.kind === 'break' ? C.danger : v.kind === 'miss' ? C.warn : C.muted;
    ctx.beginPath();
    if (v.kind === 'break') { ctx.moveTo(x, y - 6); ctx.lineTo(x + 6, y); ctx.lineTo(x, y + 6); ctx.lineTo(x - 6, y); ctx.closePath(); }
    else ctx.arc(x, y, 5, 0, Math.PI * 2);
    if (v.kind === 'drop') { ctx.strokeStyle = col; ctx.lineWidth = 1.5; ctx.stroke(); }
    else { ctx.fillStyle = col; ctx.fill(); ctx.strokeStyle = G.cur === v.n ? C.focus : C.bg; ctx.lineWidth = G.cur === v.n ? 2 : 1; ctx.stroke(); }
    ctx.lineWidth = 1;
    const words = v.kind === 'miss' ? `miss ${tok(v.missed)}` : v.kind === 'break' ? `break ${tok(v.lost)}` : 'reading';
    const room = (i + 1 < list.length ? list[i + 1][0] - 10 : G.plot.x0 + G.plot.w) - (x + 9);
    let x1 = x + 7;
    if (ctx.measureText(words).width + 4 <= room) { ctx.textBaseline = 'top'; tag(ctx, C, words, x + 9, l.y, col); ctx.textBaseline = 'middle'; x1 = x + 11 + ctx.measureText(words).width; }
    const part = v.kind === 'break' && v.part;
    G.hits.push({ x0: x - 7, y0: l.y, x1, y1: l.y + BAND, ref: part ? `part:${v.part}` : `call:${v.n}`, kind: 'cache', n: v.n, item: v, prio: 3 });
    G.markSpans.push([x - 7, x1]);
  });
}

/** A column drawn as its recipe: each part entry a segment, in the order the provider reads them (model/order.js). */
function drawRecipe(G, l, Y, base, n, a, w, call) {
  const { ctx, C } = G;
  let cum = 0, y0 = base;
  const cached = call.usage?.cached ?? 0;
  // the JSON around the parts: the literals' tokens in proportion to their bytes, drawn in their place
  let litBytes = 0;
  const recipe = call.request.recipe;
  for (const e of recipe) if (!e.h) litBytes += e.lit?.length || 0;
  const perByte = litBytes ? (call.request.litTokens || 0) / litBytes : 0;
  for (const i of promptOrder(recipe)) {
    const e = recipe[i];
    if (!e.h) {
      cum += (e.lit?.length || 0) * perByte;
      const y1 = Y(cum);
      if (y0 - y1 > 0) { ctx.fillStyle = C.g.other; ctx.fillRect(a, y1, w, y0 - y1); }
      y0 = y1;
      continue;
    }
    cum += e.tokens || 0;
    const y1 = Y(cum);
    const h = y0 - y1;
    if (h <= 0) continue;
    ctx.fillStyle = C.g[groupOf(e.kind)] || C.g.other;
    ctx.fillRect(a, y1, w, h);
    if (h >= 4) { ctx.fillStyle = C.code; ctx.fillRect(a, y1, w, 1); }
    if (h >= 2) G.hits.push({ x0: a, y0: y1, x1: a + w, y1: y0, ref: `part:${e.h}`, kind: 'part', n, item: e, cached: cum <= cached });
    if (G.selPart === e.h) { ctx.strokeStyle = C.focus; ctx.lineWidth = 2; ctx.strokeRect(a + 1, y1 + 1, w - 2, Math.max(1, h - 2)); ctx.lineWidth = 1; }
    y0 = y1;
  }
}

function drawFolds(G, l, Y, base) {
  const { ctx, C, M } = G;
  for (const f of M.x.folds) {
    const c = f.cmp;
    const xa = px(G, f.u0), xb = px(G, f.u1);
    if (xb < G.plot.x0 - 2 || xa > G.plot.x0 + G.plot.w + 2) continue;
    const bn = c.before || (c.after ? c.after - 1 : 0), an = c.after || 0;
    const hb = bn ? Math.max(0, M.calls.num('in', bn)) : 0, ha = an ? Math.max(0, M.calls.num('in', an)) : 0;
    const edge = c.tight ? C.danger : C.warn;
    const sel = G.selCmp === c.id;
    const inferred = c.reason === 'inferred'; // read from two requests, not seen: dashed
    if (inferred) ctx.setLineDash([4, 3]);
    if (xb - xa >= 6 && M.x.mode === 'calls') {
      // every group's band flows from the stack before to the stack after
      ctx.globalAlpha = 0.5;
      let cb = 0, ca = 0;
      for (const g of STACK) {
        const tb = groupTok(M, g, bn), ta = groupTok(M, g, an);
        if (tb <= 0 && ta <= 0) continue;
        const yb0 = Y(cb), yb1 = Y(cb + tb), ya0 = Y(ca), ya1 = Y(ca + ta);
        ctx.fillStyle = C.g[g];
        ctx.beginPath(); ctx.moveTo(xa, yb0); ctx.lineTo(xa, yb1); ctx.lineTo(xb, ya1); ctx.lineTo(xb, ya0); ctx.closePath(); ctx.fill();
        cb += tb; ca += ta;
      }
      ctx.globalAlpha = 1;
      ctx.strokeStyle = sel ? C.focus : edge;
      ctx.lineWidth = sel ? 2 : 1.5;
      ctx.beginPath(); ctx.moveTo(xa, Y(hb)); ctx.lineTo(xb, Y(ha)); ctx.stroke();
      ctx.lineWidth = 1;
      if (xb - xa >= 34) {
        ctx.fillStyle = edge;
        ctx.font = G.F.meta;
        ctx.textBaseline = 'bottom';
        const t = fit(ctx, `${inferred ? 'inferred ' : ''}−${tok(Math.max(0, hb - ha))}`, xb - xa + 40);
        ctx.fillText(t, xa, Math.max(l.y + BAND + 12, Math.min(Y(hb), Y(ha)) - 3));
      }
    } else {
      const x = Math.round((xa + xb) / 2) + 0.5;
      ctx.strokeStyle = sel ? C.focus : edge;
      ctx.lineWidth = sel ? 3 : 1;
      ctx.globalAlpha = sel ? 1 : 0.45;
      const top = Math.max(l.y + BAND + 8, Y(Math.max(hb, ha)) - 2);
      ctx.beginPath(); ctx.moveTo(x, base); ctx.lineTo(x, top); ctx.stroke();
      ctx.globalAlpha = 1;
      ctx.lineWidth = 1;
      ctx.fillStyle = sel ? C.focus : edge;
      const y = top - 1;
      ctx.beginPath(); ctx.moveTo(x - 5, y - 7); ctx.lineTo(x + 5, y - 7); ctx.lineTo(x, y); ctx.closePath(); ctx.fill();
    }
    ctx.setLineDash([]);
    G.hits.push({ x0: Math.min(xa, (xa + xb) / 2 - 5), y0: l.y + BAND, x1: Math.max(xb, (xa + xb) / 2 + 5), y1: base, ref: `cmp:${c.id}`, kind: 'cmp', item: c, prio: 1 });
  }
}

/** The calls of one run to draw (its index in the run dict), one a pixel at most. */
function repsOfRun(G, ix) {
  const { M } = G;
  const all = representatives(M.calls, M.x, G.view, G.plot.w);
  if (ix < 0 || !M.subs.length) return all;
  // where calls are denser than pixels the representative may be another run's: pick this run's largest in each pixel
  if (G.view.k >= 1) return all.filter((n) => M.calls.ixOf('run', n) === ix);
  const out = [];
  const first = M.x.callAt(G.view.u0), last = Math.min(M.calls.count, M.x.callAt(G.view.u0 + G.plot.w / G.view.k) + 1);
  let pxl = -Infinity;
  for (let n = first; n <= last; n++) {
    if (M.calls.ixOf('run', n) !== ix) continue;
    const p = Math.floor((M.x.u0(n) - G.view.u0) * G.view.k);
    if (p !== pxl) { out.push(n); pxl = p; } else if (M.calls.num('in', n) > M.calls.num('in', out[out.length - 1])) out[out.length - 1] = n;
  }
  return out;
}
