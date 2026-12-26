// native/projects.js — Projects in the native view (API-projects.md §Projects
// in the UI): the Projects place and what its modules share. The web has a
// page with tabs; a phone has screens of the stack (native/nav.js):
//
//   'projects'           every project as an inbox lists its letters: what
//                        waits for you across them first, then a row each —
//                        what waits, runs and is ready, the last thing that
//                        happened and when, a dot for news you haven't seen
//   'project' {pid}      one project (native/project-board.js): its tasks,
//                        feed, wiki and people as chips over one list
//   'project-task' {pid, n}, 'project-change'   native/project-task.js, native/project-change.js
//   'project-issues'     tasks from a repo's issues (native/project-forms.js)
//   'project-new'        a new project (native/project-new.js)
//   'project-status', 'project-settings', 'project-team'
//
// The list and a project are places: on top, the model has the page — and
// the project — open (nav.follow). The state is app.projects
// (model/projects.js); what a row says is model/project-rows.js.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, ui, push, top, fail } from './ui.js';
import { rev, toast } from './caps.js';
import { can } from '../model/projects.js';
import { projectRow } from '../model/project-rows.js';
import { projectSeen } from '../model/project-seen.js';
import { openProjects, projectEntry } from './nav.js';
import { needsAcrossTpl } from './project-needs.js';
import { loadingRows } from './project-acts.js';

export const TONE = { run: 'accent', ok: 'ok', bad: 'danger', warn: 'warn', idle: 'muted' };
const pj = () => ctx.app.projects;

/** openProject(pid, at): a project's screen (the model opens it: nav.follow); at: its part — tasks | feed | wiki | team. */
export function openProject(pid, at = '') {
  push({ ...projectEntry(pid), ...(at ? { at } : {}) });
}

/** openUrl(url): an https page, in the browser. */
export function openUrl(url) {
  if (!/^https:\/\//i.test(String(url || ''))) return;
  Promise.resolve().then(() => globalThis.xbin.native.open(url)).catch((e) => fail(e));
}

/** followUpTask: a new task of project pid, filled in with a follow-up (model fillTask) */
export function followUpTask(pid, fu) {
  const p = pj();
  if (p.opened !== +pid) p.opened = +pid;
  p.fillTask(fu);
  ctx.paint();
}

// follow: when the stack goes back to a screen (another one covered it,
// and is gone), the model opens what it shows again — its project, or none
// for the list. A screen being pushed has opened it already.
export function follow(s) {
  if (top() !== s && ui.stack.includes(s)) { s.covered = true; return; }
  if (!s.covered) return;
  s.covered = false;
  const p = pj();
  const want = s.kind === 'projects' ? null : s.pid;
  if (p.opened !== want) p.open(want);
}

ext.register({
  main() { // an app without the places at the root: the list's ⋯
    const p = pj();
    if (!p.supported) return null;
    const n = p.needsYou();
    return html`<button icon="folder" @tap=${() => openProjects()}>${n ? `Projects, ${n} need you` : 'Projects'}</button>`;
  },
  screen: (s) => (s.kind === 'projects' ? listTpl(s) : null),
});

// --- the list ---------------------------------------------------------------------------------------------

/** newProject(): the new-project screen, over the list. */
export function newProject() { pj().newProject(); push({ kind: 'project-new' }); }

function listTpl(s) {
  const p = pj();
  follow(s);
  if (!p.loaded && !s.loading) { s.loading = true; p.load().catch(() => {}); }
  const seen = projectSeen(ctx.app);
  if (p.loaded) seen.start(p.list);
  const none = p.loaded && !p.list.length;
  const add = html`<button icon="plus" role="primary" style=${rev('button', 3) ? 'filled' : nothing} shortcut="cmd+n" @tap=${newProject}>New project</button>`;
  return html`<screen title="Projects" large style="list" refreshable @refresh=${() => p.load()}>
    ${p.supported && !none ? html`<toolbar>${add}</toolbar>` : nothing}
    ${s.first ? s.first() : nothing}
    ${p.err ? html`<notice tone="danger" text=${p.err}/>` : p.flash ? html`<notice tone="ok" text=${p.flash}/>` : nothing}
    ${!p.supported ? html`<empty icon="folder" title="This agent has no Projects yet"/>`
      : none ? html`<empty icon="folder" title="No projects yet">${add}</empty>`
      : !p.loaded ? loadingRows(6)
      : html`<list style="plain">
        ${needsAcrossTpl()}
        ${repeat(p.sections(), (x) => x.key, (x) => (!x.items.length ? nothing : html`<section title=${x.key === 'yours' && p.sections().length === 1 ? nothing : x.title}
            collapsible=${x.key === 'archived' ? true : nothing} collapsed=${x.key === 'archived' ? !s.archived : nothing} @toggle=${(e) => { s.archived = !e.collapsed; ctx.paint(); }}>
          ${x.key === 'archived' && !s.archived ? nothing : repeat(x.items, (pv) => pv.id, (pv) => projRow(pv, seen))}
        </section>`))}
      </list>`}
  </screen>`;
}

function projRow(pv, seen) {
  const r = projectRow(pv, { seen: seen.of(pv.id) });
  const c = can(pv), archived = pv.state === 'archived';
  const read = r.unread ? html`<button icon="mail-open" tone="accent" @tap=${() => seen.look(pv.id, pv.last.id)}>Read</button>` : nothing;
  const archive = async (on) => {
    const ok = await pj().archive(pv.id, on);
    if (ok) toast({ text: on ? `Archived ${pv.name}` : `${pv.name} is back`, icon: 'archive', undo: () => pj().archive(pv.id, !on) });
  };
  return html`<row title=${r.title} titleLines="1" subtitle=${r.line} subtitleLines="1" text=${r.text || nothing} textLines="1" detailAt=${r.at || nothing} detailPlace="title"
      ?unread=${r.unread} live=${r.live || nothing} marks=${r.marks.length ? r.marks : nothing} badge=${!rev('row', 6) && r.waits ? String(r.waits) : nothing} nav @tap=${() => openProject(pv.id)}>
    ${r.unread ? html`<actions edge="leading" full menu="press">${read}</actions>` : nothing}
    ${c.owner ? html`<actions menu="press"><button icon="archive" tone="ok" @tap=${() => archive(!archived)}>${archived ? 'Bring back' : 'Archive'}</button></actions>` : nothing}
  </row>`;
}
