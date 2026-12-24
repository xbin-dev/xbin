// file-tree — a conversation's files as the tree of their directories (D414):
// `row` rev 4's `level` and `open`, a directory's own actions. The script
// closes a directory.
import { html, render, repeat } from '/vendor/xb-native.js';

const st = { shut: new Set() };
const rows = [
  { dir: 'reports', files: 3, level: 0 },
  { dir: 'reports/2026', name: '2026', files: 2, level: 1 },
  { name: 'q3.html', path: 'reports/2026/q3.html', in: 'reports/2026', level: 2, icon: 'globe', size: '18 KB' },
  { name: 'q3.xlsx', path: 'reports/2026/q3.xlsx', in: 'reports/2026', level: 2, icon: 'file', size: '41 KB' },
  { name: 'index.md', path: 'reports/index.md', in: 'reports', level: 1, icon: 'doc', size: '2 KB' },
  { name: 'notes.md', path: 'notes.md', in: '', level: 0, icon: 'doc', size: '640 B' },
];
const fold = (d) => () => { if (st.shut.has(d)) st.shut.delete(d); else st.shut.add(d); paint(); };
const shows = (r) => ![...st.shut].some((d) => (r.dir ? r.dir !== d && r.dir.startsWith(d + '/') : r.path.startsWith(d + '/')));

const paint = () => render(html`<screen title="Files" subtitle="Plan the quarter" style="list">
  <section>${repeat(rows.filter(shows), (r) => r.dir || r.path, (r) => (r.dir ? html`<row title=${r.name || r.dir} icon="folder" level=${r.level} open=${!st.shut.has(r.dir)}
      detail=${st.shut.has(r.dir) ? `${r.files} files` : null} @tap=${fold(r.dir)}><actions><button icon="share">Share as zip</button><button icon="trash" role="destructive">Delete</button></actions></row>`
    : html`<row title=${r.name} icon=${r.icon} level=${r.level} detail=${r.size} nav @tap=${() => {}}/>`))}</section>
</screen>`);
paint();
