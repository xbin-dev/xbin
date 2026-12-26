// model/project-change.js — what a task changed, for the app's view: its
// files with their counts, and one file's patch cut into hunks a phone can
// show. From GET /runs/{id}/task/changes (API-projects.md §A task's change),
// read when a screen asks for it; a file's patch when its page is opened. No
// lit, no DOM: hack/agent-template-project-change.test.mjs.
//
//   const c = taskChange(app);          // one per app, made on first use
//   c.ensure(run) → {files, repos, count, add, del, loading, err, asleep, supported}
//   c.load(run, {start})                read again; start: a sandbox that sleeps is woken
//   c.patch(run, file) → {hunks, loading, err, cut, binary}
//   hunksOf(patch) → [{at, to, where, patch, add, del}]
import { projCall, qs } from './project-api.js';
import { homeOf } from './homes.js';

/** hunksOf(patch): a unified diff's hunks — where each starts, in what (the @@ line's words), and its lines alone (what git says of the file is on the screen already). */
export function hunksOf(patch) {
  const out = [];
  let cur = null;
  for (const l of String(patch || '').replace(/\n$/, '').split('\n')) {
    const m = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$/.exec(l);
    if (m) {
      cur = { from: +m[1], at: +m[3], lines: [], where: m[5].trim().slice(0, 120), add: 0, del: 0 };
      out.push(cur);
      continue;
    }
    if (!cur || l.startsWith('\\')) continue; // the file's head; "\ No newline at end of file"
    cur.lines.push(l);
    if (l[0] === '+') cur.add++; else if (l[0] === '-') cur.del++;
  }
  return out.map(({ lines, ...h }) => ({ ...h, patch: lines.join('\n') }));
}

/** nameParts(path): a path as a row says it — the name, and the directory it is in. */
export function nameParts(path) {
  const p = String(path || ''), i = p.lastIndexOf('/');
  return { name: p.slice(i + 1), dir: i < 0 ? '' : p.slice(0, i) };
}

// flat: every repo's files in one list, each with its key and repo
function flat(repos) {
  return (repos || []).flatMap((r) => (r.files || []).map((f) => ({ ...f, slug: r.slug, repo: r.repo, key: `${r.slug}:${f.path}` })));
}

class Change {
  constructor(app) { this.app = app; this.items = new Map(); }
  changed() { this.app.emit('projects'); }
  item(run) {
    let it = this.items.get(+run);
    if (!it) { it = { files: [], repos: [], count: 0, add: 0, del: 0, loaded: false, loading: false, err: '', asleep: false, cleaned: false, supported: true, patches: new Map(), at: 0 }; this.items.set(+run, it); }
    return it;
  }

  /** ensure(run, at): read the first time, and again once the task moved (at: its updatedMs). */
  ensure(run, at = 0) {
    const it = this.item(run);
    if (it.supported && !it.loading && (!it.loaded || (at > it.at && !it.err && !it.asleep && !it.cleaned))) { it.at = Math.max(at, it.at); this.load(run); }
    return it;
  }

  async load(run, { start = false } = {}) {
    const it = this.item(run);
    if (it.loading) return it;
    it.loading = true; it.err = '';
    this.changed();
    try {
      const d = await projCall(homeOf(run), `/runs/${run}/task/changes${qs({ start })}`);
      const files = flat(d && d.repos);
      const same = new Map(it.files.map((f) => [f.key, `${f.add}:${f.del}:${f.status}`]));
      for (const f of files) if (same.get(f.key) !== `${f.add}:${f.del}:${f.status}`) it.patches.delete(f.key); // what moved is read again
      Object.assign(it, { files, repos: (d && d.repos) || [], count: (d && d.count) || files.length, add: (d && d.add) || 0, del: (d && d.del) || 0, asleep: false, cleaned: false });
    } catch (e) {
      if (e.status === 404 && !(e.data && typeof e.data === 'object')) it.supported = false; // a backend from before it
      else if (e.refusal === 'asleep') it.asleep = true;
      else if (e.refusal === 'cleaned') it.cleaned = true;
      else it.err = e.message;
    }
    it.loading = false; it.loaded = true;
    this.changed();
    return it;
  }

  /** patch(run, file): the file's hunks, read when its page is first shown. */
  patch(run, file) {
    const it = this.item(run);
    let p = it.patches.get(file.key);
    if (p) return p;
    p = { hunks: [], loading: true, err: '', cut: false, binary: !!file.binary };
    it.patches.set(file.key, p);
    if (p.binary) { p.loading = false; return p; }
    projCall(homeOf(run), `/runs/${run}/task/changes/${encodeURIComponent(file.slug)}${qs({ path: file.path, from: file.from })}`).then((d) => {
      Object.assign(p, { hunks: hunksOf(d && d.patch), cut: !!(d && d.truncated), binary: !!(d && d.binary) });
    }, (e) => { p.err = e.message; }).finally(() => { p.loading = false; this.changed(); });
    return p;
  }
  /** retry(run, file): the file read again. */
  retry(run, file) { this.item(run).patches.delete(file.key); this.changed(); }
}

/** taskChange(app): the app's store of what tasks changed, made on first use. */
export function taskChange(app) {
  if (!app.projChange) app.projChange = new Change(app);
  return app.projChange;
}
