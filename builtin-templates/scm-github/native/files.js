// native/files.js — a pull request's files, one a page, swiped; the list of
// them as a sheet; and one check: what it noted and the end of its log.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { s, set, paint, push, leave, loadCheck, loadFiles } from './state.js';
import { itemKey } from '../model/inbox.js';
import { fileName, fileDir, delta, fileMark, CHECK, took, logTail } from '../model/pull.js';
import { said } from './pull.js';

export const fileRow = (f, thread, tap) => {
  const [icon, tone] = fileMark(f), n = thread.filter((c) => c.path === f.path).length;
  return html`<row icon=${icon} tone=${tone} title=${fileName(f.path)} titleLines="1" subtitle=${fileDir(f.path) || nothing} subtitleLines="1" mono="subtitle"
    marks=${n ? [{ icon: 'chat', label: `${n} comments` }] : nothing} detail=${delta(f) || nothing} nav @tap=${tap}/>`;
};

// what a page shows: the patch, and what was said on its lines
function page(it, p, f) {
  const notes = p.thread.filter((c) => c.path === f.path);
  const url = `${p.url}/files`;
  return html`<stack gap="m">
    <stack gap="none">
      <text style="footnote" tone="muted" mono selectable>${f.was ? `${f.was} → ${f.path}` : f.path}</text>
      ${delta(f) ? html`<text style="footnote" tone="muted">${delta(f)}</text>` : nothing}
    </stack>
    ${f.patch ? html`<diff patch=${f.patch} style="plain" wrap=${native.width !== 'regular'}/>` : html`<empty icon="file" title=${f.status === 'renamed' ? 'Only its name changed' : 'No text to show'}/>`}
    ${f.clipped || f.none ? html`<button icon="external" style="bordered" @tap=${() => leave(url)}>${f.clipped ? 'The rest on GitHub' : 'Open on GitHub'}</button>` : nothing}
    ${notes.length ? html`<section title="On its lines">${repeat(notes, (c) => c.id, (c) => said(it, c, true))}</section>` : nothing}
  </stack>`;
}

export function filesScreen(e, it) {
  const k = itemKey(it), all = s.files[k]?.files ?? [], p = s.views[k];
  const i = Math.max(0, all.findIndex((f) => f.path === e.path));
  if (!p || !all.length) {
    return html`<screen title="Files" style="scroll">${s.errs[`${k} files`] ? html`<notice tone="danger" text=${s.errs[`${k} files`]}><button @tap=${() => loadFiles(it)}>Try again</button></notice>` : html`<skeleton lines="8"/>`}</screen>`;
  }
  const to = (path) => { e.path = path; paint(); };
  return html`
    <screen title=${fileName(all[i].path)} subtitle=${`${i + 1} of ${all.length}`} style="scroll" @title=${() => set({ sheet: 'files' })}>
      <toolbar>
        <button icon="back" shortcut="cmd+left" ?disabled=${i === 0} @tap=${() => to(all[i - 1].path)}>Previous file</button>
        <button icon="forward" shortcut="cmd+right" ?disabled=${i === all.length - 1} @tap=${() => to(all[i + 1].path)}>Next file</button>
      </toolbar>
      <pager selected=${all[i].path} dots=${false} @change=${(x) => to(x.key)}>${repeat(all, (f) => f.path, (f) => page(it, p, f))}</pager>
    </screen>`;
}

export function filesSheet() {
  const it = s.stack[0], k = it ? itemKey(it) : '';
  const f = s.files[k], p = s.views[k];
  if (s.sheet !== 'files' || !f || !p) return html`<sheet open=${false} title="Files"/>`;
  const top = s.stack.at(-1);
  const pick = (path) => { s.sheet = ''; if (top.kind === 'files') { top.path = path; paint(); } else push({ kind: 'files', path }); };
  return html`<sheet open title=${`${f.total} files`} detents=${['medium', 'large']} @dismiss=${() => set({ sheet: '' })}>
    <section>${repeat(f.files, (x) => x.path, (x) => fileRow(x, p.thread, () => pick(x.path)))}
      ${f.total > f.files.length ? html`<row icon="external" tone="muted" title=${`${f.total - f.files.length} more on GitHub`} @tap=${() => leave(`${p.url}/files`)}/>` : nothing}</section>
  </sheet>`;
}

const LEVEL = { failure: ['error', 'danger'], warning: ['warning', 'warn'], notice: ['info', 'muted'] };
export function check(e, it) {
  const c = s.views[itemKey(it)]?.checks.list.find((x) => x.id === e.id);
  if (!c) return html`<screen title="Check"><empty icon="check" title="This check is gone"/></screen>`;
  const at = `${itemKey(it)} ${c.id}`, d = s.logs[at];
  if (!d || (d.done && d.state !== c.state)) { queueMicrotask(() => { loadCheck(it, c); s.logs[at].state = c.state; }); }
  const [icon, tone, word] = CHECK[c.state];
  return html`
    <screen title=${c.name} style="scroll">
      ${c.url ? html`<toolbar><button icon="external" @tap=${() => leave(c.url)}>Open on GitHub</button></toolbar>` : nothing}
      <row icon=${icon} tone=${tone} title=${word || 'Passed'} subtitle=${[c.group, c.words].filter(Boolean).join(': ') || nothing} live=${c.state === 'running' ? 'work' : nothing}
        detail=${took(c) || nothing} detailAt=${!took(c) && c.started ? c.started : nothing}/>
      ${d?.err ? html`<notice tone="danger" text=${d.err}><button @tap=${() => { delete s.logs[at]; paint(); }}>Try again</button></notice>` : nothing}
      ${d?.notes?.length ? html`<section title="Noted">${d.notes.map((n) => {
        const [i2, t2] = LEVEL[n.level] ?? LEVEL.notice;
        return html`<row icon=${i2} tone=${t2} title=${n.title || n.message} titleLines="3" subtitle=${n.title ? n.message : nothing} subtitleLines="4" text=${n.path ? `${n.path}:${n.startLine}` : nothing}/>`;
      })}</section>` : nothing}
      ${c.job && !d?.done && c.state !== 'running' && c.state !== 'queued' ? html`<skeleton lines="8"/>` : nothing}
      ${d?.log?.text ? html`<section title="Log"><code copy>${logTail(d.log.text)}</code></section>` : nothing}
      ${d?.done && !d.err && !d.log?.text && !d.notes?.length ? html`<empty icon=${c.state === 'running' ? 'clock' : 'doc'} title=${c.state === 'running' || c.state === 'queued' ? 'Its log comes when it ends' : 'It left no log'}/>` : nothing}
    </screen>`;
}
