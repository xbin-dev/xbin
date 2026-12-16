/**
 * trace/gl/renderer.js — the trace kit's own small WebGL2 renderer
 * (/vendor/trace/gl/renderer.js, D355: no third-party 3D library). It draws
 * what the debugger's creative views need and no more: three kinds of
 * instanced primitive, each a layer of instances in one typed buffer —
 *
 *   trap   a quad in a plane z = k between two vertical edges: from
 *          (x0, y0)–(x0, y0 + h0) to (x1, y1)–(x1, y1 + h1). A rectangle when
 *          both ends match, a ribbon segment when a part moved, a fold when
 *          a stack collapses. 32 bytes: x0 y0 h0 x1 y1 h1 z (f32) colour (u8×4).
 *   line   a segment p0–p1 with a width in CSS pixels, expanded on screen.
 *          32 bytes: x0 y0 z0 x1 y1 z1 width (f32) colour (u8×4).
 *   point  a disc (shape 0), a square (1) or a ring (2) of a size in CSS
 *          pixels. 24 bytes: x y z size shape (f32) colour (u8×4).
 *
 * plus picking (every instance has an id; `pick(x, y)` reads it back from an
 * offscreen target, on demand only), a frame loop that runs only while
 * something moves (`draw()` asks for one frame; a camera that is still
 * gliding asks for the next), and the loss and restore of the context (the
 * layers are kept on the CPU and uploaded again). The camera (camera.js)
 * gives the view-projection; labels are DOM (overlay.js), in the UI's fonts.
 *
 *   const r = createRenderer(canvas, { camera, onLost, onRestored });
 *   if (!r) → no WebGL2: draw the 2D fallback
 *   r.set('ribbons', { kind: 'trap', data, count, order: 0 });
 *   r.draw();  r.pick(x, y) → { layer, index } | null;  r.destroy();
 */
import { invert, project as proj, ray as rayAt } from './math.js';

export const STRIDE = Object.freeze({ trap: 32, line: 32, point: 24 });

/** WebGL2 here? (A canvas is made and dropped.) */
export function hasWebGL2(doc = globalThis.document) {
  try { return !!doc?.createElement('canvas').getContext('webgl2'); } catch { return false; }
}

const HEAD = '#version 300 es\nprecision highp float;\nprecision highp int;\n';
const PICK_OUT = `
uniform bool uPick; uniform uint uBase;
flat in uint vId; in vec4 vCol; out vec4 o;
vec4 pickColor() { uint id = uBase + vId + 1u;
  return vec4(float(id & 255u), float((id >> 8) & 255u), float((id >> 16) & 255u), float((id >> 24) & 255u)) / 255.0; }`;

const SRC = {
  trap: [`${HEAD}
layout(location=0) in vec3 a0; layout(location=1) in vec3 a1; layout(location=2) in float az; layout(location=3) in vec4 ac;
uniform mat4 uVP; flat out uint vId; out vec4 vCol;
void main() {
  int v = gl_VertexID; int e = (v == 1 || v == 2 || v == 4) ? 1 : 0; int t = (v == 2 || v == 4 || v == 5) ? 1 : 0;
  vec3 p = e == 1 ? a1 : a0;
  gl_Position = uVP * vec4(p.x, p.y + float(t) * p.z, az, 1.0);
  vId = uint(gl_InstanceID); vCol = ac;
}`, `${HEAD}${PICK_OUT}
void main() { if (uPick) { o = pickColor(); return; } o = vec4(vCol.rgb * vCol.a, vCol.a); }`],

  line: [`${HEAD}
layout(location=0) in vec3 a0; layout(location=1) in vec3 a1; layout(location=2) in float aw; layout(location=3) in vec4 ac;
uniform mat4 uVP; uniform vec2 uView; uniform float uPickPad; flat out uint vId; out vec4 vCol;
void main() {
  int v = gl_VertexID; int e = (v == 1 || v == 2 || v == 4) ? 1 : 0; float s = (v == 2 || v == 4 || v == 5) ? 1.0 : -1.0;
  vec4 c0 = uVP * vec4(a0, 1.0), c1 = uVP * vec4(a1, 1.0);
  c0.w = max(c0.w, 1e-4); c1.w = max(c1.w, 1e-4);
  vec2 n0 = c0.xy / c0.w * uView, n1 = c1.xy / c1.w * uView;
  vec2 d = n1 - n0; float l = length(d); d = l > 1e-6 ? d / l : vec2(1.0, 0.0);
  vec2 off = vec2(-d.y, d.x) * s * (aw + uPickPad) * 0.5;
  vec4 c = e == 1 ? c1 : c0;
  c.xy += off / uView * c.w;
  gl_Position = c; vId = uint(gl_InstanceID); vCol = ac;
}`, `${HEAD}${PICK_OUT}
void main() { if (uPick) { o = pickColor(); return; } o = vec4(vCol.rgb * vCol.a, vCol.a); }`],

  point: [`${HEAD}
layout(location=0) in vec3 ap; layout(location=1) in float as_; layout(location=2) in float ash; layout(location=3) in vec4 ac;
uniform mat4 uVP; uniform vec2 uView; uniform float uPickPad; flat out uint vId; out vec4 vCol; out vec2 vUv; flat out float vShape; out float vSize;
void main() {
  int v = gl_VertexID; vec2 q = vec2((v == 1 || v == 2 || v == 4) ? 1.0 : -1.0, (v == 2 || v == 4 || v == 5) ? 1.0 : -1.0);
  vec4 c = uVP * vec4(ap, 1.0);
  float sz = as_ + uPickPad;
  c.xy += q * sz * 0.5 / uView * c.w;
  gl_Position = c; vId = uint(gl_InstanceID); vCol = ac; vUv = q; vShape = ash; vSize = sz;
}`, `${HEAD}${PICK_OUT}
in vec2 vUv; flat in float vShape; in float vSize;
void main() {
  float r = length(vUv);
  if (vShape < 0.5 && r > 1.0) discard;
  if (vShape > 1.5 && (r > 1.0 || r < 1.0 - 4.0 / max(vSize, 4.0))) discard;
  if (uPick) { o = pickColor(); return; }
  float a = vCol.a;
  if (vShape < 0.5 || vShape > 1.5) a *= clamp((1.0 - r) * vSize * 0.5, 0.0, 1.0);
  o = vec4(vCol.rgb * a, a);
}`],
};

/** The attribute layout of each kind: [location, components, type, offset]. */
const ATTRS = {
  trap: [[0, 3, 'f', 0], [1, 3, 'f', 12], [2, 1, 'f', 24], [3, 4, 'u8', 28]],
  line: [[0, 3, 'f', 0], [1, 3, 'f', 12], [2, 1, 'f', 24], [3, 4, 'u8', 28]],
  point: [[0, 3, 'f', 0], [1, 1, 'f', 12], [2, 1, 'f', 16], [3, 4, 'u8', 20]],
};

/**
 * @param {HTMLCanvasElement} canvas
 * @param {object} opts
 * @param {object} opts.camera              camera.js's camera
 * @param {number[]} [opts.clear]           the background [r, g, b, a] (a token's colour)
 * @param {function(): void} [opts.onLost]
 * @param {function(): void} [opts.onRestored]
 * @param {function(number): void} [opts.onFrame]   after each frame drawn (ms it took)
 */
export function createRenderer(canvas, opts = {}) {
  let gl = canvas.getContext('webgl2', { antialias: true, alpha: false, premultipliedAlpha: true, preserveDrawingBuffer: false });
  if (!gl) return null;
  const loseExt = gl.getExtension('WEBGL_lose_context'); // asked for now: a lost context answers getExtension with null
  const camera = opts.camera;
  const layers = new Map();
  let progs = null, pickFb = null, pickTex = null, pickDepth = null, pickSize = [0, 0];
  let clear = opts.clear || [0, 0, 0, 1];
  let raf = 0, lost = false, destroyed = false, frames = 0, last = 0;
  let size = { w: 1, h: 1, dpr: 1 };
  let vp = new Float32Array(16), inv = null;

  function compile(type, src) {
    const s = gl.createShader(type);
    gl.shaderSource(s, src);
    gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS) && !gl.isContextLost()) throw new Error(`trace/gl: ${gl.getShaderInfoLog(s)}`);
    return s;
  }
  function init() {
    progs = {};
    for (const [kind, [vs, fs]] of Object.entries(SRC)) {
      const p = gl.createProgram();
      gl.attachShader(p, compile(gl.VERTEX_SHADER, vs));
      gl.attachShader(p, compile(gl.FRAGMENT_SHADER, fs));
      gl.linkProgram(p);
      if (!gl.getProgramParameter(p, gl.LINK_STATUS) && !gl.isContextLost()) throw new Error(`trace/gl: ${gl.getProgramInfoLog(p)}`);
      const u = {};
      for (const name of ['uVP', 'uView', 'uPick', 'uBase', 'uPickPad']) u[name] = gl.getUniformLocation(p, name);
      progs[kind] = { p, u };
    }
    pickFb = null;
    for (const L of layers.values()) upload(L);
  }
  function upload(L) {
    if (!progs) return;
    L.vao = gl.createVertexArray();
    L.buf = gl.createBuffer();
    gl.bindVertexArray(L.vao);
    gl.bindBuffer(gl.ARRAY_BUFFER, L.buf);
    gl.bufferData(gl.ARRAY_BUFFER, L.data, gl.STATIC_DRAW);
    const stride = STRIDE[L.kind];
    for (const [loc, n, t, off] of ATTRS[L.kind]) {
      gl.enableVertexAttribArray(loc);
      if (t === 'u8') gl.vertexAttribPointer(loc, n, gl.UNSIGNED_BYTE, true, stride, off);
      else gl.vertexAttribPointer(loc, n, gl.FLOAT, false, stride, off);
      gl.vertexAttribDivisor(loc, 1);
    }
    gl.bindVertexArray(null);
  }
  function drop(L) {
    if (L.vao && !lost) { gl.deleteVertexArray(L.vao); gl.deleteBuffer(L.buf); }
    L.vao = L.buf = null;
  }

  function resize() {
    const dpr = Math.min(globalThis.devicePixelRatio || 1, 3);
    const w = Math.max(1, canvas.clientWidth), h = Math.max(1, canvas.clientHeight);
    if (w !== size.w || h !== size.h || dpr !== size.dpr) {
      size = { w, h, dpr };
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    }
  }
  const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(() => draw()) : null;
  ro?.observe(canvas);

  function matrices() {
    vp = camera.matrix(size.w / size.h);
    inv = invert(vp);
  }
  const sorted = () => [...layers.values()].filter((L) => L.visible && L.count > 0).sort((a, b) => a.order - b.order);

  function render(pick) {
    gl.viewport(0, 0, pick ? pickSize[0] : canvas.width, pick ? pickSize[1] : canvas.height);
    if (pick) gl.clearColor(0, 0, 0, 0); else gl.clearColor(clear[0], clear[1], clear[2], 1);
    gl.clearDepth(1);
    gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
    gl.enable(gl.DEPTH_TEST);
    gl.depthFunc(gl.LEQUAL);
    let slot = 0;
    for (const L of sorted()) {
      slot++;
      if (pick && !L.pickable) continue;
      const P = progs[L.kind];
      gl.useProgram(P.p);
      gl.uniformMatrix4fv(P.u.uVP, false, vp);
      if (P.u.uView) gl.uniform2f(P.u.uView, size.w / 2, size.h / 2);
      gl.uniform1i(P.u.uPick, pick ? 1 : 0);
      gl.uniform1ui(P.u.uBase, (L.slot = slot) << 24 >>> 0);
      if (P.u.uPickPad) gl.uniform1f(P.u.uPickPad, pick ? (L.pickPad ?? 6) : 0);
      if (pick || !L.blend) gl.disable(gl.BLEND);
      else { gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA); }
      gl.depthMask(pick || L.depthWrite !== false);
      if (L.depthTest === false && !pick) gl.disable(gl.DEPTH_TEST); else gl.enable(gl.DEPTH_TEST);
      gl.bindVertexArray(L.vao);
      gl.drawArraysInstanced(gl.TRIANGLES, 0, 6, L.count);
    }
    gl.bindVertexArray(null);
    gl.depthMask(true);
  }

  function frame(now) {
    raf = 0;
    if (destroyed || lost) return;
    const t0 = performance.now();
    const moving = camera.step ? camera.step(last ? Math.min(64, now - last) : 16) : false;
    last = moving ? now : 0;
    resize();
    matrices();
    render(false);
    frames++;
    opts.onFrame?.(performance.now() - t0);
    if (moving) raf = requestAnimationFrame(frame);
  }
  /** Ask for a frame: one is drawn on the next animation frame, then the loop stops unless the camera still moves. */
  function draw() {
    if (!raf && !destroyed && !lost) raf = requestAnimationFrame(frame);
  }

  function ensurePick() {
    const w = canvas.width, h = canvas.height;
    if (pickFb && pickSize[0] === w && pickSize[1] === h) return;
    if (pickFb) { gl.deleteFramebuffer(pickFb); gl.deleteTexture(pickTex); gl.deleteRenderbuffer(pickDepth); }
    pickTex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, pickTex);
    gl.texStorage2D(gl.TEXTURE_2D, 1, gl.RGBA8, w, h);
    pickDepth = gl.createRenderbuffer();
    gl.bindRenderbuffer(gl.RENDERBUFFER, pickDepth);
    gl.renderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT24, w, h);
    pickFb = gl.createFramebuffer();
    gl.bindFramebuffer(gl.FRAMEBUFFER, pickFb);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, pickTex, 0);
    gl.framebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, pickDepth);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    pickSize = [w, h];
  }

  const api = {
    gl: () => gl,
    /** Put a layer: {kind, data (ArrayBuffer or a view), count, order, blend, depthTest, depthWrite, pickable, pickPad, visible}. */
    set(name, L) {
      const old = layers.get(name);
      if (old) drop(old);
      const data = L.data instanceof ArrayBuffer ? new Uint8Array(L.data) : new Uint8Array(L.data.buffer, L.data.byteOffset, L.data.byteLength);
      const layer = { order: 0, blend: false, pickable: true, visible: true, ...L, name, data };
      layers.set(name, layer);
      if (!lost) upload(layer);
      draw();
      return layer;
    },
    remove(name) { const L = layers.get(name); if (L) { drop(L); layers.delete(name); draw(); } },
    has: (name) => layers.has(name),
    show(name, on) { const L = layers.get(name); if (L && L.visible !== on) { L.visible = on; draw(); } },
    setClear(c) { clear = c; draw(); },
    draw,
    /** The instance under a CSS pixel: {layer, index} or null. Renders the id pass once, on demand. */
    pick(x, y) {
      if (lost || destroyed) return null;
      resize();
      matrices();
      ensurePick();
      gl.bindFramebuffer(gl.FRAMEBUFFER, pickFb);
      render(true);
      const px = new Uint8Array(4);
      const fx = Math.min(pickSize[0] - 1, Math.max(0, Math.round(x * size.dpr)));
      const fy = Math.min(pickSize[1] - 1, Math.max(0, pickSize[1] - 1 - Math.round(y * size.dpr)));
      gl.readPixels(fx, fy, 1, 1, gl.RGBA, gl.UNSIGNED_BYTE, px);
      gl.bindFramebuffer(gl.FRAMEBUFFER, null);
      const id = (px[0] | (px[1] << 8) | (px[2] << 16) | (px[3] << 24)) >>> 0;
      if (!id) return null;
      const slot = id >>> 24, index = (id & 0xffffff) - 1;
      for (const L of layers.values()) if (L.slot === slot && L.visible) return { layer: L.name, index };
      return null;
    },
    /** A world point in CSS pixels [x, y, depth], or null behind the eye. */
    project(p) { return proj(vp, p, size.w, size.h); },
    /** The ray under a CSS pixel. */
    ray(x, y) { return inv ? rayAt(inv, x, y, size.w, size.h) : null; },
    /** The matrices as of the last frame (labels project with them). */
    viewProj: () => vp,
    size: () => ({ ...size }),
    /** Bring the matrices up to date now (before projecting labels outside a frame). */
    sync() { resize(); matrices(); },
    stats: () => ({ frames, running: !!raf, lost, layers: [...layers.values()].map((L) => [L.name, L.count]) }),
    isLost: () => lost,
    /** For tests: lose the context as a driver would, and get it back. */
    loseContext() { loseExt?.loseContext(); },
    restoreContext() { loseExt?.restoreContext(); },
    destroy() {
      destroyed = true;
      if (raf) cancelAnimationFrame(raf);
      ro?.disconnect();
      canvas.removeEventListener('webglcontextlost', onLost);
      canvas.removeEventListener('webglcontextrestored', onRestored);
      for (const L of layers.values()) drop(L);
      layers.clear();
    },
  };

  function onLost(e) {
    e.preventDefault(); // or the browser never gives it back
    lost = true;
    if (raf) { cancelAnimationFrame(raf); raf = 0; }
    for (const L of layers.values()) { L.vao = L.buf = null; }
    progs = null; pickFb = null;
    opts.onLost?.();
  }
  function onRestored() {
    lost = false;
    gl = canvas.getContext('webgl2') || gl;
    init();
    opts.onRestored?.();
    draw();
  }
  canvas.addEventListener('webglcontextlost', onLost);
  canvas.addEventListener('webglcontextrestored', onRestored);

  init();
  resize();
  matrices();
  return api;
}

/**
 * A growing instance buffer of one kind: push(floats…, rgba8) per instance,
 * then `data()` for `set()`. A trap is (x0, y0, h0, x1, y1, h1, z, colour);
 * a line (x0, y0, z0, x1, y1, z1, width, colour); a point (x, y, z, size,
 * shape, colour).
 */
export function packer(kind, capacity) {
  const stride = STRIDE[kind];
  let buf = new ArrayBuffer(Math.max(1, capacity) * stride);
  let f = new Float32Array(buf), u = new Uint32Array(buf), n = 0;
  const floats = stride / 4;
  const grow = () => {
    const nb = new ArrayBuffer(buf.byteLength * 2);
    new Uint8Array(nb).set(new Uint8Array(buf));
    buf = nb; f = new Float32Array(buf); u = new Uint32Array(buf);
  };
  return {
    /** Add one instance: the floats of the kind in order, then the colour (rgba8). Returns its index. */
    push(...v) {
      if ((n + 1) * stride > buf.byteLength) grow();
      const o = n * floats;
      for (let i = 0; i < floats - 1; i++) f[o + i] = v[i];
      u[o + floats - 1] = v[floats - 1];
      return n++;
    },
    get count() { return n; },
    data: () => new Uint8Array(buf, 0, n * stride),
  };
}
