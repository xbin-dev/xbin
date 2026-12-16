/**
 * trace/views3d/state.js — the state path: each call's state (what its
 * conversation held, and what it had just done) as a MinHash signature,
 * projected by PCA (in a module worker) and joined in order. A path that
 * moves on is progress; one that stays in a knot or comes back to where it
 * was is a loop; a long jump is a compaction. The view opens on the
 * recurrence plot — calls × calls, bright where two states are alike: a
 * tool loop is a bright square on the diagonal, at 5,000 calls too — and
 * the projected path (2D, or 3D with WebGL2) is an overview beside it.
 */
import { readPalette } from '../gl/colors.js';
import { createRenderer } from '../gl/renderer.js';
import { createCamera, attachControls, cameraKey } from '../gl/camera.js';
import { viewFrame, reducedMotion, fit2d } from './frame.js';
import { loadIndex, loadSteps, parseRef, invalidate } from './data.js';
import { stateModel, recurrence, embed, simOf, likest, standouts, MODES } from './state-model.js';
import { pathLayers, pathLabels, drawPath2d, drawRec, ramp, positions } from './state-draw.js';

const CAPTIONS = {
  path: 'Each dot is a call\'s state: what its conversation held and what it had just done. Close dots: alike states. '
    + 'A path that moves on is progress; a knot or a return to an earlier place is a loop; a dashed jump is a compaction.',
  rec: 'Calls across and down; a cell is bright when the two calls\' states are alike. A bright square on the diagonal: '
    + 'calls that kept doing the same thing (a tool loop); a bright cell away from it: the agent came back to an earlier state.',
};
const MEASURES = { both: 'context and actions', context: 'context only', actions: 'actions only' };

/** A worker for the heavy parts, or the same functions on this thread. */
function compute() {
  let w = null, seq = 0;
  const wait = new Map();
  try {
    w = new Worker(new URL('./state-worker.js', import.meta.url), { type: 'module' });
    w.onmessage = (e) => { const p = wait.get(e.data.id); wait.delete(e.data.id); if (e.data.error) p?.reject(new Error(e.data.error)); else p?.resolve(e.data.out); };
    w.onerror = () => { w = null; for (const p of wait.values()) p.reject(new Error('worker failed')); wait.clear(); };
  } catch { w = null; }
  let local = null;
  const run = (op, a) => {
    if (w) return new Promise((resolve, reject) => { const id = ++seq; wait.set(id, { resolve, reject }); w.postMessage({ id, op, a }); });
    return new Promise((resolve) => setTimeout(() => {
      if (op === 'build') { local = stateModel(a); resolve(local); } else if (op === 'rec') resolve(recurrence(local, a.mode, a.a, a.b, a.B));
      else resolve(embed(local, a.mode, 3));
    }, 0));
  };
  return { run, worker: () => !!w, stop: () => w?.terminate() };
}

export function mount(el, api) {
  const reduced = reducedMotion();
  const F = viewFrame(el, {
    id: 'state', title: 'State path', caption: CAPTIONS.path,
    modes: [['3d', 'Path 3D'], ['2d', 'Path 2D'], ['rec', 'Recurrence']],
    mode: 'rec',
    keys: [['←→', 'call'], ['↑↓', 'measure'], ['[ ]', 'finding'], ['⇧ arrows', 'turn'], ['+ −', 'zoom'], ['0', 'reset'], ['V', 'drawing']],
  });
  // It opens on the recurrence plot: a loop is an unmistakable block there, at 5,000 calls too, and it needs no
  // WebGL. The projected path (2D, 3D) is an overview — it shows that something happened, not what — and is one
  // press away.
  F.setMode('rec');
  const doc = F.root.ownerDocument;
  const measure = doc.createElement('select');
  measure.setAttribute('aria-label', 'Alike by');
  for (const [k, words] of Object.entries(MEASURES)) { const o = doc.createElement('option'); o.value = k; o.textContent = `alike by ${words}`; measure.appendChild(o); }
  F.extra.appendChild(measure);
  const st = { sel: -1, mode: F.mode === 'rec' ? 'both' : 'context', picked: false, repeats: [], marks: new Map(), findingSpots: [], findingSpans: [], cuts: [], lut: null, zoom: { a: 0, b: 0 }, view: { zoom: 1, px: 0, py: 0 } };
  measure.value = st.mode;
  let pal = readPalette(F.root);
  st.lut = ramp(pal);
  const C = compute();
  let refit = false;
  let m = null, emb = null, P = null, rec = null, renderer = null, camera = null, detach = null, dead = false, map2 = null, recMap = null, findings = [];
  const t0 = performance.now();
  const stats = { firstFrame: null, worker: false, ready: false };
  const drawn = () => { if (stats.firstFrame == null) stats.firstFrame = performance.now() - t0; };
  const words = {
    item: (i) => (m ? `${m.kind === 'calls' ? 'call' : 'tool call'} ${m.items[Math.max(0, Math.min(m.N - 1, i))].n}` : ''),
    num: (i) => (m ? String(m.items[Math.max(0, Math.min(m.N - 1, i))].n) : ''),
  };

  F.legend([
    { swatch: 'var(--bx-term-blue)', text: 'main run, early' },
    { swatch: 'var(--bx-term-magenta)', text: 'main run, late' },
    { swatch: 'var(--bx-term-yellow)', text: 'a sub-run' },
    { line: 'dash', text: 'a compaction (a jump)' },
    { swatch: 'var(--bx-warn)', text: 'ring: a finding\'s calls' },
  ]);
  F.loading(true);
  F.status('Reading the trajectory', true);

  load();
  async function load() {
    try {
      const [index, steps] = await Promise.all([loadIndex(api.source), loadSteps(api.source)]);
      if (dead) return;
      F.status('Computing the states', true);
      m = await C.run('build', { index, steps, t0: api.head.t0 });
      stats.worker = C.worker();
      if (dead) return;
      if (!m.N) { F.loading(false); F.status(''); F.truth('Nothing to draw: this trajectory has neither model calls nor tool calls.'); return; }
      const notes = ['The states are rebuilt from the timeline (messages, tool calls and their results, compactions, notes); the system prompt is not part of them.'];
      if (m.kind === 'tools') notes.push('The event log has no model calls: each point is a tool call.');
      F.truth(notes.join(' '));
      st.cuts = [];
      for (let i = 1; i < m.N; i++) if (m.after[i] || m.runOf[i] !== m.runOf[i - 1]) st.cuts.push(i);
      st.zoom = { a: 0, b: m.N };
      sideList();
      if (api.head.caps?.findings) api.source.findings({}).then((f) => { findings = f.items || []; placeFindings(); paint(); }).catch(() => {});
      await refresh();
      F.loading(false);
      F.status(`${m.N} ${m.kind === 'calls' ? 'calls' : 'tool calls'}`);
      stats.ready = true;
    } catch (e) {
      F.loading(false);
      F.status('');
      F.truth(`The trajectory could not be read: ${e?.body?.error || e?.message || e}`);
    }
  }
  api.on?.('findings', (f) => { findings = Array.isArray(f) ? f : f?.items || []; placeFindings(); paint(); });

  /** What stands out with no model: repeats, compactions, runs apart — beside the drawing, each a way there. */
  function sideList() {
    const all = standouts(m);
    st.repeats = all.filter((x) => x.kind === 'repeat');
    const n = (i) => m.items[i].n;
    // repeats first, then runs apart; many compactions are one row ([ and ] step through them)
    const cmps = all.filter((x) => x.kind === 'compaction');
    const so = [...st.repeats, ...all.filter((x) => x.kind === 'run'), ...(cmps.length > 5 ? [] : cmps)];
    const rows = so.map((x) => ({
      at: x.a === x.b ? `${n(x.a)}` : `${n(x.a)}–${n(x.b)}`, text: x.text, sev: x.kind === 'repeat' ? 'warn' : 'info',
      go: () => { if (F.mode === 'rec') { const span = Math.max(24, (x.b - x.a + 1) * 6); const a = Math.max(0, Math.min(m.N - span, x.a - Math.floor(span / 2))); st.zoom = { a, b: Math.min(m.N, a + span) }; rec = null; } choose(x.a); if (F.mode === 'rec') refresh(); },
    }));
    if (cmps.length > 5) rows.push({ at: `${cmps.length}×`, text: `compactions, about every ${Math.round(m.N / (cmps.length + 1))} calls`, sev: 'info', go: () => choose(cmps[0].a) });
    if (!st.repeats.length) rows.unshift({ at: '', text: 'no stretch repeats the same actions', sev: 'info', go: () => {} });
    F.side('What stands out', rows);
  }

  function placeFindings() {
    if (!m) return;
    st.marks = new Map();
    st.findingSpots = [];
    st.findingSpans = [];
    const byN = new Map(m.items.map((x, i) => [x.n, i]));
    for (const f of findings) {
      if (!f.calls) continue;
      const idx = [];
      for (let n = f.calls[0]; n <= f.calls[1]; n++) if (byN.has(n)) idx.push(byN.get(n));
      if (!idx.length) continue;
      for (const i of idx) st.marks.set(i, { sev: f.severity });
      st.findingSpots.push({ i: idx[0], title: f.title, sev: f.severity });
      st.findingSpans.push({ a: idx[0], b: idx[idx.length - 1], title: f.title, sev: f.severity });
    }
  }

  async function refresh() {
    const mode = st.mode;
    if (F.mode === 'rec') {
      const { a, b } = st.zoom;
      rec = await C.run('rec', { mode, a, b, B: Math.min(b - a, 900) });
    } else {
      emb = await C.run('embed', { mode });
      P = positions(m, emb);
      refit = true;
    }
    if (mode !== st.mode) return;
    paint();
  }

  function paint() {
    if (!m) return;
    F.caption(F.mode === 'rec' ? CAPTIONS.rec : CAPTIONS.path);
    if (F.mode === '3d') return paint3d();
    F.cgl.hidden = true;
    F.c2d.hidden = false;
    const { ctx, w, h } = fit2d(F.c2d);
    if (F.mode === 'rec') {
      if (!rec) return;
      recMap = drawRec(ctx, w, h, rec, pal, st, words);
      F.labels.set(recMap.labels);
    } else {
      if (!P) return;
      map2 = drawPath2d(ctx, w, h, m, P, pal, st, st.view);
      F.labels.set(pathLabels(m, st, words, (i) => map2.toScreen(i)));
    }
    F.labels.place((p) => p, w, h);
    selectionLine();
    drawn();
  }
  function paint3d() {
    if (!P) return;
    F.c2d.hidden = true;
    F.cgl.hidden = false;
    if (!renderer) {
      camera = createCamera({ target: [0, 0, 0], distance: 3.4, yaw: -0.5, pitch: 0.4, reduced });
      renderer = createRenderer(F.cgl, {
        camera, clear: pal.bg,
        onFrame: () => { if (F.mode !== '3d') return; const s = renderer.size(); F.labels.place((p) => renderer.project(p), s.w, s.h); drawn(); },
        onLost: () => F.status('The graphics context was lost; waiting for it to come back'),
        onRestored: () => { F.status(`${m.N} calls`); paint(); },
      });
      if (!renderer) { F.setMode('rec'); return; }
      detach = attachControls(F.cgl, camera, { change: () => renderer.draw(), click: (x, y) => { const h = renderer.pick(x, y); if (h?.layer === 'pts') choose(h.index); }, hover: hover3d });
      refit = true;
    }
    if (refit) {
      refit = false;
      const pts = [];
      let c = [0, 0, 0];
      for (let i = 0; i < m.N; i++) { pts.push([P[i * 3], P[i * 3 + 1], P[i * 3 + 2]]); for (let d = 0; d < 3; d++) c[d] += P[i * 3 + d] / m.N; }
      camera.home({ target: c });
      const s = renderer.size();
      camera.fit(pts.length ? pts : [[0, 0, 0]], s.w / s.h, 0.82);
    }
    for (const [name, L] of Object.entries(pathLayers(m, P, pal, st))) renderer.set(name, L);
    F.labels.set(pathLabels(m, st, words, (i) => [P[i * 3], P[i * 3 + 1], P[i * 3 + 2]]));
    renderer.draw();
    selectionLine();
  }
  function hover3d(x, y) {
    if (x == null) return F.tipAt(0, 0, null);
    const h = renderer.pick(x, y);
    F.tipAt(x, y, h?.layer === 'pts' ? tipLines(h.index) : null);
  }
  function tipLines(i) {
    const it = m.items[i];
    const lines = [[words.item(i), 'b'], [`run ${it.run}`, 'm']];
    for (const l of likest(m, i, st.mode, 2)) lines.push([`alike: ${words.item(l.j)} (${Math.round(l.sim * 100)} %)`, 'm']);
    return lines;
  }
  function choose(i) {
    if (i < 0 || !m) return;
    st.sel = i;
    api.select(`call:${m.items[i].n}`);
    paint();
  }
  function selectionLine() {
    if (st.sel < 0 || !m) return F.selection([]);
    const i = st.sel;
    const parts = [[words.item(i)], [`run ${m.items[i].run}`, true]];
    if (i > 0) parts.push([`${Math.round(simOf(m, i - 1, i, st.mode) * 100)} % alike the one before`, true]);
    const l = likest(m, i, st.mode, 1)[0];
    if (l) parts.push([`most alike: ${words.item(l.j)} (${Math.round(l.sim * 100)} %)`, true]);
    F.selection(parts);
  }

  // ---- 2D pointer ----------------------------------------------------------------------
  F.c2d.addEventListener('pointermove', (e) => {
    if (!m) return;
    if (F.mode === 'rec' && recMap) {
      const a = recMap.at(e.offsetX, e.offsetY);
      if (!a) return F.tipAt(0, 0, null);
      const [i, j] = a;
      F.tipAt(e.offsetX, e.offsetY, [[`${words.item(i)} and ${words.item(j)}`, 'b'], [`${Math.round(simOf(m, i, j, st.mode) * 100)} % alike (context ${Math.round(simOf(m, i, j, 'context') * 100)} %, actions ${Math.round(simOf(m, i, j, 'actions') * 100)} %)`, 'm']]);
    } else if (map2) {
      const i = map2.nearest(e.offsetX, e.offsetY);
      F.tipAt(e.offsetX, e.offsetY, i >= 0 ? tipLines(i) : null);
    }
  });
  F.c2d.addEventListener('pointerleave', () => F.tipAt(0, 0, null));
  F.c2d.addEventListener('click', (e) => {
    if (F.mode === 'rec' && recMap) { const a = recMap.at(e.offsetX, e.offsetY); if (a) choose(a[0]); } else if (map2) choose(map2.nearest(e.offsetX, e.offsetY));
  });
  F.c2d.addEventListener('wheel', (e) => {
    e.preventDefault();
    if (F.mode === 'rec' && recMap) { const a = recMap.at(e.offsetX, e.offsetY); zoomRec(Math.exp(e.deltaY * 0.0015), a ? a[0] : undefined); } else { st.view.zoom *= Math.exp(-e.deltaY * 0.0015); paint(); }
  }, { passive: false });
  function zoomRec(f, about) {
    if (!m) return;
    const { a, b } = st.zoom;
    const span = Math.max(12, Math.min(m.N, Math.round((b - a) * f)));
    const c = about ?? (st.sel >= 0 ? st.sel : (a + b) / 2);
    const k = (c - a) / Math.max(1, b - a);
    const na = Math.max(0, Math.min(m.N - span, Math.round(c - span * k)));
    st.zoom = { a: na, b: na + span };
    refresh();
  }

  // ---- keys -------------------------------------------------------------------------------
  F.on('key', (e) => {
    if (!m) return false;
    const k = e.key;
    if (F.mode === '3d' && camera && cameraKey(e, camera, F.cgl.clientHeight)) { renderer.draw(); return true; }
    if (F.mode === 'rec' && (k === '+' || k === '=' || k === '-')) { zoomRec(k === '-' ? 1.6 : 0.6); return true; }
    if (F.mode === 'rec' && k === '0') { st.zoom = { a: 0, b: m.N }; refresh(); return true; }
    if (F.mode === '2d' && (k === '+' || k === '=' || k === '-')) { st.view.zoom *= k === '-' ? 0.8 : 1.25; paint(); return true; }
    if (F.mode === '2d' && k === '0') { st.view = { zoom: 1, px: 0, py: 0 }; paint(); return true; }
    if (F.mode === '2d' && e.shiftKey && k.startsWith('Arrow')) {
      st.view.px += k === 'ArrowLeft' ? 40 : k === 'ArrowRight' ? -40 : 0; st.view.py += k === 'ArrowUp' ? 40 : k === 'ArrowDown' ? -40 : 0; paint(); return true;
    }
    if (k === 'ArrowLeft' || k === 'ArrowRight') { choose(Math.max(0, Math.min(m.N - 1, (st.sel < 0 ? 0 : st.sel + (k === 'ArrowLeft' ? -1 : 1))))); keepInZoom(); return true; }
    if (k === 'Home' || k === 'End') { choose(k === 'Home' ? 0 : m.N - 1); keepInZoom(); return true; }
    if (k === 'PageUp' || k === 'PageDown') { choose(Math.max(0, Math.min(m.N - 1, (st.sel < 0 ? 0 : st.sel) + (k === 'PageUp' ? -10 : 10)))); keepInZoom(); return true; }
    if (k === 'ArrowUp' || k === 'ArrowDown') {
      const i = MODES.indexOf(st.mode);
      st.picked = true;
      setMeasure(MODES[(i + (k === 'ArrowDown' ? 1 : MODES.length - 1)) % MODES.length]);
      return true;
    }
    if (k === '[' || k === ']') {
      const xs = [...new Set([...st.findingSpans.map((f) => f.a), ...st.cuts])].sort((a, b) => a - b);
      const cur = st.sel < 0 ? (k === ']' ? -1 : m.N) : st.sel;
      const x = k === ']' ? xs.find((v) => v > cur) : [...xs].reverse().find((v) => v < cur);
      if (x != null) { choose(x); keepInZoom(); }
      return true;
    }
    if (k === 'Enter' && st.sel >= 0) { api.select(`call:${m.items[st.sel].n}`); return true; }
    if (k === 'v' || k === 'V') {
      const order = ['3d', '2d', 'rec'].filter((x) => x !== '3d' || F.gl2);
      F.setMode(order[(order.indexOf(F.mode) + 1) % order.length]);
      return true;
    }
    return false;
  });
  function keepInZoom() {
    if (F.mode !== 'rec' || st.sel < 0) return;
    const { a, b } = st.zoom;
    if (st.sel < a || st.sel >= b) { const span = b - a; const na = Math.max(0, Math.min(m.N - span, st.sel - Math.floor(span / 2))); st.zoom = { a: na, b: na + span }; refresh(); }
  }
  function setMeasure(v) { st.mode = v; measure.value = v; emb = null; P = null; rec = null; if (m) refresh(); }
  measure.addEventListener('change', () => { st.picked = true; setMeasure(measure.value); });
  F.on('mode', () => {
    if (!st.picked) { const want = F.mode === 'rec' ? 'both' : 'context'; if (want !== st.mode) return setMeasure(want); }
    if (!m) return;
    if ((F.mode === 'rec' && !rec) || (F.mode !== 'rec' && !P)) refresh(); else paint();
  });
  F.on('theme', () => { pal = readPalette(F.root); st.lut = ramp(pal); renderer?.setClear(pal.bg); paint(); });
  const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(() => { if (F.mode !== '3d') paint(); }) : null;
  ro?.observe(F.stage);

  return {
    select(ref) {
      const [kind, id] = parseRef(ref);
      if (!m || kind !== 'call') return;
      const i = m.items.findIndex((x) => x.n === +id);
      if (i >= 0 && i !== st.sel) { st.sel = i; keepInZoom(); paint(); }
    },
    update() { invalidate(api.source); emb = null; P = null; rec = null; load(); }, // the head moved: read and build again
    destroy() { dead = true; C.stop(); ro?.disconnect(); detach?.(); renderer?.destroy(); F.destroy(); },
    testApi() {
      return {
        stats: () => ({ ...stats, mode: F.mode, measure: st.mode, N: m?.N || 0, sel: st.sel, gl: renderer?.stats() || null, zoom: st.zoom }),
        renderer: () => renderer,
        sim: (i, j, mode) => simOf(m, i, j, mode || st.mode),
        itemOf: (n) => m?.items.findIndex((x) => x.n === n),
        /** A stage point of item i (3D: projected; 2D path; the recurrence's diagonal cell). */
        pointOf(i) {
          if (F.mode === '3d') { renderer.sync(); return renderer.project([P[i * 3], P[i * 3 + 1], P[i * 3 + 2]]); }
          if (F.mode === '2d') return map2.toScreen(i);
          const span = rec.b - rec.a;
          const s = recMap.ox + ((i - rec.a + 0.5) / span) * recMap.side;
          return [s, recMap.oy + ((i - rec.a + 0.5) / span) * recMap.side];
        },
        rec: () => rec,
      };
    },
  };
}
