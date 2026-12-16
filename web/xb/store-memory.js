/**
 * xb/store-memory.js — `xbin.native.store` kept in memory (D350,
 * native/spec/tree.md §16): the runtime's own store where the app keeps none
 * (an app without the wire feature `store`: it lives as long as the
 * runtime), and the stand-in for the app's in the preview host and the node
 * runner (seedable from a fixture). The app's store (XbinCore
 * NativeTileStore.swift) follows the same rules and answers the same
 * vectors (native/spec/store-vectors.json).
 *
 *   const s = createMemoryStore({seed: {key: value, …}});
 *   await s.handle({op: 'get', key})         → the value (a copy) | null
 *   await s.handle({op: 'set', key, value})  → true
 *   await s.handle({op: 'delete', key})      → whether it was there
 *   await s.handle({op: 'keys', prefix?})    → the keys, sorted
 *   s.dump()                                  → {key: value} (tests)
 *
 * Rules: a key is a string of 1–200 characters without control characters;
 * a value is JSON (no undefined, functions or non-finite numbers), at most
 * 1 MiB as JSON text; a tile's keys and values together at most 5 MiB (UTF-8
 * bytes of each key plus its value's JSON text). A broken rule rejects with
 * an Error whose message starts with its code — `bad-key:`, `bad-value:`,
 * `too-big:`, `full:`, `bad-op:` — and changes nothing. Never secrets: the
 * store is plain data on the device (docs/native.md §The store).
 */
export const STORE_LIMITS = Object.freeze({ key: 200, value: 1 << 20, tile: 5 << 20, workspace: 50 << 20 });

const enc = new TextEncoder();
const bytes = (s) => enc.encode(s).length;

export class StoreError extends Error {
  constructor(code, words) { super(`${code}: ${words}`); this.code = code; }
}

/** checkKey(key) → the key, or throws bad-key. */
export function checkKey(key) {
  if (typeof key !== 'string' || key.length < 1 || key.length > STORE_LIMITS.key || /[\u0000-\u001f\u007f]/.test(key)) {
    throw new StoreError('bad-key', 'a key is a string of 1 to 200 characters, no control characters');
  }
  return key;
}

// jsonText(value) → its JSON text (JSON.stringify's: an undefined field is
// left out), or throws bad-value: a value that is no JSON at all (undefined,
// a function) and a non-finite number anywhere — which JSON would silently
// turn into null — are refused.
export function jsonText(value) {
  const nonFinite = (v) => (typeof v === 'number' ? !Number.isFinite(v)
    : v && typeof v === 'object' ? (Array.isArray(v) ? v.some(nonFinite) : Object.values(v).some(nonFinite)) : false);
  let text;
  try { text = nonFinite(value) ? undefined : JSON.stringify(value); } catch { text = undefined; }
  if (typeof text !== 'string') throw new StoreError('bad-value', 'a value is JSON (no undefined, functions or non-finite numbers)');
  return text;
}

export function createMemoryStore({ seed = null, limits = STORE_LIMITS } = {}) {
  const map = new Map(); // key -> JSON text
  let used = 0;
  const put = (k, text) => {
    const old = map.get(k);
    if (old !== undefined) used -= bytes(k) + bytes(old);
    map.set(k, text);
    used += bytes(k) + bytes(text);
  };
  if (seed && typeof seed === 'object') for (const [k, v] of Object.entries(seed)) put(k, JSON.stringify(v));

  async function handle(req) {
    const op = req?.op;
    switch (op) {
      case 'get': {
        const t = map.get(checkKey(req.key));
        return t === undefined ? null : JSON.parse(t);
      }
      case 'set': {
        const k = checkKey(req.key);
        const text = jsonText(req.value);
        if (bytes(text) > limits.value) throw new StoreError('too-big', 'a value is at most 1 MiB as JSON');
        const old = map.get(k);
        const next = used - (old === undefined ? 0 : bytes(k) + bytes(old)) + bytes(k) + bytes(text);
        if (next > limits.tile) throw new StoreError('full', 'the tile\'s store is full (5 MiB): delete what it no longer needs');
        put(k, text);
        return true;
      }
      case 'delete': {
        const k = checkKey(req.key);
        const old = map.get(k);
        if (old === undefined) return false;
        map.delete(k);
        used -= bytes(k) + bytes(old);
        return true;
      }
      case 'keys': {
        const prefix = req.prefix == null ? '' : String(req.prefix);
        return [...map.keys()].filter((k) => k.startsWith(prefix)).sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
      }
      default: throw new StoreError('bad-op', `unknown store op ${JSON.stringify(op)} (get, set, delete, keys)`);
    }
  }
  return {
    handle,
    get used() { return used; },
    dump() { const o = {}; for (const [k, t] of [...map].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))) o[k] = JSON.parse(t); return o; },
  };
}
