// model/shown.js — the pictures a tool of this agent's own showed the model
// (D398), for the chat kit's record (`images`, revision 12) and the gallery.
//
// A tool row says them itself (`images`: the session file, the version it
// was at then, its type and size — _backend/files_shown.go); that version is
// what GET /runs/{id}/raw and /thumb serve with v=, so it is what the agent
// saw — but one marked `unseen`, which the call named and the request left out
// (a request carries the newest few). A coding agent's pictures are said the
// same way (_backend/harness_images.go). A row from before that names its files in its text alone (the rules
// are _backend/attach.go shownImages'): the page can show only the file as
// it is now, and says so (standing 'now').
//
// Pure (no DOM, no imports): node-tested in hack/agent-template-media.test.mjs.

const OK = 'Showing ';                 // file_view's and doc_view's answer
const SHOTS = 'screenshots (shown to you after these tool results): '; // browser_check's line of them (browserShotsLead)
const key = (p) => (typeof p === 'string' && p && !p.startsWith('/') && !p.split('/').some((x) => !x || x === '.' || x === '..') ? p : '');

/** namedImages(name, content): the session files a call's text says it showed — this agent's own tools' text alone (an MCP server's may name any file). */
export function namedImages(name, content) {
  const c = String(content || '');
  if (name === 'file_view' || name === 'doc_view') return c.startsWith(OK) ? [c.slice(OK.length).split(' (')[0]].filter(key) : [];
  if (name === 'browser_check') {
    const line = c.split('\n').find((l) => l.startsWith(SHOTS));
    return line ? line.slice(SHOTS.length).split(', ').filter(key) : [];
  }
  return [];
}

/**
 * shownBy(m, name) → the kit's ToolImages of tool row m (null: none): each
 * with its path and version, and `run`, whose files they are.
 */
export function shownBy(m, name) {
  if (!m) return null;
  if (Array.isArray(m.images) && m.images.length) {
    return m.images.map((x) => ({ mime: x.mime || '', bytes: x.bytes || 0, w: x.w || 0, h: x.h || 0, path: x.path, version: x.version || 0, sha: x.sha || '', standing: x.unseen ? 'unseen' : x.version ? 'seen' : 'now', run: m.runId }));
  }
  const names = namedImages(name, m.content);
  return names.length ? names.map((path) => ({ mime: '', bytes: 0, w: 0, h: 0, path, version: 0, sha: '', standing: 'now', run: m.runId })) : null;
}

/** imagePath(img, w): the route of a picture's bytes under this backend: /thumb for a copy at most about w pixels wide, else /raw. */
export function imagePath(img, w = 0) {
  const q = `path=${encodeURIComponent(img.path)}${img.version ? `&v=${img.version}${img.sha ? `&sha=${img.sha}` : ''}` : ''}`;
  return w ? `/runs/${img.run}/thumb?${q}&w=${Math.max(16, Math.min(2048, Math.ceil(w)))}` : `/runs/${img.run}/raw?${q}`;
}
