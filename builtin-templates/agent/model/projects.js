// model/projects.js — the Projects page's state and calls for both views
// (API-projects.md §Projects in the UI), as app.projects — the AutoPage pattern
// (model/auto.js): what is open (the list, one project's board or its
// settings, the new-project form), the list the sidebar entry counts, and
// every action a view takes. No lit, no DOM, no dialogs: a view asks "are
// you sure?" itself, then calls these.
//
//   const pj = createProjects(app, {route});   // app.js does this
//   pj.load(); pj.open(pid); pj.board(pid) → columns with their tasks
//   pj.take(ev)                                 // every stream event
//
// Where things live: a project's id says its home (model/project-api.js) —
// in a person's partition their own projects are in their partition, a team
// project's definition at the global instance, and the list reads both. The
// `project` stream event ({id, change, n}) says what changed: the list, the
// open project and an open task conversation are read again (coalesced,
// 250 ms) — the event carries no data of its own.
//
// Events on the app: 'projects' (the list, the page, a form, a project's
// data changed — the views repaint). Calls throw as the backend refuses
// (e.message, e.status, e.refusal, e.data); a page action's refusal is kept
// in pj.err instead, for the page to say.
import { listHomes, twoHomes } from './homes.js';
import { partitionState } from './partition.js';
import { projectApi, taskApi, scmApi, listProjects, createProject, projectHome, projCall } from './project-api.js';
import { columns, columnOf } from './project-task.js';
import { waiting, placeholderTask } from './project-workspace.js';
import { choices, find, reach } from './classes.js';
import { policySet } from './project-policy.js';
import { byActivity, needOf, pinnedOf, readFold, writeFold, PINNED } from './project-pins.js';
import { stepAt, starterOffer, starterBody } from './project-wizard.js';
import { openResandbox, setResandbox, submitResandbox } from './project-resandbox.js';

const clone = (v) => JSON.parse(JSON.stringify(v ?? {}));
const samePolicy = (a, b) => JSON.stringify(a ?? {}) === JSON.stringify(b ?? {});

export { POLICY, policyGet, policySet, fieldValue, fieldText } from './project-policy.js';

/** can(view): what the caller may do with a project (its level): settings, act (tasks), read. */
export function can(pv) {
  const lv = (pv && pv.level) || 'viewer';
  const owner = lv === 'owner';
  const act = owner || lv === 'participant';
  const live = !pv || pv.state === 'active';
  return { owner, act: act && live, read: true, settings: owner, archived: !!pv && pv.state === 'archived' };
}

/** sharable(view): may this project have members and team visibility? Not
 * a person's own in their partition (it is private), nor a membership. */
export const sharable = (pv, state = partitionState()) => !!pv && pv.kind !== 'membership' && !(state === 'user' && pv.kind === 'personal');

/** canSignin(provider): may this page offer "Sign in to ‹provider›"? Only in
 * a person's own partition (the sign-in routes answer 409 anywhere else),
 * and only when the provider lets *you* work as yourself (`you.identities`,
 * not what it hands out to anyone). */
export const canSignin = (prov, state = partitionState()) => !!prov && state === 'user' && ((prov.you && prov.you.identities) || []).includes('person');

/** taskClassChoices(state, cur): the policy's "Class of new tasks" — the
 * classes you may use without internal reach (one with it is refused,
 * `class-internal`); the stored one stays shown, said, when it has. */
export function taskClassChoices(state, cur) {
  const internal = (r) => !r.gone && reach(find(state, r.value)).internal;
  return choices(state, cur).filter((r) => r.on || !internal(r))
    .map((r) => (internal(r) ? { ...r, label: `${r.label} (has internal reach: pick another)` } : r));
}

/**
 * agentChoices(view, harnesses): who may answer a new task, as the New task
 * form and the issue picker offer it — [{value, label, disabled}]. A task
 * names a coding agent or nothing, and nothing is the project's
 * `policy.engine`: `builtin` the built-in agent; `auto` and `harness` the
 * policy's `harness`, else the coding agent you last started a
 * conversation with, else the built-in agent. So the built-in agent is
 * offered by name only where nothing means it (the policy says `builtin`,
 * or no coding agent is available); elsewhere the first choice says what
 * the project's default does.
 */
export function agentChoices(pv, harnesses = []) {
  const pol = (pv && pv.policy) || {};
  const hs = harnesses || [];
  const named = pol.harness ? (hs.find((h) => h.id === pol.harness) || { name: pol.harness }).name : '';
  const label = pol.engine === 'builtin' ? 'the built-in agent (the project\'s default)'
    : !hs.some((h) => h.available) ? 'the built-in agent (no coding agent is available)'
    : `the project's default: ${named || 'the coding agent you used last, else the built-in agent'}`;
  return [{ value: '', label, disabled: false },
    ...hs.map((h) => ({ value: h.id, label: `${h.name}${h.available ? '' : ' (not available)'}`, disabled: !h.available }))];
}

// nameAfterRepo: a new project is named after its first repo while its name
// is empty or the one a repo gave it — a name you typed stays.
function nameAfterRepo(f) {
  if (String(f.name || '').trim() && f.name !== f.autoName) return;
  f.name = f.autoName = f.repos[0] ? f.repos[0].repo.split('/').pop() : '';
}

// slug: what the backend makes of a repo's name (a hint in the form; the backend decides).
export const repoSlug = (repo) => String(repo || '').split('/').pop().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40);

// listAll: GET /projects at a home, page after page (a page is the
// backend's; at most 40 pages are followed).
async function listAll(home) {
  const items = [];
  let cursor = '';
  for (let i = 0; i < 40; i++) {
    const r = await listProjects(home, cursor ? { cursor } : {});
    items.push(...((r && r.items) || []));
    cursor = (r && r.next) || '';
    if (!cursor) break;
  }
  return items;
}

// The list's order, the needs-you count and the projects pinned atop the
// conversation list (D209) live in project-pins.js; pinWords and PINNED are
// re-exported here, where the views have always imported from.
export { pinWords, PINNED } from './project-pins.js';

/** createProjects(app, {route, now}): the Projects store (app.projects). */
export function createProjects(app, opts = {}) {
  return new Projects(app, opts);
}

export class Projects {
  constructor(app, opts = {}) {
    this.app = app;
    this.route = opts.route || (() => {});
    this.list = [];          // ProjectView rows from every home, newest activity first
    this.loaded = false;
    this.supported = true;   // false: this backend has no Projects (GET /projects 404)
    this.err = '';
    this.opened = null;      // the open project's id (null: the list)
    this.tab = 'board';      // the open project's tab: board | events | wiki | settings
    this.views = new Map();  // pid → ProjectView
    this.taskRows = new Map(); // pid → {items, next, loading, err}
    this.statusOf = new Map(); // pid → ProjectStatus
    this.membersOf = new Map(); // pid → {owner, members}
    this.filter = { q: '', mine: false };
    this.form = null;        // the new-project form
    this.taskForm = null;    // the open project's new-task form
    this.picker = null;      // the open project's issue picker
    this.draft = null;       // the open project's policy as being edited ({pid, policy, dirty})
    this.resbx = null;       // Settings' Recreate sandbox form, open for one project (openResandbox)
    this.scm = null;         // GET /projects/scm: {providers, error}
    this.wikiRoute = null;   // has this backend the project wiki (and the starter work)? null until probed (probeWiki)
    this.signins = new Map(); // scm → scmSigninState (+ err)
    this.prRoute = new Map(); // home → true | false: has the backend "Open PR"?
    this.flash = '';         // a page's one-line news ("2 tasks made")
    this.dirty = new Set();
    this.timer = null;
    this.polls = new Map();  // scm → a sign-in poll's timer
    this.pollGen = new Map(); // scm → the latest poll's number (stopPoll)
    this.startGen = new Map(); // scm → the latest sign-in start's number (signin)
    this.following = new Map(); // scm → the pollId being polled
    this.reading = new Set(); // pids being read by ensure()
    this.failedAt = new Map(); // pid → when ensure()'s read of it failed
    this.listSeq = 0;        // load()'s reads, numbered: only the latest one's answer is kept
    this.gone = new Set();   // pids deleted here: a list read in flight doesn't bring them back
    this.opens = 0;          // open()s so far: what a page reads once per opening counts them (the coordinator's preview)
    this.folded = false;     // the conversation list's Projects section folded (prefs/projects-folded)
    this.foldRead = false;
  }

  changed() { this.app.emit('projects'); }
  fail(e) { this.err = e && e.message ? e.message : String(e); this.changed(); }

  // --- the list -----------------------------------------------------------------------

  // load reads GET /projects at every home this page has ('' and, in a
  // person's partition, the shared space's team definitions), every page of
  // it (`next`), so the needs-you count covers them all. Only the latest
  // read's answer is kept: an older one that arrives after it is dropped.
  async load() {
    if (!this.foldRead) { this.foldRead = true; this.readFold(); }
    const seq = ++this.listSeq;
    const homes = listHomes('mine');
    const got = await Promise.all(homes.map((h) => listAll(h).then((items) => ({ h, items }), (e) => ({ h, e }))));
    if (seq !== this.listSeq) return;
    const items = [];
    let err = '';
    for (const g of got) {
      if (g.e) {
        if (g.h === '' && g.e.status === 404) this.supported = false;
        else if (g.e.status !== 404) err = g.e.message;
        continue;
      }
      if (g.h === '') this.supported = true;
      for (const p of g.items) if (!this.gone.has(p.id)) items.push({ ...p, home: g.h });
    }
    this.list = items.sort(byActivity);
    for (const p of this.list) if (!this.views.has(p.id) || (this.views.get(p.id).version || 0) <= (p.version || 0)) this.views.set(p.id, p);
    this.loaded = true;
    this.err = err;
    this.changed();
  }

  find(pid) { return this.views.get(+pid) || this.list.find((p) => p.id === +pid) || null; }

  // ensure: a project's view, read once when something shows it (a task
  // conversation's chips need its repos and provider); null until then.
  ensure(pid) {
    pid = +pid;
    if (!pid) return null;
    const have = this.find(pid);
    if (have || this.reading.has(pid) || Date.now() - (this.failedAt.get(pid) || 0) < 30e3) return have;
    this.reading.add(pid);
    projectApi(this.app, pid).get().then((r) => {
      this.views.set(pid, { ...(r && r.project ? r.project : r), home: projectHome(pid) });
      this.changed();
      this.app.session.changed();
    }, () => { this.failedAt.set(pid, Date.now()); }).finally(() => this.reading.delete(pid)); // a refused read isn't asked again at every paint
    return null;
  }
  view(pid = this.opened) { return pid == null ? null : this.find(pid); }

  // sections: the list as the page shows it — yours (your own space, or
  // an unpartitioned agent's), then team projects, archived ones last.
  sections() {
    const live = this.list.filter((p) => p.state !== 'archived');
    const team = live.filter((p) => p.kind === 'team' || p.kind === 'membership');
    return [
      { key: 'yours', title: twoHomes() ? 'Your projects' : 'Projects', items: live.filter((p) => !team.includes(p)) },
      { key: 'team', title: 'Team projects', items: team },
      { key: 'archived', title: 'Archived', items: this.list.filter((p) => p.state === 'archived') },
    ].filter((s) => s.items.length || s.key === 'yours');
  }

  // needsYou: tasks that need you across your projects (the Projects section's and the menu's count).
  needsYou() { return this.list.reduce((n, p) => n + needOf(p), 0); }

  // pinned: the projects atop the conversation list (D209; project-pins.js
  // pinnedOf). The section's fold is kept per person (prefs/projects-folded).
  pinned(n = PINNED) { return pinnedOf(this, n); }
  readFold() { return readFold(this); }
  setFolded(on) { writeFold(this, on); }

  // --- one project --------------------------------------------------------------------

  // open shows a project's page (pid null: the list) and reads it.
  async open(pid, tab = 'board') {
    this.opened = pid == null ? null : +pid;
    this.opens++;
    this.tab = tab;
    this.form = null;
    this.taskForm = null;
    this.picker = null;
    this.draft = null;
    this.resbx = null;
    this.err = '';
    this.flash = '';
    this.route(this.opened);
    this.changed();
    if (this.opened != null) await this.refresh(this.opened);
  }

  // refresh reads the open project again: its view, tasks, and the tab's own data.
  async refresh(pid = this.opened) {
    if (pid == null) return;
    const api = projectApi(this.app, pid);
    try {
      const r = await api.get();
      const pv = { ...(r && r.project ? r.project : r), home: api.home };
      this.views.set(pid, pv);
      if (this.opened === pid) this.syncTick(pv);
      this.err = '';
    } catch (e) {
      if (e.status === 404 && this.opened === pid) { this.opened = null; this.route(null); this.err = 'It is gone, or not yours to see.'; this.changed(); return; }
      this.err = e.message;
    }
    const def = (this.views.get(pid) || {}).kind === 'team'; // a team project's definition has no tasks (they run in each member's space)
    await Promise.all([def ? null : this.tasks(pid), this.tab === 'settings' ? this.loadSettings(pid) : null]);
    this.changed();
  }

  // tasks reads a project's tasks (the board's; filter: q, mine). Only the
  // latest read's answer is kept: an older one (an event's read, a word
  // typed before) that arrives after it is dropped.
  async tasks(pid, filter = this.filter, more = false) {
    const cur = this.taskRows.get(pid) || { items: [], next: '', loading: false, err: '', seq: 0 };
    const seq = cur.seq = (cur.seq || 0) + 1;
    cur.loading = true;
    this.taskRows.set(pid, cur);
    try {
      const r = await projectApi(this.app, pid).tasks({ q: filter.q, mine: filter.mine, limit: 200, cursor: more ? cur.next : '' });
      if (seq !== cur.seq) return cur.items;
      cur.items = more ? [...cur.items, ...((r && r.items) || [])] : (r && r.items) || [];
      cur.next = (r && r.next) || '';
      cur.err = '';
    } catch (e) { if (seq !== cur.seq) return cur.items; cur.err = e.message; }
    cur.loading = false;
    this.changed();
    return cur.items;
  }

  // board(pid): the columns with their tasks.
  // While the project's workspace is made, the starter task's placeholder card is in Queued (display only).
  board(pid = this.opened) {
    const items = (this.taskRows.get(pid) || {}).items || [];
    const ph = placeholderTask((this.views.get(pid) || {}).workspace);
    return columns(ph ? [...items, ph] : items);
  }

  // tick: while the open project's workspace is made, repaint each second (its line counts the wait).
  syncTick(pv) {
    const on = !!pv && waiting(pv.workspace);
    if (on && !this.ticker) this.ticker = setInterval(() => { if (!waiting((this.views.get(this.opened) || {}).workspace)) this.syncTick(null); else this.changed(); }, 1000);
    else if (!on && this.ticker) { clearInterval(this.ticker); this.ticker = null; }
  }
  taskList(pid = this.opened) { return this.taskRows.get(pid) || { items: [], next: '', loading: false, err: '' }; }

  setFilter(f) { this.filter = { ...this.filter, ...f }; if (this.opened != null) this.tasks(this.opened); this.changed(); }

  showTab(tab) {
    this.tab = tab;
    this.draft = null;
    this.changed();
    if (tab === 'settings' && this.opened != null) this.loadSettings(this.opened);
  }

  async loadSettings(pid) {
    const api = projectApi(this.app, pid);
    await Promise.all([
      this.status(pid).catch(() => {}),
      sharable(this.find(pid)) ? api.members().then((m) => { this.membersOf.set(pid, m); }, () => {}) : null,
    ]);
    this.changed();
  }

  async status(pid) {
    const s = await projectApi(this.app, pid).status();
    this.statusOf.set(pid, s);
    this.changed();
    return s;
  }

  // act runs a page action: its refusal is said on the page (pj.err), and
  // the project is read again after it.
  async act(fn, pid = this.opened) {
    this.err = '';
    try {
      const r = await fn();
      if (pid != null) await this.refresh(pid);
      return r;
    } catch (e) { this.fail(e); return null; }
  }

  warm(pid = this.opened) { return this.act(() => projectApi(this.app, pid).warm(), pid); }

  // recreateSandbox: a new workspace sandbox on the same manager (its
  // defaults) — for one that is gone; force for one that is still there
  // (left as it is). {exists} when it is still there and force wasn't
  // said, {unsure} when its manager couldn't say: ask, then force. For a
  // project whose sandbox could not be made (status.workspace.failed) it is
  // the Retry: its sandbox job again, the same settings and clientId.
  async recreateSandbox(pid, force = false) {
    try {
      await projectApi(this.app, pid).recreateSandbox(force);
      await this.refresh(pid);
      await this.status(pid).catch(() => {});
      return { ok: true };
    } catch (e) {
      if (!force && e.refusal === 'exists') return { exists: e.message };
      if (!force && e.refusal === 'unavailable') return { unsure: e.message };
      this.fail(e);
      return { ok: false };
    }
  }

  // Recreate sandbox (Settings): one project's form at a time, resbx {pid, f, start, force, busy, err}
  // (model/project-resandbox.js; the views draw it with resandboxForm)
  openResandbox(pid) { return openResandbox(this, pid); }
  closeResandbox() { this.resbx = null; this.changed(); }
  setResandbox(k, v) { setResandbox(this, k, v); }
  submitResandbox(list) { return submitResandbox(this, list); }

  // patch: the owner's PATCH with the version the change was made at
  // (opts.version: a draft's or an input's, taken when the editing began;
  // else the version last read) — a stale one (412) reads the project again
  // and says so; nothing is overwritten.
  async patch(pid, body, opts = {}) {
    const pv = this.find(pid);
    try {
      const r = await projectApi(this.app, pid).patch({ version: opts.version ?? (pv ? pv.version : 0), ...body });
      if (r && r.project) this.views.set(pid, { ...r.project, home: projectHome(pid) });
      await this.load();
      return r;
    } catch (e) {
      if (e.status === 412) {
        await this.refresh(pid);
        const x = new Error('Someone changed it meanwhile: check it and save again');
        x.status = 412;
        throw x;
      }
      throw e;
    }
  }

  archive(pid, on = true) { return this.act(() => this.patch(pid, { state: on ? 'archived' : 'active' }), pid); }

  // remove deletes a project (the view confirmed): sandbox 'keep' | 'delete'.
  async remove(pid, sandbox = 'keep') {
    this.err = '';
    try {
      await projectApi(this.app, pid).remove(sandbox);
      this.gone.add(pid);
      this.list = this.list.filter((p) => p.id !== pid);
      this.views.delete(pid);
      if (this.opened === pid) { this.opened = null; this.route(null); }
      this.flash = 'The project is being deleted.';
      this.changed();
      this.load().catch(() => {});
      return true;
    } catch (e) { this.fail(e); return false; }
  }

  // --- the policy (settings) ----------------------------------------------------------

  // The draft keeps the version it was read at, the policy as read (base)
  // and the keys the owner changed: a save sends that version, so a change
  // someone made to the policy meanwhile (read in by a `project` event) is
  // never saved over. The version counts every change to the project — a
  // repo added, a setup script saved — so a newer version whose policy is
  // still the base is no conflict: the save goes at that version (read
  // again on a 412). On a real one the draft is made again from what was
  // read, with the owner's keys set on it — both changes shown, saved by
  // the next Save.
  editPolicy(pid = this.opened) {
    const pv = this.find(pid);
    const policy = (pv && pv.policy) || {};
    this.draft = { pid, version: pv ? pv.version : 0, policy: clone(policy), base: clone(policy), touched: new Map(), dirty: false, err: '', saved: false };
    this.changed();
  }
  setPolicy(path, value) {
    if (!this.draft) this.editPolicy();
    this.draft.policy = policySet(this.draft.policy, path, value);
    this.draft.touched.set(path, value);
    this.draft.dirty = true;
    this.draft.saved = false;
    this.changed();
  }
  async savePolicy() {
    const d = this.draft;
    if (!d) return;
    // a newer version read in whose policy is still the base: not a conflict
    const at = () => { const pv = this.find(d.pid); return pv && pv.version > d.version && samePolicy(pv.policy, d.base) ? pv.version : d.version; };
    const send = async (version) => {
      const r = await this.patch(d.pid, { policy: d.policy }, { version });
      const pv = (r && r.project) || this.find(d.pid);
      const policy = (pv && pv.policy) || d.policy;
      this.draft = { ...d, version: pv ? pv.version : version, base: clone(policy), touched: new Map(), dirty: false, err: '', saved: true };
    };
    try {
      try {
        await send(at());
      } catch (e) {
        // the 412 read the project again (patch): the version moved without the policy changing → once more at it
        const v = at();
        if (e.status !== 412 || this.draft !== d || v === d.version) throw e;
        await send(v);
      }
    } catch (e) {
      if (e.status === 412 && this.draft === d) {
        const pv = this.find(d.pid);
        const base = (pv && pv.policy) || {};
        let policy = clone(base);
        for (const [path, v] of d.touched) policy = policySet(policy, path, v);
        this.draft = { ...d, version: pv ? pv.version : d.version, policy, base: clone(base), err: 'Someone else changed it too: check both changes and save again' };
      } else d.err = e.message;
    }
    this.changed();
  }

  // rename, share: version — the one the person's input began at.
  rename(pid, name, version) { return this.act(() => this.patch(pid, { name }, { version }), pid); }
  share(pid, visibility, teamRole, version) { return this.act(() => this.patch(pid, { visibility, teamRole }, { version }), pid); }

  // --- members --------------------------------------------------------------------------

  async addMember(pid, user, role = 'participant') {
    if (!String(user || '').trim()) return;
    await this.act(async () => { this.membersOf.set(pid, await projectApi(this.app, pid).addMember(user.trim(), role)); }, pid);
  }
  async removeMember(pid, user) {
    await this.act(async () => {
      await projectApi(this.app, pid).removeMember(user);
      this.membersOf.set(pid, await projectApi(this.app, pid).members());
    }, pid);
  }

  // --- repos ------------------------------------------------------------------------------

  addRepo(pid, repo, setup = '') { return this.act(() => projectApi(this.app, pid).addRepo({ repo, ...(setup ? { setup } : {}) }), pid); }
  setSetup(pid, slug, setup) { return this.act(() => projectApi(this.app, pid).patchRepo(slug, { setup }), pid); }
  setCheckout(pid, slug, checkout) { return this.act(() => projectApi(this.app, pid).patchRepo(slug, { checkout }), pid); }
  // removeRepo: 409 `busy` while open tasks use it — the view asks, then
  // force; any other refusal is said.
  async removeRepo(pid, slug, force = false) {
    try {
      await projectApi(this.app, pid).removeRepo(slug, force);
      await this.refresh(pid);
      return { ok: true };
    } catch (e) {
      if (e.status === 409 && e.refusal === 'busy' && !force) return { busy: e.message };
      this.fail(e);
      return { ok: false };
    }
  }

  // --- tasks ------------------------------------------------------------------------------

  newTask() {
    const pv = this.view();
    const all = ((pv && pv.repos) || []).map((r) => r.slug);
    this.taskForm = { text: '', title: '', size: 'small', deliver: 'pr', agent: '', repos: [...all], err: '', busy: false, all };
    this.picker = null;
    this.changed();
  }
  setTask(k, v) { if (this.taskForm) { this.taskForm[k] = v; this.changed(); } }
  // fillTask: New task filled in with a done task's follow-up (D272: the backend's 409 `cleaned`
  // names it — its workspace is gone, so a new task does the work, its answer attached)
  fillTask(fu) {
    if (!this.taskForm) this.newTask();
    const f = this.taskForm;
    const want = Array.isArray(fu && fu.repos) ? fu.repos : [];
    const repos = f.all.length ? f.all.filter((s) => want.includes(s)) : [...want];
    Object.assign(f, { title: String((fu && fu.title) || ''), text: String((fu && fu.text) || ''), deliver: fu && fu.deliver === 'answer' ? 'answer' : 'pr',
      size: fu && fu.size === 'big' ? 'big' : 'small', repos: repos.length ? repos : [...f.all] });
    if (!f.all.length) f.all = [...f.repos];
    this.flash = 'A follow-up task: the answer so far is attached';
    this.changed();
  }
  closeTask() { this.taskForm = null; this.changed(); }

  // specOf: the form as a TaskSpec — the agent a coding agent's id ('' the
  // policy's engine: agentChoices), repos only when some are left out.
  specOf(f) {
    const spec = { text: f.text.trim() };
    if (f.title.trim()) spec.title = f.title.trim();
    if (f.size === 'big') spec.size = 'big';
    if (f.deliver === 'answer') spec.deliver = 'answer'; // D272: its answer, no pull request
    if (f.agent) spec.agent = { provider: f.agent };
    if (f.repos.length && f.repos.length < (f.all || []).length) spec.repos = [...f.repos];
    return spec;
  }

  // createTask: POST /projects/{pid}/tasks — {task, run}.
  async createTask(pid, spec) {
    const r = await projectApi(this.app, pid).createTask(spec);
    await this.tasks(pid);
    this.load().catch(() => {});
    return r;
  }

  async submitTask() {
    const f = this.taskForm, pid = this.opened;
    if (!f || pid == null) return null;
    if (!f.text.trim()) { f.err = 'Say what to do.'; this.changed(); return null; }
    if (f.all.length && !f.repos.length) { f.err = 'Pick a repo to work in.'; this.changed(); return null; }
    f.busy = true; f.err = '';
    this.changed();
    try {
      const r = await this.createTask(pid, this.specOf(f));
      this.taskForm = null;
      this.flash = `Task #${r && r.task ? r.task.n : '?'} made.`;
      this.changed();
      return r;
    } catch (e) { f.err = e.message; f.busy = false; this.changed(); return null; }
  }

  cancelTask(pid, n, reason = '') { return this.act(() => projectApi(this.app, pid).cancel(n, reason), pid); }

  // settleTask: the person settles task run's rest (D272) — 'done', or 'open' a done task again
  settleTask(pid, runId, state) { return this.act(() => taskApi(runId).settle(state), pid); }
  // backToWork: Back to work on done task run — {opened: true}; or, its workspace cleaned up (the
  // backend's 409 `cleaned`), {followUp}: a new task's form, its answer attached (fillTask); null
  // when refused otherwise (said: pj.err)
  async backToWork(pid, runId) {
    try {
      await taskApi(runId).settle('open');
      this.rereadTask(runId);
      if (pid != null) await this.refresh(pid);
      return { opened: true };
    } catch (e) {
      if (e.refusal === 'cleaned' && e.data && e.data.followUp) return { followUp: e.data.followUp };
      this.fail(e);
      return null;
    }
  }

  // --- issues (the batch picker) -------------------------------------------------------------

  openPicker() {
    const pv = this.view();
    const repos = (pv && pv.repos) || [];
    this.picker = { repo: repos[0] ? repos[0].repo : '', q: '', state: 'open', items: [], next: '', picked: new Map(), loading: false, err: '', size: 'small', agent: '', result: null };
    this.taskForm = null;
    this.changed();
    return this.searchIssues();
  }
  closePicker() { this.picker = null; this.changed(); }
  setPicker(k, v) { if (this.picker) { this.picker[k] = v; this.changed(); } }

  // issues(pid, q): one page of a project repo's issues (bodies clipped and untrusted).
  issues(pid, q) { return projectApi(this.app, pid).issues(q); }

  async searchIssues(more = false) {
    const p = this.picker;
    if (!p || this.opened == null) return;
    const seq = p.seq = (p.seq || 0) + 1; // only the latest search's answer is kept
    p.loading = true; p.err = '';
    this.changed();
    try {
      const r = await this.issues(this.opened, { repo: p.repo, q: p.q, state: p.state, cursor: more ? p.next : '' });
      if (seq !== p.seq) return;
      const items = ((r && r.items) || []).map((i) => ({ ...i, repo: p.repo }));
      p.items = more ? [...p.items, ...items] : items;
      p.next = (r && r.next) || '';
    } catch (e) { if (seq !== p.seq) return; p.err = e.message; }
    p.loading = false;
    this.changed();
  }

  togglePick(issue) {
    const p = this.picker;
    if (!p) return;
    const k = `${issue.repo}#${issue.number}`;
    if (p.picked.has(k)) p.picked.delete(k);
    else if (p.picked.size < 20) p.picked.set(k, { repo: issue.repo, number: issue.number });
    this.changed();
  }

  // batch: POST /projects/{pid}/tasks/batch — a task per issue (≤ 20).
  async batch(pid, issues, opts = {}) {
    const body = { issues };
    if (opts.size === 'big') body.size = 'big';
    if (opts.agent) body.agent = { provider: opts.agent };
    if (opts.text) body.text = opts.text;
    const r = await projectApi(this.app, pid).batch(body);
    await this.tasks(pid);
    this.load().catch(() => {});
    return r;
  }

  async submitBatch() {
    const p = this.picker, pid = this.opened;
    if (!p || pid == null || !p.picked.size) return null;
    p.loading = true; p.err = '';
    this.changed();
    try {
      const r = await this.batch(pid, [...p.picked.values()], { size: p.size, agent: p.agent });
      const made = (r && r.tasks) || [], errs = (r && r.errors) || [];
      if (!errs.length) this.picker = null;
      else { p.result = { made: made.length, errors: errs }; p.loading = false; p.picked = new Map(); }
      this.flash = `${made.length} task${made.length === 1 ? '' : 's'} made${errs.length ? `, ${errs.length} refused` : ''}.`;
      this.changed();
      return r;
    } catch (e) { p.err = e.message; p.loading = false; this.changed(); return null; }
  }

  // --- a task conversation ----------------------------------------------------------------------

  // taskView: the open conversation's TaskView read again (a `project`
  // event about its task), into the held view.
  async rereadTask(runId) {
    try {
      const t = await taskApi(runId).get();
      const v = this.app.session.views.get(runId);
      if (v) { v.projectTask = t; this.app.session.changed(); }
    } catch (e) {
      const v = this.app.session.views.get(runId);
      if (v && e.status === 404) { v.projectTask = null; this.app.session.changed(); }
    }
  }

  // prRouteAt(home): does that backend have "Open PR" (P2's route)? null
  // until known; asked once per home, without opening anything.
  prRouteAt(home, runId) {
    if (this.prRoute.has(home)) return this.prRoute.get(home);
    this.prRoute.set(home, null);
    taskApi(runId).prProbe().then((yes) => { this.prRoute.set(home, yes); this.changed(); this.app.session.changed(); });
    return null;
  }

  async taskAction(runId, what, opts) {
    const api = taskApi(runId);
    try {
      const r = await api[what](opts);
      this.rereadTask(runId);
      return r;
    } catch (e) {
      // a route this backend lacks answers the mux's plain 404, a refusal of the route a JSON one
      if (what === 'pr' && e.status === 404 && !(e.data && typeof e.data === 'object')) { this.prRoute.set(api.home, false); this.app.session.changed(); }
      throw e;
    }
  }

  // --- the new-project form ------------------------------------------------------------------------

  // At a partitioned agent's global instance the form makes a team project's definition: shared
  // with the team at once (or with the members added next), its seed sandbox optional. The form is a
  // wizard (model/project-wizard.js): step is the one shown; the name follows the first repo while
  // it is the one the repos gave it (autoName) or empty; starter is the Get started step's choices, both on.
  async newProject() {
    this.opened = null;
    this.route(null);
    const team = partitionState() === 'global';
    this.form = { name: '', autoName: '', scm: '', repos: [], q: '', results: [], next: '', loading: false, err: '', busy: false, step: 'code',
      sandbox: { mode: team ? 'none' : 'new', ref: '', provider: '', image: '', size: '', egress: '' },
      policy: { maxTasks: 3, autoPR: 'off', engine: 'auto', harness: '', as: '', dream: true },
      share: { visibility: team ? 'team' : 'private', teamRole: 'viewer' }, starter: { build: true, wiki: true } };
    this.changed();
    this.probeWiki();
    await this.providers();
    const f = this.form;
    if (f && !f.scm) { const p = this.usableProviders()[0]; if (p) f.scm = p.scm; }
    this.changed();
    if (f && f.scm) this.searchRepos();
  }
  closeForm() { clearTimeout(this.qTimer); this.form = null; this.changed(); }
  setForm(k, v) { if (this.form) { this.form[k] = v; this.changed(); } }
  setFormPart(part, k, v) { if (this.form) { this.form[part] = { ...this.form[part], [k]: v }; this.changed(); } }
  setFormName(v) { if (this.form) { this.form.name = v; this.changed(); } }
  // formStep: show the wizard's step key (the one before it that applies, when it doesn't).
  formStep(key) { const f = this.form; if (f) { f.step = stepAt(f, key); f.err = ''; this.changed(); } }

  // probeWiki: has this backend the project wiki — GET /projects/0/wiki answers a 404 with a body
  // (no such project) where the route is, the mux's plain 404 where it isn't. Asked once.
  async probeWiki() {
    if (this.wikiRoute !== null || this.probing) return this.wikiRoute;
    this.probing = true;
    try { await projCall('', '/projects/0/wiki'); this.wikiRoute = true; } catch (e) {
      this.wikiRoute = !(e.status === 404 && !(e.data && typeof e.data === 'object'));
    }
    this.probing = false;
    this.changed();
    return this.wikiRoute;
  }
  // starterOffer: what the form's starter work may be here (model/project-wizard.js).
  starterOffer(f = this.form) { return starterOffer(f, { wiki: this.wikiRoute, classes: this.app.classes }); }

  // providers: GET /projects/scm, as this page's home sees them (cached; fresh to read again).
  async providers(fresh = false) {
    if (this.scm && !fresh) return this.scm;
    try { const r = await scmApi('').providers(); this.scm = { providers: (r && r.providers) || [], error: '' }; } catch (e) {
      this.scm = { providers: [], error: e.status === 404 ? 'This agent has no scm slot yet.' : e.message };
    }
    this.changed();
    return this.scm;
  }
  usableProviders() { return ((this.scm && this.scm.providers) || []).filter((p) => !p.error); }
  provider(scm) { return ((this.scm && this.scm.providers) || []).find((p) => p.scm === scm) || null; }

  // searchRepos: the repos you can name through the form's provider (GET /projects/scm/repos).
  async searchRepos(more = false) {
    const f = this.form;
    if (!f || !f.scm) return;
    const seq = f.seq = (f.seq || 0) + 1; // only the latest search's answer is kept
    f.loading = true; f.err = '';
    this.changed();
    try {
      const r = await scmApi('').repos(f.scm, f.q, more ? f.next : '');
      if (seq !== f.seq) return;
      const items = (r && r.items) || [];
      f.results = more ? [...f.results, ...items] : items;
      f.next = (r && r.next) || '';
    } catch (e) {
      if (seq !== f.seq) return;
      f.err = e.refusal === 'signin' ? 'Sign in to the provider to see your repos' : e.message; f.refusal = e.refusal || ''; }
    f.loading = false;
    this.changed();
  }
  // setRepoQuery: the picker's words — searched 250 ms after the last keystroke (searchRepos keeps
  // the latest answer only).
  setRepoQuery(q) {
    const f = this.form;
    if (!f) return;
    f.q = q;
    clearTimeout(this.qTimer);
    this.qTimer = setTimeout(() => { if (this.form === f) this.searchRepos(); }, 250);
    this.changed();
  }
  addFormRepo(repo) {
    const f = this.form;
    if (!f || !repo || f.repos.some((r) => r.repo === repo)) return;
    f.repos = [...f.repos, { repo, setup: '' }];
    nameAfterRepo(f);
    this.changed();
  }
  dropFormRepo(repo) {
    const f = this.form;
    if (!f) return;
    f.repos = f.repos.filter((r) => r.repo !== repo);
    nameAfterRepo(f);
    this.changed();
  }
  setFormSetup(repo, setup) { if (this.form) { this.form.repos = this.form.repos.map((r) => (r.repo === repo ? { ...r, setup } : r)); this.changed(); } }

  // formBody: the form as POST /projects' body, or {error} saying what is missing.
  formBody(f = this.form) {
    if (!f) return { error: 'no form' };
    if (!f.name.trim()) return { error: 'Name the project.' };
    if (!f.scm) return { error: 'Pick a provider.' };
    if (!f.repos.length) return { error: 'Add a repo.' };
    const state = partitionState();
    const team = state === 'global'; // a partitioned agent's global instance holds team definitions only
    const sb = f.sandbox;
    let sandbox;
    if (sb.mode === 'pick') {
      if (!sb.ref) return { error: 'Pick a sandbox, or make a new one.' };
      sandbox = { ref: sb.ref };
    } else if (sb.mode === 'none' && team) {
      sandbox = undefined; // a team definition's seed sandbox is optional
    } else {
      if (!sb.provider) return { error: 'No sandbox manager bound.' };
      sandbox = { new: { provider: sb.provider, ...(sb.image ? { image: sb.image } : {}), ...(sb.size ? { size: sb.size } : {}), ...(sb.egress ? { egress: sb.egress } : {}) } };
    }
    const policy = { maxTasks: Number(f.policy.maxTasks) || 3, autoPR: f.policy.autoPR || 'off', engine: f.policy.engine || 'auto' };
    if (f.policy.harness) policy.harness = f.policy.harness;
    if (f.policy.as) policy.as = f.policy.as;
    if (f.policy.dream === false) policy.dream = false; // on by default (the backend's)
    const body = { name: f.name.trim(), scm: f.scm, repos: f.repos.map((r) => ({ repo: r.repo, ...(r.setup.trim() ? { setup: r.setup } : {}) })), ...(sandbox ? { sandbox } : {}), policy };
    const starter = f.starter && starterBody(f, this.starterOffer(f));
    if (starter) body.starter = starter;
    const shared = { visibility: f.share.visibility === 'team' ? 'team' : 'private', teamRole: f.share.teamRole === 'participant' ? 'participant' : 'viewer', members: [] };
    if (team) { body.kind = 'team'; body.share = shared; } // a person there must send share; private: only the members added next
    else if (state === 'legacy' && f.share.visibility === 'team') body.share = shared;
    return { body };
  }

  // create: POST /projects, then its page.
  async create(body) {
    const r = await createProject(body.kind === 'team' && twoHomes() ? 'global' : '', body);
    await this.load();
    return r;
  }

  async saveProject() {
    const f = this.form;
    const { body, error } = this.formBody(f);
    if (error) { f.err = error; this.changed(); return null; }
    f.busy = true; f.err = '';
    this.changed();
    try {
      const r = await this.create(body);
      this.form = null;
      if (r && r.project) await this.open(r.project.id);
      if (body.starter && r && !r.starter) { this.flash = 'This agent\'s backend is older: make task #1 yourself'; this.changed(); }
      return r;
    } catch (e) { f.err = e.message; f.busy = false; this.changed(); return null; }
  }

  // --- signing in to a provider (the person's own, in their partition) ---------------------------

  signinOf(scm) { return this.signins.get(scm) || null; }

  // signinState: GET /projects/scm/signin. A pending one (a parked task's, one started elsewhere)
  // is followed; an answer that comes after a sign-in was started or forgotten meanwhile changes nothing.
  async signinState(scm) {
    const gen = this.pollGen.get(scm) || 0;
    const s = await scmApi('').signin(scm).catch((e) => ({ state: 'none', err: e.message }));
    if ((this.pollGen.get(scm) || 0) !== gen) return this.signins.get(scm);
    if (s && s.state === 'pending' && s.signin && s.signin.pollId) {
      if (this.following.get(scm) === s.signin.pollId) this.signins.set(scm, { ...s, pollId: s.signin.pollId });
      else this.pollSignin(scm, s.signin);
    } else this.signins.set(scm, s);
    this.changed();
    return this.signins.get(scm);
  }

  // signin starts the device flow ({state: pending, signin: {url, userCode, pollId, intervalMs}})
  // and polls until it is done, denied or expired. A sign-in being followed
  // (a parked task's) is let go only once the new one started: a failed start keeps it, its error said.
  // Starts are numbered apart from polls: of two that overlap (a double click) only the later one's
  // answer counts — the provider keeps one pending flow, the later.
  async signin(scm) {
    const gen = this.pollGen.get(scm) || 0;
    const start = (this.startGen.get(scm) || 0) + 1;
    this.startGen.set(scm, start);
    const s = await scmApi('').startSignin(scm).catch((e) => ({ state: 'error', err: e.message }));
    if (this.startGen.get(scm) !== start) return s; // a later start owns the card
    if ((this.pollGen.get(scm) || 0) !== gen) return s; // another sign-in, or Forget, meanwhile
    const cur = this.following.has(scm) && this.signins.get(scm);
    if (s.state === 'error' && cur) { this.signins.set(scm, { ...cur, err: s.err }); this.changed(); return s; }
    this.stopPoll(scm);
    this.signins.set(scm, s && s.signin ? { ...s, pollId: s.signin.pollId } : s);
    this.changed();
    if (s.state === 'pending' && s.signin) this.pollSignin(scm, s.signin);
    return s;
  }

  // stopPoll ends scm's sign-in poll — its timer, and an answer on its way (polls are
  // numbered: an earlier one's tick neither writes nor goes on) — and returns the new number.
  stopPoll(scm) {
    clearTimeout(this.polls.get(scm));
    this.polls.delete(scm); this.following.delete(scm);
    this.pollGen.set(scm, (this.pollGen.get(scm) || 0) + 1);
    return this.pollGen.get(scm);
  }

  // pollSignin follows one sign-in (si.pollId) until it is done, denied or expired. The state it
  // keeps names that pollId — a `done` of an earlier sign-in never counts for this one — and an error
  // of the poll itself is tried again, later each time (5 s doubling to a minute; after 8 in a row it
  // stops, state 'error', and the card offers Check again).
  pollSignin(scm, si) {
    const gen = this.stopPoll(scm);
    const pollId = si.pollId; this.following.set(scm, pollId);
    const cur = this.signins.get(scm);
    if (!cur || cur.pollId !== pollId) this.signins.set(scm, { state: 'pending', signin: si, pollId });
    let fails = 0;
    const every = () => Math.max(1000, si.intervalMs || 5000);
    const live = () => this.pollGen.get(scm) === gen;
    const end = () => { this.polls.delete(scm); this.following.delete(scm); };
    const tick = async () => {
      let s;
      try { s = await scmApi('').pollSignin(scm, pollId); fails = 0; } catch (e) {
        if (!live()) return;
        fails++;
        const giveUp = fails >= 8;
        this.signins.set(scm, { state: giveUp ? 'error' : 'pending', signin: si, pollId, err: e.message });
        this.changed();
        if (giveUp) end();
        else this.polls.set(scm, setTimeout(tick, Math.min(60e3, 5000 * 2 ** (fails - 1))));
        return;
      }
      if (!live()) return;
      const keep = s.state === 'pending' ? { ...s, signin: s.signin || si, pollId } : { ...s, pollId };
      this.signins.set(scm, keep);
      this.changed();
      if (s.state === 'pending') this.polls.set(scm, setTimeout(tick, Math.max(1000, s.retryAfterMs || every())));
      else {
        end();
        if (s.state === 'done') { this.providers(true); if (this.form && this.form.scm === scm) this.searchRepos(); }
      }
    };
    this.polls.set(scm, setTimeout(tick, every()));
  }

  // forget: DELETE /projects/scm/signin — every credential of your projects is scrubbed first.
  async forget(scm) {
    const gen = this.stopPoll(scm);
    try { await scmApi('').forget(scm); if (this.pollGen.get(scm) === gen) this.signins.set(scm, { state: 'none' }); this.providers(true); } catch (e) { this.fail(e); }
    this.changed();
  }

  // pending, accept: a membership's changed definition (team projects, U2's surface).
  pending(pid) { return projectApi(this.app, pid).pending(); }
  async accept(pid, hash) { const r = await projectApi(this.app, pid).accept(hash); await this.refresh(pid); return r; }

  // --- the stream ---------------------------------------------------------------------------------------

  // take sees every stream event: a `project` event marks its project
  // dirty, and what shows it is read again 250 ms later (coalesced).
  take(ev) {
    const d = (ev && ev.data) || {};
    if (ev && ev.type === 'run' && ev.run === ev.root && d.origin === 'project') { // what a task's conversation is at, as its row says it
      const t = this.taskList(+d.originId).items.find((x) => x.run === ev.run);
      if (t && (t.now || '') !== (d.now || '')) { t.now = d.now || ''; this.changed(); }
      return;
    }
    if (!ev || ev.type !== 'project') return;
    const pid = +d.id;
    if (!pid) return;
    if (d.change === 'deleted') {
      this.gone.add(pid);
      this.list = this.list.filter((p) => p.id !== pid);
      this.views.delete(pid);
      this.taskRows.delete(pid);
      if (this.opened === pid) { this.opened = null; this.route(null); this.flash = 'That project was deleted.'; }
      this.changed();
      return;
    }
    const v = this.app.session && this.app.session.current && this.app.session.current();
    if (v && v.project && +v.project.id === pid && v.projectTask && (d.n == null || +d.n === +v.projectTask.n)) this.dirty.add(`task:${v.run.id}`);
    this.dirty.add(pid);
    if (!this.timer) this.timer = setTimeout(() => this.flush(), 250);
  }

  async flush() {
    this.timer = null;
    const dirty = [...this.dirty];
    this.dirty.clear();
    const jobs = [this.load().catch(() => {})];
    for (const k of dirty) {
      if (typeof k === 'string' && k.startsWith('task:')) jobs.push(this.rereadTask(+k.slice(5)));
      else if (k === this.opened && this.app.page === 'projects') jobs.push(this.refresh(k));
    }
    await Promise.all(jobs);
  }

  // column of a task, for a view that holds one (re-exported for both views).
  columnOf(t) { return columnOf(t); }
}
