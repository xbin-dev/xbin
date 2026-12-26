// native/project-task.js — a task of a project in the app (API-projects.md
// §Projects in the UI):
//
//   'project-task' {pid, n}   its own screen: how it stands, what it was
//       asked (folded), its checks as they run, what it changed, what it last
//       said (a tap: its conversation), the facts of it. What is a person's
//       next step is the filled button at the foot — Merge only once it can
//       be — and Send back beside it; the rest behind the ⋯
//   its conversation (ext seams, native/chat.js):
//     pins      how it stands and what it changed, one line over the
//               transcript; a tap opens the screen above, its buttons the
//               change, the checks, the merge
//     subtitle  "‹project› #n" (a coordinator: "‹project›'s coordinator")
//     menu      its project; Retry the workspace; Make this a project…
//     end       the prep card while its workspace is prepared, and the
//               sign-in card: the provider's page and code, only for the
//               person who must sign in, polled until done
//     composer  Retry, Check again (a sign-in's poll that gave up)
//     task      the Task screen's Project section
//
// The words are model/project-rows.js's and model/project-task.js's; what is
// done, native/project-acts.js.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, fail, push, top } from './ui.js';
import { rev } from './caps.js';
import { taskOf, prepCard, crumb, taskSection } from '../model/project-task.js';
import { taskRow, stateOf, taskActs, hostName, openPull, changeWords, oneLine, groupOf } from '../model/project-rows.js';
import { projectNeeds, needRows } from '../model/project-needs.js';
import { upgradeOffer } from '../model/project-upgrade.js';
import { projectOverview, cardAgent } from '../model/project-overview.js';
import { can } from '../model/projects.js';
import { nameOf } from '../model/harness.js';
import { homeOf } from '../model/homes.js';
import { asks } from '../model/actions.js';
import { openProjects } from './nav.js';
import { openUrl } from './projects.js';
import { openUpgrade } from './project-upgrade.js';
import { actBtn, doAct, writeSheet, openTask, openChange, taskIn, loadingRows, told } from './project-acts.js';
import { filesTpl, changeHead } from './project-change.js';
import { checksTpl, checksWords, openChecks } from './ci.js';

const pj = () => ctx.app.projects;
const talk = (v) => ctx.app.rules.access(v).talk;
const polled = new Set();    // sign-in polls started, by pollId
const refreshed = new Set(); // `${runId}:${pollId}`: a task refreshed after that sign-in was done

ext.register({
  screen: (s) => (s.kind === 'project-task' ? taskTpl(s) : null),
  // its checks are read again while its screen is on top
  drawn() {
    const app = ctx.app, t = top();
    if (!app) return;
    const run = t && t.kind === 'project-task' ? (taskIn(t.pid, t.n) || {}).run : 0;
    if (run === watched) return;
    if (run) app.ci.live(run, true); else if (watched) app.ci.live(null, false);
    watched = run || 0;
  },
  pins(v) {
    const t = taskOf(v);
    if (!t || !ctx.app) return null;
    const pid = v.project && v.project.id, pv = pid ? pj().ensure(pid) : null, host = hostName(pv);
    const o = { act: talk(v), host, pr: canOpenPR(t) };
    const r = taskRow(t, o), a = taskActs(t, o), checks = checksWords(t.run, t.ci);
    const pull = openPull(t), delta = changeWords(t.change);
    const next = a.main && a.main.id !== 'pr' ? a.main : null;
    // a task that only works, or waits for an answer this conversation asks for, says nothing it doesn't
    if (!delta && !pull && ((r.group === 'working' && t.state === 'working') || (t.state === 'needs-you' && /^waiting/.test(t.runStatus || '')))) return null;
    const chips = [next ? actBtn(pid, t, next, { filled: true, size: 's' }) : null,
      delta ? html`<button icon="doc" size="s" style="tinted" @tap=${() => openChange(pid, t.n)}>${delta}</button>` : null,
      pull && checks ? html`<button icon=${checks.icon} tone=${checks.tone || nothing} size="s" style="tinted" @tap=${() => openChecks(t.run)}>${checks.text}</button>` : null].filter(Boolean);
    return [{ key: 'project-task', task: true, icon: LEAD[r.group], tone: r.tone || undefined, title: stateOf(t, o).text, sub: r.group === 'working' ? '' : settledWords(t), tap: () => openTask(pid, t.n),
      actions: [a.lead, ...a.trail, ...a.menu].filter((x) => x && x !== next && !['chat', 'write', 'details', 'change'].includes(x.id)).map((x) => actBtn(pid, t, x)),
      body: chips.length ? html`<stack axis="h" gap="s" scroll>${chips}</stack>` : null }];
  },
  subtitle(v) {
    const c = crumb(v);
    if (!c) return null;
    const name = (v.project && v.project.name) || `project ${c.pid}`;
    return v.project.role === 'coordinator' ? `${name}'s coordinator` : v.project.n ? `${name} #${v.project.n}` : name;
  },
  menu(v) {
    if (!ctx.app) return null;
    const c = crumb(v), t = taskOf(v), card = prepCard(v, ctx.app.me), up = upgradeOffer(v), again = signinAgain(v);
    if (!c && !up.shown) return null;
    return { open: [t && c ? html`<button icon="info" @tap=${() => openTask(c.pid, t.n)}>Task details</button>` : null,
      c ? html`<button icon="folder" @tap=${() => openProjects(c.pid)}>${`Project ${(v.project && v.project.name) || c.pid}`}</button>` : null],
    act: [card && card.retry && talk(v) ? html`<button icon="refresh" @tap=${() => retry(v)}>Retry the workspace</button>` : null,
      again ? html`<button icon="refresh" @tap=${again}>Check the sign-in again</button>` : null,
      up.shown ? html`<button icon="plus" @tap=${() => openUpgrade(v.run.id)}>Make this a project…</button>` : null] };
  },
  end: (v) => prepTpl(v),
  composer(v) {
    if (!ctx.app) return null;
    const card = prepCard(v, ctx.app.me), again = signinAgain(v);
    const retries = !!card && card.retry && talk(v);
    if (!retries && !again) return null;
    return { tpl: () => html`${retries ? html`<button icon="refresh" @tap=${() => retry(v)}>Retry the workspace</button>` : nothing}
      ${again ? html`<button icon="refresh" @tap=${again}>Check again</button>` : nothing}` };
  },
  task(s) {
    const v = ctx.app.session.merged(s.run) || ctx.app.session.current(), x = taskSection(v);
    if (!x) return null;
    return html`<section title="Project"><row title=${x.project} subtitle=${`Task #${x.n}`} icon="folder" nav @tap=${() => openTask(x.pid, x.n)}/></section>`;
  },
});
let watched = 0;

const LEAD = { needs: 'hand', pulls: 'branch', working: 'clock', next: 'waiting', done: 'check-circle' };
const settledWords = (t) => { const r = taskRow(t); return r.group === 'needs' || r.group === 'done' ? r.text : ''; };
const canOpenPR = (t) => !!t.run && pj().prRouteAt(homeOf(t.run), t.run) === true;
const retry = async (v) => { try { await pj().taskAction(v.run.id, 'retry'); } catch (e) { fail(e); } };

// --- its own screen ------------------------------------------------------------------------------------

// read once per screen: what it was asked, and the list when it wasn't read (a link, a restart)
function load(s, t) {
  const p = pj();
  if (!t && !p.taskRows.has(+s.pid)) p.tasks(+s.pid);
  if (!t || !t.run || s.asked === t.run) return;
  s.asked = t.run;
  asks(t.run).then((list) => { s.asks = list; }, () => { s.asks = []; }).finally(() => ctx.paint());
}

function taskTpl(s) {
  const app = ctx.app, p = pj(), pv = p.ensure(s.pid), t = taskIn(s.pid, s.n);
  load(s, t);
  if (!pv || !t) {
    const gone = pv && p.taskRows.has(+s.pid) && !p.taskList(s.pid).loading;
    return html`<screen title=${`#${s.n}`} style="list">${gone ? html`<empty icon="list-checks" title="This task is gone"/>` : loadingRows(6)}</screen>`;
  }
  const c = can(pv), host = hostName(pv), need = needRows(projectNeeds(app).ensure(pv.id).items).find((r) => r.n === t.n) || null;
  const o = { act: c.act, host, need, pr: canOpenPR(t) };
  const r = taskRow(t, o), a = taskActs(t, o), st = r.state, pull = openPull(t);
  const others = [a.lead, ...a.trail, ...a.menu].filter((x) => x && x !== a.main && (x.id !== 'link' || !a.main || x.url !== a.main.url) && !['details', 'chat', 'change', 'write'].includes(x.id));
  const write = [...a.trail, ...a.menu].find((x) => x && x.id === 'write');
  const delta = changeHead(t);
  return html`<screen title=${`#${t.n}`} subtitle=${pv.name} style="list" refreshable @refresh=${() => { p.refresh(pv.id); app.ci.load(t.run, { fresh: true }).catch(() => {}); }}>
    <toolbar><menu icon="ellipsis" label="More">
      ${t.branch ? html`<button icon="copy" copy=${t.branch}>Copy the branch</button>` : nothing}
      ${others.filter((x) => x.id !== 'stop').map((x) => actBtn(pv.id, t, x))}
      ${others.some((x) => x.id === 'stop') ? html`<divider/>${actBtn(pv.id, t, others.find((x) => x.id === 'stop'))}` : nothing}
    </menu></toolbar>
    ${write || a.main ? html`<toolbar place="bottom">
      ${write && write !== a.main ? html`<button @tap=${() => doAct(pv.id, t, write)}>${write.label}</button>` : nothing}
      ${a.main ? actBtn(pv.id, t, a.main, { filled: true, words: true }) : nothing}</toolbar>` : nothing}
    ${told(p)}
    <list style="plain">
      <section>
        <text style="title2" selectable>${r.title}</text>
        <row title=${st.text} icon=${STATE_ICON[t.state] || LEAD[r.group]} tone=${st.tone || 'muted'} live=${st.live || nothing} subtitle=${stateSub(t, pull, delta) || nothing} detailAt=${r.at || nothing} detailPlace="title"
          text=${r.group === 'needs' && r.text ? r.text : nothing} textLines="4" ?nav=${r.opens === 'chat' && !!t.run} @tap=${r.opens === 'chat' && t.run ? () => app.select(t.run) : nothing}/>
      </section>
      ${briefTpl(s, t)}
      ${pull || t.ci ? html`<section title="Checks" badge=${(checksWords(t.run, t.ci) || {}).short || nothing}>${checksTpl(t.run, s)}</section>` : nothing}
      ${t.branch && !['next'].includes(groupOf(t)) && t.deliver !== 'answer' ? html`<section title="Change" badge=${delta || nothing}>${filesTpl(pv.id, t, host)}</section>` : nothing}
      ${t.run && (t.last || groupOf(t) !== 'next') ? html`<section title="Conversation"><row title=${t.last ? oneLine(t.last) : 'Nothing said yet'} titleLines="4" icon="chat" nav @tap=${() => app.select(t.run)}/></section>` : nothing}
      ${factsTpl(pv, t, host)}
    </list>
    ${writeSheet()}
  </screen>`;
}

const STATE_ICON = { 'ci-passed': 'check-circle', 'awaiting-review': 'eye', 'ci-failed': 'error', ci: 'clock', merged: 'check-circle', done: 'check-circle', failed: 'warning', closed: 'xmark', cancelled: 'stop', queued: 'waiting' };
const stateSub = (t, pull, delta) => (pull ? [`${pull.repo}#${pull.number}`, delta].filter(Boolean).join(', ') : t.state === 'working' && t.now ? t.now : '');

function briefTpl(s, t) {
  if (!t.run) return nothing;
  const list = s.asks, first = list && list[0];
  if (list && !first) return nothing;
  const text = first ? first.text.trim() : '', long = text.length > 260 || text.split('\n').length > 5;
  return html`<section title="Asked" more=${long && rev('section', 3) ? (s.whole ? 'Less' : 'All of it') : nothing} @more=${() => { s.whole = !s.whole; ctx.paint(); }}>
    ${!list ? html`<skeleton kind="text" lines="3"/>` : html`<text selectable lines=${s.whole || !long ? nothing : 5}>${text}</text>`}
    ${list && list.length > 1 ? html`<row title=${`${list.length - 1} more request${list.length === 2 ? '' : 's'}`} icon="list" nav @tap=${() => push({ kind: 'task', run: t.run })}/>` : nothing}
  </section>`;
}

function factsTpl(pv, t, host) {
  const pull = openPull(t) || (t.prs || []).at(-1), ov = projectOverview(ctx.app).ensure(pv.id).data, agent = ov ? cardAgent(ov, t.n) : null;
  const link = (title, icon, u) => (/^https:\/\//i.test(u || '') ? html`<row title=${title} icon=${icon} nav @tap=${() => openUrl(u)}/>` : html`<row title=${title} icon=${icon}/>`);
  const rows = [
    { label: 'Works on it', value: t.engine === 'harness' ? nameOf({ provider: t.harness }) : 'The built-in agent' },
    agent && agent.subagents && { label: 'Subagents at work', value: String(agent.subagents) },
    agent && agent.tokens && { label: 'Tokens', value: agent.tokens },
    t.size === 'big' && { label: 'Where', value: 'A sandbox of its own' },
    (pv.repos || []).length > 1 && { label: 'Repos', value: (t.repos || []).join(', ') },
    t.branch && { label: 'Branch', value: t.branch, mono: true, action: { copy: t.branch } },
    t.ports && { label: 'Ports', value: `${t.ports.base} to ${t.ports.base + t.ports.span - 1}` },
    { label: 'Made by', value: t.createdBy || 'the coordinator' },
  ].filter(Boolean);
  return html`<section title="Facts">
    ${pull ? link(`${pull.repo}#${pull.number}${pull.state !== 'open' ? `, ${pull.state}` : pull.draft ? ', a draft' : ''}`, 'branch', pull.url) : nothing}
    ${t.issue ? link(`From ${t.issue.repo}#${t.issue.number}`, 'flag', t.issue.url) : nothing}
    <kv rows=${rows}/></section>`;
}

// --- the prep and sign-in cards ------------------------------------------------------------------

const NTONE = { run: 'info', bad: 'danger', warn: 'warn', ok: 'ok', idle: 'muted' };
const STONE = { run: 'accent', bad: 'danger', warn: 'warn', ok: 'ok', idle: 'muted' };
// theme-ok: the native step primitive takes its glyph as text the app draws (vocab step.glyph)
const STEP_GLYPH = { ok: '✓', bad: '✗', run: '●', warn: '!', idle: '○' };

// signinAgain(v): when the poll of this card's sign-in gave up (state
// 'error', after 8 failed polls in a row), what Check again does — poll that
// same sign-in again (the web card's #ptask-signin-again); else null.
function signinAgain(v) {
  const si = (prepCard(v, ctx.app.me) || {}).signin;
  const pv = si && v.project ? pj().ensure(v.project.id) : null;
  const st = pv && pv.scm ? pj().signinOf(pv.scm) : null;
  return st && st.state === 'error' && st.pollId === si.pollId ? () => pj().pollSignin(pv.scm, si) : null;
}

function prepTpl(v) {
  if (!v || !ctx.app) return null;
  const card = prepCard(v, ctx.app.me);
  if (!card) return null;
  const pollId = card.signin && card.signin.pollId;
  const pv = card.signin && v.project ? pj().ensure(v.project.id) : null;
  if (pollId && !polled.has(pollId) && pv && pv.scm) { polled.add(pollId); pj().pollSignin(pv.scm, card.signin); }
  const st0 = pv && pv.scm ? pj().signinOf(pv.scm) : null;
  const st = st0 && pollId && st0.pollId === pollId ? st0 : null; // this card's sign-in only
  if (st && st.state === 'done' && !refreshed.has(`${v.run.id}:${pollId}`)) { refreshed.add(`${v.run.id}:${pollId}`); pj().taskAction(v.run.id, 'refresh').catch(() => {}); }
  const words = !st ? 'Only you see this code. The task goes on once you approve it there.'
    : st.state === 'done' ? 'Signed in. The task goes on.'
    : st.state === 'error' ? `Couldn't learn whether you signed in: ${st.err}.`
    : ['denied', 'expired'].includes(st.state) ? `The sign-in was ${st.state}.`
    : st.err ? `Only you see this code. Still waiting (checking again: ${st.err}).`
    : 'Only you see this code. The task goes on once you approve it there.';
  return html`<notice tone=${NTONE[card.tone] || 'info'} title=${card.title} text=${[card.step, card.detail, card.error].filter(Boolean).join('. ') || ' '}/>
    ${repeat(card.steps, (x) => x.repo, (x) => html`<step glyph=${STEP_GLYPH[x.tone] || STEP_GLYPH.idle} tone=${STONE[x.tone] || 'muted'} text=${`${x.repo}: ${x.text}${x.error ? `. ${x.error}` : ''}`}/>`)}
    ${card.signin ? html`<notice tone="warn" title="To push, this task needs your own sign-in" text=${words}/>
      <text style="title3" mono selectable>${card.signin.userCode}</text>
      ${/^https:\/\/[^\s()<>[\]]+$/i.test(card.signin.url) ? html`<markdown source=${`Open [${card.signin.url}](${card.signin.url}) and enter the code above.`} @link=${(e) => openUrl(e.href)}/>` : nothing}`
    : card.signinElsewhere ? html`<notice tone="muted" text=${card.signinElsewhere}/>` : nothing}`;
}

