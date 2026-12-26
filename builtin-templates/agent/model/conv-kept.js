// model/conv-kept.js — what of the conversation list is kept on the device
// between two runs of the app's view, so it paints at once before the network
// answers (native/convs.js keeps it in the app's store for the tile): the
// first rows as they were drawn, what waits, the filters' counts. A row keeps
// what a row says (model/conv-row.js) and nothing of a transcript beyond how
// its last thing starts. Pure: node tests in hack/agent-template-conv-row.test.mjs.

/** KEPT_ROWS: the most rows kept (three screens of a phone). */
export const KEPT_ROWS = 40;
const V = 1;

const FIELDS = ['id', 'title', 'status', 'waiting', 'kids', 'unfinished', 'owner', 'visibility', 'teamRole', 'members', 'access', 'mine', 'activityMs', 'readMs',
  'pinnedAt', 'archivedAt', 'engine', 'hosted', 'last', 'now', 'origin', 'parentId', 'rootId'];
const small = (o, n) => { try { return JSON.stringify(o).length <= n ? o : undefined; } catch { return undefined; } };

function slim(r) {
  const out = {};
  for (const k of FIELDS) if (r[k] !== undefined && r[k] !== null && r[k] !== '') out[k] = r[k];
  if (r.harness) out.harness = { provider: r.harness.provider, name: r.harness.name, state: r.harness.state };
  if (r.result && !r.last) out.result = String(r.result).slice(0, 200);
  else if (r.status === 'error') out.result = String(r.result || '').slice(0, 200);
  if (r.status === 'waiting_input' && r.pendingState) out.pendingState = small(r.pendingState, 2000) || { kind: r.pendingState.kind };
  return out;
}

/** pack(list, needs, me): what to keep — null while there is nothing worth it (another view than your chats). */
export function pack(list, needs, me) {
  if (!list.loaded || list.scope !== 'mine' || list.archived || list.filter) return null;
  const pinned = list.pinned.slice(0, KEPT_ROWS).map(slim);
  const t = list.tally();
  return { v: V, user: (me && me.user) || '', pinned, items: list.items.slice(0, Math.max(0, KEPT_ROWS - pinned.length)).map(slim),
    needs: (needs || []).slice(0, 10).map((n) => ({ ...n, run: slim(n.run || {}), pendingState: small(n.pendingState || null, 2000) || undefined })),
    counts: { unread: t.unread, working: t.working, shared: t.shared, archived: t.archived } };
}

/** unpack(k): what was kept, or null when it isn't one of ours (another version, nothing). */
export function unpack(k) {
  if (!k || typeof k !== 'object' || k.v !== V || !Array.isArray(k.items)) return null;
  return { user: k.user || '', pinned: k.pinned || [], items: k.items, needs: k.needs || [], counts: k.counts || null };
}
