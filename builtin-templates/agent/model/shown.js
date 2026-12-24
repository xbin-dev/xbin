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
// A page draws previews (D417): a copy as wide as the picture's box, of the
// widths the backend makes (/thumb fmt=auto), the file itself (/raw) only
// once a person opens it large. A picture's width and height come with the
// row that names it — a call's `images`; `pictures` for what a row names by
// path alone (a person's attachments, a call from before `images`;
// _backend/picture_size.go) — so its box is there before its bytes.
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
  return names.length ? names.map((path) => ({ mime: '', bytes: 0, w: 0, h: 0, path, ...factsIn(m, path), version: 0, sha: '', standing: 'now', run: m.runId })) : null;
}

// what row m's `pictures` say the file at path is now
const factsIn = (m, path) => {
  const x = (Array.isArray(m.pictures) ? m.pictures : []).find((p) => p.path === path);
  return x ? { mime: x.mime || '', bytes: x.bytes || 0, w: x.w || 0, h: x.h || 0 } : null;
};

/** attachedPicture(m, path): the picture a person's message carried at path, as the kit's ToolImage; null: it is none, or not there now. */
export function attachedPicture(m, path) {
  const x = m && (Array.isArray(m.pictures) ? m.pictures : []).find((p) => p.path === path);
  return x ? { mime: x.mime || '', bytes: x.bytes || 0, w: x.w || 0, h: x.h || 0, path, version: x.version || 0, sha: x.sha || '', standing: 'now', run: m.runId } : null;
}

// --- previews -------------------------------------------------------------------------------------

/** The widths the backend scales a picture to (thumb.go thumbWidths). */
export const WIDTHS = Object.freeze([64, 128, 256, 512, 1024, 2048]);
/** The widest copy asked for anywhere but in the large view: past it a screenshot's copy is over 100 KB. */
export const PREVIEW = 512;
const NEAR = 0.7; // a copy this near under the pixels there are will do: the next one weighs three times as much
const widthOf = (px) => WIDTHS.find((w) => w >= px) || WIDTHS.at(-1);
/** previewWidth(px): the preview for a box that is px device pixels wide (the rule of xbind's kit, /vendor/chat/previews.js stepFor). */
export const previewWidth = (px) => Math.min(PREVIEW, widthOf(px * NEAR));
/** A picture this heavy is not read unasked where it has no preview (a WebP, one too large to scale). */
export const PLAIN_MAX = 256 << 10;

// what the backend this page talks to makes (its views say: `previews`): one from before fmt=auto refuses the word
let auto = true;
export const previewsAre = (word) => { auto = word === 'auto'; };
export const autoPreviews = () => auto;

/** imagePath(img, w): the route of a picture's bytes under this backend: /thumb for a copy of the first of WIDTHS that is w or more, else (0) /raw, the file itself. */
export function imagePath(img, w = 0) {
  const q = `path=${encodeURIComponent(img.path)}${img.version ? `&v=${img.version}${img.sha ? `&sha=${img.sha}` : ''}` : ''}`;
  return w ? `/runs/${img.run}/thumb?${q}&w=${widthOf(w)}${auto ? '&fmt=auto' : ''}` : `/runs/${img.run}/raw?${q}`;
}
