// native/ci.js — CI in the native view (API-projects.md §CI in the
// conversation), the web's ci-dock.js and ci-cards.js with the app's
// primitives, over the same model (app.ci, model/ci.js; the list
// model/checks.js):
//
//   checksTpl(run, s)  a branch's checks in one list, for a task's own screen
//                (native/project-task.js) and the 'ci' {root} screen: what
//                failed, what runs (the step it is at, its time), what waits;
//                what passed is one line that opens. A tap opens a job, a
//                check's notes, or its page; what failed can be run again, as
//                you (a person's, confirmed)
//   'ci' {root}  the checks of everything a conversation watches: a part per
//                branch, stop watching, "Watch CI for…"
//   dock         one row on the Coding agents screen, opening it. Its badge
//                rides that screen's button (no toolbar item of its own)
//   'ci-job'     a job: why it failed (its notes), its log (plain text; from
//                its end, Earlier; the screen's search lists the matching
//                lines; Follow re-reads every 5 s while a job runs where the
//                platform serves partial logs), its steps — a job still
//                running where logs come once it ends: its steps and the live
//                log's link
//   'ci-annotations'  a check's notes: path:line, title, message
//   'ci-watch'   "Watch CI for…": a repo and a branch or a PR number
//   childStatus  a coding agent card's CI words (what it pushed)
//   card         a project task's CI words
//   end          outcome cards at the transcript's end (Open logs, Dismiss)
//   menu         "Watch CI for…" in a conversation's ⋯ (when you may)
//
// What a build printed is untrusted: drawn with `text` and `code` (verbatim,
// never markup); only https links open, through the app.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ui, ctx, push, top, fail, guard, when } from './ui.js';
import { chipWords, elapsed } from '../model/ci.js';
import { checkList, checksHead } from '../model/checks.js';
import { rev, toast } from './caps.js';
import { isHttps } from '../model/terminals.js';

const TONE = { ok: 'ok', bad: 'danger', warn: 'warn', run: 'accent', idle: 'muted' };
const ICON = { ok: 'check-circle', bad: 'error', warn: 'warning', run: 'clock', idle: 'circle' }; // a state's glyph (D184), its words the row's
const rootOf = (v) => (v && v.run ? v.run.rootId || v.run.id : null);
const read = new Set(); // conversations read once on opening
const childTpls = new Map(); // a child's CI words → their template
const open = (url) => { if (isHttps(url)) Promise.resolve().then(() => globalThis.xbin.native.open(url)).catch((e) => fail(e)); };

ext.register({
  dock(v) {
    const app = ctx.app;
    const root = rootOf(v);
    if (!app || root == null || (!app.ci.chip(root) && !app.ci.view(root))) return null;
    const c = app.ci.chip(root);
    return { key: 'ci', title: 'CI', badge: c ? c.text : '', tpl: () => dockTpl(root) };
  },
  toolbar(v) { liveFor(v); return null; },
  childStatus(r) {
    const app = ctx.app;
    const c = app && r && r.id ? app.ci.child(r.rootId || r.id, r.id) : null;
    if (!c) return null;
    const key = `${c.tone}|${c.text}|${c.title}`; // the same words, the same template: the card's memo keeps it (native/harness-child.js)
    if (!childTpls.has(key)) childTpls.set(key, html`<text style="footnote" tone=${TONE[c.tone] || nothing}>${`${c.text}: ${c.title}`}</text>`);
    return childTpls.get(key);
  },
  card(task) {
    if (!task || !task.ci) return null;
    return chipWords(task.ci, Date.now()).text;
  },
  end(v) {
    const app = ctx.app;
    const r = v && v.run;
    if (!app || !r || (r.status === 'waiting_input' && (r.pendingState || {}).harness)) return null; // a coding agent's park is its own
    const root = rootOf(v);
    const cards = app.ci.cards(root);
    if (!cards.length) return null;
    return repeat(cards, (c) => c.key, (c) => html`<message role="system" text=${c.text} @tap=${() => openJob(root, c)}>
      <actions>
        <button icon="terminal" @tap=${() => openJob(root, c)}>${c.job ? 'Open logs' : 'Open CI'}</button>
        <button icon="xmark" @tap=${() => app.ci.dismiss(c.key)}>Dismiss</button>
      </actions>
    </message>`);
  },
  menu(v) {
    const root = rootOf(v);
    if (!ctx.app || root == null || !ctx.app.ci.canWatch(root)) return null;
    return html`<button icon="eye" @tap=${() => push({ kind: 'ci-watch', root, repo: '', ref: '', err: '' })}>Watch CI for…</button>`;
  },
  screen(s) {
    if (s.kind === 'ci') return checksScreen(s);
    if (s.kind === 'ci-job') return jobScreen(s);
    if (s.kind === 'ci-annotations') return notesScreen(s);
    if (s.kind === 'ci-watch') return watchScreen(s);
    return null;
  },
});

// liveFor: the conversation's CI read once when it opens; re-read every 15 s
// while its Coding agents screen (or a job of it) is shown and anything is not completed;
// at home (no conversation: the list, a page) nothing is
let homeWired = false;
function liveFor(v) {
  const app = ctx.app;
  const root = rootOf(v);
  if (!app) return;
  // back to the list draws no conversation's toolbar: the model going home stops it
  if (!homeWired) { homeWired = true; app.on('home', () => app.ci.live(null, false)); }
  if (root == null) { app.ci.live(null, false); return; }
  if (!read.has(root) && !app.ci.view(root) && app.ci.chip(root)) { read.add(root); app.ci.load(root).catch(() => {}); }
  const shown = (app.ci.chip(root) || app.ci.view(root)) && ui.stack.some((x) => ['hboard', 'ci', 'ci-job'].includes(x.kind) && x.root === root);
  if (shown) app.ci.live(root, true);
  else app.ci.live(null, false);
}

function openJob(root, c) {
  const w = (ctx.app.ci.rows(root) || []).find((x) => x.watch === c.watch);
  const j = w && w.runs.flatMap((r) => r.jobs).find((x) => x.id === c.job);
  if (j) push({ kind: 'ci-job', root, watch: c.watch, job: j.id });
  else openChecks(root);
}

// --- the checks as a list -----------------------------------------------------------------------------

/** openChecks(root): the checks of what a conversation watches, over where you are. */
export const openChecks = (root) => push({ kind: 'ci', root });

/** checksWords(root): how its checks stand (model/checks.js checksHead), from what is read, else the last event's or the conversation's own answer, else what the caller knows (a task's `ci`). */
export function checksWords(root, known = null) {
  const app = ctx.app, s = app && root ? app.ci.summary(root) || known || taskSummary(root) : null;
  const l = s && s.state === 'failure' ? checkList(app.ci.rows(root)) : null;
  return checksHead(s, l && l.bad[0] ? l.bad[0].name : '');
}
// a task's summary as its project's list has it, before its CI is read
function taskSummary(run) {
  for (const { items } of ctx.app.projects.taskRows.values()) { const t = items.find((x) => x.run === run); if (t) return t.ci || null; }
  return null;
}

function openCheck(root, x) {
  if (x.kind === 'job') push({ kind: 'ci-job', root, watch: x.watch, job: x.id });
  else if (x.notes) push({ kind: 'ci-annotations', root, watch: x.watch, check: x.check, title: x.name });
  else open(x.url);
}
const checkRow = (root, x) => html`<row title=${x.name} titleLines="1" subtitle=${x.line || nothing} subtitleLines="2" icon=${ICON[x.tone]} tone=${TONE[x.tone]} detail=${x.time || nothing} detailPlace="title" live=${x.live ? 'work' : nothing}
    ?nav=${x.kind === 'job' || !!x.notes || isHttps(x.url)} @tap=${() => openCheck(root, x)}>
  ${isHttps(x.url) ? html`<actions menu="press"><button icon="external" @tap=${() => open(x.url)}>Open its page</button></actions>` : nothing}
</row>`;

const rerun = (root, r) => guard(async () => { await ctx.app.ci.rerun(root, { watch: r.watch, runId: r.id, failedOnly: true }); toast({ text: 'Running again', icon: 'refresh' }); });

/** checksTpl(root, s, only): the rows (s: the screen's entry, what is unfolded; only: a watch's id, else all). */
export function checksTpl(root, s, only = null) {
  const app = ctx.app, view = app.ci.view(root);
  if (!view) {
    if (!app.ci.loading(root) && !app.ci.error(root)) app.ci.load(root).catch(() => {});
    return app.ci.error(root) ? html`<notice tone="danger" text=${app.ci.error(root)}><button @tap=${() => app.ci.load(root).catch(() => {})}>Try again</button></notice>` : html`<skeleton kind="row"/><skeleton kind="row"/>`;
  }
  const rows = app.ci.rows(root).filter((w) => only == null || w.watch === only);
  const l = checkList(rows), k = `passed${only ?? ''}`, all = l.passed.length < 3 || s[k];
  const signin = rows.find((w) => w.refusal === 'signin'), err = rows.find((w) => w.error && w.refusal !== 'signin');
  return html`
    ${signin ? html`<notice tone="warn" text="Sign in to the provider in the project's settings to see these"/>` : err ? html`<notice tone="danger" text=${err.error}/>` : nothing}
    ${repeat([...l.bad, ...l.going], (x) => x.key, (x) => checkRow(root, x))}
    ${view.canRerun && l.runs.length ? l.runs.map((r) => html`<button icon="refresh" confirm=${{ title: `Run what failed in ${r.name} again?`, message: 'It runs as you, and spends CI time (it may deploy).', label: 'Run again' }} @tap=${rerun(root, r)}>${l.runs.length > 1 ? `Run ${r.name} again` : 'Run the failed ones again'}</button>`) : nothing}
    ${l.passed.length >= 3 ? html`<row title=${`${l.passed.length} passed`} icon="check-circle" tone="ok" level=${rev('row', 4) ? 0 : nothing} open=${!!s[k]} @tap=${() => { s[k] = !s[k]; ctx.paint(); }}/>` : nothing}
    ${all ? repeat(l.passed, (x) => x.key, (x) => checkRow(root, x)) : nothing}
    ${!l.bad.length && !l.going.length && !l.passed.length && !signin && !err ? html`<text tone="muted">Nothing reported yet</text>` : nothing}`;
}

// on the Coding agents screen: one row
function dockTpl(root) {
  const h = checksWords(root);
  return html`<section title="CI"><row title=${h ? h.text : 'Nothing reported yet'} icon=${h ? h.icon : 'eye'} tone=${h && h.tone ? h.tone : 'muted'} live=${h && h.live ? 'work' : nothing} nav @tap=${() => openChecks(root)}/></section>`;
}

const FROM = { task: 'the task\'s branch', pushed: 'pushed here', manual: 'watched by hand' };

function checksScreen(s) {
  const app = ctx.app, root = s.root, view = app.ci.view(root), rows = app.ci.rows(root), h = checksWords(root);
  const watch = () => push({ kind: 'ci-watch', root, repo: '', ref: '', err: '' });
  return html`<screen title="Checks" subtitle=${h ? h.text : nothing} style="list" refreshable @refresh=${() => { app.ci.load(root, { fresh: true }).catch(() => {}); }}>
    ${view && view.canWatch ? html`<toolbar><button icon="eye" @tap=${watch}>Watch CI for…</button></toolbar>` : nothing}
    ${!rows.length ? html`<section>${view ? html`<empty icon="eye" title="Nothing watched yet"/>` : checksTpl(root, s)}</section>`
      : html`<list style="plain">${repeat(rows, (w) => w.watch, (w) => html`<section title=${rows.length > 1 ? w.ref : nothing}>
        <row title=${w.pr ? `${w.repo}#${w.pr}` : w.repo} subtitle=${[w.ref, w.state === 'gone' ? 'the branch is gone' : FROM[w.source] || ''].filter(Boolean).join(', ')} subtitleLines="2" icon="branch" detailAt=${w.since || nothing} detailPlace="title">
          <actions menu="press">${isHttps(w.urls.pr) ? html`<button icon="external" @tap=${() => open(w.urls.pr)}>${`Open PR #${w.pr}`}</button>` : nothing}
            ${isHttps(w.urls.branch) ? html`<button icon="branch" @tap=${() => open(w.urls.branch)}>Open the branch</button>` : nothing}
            ${w.source !== 'task' ? html`<button icon="xmark" role="destructive" @tap=${guard(() => app.ci.unwatch(root, w.watch))}>Stop watching</button>` : nothing}</actions></row>
        ${checksTpl(root, s, w.watch)}</section>`)}</list>`}
  </screen>`;
}

// --- a job -----------------------------------------------------------------------------------------

function jobOf(root, watch, id) {
  for (const w of ctx.app.ci.rows(root)) {
    if (w.watch !== watch) continue;
    for (const r of w.runs) for (const j of r.jobs) if (j.id === id) return { w, r, j };
  }
  return null;
}

async function loadLog(s, more = {}) {
  s.busy = true;
  try {
    const r = await ctx.app.ci.log(s.root, s.watch, s.job, more);
    if (more.until) { s.log = { ...s.log, text: r.text + s.log.text, from: r.from, truncated: r.truncated }; }
    else if (more.since) { if (r.from >= s.log.bytes) s.log.text += r.text; s.log.bytes = Math.max(s.log.bytes, r.bytes); s.log.complete = r.complete; }
    else s.log = r;
    s.err = '';
  } catch (e) { s.err = (e && e.message) || String(e); }
  s.busy = false;
  ctx.paint();
}

function follow(s) {
  s.follow = !s.follow;
  if (s.followT) clearInterval(s.followT);
  s.followT = null;
  if (s.follow) {
    s.followT = setInterval(() => {
      // the screen gone, the log complete, or a read failed (as on the web): it stops
      if (!ui.stack.includes(s) || !s.log || s.log.complete || s.err) { clearInterval(s.followT); s.followT = null; s.follow = false; ctx.paint(); return; }
      loadLog(s, { since: s.log.bytes });
    }, 5000);
  }
  ctx.paint();
}

// notes: a check's annotations, read once onto the entry
function notes(s, check) {
  if (!s.notes && !s.notesBusy && !s.notesErr) {
    s.notesBusy = true;
    ctx.app.ci.annotations(s.root, s.watch, check).then((a) => { s.notes = a; }, (e) => { s.notesErr = e.message; }).finally(() => { s.notesBusy = false; ctx.paint(); });
  }
  return s.notes || [];
}
const NOTE = { failure: ['error', 'danger'], warning: ['warning', 'warn'], notice: ['info', 'muted'] };
const noteRow = (a) => html`<row title=${a.title || a.message} titleLines="4" subtitle=${`${a.path}:${a.startLine}`} text=${a.title ? a.message : nothing} textLines="4" icon=${(NOTE[a.level] || NOTE.notice)[0]} tone=${(NOTE[a.level] || NOTE.notice)[1]}/>`;

function jobScreen(s) {
  const x = jobOf(s.root, s.watch, s.job);
  if (!s.log && !s.busy && !s.err) loadLog(s);
  const j = x && x.j;
  if (j && s.wasLive && j.status === 'completed' && s.log && s.log.inProgress) s.log = null; // it ended while one looked: its log is there now
  s.wasLive = !!j && j.status !== 'completed';
  const live = (s.log && s.log.url) || (j && j.url) || '';
  const q = String(s.q || '').trim().toLowerCase();
  const lines = s.log && q ? s.log.text.split('\n').map((l, i) => [i, l]).filter(([, l]) => l.toLowerCase().includes(q)) : [];
  const bad = j && j.tone === 'bad', done = j ? j.steps.filter((st) => st.tone === 'ok') : [], rest = j ? j.steps.filter((st) => st.tone !== 'ok') : [];
  const why = bad && j.annotations && j.check ? notes(s, j.check) : [];
  const stepRow = (st) => html`<row title=${st.name} titleLines="2" detail=${elapsed(st.elapsedMs) || nothing} icon=${ICON[st.tone]} tone=${TONE[st.tone]} live=${st.tone === 'run' ? 'work' : nothing}/>`;
  return html`<screen title=${j ? j.name : 'Job'} subtitle=${j ? [bad ? 'Failed' : j.tone === 'ok' ? 'Passed' : j.status === 'in_progress' ? 'Running' : j.conclusion || 'Waits for a runner', elapsed(j.elapsedMs)].filter(Boolean).join(', ') : nothing} style="list" search=${s.q || ''} searchPlaceholder="Search the log"
      @search=${(e) => { s.q = e.value; ctx.paint(); }}>
    <toolbar><menu icon="ellipsis" label="More">
      ${s.log && s.log.text ? html`<button icon="copy" copy=${s.log.text}>Copy the log</button>` : nothing}
      ${s.log && !s.log.inProgress && !s.log.complete ? html`<button icon="play" @tap=${() => follow(s)}>${s.follow ? 'Stop following' : 'Follow'}</button>` : nothing}
      ${isHttps(live) ? html`<button icon="external" @tap=${() => open(live)}>Open live log</button>` : nothing}
    </menu></toolbar>
    ${s.err ? html`<section><notice tone="danger" text=${s.err}><button @tap=${() => { s.err = ''; ctx.paint(); }}>Try again</button></notice></section>` : nothing}
    <list style="plain">
    ${why.length ? html`<section title="What failed">${repeat(why, (a, i) => i, noteRow)}</section>` : nothing}
    ${j && rest.length ? html`<section title=${rest.length === 1 && bad ? 'The step' : 'Steps'} badge=${j.progress.total ? `${j.progress.done} of ${j.progress.total}` : nothing}>${rest.map(stepRow)}</section>` : nothing}
    ${s.log && s.log.inProgress ? html`<section title="Log"><text tone="muted">The log is ready when the job finishes.</text>
        ${isHttps(live) ? html`<row title="Open live log" icon="external" @tap=${() => open(live)}/>` : nothing}</section>`
    : s.log ? html`${q ? html`<section title="Matches" badge=${String(lines.length)}>
          ${lines.length ? html`<code text=${lines.slice(0, 500).map(([i, l]) => `${i + 1}: ${l}`).join('\n')} wrap/>` : html`<empty title=${`Nothing matches “${s.q}”`}/>`}
        </section>` : nothing}
        ${logTpl(s, bad)}`
    : s.err ? nothing : html`<section title="Log"><skeleton kind="text" lines="8"/></section>`}
    ${done.length ? html`<section title="Done" badge=${String(done.length)} collapsible ?collapsed=${!s.done} @toggle=${(e) => { s.done = !e.collapsed; ctx.paint(); }}>${s.done ? done.map(stepRow) : nothing}</section>` : nothing}
    </list>
  </screen>`;
}

// the log's end first — why it failed stands there —, then more of it, then what the platform has before that
const TAIL = 40;
function logTpl(s, bad) {
  const all = s.log.text.replace(/\n+$/, '').split('\n'), short = !s.whole && all.length > TAIL + 10;
  const more = short ? 'All of it' : s.log.truncated ? 'Earlier' : '';
  const go = () => { if (short) { s.whole = true; ctx.paint(); } else loadLog(s, { until: s.log.from }); };
  return html`<section title=${short || s.log.truncated ? 'The end of the log' : 'Log'} more=${more && rev('section', 3) ? more : nothing} @more=${go}>
    ${more && !rev('section', 3) ? html`<button icon="refresh" ?busy=${!!s.busy} @tap=${go}>${more}</button>` : nothing}
    <code text=${(short ? all.slice(-TAIL) : all).join('\n')} ?wrap=${!!bad && short}/>
  </section>`;
}

// --- a check's annotations ---------------------------------------------------------------------------

function notesScreen(s) {
  const list = notes(s, s.check);
  return html`<screen title=${s.title || 'Notes'} style="list">
    ${s.notesErr ? html`<section><notice tone="danger" text=${s.notesErr}/></section>` : nothing}
    <list style="plain"><section>${s.notes ? (list.length ? repeat(list, (a, i) => i, noteRow) : html`<empty title="No notes"/>`) : s.notesErr ? nothing : html`<skeleton kind="row"/><skeleton kind="row"/>`}</section></list>
  </screen>`;
}

// --- Watch CI for… ------------------------------------------------------------------------------------

function watchScreen(s) {
  const submit = async () => {
    const repo = String(s.repo || '').trim(), ref = String(s.ref || '').trim().replace(/^#/, '');
    if (!/^[\w.-]+\/[\w.-]+$/.test(repo) || !ref) { s.err = 'Name a repo (owner/name) and a branch or a pull request number.'; ctx.paint(); return; }
    s.busy = true; s.err = '';
    ctx.paint();
    try {
      await ctx.app.ci.watch(s.root, /^\d+$/.test(ref) ? { repo, pr: +ref } : { repo, ref });
      if (top() === s) ui.stack.pop();
    } catch (e) { s.err = e.message; }
    s.busy = false;
    ctx.paint();
  };
  return html`<screen title="Watch CI for…" style="form">
    <toolbar><button icon="eye" role="primary" ?busy=${!!s.busy} @tap=${submit}>Watch</button></toolbar>
    ${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}
    <section>
      <field label="Repo" placeholder="owner/repo" value=${s.repo || ''} @input=${(e) => { s.repo = e.value; }}/>
      <field label="Branch or PR" placeholder="a branch, or a pull request's number" value=${s.ref || ''} submit="go" @input=${(e) => { s.ref = e.value; }} @submit=${submit}/>
    </section>
  </screen>`;
}
