/**
 * trace/gl/camera.js — an orbit camera and its pointer controls
 * (/vendor/trace/gl/camera.js): a target, a distance, a yaw and a pitch;
 * drag to orbit, Shift-drag or the right button to pan, the wheel or a pinch
 * to zoom. Every move sets a goal the camera glides to, unless the person
 * asked for reduced motion (then it jumps). The keyboard is the view's
 * (keys() maps the shared keys onto these moves).
 */
import { perspective, lookAt, mul } from './math.js';

const clampPitch = (p) => Math.max(-1.45, Math.min(1.45, p));

/**
 * @param {object} o
 * @param {number[]} o.target        what it looks at
 * @param {number} o.distance
 * @param {number} [o.yaw]           radians around the vertical axis (0: looking down -z)
 * @param {number} [o.pitch]         radians above the horizontal
 * @param {number} [o.fov]           vertical field of view, radians
 * @param {boolean} [o.reduced]      jump instead of gliding
 */
export function createCamera(o) {
  const home = { target: [...o.target], distance: o.distance, yaw: o.yaw ?? 0, pitch: o.pitch ?? 0 };
  const cur = structuredClone(home), goal = structuredClone(home);
  const fov = o.fov ?? 0.7;
  let reduced = !!o.reduced;
  const cam = {
    fov,
    get state() { return structuredClone(goal); },
    setReduced(v) { reduced = !!v; },
    /** The view-projection matrix for an aspect ratio. */
    matrix(aspect) {
      const d = Math.max(1e-3, cur.distance);
      const near = d * 0.02, far = d * 50;
      return mul(perspective(fov, aspect, near, far), lookAt(cam.eye(), cur.target, [0, 1, 0]));
    },
    eye() {
      const c = Math.cos(cur.pitch);
      return [cur.target[0] + cur.distance * Math.sin(cur.yaw) * c, cur.target[1] + cur.distance * Math.sin(cur.pitch),
        cur.target[2] + cur.distance * Math.cos(cur.yaw) * c];
    },
    /** Glide toward the goal; true while still moving. */
    step(dt) {
      if (reduced) { Object.assign(cur, structuredClone(goal)); return false; }
      const k = 1 - Math.pow(0.001, dt / 260);
      let moving = false;
      const ease = (a, b) => { const v = a + (b - a) * k; if (Math.abs(b - v) > 1e-5 * (1 + Math.abs(b))) { moving = true; return v; } return b; };
      cur.yaw = ease(cur.yaw, goal.yaw); cur.pitch = ease(cur.pitch, goal.pitch); cur.distance = ease(cur.distance, goal.distance);
      cur.target = cur.target.map((v, i) => ease(v, goal.target[i]));
      return moving;
    },
    orbit(dYaw, dPitch) { goal.yaw += dYaw; goal.pitch = clampPitch(goal.pitch + dPitch); },
    /** Pan by a screen distance (CSS px) for a viewport height `h`. */
    pan(dx, dy, h) {
      const s = 2 * goal.distance * Math.tan(fov / 2) / Math.max(1, h);
      const cy = Math.cos(goal.yaw), sy = Math.sin(goal.yaw), sp = Math.sin(goal.pitch), cp = Math.cos(goal.pitch);
      const right = [cy, 0, -sy], up = [-sy * sp, cp, -cy * sp];
      goal.target = goal.target.map((v, i) => v - right[i] * dx * s + up[i] * dy * s);
    },
    zoom(f) { goal.distance = Math.max(home.distance * 0.05, Math.min(home.distance * 8, goal.distance * f)); },
    /** Look at a point without moving the angles. */
    lookAt(p) { goal.target = [...p]; },
    reset() { Object.assign(goal, structuredClone(home)); },
    /** A new home (and go there). */
    home(h) { Object.assign(home, structuredClone({ ...home, ...h })); cam.reset(); if (reduced) Object.assign(cur, structuredClone(goal)); },
    /** Jump to the goal now. */
    settle() { Object.assign(cur, structuredClone(goal)); },
    /**
     * The home distance at which every point fits the view (a fraction
     * `margin` of it) for an aspect ratio, at the home angles and target.
     */
    fit(points, aspect, margin = 0.9) {
      const ndcMax = (d) => {
        const st = { ...home, distance: d };
        const c = Math.cos(st.pitch);
        const eye = [st.target[0] + d * Math.sin(st.yaw) * c, st.target[1] + d * Math.sin(st.pitch), st.target[2] + d * Math.cos(st.yaw) * c];
        const m = mul(perspective(fov, aspect, d * 0.02, d * 50), lookAt(eye, st.target, [0, 1, 0]));
        let worst = 0;
        for (const [x, y, z] of points) {
          const w = m[3] * x + m[7] * y + m[11] * z + m[15];
          if (w <= 0) return Infinity;
          worst = Math.max(worst, Math.abs((m[0] * x + m[4] * y + m[8] * z + m[12]) / w), Math.abs((m[1] * x + m[5] * y + m[9] * z + m[13]) / w));
        }
        return worst;
      };
      let lo = 0.05, hi = 200;
      for (let i = 0; i < 40; i++) { const mid = (lo + hi) / 2; if (ndcMax(mid) > margin) lo = mid; else hi = mid; }
      home.distance = hi;
      Object.assign(goal, structuredClone(home));
      Object.assign(cur, structuredClone(home));
    },
  };
  return cam;
}

/**
 * Pointer controls on an element: orbit, pan, zoom, and a click or a hover
 * at a point (a drag is not a click). Returns the detach.
 * @param {HTMLElement} el
 * @param {object} cam
 * @param {object} cb  {change(), click(x, y, ev), hover(x, y) | hover(null), pan2d: bool}
 */
export function attachControls(el, cam, cb) {
  const ptrs = new Map();
  let downAt = null, moved = 0, pinch = 0, hoverRaf = 0, hoverAt = null;
  const local = (e) => { const r = el.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; };
  function down(e) {
    if (e.button > 2) return;
    el.setPointerCapture?.(e.pointerId);
    ptrs.set(e.pointerId, local(e));
    downAt = local(e); moved = 0;
    if (ptrs.size === 2) pinch = dist();
  }
  const dist = () => { const [a, b] = [...ptrs.values()]; return Math.hypot(a[0] - b[0], a[1] - b[1]); };
  function move(e) {
    const p = local(e);
    if (!ptrs.has(e.pointerId)) {
      hoverAt = p;
      if (!hoverRaf) hoverRaf = requestAnimationFrame(() => { hoverRaf = 0; cb.hover?.(...hoverAt); });
      return;
    }
    const last = ptrs.get(e.pointerId);
    ptrs.set(e.pointerId, p);
    const dx = p[0] - last[0], dy = p[1] - last[1];
    moved += Math.abs(dx) + Math.abs(dy);
    if (ptrs.size === 2) {
      const d = dist();
      if (pinch) cam.zoom(pinch / Math.max(1, d));
      pinch = d;
    } else if (cb.pan2d || e.shiftKey || e.buttons & 6) cam.pan(dx, dy, el.clientHeight);
    else cam.orbit(-dx * 0.006, dy * 0.006);
    cb.change();
  }
  function up(e) {
    ptrs.delete(e.pointerId);
    if (ptrs.size < 2) pinch = 0;
    if (downAt && moved < 5 && e.button === 0) cb.click?.(...local(e), e);
    downAt = null;
  }
  function wheel(e) {
    e.preventDefault();
    cam.zoom(Math.exp(e.deltaY * (e.deltaMode === 1 ? 0.05 : 0.0015)));
    cb.change();
  }
  const leave = () => cb.hover?.(null);
  const menu = (e) => e.preventDefault();
  el.addEventListener('pointerdown', down);
  el.addEventListener('pointermove', move);
  el.addEventListener('pointerup', up);
  el.addEventListener('pointercancel', up);
  el.addEventListener('pointerleave', leave);
  el.addEventListener('wheel', wheel, { passive: false });
  el.addEventListener('contextmenu', menu);
  return () => {
    if (hoverRaf) cancelAnimationFrame(hoverRaf);
    el.removeEventListener('pointerdown', down);
    el.removeEventListener('pointermove', move);
    el.removeEventListener('pointerup', up);
    el.removeEventListener('pointercancel', up);
    el.removeEventListener('pointerleave', leave);
    el.removeEventListener('wheel', wheel);
    el.removeEventListener('contextmenu', menu);
  };
}

/**
 * The camera keys every view shares: Shift+arrows orbit, Ctrl+arrows pan,
 * + and − zoom, 0 resets. True when the key was the camera's.
 */
export function cameraKey(e, cam, h) {
  const k = e.key;
  if (e.shiftKey && !e.ctrlKey && k.startsWith('Arrow')) {
    const a = 0.12;
    cam.orbit(k === 'ArrowLeft' ? a : k === 'ArrowRight' ? -a : 0, k === 'ArrowUp' ? a : k === 'ArrowDown' ? -a : 0);
    return true;
  }
  if (e.ctrlKey && !e.shiftKey && k.startsWith('Arrow')) {
    const s = 40;
    cam.pan(k === 'ArrowLeft' ? s : k === 'ArrowRight' ? -s : 0, k === 'ArrowUp' ? s : k === 'ArrowDown' ? -s : 0, h);
    return true;
  }
  if (k === '+' || k === '=') { cam.zoom(0.8); return true; }
  if (k === '-' || k === '_') { cam.zoom(1.25); return true; }
  if (k === '0') { cam.reset(); return true; }
  return false;
}
