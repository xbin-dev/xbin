/**
 * trace/views3d/force.js — a force-directed layout of our own (pure,
 * deterministic: the same nodes, edges and seed give the same positions):
 * nodes repel, edges pull to a rest length by their weight, an optional
 * anchor pulls each node toward a place (a column by its type), and the
 * steps cool to rest. Repulsion is exact O(n²) up to `exact` nodes and a
 * grid approximation past it (far cells as one mass), so a few thousand
 * nodes stay interactive.
 */

/** mulberry32: a small seeded generator, rng() → [0, 1). */
export function rngOf(seed) {
  let a = (seed >>> 0) || 1;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/**
 * @param {number} n                       nodes
 * @param {Array<[number, number, number]>} edges   [a, b, weight]
 * @param {object} [o]
 * @param {number} [o.seed]
 * @param {number} [o.dims]                2 or 3
 * @param {number} [o.iters]
 * @param {number} [o.rest]                an edge's rest length
 * @param {function(number): (number[]|null)} [o.anchor]  where node i is pulled to, or null
 * @param {number} [o.anchorK]             how hard
 * @param {number[]} [o.mass]              each node's mass (repulsion grows with it)
 * @returns {Float32Array} n × dims positions, centred, in about [-1, 1]
 */
export function forceLayout(n, edges, o = {}) {
  const dims = o.dims || 2, iters = o.iters ?? 300, rest = o.rest ?? 0.18, anchorK = o.anchorK ?? 0.02;
  const rng = rngOf(o.seed ?? 1);
  const P = new Float64Array(n * dims), V = new Float64Array(n * dims), F = new Float64Array(n * dims);
  const mass = o.mass || new Array(n).fill(1);
  const anchors = o.anchor ? Array.from({ length: n }, (_, i) => o.anchor(i)) : null;
  for (let i = 0; i < n; i++) for (let d = 0; d < dims; d++) P[i * dims + d] = (anchors?.[i]?.[d] ?? 0) + (rng() - 0.5) * 1.2;
  const rep = 0.0016 * (o.repulse ?? 1);
  const exact = o.exact ?? 900;
  let temp = 0.12;
  for (let it = 0; it < iters; it++) {
    F.fill(0);
    if (n <= exact) {
      for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) repel(i, j, mass[i] * mass[j]);
    } else gridRepel();
    for (const [a, b, w] of edges) {
      let d2 = 0;
      const dv = [];
      for (let d = 0; d < dims; d++) { const v = P[b * dims + d] - P[a * dims + d]; dv.push(v); d2 += v * v; }
      const dist = Math.sqrt(d2) || 1e-6;
      const f = 0.06 * Math.min(4, w) * (dist - rest) / dist;
      for (let d = 0; d < dims; d++) { F[a * dims + d] += dv[d] * f; F[b * dims + d] -= dv[d] * f; }
    }
    for (let i = 0; i < n; i++) {
      const an = anchors?.[i];
      for (let d = 0; d < dims; d++) {
        const k = i * dims + d;
        F[k] += -P[k] * 0.004; // gravity: a disconnected node stays near
        if (an && an[d] != null) F[k] += (an[d] - P[k]) * anchorK;
        V[k] = (V[k] + F[k]) * 0.6;
        const step = Math.max(-temp, Math.min(temp, V[k]));
        P[k] += step;
      }
    }
    temp = Math.max(0.002, temp * 0.985);
  }
  // centre and scale to about [-1, 1]
  const out = new Float32Array(n * dims);
  for (let d = 0; d < dims; d++) {
    let lo = Infinity, hi = -Infinity;
    for (let i = 0; i < n; i++) { lo = Math.min(lo, P[i * dims + d]); hi = Math.max(hi, P[i * dims + d]); }
    const c = (lo + hi) / 2, s = Math.max(1e-6, (hi - lo) / 2);
    for (let i = 0; i < n; i++) out[i * dims + d] = n > 1 ? (P[i * dims + d] - c) / s : 0;
  }
  return out;

  function repel(i, j, m) {
    let d2 = 0;
    const dv = [];
    for (let d = 0; d < dims; d++) { const v = P[i * dims + d] - P[j * dims + d]; dv.push(v); d2 += v * v; }
    if (d2 < 1e-9) { dv[0] = (i < j ? 1 : -1) * 1e-3; d2 = 1e-6; } // coincident: part them the same way every time
    const f = rep * m / Math.max(d2, 0.0004);
    const inv = 1 / Math.sqrt(d2);
    for (let d = 0; d < dims; d++) { F[i * dims + d] += dv[d] * inv * f; F[j * dims + d] -= dv[d] * inv * f; }
  }
  function gridRepel() {
    // cells of the bounding box; near cells exact, far cells as their centre of mass
    const G = 16, lo = new Array(dims).fill(Infinity), hi = new Array(dims).fill(-Infinity);
    for (let i = 0; i < n; i++) for (let d = 0; d < dims; d++) { lo[d] = Math.min(lo[d], P[i * dims + d]); hi[d] = Math.max(hi[d], P[i * dims + d]); }
    const cellOf = (i) => { let c = 0; for (let d = 0; d < Math.min(dims, 2); d++) c = c * G + Math.min(G - 1, Math.floor(((P[i * dims + d] - lo[d]) / Math.max(1e-9, hi[d] - lo[d])) * G)); return c; };
    const cells = new Map();
    for (let i = 0; i < n; i++) { const c = cellOf(i); let e = cells.get(c); if (!e) cells.set(c, (e = { m: 0, p: new Array(dims).fill(0), ids: [] })); e.ids.push(i); e.m += mass[i]; for (let d = 0; d < dims; d++) e.p[d] += P[i * dims + d] * mass[i]; }
    for (const e of cells.values()) for (let d = 0; d < dims; d++) e.p[d] /= e.m;
    const list = [...cells.entries()];
    for (const [ca, A] of list) {
      const ax = Math.floor(ca / G), ay = ca % G;
      for (const [cb, B] of list) {
        const bx = Math.floor(cb / G), by = cb % G;
        if (Math.abs(ax - bx) <= 1 && Math.abs(ay - by) <= 1) {
          if (cb < ca) continue;
          for (const i of A.ids) for (const j of B.ids) if (ca !== cb || i < j) repel(i, j, mass[i] * mass[j]);
        } else {
          for (const i of A.ids) {
            let d2 = 0;
            const dv = [];
            for (let d = 0; d < dims; d++) { const v = P[i * dims + d] - B.p[d]; dv.push(v); d2 += v * v; }
            const f = rep * mass[i] * B.m / Math.max(d2, 0.0004), inv = 1 / Math.sqrt(d2 || 1e-9);
            for (let d = 0; d < dims; d++) F[i * dims + d] += dv[d] * inv * f;
          }
        }
      }
    }
  }
}
