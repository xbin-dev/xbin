/**
 * trace/views3d/pca.js — principal components (pure): the covariance of n
 * points in d dimensions, its top k eigenvectors by power iteration with
 * deflation from a fixed start (so the same points give the same axes), each
 * axis's sign fixed by its largest entry, and the points projected on them.
 */

/**
 * @param {Float32Array} X   n × d, row-major
 * @param {number} n
 * @param {number} d
 * @param {number} [k]       components (default 3)
 * @returns {{comps: Float64Array, vals: Float64Array, proj: Float32Array, mean: Float64Array}}
 */
export function pca(X, n, d, k = 3, iters = 80) {
  const mean = new Float64Array(d);
  for (let i = 0; i < n; i++) for (let j = 0; j < d; j++) mean[j] += X[i * d + j];
  for (let j = 0; j < d; j++) mean[j] /= Math.max(1, n);
  const C = new Float64Array(d * d);
  const row = new Float64Array(d);
  for (let i = 0; i < n; i++) {
    for (let j = 0; j < d; j++) row[j] = X[i * d + j] - mean[j];
    for (let a = 0; a < d; a++) {
      const ra = row[a];
      if (!ra) continue;
      const o = a * d;
      for (let b = a; b < d; b++) C[o + b] += ra * row[b];
    }
  }
  for (let a = 0; a < d; a++) for (let b = a; b < d; b++) { C[a * d + b] /= Math.max(1, n); C[b * d + a] = C[a * d + b]; }
  const comps = new Float64Array(k * d), vals = new Float64Array(k);
  const v = new Float64Array(d), w = new Float64Array(d);
  for (let c = 0; c < k; c++) {
    for (let j = 0; j < d; j++) v[j] = 1 + ((j * 7919 + c * 104729) % 97) / 97; // a fixed start, not aligned with any axis
    normalise(v);
    let lambda = 0;
    for (let it = 0; it < iters; it++) {
      for (let a = 0; a < d; a++) { let s = 0; const o = a * d; for (let b = 0; b < d; b++) s += C[o + b] * v[b]; w[a] = s; }
      for (let p = 0; p < c; p++) { // deflate: stay orthogonal to the components found
        let dot = 0;
        for (let j = 0; j < d; j++) dot += w[j] * comps[p * d + j];
        for (let j = 0; j < d; j++) w[j] -= dot * comps[p * d + j];
      }
      lambda = normalise(w);
      if (!lambda) break;
      let diff = 0;
      for (let j = 0; j < d; j++) { diff += Math.abs(w[j] - v[j]); v[j] = w[j]; }
      if (diff < 1e-10) break;
    }
    let big = 0;
    for (let j = 0; j < d; j++) if (Math.abs(v[j]) > Math.abs(v[big])) big = j;
    const sign = v[big] < 0 ? -1 : 1;
    for (let j = 0; j < d; j++) comps[c * d + j] = v[j] * sign;
    vals[c] = lambda;
  }
  const proj = new Float32Array(n * k);
  for (let i = 0; i < n; i++) for (let c = 0; c < k; c++) {
    let s = 0;
    for (let j = 0; j < d; j++) s += (X[i * d + j] - mean[j]) * comps[c * d + j];
    proj[i * k + c] = s;
  }
  return { comps, vals, proj, mean };
}

function normalise(v) {
  let s = 0;
  for (let j = 0; j < v.length; j++) s += v[j] * v[j];
  s = Math.sqrt(s);
  if (s > 0) for (let j = 0; j < v.length; j++) v[j] /= s;
  return s;
}
