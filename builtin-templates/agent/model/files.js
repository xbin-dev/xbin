// model/files.js — a conversation's files as a person looks at them on a
// phone: what kind each is, the filters and the search over them, the rows of
// the tree (model/file-tree.js) with a folder of pictures as one grid, who
// wrote a version, a path a new file may have, a table's text as a table, and
// what became of a file while somebody was editing it. Pure: no DOM, no calls.
//
//   kindOf(f)          picture | page | writing | table | document | code | sound | film | file
//   filtersOf(files)   [{value, label, icon, n}] — none while there is nothing to filter
//   filesRows(files, {q, filter, flat, folds, grids, narrow})
//                      {rows: [{dir…}|{file, name, depth, where?}], list} — a row {dir, …, grid: [file]} is a folder of
//                      pictures; list: the files in the order they are shown
//   whoWrote(source, me), versionWords(v)
//   pathProblem(path, files)   '' | why a new file can't be called that
//   tableOf(text, path)        {source (markdown), rows, cut} | null
//   openedFrom(base, now)      what to say when the file moved on under an edit
import { fileTree, hasDirs } from './file-tree.js';

const EXT = {
  writing: /\.(md|markdown|txt|text|rst|org|log)$/i,
  table: /\.(csv|tsv)$/i,
  document: /\.(pdf|docx?|docm|odt|rtf|pptx?|pptm|key|pages|xlsx?|xlsm|ods|numbers|epub|eml|ics|vcf)$/i,
  code: /\.(js|mjs|cjs|ts|tsx|jsx|py|go|rs|rb|java|kt|swift|c|h|cc|cpp|hpp|cs|php|css|scss|sh|bash|zsh|json|jsonl|jsonc|ya?ml|toml|ini|sql|xml|svg|patch|diff|dockerfile|mod|sum|lua|r|pl|tf)$/i,
  picture: /\.(png|jpe?g|gif|webp|heic|heif|bmp|tiff?)$/i,
  sound: /\.(mp3|m4a|aac|wav|ogg|oga|flac|opus)$/i,
  film: /\.(mp4|mov|m4v|webm|mkv|avi)$/i,
  page: /\.html?$/i,
};
const MIME = [[/^image\/svg/, 'code'], [/^image\//, 'picture'], [/^audio\//, 'sound'], [/^video\//, 'film'], [/^text\/html/, 'page'],
  [/^text\/(csv|tab-separated)/, 'table'], [/^application\/(pdf|msword|rtf|epub|vnd\.(openxml|ms-|oasis))/, 'document'], [/^text\/markdown/, 'writing']];

/** kindOf(f): what a file is, by its type, else its name. */
export function kindOf(f) {
  const mime = String((f && f.mime) || ''), path = String((f && f.path) || '');
  for (const [re, kind] of MIME) if (re.test(mime)) return kind;
  for (const kind of ['page', 'writing', 'table', 'document', 'code', 'picture', 'sound', 'film']) if (EXT[kind].test(path)) return kind;
  return f && f.binary ? 'file' : 'writing';
}
export const KIND_ICON = { picture: 'photo', page: 'globe', writing: 'doc', table: 'grid', document: 'doc', code: 'code', sound: 'sound', film: 'video', file: 'file' };

/**
 * indentOf(text, path): what the Tab key puts into a file: what its own lines
 * are indented by, else what files of that name are.
 */
export function indentOf(text, path = '') {
  let least = 0;
  for (const m of String(text || '').slice(0, 20000).matchAll(/^([ \t]+)\S/gm)) {
    if (m[1][0] === '\t') return '\t';
    if (m[1].length > 1 && (!least || m[1].length < least)) least = m[1].length;
  }
  if (least) return ' '.repeat(Math.min(least, 8));
  if (/\.(go|tsv)$|(^|\/)makefile$/i.test(path)) return '\t';
  return ' '.repeat(/\.(py|rs|java|kt|swift|c|h|cc|cpp|hpp|cs|php)$/i.test(path) ? 4 : 2);
}
/** codeKeys(kind, indent): the keys over the keyboard while code is written: [label, spoken, text, after]. */
export const codeKeys = (kind, indent) => [['Tab', 'Tab', indent],
  ...(kind === 'page' ? [['<', 'A tag', '<', '>'], ['/', 'Slash', '/']] : [['(', 'Brackets', '(', ')'], ['[', 'Square brackets', '[', ']']]),
  ['{', 'Braces', '{', '}'], ['"', 'Quotes', '"', '"'], ['=', 'Equals', '='], [';', 'Semicolon', ';']];

/** isPage(path), isText(f): a page to render; words the tile can show and write itself (the rest is the app's viewer's). */
export const isPage = (path) => EXT.page.test(String(path || ''));
export const isText = (f) => !!f && !f.binary;

const FILTERS = [['pictures', 'Pictures', 'photo', ['picture']], ['documents', 'Documents', 'doc', ['page', 'writing', 'table', 'document']],
  ['code', 'Code', 'code', ['code']], ['media', 'Sound and film', 'play', ['sound', 'film']], ['other', 'Other', 'file', ['file']]];
const groupOf = (f) => { const k = kindOf(f); return FILTERS.find(([, , , kinds]) => kinds.includes(k))[0]; };
/** How many files it takes before filters are worth a line. */
export const FILTER_FROM = 8;

/** filtersOf(files): the kinds there are, once there are two of them and enough files to lose one among. */
export function filtersOf(files) {
  const list = files || [];
  if (list.length < FILTER_FROM) return [];
  const n = new Map();
  for (const f of list) { const g = groupOf(f); n.set(g, (n.get(g) || 0) + 1); }
  if (n.size < 2) return [];
  return FILTERS.filter(([id]) => n.has(id)).map(([value, label, icon]) => ({ value, label, icon, n: n.get(value) }));
}

const baseOf = (p) => String(p).split('/').pop();
/** hits(files, q): the files whose path has every word of q; those whose own name has them first. */
export function hits(files, q) {
  const words = String(q || '').toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return files || [];
  const has = (s) => words.every((w) => s.includes(w));
  const all = (files || []).filter((f) => has(String(f.path).toLowerCase()));
  const own = (f) => (has(baseOf(f.path).toLowerCase()) ? 0 : 1);
  return all.map((f, i) => [f, i]).sort(([a, i], [b, j]) => own(a) - own(b) || i - j).map(([f]) => f);
}

/** A folder of at least this many pictures and nothing else is a grid. */
export const GRID_FROM = 3;

/**
 * filesRows(files, {q, filter, flat, folds, grids}): what the screen shows,
 * top to bottom. A search, a filter or `flat` is one list, newest first when
 * filtered or searched for; else the tree, where an open folder of pictures
 * alone is one row with them (`grids`).
 */
export function filesRows(files, { q = '', filter = '', flat = false, folds = {}, grids = false } = {}) {
  let list = files || [];
  if (filter) list = list.filter((f) => groupOf(f) === filter);
  const one = !!q || !!filter || flat || !hasDirs(list);
  if (q) list = hits(list, q);
  else if (filter) list = [...list].sort((a, b) => (b.updated || 0) - (a.updated || 0) || String(a.path).localeCompare(String(b.path)));
  if (one) {
    const dirs = hasDirs(list);
    return { list, rows: list.map((file) => ({ file, name: baseOf(file.path), depth: 0, where: dirs ? String(file.path).slice(0, -baseOf(file.path).length).replace(/\/$/, '') : '' })) };
  }
  const by = new Map(list.map((f) => [f.path, f])), rows = [], shown = [];
  let inside = ''; // a folder drawn as a grid: its files are its own row's
  for (const r of fileTree(list, folds)) {
    if (inside && (r.dir || r.file.path).startsWith(inside)) { shown.push(r.file); continue; }
    inside = '';
    if (!r.dir) { rows.push(r); shown.push(r.file); continue; }
    const held = r.files.map((p) => by.get(p));
    const flatDir = held.every((f) => !String(f.path).slice(r.dir.length).includes('/'));
    if (grids && r.open && flatDir && held.length >= GRID_FROM && held.every((f) => kindOf(f) === 'picture')) {
      inside = r.dir;
      const grid = [...held].sort((a, b) => baseOf(a.path).localeCompare(baseOf(b.path), undefined, { numeric: true, sensitivity: 'base' }));
      rows.push({ ...r, grid });
    } else rows.push(r);
  }
  return { list: shown.length === list.length ? shown : list, rows };
}

/** counted(n, one, many): "1 file", "12 files". */
export const counted = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

// --- versions -----------------------------------------------------------------------

/** whoWrote(source, me): who a version is from, in a few words ('' not recorded). */
export function whoWrote(source, me = '') {
  const s = source && typeof source === 'object' ? source : null;
  if (!s) return '';
  switch (s.kind) {
    case 'person': return s.by && s.by === me ? 'You' : s.by || 'A person';
    case 'tool': return s.run ? `Subagent ${s.run}` : 'The agent';
    case 'sandbox': return `From the sandbox ${s.box || ''}`.trim();
    case 'browser': return 'A screenshot';
    case 'upload': return 'Added by hand';
    case 'parent': return 'Given by its parent';
  }
  return '';
}

// --- a new file's path ---------------------------------------------------------------

const PATH = /^[A-Za-z0-9._][A-Za-z0-9._/-]{0,127}$/; // (the backend's: _backend/files_store.go replPathRE)
/** cleanPath(p): the path as the backend reads it. */
export const cleanPath = (p) => String(p || '').trim().replace(/^\.\//, '');
/** pathProblem(path, files): why a new file can't be called that ('' it can, or nothing is typed yet). */
export function pathProblem(path, files = []) {
  const p = cleanPath(path);
  if (!p) return '';
  if (p.length > 128) return 'At most 128 characters';
  if (!PATH.test(p) || p.split('/').some((x) => !x || x === '.' || x === '..')) return 'Letters, digits, . _ - and / only';
  if ((files || []).some((f) => f.path === p)) return 'There is one already';
  return '';
}

// --- a table ---------------------------------------------------------------------------

/** How many rows of a table are drawn. */
export const TABLE_ROWS = 200;
const TABLE_COLS = 24;
// cells(line-wise text, sep): rows of cells; quotes hold separators, line breaks and doubled quotes
function cells(text, sep, max) {
  const rows = [];
  let row = [], cell = '', quoted = false, i = 0, all = 0;
  const end = () => { row.push(cell); cell = ''; if (row.length > 1 || row[0] !== '') { all++; if (rows.length < max) rows.push(row); } row = []; };
  for (; i < text.length; i++) {
    const c = text[i];
    if (quoted) { if (c === '"') { if (text[i + 1] === '"') { cell += '"'; i++; } else quoted = false; } else cell += c; } else if (c === '"' && cell === '') quoted = true;
    else if (c === sep) { row.push(cell); cell = ''; } else if (c === '\n') end();
    else if (c !== '\r') cell += c;
  }
  if (cell !== '' || row.length) end();
  return { rows, all };
}
const cellText = (s) => String(s).replace(/\s+/g, ' ').trim().replace(/([\\`*_[\]<>|~#])/g, '\\$1') || ' ';

/** tableOf(text, path): a CSV or TSV as a markdown table: {source, rows (all but the head), cut} — null when it isn't one. */
export function tableOf(text, path = '') {
  const s = String(text ?? '');
  const sep = /\.tsv$/i.test(path) ? '\t' : (s.split('\n', 1)[0].match(/;/g) || []).length > (s.split('\n', 1)[0].match(/,/g) || []).length ? ';' : ',';
  const { rows, all } = cells(s, sep, TABLE_ROWS + 1);
  if (rows.length < 2 || rows[0].length < 2) return null;
  const n = Math.min(TABLE_COLS, Math.max(...rows.map((r) => r.length)));
  const numeric = Array.from({ length: n }, (_, c) => rows.slice(1).every((r) => !(r[c] || '').trim() || /^[\s€$£+-]*[\d.,\s]+%?$/.test(r[c])));
  const line = (r) => `| ${Array.from({ length: n }, (_, c) => cellText(r[c] ?? '')).join(' | ')} |`;
  const source = [line(rows[0]), `|${numeric.map((x) => (x ? ' ---: ' : ' --- ')).join('|')}|`, ...rows.slice(1).map(line)].join('\n');
  return { source, rows: all - 1, cut: all > rows.length };
}

// --- a change that came meanwhile -----------------------------------------------------------

// The tools of the agent's own that write a session file (a coding agent's write in its sandbox, not here).
const WRITES = /^(file_write|file_edit|sandbox_download|browser_check|js_run|js_eval|render_html|file_copy)$/;
/** writesSeen(view): a number that grows when the agent may have written a file: read the list again then. */
export function writesSeen(view) {
  let n = 0;
  for (const m of (view && view.messages) || []) if (m.role === 'tool' && WRITES.test(m.name || '') && m.content && m.content !== '(running…)') n = Math.max(n, Number(m.id) || 0);
  return n;
}
/**
 * meanwhile(draft, latest): what to tell somebody who is editing: null, or
 * {version, gone}. draft: {base: the version it began from}; latest: the
 * file's row now (null: it was deleted).
 */
export function meanwhile(draft, latest) {
  if (!draft || !(draft.base > 0)) return null;
  if (!latest) return { version: 0, gone: true };
  return latest.version > draft.base ? { version: latest.version, gone: false } : null;
}
