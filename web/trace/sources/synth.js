/**
 * trace/sources/synth.js — the synthetic trajectory as a TraceSource
 * (/vendor/trace/sources/synth.js, D355; kit revision 2): `synth()`'s reads,
 * async, with what a real transport adds — a latency, refusals as
 * TraceFails — so the kit's views and a host's wiring are tested on the
 * same bytes as the node tests, loading states and errors included.
 *
 *   const src = SynthSource({seed: 7, calls: 5000, latency: 30});
 *   const src = SynthSource({src: synth({…})});           // one already made
 *   const src = SynthSource({calls: 200, fail: {body: 'unsupported'}});
 *   src.planted   src.sync   src.bump()                  // bump: rev moves, watchers hear it
 */
import { synth } from '../model/synth.js';
import { READS } from '../model/shapes.js';
import { TraceFail } from './http.js';

const STATUS = { bad_request: 400, forbidden: 403, not_found: 404, gone: 410, too_large: 413, unsupported: 501 };

/**
 * @param {object} [opts]  synth()'s options, and: `src` (a synth() already made), `latency` (ms a read
 *                         takes), `fail` ({read: code}: refuse that read), `watch` (true: serve watch)
 */
export function SynthSource(opts = {}) {
  const { src: given, latency = 0, fail = {}, watch = false, ...o } = opts;
  const s = given || synth(o);
  let rev = 0;
  const subs = new Set();
  const wait = () => (latency > 0 ? new Promise((r) => setTimeout(r, latency)) : Promise.resolve());
  const out = {
    caps: { ...s.caps, watch: watch || s.caps.watch },
    planted: s.planted,
    sync: s.sync,
    options: s.options,
    reads: Object.fromEntries(READS.map(([n]) => [n, 0])),
    /** The trajectory moved on (as a live one would): rev grows, watchers get the head. */
    bump() { rev++; const h = out.sync.head(); h.rev += rev; for (const cb of subs) cb(h); },
  };
  for (const [name] of READS) {
    out[name] = async (req) => {
      out.reads[name]++;
      await wait();
      if (fail[name]) throw new TraceFail({ error: `${name}: refused (${fail[name]})`, code: fail[name] }, STATUS[fail[name]] || 0);
      try {
        const a = s.sync[name](req);
        if (name === 'head') { a.rev += rev; if (watch) a.caps = { ...a.caps, watch: true }; }
        return a;
      } catch (e) {
        if (e?.body?.code) throw new TraceFail(e.body, STATUS[e.body.code] || 0);
        throw e;
      }
    };
  }
  if (watch) out.watch = (cb) => { subs.add(cb); return () => subs.delete(cb); };
  return out;
}
