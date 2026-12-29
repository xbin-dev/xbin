// model/file-views.js — how a session file is looked at in the page
// (file-view.js), by its type, else its name. Pure.
//
//   viewOf(f)    sheet    a workbook or a table: a grid              (GET /sheet)
//                pages    a PDF, a scan: its pages as pictures       (GET /pages, /page)
//                drawn    a Word document, a PowerPoint deck: a page (GET /drawn)
//                picture | sound | film   what a browser shows itself (/raw)
//                prose    Markdown, as it reads
//                words    a text too large to be edited here
//                ''       nothing: its type and size
//   scaled(f)    a picture the backend makes previews of (/thumb)
//   scan(f)      a TIFF: it has pages, but not every kind of it is read there
//   both(f)      a text that has a view as well: the reader goes from one to
//                the other; first: which of them it opens as
//   said(e), lasts(e), gone(e), pause(n)   why one isn't shown, whether asking
//                again can change that, and when
const EXT = {
  sheet: /\.(xlsx|xlsm|xltx|xltm)$/i,
  table: /\.(csv|tsv)$/i,
  pages: /\.(pdf|tiff?)$/i,
  drawn: /\.(docx|docm|dotx|dotm|pptx|pptm|potx|potm|ppsx|ppsm)$/i,
  picture: /\.(png|jpe?g|gif|webp|svg|bmp|avif|ico|heic|heif)$/i,
  sound: /\.(mp3|m4a|aac|wav|ogg|oga|flac|opus)$/i,
  film: /\.(mp4|mov|m4v|webm|ogv)$/i,
  prose: /\.(md|markdown)$/i,
};
const MIME = [
  [/^application\/vnd\.openxmlformats-officedocument\.spreadsheetml\.(sheet|template)$|^application\/vnd\.ms-excel\.(sheet|template)\.macroenabled/, 'sheet'],
  [/^(text\/(csv|tab-separated-values)|application\/csv)$/, 'table'],
  [/^(application\/pdf|image\/tiff)$/, 'pages'],
  [/^application\/vnd\.openxmlformats-officedocument\.(wordprocessingml\.(document|template)|presentationml\.(presentation|template|slideshow))$|^application\/vnd\.ms-(word|powerpoint)\.\w+\.macroenabled/, 'drawn'],
  [/^image\//, 'picture'], [/^audio\//, 'sound'], [/^video\//, 'film'],
];
// Office's formats before 2007: nothing reads them, and the backend, asked for one, says what it is. (A text by such a name is one: a .pot of words to translate, a .dot with a graph.)
const OLDER = [[/\.xl[st]$/i, /^application\/vnd\.ms-excel$/, 'sheet'], [/\.(do[ct]|pp[ts]|pot)$/i, /^application\/(msword|vnd\.ms-powerpoint)$/, 'drawn']];
const TEXT = /^text\/|^application\/(json|xml|javascript|x-javascript|ecmascript|x-ndjson|yaml|x-yaml|toml|sql)$|\+(json|xml)$/;
const WORDS_MAX = 2 << 20; // (what GET /file answers with its content: _backend/files_store.go renderable)

/** viewOf(f): the view a session file has. */
export function viewOf(f) {
  if (!f) return '';
  const mime = String(f.mime || '').toLowerCase(), path = String(f.path || '');
  let k = '';
  for (const [re, kind] of MIME) if (re.test(mime)) { k = kind; break; }
  // (a type that says little: the name says more)
  if (!k) for (const kind of Object.keys(EXT)) if (EXT[kind].test(path)) { k = kind; break; }
  if (!k && !TEXT.test(mime)) for (const [name, type, kind] of OLDER) if (name.test(path) || type.test(mime)) { k = kind; break; }
  if (k === 'table') return 'sheet';
  if (!f.binary) return k === 'prose' || (k === 'picture' && svg(f)) ? k : '';
  if (k === 'prose' || !k) return TEXT.test(mime) && (Number(f.bytes) || 0) <= WORDS_MAX ? 'words' : '';
  return k;
}

const svg = (f) => /^image\/svg/i.test(f.mime || '') || /\.svg$/i.test(f.path || '');
/** scaled(f): the backend makes a preview of it at any width. */
export const scaled = (f) => !!f && !!f.binary && /^image\/(png|jpeg|gif|webp)$/.test(f.mime || '');
/** scan(f): pages only Safari shows by itself: the backend makes pictures of them that every browser does. */
export const scan = (f) => !!f && !!f.binary && (/^image\/tiff$/i.test(f.mime || '') || /\.tiff?$/i.test(f.path || ''));
/** both(f): '' or how a text that has a view opens: 'view' (a table, a drawing), 'text' (prose, which is mostly here to be written). */
export const both = (f) => (!f || f.binary || !viewOf(f) ? '' : viewOf(f) === 'prose' ? 'text' : 'view');
/**
 * pale(px, w): is a picture (its pixels, RGBA, w to a row) seen far better on a dark sheet than on white paper? What is seen
 * is where two pixels beside each other differ, once they lie on it. A white logo without a ground of its own has next to
 * nothing of that on paper, whatever the colour of a mark in it; the letters in a white window have it on both.
 */
export function pale(px, w) {
  const n = px.length / 4;
  let clear = false;
  const seen = (sheet) => {
    const l = new Float32Array(n);
    let sum = 0;
    for (let i = 0; i < n; i++) {
      const [r, g, b, a] = [px[4 * i], px[4 * i + 1], px[4 * i + 2], px[4 * i + 3] / 255];
      if (a < 0.98) clear = true;
      l[i] = (0.2126 * r + 0.7152 * g + 0.0722 * b) * a + sheet * (1 - a);
      if (i % w) sum += Math.abs(l[i] - l[i - 1]);
      if (i >= w) sum += Math.abs(l[i] - l[i - w]);
    }
    return sum;
  };
  return seen(33) > 2.5 * seen(255) && clear; // (33: index.html .fvnight)
}
/** pictureType(f): the type its bytes are drawn as (a text's own route says text). */
export const pictureType = (f) => (svg(f) ? 'image/svg+xml' : /^image\//.test(f.mime || '') ? f.mime : { bmp: 'image/bmp', avif: 'image/avif', ico: 'image/x-icon', heic: 'image/heic', heif: 'image/heif' }[String(f.path).split('.').pop().toLowerCase()] || 'application/octet-stream');
/** gone(e): this version of the file isn't kept any more: there is a later one. */
export const gone = (e) => !!e && e.status === 410;
/** lasts(e): asking again gives the same answer. (Not so where there was no connection, the backend is only starting, or it took too long.) */
export const lasts = (e) => { const s = (e && e.status) || 0; return s >= 400 && s < 500 && s !== 408 && s !== 425 && s !== 429; };
/** pause(n): ms until what didn't come n times is asked for once more by itself: later each time. */
export const pause = (n) => Math.min(10000, 1500 * 2 ** (n - 1));
/** said(e): why it isn't shown, as a line of its own. (To try again is what the button beside it says.) */
export const said = (e) => {
  const s = String((e && e.message) || e).replace(/: try again$/, '');
  if (gone(e)) return 'This version isn’t kept any more';
  if (/^(failed to fetch|load failed|networkerror)/i.test(s)) return 'No connection'; // (each browser's own words for it)
  if (/^(error|HTTP) 5\d\d$/.test(s)) return 'No answer'; // (somebody on the way there said it, in no words)
  return s.charAt(0).toUpperCase() + s.slice(1);
};
/** fileIcon(f): its icon in the list. */
export const fileIcon = (f) => ({ sheet: 'grid', pages: scan(f) ? 'photo' : 'doc', drawn: /\.(pp[ts]x|pp[ts]m|pot[xm])$/i.test(f.path) || /presentationml|powerpoint/.test(f.mime || '') ? 'chart' : 'doc', picture: 'photo', sound: 'play', film: 'play' })[viewOf(f)] || '';
