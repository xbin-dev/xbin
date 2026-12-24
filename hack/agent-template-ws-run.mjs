// hack/agent-template-ws-run.mjs — a workspace agent's native view rendered
// in node for its tests (agent-template-native-ws.test.mjs,
// agent-template-native-ws-head.test.mjs): the apps played, the seeds of the
// web page's own fake backend, a run that must end with no runtime error and
// no warning diagnostic, and what reads its tree.
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { fullCaps } from '../web/xb/vocab.js';
import { SESSIONS, FULL, EMPTY, CONVERSATION, CARDS, fresh, now as NOW } from '../builtin-templates/agent/test/ws-stub.mjs';

export const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;

// The apps played: one that shows the tile as the person's agent (the wire
// feature `agent`) on a phone or an iPad; one without the feature; and one
// from before vocabulary D233 (no card, connection, request or session, the
// chat family at its old revisions). EARLIER: the app before D412 (the agent's
// chrome with a menu of its own, no row in the composer, a title that is words).
export const app = (width = 'compact', agent = true) => { const c = fullCaps(); if (agent) c.features.push('agent', 'agent.menu'); c.width = width; return c; };
export const PHONE = app();
export const PAD = app('regular');
export const EARLIER = (() => {
  const c = app();
  c.features = c.features.filter((f) => f !== 'agent.menu');
  Object.assign(c.prims, { screen: 2, composer: 2, button: 4, field: 1, toggle: 2, picker: 2, section: 1, row: 3, meter: 1 });
  return c;
})();
export const BEFORE = (() => {
  const c = app('compact', false);
  for (const p of ['card', 'connection', 'request', 'session']) delete c.prims[p];
  Object.assign(c.prims, { transcript: 2, question: 1, plan: 1, composer: 1 });
  return c;
})();

export const seedOf = (over = {}) => ({ sessions: fresh(SESSIONS), full: fresh(FULL), empty: fresh(EMPTY), ...over });
export const talking = (over = {}) => seedOf({ cards: { 1: fresh(CARDS) }, views: { 1: fresh(CONVERSATION) }, ...over });

export async function run(seed, steps = [], { caps = PHONE, data = {}, calls } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', steps: [{ wait: 300 }, ...steps],
    data: { now: NOW, self: 'xbin/wsagent', setup: TPL + 'test/ws-native-stub.mjs', seed, ...(calls !== undefined ? { calls } : {}), ...data } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  r.asked = r.messages.filter((m) => m.op === 'call' && m.what === 'agent').map((m) => m.args.msg);
  return r;
}

export function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v))
    && (q.has == null || JSON.stringify(n.p || {}).includes(q.has));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
export const find = (tree, m) => all(tree.root || tree, m)[0] || null;
export const json = (tree) => JSON.stringify(tree);
export const sent = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
export const labels = (tree, q) => all(tree.root, q).map((n) => n.p.label);
