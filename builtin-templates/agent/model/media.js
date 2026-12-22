// model/media.js — the images a conversation's agents looked at (D398), for
// a view that draws them itself: the native view's cards and its Recent
// media (native/media.js). The web page has xbind's chat kit for it
// (page-media.js, /vendor/chat/media-model.js), which an older xbind lacks:
// a native view must load without it, so the few rules are here, over the
// fold's own blocks, with the kit's words (held to them by
// hack/agent-template-native-media.test.mjs).
//
//   imagesOf(b)        what one call showed: [{path, version, run, mime, bytes, w, h, standing}], or — a
//                      coding agent's read of an image, whose row keeps the path alone — one of standing 'path'
//   mediaItems(blocks, who)  every image of a conversation's blocks, newest first, its subagents' too (not one
//                      its request left out, 'unseen': the gallery is what the agent looked at):
//                      [{key, id (the call's block), row (the outermost), img, name, who, sub, at (seconds)}]
//   factsOf(img), standingWords(standing), readBy(at, who)
//
// Pure: no DOM, no lit.
import { acpRecord } from './harness-heads.js';
import { parseArgs } from './tool-heads.js';

export const WORDS = Object.freeze({
  button: 'Recent media', all: 'All', own: 'This agent', sub: 'Sub-agents', older: 'Load older', notAll: 'Older events are not loaded.',
  noneHere: 'No images in the events loaded.', newerImage: 'Newer', olderImage: 'Older', seen: 'As the agent saw it', now: 'The file as it is now', unseen: 'Not shown to the agent: too many at once',
  path: 'Only the path was reported', goneVersion: 'The version it read is no longer kept', gone: 'The file is not there now', bad: 'This image could not be drawn',
  of: (i, n) => `${i} of ${n}`,
  subWho: (name) => (name ? `Sub-agent: ${name}` : 'Sub-agent'),
});
/** What a coding agent's row says instead of a picture (page-media.js imageNow). */
export const PATH_ONLY = 'No picture came with this read, or none was kept: only its path.';

const IMAGE_FILE = /\.(png|jpe?g|gif|webp)$/i;
const TYPE = { 'image/png': 'PNG', 'image/jpeg': 'JPEG', 'image/gif': 'GIF', 'image/webp': 'WebP' };

const bytesText = (n) => (!(n > 0) ? '' : n < 1024 ? `${n} B` : n < 1048576 ? `${Math.round(n / 1024)} KB` : `${(n / 1048576).toFixed(1)} MB`);
/** sizeOf(img): "1600 × 900" ('' not known). */
export const sizeOf = (img) => (img && img.w > 0 && img.h > 0 ? `${img.w} × ${img.h}` : '');
/** factsOf(img): its type, its size, its weight, one word each. */
export const factsOf = (img) => [TYPE[img.mime] || '', sizeOf(img), bytesText(img.bytes)].filter(Boolean);
export const standingWords = (s) => (s === 'seen' ? WORDS.seen : s === 'now' ? WORDS.now : s === 'unseen' ? WORDS.unseen : WORDS.path);

// a coding agent's finished read that named an image file: its row keeps the path
function pathOf(b) {
  if (!b.acp) return '';
  const rec = acpRecord(b, parseArgs(b.args)), a = rec.rawInput && typeof rec.rawInput === 'object' ? rec.rawInput : {};
  if (rec.kind !== 'read' || rec.status !== 'completed') return '';
  return [rec.locations[0]?.path, a.file_path, a.path, a.filePath, a.abs_path, ...rec.files].find((p) => typeof p === 'string' && IMAGE_FILE.test(p)) || '';
}

const memo = new WeakMap(); // a block (the fold hands the same one back until it changes) → its images
/** imagesOf(b): what one call's block showed. */
export function imagesOf(b) {
  let list = memo.get(b);
  if (!list) {
    list = b.images || [];
    if (!list.length) { const p = pathOf(b); if (p) list = [{ path: p, version: 0, mime: '', bytes: 0, w: 0, h: 0, standing: 'path' }]; }
    memo.set(b, list);
  }
  return list;
}

const short = (p) => { const x = String(p || '').split('/').filter(Boolean); return x.length > 3 ? `…/${x.slice(-3).join('/')}` : String(p || ''); };
const line = (s) => { const t = String(s || '').split('\n')[0]; return t.length > 60 ? `${t.slice(0, 59)}…` : t; };

/** mediaItems(blocks, who): every image of a conversation, newest first. */
export function mediaItems(blocks, who) {
  const out = [];
  const go = (list, row, name, sub) => {
    for (const b of list || []) {
      if (b.k !== 'tool' && b.k !== 'agent') continue;
      const top = row || b.id;
      imagesOf(b).forEach((img, i) => img.standing !== 'unseen' && out.push({ key: `${b.id}:${i}`, id: b.id, row: top, img, name: short(img.path), who: name, sub, at: b.created || 0 }));
      if (b.k === 'agent') go(b.blocks, top, WORDS.subWho(line((b.link && b.link.label) || b.headline)), true);
      else if (b.kids) go(b.kids, top, WORDS.subWho(line(b.headline)), true);
    }
  };
  go(blocks, '', who, false);
  // (at one second, as two calls of one turn are: by their place)
  return out.map((x, n) => [x, n]).sort(([a, i], [b, j]) => b.at - a.at || j - i).map(([x]) => x);
}
