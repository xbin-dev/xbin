/**
 * chat/media-model.js — the images an agent looked at, for the chat kit
 * (/vendor/chat/media-model.js, revision 12, D398): the pure half of
 * /vendor/chat/media.js, which draws them. No lit, no DOM, no
 * imports.
 *
 * An IMAGE is what a call's own result carried (a ToolRecord's `images`,
 * blocks.js ToolImage):
 *   {mime, bytes, w, h, data}         the picture itself: base64, as the
 *                                     agent's adapter sent it
 *   {mime, bytes, w, h, path, version} a picture the host keeps: the view
 *                                     asks ChatCtx.loadImage for its bytes
 *   {mime, bytes, w, h, ref, from?}   the same for one xbind keeps in a
 *                                     session's log (D416, `images=ref`):
 *                                     ref names it there, from is the
 *                                     host's word for which session's
 * Its type is what its BYTES say (sniff, or xbind by the same rules): PNG,
 * JPEG, GIF, WebP — never what was declared, and nothing else is an image
 * here (SVG is a document).
 *
 * Only what the agent saw is called that. An image has a STANDING:
 *   'seen'   the picture came with the call's result, or the host serves the
 *            very version the call showed the model
 *   'now'    the file as it is now, asked for because nothing better is
 *            known: it may have changed since
 *   'unseen' the call named it and the model's request left it out: the
 *            card shows it, under those words; no item of the gallery
 *   'path'   a path alone was reported: no picture (pathOf)
 *
 *   sniff(bytes)            {mime, w, h} of an image's first bytes, or null
 *   imageOf(data)           a ToolImage of base64 text, or null
 *   refOf(item)             a ToolImage of an image item sent by reference
 *   imagesIn(content)       the images of an ACP content list, in both forms
 *   otherImages(content)    how many pictures of a list are of no such type
 *   pathOf(rec)             the image file a read named without its picture
 *   mediaOf(blocks, opts)   every image of a transcript's blocks as gallery
 *                           items, nested ones too
 *   Shelf                   the items a page has seen, kept while the pages
 *                           of the log they came from go (bounded by bytes)
 *   tileFile(path, tile)    a path under a tile's directory, relative to it
 *   factsOf(img), sizeOf    an image's facts, one word each
 *   MEDIA_WORDS             the words
 */


export const MEDIA_WORDS = Object.freeze({
  button: 'Recent media',
  buttonTitle: 'The images this conversation\'s agent has read, newest first',
  all: 'All',
  own: 'This agent',
  sub: 'Sub-agents',
  older: 'Load older',
  loading: 'Loading…',
  notAll: 'Older events are not loaded.',
  partial: 'Some sub-agents could not be read.',
  noneHere: 'No images in the events loaded.',
  close: 'Close',
  newerImage: 'Newer',
  olderImage: 'Older',
  actual: 'Actual size',
  fit: 'Fit',
  goTo: 'Go to the call',
  seen: 'As the agent saw it',
  now: 'The file as it is now',
  unseen: 'Not shown to the agent: too many at once',
  path: 'Only the path was reported',
  pathLong: 'Only the path was reported, not the picture.',
  other: 'The picture is of a type not drawn here (PNG, JPEG, GIF and WebP are).',
  open: 'Open the file as it is now',
  gone: 'The file is not there now',
  refused: 'You may not open this file',
  goneVersion: 'The version it read is no longer kept',
  bad: 'This image could not be drawn',
  goneImage: 'The picture is no longer kept',
  show: 'Show it large',
  of: (i, n) => `${i} of ${n}`,
  readBy: (at, who) => (at && who ? `read ${at} by ${who}` : at ? `read ${at}` : who ? `read by ${who}` : ''),
  subWho: (name) => (name ? `Sub-agent: ${name}` : 'Sub-agent'),
});

// ---- the bytes --------------------------------------------------------------------------------

/** How much of an image is decoded to read its size (a JPEG's frame header follows its metadata). */
export const HEAD_BYTES = 256 << 10;

const u16 = (b, i) => (b[i] << 8) | b[i + 1];
const u32 = (b, i) => b[i] * 0x1000000 + ((b[i + 1] << 16) | (b[i + 2] << 8) | b[i + 3]);
const le16 = (b, i) => b[i] | (b[i + 1] << 8);
const is = (b, at, s) => { for (let i = 0; i < s.length; i++) if (b[at + i] !== s.charCodeAt(i)) return false; return true; };

/** sniff(bytes): what an image's first bytes say — {mime, w, h} (w and h 0 when they can't be read) — or null: not one of the four. */
export function sniff(b) {
  if (!b || b.length < 12) return null;
  if (is(b, 0, '\x89PNG\r\n\x1a\n')) return { mime: 'image/png', ...(b.length >= 24 && is(b, 12, 'IHDR') ? { w: u32(b, 16), h: u32(b, 20) } : { w: 0, h: 0 }) };
  if (is(b, 0, 'GIF87a') || is(b, 0, 'GIF89a')) return { mime: 'image/gif', w: le16(b, 6), h: le16(b, 8) };
  if (b[0] === 0xff && b[1] === 0xd8 && b[2] === 0xff) return { mime: 'image/jpeg', ...jpegSize(b) };
  if (is(b, 0, 'RIFF') && is(b, 8, 'WEBP')) return { mime: 'image/webp', ...webpSize(b) };
  return null;
}

// a JPEG's frame header (SOF), turned as its EXIF orientation says a viewer shows it
function jpegSize(b) {
  let turned = false;
  for (let i = 2; i + 9 < b.length;) {
    if (b[i] !== 0xff) return { w: 0, h: 0 };
    const m = b[i + 1];
    if (m === 0xff) { i++; continue; } // fill
    if (m === 0x01 || (m >= 0xd0 && m <= 0xd8)) { i += 2; continue; }
    if (m >= 0xc0 && m <= 0xcf && m !== 0xc4 && m !== 0xc8 && m !== 0xcc) {
      const h = u16(b, i + 5), w = u16(b, i + 7);
      return turned ? { w: h, h: w } : { w, h };
    }
    if (m === 0xe1 && is(b, i + 4, 'Exif\0\0')) turned = [5, 6, 7, 8].includes(orientation(b, i + 10)); // (above 8 is none: xbind and browsers show it as it lies)
    i += 2 + u16(b, i + 2);
  }
  return { w: 0, h: 0 };
}
function orientation(b, at) {
  const le = is(b, at, 'II');
  const s = (i) => (le ? le16(b, i) : u16(b, i));
  const l = (i) => (le ? le16(b, i) + le16(b, i + 2) * 65536 : u32(b, i));
  const dir = at + l(at + 4);
  if (!(dir + 2 < b.length)) return 1;
  for (let k = 0, n = Math.min(s(dir), 64); k < n; k++) { const e = dir + 2 + k * 12; if (e + 10 > b.length) break; if (s(e) === 0x0112) return s(e + 8); }
  return 1;
}

function webpSize(b) {
  if (b.length < 30) return { w: 0, h: 0 };
  if (is(b, 12, 'VP8X')) return { w: 1 + (b[24] | (b[25] << 8) | (b[26] << 16)), h: 1 + (b[27] | (b[28] << 8) | (b[29] << 16)) };
  if (is(b, 12, 'VP8L')) return { w: 1 + (((b[22] & 0x3f) << 8) | b[21]), h: 1 + (((b[24] & 0x0f) << 10) | (b[23] << 2) | (b[22] >> 6)) };
  if (is(b, 12, 'VP8 ')) return { w: le16(b, 26) & 0x3fff, h: le16(b, 28) & 0x3fff };
  return { w: 0, h: 0 };
}

const headBytes = (data, n) => {
  const s = atob(data.slice(0, Math.ceil(n / 3) * 4));
  const out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
};

/**
 * imageOf(data): base64 text as a ToolImage — {mime, bytes, w, h, data} —
 * or null when its bytes are not a PNG, JPEG, GIF or WebP. Only its head is
 * decoded: 4 KB for most, up to HEAD_BYTES for a JPEG with a long preamble.
 */
export function imageOf(data) {
  if (typeof data !== 'string' || data.length < 16) return null;
  try {
    let t = sniff(headBytes(data, 4096));
    if (t && !t.w && data.length > 5464) t = sniff(headBytes(data, HEAD_BYTES));
    if (!t) return null;
    const pad = data.endsWith('==') ? 2 : data.endsWith('=') ? 1 : 0;
    return { mime: t.mime, bytes: Math.floor(data.length * 3 / 4) - pad, w: t.w, h: t.h, data };
  } catch { return null; } // not base64
}

const TYPES = { 'image/png': 'PNG', 'image/jpeg': 'JPEG', 'image/gif': 'GIF', 'image/webp': 'WebP' };
const count = (n) => (Number.isFinite(n) && n > 0 ? Math.floor(n) : 0);

/** refOf(c): an image item xbind sent by reference ({type: 'image', mimeType, ref, bytes, w, h}) as a ToolImage; null when it is none of the four types. */
export const refOf = (c) => (typeof c.ref === 'string' && c.ref && TYPES[c.mimeType] ? { mime: c.mimeType, bytes: count(c.bytes), w: count(c.w), h: count(c.h), ref: c.ref } : null);

const read = new WeakMap(); // a content item → its image (a call's list is folded again when its page is)

/** imagesIn(content): the images of an ACP content list ({type: 'content', content: {type: 'image', data}}, or a bare image item; one by reference: refOf), in order. */
export function imagesIn(content) {
  const out = [];
  for (const it of Array.isArray(content) ? content : []) {
    const c = it && typeof it === 'object' ? (it.type === 'content' ? it.content : it) : null;
    if (!c || c.type !== 'image') continue;
    if (!read.has(c)) read.set(c, typeof c.data === 'string' ? imageOf(c.data) : refOf(c));
    const img = read.get(c);
    if (img) out.push(img);
  }
  return out;
}

/** otherImages(content): how many image items of a list are none of the four types by their bytes (an SVG, a TIFF, a broken one). */
export const otherImages = (content) => (Array.isArray(content) ? content : []).filter((it) => { const c = it && (it.type === 'content' ? it.content : it); return !!c && c.type === 'image'; }).length - imagesIn(content).length;

/** dataURL(img, data): an image's address — a data: URL, as the pages' CSP blocks blob: — of the type its bytes said. */
export const dataURL = (img, data = img.data) => `data:${img.mime};base64,${data}`;

// ---- what a call showed ----------------------------------------------------------------------

const IMAGE_FILE = /\.(png|jpe?g|gif|webp)$/i;

/**
 * pathOf(rec): the image file a finished read named when no picture came
 * with it ('' otherwise): its location, its arguments' path, a file of its.
 */
export function pathOf(rec) {
  if (!rec || rec.kind !== 'read' || rec.status !== 'completed' || (rec.images && rec.images.length) || rec.otherImages) return ''; // (a picture came, of a type not drawn: not a path alone)
  const a = rec.rawInput && typeof rec.rawInput === 'object' ? rec.rawInput : {};
  for (const p of [rec.locations && rec.locations[0] && rec.locations[0].path, a.file_path, a.path, a.filePath, a.abs_path, ...(rec.files || [])]) {
    if (typeof p === 'string' && IMAGE_FILE.test(p)) return p;
  }
  return '';
}

/** nameOf(rec, img): how an image is called — its own path, else the file its call read. */
export function nameOf(rec, img = null) {
  if (img && img.path) return img.path;
  const a = rec && rec.rawInput && typeof rec.rawInput === 'object' ? rec.rawInput : {};
  for (const p of [a.file_path, a.path, a.filePath, rec && rec.locations && rec.locations[0] && rec.locations[0].path]) if (typeof p === 'string' && p) return p;
  return (rec && (rec.label || rec.title || rec.name)) || 'image';
}

/** shortName(path, tile): a path as a caption says it — relative to the tile when it lies there, else its last three parts. */
export function shortName(path, tile = '') {
  const rel = tileFile(path, tile);
  if (rel) return rel;
  const parts = String(path || '').split('/').filter(Boolean);
  return parts.length > 3 ? `…/${parts.slice(-3).join('/')}` : String(path || '');
}

/**
 * tileFile(path, tile): a path an agent of a tile named, relative to the
 * tile's directory — '' when it does not lie there as far as the text says:
 * a relative path is the session's directory's (the tile's), an absolute
 * one must hold the tile's own path. Never a path that climbs, or a hidden
 * file's.
 */
export function tileFile(path, tile) {
  const p = String(path || ''), t = String(tile || '').replace(/^\/+|\/+$/g, '');
  if (!p || !t) return '';
  let rel = p;
  if (p[0] === '/' || p[0] === '~') {
    const at = p.lastIndexOf(`/${t}/`);
    if (at < 0) return '';
    rel = p.slice(at + t.length + 2);
  }
  rel = rel.replace(/^(\.\/)+/, '');
  const parts = rel.split('/');
  return rel && !parts.some((x) => !x || x[0] === '.') ? rel : '';
}

/**
 * mediaOf(blocks, opts): the images of a transcript's blocks, oldest first,
 * as gallery items:
 *   {key,    unique: the call's block key and the image's place in it
 *    k,      the call's block key (nested or not)
 *    row,    the key of the row it is in (the outermost block)
 *    rec, img (null: a path alone), path, name, standing,
 *    who, sub (a sub-agent read it), at (ms, 0 unknown),
 *    from?}  opts.from: the host's word for another conversation's items
 * opts: agent (who reads at the top), sub (all of it is a sub-agent's),
 * who, from, tile (shortName's). An image whose `standing` the host set
 * ('now') keeps it.
 */
export function mediaOf(blocks, opts = {}) {
  const out = [];
  const go = (list, row, who, sub) => {
    for (const b of list || []) {
      if (b.kind === 'tool' && b.rec) {
        for (const x of callMedia(b.rec, opts.tile)) if (x.standing !== 'unseen') out.push({ ...x, key: `${opts.from ? opts.from + '/' : ''}${b.k}:${x.i}`, k: b.k, row: row || b.k, rec: b.rec, who, sub, at: b.at || 0, ...(opts.from ? { from: opts.from } : {}) });
        if (b.children) go(b.children, row || b.k, MEDIA_WORDS.subWho(firstWords(b.rec)), true);
      } else if (b.kind === 'agent' && b.blocks && b.blocks.length) {
        go(b.blocks, row || b.k, MEDIA_WORDS.subWho(b.title || ''), true);
      }
    }
  };
  go(blocks, '', opts.who || opts.agent || '', !!opts.sub);
  return out;
}
const firstWords = (rec) => { const s = String((rec.rawInput && rec.rawInput.description) || rec.label || rec.title || '').split('\n')[0]; return s.length > 60 ? `${s.slice(0, 59)}…` : s; };

/** callMedia(rec, tile): what one call showed — {i, img, path, name, standing} each; a read that named an image file alone is one 'path' item. */
export function callMedia(rec, tile = '') {
  const list = (rec.images || []).map((img, i) => ({ i, img, path: img.path || nameOf(rec, img), name: shortName(nameOf(rec, img), tile), standing: img.standing || 'seen' }));
  if (list.length) return list;
  const p = pathOf(rec);
  return p ? [{ i: 0, img: null, path: p, name: shortName(p, tile), standing: 'path' }] : [];
}

/**
 * Shelf keeps the items a page has seen, by key, so an image the person may
 * be looking at stays when the page of the log it came from is let go here
 * or dropped from the session's ring there. Bounded: of the items that are
 * not in the transcript (any more), which the shelf alone holds, the oldest
 * go past `max` bytes of base64. What the transcript holds isn't counted: it
 * is there whatever the shelf does, and past `max` of it nothing read back
 * would stay. A picture by reference weighs nothing: all of them stay, and
 * its bytes are asked for when it is drawn.
 *   put(items, live)   take items; live: they are what the transcript holds
 *                      now (its earlier ones are then only kept)
 *   items()            all of them, newest first (the same array until a put
 *                      changed something)
 */
export class Shelf {
  constructor(max = 64 << 20) { this.max = max; this.held = new Map(); this.version = 0; this.out = null; this.n = 0; }

  put(items, live = false) {
    let moved = false;
    if (live) for (const e of this.held.values()) if (e.live) e.live = 0;
    for (const it of items) {
      const e = this.held.get(it.key);
      if (e) { if (live) e.live = 1; if (!same(e.it, it)) { e.it = it; moved = true; } } else { this.held.set(it.key, { it, live: live ? 1 : 0, n: this.n++ }); moved = true; }
    }
    let size = 0;
    for (const e of this.held.values()) if (!e.live) size += weight(e.it);
    if (size > this.max) {
      for (const e of [...this.held.values()].sort((a, b) => order(a, b))) {
        if (size <= this.max) break;
        if (e.live || !weight(e.it)) continue;
        this.held.delete(e.it.key); size -= weight(e.it); moved = true;
      }
    }
    if (moved) { this.out = null; this.version++; }
    return moved;
  }

  items() { return (this.out ||= [...this.held.values()].sort((a, b) => order(b, a)).map((e) => e.it)); }

  clear() { this.held.clear(); this.out = null; this.version++; }
}
const weight = (it) => (it.img && it.img.data ? it.img.data.length : 0);
const same = (a, b) => a.img === b.img && a.standing === b.standing && a.who === b.who && a.at === b.at && a.path === b.path && a.row === b.row;
// oldest first: by time; two of one conversation without one, or at one moment, by their place in it
const order = (x, y) => {
  const a = x.it, b = y.it;
  if (a.at && b.at && a.at !== b.at) return a.at - b.at;
  if ((a.from || '') === (b.from || '') && a.k !== b.k && Number(a.k) && Number(b.k)) return Number(a.k) - Number(b.k);
  return a.k === b.k ? a.i - b.i : x.n - y.n;
};

// ---- words -------------------------------------------------------------------------------------

/** bytesText(n): 812 B, 212 KB, 3.1 MB. */
export function bytesText(n) {
  if (!(n > 0)) return '';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}
/** sizeOf(img): "1600 × 900" ('' unknown). */
export const sizeOf = (img) => (img && img.w > 0 && img.h > 0 ? `${img.w} × ${img.h}` : '');
/** typeOf(img): PNG, JPEG, GIF, WebP. */
export const typeOf = (img) => TYPES[img && img.mime] || '';
/** factsOf(img): its type, its size, its weight: a list, for elements side by side. */
export const factsOf = (img) => [typeOf(img), sizeOf(img), bytesText(img && img.bytes)].filter(Boolean);
/** timeText(ms): 21:13 today, else with its date ('' unknown). */
export function timeText(ms, now = Date.now()) {
  if (!ms) return '';
  const d = new Date(ms), t = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
  return d.toDateString() === new Date(now).toDateString() ? t : `${d.toLocaleDateString([], { month: 'short', day: 'numeric' })} ${t}`;
}
/** counts(items): {all, own, sub}. */
export const counts = (items) => { const sub = items.filter((x) => x.sub).length; return { all: items.length, own: items.length - sub, sub }; };
