// model/file-views.js — how a session file is looked at in the page
// (file-view.js), by its type, else its name. Pure.
//
//   viewOf(f)    sheet    a workbook or a table: a grid              (GET /sheet)
//                pages    a PDF: its pages as pictures               (GET /pages, /page)
//                drawn    a Word document, a PowerPoint deck: a page (GET /drawn)
//                picture | sound | film   what a browser shows itself (/raw)
//                prose    Markdown, as it reads
//                words    a text too large to be edited here
//                ''       nothing: its type and size
//   scaled(f)    a picture the backend makes previews of (/thumb)
//   both(f)      a text that has a view as well: the reader goes from one to
//                the other; first: which of them it opens as
const EXT = {
  sheet: /\.(xlsx|xlsm|xltx|xltm)$/i,
  table: /\.(csv|tsv)$/i,
  pages: /\.pdf$/i,
  drawn: /\.(docx|docm|dotx|pptx|pptm|potx)$/i,
  picture: /\.(png|jpe?g|gif|webp|svg|bmp|avif|ico|heic|heif|tiff?)$/i,
  sound: /\.(mp3|m4a|aac|wav|ogg|oga|flac|opus)$/i,
  film: /\.(mp4|mov|m4v|webm|ogv)$/i,
  prose: /\.(md|markdown)$/i,
};
const MIME = [
  [/^application\/vnd\.openxmlformats-officedocument\.spreadsheetml\.(sheet|template)$|^application\/vnd\.ms-excel\.(sheet|template)\.macroenabled/, 'sheet'],
  [/^(text\/(csv|tab-separated-values)|application\/csv)$/, 'table'],
  [/^application\/pdf$/, 'pages'],
  [/^application\/vnd\.openxmlformats-officedocument\.(wordprocessingml\.(document|template)|presentationml\.(presentation|template))$|^application\/vnd\.ms-(word|powerpoint)\.\w+\.macroenabled/, 'drawn'],
  [/^image\//, 'picture'], [/^audio\//, 'sound'], [/^video\//, 'film'],
];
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
  if (k === 'table') return 'sheet';
  if (!f.binary) return k === 'prose' || (k === 'picture' && svg(f)) ? k : '';
  if (k === 'prose' || !k) return TEXT.test(mime) && (Number(f.bytes) || 0) <= WORDS_MAX ? 'words' : '';
  return k;
}

const svg = (f) => /^image\/svg/i.test(f.mime || '') || /\.svg$/i.test(f.path || '');
/** scaled(f): the backend makes a preview of it at any width. */
export const scaled = (f) => !!f && !!f.binary && /^image\/(png|jpeg|gif|webp)$/.test(f.mime || '');
/** both(f): '' or how a text that has a view opens: 'view' (a table, a drawing), 'text' (prose, which is mostly here to be written). */
export const both = (f) => (!f || f.binary || !viewOf(f) ? '' : viewOf(f) === 'prose' ? 'text' : 'view');
/** pictureType(f): the type its bytes are drawn as (a text's own route says text). */
export const pictureType = (f) => (svg(f) ? 'image/svg+xml' : /^image\//.test(f.mime || '') ? f.mime : { bmp: 'image/bmp', avif: 'image/avif', ico: 'image/x-icon', heic: 'image/heic', heif: 'image/heif', tif: 'image/tiff', tiff: 'image/tiff' }[String(f.path).split('.').pop().toLowerCase()] || 'application/octet-stream');
/** said(e): why it isn't shown, as a line of its own. */
export const said = (e) => { const s = String((e && e.message) || e); return s.charAt(0).toUpperCase() + s.slice(1); };
/** fileIcon(f): its icon in the list. */
export const fileIcon = (f) => ({ sheet: 'grid', pages: 'doc', drawn: /\.(pptx|pptm|potx)$/i.test(f.path) || /presentationml|powerpoint/.test(f.mime || '') ? 'chart' : 'doc', picture: 'photo', sound: 'play', film: 'play' })[viewOf(f)] || '';
