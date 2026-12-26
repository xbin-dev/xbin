// model/checks.js — a branch's checks as one list, for the app
// (native/ci.js): every job, check and status of what is watched, what failed
// first, then what runs, what waits, and what passed (folded to a line). The
// web's dock groups them by run (ci-dock.js); a phone asks "is it green, and
// if not, what is it". Pure, over model/ci.js watchRows: hack/agent-template-checks.test.mjs.
//
//   checkList(rows) → {bad, going, passed, runs: the failed runs a person may start again}
//   checksHead(summary, failed) → {text, short, tone, icon} | null
import { elapsed } from './ci.js';

const RANK = { bad: 0, run: 1, warn: 2, idle: 3, ok: 4 };
const count = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

// a job's second line: the step it is at, or the one that failed
function jobLine(j) {
  if (j.status === 'completed') {
    const bad = j.steps.find((s) => s.tone === 'bad');
    return [bad ? bad.name : j.tone === 'bad' || j.tone === 'ok' ? '' : j.conclusion, j.annotations && j.tone === 'bad' ? count(j.annotations, 'note') : ''].filter(Boolean).join(', ');
  }
  if (j.status === 'in_progress') return j.progress.current ? `${j.progress.current}${j.progress.total > 1 ? `, step ${Math.min(j.progress.done + 1, j.progress.total)} of ${j.progress.total}` : ''}` : 'Running';
  return 'Waits for a runner';
}

/** checkList(rows): the list (above). An item: {key, kind: job | check | status, watch, id, name, line, tone, live, time, notes, url, check}. */
export function checkList(rows) {
  const all = [], runs = [];
  for (const w of rows || []) {
    if (w.state === 'gone') continue;
    for (const r of w.runs) {
      if (r.failed) runs.push({ watch: w.watch, id: r.id, name: r.name });
      for (const j of r.jobs) {
        all.push({ key: `${w.watch}:j${j.id}`, kind: 'job', watch: w.watch, id: j.id, name: j.name, line: jobLine(j), tone: j.tone, live: j.status === 'in_progress', time: j.status === 'queued' ? '' : elapsed(j.elapsedMs), notes: j.annotations, url: j.url, check: j.check });
      }
      if (!r.jobs.length) all.push({ key: `${w.watch}:r${r.id}`, kind: 'run', watch: w.watch, id: r.id, name: r.name, line: r.state === 'success' ? '' : r.state.replace(/_/g, ' '), tone: r.tone, live: r.tone === 'run', time: elapsed(r.elapsedMs), notes: 0, url: r.url, check: '' });
    }
    for (const k of w.checks) all.push({ key: `${w.watch}:c${k.id}`, kind: 'check', watch: w.watch, id: k.id, name: k.name, line: k.title || (k.tone === 'ok' ? '' : (k.conclusion || k.status).replace(/_/g, ' ')), tone: k.tone, live: k.tone === 'run', time: '', notes: k.annotations, url: k.url, check: k.id });
    for (const s of w.statuses) all.push({ key: `${w.watch}:s${s.context}`, kind: 'status', watch: w.watch, id: s.context, name: s.context, line: s.description, tone: s.tone, live: s.tone === 'run', time: '', notes: 0, url: s.url, check: '' });
  }
  all.sort((a, b) => RANK[a.tone] - RANK[b.tone]);
  return { bad: all.filter((x) => x.tone === 'bad'), going: all.filter((x) => !['bad', 'ok'].includes(x.tone)), passed: all.filter((x) => x.tone === 'ok'), runs };
}

/** checksHead(summary, failed): how the checks stand in a few words — text "Checks 3 of 5" | "Checks passed" | "Checks failed"; short, beside a heading; null when nothing is reported. failed: the first failing job's name. */
export function checksHead(s, failed = '') {
  const j = (s && s.jobs) || {};
  switch (s && s.state) {
    case 'pending': return { text: `Checks ${j.done || 0} of ${j.total || 0}`, short: `${j.done || 0} of ${j.total || 0}`, tone: '', icon: 'clock', live: true };
    case 'success': return { text: 'Checks passed', short: 'passed', tone: 'ok', icon: 'check-circle', live: false };
    case 'failure': return { text: failed ? `Failed: ${failed}` : 'Checks failed', short: j.failed ? `${j.failed} failed` : 'failed', tone: 'danger', icon: 'error', live: (j.running || 0) + (j.queued || 0) > 0 };
  }
  return null;
}
