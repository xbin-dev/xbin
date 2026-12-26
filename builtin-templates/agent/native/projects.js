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
import { rev, toast, wideNow } from './caps.js';
import { can, pinWords, PINNED } from '../model/projects.js';
import { projectRow } from '../model/project-rows.js';
import { projectSeen } from '../model/project-seen.js';
import { openProjects, projectEntry, tabbed } from './nav.js';
import { placesTpl } from './places.js';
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

/** followUpTask: a new task of project pid, filled in with a follow-up (model fillTask), over its project — gone to first, from a task's own screen or conversation */
export async function followUpTask(pid, fu) {
  const p = pj(), t = top();
  if (!t || t.kind !== 'project' || t.pid !== +pid) {
    await ctx.app.openProjects(+pid); // the model first: the stack's push then opens nothing again (the form would go)
    openProjects(+pid);
  }
  p.fillTask(fu);
  p.flash = '';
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
  // an app without the places at the root (native/places.js): your projects atop your conversations (D209),
  // those with tasks that need you first, and Projects in the list's ⋯
  drawer() {
    const p = pj(), pin = tabbed() ? null : p.pinned(PINNED);
    if (!pin || !pin.shown) return null;
    if (pin.none) return html`<section><row title="Projects" icon="folder" nav @tap=${() => openProjects()}/></section>`;
    const all = html`<row title="All projects" subtitle=${pin.more && !p.folded ? `${pin.more} more` : nothing} detail=${pin.total ? String(pin.total) : nothing} icon="list" nav @tap=${() => openProjects()}/>`;
    return html`<section title="Projects" collapsible ?collapsed=${p.folded} badge=${p.folded && pin.need ? String((pin.split && pin.asks) || pin.need) : nothing} @toggle=${(e) => p.setFolded(!!e.collapsed)}>
      ${repeat(pin.items, (pv) => pv.id, pinRow)}${p.folded ? nothing : all}
    </section>${p.folded ? html`<section>${all}</section>` : nothing}`;
  },
  main() {
    const p = pj();
    if (!p.supported || tabbed()) return null;
    const n = p.needsYou();
    return html`<button icon="folder" @tap=${() => openProjects()}>${n ? `Projects, ${n} need you` : 'Projects'}</button>`;
  },
  screen: (s) => (s.kind === 'projects' ? listTpl(s) : null),
});

// a project atop the conversations: what really waits on you (the badge, danger — #56; else the pull requests ready
// for review, warn), the ready ones beside it, what is under way
function pinRow(pv) {
  const w = pinWords(pv), n = w.asks || w.ready;
  return html`<row title=${w.name} subtitle=${[w.asks && w.ready ? `${w.ready} ready for review` : '', w.detail].filter(Boolean).join(', ') || nothing} icon=${w.team ? 'people' : 'folder'}
    badge=${n ? String(n) : nothing} tone=${w.asks && w.split ? 'danger' : n ? 'warn' : nothing} nav @tap=${() => openProject(pv.id)}/>`;
}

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
    ${placesTpl()}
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
      ?unread=${r.unread} live=${r.live || nothing} marks=${r.marks.length ? r.marks : nothing} badge=${!rev('row', 6) && r.waits ? String(r.waits) : nothing} ?selected=${wideNow() && pj().opened === pv.id} @tap=${() => openProject(pv.id)}>
    ${r.unread ? html`<actions edge="leading" full menu="press">${read}</actions>` : nothing}
    ${c.owner ? html`<actions menu="press"><button icon="archive" tone="ok" @tap=${() => archive(!archived)}>${archived ? 'Bring back' : 'Archive'}</button></actions>` : nothing}
  </row>`;
}
