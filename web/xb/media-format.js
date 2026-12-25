/**
 * xb/media-format.js — what `files`, `player` and `map` compute from their
 * props (D419): a file's kind, icon and words, a player's times, a map's
 * frame round its places. The app answers the same (XbinRendererModel
 * FileKinds, PlayerModel, MapFit); native/spec/media-vectors.json holds both
 * (hack/xb-media.test.mjs, MediaModelTests). No DOM, no imports.
 *
 *   fileKind(name, mime)  'image' … 'other': the media type decides, else the extension
 *   fileIcon(kind)        its icon name (vocab.js ICONS); fileWord(kind) its word
 *   sizeWords(bytes)      "812 B", "212 KB", "3.1 MB", "1.4 GB" ('' unknown)
 *   fileList(files)       a node's files as they are drawn
 *   playTime(seconds)     "0:07", "3:20", "1:02:03"
 *   nextRate(rate)        1 → 1.5 → 2 → 1; rateWords(1.5) "1.5×"
 *   mapFit(markers)       {x, y, w, h} on the world square (Web Mercator, 0…1),
 *                         with room round the places; null without a place
 *   mapPlace(fit, marker, W, H)  where a place lies in a box of W × H
 */

// kind → [icon, word]
const KINDS = {
  image: ['photo', 'Picture'], video: ['video', 'Film'], audio: ['music', 'Sound'], pdf: ['doc', 'PDF'],
  document: ['doc', 'Document'], sheet: ['grid', 'Spreadsheet'], slides: ['chart', 'Slides'], text: ['doc', 'Text'],
  code: ['code', 'Code'], web: ['globe', 'Web page'], archive: ['archive', 'Archive'], calendar: ['calendar', 'Calendar'],
  contact: ['contact', 'Contact'], mail: ['mail', 'Mail'], other: ['file', 'File'],
};

// media type → kind; a whole one before its family
const MIME = {
  'application/pdf': 'pdf', 'image/svg+xml': 'image',
  'application/msword': 'document', 'application/rtf': 'document', 'text/rtf': 'document',
  'application/vnd.openxmlformats-officedocument.wordprocessingml.document': 'document',
  'application/vnd.oasis.opendocument.text': 'document', 'application/vnd.apple.pages': 'document',
  'application/vnd.ms-excel': 'sheet', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': 'sheet',
  'application/vnd.oasis.opendocument.spreadsheet': 'sheet', 'application/vnd.apple.numbers': 'sheet',
  'text/csv': 'sheet', 'text/tab-separated-values': 'sheet',
  'application/vnd.ms-powerpoint': 'slides', 'application/vnd.openxmlformats-officedocument.presentationml.presentation': 'slides',
  'application/vnd.oasis.opendocument.presentation': 'slides', 'application/vnd.apple.keynote': 'slides',
  'text/html': 'web', 'application/xhtml+xml': 'web', 'application/x-webarchive': 'web', 'multipart/related': 'web',
  'application/zip': 'archive', 'application/gzip': 'archive', 'application/x-gzip': 'archive', 'application/x-tar': 'archive',
  'application/x-7z-compressed': 'archive', 'application/zstd': 'archive', 'application/vnd.rar': 'archive', 'application/x-bzip2': 'archive',
  'text/calendar': 'calendar', 'text/vcard': 'contact', 'text/x-vcard': 'contact', 'message/rfc822': 'mail',
  'application/json': 'code', 'application/xml': 'code', 'text/xml': 'code', 'text/css': 'code',
  'text/javascript': 'code', 'application/javascript': 'code', 'application/x-sh': 'code', 'application/yaml': 'code',
};
const FAMILY = { image: 'image', video: 'video', audio: 'audio', text: 'text' };

const EXT = {
  image: 'png jpg jpeg gif webp heic heif avif bmp tif tiff svg svgz ico',
  video: 'mp4 m4v mov webm mkv avi mpg mpeg 3gp',
  audio: 'mp3 m4a aac wav aif aiff caf flac ogg oga opus',
  pdf: 'pdf',
  document: 'doc docx rtf odt pages',
  sheet: 'xls xlsx ods numbers csv tsv',
  slides: 'ppt pptx odp key',
  text: 'txt md markdown log text',
  code: 'json xml yaml yml toml js mjs ts css go py rb rs swift java kt c h cc cpp sh sql diff patch ini conf',
  web: 'html htm xhtml xht shtml webarchive mht mhtml',
  archive: 'zip gz tgz tar 7z rar bz2 xz zst',
  calendar: 'ics', contact: 'vcf', mail: 'eml msg',
};
const BY_EXT = Object.fromEntries(Object.entries(EXT).flatMap(([k, list]) => list.split(' ').map((e) => [e, k])));

// the extension of a file's name, lower-cased: '' without one ('.env' has none)
export function fileExt(name) {
  const n = String(name ?? '');
  const base = n.slice(Math.max(n.lastIndexOf('/'), n.lastIndexOf('\\')) + 1);
  const dot = base.lastIndexOf('.');
  return dot > 0 ? base.slice(dot + 1).toLowerCase() : '';
}

export function fileKind(name, mime) {
  const m = String(mime ?? '').split(';')[0].trim().toLowerCase();
  if (Object.hasOwn(MIME, m)) return MIME[m];
  const f = m.split('/')[0];
  if (m.includes('/') && Object.hasOwn(FAMILY, f)) return FAMILY[f];
  const e = fileExt(name);
  return Object.hasOwn(BY_EXT, e) ? BY_EXT[e] : 'other';
}
export const fileIcon = (kind) => (KINDS[kind] ?? KINDS.other)[0];
export const fileWord = (kind) => (KINDS[kind] ?? KINDS.other)[1];

export function sizeWords(n) {
  if (typeof n !== 'number' || !Number.isFinite(n) || n < 0) return '';
  if (n < 1024) return `${Math.floor(n)} B`;
  const kb = Math.round(n / 1024);
  if (kb < 1024) return `${kb} KB`;
  const mb = Math.round((n / 1048576) * 10);
  if (mb < 10240) return `${Math.floor(mb / 10)}.${mb % 10} MB`;
  const gb = Math.round((n / 1073741824) * 10);
  return `${Math.floor(gb / 10)}.${gb % 10} GB`;
}

const text = (v) => (v == null || typeof v === 'object' ? '' : String(v));
const num = (v) => (typeof v === 'number' && Number.isFinite(v) ? v : null);
const SMALL_PICTURE = 2 * 1024 * 1024; // a picture up to this size is its own thumbnail

// fileList(files): the `files` of a node as they are drawn — each with its
// kind, what its thumbnail is drawn from ('': its icon) and the words under
// its name (`facts`, an element each).
export function fileList(files) {
  return (Array.isArray(files) ? files : []).filter((f) => f && typeof f === 'object' && !Array.isArray(f)).map((f) => {
    const src = text(f.src), low = text(f.low), error = text(f.error), size = num(f.size);
    const name = text(f.name) || (src && !src.startsWith('data:') ? shareName(src) : 'File');
    const kind = fileKind(name, f.mime);
    const progress = num(f.progress) === null ? null : Math.min(1, Math.max(0, f.progress));
    const thumb = low || (kind === 'image' && !error && (size ?? 0) <= SMALL_PICTURE ? src : '');
    const facts = error ? [error] : progress !== null ? ['Uploading', `${Math.round(progress * 100)}%`] : [fileWord(kind), sizeWords(size)].filter(Boolean);
    return { id: text(f.id) || name, name, mime: text(f.mime), src, size, low, thumb, kind, progress: error ? null : progress, error, facts,
      there: !!src && !error && progress === null };
  });
}
// a file's name from its path, or from a `?path=` one's (TileResource.shareName)
function shareName(ref) {
  const [path, query = ''] = ref.split(/\?(.*)/s);
  const asked = query.split('&').find((kv) => kv.startsWith('path='));
  const raw = asked ? asked.slice(5).replaceAll('+', ' ') : path;
  let name = raw;
  try { name = decodeURIComponent(raw); } catch { /* as it is */ }
  return name.split('/').pop() || 'file';
}

export function playTime(s) {
  const t = typeof s === 'number' && Number.isFinite(s) && s > 0 ? Math.floor(s) : 0;
  const two = (x) => String(x).padStart(2, '0');
  const h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60;
  return h ? `${h}:${two(m)}:${two(t % 60)}` : `${m}:${two(t % 60)}`;
}

export const RATES = [1, 1.5, 2];
export const nextRate = (r) => RATES[(RATES.indexOf(r) + 1) % RATES.length];
export const rateWords = (r) => `${r}×`;

// ── a map's frame ───────────────────────────────────────────────────────────
// The world is a square of side 1 (Web Mercator, as every web map): x from
// the date line east, y from 85° north down.
const MAX_LAT = 85.05112878;
const unitX = (lon) => (lon + 180) / 360;
function unitY(lat) {
  const r = (Math.max(-MAX_LAT, Math.min(MAX_LAT, lat)) * Math.PI) / 180;
  return 0.5 - Math.log(Math.tan(Math.PI / 4 + r / 2)) / (2 * Math.PI);
}

// the places of `markers` that are on Earth
export const mapMarkers = (markers) => (Array.isArray(markers) ? markers : []).filter((m) => m && typeof m === 'object'
  && Number.isFinite(m.lat) && Number.isFinite(m.lon) && Math.abs(m.lat) <= 90 && Math.abs(m.lon) <= 180);

const PAD = 1.4; // the frame is this much wider and taller than the places
const NEAREST = 0.00004; // and never closer than about 1.6 km across the equator

export function mapFit(markers) {
  const at = mapMarkers(markers);
  if (!at.length) return null;
  // the shortest way round that holds them all: it begins after the widest gap
  const xs = at.map((m) => unitX(m.lon)).sort((a, b) => a - b);
  let from = xs[0], gap = xs[0] + 1 - xs[xs.length - 1];
  for (let i = 1; i < xs.length; i++) if (xs[i] - xs[i - 1] > gap) { gap = xs[i] - xs[i - 1]; from = xs[i]; }
  const ys = at.map((m) => unitY(m.lat));
  const top = Math.min(...ys), tall = Math.max(...ys) - top, wide = 1 - gap;
  const x = from + wide / 2;
  return { x: x >= 1 ? x - 1 : x, y: top + tall / 2, w: Math.min(1, Math.max(NEAREST, wide * PAD)), h: Math.min(1, Math.max(NEAREST, tall * PAD)) };
}

export function mapPlace(fit, m, W, H) {
  const scale = Math.min(W / fit.w, H / fit.h);
  let dx = unitX(m.lon) - fit.x;
  dx -= Math.round(dx); // the near side of the date line
  return { x: W / 2 + dx * scale, y: H / 2 + (unitY(m.lat) - fit.y) * scale };
}
