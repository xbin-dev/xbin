/**
 * trace/sources/index.js — every source of the kit from one module
 * (/vendor/trace/sources/index.js, D355; kit revision 2), for a host's
 * one lazy import:
 *
 *   const { HttpSource, composeSource } = await import('/vendor/trace/sources/index.js');
 */
export { HttpSource, TraceFail, queryOf } from './http.js';
export { SynthSource } from './synth.js';
export { composeSource } from './compose.js';
export { cachedSource, PartStore, textCacheStats } from './cache.js';
export { pollWatch } from './watch.js';
