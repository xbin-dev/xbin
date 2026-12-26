// native/project-change.js — what a task changed, on a phone: the
// 'project-change' {pid, n, file} screen. Its files as a list, each with what
// it gained and lost; a tap opens one as a page, a swipe goes to the next. A
// page is the file's hunks: where each stands, its lines with their numbers,
// long ones wrapped (or scrolled sideways, as one likes). The state is
// model/project-change.js; the files alone, for a task's own screen: filesTpl.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx } from './ui.js';
import { rev } from './caps.js';
import { taskChange, nameParts } from '../model/project-change.js';
import { changeWords, countsOf, hostName, openPull, taskActs } from '../model/project-rows.js';
import { can } from '../model/projects.js';
import { openUrl } from './projects.js';
import { openChange, taskIn, actBtn, writeSheet, loadingRows } from './project-acts.js';

ext.register({ screen: (s) => (s.kind === 'project-change' ? changeTpl(s) : null) });

const KIND = { added: ['plus', 'ok', 'new'], deleted: ['minus', 'danger', 'deleted'], renamed: ['arrow-right', 'accent', 'renamed'], modified: ['pencil', 'muted', ''] };

/** fileRow(pid, n, f): a changed file, a tap opening its page. */
const fileRow = (f, open) => {
  const { name, dir } = nameParts(f.path), [icon, tone, word] = KIND[f.status] || KIND.modified;
  return html`<row title=${name} titleLines="1" mono="title" subtitle=${[word, dir].filter(Boolean).join(', ') || nothing} subtitleLines="1" icon=${icon} tone=${tone} detail=${f.binary ? 'binary' : countsOf(f)} detailPlace="title" nav @tap=${open}/>`;
};

/** changeState(it, run): why there are no files to show — a notice, a button or grey shapes; null when there are. */
function whyNone(it, run, t, host) {
  if (it.files.length) return null;
  if (!it.loaded || (it.loading && !it.asleep)) return html`<skeleton kind="row"/><skeleton kind="row"/>`;
  const pull = openPull(t) || (t.prs || [])[0];
  const there = pull && /^https:/.test(pull.url || '') ? html`<row title=${`The change on ${host}`} icon="external" @tap=${() => openUrl(`${pull.url}/files`)}/>` : nothing;
  if (it.asleep) return html`<button icon="eye" ?busy=${it.loading} @tap=${() => taskChange(ctx.app).load(run, { start: true })}>Show the change</button>`;
  if (it.err) return html`<notice tone="danger" text=${it.err}><button @tap=${() => taskChange(ctx.app).load(run)}>Try again</button></notice>${there}`;
  if (!it.supported || it.cleaned) return there === nothing ? html`<text tone="muted">Its workspace is cleaned up</text>` : there;
  return html`<text tone="muted">Nothing changed yet</text>`;
}

/** filesTpl(pid, t, most): the files of a task's change as rows, at most `most`; the rest behind one. */
export function filesTpl(pid, t, host, most = 6) {
  if (!t.run) return nothing;
  const it = taskChange(ctx.app).ensure(t.run, t.updatedMs);
  const none = whyNone(it, t.run, t, host);
  if (none) return none;
  const some = it.files.length > most + 1 ? it.files.slice(0, most) : it.files;
  return html`${repeat(some, (f) => f.key, (f) => fileRow(f, () => openChange(pid, t.n, f.key)))}
    ${some.length < it.count ? html`<row title=${`${it.count - some.length} more files`} icon="ellipsis" nav @tap=${() => openChange(pid, t.n)}/>` : nothing}`;
}
/** changeHead(t): "+143 −38 in 6 files", from what was read, else what the task says. */
export function changeHead(t) {
  const it = t.run ? taskChange(ctx.app).item(t.run) : { files: [] };
  return changeWords(it.files.length ? { files: it.count, add: it.add, del: it.del } : t.change);
}

let wrap = true; // how long lines are shown: the person's pick while the view runs

function changeTpl(s) {
  const app = ctx.app, pv = app.projects.ensure(s.pid), t = taskIn(s.pid, s.n);
  if (!t || !pv) return html`<screen title="Change" style="list">${loadingRows(6)}</screen>`;
  const it = taskChange(app).ensure(t.run, t.updatedMs), host = hostName(pv);
  const at = s.file ? it.files.findIndex((f) => f.key === s.file) : -1;
  if (at < 0) {
    return html`<screen title="Change" subtitle=${changeHead(t) || t.title} style="list" refreshable @refresh=${() => taskChange(app).load(t.run)}>
      ${actsBar(pv, t)}
      ${it.repos.length > 1 ? html`<list style="plain">${repeat(it.repos, (r) => r.slug, (r) => html`<section title=${r.repo}>${repeat(it.files.filter((f) => f.slug === r.slug), (f) => f.key, (f) => fileRow(f, () => { s.file = f.key; ctx.paint(); }))}</section>`)}</list>`
        : html`<list style="plain"><section>${whyNone(it, t.run, t, host) || repeat(it.files, (f) => f.key, (f) => fileRow(f, () => { s.file = f.key; ctx.paint(); }))}</section></list>`}
      ${writeSheet()}
    </screen>`;
  }
  const f = it.files[at], { name, dir } = nameParts(f.path);
  const turn = (d) => () => { const to = it.files[at + d]; if (to) { s.file = to.key; ctx.paint(); } };
  const pages = rev('pager');
  return html`<screen title=${name} subtitle=${dir || nothing} style="scroll">
    <toolbar>
      <menu icon="ellipsis" label="More">
        <button icon=${wrap ? 'arrow-right' : 'undo'} @tap=${() => { wrap = !wrap; ctx.paint(); }}>${wrap ? 'Scroll long lines' : 'Wrap long lines'}</button>
        <button icon="copy" copy=${f.path}>Copy the path</button>
        ${pullUrl(t) ? html`<button icon="external" @tap=${() => openUrl(`${pullUrl(t)}/files`)}>${`Open on ${host}`}</button>` : nothing}
      </menu>
    </toolbar>
    <toolbar place="bottom">
      <button icon="list" @tap=${() => { s.file = ''; ctx.paint(); }}>All files</button>
      <button icon="back" ?disabled=${at === 0} shortcut="k" @tap=${turn(-1)}>The file before</button>
      ${rev('toolbar', 3) ? html`<text>${`${at + 1} of ${it.files.length}`}</text>` : nothing}
      <button icon="forward" ?disabled=${at === it.files.length - 1} shortcut="j" @tap=${turn(1)}>The next file</button>
    </toolbar>
    ${pages ? html`<pager selected=${f.key} dots=${false} @change=${(e) => { if (e.key !== s.file) { s.file = e.key; ctx.paint(); } }}>
      ${repeat(it.files, (x) => x.key, (x, i) => html`<stack gap="s">${Math.abs(i - at) <= 1 ? pageTpl(t, x) : html`<skeleton kind="text" lines="12"/>`}</stack>`)}</pager>` : pageTpl(t, f)}
  </screen>`;
}
const pullUrl = (t) => { const p = openPull(t) || (t.prs || [])[0]; return p && /^https:\/\//.test(p.url || '') ? p.url : ''; };

function actsBar(pv, t) {
  const { main } = taskActs(t, { act: can(pv).act, host: hostName(pv) });
  return main ? html`<toolbar>${actBtn(pv.id, t, main, { filled: true, words: true })}</toolbar>` : nothing;
}

// a file's page: its hunks, each under where it stands
function pageTpl(t, f) {
  const c = taskChange(ctx.app), p = c.patch(t.run, f);
  const head = html`<stack axis="h" gap="s"><text style="footnote" tone="muted">${[(KIND[f.status] || [])[2], f.from ? `from ${f.from}` : '', f.binary ? '' : countsOf(f)].filter(Boolean).join(', ')}</text></stack>`;
  if (p.err) return html`${head}<notice tone="danger" text=${p.err}><button @tap=${() => c.retry(t.run, f)}>Try again</button></notice>`;
  if (p.binary) return html`<empty icon="file" title="Not text"/>`;
  if (p.loading) return html`<skeleton kind="text" lines="14"/>`;
  if (!p.hunks.length) return html`<empty icon="doc" title=${f.status === 'renamed' ? 'Moved, nothing else changed' : 'Empty'}/>`;
  const own = rev('diff', 2);
  return html`${head}${repeat(p.hunks, (h, i) => `${i}:${h.at}`, (h) => html`<stack gap="xs">
      <text style="footnote" tone="muted" lines="1">${h.where || `Line ${h.at}`}</text>
      ${own ? html`<diff patch=${h.patch} from=${h.from} to=${h.at} style="plain" ?wrap=${wrap}/>` : html`<diff patch=${h.patch}/>`}</stack>`)}
    ${p.cut ? html`<notice tone="muted" text="Too long to show all of it"/>` : nothing}`;
}
