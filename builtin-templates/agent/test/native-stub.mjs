// native-stub.mjs — backend.mjs's fake backend (STUB) for the native view's
// tree tests: hack/xbn/node.mjs imports this as `data.setup` in the worker
// that runs native.js, so the same seeds that drive the web tests drive the
// native ones. The stub's own routes answer; this adds what only the native
// view asks for (paged views, deltas on the stream are the stub's SSE as is)
// and the seed's extra routes: seed.routes = [[method, regexp source, json, status?]],
// seed.hang = [regexp source]: reads that never answer.
// Coding-harness conversations: seed = harnessSeed() (harness-fixtures.mjs),
// the same seed the web tests use; native-ext-probe.mjs wraps this setup
// with a module hooked into every native seam.
//
//   runNative({entry: 'native.js', data: {setup: '<this file>', seed}, steps: [{call: ['push', ev]}, …]})
//
// Exports for {call} steps: push(ev) (a stream event), route(method, re, json,
// status?) (answer a route from now on); result() → {calls} (what the tile sent).
import { STUB } from './backend.mjs';

let touch = () => {};

export default function setup({ data, touch: t }) {
  touch = t;
  const keep = globalThis.xbin;
  STUB(data.seed || {}); // sets window.xbin (window is globalThis here)
  const stub = globalThis.xbin;
  const json = globalThis.__json;
  // a paged view (?limit=&before=) is the stub's whole view, with nothing older
  globalThis.__route('GET', /\/runs\/(\d+)\/view\?/, async (m) => {
    const r = await stub.fetch(`/api/${stub.self}/runs/${m[1]}/view`);
    const v = await r.json();
    const paged = (data.seed.pages || {})[m[1]];
    return json({ previews: 'auto', hasOlder: false, compacted: 0, linkCount: (v.links || []).length, ...v, ...(paged || {}) });
  });
  // a person's two homes (seed.homeRows = {'': [rows], global: [rows]}, a
  // partitioned page): each conversation list and view answers from the home
  // the call reaches (xbin.fetch's {partition: 'global'}), as homes.mjs's do
  if (data.seed.homeRows) {
    const rows = data.seed.homeRows;
    globalThis.__route('GET', /\/conversations\?(.*)$/, (m, o) => {
      const q = new URLSearchParams(m[1]);
      let list = rows[o?.partition || ''] || [];
      if (q.get('scope') === 'shared') list = list.filter((r) => r.visibility === 'team' || r.members);
      else if (q.get('scope') === 'mine') list = list.filter((r) => r.mine);
      return json({ pinned: [], items: list, next: '' });
    });
    globalThis.__route('GET', /\/runs\/(\d+)\/view/, (m, o) => {
      const home = o?.partition || '';
      const r = (rows[home] || []).find((x) => x.id === +m[1]);
      if (!r) return json({ error: 'no such conversation here' }, 404);
      return json({ cursor: 'g.1', run: { pendingState: {}, ...r }, access: r.access, messages: [{ id: 1, runId: r.id, seq: 1, role: 'user', content: `hello from ${r.title}`, created: 1 }],
        steps: [], links: [], queued: [], drafts: [], chain: [], files: [], memory: {}, config: {}, messageFiles: {}, home, hasOlder: false, compacted: 0, linkCount: 0 });
    });
  }
  // the agent's config (seed.config): PATCH merges into it, as _backend/config_patch.go does
  if (data.seed.config) {
    const cfg = data.seed.config;
    const merge = (a, b) => { for (const [k, v] of Object.entries(b)) a[k] = v && typeof v === 'object' && !Array.isArray(v) ? merge({ ...(a[k] || {}) }, v) : v; return a; };
    globalThis.__route('GET', /\/config$/, () => json(JSON.parse(JSON.stringify(cfg))));
    globalThis.__route('PATCH', /\/config$/, (m, o) => json(JSON.parse(JSON.stringify(merge(cfg, JSON.parse(o.body))))));
  }
  for (const [method, re, body, status] of data.seed.routes || []) route(method, re, body, status);
  for (const re of data.seed.hang || []) globalThis.__route('GET', new RegExp(re), () => new Promise(() => {})); // never answered: what stands there meanwhile
  // what the worker's own stub has that STUB lacks (native, events, dialogs)
  globalThis.xbin = Object.assign(keep, {
    self: stub.self, iface: data.seed.iface ? (slot) => data.seed.iface[slot] ?? null : stub.iface, download: stub.download,
    partition: data.seed.partition, // a partitioned instance's page (model/partition.js); unset: today's
    fetch: async (u, o) => { touch(); const r = await stub.fetch(u, o); touch(); return r; },
  });
}

export function route(method, re, body, status = 200) {
  // (status 'never': the answer doesn't come, for a screen that is still loading)
  globalThis.__route(method, new RegExp(re), () => (status === 'never' ? new Promise(() => {}) : globalThis.__json(body, status)));
}

// openScreen(entry): a screen over the open conversation, as the card or the menu that leads to it pushes it
export async function openScreen(entry) { touch(); const { push: over } = await import('../native/ui.js'); over({ ...entry }); touch(); }

export function push(ev) { touch(); globalThis.__push(ev); }

export const result = () => ({ calls: globalThis.__calls });
