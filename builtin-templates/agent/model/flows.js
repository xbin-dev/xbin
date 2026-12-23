// model/flows.js — the workflows of the conversations held (D411): a script
// that runs many agents is a run of its own (`runs.engine` "workflow"), the
// child of the call that started it, and what a person watches of it is one
// JSON, its view (API.md "Workflows"): GET /runs/{id}/workflow — the detail:
// its agents' answers, its script and arguments with it — and the stream's
// `workflow` events, the same without those. (Not the run tree, which this
// tile's files called "the workflow pane" before there were any:
// workflow.js, native/tools.js.)
//
// Flows holds a view per workflow, by its run id, and answers what a card
// asks (chat-kit.js on the web, native/flow.js in the app): the fold
// (model/fold.js) puts the view on the block of the call that started it.
//
// The words and figures of a view are xbind's (/vendor/chat/workflow-model.js,
// chat kit revision 13), so every surface says the same; an instance may run
// on an older xbind, which has none: then nothing is read, no block carries a
// view, and the call is drawn as the call it is.
import { runApi as api } from './home-api.js';
import { fold, FoldCache } from './fold.js';

let kit = null;
let asked = null;
/** loadFlowKit(load): ask once for xbind's words for a workflow (load: a test's). */
export const loadFlowKit = (load = () => import('/vendor/chat/workflow-model.js')) => (asked ||= load().then((m) => (kit = m), () => (kit = null)));
/** flowKit(): /vendor/chat/workflow-model.js once it is here, else null (an xbind before chat kit revision 13). */
export const flowKit = () => kit;

const SETTLED = new Set(['done', 'failed', 'reused']);
const agentsOf = (v) => ((v && v.phases) || []).flatMap((p) => (p && p.agents) || []);
// how many of its agents have answered, and whether it is over: a detail read at this count has every answer there is
const readAt = (v) => `${agentsOf(v).filter((a) => SETTLED.has(a.state)).length}:${v.state}`;
// the detail as a card reads it: an agent that has settled has an answer, '' when it gave none
const answered = (v) => ({ ...v, phases: (v.phases || []).map((p) => ({ ...p, agents: (p.agents || []).map((a) => (SETTLED.has(a.state) && a.answer == null ? { ...a, answer: '' } : a)) })) });

export class Flows {
  /** @param session model/session.js's: its views, its Failures, changed() */
  constructor(session) {
    this.s = session;
    this.views = new Map();   // a workflow's run id → its view
    this.runs = new Map();    // one of their agents' run id → the workflow's
    this.at = new Map();      // …run id → readAt of the detail last read
    this.seen = new Map();    // …run id → how many events of it came
    this.loading = new Set();
    this.caches = new Map();  // an agent's run → its FoldCache (blocks)
    this.scanned = null;      // the list of blocks last looked through for workflows not held
    this.rev = 0;             // moves when what a card shows beside its block did (a transcript read, a request)
    loadFlowKit().then((k) => { if (k) this.s.changed(); });
  }

  /** view(id): a workflow's view as it is held, or null. */
  view(id) { return (kit && this.views.get(id)) || null; }

  /** line(v): a workflow that runs, for the line under the chat: "Workflow review: 7 of 14 agents, 1 failed". */
  line(v) {
    const t = kit.totalsOf(v);
    return `Workflow ${v.name || ''}: ${[`${t.done} of ${t.total} agents`, t.failed ? `${t.failed} failed` : '', t.waiting ? `${t.waiting} waiting for you` : ''].filter(Boolean).join(', ')}`;
  }

  hold(id, v) {
    this.views.set(id, v);
    for (const a of agentsOf(v)) if (a.run) this.runs.set(a.run, id);
    this.rev++;
  }

  /** event(ev): the stream's `workflow` event ({run, view}): it says the whole of it but the answers, the script, the arguments. */
  event(ev) {
    const d = ev.data || {}, v = d.view || d, id = Number(d.run || v.id || ev.run);
    if (!kit || !id || !v || !Array.isArray(v.phases)) return;
    this.seen.set(id, (this.seen.get(id) || 0) + 1);
    this.hold(id, kit.mergeDetail(this.views.get(id), v));
  }

  /** touch(ev): another event of the stream: a card is drawn again when it is of one of its agents'. */
  touch(ev) {
    const id = ev.type === 'link' ? (ev.data || {}).childId : ev.run;
    if (this.runs.has(id) && (ev.type === 'run' || ev.type === 'link' || this.s.views.has(id))) this.rev++;
    // it is over by its link and not by its view (the last event was missed): read
    const v = ev.type === 'link' && this.views.get(id);
    if (v && v.state === 'running' && ev.data.state && ev.data.state !== 'running') this.load(id);
  }

  /** want(blocks): the workflows among a conversation's blocks that aren't held yet are read. */
  want(blocks) {
    if (!kit || !blocks || blocks === this.scanned) return;
    this.scanned = blocks;
    for (const b of blocks) if (b.flow && b.childId && !this.views.has(b.childId)) this.load(b.childId);
  }

  /**
   * load(id, again): read a workflow's detail. Asked at every paint while a
   * card lacks an answer: one read at a time, none when the last one had
   * all there was, and after one that failed not before a while
   * (session.js Failures) — or at once, again (Retry).
   */
  load(id, again = false) {
    const f = this.s.failed, key = 'flow:' + id;
    if (again) f.clear(key);
    const had = this.views.get(id);
    if (!kit || !id || this.loading.has(id) || !f.due(key) || (had && this.at.get(id) === readAt(had))) return;
    this.loading.add(id);
    const before = this.seen.get(id) || 0;
    api(`/runs/${id}/workflow`).then((d) => {
      f.clear(key);
      const v = answered(d), live = (this.seen.get(id) || 0) !== before && this.views.get(id);
      this.at.set(id, readAt(d));
      this.hold(id, live ? kit.mergeDetail(v, live) : v); // (an event that came meanwhile is newer than what was read)
    }).catch((e) => f.fail(key, e)).finally(() => { this.loading.delete(id); this.rev++; this.s.changed(); });
  }

  /** why(id): why its detail could not be read ('' no error). */
  why(id) { return this.s.failed.why('flow:' + id); }

  /** reload(): the stream could not replay what was missed: what is held is read again. */
  reload() { this.at.clear(); for (const id of this.views.keys()) this.load(id, true); }

  drop(id) { this.views.delete(id); this.at.delete(id); this.scanned = null; }

  /** blocks(run): one of its agents' transcript as blocks, as a subagent's card shows its child's; null: not read (Session.loadChild). */
  blocks(run) {
    const v = this.s.merged(run);
    if (!v) return null;
    let c = this.caches.get(run);
    if (!c) { if (this.caches.size > 8) this.caches.delete(this.caches.keys().next().value); this.caches.set(run, (c = new FoldCache())); }
    return fold(v, (x) => this.s.merged(x), 1, c);
  }

  /** waits(run): the run of an agent that waits for its person's approval, or null. */
  waits(run) {
    const r = this.s.runs.get(run);
    return r && r.status === 'waiting_input' && r.pendingState && r.pendingState.kind === 'approval' ? r : null;
  }
}
