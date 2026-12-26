// native/project-board.js — one project (API-projects.md §Projects in the
// UI): the 'project' {pid, at} screen of the stack. Chips say which part of
// it one looks at, over one list:
//
//   Tasks   what needs you, the pull requests, what works, what is next (a
//           drag puts it in another order), what is done (folded) — rows as
//           conversations have: the title, how it stands, what was last said,
//           when. A tap opens what one does next: a pull request's own screen,
//           else the conversation. Swipes and the long press: project-acts.js.
//           Atop them the coordinator; the box at the foot writes to it
//   Feed    what happened, by day, what is new marked (native/project-feed.js)
//   Wiki    what its people and agents wrote down (native/project-wiki.js)
//   Team    who takes part (native/project-people.js) — where it can be shared
//
// The words are model/project-rows.js; the state app.projects.
import { html, nothing, repeat, native } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, push, top } from './ui.js';
import { rev, toast, wideNow } from './caps.js';
import { can, sharable } from '../model/projects.js';
import { projectFeed } from '../model/project-feed.js';
import { projectSeen } from '../model/project-seen.js';
import { projectNeeds, needRows } from '../model/project-needs.js';
import { taskGroups, hostName, oneLine, groupOf } from '../model/project-rows.js';
import { waitingOrder } from '../model/project-order.js';
import { projectTeam } from '../model/project-team.js';
import { workspaceWords } from '../model/project-workspace.js';
import { forkBaseOffer, forkBase } from '../model/project-upgrade.js';
import { projectWiki } from '../model/project-wiki.js';
import { projectOverview, coordPlaceholder } from '../model/project-overview.js';
import { rowActs, openTask, place, writeSheet, told, loadingRows } from './project-acts.js';
import { feedTpl } from './project-feed.js';
import { wikiTpl } from './project-wiki.js';
import { peopleTpl } from './project-people.js';
import { taskSheet, openIssues } from './project-forms.js';
import { answer, answering, goOn } from './conv-acts.js'; // an answer where it is seen, as the chats' rows have it (D428)
import { needKey } from '../model/places.js';
import { openProject, follow } from './projects.js';

const pj = () => ctx.app.projects;

ext.register({ screen: (s) => (s.kind === 'project' ? projectTpl(s) : null) });

const PARTS = [['tasks', 'Tasks'], ['feed', 'Feed'], ['wiki', 'Wiki'], ['team', 'Team']];

function partsTpl(s, pv) {
  const p = pj();
  const news = projectSeen(ctx.app).of(pv.id), fresh = pv.last && news && pv.last.id > news && s.at !== 'feed';
  const there = PARTS.filter(([k]) => (k !== 'wiki' || p.wikiRoute !== false) && (k !== 'team' || sharable(pv)));
  const pick = (value) => { if (value === s.at) return; s.at = value; s.q = ''; if (p.filter.q || p.filter.mine) p.setFilter({ q: '', mine: false }); ctx.paint(); };
  const options = there.map(([value, label]) => ({ value, label, ...(value === 'feed' && fresh ? { badge: 'new' } : {}) }));
  return html`<picker style=${rev('picker', 4) ? 'chips' : 'segmented'} value=${s.at} options=${options} @change=${(e) => pick(String(e.value))}/>`;
}

function projectTpl(s) {
  const p = pj();
  follow(s);
  const pv = p.find(s.pid);
  if (!pv) return html`<screen title="Project" style="list">${p.err ? html`<notice tone="danger" text=${p.err}/>` : loadingRows()}</screen>`;
  if (pv.kind === 'team') { s.kind = 'project-team'; ctx.paint(); } // a team project's definition (known once read): the team board
  if (top() === s && p.tab !== 'board') p.tab = 'board'; // back from its settings: the board's reads only
  s.at = s.at || 'tasks';
  if (p.wikiRoute === null) p.probeWiki();
  const c = can(pv), tasks = s.at === 'tasks';
  const search = tasks || s.at === 'wiki';
  const find = (q) => { s.q = q; if (tasks) { if (q !== p.filter.q) p.setFilter({ q }); } else projectWiki(ctx.app).search(pv.id, q); ctx.paint(); };
  return html`<screen title=${pv.name} subtitle=${headWords(pv) || nothing} style="list" refreshable @refresh=${() => refresh(s, pv)}
      search=${search ? s.q || '' : nothing} searchPlaceholder=${tasks ? 'Search tasks' : 'Search the wiki'} @submit=${(e) => find(e.value || '')} @search=${(e) => { s.q = e.value || ''; if (!s.q || rev('screen', 4)) wait(() => find(s.q)); }}
      scopes=${tasks ? [{ value: 'all', label: 'All' }, { value: 'mine', label: 'Mine' }] : nothing} scope=${tasks ? (p.filter.mine ? 'mine' : 'all') : nothing} @scope=${(e) => p.setFilter({ mine: e.value === 'mine' })}>
    <toolbar>
      ${c.act ? html`<button icon="plus" role="primary" style=${rev('toolbar', 3) ? 'filled' : nothing} shortcut="cmd+n" @tap=${() => p.newTask()}>New task</button>` : nothing}
      ${moreTpl(pv, c)}
    </toolbar>
    ${partsTpl(s, pv)}
    ${told(tasks ? { ...p, err: p.taskList(pv.id).err === p.err ? '' : p.err } : p)}
    ${tasks ? tasksTpl(s, pv, c) : s.at === 'feed' ? feedTpl(s, pv) : s.at === 'wiki' ? wikiTpl(s, pv) : peopleTpl(s, pv)}
    ${tasks ? boxTpl(pv, c) : nothing}
    ${taskSheet(pv)}${writeSheet()}
  </screen>`;
}

let waitT = null;
const wait = (fn) => { clearTimeout(waitT); waitT = setTimeout(fn, 250); };

// the title's second line: only what isn't on a row — how many work of how many may, a workspace that isn't ready
function headWords(pv) {
  const w = workspaceWords(pv.workspace);
  if (pv.state !== 'active') return pv.state === 'archived' ? 'Archived' : pv.state;
  if (w && w.state !== 'ready') return w.text[0].toUpperCase() + w.text.slice(1);
  return pv.slots && pv.slots.max ? `${pv.slots.used} of ${pv.slots.max} at work` : '';
}

function refresh(s, pv) {
  const app = ctx.app;
  pj().refresh(pv.id);
  projectNeeds(app).load(pv.id);
  if (s.at === 'feed') projectFeed(app).load(pv.id);
  if (s.at === 'wiki') projectWiki(app).load(pv.id);
}

function moreTpl(pv, c) {
  const p = pj();
  const archived = pv.state === 'archived';
  return html`<menu icon="ellipsis" label="More">
    ${c.act && (pv.repos || []).length ? html`<button icon="flag" @tap=${() => openIssues(pv)}>Tasks from issues</button><divider/>` : nothing}
    <button icon="chart" @tap=${() => push({ kind: 'project-status', pid: pv.id })}>Status</button>
    <button icon="gear" @tap=${() => { p.showTab('settings'); push({ kind: 'project-settings', pid: pv.id }); }}>Project settings</button>
    ${c.act ? html`<divider/><button icon="bolt" @tap=${async () => { if (await p.warm(pv.id)) toast({ text: 'The sandbox is starting', icon: 'bolt' }); }}>Warm the sandbox</button>` : nothing}
    ${c.act && forkBaseOffer(pv) ? html`<button icon="box" confirm=${{ title: 'Take the snapshot big tasks start from?', message: 'The project\'s sandbox stops meanwhile.', label: 'Take it' }}
      @tap=${async () => { if (await p.act(() => forkBase(pv.id), pv.id)) toast({ text: 'The snapshot is being taken', icon: 'box' }); }}>Fork base now</button>` : nothing}
    ${c.owner ? html`<divider/><button icon="archive" @tap=${async () => { if (await p.archive(pv.id, !archived)) toast({ text: archived ? `${pv.name} is back` : `Archived ${pv.name}`, icon: 'archive', undo: () => p.archive(pv.id, archived) }); }}>${archived ? 'Bring back' : 'Archive'}</button>` : nothing}
  </menu>`;
}

// --- the tasks ---------------------------------------------------------------------------------------

function tasksTpl(s, pv, c) {
  const app = ctx.app, p = pj();
  const list = p.taskList(pv.id);
  if (!list.items.length && (list.loading || !p.taskRows.has(pv.id))) return loadingRows(7);
  const nd = projectNeeds(app).ensure(pv.id), needs = needRows(nd.items);
  const own = p.board(pv.id).flatMap((col) => col.tasks);
  // (what waits says what it asks: drawn once that is known, or the rows under a finger would grow)
  if (!nd.loaded && own.some((t) => groupOf(t) === 'needs')) return loadingRows(7);
  const asked = p.filter.q ? [] : needs.filter((r) => !r.n);
  const groups = taskGroups(own, { needs: [...asked, ...needs.filter((r) => r.n)], act: c.act, host: hostName(pv), pr: !!anyRun(own) && p.prRouteAt(p.find(pv.id).home || '', anyRun(own)) === true });
  const waits = waitingOrder(p, pv.id).length > 1 && c.act && !p.filter.q && rev('list', 3);
  const searching = !!(p.filter.q || p.filter.mine);
  const team = pv.kind === 'membership' ? teamRows(pv) : nothing;
  const coord = searching ? nothing : coordRow(pv, c);
  if (!groups.length) {
    return html`${team === nothing && coord === nothing ? nothing : html`<list style="plain">${team}${coord}</list>`}
      ${list.err ? html`<notice tone="danger" text=${list.err}><button @tap=${() => p.refresh(pv.id)}>Try again</button></notice>`
      : searching ? html`<empty icon="search" title="No task matches"/>`
      : html`<empty icon="list-checks" title="No tasks yet">${c.act ? html`<button icon="compose" role="primary" @tap=${() => p.newTask()}>New task</button>` : nothing}</empty>`}`;
  }
  return html`<list style="plain" ?reorder=${waits} @move=${(e) => {
    const n = numOf(e.key);
    if (waitingOrder(p, pv.id).includes(n)) place(pv.id, n, e.before == null ? null : numOf(e.before)); else ctx.paint(); // elsewhere the order is what happened: it goes back
  }}>
    ${list.err ? html`<notice tone="danger" text=${list.err}/>` : nothing}
    ${team}${coord}
    ${repeat(groups, (g) => g.key, (g) => {
      const folded = g.key === 'done' && !s.done && !searching;
      return html`<section title=${g.title} badge=${String(g.rows.length)} collapsible=${g.key === 'done' ? true : nothing} collapsed=${g.key === 'done' ? folded : nothing} reorder=${waits && g.key !== 'next' ? false : nothing} @toggle=${(e) => { s.done = !e.collapsed; ctx.paint(); }}>
        ${folded ? nothing : repeat(g.rows, (r) => r.key, (r) => taskTpl(pv, r))}
      </section>`;
    })}
    ${list.next ? html`<row title="Older tasks" icon="expand" @tap=${() => p.tasks(pv.id, p.filter, true)}/>` : nothing}
  </list>`;
}
const numOf = (key) => Number(String(key).replace(/^\D*/, ''));
const anyRun = (tasks) => (tasks.find((t) => t.run) || {}).run || 0;

/** taskTpl(pv, r): a task's row (r: model/project-rows.js taskRow). */
export function taskTpl(pv, r) {
  const app = ctx.app;
  const words = r.task ? (ext.card(r.task) || []).filter((x) => x && !/^CI/.test(x)) : []; // (its checks are the state's words)
  const open = () => { if (r.opens === 'task') openTask(pv.id, r.n); else if (r.run) app.select(r.run); };
  return html`<row title=${r.title} titleLines="1" subtitle=${[r.line, ...words].join(', ')} subtitleLines="1" text=${r.text || nothing} textLines=${r.would && r.would.whole ? 4 : r.group === 'needs' ? 2 : 1} detailAt=${r.at || nothing} detailPlace="title"
      live=${r.live || nothing} marks=${r.marks.length ? r.marks : nothing} tone=${!rev('row', 6) && r.tone ? r.tone : nothing} ?disabled=${!r.opens} @tap=${open}>
    ${r.would && r.would.whole ? answerTpl(r) : html`${r.need && r.need.reason === 'unfinished' ? goOnTpl(r) : nothing}${r.task ? rowActs(pv.id, r.task, r) : nothing}`}
  </row>`;
}

// an approval whose row says all of what would run: Approve and Deny in it, and as its swipes
function answerTpl(r) {
  const n = r.need.item, key = needKey(n), busy = answering(key);
  const yes = () => settled(answer(key, n, r.would, true)), no = () => settled(answer(key, n, r.would, false));
  return html`<actions edge="leading" menu="press"><button icon="check" tone="ok" @tap=${yes}>Approve</button></actions>
    <actions menu="press"><button icon="xmark" tone="danger" @tap=${no}>Deny</button></actions>
    <stack axis="h" gap="s"><button size="s" style="filled" ?disabled=${busy} ?busy=${busy} @tap=${yes}>Approve</button><button size="s" style="bordered" ?disabled=${busy} @tap=${no}>Deny</button></stack>`;
}
function goOnTpl(r) {
  const n = r.need.item, key = needKey(n), busy = answering(key);
  return html`<stack axis="h" gap="s"><button size="s" style="tinted" ?disabled=${busy} ?busy=${busy} @tap=${() => settled(goOn(key, n))}>Go on</button></stack>`;
}
// what it waited for is answered: the project's own list is read again
const settled = (p) => p.finally(() => { const pj0 = pj(); if (pj0.opened != null) { projectNeeds(ctx.app).load(pj0.opened); pj0.tasks(pj0.opened); } });

// a member's half of a team project: the way to the team's board, and the team's changes while they wait
function teamRows(pv) {
  const team = projectTeam(ctx.app), def = team.definitionOf(pv), review = team.ensureReview(pv);
  if (!def && !review) return nothing;
  return html`<section>
    ${review ? html`<row title="The team changed the project" subtitle="Review what your tasks run" icon="warning" tone="warn" live="needs" nav @tap=${() => push({ kind: 'project-team', pid: pv.id })}/>` : nothing}
    ${def ? html`<row title=${`${def.name}, the team's tasks`} icon="people" nav @tap=${() => openProject(def.id)}/>` : nothing}
  </section>`;
}

// --- the coordinator --------------------------------------------------------------------------------------

// its row: what it does now, else the last thing it said; a tap opens its conversation (made at the first use)
function coordRow(pv, c) {
  if (!c.act) return nothing;
  const f = projectFeed(ctx.app), k = f.coord(pv.id), pr = f.preview(pv.id);
  if (k.missing) return nothing;
  const open = async () => { const run = await f.openCoordinator(pv.id); if (run && run.id) ctx.app.select(run.id); else if (k.err) ctx.paint(); };
  const st = pr.shown ? pr.state : { key: 'none' };
  if (pr.shown && pr.loading && pr.tail == null) return html`<section><skeleton kind="row"/></section>`; // (as high as it will be)
  const said = (pr.tail || []).filter((b) => b.k !== 'user' || pr.tail.length === 1).at(-1);
  const goal = (((projectOverview(ctx.app).item(pv.id) || {}).data || {}).coordinator || {}).goal;
  const line = k.err ? k.err : st.key === 'working' ? (/^Working/.test(pr.line || '') || !pr.line ? 'Working' : `Working: ${pr.line}`) : st.key === 'waiting' ? 'Waits for you' : st.key === 'failed' ? 'Failed' : '';
  const text = said ? `${said.k === 'user' ? 'You: ' : ''}${oneLine(said.text)}` : goal ? oneLine(goal.text) : '';
  return html`<section><row title="Coordinator" titleLines="1" icon="agent" subtitle=${line || text || nothing} subtitleLines=${line ? 1 : 2} text=${line && text ? text : nothing} textLines="1"
    live=${k.busy === 'send' || st.key === 'working' ? 'agent' : st.key === 'waiting' ? 'needs' : nothing} tone=${st.key === 'failed' || k.err ? 'danger' : nothing} ?disabled=${k.busy === 'open'} @tap=${open}/></section>`;
}

// the box at the foot: a message to the coordinator, never a new chat (D212)
function boxTpl(pv, c) {
  if (!c.act) return nothing;
  const f = projectFeed(ctx.app), k = f.coord(pv.id);
  if (k.missing) return nothing;
  const send = async (text) => {
    const run = await f.messageCoordinator(pv.id, text);
    if (!run) { ctx.paint(); return; }
    k.note = '';
    if (rev('toast')) native.toast({ text: 'Sent to the coordinator', icon: 'send', action: 'Open' }).then((did) => { if (did === 'action') ctx.app.select(run.id); });
  };
  return html`<composer style="box" dictate value=${k.text} placeholder=${wideNow() ? coordPlaceholder(f.preview(pv.id), false) : 'Ask the coordinator'} @input=${(e) => { k.text = e.value; }} @send=${(e) => send(e.value)}/>`;
}
