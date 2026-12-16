/**
 * trace/views/graph-draw.js — one frame of the graph on a 2D canvas: the
 * lanes of graph-model.js at the current view. Every colour is a theme
 * token read by the view (`G.C`), every font the theme's (`G.F`). Each
 * thing drawn that can be pointed at leaves a hit box in `G.hits`.
 *
 * The main lane is the context: a column per call, its height the prompt's
 * tokens, stacked by group in the prompt's order (tool definitions and the
 * system prompt at the bottom, the conversation above); the cached prefix
 * hatched from the bottom; a compaction a fold where every group's band
 * flows from the stack before to the stack after; an error a red cap.
 * Wide enough, a column is its recipe: each part a segment in order.
 */
import { GROUPS, groupOf } from '../model/index.js';
import { representatives, callTicks, timeTicks } from '../model/lod.js';
import { tok, dur, clock } from '../words.js';

const SEV_C = { bad: 'danger', warn: 'warn', info: 'info' };
const PHASE_C = { explore: 'blue', implement: 'green', verify: 'cyan', detour: 'yellow', stuck: 'red', recover: 'magenta', wait: 'subtle' };

/** px of a unit. */
const px = (G, u) => G.plot.x0 + (u - G.view.u0) * G.view.k;

export function drawFrame(G) {
  const { ctx, W, H, C } = G;
  G.hits = [];
  ctx.save();
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);
  G.laneMs = {};
  for (const l of G.lanes) {
    const t0 = performance.now();
    ctx.save();
    if (l.id !== 'mini' && l.id !== 'axis') { ctx.beginPath(); ctx.rect(G.plot.x0, l.y, G.plot.w, l.h); ctx.clip(); }
    switch (l.id) {
      case 'phases': drawPhases(G, l); break;
      case 'findings': drawFindings(G, l); break;
      case 'main': if (G.M.calls.count) drawMain(G, l); else drawUsage(G, l); break;
      case 'sessions': drawSessions(G, l); break;
      case 'turns': drawTurns(G, l); break;
      case 'tools': drawTools(G, l); break;
      case 'events': drawEvents(G, l); break;
      case 'dim': drawDim(G, l); break;
      case 'axis': drawAxis(G, l); break;
      case 'mini': drawMini(G, l); break;
      default: if (l.sub) drawSub(G, l);
    }
    ctx.restore();
    G.laneMs[l.id] = performance.now() - t0;
  }
  drawEdges(G);
  drawSelection(G);
  drawGutter(G);
  ctx.restore();
}

// ---- the gutter: lane names, the token axis --------------------------------------------
function drawGutter(G) {
  const { ctx, C, F } = G;
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, G.plot.x0 - 1, G.H);
  ctx.font = F.meta;
  ctx.textBaseline = 'middle';
  for (const l of G.lanes) {
    if (!l.label || l.id === 'axis' || l.id === 'mini') continue;
    ctx.fillStyle = G.selRun && l.sub?.id === G.selRun ? C.text : C.muted;
    const t = fit(ctx, l.label, G.plot.x0 - 10);
    ctx.fillText(t, 6, l.y + Math.min(l.h / 2, 10));
    if (l.sub) G.hits.push({ x0: 0, y0: l.y, x1: G.plot.x0, y1: l.y + l.h, ref: `run:${l.sub.id}`, kind: 'run', item: l.sub });
  }
  const m = G.lanes.find((l) => l.id === 'main');
  if (m && G.M.calls.count) {
    ctx.fillStyle = C.subtle;
    ctx.textAlign = 'right';
    for (const t of G.yTicks || []) { const y = G.Y(t, m); if (y > m.y + 18) ctx.fillText(tok(t), G.plot.x0 - 6, y); }
    ctx.textAlign = 'left';
  }
}

/** Words over the drawing: on a patch of the lane's colour so they stay legible. */
function tag(ctx, C, text, x, y, col) {
  const w = ctx.measureText(text).width;
  ctx.fillStyle = C.code;
  ctx.globalAlpha = 0.85;
  ctx.fillRect(x - 2, y - 1, w + 4, 16);
  ctx.globalAlpha = 1;
  ctx.fillStyle = col;
  ctx.fillText(text, x, y);
}

function fit(ctx, text, w) {
  if (ctx.measureText(text).width <= w) return text;
  let lo = 0, hi = text.length;
  while (lo < hi) { const m = (lo + hi + 1) >> 1; if (ctx.measureText(`${text.slice(0, m)}…`).width <= w) lo = m; else hi = m - 1; }
  return lo ? `${text.slice(0, lo)}…` : '';
}

// ---- the main lane ----------------------------------------------------------------------
function makeY(G, l, max) {
  const top = l.y + 16, base = l.y + l.h - 2, span = base - top;
  if (G.opts.log) { const lm = Math.log10(1 + max); return (t) => base - (lm > 0 ? (Math.log10(1 + Math.max(0, t)) / lm) * span : 0); }
  return (t) => base - (max > 0 ? (Math.max(0, t) / max) * span : 0);
}

function niceTicks(max, n = 4) {
  if (max <= 0) return [];
  const raw = max / n, p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((m) => m * p).find((s) => s >= raw) || p * 10;
  const out = [];
  for (let t = step; t <= max * 1.001; t += step) out.push(t);
  return out;
}

function drawMain(G, l) {
  const { ctx, C, M } = G;
  const max = Math.max(M.maxIn, 1);
  const yMax = M.window && M.window <= max * 1.3 ? M.window : M.budget && M.budget <= max * 1.4 ? Math.max(max, M.budget) : max;
  const Y = makeY(G, l, yMax * 1.04);
  G.Y = (t, lane) => (lane === l ? Y(t) : 0);
  G.yTicks = G.opts.log ? [1000, 10000, 100000, 1000000].filter((t) => t <= yMax) : niceTicks(yMax);
  const base = l.y + l.h - 2;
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
  for (const t of G.yTicks) { const y = Math.round(Y(t)) + 0.5; ctx.moveTo(G.plot.x0, y); ctx.lineTo(G.plot.x0 + G.plot.w, y); }
  ctx.stroke();
  // the stacks
  const reps = repsOfRun(G, M.rootIx);
  G.reps = reps.length;
  const k = G.view.k;
  const recipes = G.recipes;
  const paths = GROUPS.map(() => new Path2D());
  const faint = GROUPS.map(() => new Path2D()); // calls made for something else than the run's turns (the summariser, the titler): drawn faint
  const turnIx = new Set(['turn', 'harness'].map((w) => M.calls.words('purpose').indexOf(w)).filter((i) => i >= 0));
  const cachedP = new Path2D(), errP = new Path2D(), hitP = new Path2D(), cacheLine = new Path2D();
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
      for (let gi = 0; gi < GROUPS.length; gi++) {
        // `other` last: the group's own parts and the JSON around every part (in − the rest)
        const t = GROUPS[gi] === 'other' ? Math.max(0, inn - cum) : Math.max(0, M.calls.group(GROUPS[gi], n));
        if (t <= 0) continue;
        cum += t;
        const y1 = Y(cum);
        if (y0 - y1 >= 0.35) into[gi].rect(a, y1, w, y0 - y1);
        y0 = y1;
      }
    } else if (inn > 0) paths[1].rect(a, Y(inn), w, base - Y(inn));
    const cached = M.calls.num('cached', n);
    if (cached >= 0 && w >= 4) { if (cached > 0) cachedP.rect(a, Y(cached), w >= 20 ? 3 : 2, base - Y(cached)); }
    else if (cached >= 0) { const y = Y(cached); if (cacheLine.started) cacheLine.lineTo(a, y); else { cacheLine.moveTo(a, y); cacheLine.started = true; } cacheLine.lineTo(a + w, y); }
    const st = M.calls.str('status', n);
    if (st === 'error' || st === 'cancelled') errP.rect(a, Y(Math.max(inn, 0)) - 4, w, 4);
    if (G.search && G.search[n]) hitP.rect(a, base + 0, w, 2);
  }
  GROUPS.forEach((g, gi) => { ctx.fillStyle = C.g[g]; ctx.fill(paths[gi]); });
  ctx.globalAlpha = 0.4;
  GROUPS.forEach((g, gi) => { ctx.fillStyle = C.g[g]; ctx.fill(faint[gi]); });
  ctx.globalAlpha = 1;
  for (const s of segs) drawRecipe(G, l, Y, base, ...s);
  ctx.fillStyle = C.muted; ctx.globalAlpha = 0.9; ctx.fill(cachedP); ctx.globalAlpha = 1;
  if (cacheLine.started) { ctx.strokeStyle = C.text; ctx.globalAlpha = 0.7; ctx.lineWidth = 1; ctx.stroke(cacheLine); ctx.globalAlpha = 1; }
  ctx.fillStyle = C.danger;
  ctx.fill(errP);
  ctx.fillStyle = C.accent;
  ctx.fill(hitP);
  // the window and the budget
  ctx.setLineDash([4, 4]);
  ctx.font = G.F.meta;
  ctx.textBaseline = 'bottom';
  for (const [v, label, col] of [[M.window, `window ${tok(M.window)}`, C.danger], [M.budget, `budget ${tok(M.budget)}`, C.muted]]) {
    if (!v || v > yMax * 1.04) continue;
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
    const row = ends.findIndex((end) => x + 4 > end + 8);
    if (row < 0) continue;
    const lx = Math.min(x + 4, G.plot.x0 + G.plot.w - w - 4);
    tag(ctx, C, label, lx, l.y + 2 + row * 16, C.accent);
    ends[row] = lx + w;
  }
  ctx.setLineDash([]);
}

/** A column drawn as its recipe: each part entry a segment, in the order the prompt holds them. */
function drawRecipe(G, l, Y, base, n, a, w, call) {
  const { ctx, C } = G;
  let cum = 0, y0 = base;
  const cached = call.usage?.cached ?? 0;
  // the JSON around the parts: the literals' tokens in proportion to their bytes, drawn in their place
  let litBytes = 0;
  for (const e of call.request.recipe) if (!e.h) litBytes += e.lit?.length || 0;
  const perByte = litBytes ? (call.request.litTokens || 0) / litBytes : 0;
  for (const e of call.request.recipe) {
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
      for (const g of GROUPS) {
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
        ctx.fillText(t, xa, Math.min(Y(hb), Y(ha)) - 3);
      }
    } else {
      const x = Math.round((xa + xb) / 2) + 0.5;
      ctx.strokeStyle = sel ? C.focus : edge;
      ctx.lineWidth = sel ? 3 : 1;
      ctx.globalAlpha = sel ? 1 : 0.45;
      ctx.beginPath(); ctx.moveTo(x, base); ctx.lineTo(x, Y(Math.max(hb, ha)) - 2); ctx.stroke();
      ctx.globalAlpha = 1;
      ctx.lineWidth = 1;
      ctx.fillStyle = sel ? C.focus : edge;
      const y = Y(Math.max(hb, ha)) - 3;
      ctx.beginPath(); ctx.moveTo(x - 5, y - 7); ctx.lineTo(x + 5, y - 7); ctx.lineTo(x, y); ctx.closePath(); ctx.fill();
    }
    ctx.setLineDash([]);
    G.hits.push({ x0: Math.min(xa, (xa + xb) / 2 - 5), y0: l.y, x1: Math.max(xb, (xa + xb) / 2 + 5), y1: base, ref: `cmp:${c.id}`, kind: 'cmp', item: c, prio: 1 });
  }
}
const groupTok = (M, g, n) => {
  if (!n) return 0;
  if (!M.hasGroups) return g === 'sys' ? Math.max(0, M.calls.num('in', n)) : 0;
  if (g !== 'other') return Math.max(0, M.calls.group(g, n));
  let s = 0;
  for (const x of GROUPS) if (x !== 'other') s += Math.max(0, M.calls.group(x, n));
  return Math.max(0, M.calls.num('in', n) - s);
};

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

// ---- a sub-run's lane ------------------------------------------------------------------
function drawSub(G, l) {
  const { ctx, C, M } = G;
  const s = l.sub;
  ctx.fillStyle = G.selRun === s.id ? C.panel2 : C.code;
  ctx.fillRect(G.plot.x0, l.y, G.plot.w, l.h);
  const base = l.y + l.h - 2, span = l.h - 6;
  const Y = (t) => base - (s.max > 0 ? (t / s.max) * span : 0);
  for (const n of s.list) {
    const a = px(G, M.x.u0(n));
    const w = Math.max(2, (M.x.u1(n) - M.x.u0(n)) * G.view.k - 1);
    if (a + w < G.plot.x0 || a > G.plot.x0 + G.plot.w) continue;
    let cum = 0;
    if (M.hasGroups) {
      for (const g of GROUPS) { const t = groupTok(M, g, n); if (t <= 0) continue; ctx.fillStyle = C.g[g]; ctx.fillRect(a, Y(cum + t), w, Y(cum) - Y(cum + t)); cum += t; }
    } else { ctx.fillStyle = C.g.sys; const t = M.calls.num('in', n); ctx.fillRect(a, Y(t), w, base - Y(t)); }
  }
  const a = px(G, M.x.u0(s.list[0])), b = px(G, M.x.u1(s.list[s.list.length - 1]));
  ctx.font = G.F.meta;
  ctx.textBaseline = 'top';
  ctx.fillStyle = C.muted;
  const label = `${s.cls ? `${s.cls}: ` : ''}${s.title}${s.status ? ` (${s.status})` : ''}`;
  ctx.fillText(fit(ctx, label, Math.max(160, G.plot.w / 3)), Math.max(G.plot.x0 + 2, b + 6), l.y + 2);
  G.hits.push({ x0: a, y0: l.y, x1: Math.max(b, a + 4), y1: l.y + l.h, ref: `run:${s.id}`, kind: 'run', item: s });
}

/** Spawn and deliver: the curves between a run and the runs it started. */
function drawEdges(G) {
  const { ctx, C, M } = G;
  const main = G.lanes.find((l) => l.id === 'main');
  if (!main) return;
  ctx.save();
  ctx.beginPath(); ctx.rect(G.plot.x0, 0, G.plot.w, G.H); ctx.clip();
  ctx.strokeStyle = C.accent;
  ctx.lineWidth = 1.5;
  for (const l of G.lanes) {
    if (!l.sub) continue;
    const s = l.sub;
    const base = main.y + main.h - 2;
    if (s.spawnN) {
      const x0 = px(G, (M.x.u0(s.spawnN) + M.x.u1(s.spawnN)) / 2), x1 = px(G, M.x.u0(s.list[0]));
      ctx.beginPath(); ctx.moveTo(x0, base); ctx.bezierCurveTo(x0, l.y - 10, x1, base + 10, x1, l.y); ctx.stroke();
    }
    if (s.deliverN) {
      const x0 = px(G, M.x.u1(s.list[s.list.length - 1])), x1 = px(G, M.x.u0(s.deliverN));
      ctx.setLineDash([3, 3]);
      ctx.beginPath(); ctx.moveTo(x0, l.y); ctx.bezierCurveTo(x0, base + 10, x1, l.y - 10, x1, base); ctx.stroke();
      ctx.setLineDash([]);
    }
  }
  ctx.restore();
}

// ---- sessions, turns, tools, events ------------------------------------------------------
function drawSessions(G, l) {
  const { ctx, C, M } = G;
  ctx.font = G.F.meta;
  ctx.textBaseline = 'middle';
  M.sessions.slice(0, 3).forEach((s, i) => {
    const y = l.y + 2 + i * 20;
    const a = px(G, s.u0), b = Math.max(a + 6, px(G, s.u1));
    ctx.fillStyle = C.agentBg;
    ctx.fillRect(a, y, b - a, 16);
    ctx.strokeStyle = G.sel === s.ref ? C.focus : C.agent;
    ctx.strokeRect(a + 0.5, y + 0.5, b - a - 1, 15);
    ctx.fillStyle = C.text;
    const label = `${s.provider}: ${s.title}${s.llm === 'own' ? ' (its own sign-in)' : ''}`;
    ctx.fillText(fit(ctx, label, Math.max(140, b - a - 8)), a + 4, y + 8);
    G.hits.push({ x0: a, y0: y, x1: Math.max(b, a + ctx.measureText(label).width + 8), y1: y + 16, ref: s.ref, kind: 'session', item: s });
    for (const w of s.waits || []) {
      const wa = px(G, w.u0), wb = Math.max(wa + 6, px(G, w.u1));
      ctx.fillStyle = C.warn;
      ctx.fillRect(wa, y + 12, wb - wa, 4);
      if (w.s.ms >= 60000) { ctx.fillStyle = C.warn; ctx.fillText(`waits for its person ${dur(w.s.ms)}`, wb + 4, y + 8); }
      G.hits.push({ x0: wa - 2, y0: y, x1: wb + 2, y1: y + 16, ref: `step:${w.s.seq}`, kind: 'step', item: w.s, prio: 2 });
    }
  });
}

function drawTurns(G, l) {
  const { ctx, C, M } = G;
  M.turns.forEach((t, i) => {
    const a = px(G, M.x.u0(t.from)), b = px(G, M.x.u1(t.to));
    if (b < G.plot.x0 || a > G.plot.x0 + G.plot.w) return;
    ctx.fillStyle = i % 2 ? C.panel2 : C.panel;
    ctx.fillRect(a, l.y + 3, Math.max(1, b - a - 1), l.h - 6);
    if (b - a > 60) { ctx.fillStyle = C.subtle; ctx.font = G.F.meta; ctx.textBaseline = 'middle'; ctx.fillText(fit(ctx, `turn ${i + 1}`, b - a - 8), a + 4, l.y + l.h / 2); }
    G.hits.push({ x0: a, y0: l.y, x1: b, y1: l.y + l.h, ref: `call:${t.from}`, kind: 'turn', item: { ...t, i } });
  });
  ctx.fillStyle = C.ok;
  let lastX = -Infinity;
  const wide = M.turns.length && (M.x.total / M.turns.length) * G.view.k >= 14;
  for (const m of M.marks) {
    if (m.s.kind === 'turnEnd') continue;
    const x = px(G, m.u);
    if (x < G.plot.x0 || x > G.plot.x0 + G.plot.w || x - lastX < (wide ? 7 : 2)) continue;
    lastX = x;
    if (!wide) { ctx.fillRect(Math.round(x), l.y + 3, 1, l.h - 6); continue; }
    ctx.beginPath(); ctx.moveTo(x, l.y + 1); ctx.lineTo(x + 5, l.y + l.h / 2); ctx.lineTo(x, l.y + l.h - 1); ctx.closePath(); ctx.fill();
    G.hits.push({ x0: x - 2, y0: l.y, x1: x + 6, y1: l.y + l.h, ref: `step:${m.s.seq}`, kind: 'step', item: m.s, prio: 1 });
  }
}

function drawTools(G, l) {
  const { ctx, C, M } = G;
  const k = G.view.k;
  const callW = M.x.mode === 'calls' ? k : 0;
  const rowH = 9;
  if (callW >= 8 || (M.x.mode === 'time' && k >= 1.5)) {
    ctx.font = G.F.meta;
    ctx.textBaseline = 'middle';
    const per = new Map();
    for (const t of M.steps.of('tool')) {
      const u = M.toolU.get(t.id);
      const row = per.get(t.call || t.seq) || 0;
      per.set(t.call || t.seq, row + 1);
      if (row > 2) continue;
      const w = M.x.mode === 'time' && t.ms > 0 ? Math.max(3, (M.x.timeU(t.at - M.head.t0 + t.ms) - M.x.timeU(t.at - M.head.t0)) * k) : Math.max(3, callW - 2);
      const a = M.x.mode === 'time' ? px(G, M.x.timeU(t.at - M.head.t0)) : px(G, u) - w / 2;
      if (a + w < G.plot.x0 || a > G.plot.x0 + G.plot.w) continue;
      const y = l.y + 2 + row * (rowH + 2);
      ctx.fillStyle = toolColor(C, t);
      ctx.fillRect(a, y, w, rowH);
      if (t.cut) { ctx.strokeStyle = C.warn; ctx.strokeRect(a + 0.5, y + 0.5, w - 1, rowH - 1); }
      if (G.sel === `tool:${t.id}`) { ctx.strokeStyle = C.focus; ctx.lineWidth = 2; ctx.strokeRect(a - 1, y - 1, w + 2, rowH + 2); ctx.lineWidth = 1; }
      if (w >= 48) { ctx.fillStyle = C.bg; ctx.fillText(fit(ctx, t.name, w - 4), a + 2, y + rowH / 2 + 0.5); }
      G.hits.push({ x0: a, y0: y, x1: a + w, y1: y + rowH, ref: `tool:${t.id}`, kind: 'tool', item: t, prio: 1 });
    }
  } else {
    // dense: a tick a pixel, its height the tool calls in it, red where one failed
    const cnt = new Map(), bad = new Set();
    for (const t of M.steps.of('tool')) {
      const p = Math.floor(px(G, M.toolU.get(t.id)));
      if (p < G.plot.x0 || p > G.plot.x0 + G.plot.w) continue;
      cnt.set(p, (cnt.get(p) || 0) + 1);
      if (t.status === 'failed' || t.cut) bad.add(p);
    }
    const ok = new Path2D(), no = new Path2D();
    for (const [p, c] of cnt) { const h = Math.min(l.h - 14, 4 + c * 3); (bad.has(p) ? no : ok).rect(p, l.y + 2, 1, h); }
    ctx.fillStyle = C.borderStrong; ctx.fill(ok);
    ctx.fillStyle = C.danger; ctx.fill(no);
  }
  // loops: one bracket, the tool and how many times
  ctx.font = G.F.meta;
  ctx.textBaseline = 'bottom';
  let labelEnd = -Infinity;
  for (const c of M.clusters) {
    const a = px(G, M.x.u0(c.from)), b = Math.max(a + 4, px(G, M.x.u1(c.to)));
    if (b < G.plot.x0 || a > G.plot.x0 + G.plot.w) continue;
    ctx.fillStyle = C.warn;
    ctx.fillRect(a, l.y + l.h - 3, b - a, 3);
    const label = `${c.name} ×${c.count}`;
    const w = ctx.measureText(label).width;
    if (a > labelEnd + 6) { ctx.fillText(label, a, l.y + l.h - 4); labelEnd = a + w; }
    G.hits.push({ x0: a, y0: l.y + l.h - 14, x1: Math.max(b, a + w), y1: l.y + l.h, ref: `tool:${c.tools[0]}`, kind: 'loop', item: c, prio: 2 });
  }
}
const toolColor = (C, t) => (t.status === 'failed' ? C.danger : t.status === 'cancelled' ? C.subtle : t.spawned ? C.agent : t.status === 'completed' ? C.toolOk : C.accent);

function drawEvents(G, l) {
  const { ctx, C, M } = G;
  const mid = l.y + l.h / 2;
  ctx.font = G.F.meta;
  ctx.textBaseline = 'middle';
  let lastLabel = -Infinity;
  const at = new Map(); // events at the same pixel go side by side
  const labels = []; // drawn after every mark, so no mark covers one
  for (const e of M.events) {
    const s = e.s;
    const x0 = Math.round(px(G, e.u));
    const k = at.get(x0) || 0;
    at.set(x0, k + 1);
    const x = x0 + (G.view.k >= 12 ? k * 11 : 0);
    const x1 = Math.max(x, px(G, e.u1));
    if (x1 < G.plot.x0 - 8 || x > G.plot.x0 + G.plot.w + 8) continue;
    const col = eventColor(G, s);
    ctx.fillStyle = col;
    ctx.strokeStyle = col;
    let label = '';
    switch (s.kind) {
      case 'approval': case 'ask': {
        const w = Math.max(7, x1 - x);
        ctx.fillRect(x - (w === 7 ? 3 : 0), mid - 6, w, 12);
        if (s.ms >= 60000) label = `${s.kind === 'ask' ? 'asked' : 'approval'}, waited ${dur(s.ms)}`;
        break;
      }
      case 'hold': { const w = Math.max(6, x1 - x); ctx.globalAlpha = 0.6; ctx.fillRect(x, mid - 5, w, 10); ctx.globalAlpha = 1; if (s.ms >= 10000) label = `held ${dur(s.ms)}`; break; }
      case 'retry': ctx.beginPath(); ctx.arc(x, mid, 4, 0, Math.PI * 2); ctx.fill(); break;
      case 'error': diamond(ctx, x, mid, 6); break;
      case 'cap': ctx.fillRect(x - 2, l.y + 2, 4, l.h - 4); label = `cap: ${s.reason}`; break;
      case 'switch': diamond(ctx, x, mid, 5); break;
      case 'cancel': ctx.lineWidth = 2; ctx.beginPath(); ctx.moveTo(x - 4, mid - 4); ctx.lineTo(x + 4, mid + 4); ctx.moveTo(x + 4, mid - 4); ctx.lineTo(x - 4, mid + 4); ctx.stroke(); ctx.lineWidth = 1; break;
      case 'steer': ctx.beginPath(); ctx.moveTo(x - 5, mid + 5); ctx.lineTo(x + 5, mid + 5); ctx.lineTo(x, mid - 5); ctx.closePath(); ctx.fill(); label = 'steered'; break;
      case 'spawn': case 'deliver': ctx.beginPath(); ctx.moveTo(x - 4, mid - 4); ctx.lineTo(x + 4, mid - 4); ctx.lineTo(x, mid + 4); ctx.closePath(); ctx.fill(); break;
      case 'memory': ctx.fillRect(x - 3, mid - 3, 6, 6); break;
      default: ctx.beginPath(); ctx.arc(x, mid, 3, 0, Math.PI * 2); ctx.fill();
    }
    if (label) labels.push([x0, Math.max(x, x1) + 6, label, col]);
    if (G.sel === `step:${s.seq}`) { ctx.strokeStyle = C.focus; ctx.lineWidth = 2; ctx.strokeRect(x - 7, l.y + 1, Math.max(14, x1 - x + 8), l.h - 2); ctx.lineWidth = 1; }
    G.hits.push({ x0: x - 6, y0: l.y, x1: Math.max(x1, x) + 6, y1: l.y + l.h, ref: `step:${s.seq}`, kind: 'step', item: s, prio: 1 });
  }
  for (const [x0, lx0, label, col] of labels) {
    const n = at.get(x0) || 1;
    const lx = Math.max(lx0, G.view.k >= 12 ? x0 + (n - 1) * 11 + 8 : lx0); // past the last mark at its place
    if (lx <= lastLabel + 8) continue;
    tag(ctx, C, label, lx, mid - 8, col);
    lastLabel = lx + ctx.measureText(label).width;
  }
}
function diamond(ctx, x, y, r) { ctx.beginPath(); ctx.moveTo(x, y - r); ctx.lineTo(x + r, y); ctx.lineTo(x, y + r); ctx.lineTo(x - r, y); ctx.closePath(); ctx.fill(); }
function eventColor(G, s) {
  const C = G.C;
  if (s.kind.startsWith('x.')) return G.kindColor(s.kind) || C.info;
  switch (s.kind) {
    case 'approval': case 'ask': return s.ms >= 600000 ? C.warn : C.info;
    case 'hold': case 'retry': return C.warn;
    case 'error': case 'cap': return C.danger;
    case 'switch': case 'spawn': case 'deliver': return C.accent;
    case 'steer': return C.ok;
    case 'cancel': return C.subtle;
    case 'memory': return C.g.media;
    default: return C.muted;
  }
}

// ---- strips: phases, findings, the dimension, the axis, the minimap ----------------------
function drawPhases(G, l) {
  const { ctx, C, M } = G;
  const ov = G.overview?.overview;
  if (!ov) return;
  ctx.font = G.F.meta;
  ctx.textBaseline = 'middle';
  for (const p of ov.phases) {
    const a = px(G, M.x.u0(p.calls[0])), b = px(G, M.x.u1(p.calls[1]));
    if (b < G.plot.x0 || a > G.plot.x0 + G.plot.w) continue;
    const col = C.term[PHASE_C[p.kind]] || C.muted;
    ctx.globalAlpha = 0.3; ctx.fillStyle = col; ctx.fillRect(a, l.y, b - a - 1, l.h); ctx.globalAlpha = 1;
    ctx.fillStyle = col; ctx.fillRect(a, l.y, Math.max(2, b - a - 1), 3);
    ctx.fillStyle = C.text;
    if (b - a > 30) ctx.fillText(fit(ctx, `${p.title} (${p.kind})`, b - a - 8), a + 4, l.y + l.h / 2 + 1);
    G.hits.push({ x0: a, y0: l.y, x1: b, y1: l.y + l.h, ref: `analysis:${G.overview.id}`, kind: 'phase', item: p });
  }
}

/** Where a finding without calls sits (an event-log trajectory's): the span of its tool calls and steps. */
function refExtent(M, refs) {
  let lo = Infinity, hi = -Infinity;
  for (const r of refs || []) {
    const i = r.indexOf(':'), k = r.slice(0, i), id = r.slice(i + 1);
    let u = null, u1 = null;
    if (k === 'tool' && M.toolU.has(id)) u = u1 = M.toolU.get(id);
    else if (k === 'step') { const e = M.events.find((x) => x.s.seq === Number(id)) || M.marks.find((x) => x.s.seq === Number(id)); if (e) { u = e.u; u1 = e.u1 ?? e.u; } }
    if (u !== null) { lo = Math.min(lo, u); hi = Math.max(hi, u1); }
  }
  return Number.isFinite(lo) ? [lo, hi] : null;
}

function drawFindings(G, l) {
  const { ctx, C, M } = G;
  const rows = [-Infinity, -Infinity, -Infinity];
  for (const f of G.findings) {
    const r = f.calls && M.calls.count ? [M.x.u0(f.calls[0]), M.x.u1(f.calls[1])] : refExtent(M, f.refs);
    if (!r) continue;
    const a = px(G, r[0]) - 1, b = Math.max(a + 8, px(G, r[1]) + 1);
    let row = rows.findIndex((end) => a > end + 1);
    if (row < 0) row = 2;
    rows[row] = b;
    if (b < G.plot.x0 || a > G.plot.x0 + G.plot.w) continue;
    const y = l.y + row * 7 + 1;
    ctx.fillStyle = C[SEV_C[f.severity]] || C.info;
    ctx.fillRect(a, y, b - a, 6);
    if (G.sel === `finding:${f.id}`) { ctx.strokeStyle = C.focus; ctx.lineWidth = 2; ctx.strokeRect(a - 1, y - 1, b - a + 2, 8); ctx.lineWidth = 1; }
    G.hits.push({ x0: a - 2, y0: l.y, x1: b + 2, y1: l.y + l.h, ref: `finding:${f.id}`, kind: 'finding', item: f, prio: 1 });
  }
}

const DIMS = {
  out: { label: 'Out tokens', get: (c, n) => c.num('out', n), part: (c, n) => c.num('reasoning', n), fmt: tok },
  latency: { label: 'Latency', get: (c, n) => c.num('ms', n), part: (c, n) => c.num('ttft', n), fmt: dur },
  cost: { label: 'Cost', get: (c, n) => c.num('cost', n), fmt: (v) => `$${(v / 1e6).toFixed(4)}` },
  cache: { label: 'Cached share', get: (c, n) => { const i = c.num('in', n), k = c.num('cached', n); return i > 0 && k >= 0 ? (k / i) * 1000 : -1; }, fmt: (v) => `${Math.round(v / 10)}%`, max: 1000 },
  held: { label: 'Held', get: (c, n) => c.num('held', n), fmt: dur },
};
export const DIM_NAMES = Object.freeze(Object.keys(DIMS));
export const dimLabel = (d) => DIMS[d]?.label || d;

function drawDim(G, l) {
  const { ctx, C, M } = G;
  const d = DIMS[G.opts.dim] || DIMS.out;
  const max = d.max || G.dimMax || 1;
  const base = l.y + l.h - 1, span = l.h - 4;
  const reps = representatives(M.calls, M.x, G.view, G.plot.w);
  const main = new Path2D(), part = new Path2D(), none = new Path2D();
  for (const n of reps) {
    const v = d.get(M.calls, n);
    const a = px(G, M.x.u0(n));
    const w = Math.max(1, (M.x.u1(n) - M.x.u0(n)) * G.view.k - (G.view.k > 3 ? 1 : 0));
    if (v < 0) { none.rect(a, base - 2, w, 2); continue; }
    const h = Math.max(1, Math.min(1, v / max) * span);
    main.rect(a, base - h, w, h);
    if (d.part) { const p = d.part(M.calls, n); if (p > 0) { const hp = Math.min(h, (p / max) * span); part.rect(a, base - hp, w, hp); } }
  }
  ctx.fillStyle = C.dim; ctx.fill(main);
  ctx.fillStyle = C.dimPart; ctx.fill(part);
  ctx.fillStyle = C.subtle; ctx.fill(none);
  ctx.fillStyle = C.subtle;
  ctx.font = G.F.meta;
  ctx.textBaseline = 'top';
  ctx.fillText(`${d.label}, max ${d.fmt(max)}`, G.plot.x0 + 4, l.y);
}
/** The largest value of a dimension over the whole trajectory (the strip's scale). */
export function dimMax(calls, dim) {
  const d = DIMS[dim] || DIMS.out;
  if (d.max) return d.max;
  let m = 0;
  for (let n = 1; n <= calls.count; n++) m = Math.max(m, d.get(calls, n));
  return m || 1;
}

function drawAxis(G, l) {
  const { ctx, C, M } = G;
  ctx.fillStyle = C.subtle;
  ctx.strokeStyle = C.border;
  ctx.font = G.F.meta;
  ctx.textBaseline = 'middle';
  const ticks = M.x.mode === 'calls' ? callTicks(M.x, G.view, G.plot.w) : timeTicks(M.x, G.view, G.plot.w);
  ctx.beginPath();
  for (const t of ticks) {
    const x = Math.round(px(G, t.u)) + 0.5;
    if (x < G.plot.x0 || x > G.plot.x0 + G.plot.w) continue;
    ctx.moveTo(x, l.y); ctx.lineTo(x, l.y + 4);
  }
  ctx.stroke();
  const labels = () => { // over the breaks, on the lane's colour
    for (const t of ticks) {
      const x = Math.round(px(G, t.u)) + 0.5;
      if (x < G.plot.x0 || x > G.plot.x0 + G.plot.w) continue;
      tag(ctx, C, M.x.mode === 'calls' ? String(t.n) : clock(M.head.t0 + t.t), x + 3, l.y + l.h / 2 - 6, C.subtle);
    }
  };
  ctx.fillStyle = C.subtle;
  ctx.fillText(M.x.mode === 'calls' ? 'call' : 'time (UTC)', 6, l.y + l.h / 2 + 1);
  // idle gaps drawn short: a break, and how long it was
  let lastBreak = -Infinity;
  for (const b of M.x.breaks) {
    const x = px(G, b.u);
    if (x < G.plot.x0 || x > G.plot.x0 + G.plot.w || x - lastBreak < 16) continue; // dense: one mark where they crowd
    lastBreak = x;
    ctx.strokeStyle = C.muted;
    ctx.beginPath(); ctx.moveTo(x - 4, l.y + 2); ctx.lineTo(x, l.y + 8); ctx.lineTo(x - 4, l.y + 14); ctx.moveTo(x + 2, l.y + 2); ctx.lineTo(x + 6, l.y + 8); ctx.lineTo(x + 2, l.y + 14); ctx.stroke();
    if (G.view.k * (M.x.idle / 1000) > 70) { ctx.fillStyle = C.muted; ctx.fillText(`idle ${dur(b.ms)}`, x + 10, l.y + l.h / 2 + 1); }
  }
  ctx.textBaseline = 'top';
  labels();
}

function drawMini(G, l) {
  const { ctx, C, M } = G;
  const x0 = G.plot.x0, w = G.plot.w, total = M.x.total;
  ctx.fillStyle = C.code;
  ctx.fillRect(x0, l.y, w, l.h);
  const prof = G.miniProfile;
  if (prof) {
    const max = prof.max || 1;
    ctx.fillStyle = C.muted;
    ctx.globalAlpha = 0.7;
    ctx.beginPath();
    ctx.moveTo(x0, l.y + l.h);
    for (let i = 0; i < prof.v.length; i++) ctx.lineTo(x0 + i, l.y + l.h - (prof.v[i] / max) * (l.h - 3));
    ctx.lineTo(x0 + prof.v.length, l.y + l.h);
    ctx.closePath();
    ctx.fill();
    ctx.globalAlpha = 1;
  }
  const mx = (u) => x0 + (u / total) * w;
  ctx.fillStyle = C.warn;
  for (const f of M.x.folds) ctx.fillRect(Math.round(mx((f.u0 + f.u1) / 2)), l.y, 1, l.h);
  for (const f of G.findings) {
    if (!f.calls) continue;
    ctx.fillStyle = C[SEV_C[f.severity]] || C.info;
    const a = mx(M.x.u0(f.calls[0]));
    ctx.fillRect(a, l.y, Math.max(2, mx(M.x.u1(f.calls[1])) - a), 3);
  }
  if (G.search) {
    ctx.fillStyle = C.accent;
    for (let n = 1; n < G.search.length; n++) if (G.search[n]) ctx.fillRect(mx(M.x.u0(n)), l.y + l.h - 3, 1, 3);
  }
  if (G.cur) { ctx.fillStyle = C.focus; ctx.fillRect(Math.round(mx(M.x.u0(G.cur))), l.y, 2, l.h); }
  const va = mx(G.view.u0), vb = mx(G.u1);
  ctx.strokeStyle = C.text;
  ctx.globalAlpha = 0.9;
  ctx.strokeRect(Math.round(va) + 0.5, l.y + 0.5, Math.max(3, vb - va), l.h - 1);
  ctx.globalAlpha = 1;
}

/** The minimap's profile: the largest prompt in each pixel column of the whole trajectory. */
export function miniProfile(M, w) {
  const v = new Float32Array(Math.max(1, Math.floor(w)));
  let max = 0;
  if (M.calls.count) {
    for (let n = 1; n <= M.calls.count; n++) {
      const i = Math.min(v.length - 1, Math.floor((M.x.u0(n) / M.x.total) * v.length));
      const t = M.calls.num('in', n);
      if (t > v[i]) v[i] = t;
      if (t > max) max = t;
    }
  } else {
    for (const e of M.usage) {
      const i = Math.min(v.length - 1, Math.floor((e.u / M.x.total) * v.length));
      v[i] = Math.max(v[i], e.s.used || 0);
      max = Math.max(max, e.s.used || 0);
    }
  }
  return { v, max };
}

// ---- a trajectory with no calls: the context its agent reported ------------------------
function drawUsage(G, l) {
  const { ctx, C, M } = G;
  ctx.fillStyle = C.code;
  ctx.fillRect(G.plot.x0, l.y, G.plot.w, l.h);
  const base = l.y + l.h - 2;
  if (!M.usage.length) {
    ctx.fillStyle = C.muted; ctx.font = G.F.ui; ctx.textBaseline = 'middle';
    ctx.fillText('Known from its event log only: no request was seen, and its agent reported no context size.', G.plot.x0 + 12, l.y + l.h / 2);
    return;
  }
  const max = M.usage.reduce((m, e) => Math.max(m, e.s.used || 0, e.s.size || 0), 1);
  const Y = makeY(G, l, max * 1.04);
  G.Y = (t, lane) => (lane === l ? Y(t) : 0);
  G.yTicks = niceTicks(max);
  ctx.fillStyle = C.g.sys;
  ctx.globalAlpha = 0.6;
  ctx.beginPath();
  ctx.moveTo(px(G, M.usage[0].u), base);
  let last = base;
  for (const e of M.usage) { const x = px(G, e.u); ctx.lineTo(x, last); last = Y(e.s.used || 0); ctx.lineTo(x, last); }
  ctx.lineTo(G.plot.x0 + G.plot.w, last);
  ctx.lineTo(G.plot.x0 + G.plot.w, base);
  ctx.closePath();
  ctx.fill();
  ctx.globalAlpha = 1;
  const size = M.usage[M.usage.length - 1].s.size;
  if (size) { const y = Math.round(Y(size)) + 0.5; ctx.setLineDash([4, 4]); ctx.strokeStyle = C.danger; ctx.beginPath(); ctx.moveTo(G.plot.x0, y); ctx.lineTo(G.plot.x0 + G.plot.w, y); ctx.stroke(); ctx.setLineDash([]); }
  ctx.fillStyle = C.muted; ctx.font = G.F.meta; ctx.textBaseline = 'top';
  ctx.fillText('Context as its agent reported it over ACP (no request was seen)', G.plot.x0 + 6, l.y + 2);
}

// ---- the selection, over every lane -----------------------------------------------------
function drawSelection(G) {
  const { ctx, C, M } = G;
  const top = G.lanes[0].y, mini = G.lanes.find((l) => l.id === 'mini');
  const bottom = mini ? mini.y - 4 : G.H;
  ctx.save();
  ctx.beginPath(); ctx.rect(G.plot.x0, 0, G.plot.w, G.H); ctx.clip();
  if (G.band) {
    const a = px(G, G.band[0]), b = px(G, G.band[1]);
    ctx.fillStyle = C.selection; ctx.globalAlpha = 0.18; ctx.fillRect(a, top, Math.max(2, b - a), bottom - top); ctx.globalAlpha = 1;
    ctx.strokeStyle = C.focus; ctx.setLineDash([3, 3]);
    ctx.beginPath(); ctx.moveTo(Math.round(a) + 0.5, top); ctx.lineTo(Math.round(a) + 0.5, bottom); ctx.moveTo(Math.round(b) - 0.5, top); ctx.lineTo(Math.round(b) - 0.5, bottom); ctx.stroke();
    ctx.setLineDash([]);
  }
  if (G.cur && M.calls.count) {
    const a = px(G, M.x.u0(G.cur)), b = px(G, M.x.u1(G.cur));
    ctx.fillStyle = C.selection; ctx.globalAlpha = 0.25; ctx.fillRect(a, top, Math.max(2, b - a), bottom - top); ctx.globalAlpha = 1;
    ctx.strokeStyle = C.focus; ctx.lineWidth = 1.5;
    ctx.strokeRect(Math.round(a) - 0.5, top + 0.5, Math.max(2, b - a) + 1, bottom - top - 1);
    ctx.lineWidth = 1;
  }
  if (G.hoverX !== null && G.hoverX >= G.plot.x0) {
    ctx.strokeStyle = C.borderStrong; ctx.beginPath(); ctx.moveTo(Math.round(G.hoverX) + 0.5, top); ctx.lineTo(Math.round(G.hoverX) + 0.5, bottom); ctx.stroke();
  }
  ctx.restore();
}
