// native/project-status.js — how a project goes (D214; API-projects.md
// §Projects in the UI): the 'project-status' {pid} screen, behind the
// project's ⋯ — model/project-overview.js's figures as a phone shows
// figures: how much works, waits and was spent; what the coordinator is
// after and what wakes it; the tokens over a day or a week; its repos at
// their provider; how full its sandbox is. Read when it opens, on pull to
// refresh, on the project's events and every REFRESH while it is on top.
// Text from the scm provider is drawn as text (the model's plain()), its
// links opened only when https.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, top } from './ui.js';
import { rev } from './caps.js';
import { openUrl } from './projects.js';
import { projectOverview, stripWords, goalWords, tokenChart, fmtTokens } from '../model/project-overview.js';

const TONE = { run: 'accent', ok: 'ok', bad: 'danger', warn: 'warn', idle: 'muted' };
const CHECKS = { success: ['ok', 'Checks passed', 'check-circle'], failure: ['danger', 'Checks failed', 'error'], error: ['danger', 'Checks failed', 'error'], pending: ['accent', 'Checks running', 'clock'] };
const RANGES = [{ value: 'day', label: 'Day' }, { value: 'week', label: 'Week' }];
const count = (x, one, many = `${one}s`) => `${x} ${x === 1 ? one : many}`;
const join = (...xs) => xs.filter(Boolean).join(', ');

ext.register({
  screen: (s) => (s.kind === 'project-status' ? statusTpl(s) : null),
  // read again while it shows; covered or gone, nothing is read for it
  drawn() {
    const o = ctx.app && ctx.app.projOverview, t = top();
    if (!o) return;
    const it = t && t.kind === 'project-status' ? o.items.get(+t.pid) : null;
    if (!it || !it.supported) { if (o.shown != null) o.hide(); return; }
    if (o.shown === +t.pid) return;
    o.show(t.pid);
    if (t.shown) o.load(t.pid);
    t.shown = true;
  },
});

function statusTpl(s) {
  const pv = ctx.app.projects.ensure(s.pid), o = projectOverview(ctx.app), it = o.ensure(s.pid), d = it.data;
  return html`<screen title="Status" subtitle=${pv ? pv.name : nothing} style="list" refreshable @refresh=${() => o.load(s.pid)}>
    ${it.err ? html`<notice tone="danger" text=${`Couldn't read it: ${it.err}`}><button @tap=${() => o.load(s.pid)}>Try again</button></notice>` : nothing}
    ${d ? partsTpl(s, o, it, d) : it.err ? nothing : !it.supported ? html`<empty icon="chart" title="This agent's backend is older"/>`
      : html`<section><grid columns="2"><skeleton kind="stat"/><skeleton kind="stat"/><skeleton kind="stat"/><skeleton kind="stat"/></grid><skeleton kind="chart"/></section>`}
  </screen>`;
}

function partsTpl(s, o, it, d) {
  const [c, w, sa, t, scm, sb] = stripWords(d);
  return html`
    <section><grid columns="2">
      <stat label="At work" value=${String(w.slots ? w.slots.used : w.working)} unit=${w.slots ? `of ${w.slots.max}` : nothing}/>
      <stat label="Need you" value=${String(w.needsYou)} valueTone=${w.needsYou ? 'warn' : nothing}/>
      <stat label=${it.range === 'week' ? 'Tokens, 7 days' : 'Tokens, 24 hours'} value=${t.big} spark=${spark(d)}/>
      ${t.cost ? html`<stat label="Coding agents say" value=${t.cost}/>` : html`<stat label="Open pull requests" value=${String(scm.pulls.open || 0)} valueTone=${scm.pulls.failing ? 'danger' : nothing}/>`}
    </grid></section>
    ${coordTpl(s, d, c)}
    <section title="Tokens">
      <picker style="segmented" value=${it.range} options=${RANGES} @change=${(e) => o.setRange(s.pid, e.value)}/>
      ${chartTpl(d)}
      <kv rows=${[{ label: 'Tasks', value: fmtTokens(t.parts.workers) }, { label: 'Coordinator', value: fmtTokens(t.parts.coordinator) }, { label: 'Subagents', value: fmtTokens(t.parts.subagents) }]}/>
    </section>
    <section title="Agents"><kv rows=${[...w.engines.map((e) => ({ label: e.title, value: count(e.count, 'task') })),
      { label: 'Subagents', value: join(`${sa.running} at work`, sa.waiting && `${sa.waiting} waiting`) }, { label: 'Finished in 24 hours', value: join(String(sa.finished24h), sa.failed24h && `${sa.failed24h} failed`) }]}/></section>
    ${scm.repos.length ? html`<section title=${scm.title} badge=${scm.pulls.failing ? `${scm.pulls.failing} failing` : nothing}>${repeat(scm.repos, (r) => r.repo, repoRow)}</section>` : nothing}
    ${sandboxTpl(sb, d)}`;
}

const spark = (d) => { const k = tokenChart(d), all = k.t.map((_, i) => k.workers[i] + k.coordinator[i] + k.subagents[i]); return all.some(Boolean) ? all : nothing; };

// what it is after, what it does now, what woke it last and what will
function coordTpl(s, d, c) {
  const g = goalWords(d), now = c.state === 'working' ? g.now || c.line : '';
  return html`<section title="Coordinator">
    <row title=${c.word} icon="agent" tone=${TONE[c.tone]} live=${c.state === 'working' ? 'agent' : c.state === 'waiting' ? 'needs' : nothing} subtitle=${now || nothing} subtitleLines="2" detail=${c.model || nothing}/>
    ${g.text ? html`<text selectable>${g.text}</text>` : nothing}
    <kv rows=${[c.last && { label: 'Woken by', value: join(c.last.label, c.last.ago && (c.last.ago === 'now' ? 'just now' : `${c.last.ago} ago`)) }, g.wakes.length && { label: 'Wakes for', value: g.wakes.map((x) => x.label).join(', ') },
      { label: 'Turns today', value: String(c.turnsToday) }, { label: 'New tasks, 7 days', value: String(c.tasksMade7d) }, c.tokensToday && { label: 'Tokens today', value: fmtTokens(c.tokensToday) }].filter(Boolean)}/>
  </section>`;
}

// stacked where the app draws areas (each line the top of its band — an area is drawn unstacked), else a line each
function chartTpl(d) {
  const k = tokenChart(d);
  if (!rev('chart') || !k.t.some((_, i) => k.workers[i] + k.coordinator[i] + k.subagents[i] > 0)) return nothing;
  const area = rev('chart.area'), at = (ys) => k.t.map((t, i) => [t, ys[i]]);
  const co = area ? k.coordinator.map((v, i) => v + k.subagents[i]) : k.coordinator, wk = area ? k.workers.map((v, i) => v + co[i]) : k.workers;
  return html`<chart kind=${area ? 'area' : 'line'} x="time" y="number" height="m" series=${[{ name: 'Tasks', points: at(wk) }, { name: 'Coordinator', points: at(co) }, { name: 'Subagents', points: at(k.subagents) }]}/>`;
}

// a repo at its provider: its default branch's checks, open pull requests and issues, merged in 7 days
function repoRow(r) {
  const ck = r.checks && CHECKS[r.checks.state];
  return html`<row title=${r.repo} titleLines="1" icon=${ck ? ck[2] : 'branch'} tone=${ck ? ck[0] : 'muted'} subtitle=${r.err || join(ck && `${ck[1]} on ${r.branch}`, r.merged7d != null && `${r.merged7d} merged in 7 days`)} subtitleLines="2"
    text=${join(r.openPulls != null && count(r.openPulls, 'open pull request'), r.openIssues != null && count(r.openIssues, 'open issue')) || nothing} ?nav=${!!r.url} @tap=${() => openUrl(r.url)}/>`;
}

function sandboxTpl(sb, d) {
  if (sb.none) return nothing;
  const u = (d.sandbox && d.sandbox.usage) || {}, s = d.sandbox || {}, full = (v, max) => (max ? Math.min(1, v / max) : 0);
  const mem = full(u.memBytes || 0, u.memMaxBytes || (s.memMiB || 0) * 2 ** 20), disk = full(s.diskBytes || 0, (s.diskGiB || 0) * 2 ** 30), cpu = full(u.cpuPct || 0, (sb.vcpus || 1) * 100);
  const tone = (v) => (v > 0.9 ? 'danger' : v > 0.75 ? 'warn' : nothing);
  return html`<section title="Sandbox" badge=${sb.state || nothing}>
    ${sb.cpu ? html`<meter label="Processor" value=${cpu} tone=${tone(cpu)} detail=${`${sb.cpu} of one core, ${count(sb.vcpus, 'core')}`}/>` : nothing}
    ${sb.memUsed ? html`<meter label="Memory" value=${mem} tone=${tone(mem)} detail=${`${sb.memUsed}${sb.mem ? ` of ${sb.mem}` : ''}`}/>` : nothing}
    ${sb.disk ? html`<meter label="Disk" value=${disk} tone=${tone(disk)} detail=${`${sb.disk}${sb.diskMax ? ` of ${sb.diskMax}` : ''}`}/>` : nothing}
    ${sb.series.length > 1 && rev('chart') ? html`<chart kind="line" x="time" y="bytes" height="s" series=${[{ name: 'Memory, the last hour', points: sb.series.map((p) => [p.t, +p.mem || 0]) }]}/>` : nothing}
    <kv rows=${[{ label: 'Name', value: sb.name, mono: true }, { label: 'Commands running', value: String(sb.commands) }]}/>
  </section>`;
}
