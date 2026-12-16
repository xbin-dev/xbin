/**
 * trace/views3d/minhash.js — MinHash signatures of sets of strings (pure):
 * k seeded hash functions, each slot the least hash of any member; the
 * share of equal slots of two signatures estimates the sets' Jaccard
 * similarity |A ∩ B| / |A ∪ B| (standard error about 1/√(4k)). Members can
 * be added one at a time (a set that only grows keeps its signature up to
 * date in O(k) per member).
 */

export const EMPTY = 0xffffffff;

/** A string's 32-bit hash: FNV-1a over its UTF-16 units, then mixed. */
export function hashStr(s) {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 0x01000193); }
  return fmix(h >>> 0);
}

/** MurmurHash3's finaliser: every input bit moves every output bit. */
export function fmix(h) {
  h ^= h >>> 16; h = Math.imul(h, 0x85ebca6b);
  h ^= h >>> 13; h = Math.imul(h, 0xc2b2ae35);
  h ^= h >>> 16;
  return h >>> 0;
}

/** k seeds from one seed (deterministic). */
export function seedsOf(k, seed = 1) {
  const out = new Uint32Array(k);
  let s = fmix((seed >>> 0) || 1);
  for (let i = 0; i < k; i++) { s = fmix((s + 0x9e3779b9) >>> 0); out[i] = s; }
  return out;
}

/** A new empty signature (every slot EMPTY) of k slots, or `k` slots at `off` of `into`. */
export function emptySig(k, into = null, off = 0) {
  const s = into || new Uint32Array(k);
  s.fill(EMPTY, off, off + k);
  return s;
}

/** Add one member (its hashStr) to a signature in place: slots [off, off + k). */
export function addHash(sig, h, seeds, off = 0) {
  for (let i = 0; i < seeds.length; i++) {
    const v = fmix((h ^ seeds[i]) >>> 0);
    if (v < sig[off + i]) sig[off + i] = v;
  }
  return sig;
}

/** The signature of a set of strings. */
export function signature(members, seeds) {
  const sig = emptySig(seeds.length);
  for (const m of members) addHash(sig, hashStr(m), seeds);
  return sig;
}

/**
 * The Jaccard estimate of two signatures (slots [ao, ao + k) of a and
 * [bo, bo + k) of b): the share of equal slots. Two empty sets: 0 (they
 * have nothing in common to be alike in).
 */
export function jaccard(a, b, k = a.length, ao = 0, bo = 0) {
  if (a[ao] === EMPTY && b[bo] === EMPTY) return 0;
  let eq = 0;
  for (let i = 0; i < k; i++) if (a[ao + i] === b[bo + i]) eq++;
  return eq / k;
}

/**
 * A signature as a point in {-1, +1}^k (one bit of each slot's hash): two
 * slots' bits agree when the slots do (chance J) and half the time when
 * they don't, so the mean product of two such points is J + noise — their
 * Euclidean geometry follows the sets' similarity, which PCA can project.
 */
export function bitsOf(sig, k, off, out, at) {
  for (let i = 0; i < k; i++) out[at + i] = (fmix(sig[off + i] ^ 0x5bd1e995) & 1) ? 1 : -1;
  return out;
}
