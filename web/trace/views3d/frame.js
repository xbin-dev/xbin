/**
 * trace/views3d/frame.js — what every creative view is set in: a header (its
 * title, the 2D/3D switch, its own controls, a status that takes the working
 * mark while it loads), the one line that says what the picture means and
 * how to read it, the truth note when the source lacks what the view needs
 * (an element of its own), the stage (a canvas, the labels, a tooltip), and
 * a legend in words with the keys. The stylesheet is the view's own (it may
 * be mounted in a shadow root); every value in it is a theme token.
 */
import { onAppearance } from '../../bx-theme.js';
import { createLabels } from '../gl/overlay.js';
import { hasWebGL2 } from '../gl/renderer.js';

const CSS = `
.t3 { position: relative; display: flex; flex-direction: column; height: 100%; min-height: 0; background: var(--bx-panel); color: var(--bx-text);
  font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); outline: none; }
.t3:focus-visible { box-shadow: inset 0 0 0 var(--bx-focus-width) var(--bx-focus); }
.t3-head { display: flex; align-items: center; gap: 8px; min-height: var(--bx-row); padding: 4px 8px; border-bottom: 1px solid var(--bx-border); flex-wrap: wrap; }
.t3-title { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); margin-right: 4px; }
.t3-seg { display: inline-flex; }
.t3 button, .t3 select { font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); height: var(--bx-control-h); padding: 0 8px; color: var(--bx-text);
  background: var(--bx-panel-2); border: 1px solid var(--bx-border); border-radius: 0; cursor: pointer; }
.t3-seg button + button { border-left: 0; }
.t3-seg button:first-child { border-radius: var(--bx-radius) 0 0 var(--bx-radius); }
.t3-seg button:last-child { border-radius: 0 var(--bx-radius) var(--bx-radius) 0; }
.t3 select { border-radius: var(--bx-radius); }
.t3 button[aria-pressed="true"] { background: var(--bx-selection); color: var(--bx-selection-text); border-color: var(--bx-accent); }
.t3 button:disabled { color: var(--bx-subtle); cursor: default; }
.t3 button:focus-visible, .t3 select:focus-visible { outline: var(--bx-focus-outline); outline-offset: var(--bx-focus-offset); }
.t3-status { margin-left: auto; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); position: relative; padding: 2px 0; white-space: nowrap; }
.t3-cap { margin: 0; padding: 4px 8px 0; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.t3-truth { margin: 4px 8px 0; padding: 4px 8px; background: var(--bx-info-bg); color: var(--bx-text); border-left: 2px solid var(--bx-info);
  font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.t3-stage { position: relative; flex: 1; min-height: 160px; margin: 6px 8px 0; overflow: hidden; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); }
.t3-stage canvas { position: absolute; inset: 0; width: 100%; height: 100%; display: block; touch-action: none; }
.t3-stage canvas[hidden] { display: none; }
.t3-grey { position: absolute; inset: 0; background: var(--bx-panel-2); }
.t3-grey[hidden] { display: none; }
.tgl-labels { position: absolute; inset: 0; pointer-events: none; overflow: hidden; }
.tgl-labels > span { position: absolute; left: 0; top: 0; white-space: nowrap; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); line-height: 16px; }
.tgl-labels > span[hidden] { display: none; }
.tgl-labels > .mark { color: var(--bx-text); background: var(--bx-panel); padding: 0 3px; border-left: 2px solid var(--bx-border-strong); }
.tgl-labels > .bad { color: var(--bx-text); background: var(--bx-danger-bg); padding: 0 3px; border-left: 2px solid var(--bx-danger); }
.tgl-labels > .warn { color: var(--bx-text); background: var(--bx-warn-bg); padding: 0 3px; border-left: 2px solid var(--bx-warn); }
.tgl-labels > .sel { color: var(--bx-selection-text); background: var(--bx-selection); padding: 0 3px; }
.tgl-labels > .group { color: var(--bx-text); }
.tgl-labels > .node { color: var(--bx-text); background: var(--bx-panel); padding: 0 3px; }
.t3-tip { position: absolute; z-index: 2; max-width: 420px; pointer-events: none; padding: 4px 8px; background: var(--bx-panel-2); color: var(--bx-text);
  border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.t3-tip[hidden] { display: none; }
.t3-tip b { font-weight: 650; }
.t3-tip .m { color: var(--bx-muted); }
.t3-foot { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 14px; padding: 4px 8px 6px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.t3-foot .it { display: inline-flex; align-items: center; gap: 5px; }
.t3-foot .sw { width: 12px; height: 12px; border-radius: var(--bx-radius); border: 1px solid var(--bx-border); }
.t3-foot .ln { width: 14px; height: 0; border-top: 2px solid var(--bx-text); }
.t3-foot .ln.bad { border-top-color: var(--bx-danger); }
.t3-foot .ln.dash { border-top-style: dashed; border-top-color: var(--bx-muted); }
.t3-foot .keys { margin-left: auto; }
.t3-foot kbd { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); padding: 0 4px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); background: var(--bx-panel-2); color: var(--bx-text); }
.t3-side { position: absolute; z-index: 1; top: 8px; right: 8px; width: 340px; max-height: calc(100% - 16px); overflow: auto; padding: 6px 0; background: var(--bx-panel-2);
  border: 1px solid var(--bx-border); border-radius: var(--bx-radius); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.t3-side[hidden] { display: none; }
.t3-side h3 { margin: 0 8px 4px; font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); }
.t3-side button { display: flex; gap: 6px; width: 100%; height: auto; min-height: 24px; padding: 2px 8px; text-align: left; border: 0; border-left: 2px solid transparent; background: transparent; }
.t3-side button:hover { background: var(--bx-hover); }
.t3-side button.warn { border-left-color: var(--bx-warn); }
.t3-side button.bad { border-left-color: var(--bx-danger); }
.t3-side button.info { border-left-color: var(--bx-border-strong); }
.t3-side .at { color: var(--bx-muted); white-space: nowrap; min-width: 64px; }
.t3-sel { padding: 2px 8px 0; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-text); min-height: 18px; }
.t3-sel .m { color: var(--bx-muted); }
`;

/** Does the person ask for less motion? */
export const reducedMotion = (win = globalThis.window) => !!win?.matchMedia?.('(prefers-reduced-motion: reduce)').matches;

/**
 * Build a view's frame in `el`.
 * @param {HTMLElement} el
 * @param {object} o  {id, title, caption, modes: [[id, words], …], mode, keys: [[key, what], …]}
 */
export function viewFrame(el, o) {
  const doc = el.ownerDocument;
  const h = (tag, cls, text) => { const e = doc.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
  const root = h('div', `t3 t3-${o.id}`);
  root.tabIndex = 0;
  root.setAttribute('role', 'application');
  root.setAttribute('aria-roledescription', o.title);
  const style = h('style');
  style.textContent = CSS + (o.css || '');
  const head = h('div', 't3-head');
  const title = h('span', 't3-title', o.title);
  const seg = h('span', 't3-seg');
  seg.setAttribute('role', 'group');
  seg.setAttribute('aria-label', 'Drawing');
  const extra = h('span', 't3-extra');
  extra.style.display = 'contents';
  const status = h('span', 't3-status');
  status.setAttribute('role', 'status');
  head.append(title, seg, extra, status);
  const cap = h('p', 't3-cap', o.caption);
  const truth = h('p', 't3-truth');
  truth.hidden = true;
  const sel = h('div', 't3-sel');
  sel.setAttribute('aria-live', 'polite');
  const stage = h('div', 't3-stage');
  const c2d = h('canvas', 't3-c2d');
  const cgl = h('canvas', 't3-cgl');
  cgl.hidden = true;
  const grey = h('div', 't3-grey');
  const tip = h('div', 't3-tip');
  tip.hidden = true;
  const side = h('div', 't3-side');
  side.hidden = true;
  stage.append(c2d, cgl, grey, side, tip);
  const labels = createLabels(stage);
  const foot = h('div', 't3-foot');
  root.append(style, head, cap, truth, sel, stage, foot);
  el.appendChild(root);

  const gl2 = hasWebGL2(doc);
  const modeButtons = new Map();
  let mode = o.mode;
  const listeners = { mode: [], key: [], theme: [] };
  for (const [id, words] of o.modes || []) {
    const b = h('button', '', words);
    b.type = 'button';
    b.dataset.mode = id;
    if (id.endsWith('3d') && !gl2) { b.disabled = true; b.title = 'This browser has no WebGL2: the 3D drawing is not available'; }
    b.addEventListener('click', () => setMode(id));
    modeButtons.set(id, b);
    seg.appendChild(b);
  }
  function setMode(id) {
    if (!modeButtons.has(id) || modeButtons.get(id).disabled) return;
    mode = id;
    for (const [k, b] of modeButtons) b.setAttribute('aria-pressed', String(k === id));
    for (const f of listeners.mode) f(id);
  }
  for (const [k, b] of modeButtons) b.setAttribute('aria-pressed', String(k === mode));

  function legend(items) {
    foot.textContent = '';
    for (const it of items) {
      const s = h('span', 'it');
      if (it.swatch) { const sw = h('span', 'sw'); sw.style.background = it.swatch; s.appendChild(sw); }
      if (it.line) s.appendChild(h('span', `ln ${it.line}`));
      s.appendChild(h('span', '', it.text));
      foot.appendChild(s);
    }
    if (o.keys?.length) {
      const k = h('span', 'it keys');
      for (const [key, what] of o.keys) { k.appendChild(h('kbd', '', key)); k.appendChild(h('span', '', what)); }
      foot.appendChild(k);
    }
  }

  function key(e) {
    if (e.target !== root && e.target.closest?.('button, select, input')) return;
    for (const f of listeners.key) if (f(e)) { e.preventDefault(); e.stopPropagation(); return; }
  }
  root.addEventListener('keydown', key);
  const offTheme = onAppearance(() => { for (const f of listeners.theme) f(); }, doc.defaultView);
  const mq = doc.defaultView?.matchMedia?.('(prefers-color-scheme: dark)');
  const themeFire = () => { for (const f of listeners.theme) f(); };
  mq?.addEventListener?.('change', themeFire);

  return {
    root, stage, c2d, cgl, labels, tip, extra, gl2,
    get mode() { return mode; },
    setMode,
    on(ev, f) { listeners[ev].push(f); },
    status(text, working = false) { status.textContent = text; status.classList.toggle('bx-working', !!working); },
    caption(text) { cap.textContent = text; },
    /** The truth note: what the source lacks for this view; null hides it. */
    truth(text) { truth.hidden = !text; truth.textContent = text || ''; },
    selection(parts) {
      sel.textContent = '';
      for (const [text, muted] of parts) sel.appendChild(h('span', muted ? 'm' : '', text + ' '));
    },
    loading(on) { grey.hidden = !on; },
    /** A list of what stands out, beside the drawing: [{at, text, sev, go()}]; [] hides it. */
    side(title, rows) {
      side.textContent = '';
      side.hidden = !rows.length;
      if (!rows.length) return;
      side.appendChild(h('h3', '', title));
      for (const r of rows) {
        const b = h('button', r.sev || 'info');
        b.type = 'button';
        b.append(h('span', 'at', r.at), h('span', '', r.text));
        b.addEventListener('click', r.go);
        side.appendChild(b);
      }
    },
    legend,
    tipAt(x, y, lines) {
      if (!lines) { tip.hidden = true; return; }
      tip.textContent = '';
      for (const [text, cls] of lines) { const d = h('div', cls || '', text); tip.appendChild(d); }
      tip.hidden = false;
      const sw = stage.clientWidth, sh = stage.clientHeight;
      const tw = tip.offsetWidth, th = tip.offsetHeight;
      tip.style.left = `${Math.max(4, Math.min(sw - tw - 4, x + 14))}px`;
      tip.style.top = `${Math.max(4, Math.min(sh - th - 4, y + 14))}px`;
    },
    destroy() {
      offTheme();
      mq?.removeEventListener?.('change', themeFire);
      root.removeEventListener('keydown', key);
      labels.destroy();
      root.remove();
    },
  };
}

/** A canvas 2D at the stage's size and the device's pixel ratio; returns its context and CSS size. */
export function fit2d(canvas) {
  const dpr = Math.min(globalThis.devicePixelRatio || 1, 3);
  const w = Math.max(1, canvas.clientWidth), h = Math.max(1, canvas.clientHeight);
  if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
  }
  const ctx = canvas.getContext('2d');
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  return { ctx, w, h, dpr };
}
