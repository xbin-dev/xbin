/**
 * trace/views3d/volume.js — the context volume: x = the calls of a run, y =
 * the place in the prompt (token offset), z = a sheet per part group; each
 * part a ribbon across the calls that hold it in place. In front, a veil
 * over what the provider read from its cache, its top the cache line; a
 * mark where each request first differs from the one before. What it shows
 * that a flat graph cannot: WHERE in the prompt a change happened, and
 * what it did to caching — a note rewritten early in the prompt shows as a
 * red mark low in the stack with no veil above it.
 *
 * 2D (the default under reduced motion or without WebGL2): the same as a
 * heat map, calls × offset.
 */
import { readPalette, GROUPS } from '../gl/colors.js';
import { createRenderer } from '../gl/renderer.js';
import { createCamera, attachControls, cameraKey } from '../gl/camera.js';
import { viewFrame, reducedMotion, fit2d } from './frame.js';
import { loadIndex, loadSteps, recipes, lanesOf, parseRef, invalidate } from './data.js';
import { buildVolume, columnAt, partAt, markedParts } from './volume-model.js';
import { glLayers, glLabels, worldOf, draw2d, labels2d, WORLD } from './volume-draw.js';
import { pickSamples, coarseToFine, fmtTok, FLAG } from './lod.js';
import { hitZ } from '../gl/math.js';

/** How many recipes the volume reads for a lane at most (the rest are stood for by their neighbours). */
export const BUDGET = 400;

const CAPTION = 'Each call\'s prompt as a stack, bottom = its start. A part keeps its colour across the calls that hold it in place. '
  + 'Veiled: what the provider read from its cache. A red mark low in a stack: the request changed early on, and everything above it was sent anew.';

export function mount(el, api) {
  const reduced = reducedMotion();
  const F = viewFrame(el, {
    id: 'volume', title: 'Context volume', caption: CAPTION,
    modes: [['2d', '2D heat map'], ['3d', '3D volume']],
    mode: '2d',
    keys: [['←→', 'call'], ['↑↓', 'group'], ['[ ]', 'change'], ['⇧ arrows', 'turn'], ['+ −', 'zoom'], ['0', 'reset'], ['V', '2D/3D']],
  });
  F.setMode(F.gl2 && !reduced ? '3d' : '2d');
  const st = { focus: -1, sel: -1, part: '', run: '', view: null, marked: new Map() };
  let findings = [];
  let pal = readPalette(F.root);
  let index = null, steps = [], lanes = new Map(), lane = [], loaded = new Map(), vol = null, map2d = null;
  let renderer = null, camera = null, detach = null, rebuildT = 0, dead = false, gen = 0;
  const t0 = performance.now();
  const stats = { firstFrame: null, refined: null, samples: 0, loaded: 0 };
  const drawn = () => { if (stats.firstFrame == null && vol) stats.firstFrame = performance.now() - t0; };
  const loader = recipes(api.source);
  const runSelect = F.root.ownerDocument.createElement('select');
  runSelect.setAttribute('aria-label', 'Run');
  runSelect.addEventListener('change', () => setRun(runSelect.value));

  const words = {
    callAt: (x) => (lane[Math.max(0, Math.min(lane.length - 1, Math.floor(x)))] !== undefined ? index.n[lane[Math.floor(x)]] : ''),
    group: (g) => GROUPS[g][0],
    callout: (k) => `call ${k.n}: changed at ${fmtTok(k.div)} (${k.kind || 'a part'})${k.uncached != null ? `, ${fmtTok(k.uncached)} not from cache` : ''}`,
    sel: (x) => `call ${words.callAt(x)}`,
  };

  F.legend([
    ...GROUPS.slice(0, 8).map(([g, tok, what]) => ({ swatch: `var(${tok})`, text: `${g}: ${what}` })),
    { line: '', text: 'cache line: tokens the provider read from its cache (veiled below)' },
    { line: 'bad', text: 'the request differs from here up' },
    { line: 'dash', text: 'compaction' },
  ]);

  // ---- loading -------------------------------------------------------------------------
  F.loading(true);
  F.status('Reading the call index', true);
  (async () => {
    try {
      index = await loadIndex(api.source);
      if (dead) return;
      lanes = lanesOf(index);
      if (!index.count) return eventLogOnly();
      const runs = [...lanes.keys()];
      const order = (api.head.runs || []).map((r) => r.id).filter((id) => lanes.has(id));
      for (const r of runs) if (!order.includes(r)) order.push(r);
      for (const r of order) {
        const o = runSelect.ownerDocument.createElement('option');
        o.value = r;
        const meta = (api.head.runs || []).find((x) => x.id === r);
        o.textContent = `${meta?.depth ? 'sub-run' : 'run'} ${r}${meta?.title ? `: ${meta.title}` : ''} (${lanes.get(r).length} calls)`;
        runSelect.appendChild(o);
      }
      if (order.length > 1) F.extra.appendChild(runSelect);
      loadSteps(api.source).then((s) => { if (!dead) { steps = s; rebuild(); } }).catch(() => {});
      if (api.head.caps?.findings) api.source.findings({}).then((f) => { if (!dead) { findings = f.items || []; rebuild(); } }).catch(() => {});
      setRun(order[0]);
    } catch (e) { fail(e); }
  })();

  function fail(e) {
    F.loading(false);
    F.status('');
    F.truth(`The trajectory could not be read: ${e?.body?.error || e?.message || e}`);
  }

  function setRun(r) {
    if (!lanes.has(r)) return;
    st.run = r;
    runSelect.value = r;
    lane = lanes.get(r);
    loaded = new Map();
    st.sel = -1;
    st.view = { x0: 0, x1: lane.length, y1: 0 };
    rebuild(true);
    loadLane(++gen);
  }

  function loadLane(g) {
    const col = index.col;
    const samples = pickSamples(lane, col, BUDGET);
    const must = new Set([lane[0], lane[lane.length - 1]]);
    for (let i = 1; i < lane.length; i++) if ((col.flags[lane[i]] & FLAG.compacted) || (col.cached[lane[i - 1]] > 2048 && col.cached[lane[i]] < col.cached[lane[i - 1]] * 0.5)) { must.add(lane[i - 1]); must.add(lane[i]); }
    const order = coarseToFine(samples, must);
    stats.samples = order.length;
    let done = 0;
    F.status(`Reading requests: 0 of ${order.length}`, true);
    for (const row of order) {
      loader.get(index.n[row]).then((rc) => {
        if (dead || g !== gen) return;
        loaded.set(row, rc);
        done++;
        stats.loaded = done;
        F.status(done < order.length ? `Reading requests: ${done} of ${order.length}` : statusDone(order.length), done < order.length);
        if (done === order.length) { clearTimeout(rebuildT); rebuildT = 0; rebuild(); stats.refined = performance.now() - t0; } else schedule(); // the last read draws now, and nothing after it
      }, (e) => { if (!dead && g === gen) { done++; F.truth(`A request could not be read: ${e?.body?.error || e?.message}`); } });
    }
    truthNotes(order.length);
  }
  const statusDone = (k) => `${k === lane.length ? `All ${k}` : `${k} of ${lane.length}`} requests of run ${st.run}`;

  function truthNotes(k) {
    const notes = [];
    const col = index.col;
    let recon = 0;
    for (const r of lane) if (col.flags[r] & FLAG.reconstructed) recon++;
    if (recon) notes.push(`${recon} of these requests are reconstructed: re-assembled after the fact, not recorded when sent (see each request's drift).`);
    if (api.head.source === 'connector') notes.push('Seen at the LLM connector: each message is one part and its kind is inferred; compactions are inferred from requests that shrank.');
    if (k < lane.length) notes.push(`Requests of ${k} of ${lane.length} calls are read; each stands for the calls up to the next one read.`);
    if (lane.every((r) => col.cached[r] < 0)) notes.push('The provider did not report cached tokens: there is no cache line.');
    F.truth(notes.join(' ') || null);
  }

  /** The event log only: no request was seen. Draw what the agent reported, and say so. */
  function eventLogOnly() {
    loadSteps(api.source).then((s) => {
      if (dead) return;
      const usage = s.filter((x) => x.kind === 'usage');
      F.truth('This trajectory is the event log only: no request was seen, so where anything sat in the prompt is not known. '
        + (usage.length ? 'Drawn instead: the context size the agent reported at each turn\'s end.' : 'The agent reported no context size either.'));
      lane = usage.map((_, i) => i);
      index = { count: usage.length, n: Int32Array.from(usage.map((_, i) => i + 1)), col: { flags: new Float64Array(usage.length), cached: new Float64Array(usage.length).fill(-1),
        in: Float64Array.from(usage.map((u) => u.used)), at: new Float64Array(usage.length), 'g.other': Float64Array.from(usage.map((u) => u.used)) }, dict: {} };
      st.view = { x0: 0, x1: Math.max(1, lane.length), y1: 0 };
      words.callAt = (x) => `turn ${Math.floor(x) + 1}`;
      F.caption('The context size the agent reported at the end of each turn (the event log has no requests).');
      rebuild(true);
      F.status(`${usage.length} reports of the context's size`);
    }).catch(fail);
  }

  // ---- building and drawing -----------------------------------------------------------
  api.on?.('findings', (f) => { findings = Array.isArray(f) ? f : f?.items || []; rebuild(); });
  function schedule() {
    if (rebuildT) return;
    rebuildT = setTimeout(() => { rebuildT = 0; rebuild(); }, 150);
  }
  function rebuild(first = false) {
    if (dead || !index || !st.view) return;
    vol = buildVolume({ index, lane, loaded, steps, t0: api.head.t0 });
    st.marked = markedParts(vol, findings);
    if (first || !st.view.y1) st.view.y1 = vol.maxTok * 1.04;
    paint();
    if (lane.length) F.loading(false);
  }
  function paint() {
    if (!vol) return;
    if (F.mode === '3d') paint3d(); else paint2d();
    selectionLine();
  }
  function paint2d() {
    F.cgl.hidden = true;
    F.c2d.hidden = false;
    const { ctx, w, h } = fit2d(F.c2d);
    map2d = draw2d(ctx, w, h, vol, pal, st, st.view);
    F.labels.set(labels2d(vol, st, words, map2d, st.view));
    F.labels.place((p) => p, w, h);
    drawn();
  }
  function ensureGl() {
    if (renderer) return true;
    const W = worldOf(vol);
    camera = createCamera({ target: [WORLD.XW / 2, 0.45, W.front / 2], distance: 3.1, yaw: -0.42, pitch: 0.24, fov: 0.45, reduced });
    renderer = createRenderer(F.cgl, {
      camera, clear: pal.bg,
      onFrame: () => { if (F.mode !== '3d') return; placeLabels3d(); drawn(); }, // a 2D drawing owns the labels
      onLost: () => F.status('The graphics context was lost; waiting for it to come back'),
      onRestored: () => { F.status(statusDone(stats.samples)); paint(); },
    });
    if (!renderer) { F.setMode('2d'); return false; }
    detach = attachControls(F.cgl, camera, { change: () => renderer.draw(), click: click3d, hover: hover3d });
    fitCamera();
    return true;
  }
  /** Frame the box the volume fills (its labels' room included). */
  function fitCamera() {
    const W = worldOf(vol);
    const box = [];
    for (const x of [-0.1, WORLD.XW + 0.25]) for (const y of [-0.05, WORLD.YH * 1.12]) for (const z of [0, W.front]) box.push([x, y, z]);
    const s = renderer.size();
    camera.fit(box, s.w / s.h, 0.94);
  }
  function paint3d() {
    F.c2d.hidden = true;
    F.cgl.hidden = false;
    if (!ensureGl()) return paint2d();
    const L = glLayers(vol, pal, st);
    for (const [name, layer] of Object.entries(L)) renderer.set(name, layer);
    F.labels.set(glLabels(vol, st, words));
    renderer.draw();
  }
  function placeLabels3d() {
    const s = renderer.size();
    F.labels.place((p) => renderer.project(p), s.w, s.h);
  }

  // ---- picking --------------------------------------------------------------------------
  /** What is under a point of the stage: {x (lane position), y (tokens), part} or null. */
  function at3d(px, py) {
    const hit = renderer.pick(px, py);
    if (!hit || hit.layer !== 'ribbons') return null;
    const W = worldOf(vol);
    const g = vol.ribbons.g[hit.index];
    const r = renderer.ray(px, py);
    const p = r && hitZ(r, W.z[g]);
    if (!p) return null;
    const x = p[0] / W.sx, y = p[1] / W.sy;
    const c = columnAt(vol, x);
    return { x: Math.floor(x), y, c, part: partAt(c, y) || (vol.coarse ? null : null), ribbon: hit.index };
  }
  function at2d(px, py) {
    if (!map2d) return null;
    const [x, y] = map2d.fromScreen(px, py);
    if (x < 0 || x >= lane.length) return null;
    const c = columnAt(vol, x);
    return { x: Math.floor(x), y, c, part: partAt(c, y) };
  }
  function tipFor(a) {
    if (!a) return null;
    const n = words.callAt(a.x), r = lane[a.x];
    const col = index.col;
    const lines = [[`call ${n}`, 'b'], [`prompt ${fmtTok(col.in[r])} tokens${col.cached[r] >= 0 ? `, ${fmtTok(col.cached[r])} from cache` : ''}`, 'm']];
    if (a.part) lines.push([`${a.part.kind}: ${fmtTok(a.part.tok)} tokens at ${fmtTok(a.part.off)}`], [`part ${a.part.h.slice(0, 12)}`, 'm']);
    if (a.c?.div != null) lines.push([`differs from the request before from ${fmtTok(a.c.div)} up`, 'm']);
    return lines;
  }
  function hover3d(px, py) { if (px == null) return F.tipAt(0, 0, null); F.tipAt(px, py, tipFor(at3d(px, py))); }
  function click3d(px, py) { choose(at3d(px, py)); }
  function choose(a) {
    if (!a) return;
    selectX(a.x, false);
    if (a.part) { st.part = a.part.h; api.select(`part:${a.part.h}`); } else api.select(`call:${words.callAt(a.x)}`);
    paint();
  }
  F.c2d.addEventListener('pointermove', (e) => { const a = at2d(e.offsetX, e.offsetY); F.tipAt(e.offsetX, e.offsetY, tipFor(a)); });
  F.c2d.addEventListener('pointerleave', () => F.tipAt(0, 0, null));
  F.c2d.addEventListener('click', (e) => choose(at2d(e.offsetX, e.offsetY)));
  F.c2d.addEventListener('wheel', (e) => {
    e.preventDefault();
    const [x] = map2d ? map2d.fromScreen(e.offsetX, e.offsetY) : [0];
    zoom2d(Math.exp(e.deltaY * 0.0015), x);
  }, { passive: false });
  function zoom2d(f, about) {
    const v = st.view, span = Math.max(4, Math.min(lane.length, (v.x1 - v.x0) * f));
    const c = about ?? (v.x0 + v.x1) / 2;
    const k = (c - v.x0) / Math.max(1e-6, v.x1 - v.x0);
    v.x0 = Math.max(0, Math.min(lane.length - span, c - span * k));
    v.x1 = v.x0 + span;
    paint();
  }
  function pan2d(dx) {
    const v = st.view, span = v.x1 - v.x0;
    v.x0 = Math.max(0, Math.min(lane.length - span, v.x0 + dx * span));
    v.x1 = v.x0 + span;
    paint();
  }

  // ---- selection and keys ---------------------------------------------------------------
  function selectX(x, tell = true) {
    if (!lane.length) return;
    st.sel = Math.max(0, Math.min(lane.length - 1, x));
    if (F.mode === '2d') { // keep it in sight
      const v = st.view;
      if (st.sel < v.x0 || st.sel >= v.x1) { const span = v.x1 - v.x0; v.x0 = Math.max(0, Math.min(lane.length - span, st.sel - span / 2)); v.x1 = v.x0 + span; }
    }
    if (tell) api.select(`call:${words.callAt(st.sel)}`);
    paint();
  }
  function selectionLine() {
    if (st.sel < 0 || !index) return F.selection([]);
    const r = lane[st.sel], col = index.col;
    const c = columnAt(vol, st.sel);
    const parts = [[`call ${index.n[r]}`], [`${fmtTok(col.in[r])} in`, true]];
    if (col.cached[r] >= 0) parts.push([`${fmtTok(col.cached[r])} from cache`, true]);
    if (c?.div != null) parts.push([`differs from ${fmtTok(c.div)} up${c.divAt >= 0 ? ` (${c.recipe.kind[c.divAt]})` : ''}`, true]);
    if (st.focus >= 0) parts.push([`group ${GROUPS[st.focus][0]}`, true]);
    F.selection(parts);
  }
  const changes = () => [...new Set([...vol.marks.map((m) => m.x), ...vol.callouts.map((k) => k.x)])].sort((a, b) => a - b);
  F.on('key', (e) => {
    if (!vol) return false;
    const k = e.key;
    if (F.mode === '3d' && camera && cameraKey(e, camera, F.cgl.clientHeight)) { renderer.draw(); return true; }
    if (F.mode === '2d' && e.shiftKey && (k === 'ArrowLeft' || k === 'ArrowRight')) { pan2d(k === 'ArrowLeft' ? -0.2 : 0.2); return true; }
    if (F.mode === '2d' && (k === '+' || k === '=' || k === '-')) { zoom2d(k === '-' ? 1.4 : 0.7, st.sel >= 0 ? st.sel : undefined); return true; }
    if (F.mode === '2d' && k === '0') { st.view = { x0: 0, x1: lane.length, y1: vol.maxTok * 1.04 }; paint(); return true; }
    if (k === 'ArrowLeft' || k === 'ArrowRight') { selectX(st.sel < 0 ? 0 : st.sel + (k === 'ArrowLeft' ? -1 : 1)); return true; }
    if (k === 'PageUp' || k === 'PageDown') { selectX((st.sel < 0 ? 0 : st.sel) + (k === 'PageUp' ? -10 : 10)); return true; }
    if (k === 'Home' || k === 'End') { selectX(k === 'Home' ? 0 : lane.length - 1); return true; }
    if (k === '[' || k === ']') {
      const xs = changes();
      const cur = st.sel < 0 ? (k === ']' ? -1 : lane.length) : st.sel;
      const x = k === ']' ? xs.find((v) => v > cur) : [...xs].reverse().find((v) => v < cur);
      if (x != null) selectX(x);
      return true;
    }
    if (k === 'ArrowUp' || k === 'ArrowDown') {
      const planes = worldOf(vol).planes;
      const i = planes.indexOf(st.focus);
      const j = k === 'ArrowUp' ? (i < 0 ? 0 : i + 1) : (i < 0 ? planes.length - 1 : i - 1);
      st.focus = j >= 0 && j < planes.length ? planes[j] : -1;
      paint();
      return true;
    }
    if (k === 'Escape' && (st.focus >= 0 || st.part)) { st.focus = -1; st.part = ''; paint(); return true; }
    if (k === 'Enter' && st.sel >= 0) { api.select(`call:${words.callAt(st.sel)}`); return true; }
    if (k === 'v' || k === 'V') { F.setMode(F.mode === '3d' ? '2d' : '3d'); return true; }
    return false;
  });
  F.on('mode', () => paint());
  F.on('theme', () => { pal = readPalette(F.root); renderer?.setClear(pal.bg); paint(); });
  const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(() => { if (F.mode === '2d') paint(); }) : null;
  ro?.observe(F.stage);

  return {
    select(ref) {
      const [kind, id] = parseRef(ref);
      if (!index || !vol) return;
      if (kind === 'call') {
        const n = +id;
        let x = lane.findIndex((r) => index.n[r] === n);
        if (x < 0) { // another run's call: show its run
          for (const [run, rows] of lanes) if (rows.some((r) => index.n[r] === n)) { setRun(run); x = lane.findIndex((r) => index.n[r] === n); break; }
        }
        if (x >= 0) selectX(x, false);
      } else if (kind === 'part') { st.part = id; paint(); }
      else if (kind === 'cmp') { const m = vol.marks.find((v) => v.ref === ref); if (m) selectX(m.x, false); }
    },
    update() {
      // the head moved: read the index again and keep what was read
      invalidate(api.source);
      loadIndex(api.source).then((ix) => {
        if (dead) return;
        index = ix; lanes = lanesOf(ix);
        if (lanes.has(st.run)) { lane = lanes.get(st.run); rebuild(); loadLane(++gen); }
        loadSteps(api.source).then((s2) => { if (!dead) { steps = s2; rebuild(); } }).catch(() => {});
      }).catch(fail);
    },
    destroy() {
      dead = true;
      loader.cancel();
      clearTimeout(rebuildT);
      ro?.disconnect();
      detach?.();
      renderer?.destroy();
      F.destroy();
    },
    /** For the UI harness: timings, the renderer's state, what the drawing holds. */
    testApi() {
      return {
        stats: () => ({ ...stats, mode: F.mode, gl: renderer?.stats() || null, ribbons: vol?.ribbons.count || 0, callouts: vol?.callouts || [], marks: vol?.marks || [], sel: st.sel, focus: st.focus, part: st.part, run: st.run }),
        renderer: () => renderer,
        pickAt: (x, y) => (F.mode === '3d' ? at3d(x, y) : at2d(x, y)),
        project: (x, y) => { // a lane position and a token offset → a stage point (the front plane in 3D)
          if (F.mode === '2d') return map2d?.toScreen(x, y);
          const W = worldOf(vol);
          renderer.sync();
          return renderer.project([x * W.sx, y * W.sy, W.front]);
        },
        worldPoint: (x, y, g) => { const W = worldOf(vol); renderer.sync(); return renderer.project([x * W.sx, y * W.sy, W.z[g]]); },
        /** Where a part of call n is on the stage (its biggest part when no hash is given): {h, at: [x, y]} or null. */
        partPoint(n, h) {
          const x = lane.findIndex((r) => index.n[r] === n);
          const c = x >= 0 ? columnAt(vol, x) : null;
          if (!c?.recipe) return null;
          const rc = c.recipe;
          let k = h ? rc.h.indexOf(h) : 0;
          if (!h) for (let j = 1; j < rc.h.length; j++) if (rc.tok[j] > rc.tok[k]) k = j;
          if (k < 0) return null;
          const y = rc.off[k] + rc.tok[k] / 2;
          if (F.mode === '2d') return { h: rc.h[k], at: map2d.toScreen(x + 0.5, y) };
          const W = worldOf(vol);
          renderer.sync();
          return { h: rc.h[k], at: renderer.project([(x + 0.5) * W.sx, y * W.sy, W.z[rc.g[k]]]) };
        },
        camera: () => camera,
      };
    },
  };
}
