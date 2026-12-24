// model/file-tree.js — a conversation's files as the directories they are in:
// the rows of its Files, the web's panel and the app's screen alike. Pure.
//
//   fileTree(list, {shut, open}) → rows, top to bottom:
//     {dir: 'reports/2026/', name: 'reports/2026', depth, open, files: [path], bytes}
//     {file, name, depth}
//   A directory that holds one directory and nothing else is one row with it
//   ("reports/2026"). Directories come before files, each by name, numbers as
//   numbers. All are open until there are MANY files: then a directory of
//   more than FEW starts shut. shut, open: the directories the reader closed
//   and opened (Sets of `dir`), which count over that.
export const MANY = 100, FEW = 12;

const byName = (a, b) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' }) || (a < b ? -1 : a > b ? 1 : 0);

export function fileTree(list, { shut = new Set(), open = new Set() } = {}) {
  const root = { dirs: new Map(), files: [], all: [], bytes: 0 };
  for (const f of list || []) {
    const parts = String(f.path).split('/').filter(Boolean), name = parts.pop() || String(f.path);
    let at = root;
    for (const p of parts) {
      if (!at.dirs.has(p)) at.dirs.set(p, { dirs: new Map(), files: [], all: [], bytes: 0 });
      at = at.dirs.get(p);
      at.all.push(f.path);
      at.bytes += Number(f.bytes) || 0;
    }
    at.files.push({ file: f, name });
  }
  const rows = [], many = (list || []).length > MANY;
  const walk = (node, path, depth) => {
    for (const key of [...node.dirs.keys()].sort(byName)) {
      let d = node.dirs.get(key), name = key;
      while (!d.files.length && d.dirs.size === 1) { const [k, only] = [...d.dirs][0]; name += '/' + k; d = only; }
      const dir = `${path}${name}/`;
      const on = open.has(dir) || (!shut.has(dir) && !(many && d.all.length > FEW));
      rows.push({ dir, name, depth, open: on, files: d.all, bytes: d.bytes });
      if (on) walk(d, dir, depth + 1);
    }
    for (const x of node.files.sort((a, b) => byName(a.name, b.name))) rows.push({ ...x, depth });
  };
  walk(root, '', 0);
  return rows;
}

/** hasDirs(list): whether any file is in a directory: without one a tree and a list are the same. */
export const hasDirs = (list) => (list || []).some((f) => String(f.path).includes('/'));
/** toggled({shut, open}, row): the directory's row pressed: the two Sets as they are after it. */
export function toggled({ shut, open }, row) {
  const s = new Set(shut), o = new Set(open);
  if (row.open) { s.add(row.dir); o.delete(row.dir); } else { o.add(row.dir); s.delete(row.dir); }
  return { shut: s, open: o };
}
