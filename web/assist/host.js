/**
 * assist/host.js — the host the editor assistant works on, made of the tile
 * window's editor buffers (D287; web/code-buffers.js, the editor's) and the
 * tile's file list:
 *
 *   el.host = hostFor(buffersFor(component), component);
 *
 * read, propose and active are the buffers' own (unsaved edits and pending
 * proposals included); list is GET /api/xbin/code/tree as the person (their
 * session: the tile window is xbin's chrome), kept for a few seconds so the
 * editor context and list_files of one turn read it once. open(path) asks
 * the window for the file's tab when the buffers can (the proposed changes'
 * rows call it).
 */
export const TREE_TTL = 5000;

/** codeTree(component, {fetch}) → [{path, size}]; throws with the server's words. */
export async function codeTree(component, { fetch: f = null } = {}) {
  const fetcher = f || ((...a) => globalThis.fetch(...a));
  const r = await fetcher(`/api/xbin/code/tree?component=${encodeURIComponent(component)}`, { credentials: 'same-origin', headers: { Accept: 'application/json' } });
  let d = null;
  try { d = await r.json(); } catch { d = null; }
  if (!r.ok) throw new Error((d && typeof d.error === 'string' && d.error) || (r.status === 403 ? 'no code access for this tile' : `the file list: HTTP ${r.status}`));
  return ((d && d.files) || []).filter((x) => x && typeof x.path === 'string').map((x) => ({ path: x.path, size: x.size }));
}

/** hostFor(buffers, component, {fetch}): the assistant's host over the editor's buffers. */
export function hostFor(buffers, component, { fetch: f = null } = {}) {
  let tree = null, at = 0;
  return {
    list() {
      if (!tree || Date.now() - at > TREE_TTL) { at = Date.now(); tree = codeTree(component, { fetch: f }); tree.catch(() => { tree = null; }); }
      return tree;
    },
    read: (path, opts) => buffers.read(path, opts),
    propose: (path, text, opts) => buffers.propose(path, text, opts),
    active: () => buffers.active(),
    open: typeof buffers.openFile === 'function' ? (path) => buffers.openFile(path) : undefined,
  };
}
