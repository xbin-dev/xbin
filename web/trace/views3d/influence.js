/**
 * trace/views3d/influence.js — the influence map: which few sentences of the
 * prompt drive many of the agent's decisions. Sentences of instruction
 * files, system sections, notes and the person's messages in the middle;
 * the analyses' explanations (decisions, problems, "Ask why" claims) on the
 * left, joined to the sentences they cite (verified by the host); the
 * actions (tool calls, alike ones as one) on the right, joined to the
 * sentences that were in the context when they were made and share rare
 * words with their arguments — a possible influence found with no model.
 * A sentence with many lines is one that steers the agent. The 2D force
 * layout is the default; 3D is an option.
 */
import { readPalette, GROUPS, GROUP_INDEX, css, mix, rgba8 } from '../gl/colors.js';
import { createRenderer, packer } from '../gl/renderer.js';
import { createCamera, attachControls, cameraKey } from '../gl/camera.js';
import { PART_GROUP } from '../model/shapes.js';
import { viewFrame, reducedMotion, fit2d } from './frame.js';
import { loadIndex, loadSteps, loadAnalyses, recipes, lanesOf, parseRef, invalidate } from './data.js';
import { buildInfluence, COLUMN } from './influence-model.js';
import { forceLayout } from './force.js';

const CAPTION = 'Sentences of the prompt in the middle. Left: explanations from the analyses, joined to the sentences they cite. '
  + 'Right: the agent\'s actions, joined to sentences that were in its context and share rare words with the action\'s arguments. More lines: more influence.';
const DIRECTIVE = (kind) => kind && (kind.startsWith('sys.') || kind === 'instr.file' || kind === 'mcp.instr' || kind === 'msg.user') && kind !== 'sys.date' && kind !== 'sys.summary';

/** Where a part came from, in a few words. */
export function sourceWords(p) {
  const s = p?.source || {};
  switch (s.kind) {
    case 'file': case 'match': return (s.file || '').split('/').pop() || 'a file';
    case 'memory': return `note ${s.name || ''}`.trim();
    case 'msg': return p.kind === 'msg.user' ? 'the person' : (s.name || 'a message');
    case 'go': return s.name || 'the agent\'s prompt';
    case 'mcp': return `MCP ${s.name || ''}`.trim();
    case 'ask': return 'the task';
    case 'class': return `class ${s.id || ''}`.trim();
    case 'skill': return `skill ${s.name || ''}`.trim();
    case 'live': return s.name || 'live state';
    default: return p?.kind || 'a part';
  }
}
const cut = (s, n) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

export function mount(el, api) {
  const reduced = reducedMotion();
  const F = viewFrame(el, {
    id: 'influence', title: 'Influence', caption: CAPTION,
    modes: [['2d', '2D force'], ['3d', '3D force']],
    mode: '2d',
    keys: [['←→', 'node'], ['↑↓', 'kind'], ['[ ]', 'explanation'], ['⇧ arrows', 'turn'], ['+ −', 'zoom'], ['0', 'reset'], ['V', '2D/3D']],
  });
  const st = { sel: -1, focus: '', view: { zoom: 1, px: 0, py: 0 } };
  let pal = readPalette(F.root);
  let G = null, P2 = null, P3 = null, renderer = null, camera = null, detach = null, dead = false, map2 = null, parts = new Map();
  const t0 = performance.now();
  const stats = { firstFrame: null, ready: false, nodes: 0, edges: 0 };
  const drawn = () => { if (stats.firstFrame == null) stats.firstFrame = performance.now() - t0; };
  F.legend([
    { swatch: 'var(--bx-accent)', text: 'square: an explanation (a decision, a problem, a claim)' },
    { swatch: 'var(--bx-term-magenta)', text: 'disc: a sentence, coloured by its part\'s group' },
    { swatch: 'var(--bx-term-cyan)', text: 'ring: an action (alike tool calls as one)' },
    { line: '', text: 'cited, verified' },
    { line: 'dash', text: 'possible: in context, shares rare words' },
  ]);
  F.loading(true);
  F.status('Reading the analyses and the prompt', true);

  load();
  async function load() {
    try {
      const [index, steps, analyses] = await Promise.all([loadIndex(api.source), loadSteps(api.source), loadAnalyses(api.source)]);
      if (dead) return;
      const tools = steps.filter((s) => s.kind === 'tool');
      const hashes = new Set();
      for (const s of steps) if ((s.kind === 'msg' && s.role === 'user') || s.kind === 'steer' || s.kind === 'memory') if (s.part) hashes.add(s.part);
      for (const an of analyses) for (const c of citesOf(an)) hashes.add(c.part);
      // the system prompt's sections: from the requests where it may have changed
      if (index.count) {
        const R = recipes(api.source);
        const lanes = lanesOf(index);
        const want = new Set();
        for (const rows of lanes.values()) if (rows.length) want.add(index.n[rows[0]]);
        for (const s of steps) if (s.kind === 'compaction' && s.after) want.add(s.after);
        const rcs = await Promise.all([...want].slice(0, 24).map((n) => R.get(n).catch(() => null)));
        for (const rc of rcs) if (rc) rc.h.forEach((h, k) => { if (DIRECTIVE(rc.kind[k])) hashes.add(h); });
      }
      const list = [...hashes];
      for (let i = 0; i < list.length; i += 64) {
        const ans = await api.source.parts({ hashes: list.slice(i, i + 64), limit: 8000 });
        for (const p of ans.parts) parts.set(p.h, p);
      }
      if (dead) return;
      const directive = list.filter((h) => DIRECTIVE(parts.get(h)?.kind));
      G = buildInfluence({ analyses, parts, directive, tools, presence: index.count > 0 });
      stats.nodes = G.nodes.length; stats.edges = G.edges.length;
      const notes = [];
      const cited = G.edges.some((e) => e.kind === 'cite');
      if (!analyses.length) notes.push('No analysis of this trajectory has finished: only possible influence is drawn (rare words a sentence in the context shares with an action), found with no model. "Summarise" or "Ask why" add cited ones.');
      else if (!cited) notes.push(`${analyses.length} analys${analyses.length > 1 ? 'es have' : 'is has'} finished, and none cites the request: only possible influence is drawn (rare words a sentence in the context shares with an action), found with no model.`);
      if (!index.count) notes.push('The event log only: what was in the context at each action is not known; a sentence counts from when it was first seen.');
      if (G.rejected) notes.push(`${G.rejected} citation${G.rejected > 1 ? 's' : ''} the host rejected ${G.rejected > 1 ? 'are' : 'is'} not drawn.`);
      if (G.unsupported) notes.push(`${G.unsupported} claim${G.unsupported > 1 ? 's' : ''} with no verified citation ${G.unsupported > 1 ? 'are' : 'is'} drawn hollow: not supported by the request.`);
      if (G.cut) notes.push(`The ${G.nodes.length} most linked nodes are drawn of ${G.nodes.length + G.cut}.`);
      F.truth(notes.join(' ') || null);
      if (!G.nodes.length) { F.loading(false); F.status('Nothing to draw'); return; }
      layout();
      sideList();
      F.loading(false);
      F.status(`${G.nodes.filter((x) => x.type === 'S').length} sentences, ${G.nodes.filter((x) => x.type === 'E').length} explanations, ${G.nodes.filter((x) => x.type === 'A').length} actions`);
      F.setMode(F.mode); // draws
      stats.ready = true;
    } catch (e) {
      F.loading(false);
      F.status('');
      F.truth(`The trajectory could not be read: ${e?.body?.error || e?.message || e}`);
    }
  }

  function citesOf(an) {
    return [...(an.overview?.decisions || []), ...(an.overview?.problems || []), ...(an.answer?.claims || [])].flatMap((x) => x.cites || []);
  }

  function layout() {
    const edges = G.edges.map((e) => [e.a, e.b, e.kind === 'cite' ? 2 : e.kind === 'target' ? 0.6 : e.w]);
    const anchor = (i) => [COLUMN[G.nodes[i].type], null, null];
    const mass = G.nodes.map((x) => 1 + Math.min(3, Math.sqrt(x.weight) / 2));
    P2 = forceLayout(G.nodes.length, edges, { seed: 7, dims: 2, anchor, mass });
    P3 = null;
  }
  const ensure3 = () => { if (!P3) P3 = forceLayout(G.nodes.length, G.edges.map((e) => [e.a, e.b, e.kind === 'cite' ? 2 : 0.6]), { seed: 7, dims: 3, anchor: (i) => [COLUMN[G.nodes[i].type], null, null], mass: G.nodes.map((x) => 1 + Math.min(3, Math.sqrt(x.weight) / 2)) }); return P3; };

  // ---- words, colours ------------------------------------------------------------------
  let room = 60; // the characters a label has, by the stage's width
  const nodeWords = (x) => (x.type === 'S' ? `${sourceWords(parts.get(x.h))}: “${cut(x.text, room + 4)}”`
    : x.type === 'E' ? `${x.what}${x.supported === false ? ' (not supported)' : ''}: ${cut(x.text, room)}`
      : `${x.name} ${cut(argsWords(x.args), room - 12)}${x.tools.length > 1 ? ` ×${x.tools.length}` : ''}`);
  const argsWords = (a) => { try { return Object.values(JSON.parse(a)).join(' '); } catch { return a || ''; } };
  const nodeColor = (x) => {
    if (x.type === 'S') return pal.groups[GROUP_INDEX[PART_GROUP[x.kind] || 'other']] || pal.muted;
    if (x.type === 'A') return pal.cyan;
    if (x.what === 'problem') return x.sev === 'bad' ? pal.bad : pal.warn;
    if (x.supported === false) return pal.muted;
    return pal.accent;
  };
  const radius = (x) => 4 + Math.min(10, Math.sqrt(x.weight) * 2.2);
  const linked = () => { const s = new Set(); if (st.sel < 0) return s; for (const e of G.edges) if (e.a === st.sel || e.b === st.sel) { s.add(e.a); s.add(e.b); } return s; };

  // ---- drawing -----------------------------------------------------------------------------
  function paint() {
    if (!G) return;
    if (F.mode === '3d') return paint3d();
    F.cgl.hidden = true;
    F.c2d.hidden = false;
    const { ctx, w, h } = fit2d(F.c2d);
    ctx.fillStyle = css(pal.bg);
    ctx.fillRect(0, 0, w, h);
    const side = F.root.querySelector('.t3-side');
    if (side) side.hidden = !G.drivers.length || w <= 1100; // a narrow stage keeps the drawing; the list is in the selection line's words
    const sideRoom = side && !side.hidden ? side.offsetWidth + 16 : 0;
    const left = Math.min(380, w * 0.26), right = Math.min(380, w * 0.26) + sideRoom; // room for the labels: explanations' on the left, the rest on the right
    room = Math.max(24, Math.floor(left / 8) - 4);
    const sx = Math.max(40, (w - left - right) / 2) * st.view.zoom, sy = (h - 60) / 2.2 * st.view.zoom;
    const cx = left + (w - left - right) / 2 + st.view.px, cy = h / 2 + st.view.py;
    const X = (i) => cx + P2[i * 2] * sx, Y = (i) => cy + P2[i * 2 + 1] * sy;
    const near = linked();
    const dimmed = (i) => (st.sel >= 0 && !near.has(i)) || (st.focus && G.nodes[i].type !== st.focus);
    for (const e of G.edges) {
      const faded = dimmed(e.a) || dimmed(e.b);
      ctx.setLineDash(e.kind === 'possible' ? [4, 3] : e.kind === 'target' ? [1, 3] : []);
      ctx.strokeStyle = css(e.kind === 'cite' ? pal.accent : pal.muted, faded ? 0.15 : e.kind === 'cite' ? 0.95 : 0.6);
      ctx.lineWidth = e.kind === 'cite' ? 2 : Math.max(1, e.w);
      ctx.beginPath(); ctx.moveTo(X(e.a), Y(e.a)); ctx.lineTo(X(e.b), Y(e.b)); ctx.stroke();
    }
    ctx.setLineDash([]);
    G.nodes.forEach((x, i) => {
      const r = radius(x), c = nodeColor(x), a = dimmed(i) ? 0.3 : 1;
      ctx.fillStyle = css(c, a);
      ctx.strokeStyle = css(c, a);
      ctx.lineWidth = 2.5;
      if (x.type === 'E') { if (x.supported === false) ctx.strokeRect(X(i) - r, Y(i) - r, 2 * r, 2 * r); else ctx.fillRect(X(i) - r, Y(i) - r, 2 * r, 2 * r); }
      else if (x.type === 'A') { ctx.beginPath(); ctx.arc(X(i), Y(i), r, 0, Math.PI * 2); ctx.stroke(); }
      else { ctx.beginPath(); ctx.arc(X(i), Y(i), r, 0, Math.PI * 2); ctx.fill(); }
      if (i === st.sel) { ctx.strokeStyle = css(pal.focus); ctx.lineWidth = 2; ctx.beginPath(); ctx.arc(X(i), Y(i), r + 6, 0, Math.PI * 2); ctx.stroke(); }
    });
    map2 = { X, Y, nearest(px, py) { let best = -1, bd = 400; G.nodes.forEach((x, i) => { const d = (X(i) - px) ** 2 + (Y(i) - py) ** 2; if (d < Math.max(bd, radius(x) ** 2) && d < bd + radius(x) ** 2) { bd = d; best = i; } }); return best; } };
    F.labels.set(nodeLabels((i) => [X(i), Y(i), 0.5]));
    F.labels.place((p) => p, w, h);
    selectionLine();
    drawn();
  }
  function nodeLabels(toP) {
    const out = [];
    G.nodes.forEach((x, i) => {
      if (st.focus && x.type !== st.focus) return;
      const right = x.type !== 'E';
      out.push({ p: toP(i), text: nodeWords(x), cls: i === st.sel ? 'sel' : x.type === 'S' ? 'node' : 'tick', anchor: right ? 'l' : 'r', dx: (right ? 1 : -1) * (radius(x) + 6), prio: (i === st.sel ? 100 : 0) + x.weight + (x.type === 'S' ? 2 : 0), always: i === st.sel });
    });
    return out;
  }
  function paint3d() {
    const P = ensure3();
    F.c2d.hidden = true;
    F.cgl.hidden = false;
    if (!renderer) {
      camera = createCamera({ target: [0, 0, 0], distance: 4, yaw: -0.35, pitch: 0.25, reduced });
      renderer = createRenderer(F.cgl, {
        camera, clear: pal.bg,
        onFrame: () => { if (F.mode !== '3d') return; const s = renderer.size(); F.labels.place((p) => renderer.project(p), s.w, s.h); drawn(); },
        onLost: () => F.status('The graphics context was lost; waiting for it to come back'),
        onRestored: () => paint(),
      });
      if (!renderer) { F.setMode('2d'); return; }
      detach = attachControls(F.cgl, camera, { change: () => renderer.draw(), click: (x, y) => { const h = renderer.pick(x, y); if (h?.layer === 'nodes') choose(h.index); }, hover: (x, y) => {
        if (x == null) return F.tipAt(0, 0, null);
        const h = renderer.pick(x, y);
        F.tipAt(x, y, h?.layer === 'nodes' ? tip(h.index) : null);
      } });
      const s = renderer.size();
      const pts = G.nodes.map((_, i) => [P[i * 3] * 1.4, P[i * 3 + 1], P[i * 3 + 2]]);
      camera.fit(pts, s.w / s.h, 0.8);
    }
    const near = linked();
    const dimmed = (i) => (st.sel >= 0 && !near.has(i)) || (st.focus && G.nodes[i].type !== st.focus);
    const W = (i) => [P[i * 3] * 1.4, P[i * 3 + 1], P[i * 3 + 2]];
    const ln = packer('line', G.edges.length), nd = packer('point', G.nodes.length), sel = packer('point', 1);
    for (const e of G.edges) {
      const a = dimmed(e.a) || dimmed(e.b) ? 0.15 : e.kind === 'cite' ? 0.95 : 0.5;
      ln.push(...W(e.a), ...W(e.b), e.kind === 'cite' ? 2.5 : 1, rgba8(e.kind === 'cite' ? pal.accent : pal.muted, a));
    }
    G.nodes.forEach((x, i) => nd.push(...W(i), radius(x) * 2, x.type === 'E' ? (x.supported === false ? 2 : 1) : x.type === 'A' ? 2 : 0, rgba8(dimmed(i) ? mix(nodeColor(x), pal.bg, 0.7) : nodeColor(x))));
    if (st.sel >= 0) sel.push(...W(st.sel), radius(G.nodes[st.sel]) * 2 + 14, 2, rgba8(pal.focus));
    renderer.set('edges', { kind: 'line', data: ln.data(), count: ln.count, order: 0, blend: true, pickable: false });
    renderer.set('nodes', { kind: 'point', data: nd.data(), count: nd.count, order: 1, blend: true, pickPad: 4 });
    renderer.set('sel', { kind: 'point', data: sel.data(), count: sel.count, order: 2, blend: true, pickable: false, depthTest: false });
    F.labels.set(nodeLabels(W));
    renderer.draw();
    selectionLine();
  }

  function tip(i) {
    const x = G.nodes[i];
    if (x.type === 'S') return [[sourceWords(parts.get(x.h)), 'b'], [x.text], [`${x.explains} explanation${x.explains === 1 ? '' : 's'}, ${x.actions} action${x.actions === 1 ? '' : 's'}`, 'm'], [`${x.kind} ${x.h.slice(0, 12)}`, 'm']];
    if (x.type === 'E') return [[x.what, 'b'], [x.text], [x.supported === false ? 'not supported by the request' : x.call ? `about call ${x.call}` : x.calls ? `calls ${x.calls[0]}–${x.calls[1]}` : '', 'm']];
    return [[x.name, 'b'], [argsWords(x.args)], [`${x.tools.length} call${x.tools.length > 1 ? 's' : ''}${x.calls.length ? `: ${x.calls.slice(0, 6).join(', ')}` : ''}`, 'm']];
  }
  function choose(i) {
    if (!G || i < 0) return;
    st.sel = i;
    const x = G.nodes[i];
    if (x.type === 'S') api.select(`part:${x.h}`);
    else if (x.type === 'E' && (x.call || x.calls)) api.select(`call:${x.call || x.calls[0]}`);
    else if (x.type === 'A' && x.tools.length) api.select(`tool:${x.tools[0]}`);
    paint();
  }
  function selectionLine() {
    if (st.sel < 0) return F.selection(st.focus ? [[`showing ${({ S: 'sentences', E: 'explanations', A: 'actions' })[st.focus]}`, true]] : []);
    const x = G.nodes[st.sel];
    F.selection([[nodeWords(x)], ...(x.type === 'S' ? [[`${x.explains} explanations`, true], [`${x.actions} actions`, true]] : [])]);
  }
  function sideList() {
    const rows = G.drivers.filter((x) => x.explains + x.actions > 0).map((x) => ({
      at: `${x.explains}+${x.actions}`, text: `${sourceWords(parts.get(x.h))}: “${cut(x.text, 70)}”`, sev: x.explains ? 'warn' : 'info', go: () => choose(x.i),
    }));
    F.side('What drives the agent (explanations + actions)', rows);
  }

  F.c2d.addEventListener('pointermove', (e) => { if (!map2) return; const i = map2.nearest(e.offsetX, e.offsetY); F.tipAt(e.offsetX, e.offsetY, i >= 0 ? tip(i) : null); });
  F.c2d.addEventListener('pointerleave', () => F.tipAt(0, 0, null));
  F.c2d.addEventListener('click', (e) => { if (map2) { const i = map2.nearest(e.offsetX, e.offsetY); if (i >= 0) choose(i); else { st.sel = -1; paint(); } } });
  F.c2d.addEventListener('wheel', (e) => { e.preventDefault(); st.view.zoom *= Math.exp(-e.deltaY * 0.0015); paint(); }, { passive: false });

  const order = () => G.nodes.map((x, i) => i).sort((a, b) => G.nodes[b].weight - G.nodes[a].weight || a - b).filter((i) => !st.focus || G.nodes[i].type === st.focus);
  F.on('key', (e) => {
    if (!G) return false;
    const k = e.key;
    if (F.mode === '3d' && camera && cameraKey(e, camera, F.cgl.clientHeight)) { renderer.draw(); return true; }
    if (F.mode === '2d' && (k === '+' || k === '=' || k === '-')) { st.view.zoom *= k === '-' ? 0.8 : 1.25; paint(); return true; }
    if (F.mode === '2d' && k === '0') { st.view = { zoom: 1, px: 0, py: 0 }; paint(); return true; }
    if (F.mode === '2d' && e.shiftKey && k.startsWith('Arrow')) { st.view.px += k === 'ArrowLeft' ? 40 : k === 'ArrowRight' ? -40 : 0; st.view.py += k === 'ArrowUp' ? 40 : k === 'ArrowDown' ? -40 : 0; paint(); return true; }
    if (k === 'ArrowLeft' || k === 'ArrowRight') {
      const o = order();
      const at = o.indexOf(st.sel);
      choose(o[Math.max(0, Math.min(o.length - 1, at < 0 ? 0 : at + (k === 'ArrowRight' ? 1 : -1)))]);
      return true;
    }
    if (k === 'ArrowUp' || k === 'ArrowDown') {
      const kinds = ['', 'S', 'E', 'A'];
      st.focus = kinds[(kinds.indexOf(st.focus) + (k === 'ArrowDown' ? 1 : kinds.length - 1)) % kinds.length];
      st.sel = -1;
      paint();
      return true;
    }
    if (k === '[' || k === ']') {
      const es = G.nodes.map((x, i) => i).filter((i) => G.nodes[i].type === 'E');
      if (!es.length) return true;
      const at = es.indexOf(st.sel);
      choose(es[(at < 0 ? 0 : at + (k === ']' ? 1 : es.length - 1)) % es.length]);
      return true;
    }
    if (k === 'Escape' && (st.sel >= 0 || st.focus)) { st.sel = -1; st.focus = ''; paint(); return true; }
    if (k === 'Enter' && st.sel >= 0) { choose(st.sel); return true; }
    if (k === 'v' || k === 'V') { F.setMode(F.mode === '3d' ? '2d' : '3d'); return true; }
    return false;
  });
  F.on('mode', () => paint());
  F.on('theme', () => { pal = readPalette(F.root); renderer?.setClear(pal.bg); paint(); });
  const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(() => { if (F.mode === '2d') paint(); }) : null;
  ro?.observe(F.stage);
  void GROUPS;

  return {
    select(ref) {
      const [kind, id] = parseRef(ref);
      if (!G) return;
      let i = -1;
      if (kind === 'part') i = G.nodes.findIndex((x) => x.type === 'S' && x.h === id);
      else if (kind === 'tool') i = G.nodes.findIndex((x) => x.type === 'A' && x.tools.includes(id));
      else if (kind === 'call') i = G.nodes.findIndex((x) => (x.type === 'E' && x.call === +id) || (x.type === 'A' && x.calls.includes(+id)));
      if (i >= 0 && i !== st.sel) { st.sel = i; paint(); }
    },
    update() { invalidate(api.source); parts = new Map(); load(); }, // the head moved (a new analysis, new calls): read and build again
    destroy() { dead = true; ro?.disconnect(); detach?.(); renderer?.destroy(); F.destroy(); },
    testApi() {
      return {
        stats: () => ({ ...stats, mode: F.mode, sel: st.sel, focus: st.focus, gl: renderer?.stats() || null, drivers: G?.drivers.map((x) => ({ text: x.text, explains: x.explains, actions: x.actions, h: x.h })) || [] }),
        graph: () => G,
        renderer: () => renderer,
        pointOf(i) {
          if (F.mode === '3d') { renderer.sync(); const P = ensure3(); return renderer.project([P[i * 3] * 1.4, P[i * 3 + 1], P[i * 3 + 2]]); }
          return [map2.X(i), map2.Y(i)];
        },
      };
    },
  };
}
