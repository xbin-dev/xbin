// hack/agent-template-ws-why-stub.mjs — the workspace agent's backend stub
// (builtin-templates/agent/test/ws-native-stub.mjs) with the trace routes
// a Why? reads and starts: a head that may analyse, an offer of the
// conversation's one model, and the start — so a node test drives the ws
// view's Why? to its POST (hack/agent-template-native-why.test.mjs).
import base from '../builtin-templates/agent/test/ws-native-stub.mjs';
export * from '../builtin-templates/agent/test/ws-native-stub.mjs';

const json = (b, status = 200) => new Response(JSON.stringify(b), { status, headers: { 'Content-Type': 'application/json' } });
export const OFFER = { models: ['fake/fake-chat'], model: 'fake/fake-chat', why: { calls: 16, tokens: 600000, windows: 0 } };

export default function setup(o) {
  base(o);
  const next = globalThis.xbin.fetch;
  globalThis.xbin.fetch = async (u, opt = {}) => {
    const m = opt.method || 'GET';
    if (m === 'GET' && /\/trace\/head$/.test(u)) return json({ id: 'r1', caps: { analyse: true } });
    if (m === 'GET' && /\/trace\/analyses\?/.test(u)) return json({ from: 0, next: null, items: [], offer: OFFER });
    if (m === 'POST' && /\/trace\/analyses$/.test(u)) {
      globalThis.__calls.push({ method: m, url: u, body: opt.body });
      return json({ id: 'a1', status: 'queued', budget: OFFER.why });
    }
    return next(u, opt);
  };
}
