/**
 * trace/detect/sub-run.js — sub-run problems (the study's finding 16).
 *
 *   - A sub-run of our engine that ended (done, failed, stopped) without
 *     its answer reaching its parent: no `deliver` event names it and its
 *     link does not say delivered — the parent went on without it.
 *   - A sub-agent session that ended in an error or was stopped, its
 *     result never delivered (one that finished is taken as answered: its
 *     spawning call or its card carries the answer).
 *   - A sub-agent stuck on its person: a question, an approval or a
 *     sign-in it waited on for more than T.waitMs (an `ask` naming its
 *     session, or an approval or question inside an engine sub-run), or one
 *     never answered in a trajectory that has stopped.
 */
import { T } from './thresholds.js';
import { clip } from './text.js';
import { callOf, dur, span } from './util.js';

const ENDED = new Set(['done', 'error', 'stopped', 'idle']);

export const subRun = {
  id: 'sub-run',
  title: 'A sub-run problem',
  severity: 'warn',
  needs: ['steps'],
  run(m, emit, t = T) {
    const delivered = new Set(m.of('deliver').map((s) => s.ref));
    const spawnOf = new Map(m.of('spawn').map((s) => [s.ref, s]));
    for (const r of m.head.runs || []) {
      if (!(r.depth > 0) || !ENDED.has(r.status) || delivered.has(`run:${r.id}`) || r.link?.state === 'delivered') continue;
      const sp = spawnOf.get(`run:${r.id}`);
      emit({
        key: `run-${r.id}`, severity: r.status === 'error' ? 'bad' : 'warn',
        title: `The sub-run "${clip(r.title, 60)}" never delivered its answer`,
        text: `Sub-run ${r.id} (${r.class || 'sub-run'}) ended ${r.status === 'done' ? 'done' : `with status ${r.status}`}${r.outcome ? ` ("${clip(r.outcome, 100)}")` : ''}, but nothing it found reached its parent: no delivery is recorded${r.link ? ` and its link stands ${r.link.state}` : ''}.`,
        refs: [`run:${r.id}`, ...(r.spawnedBy ? [`tool:${r.spawnedBy}`] : []), ...(sp ? [`step:${sp.seq}`] : [])],
        calls: span(r.first, r.last), data: { run: r.id, status: r.status, link: r.link?.state || '' },
      });
    }
    for (const s of m.head.sessions || []) {
      if (!['error', 'stopped'].includes(s.status) || delivered.has(`session:${s.id}`)) continue;
      const sp = spawnOf.get(`session:${s.id}`);
      const n = sp ? callOf(m, sp) : 0;
      emit({
        key: `session-${s.id}`,
        title: `The sub-agent "${clip(s.title, 60)}" ${s.status === 'error' ? 'failed' : 'was stopped'} before it delivered`,
        text: `Session ${s.id} (${s.provider}) ${s.status === 'error' ? 'ended in an error' : 'was stopped'} and no result of it reached this trajectory.`,
        refs: [`session:${s.id}`, ...(s.toolCallId ? [`tool:${s.toolCallId}`] : []), ...(sp ? [`step:${sp.seq}`] : [])],
        calls: span(n), data: { session: s.id, status: s.status, provider: s.provider },
      });
    }
    const stopped = m.head.status !== 'running';
    for (const s of m.of('ask', 'approval')) {
      const sub = s.ref?.startsWith('session:') ? s.ref : m.isSub(s.run) ? `run:${s.run}` : '';
      if (!sub) continue;
      const never = s.kind === 'ask' && !s.outcome && stopped;
      if (!(s.ms > t.waitMs) && !never) continue;
      const n = callOf(m, s);
      emit({
        key: `wait-${s.seq}`,
        title: never ? 'A sub-agent\'s question was never answered' : `A sub-agent waited ${dur(s.ms)} for its person`,
        text: `${sub.startsWith('session:') ? `Sub-agent ${sub.slice(8)}` : `Sub-run ${sub.slice(4)}`} ${never ? 'asked its person and never got an answer' : `waited ${dur(s.ms)} for its person`}${s.text ? ` ("${clip(s.text, 120)}")` : ''}: the work it was given stood still.`,
        refs: [sub, `step:${s.seq}`, ...(s.tool ? [`tool:${s.tool}`] : [])],
        calls: span(n), data: { ref: sub, ms: s.ms, kind: s.kind, answered: !!s.outcome },
      });
    }
  },
};
