/**
 * trace/detect/retry-storm.js — a retry storm or a long hold (the study's
 * finding 5).
 *
 *   - T.stormCount retries or holds (the timeline's `retry` and `hold`
 *     events) within T.stormWindowMs: one storm, however long it lasts;
 *   - a call whose body was sent more than T.maxAttempts times, or held
 *     more than T.maxHeldMs (the call index's `attempts` and `held`).
 * The calls a storm touched are named together: the one held, the one
 * that failed, the one sent again in its place (`retryOf`). Bad when the
 * holds add up to T.badHeldMs. An event log knows neither retries nor
 * calls: nothing to say there.
 */
import { T } from './thresholds.js';
import { dur, count, span } from './util.js';

export const retryStorm = {
  id: 'retry-storm',
  title: 'A retry storm',
  severity: 'warn',
  needs: ['steps'],
  wants: ['calls'],
  cols: ['attempts', 'held', 'retryOf'],
  run(m, emit, t = T) {
    const col = m.calls?.col;
    const n = m.calls?.count || 0;
    const attempts = (i) => (col?.attempts ? col.attempts[i - 1] : -1);
    const held = (i) => (col?.held ? col.held[i - 1] : -1);
    const bad = new Set();
    for (let i = 1; i <= n; i++) if (attempts(i) > t.maxAttempts || held(i) > t.maxHeldMs) bad.add(i);
    // storms: the retry and hold events, T.stormCount within a window
    const ev = m.of('retry', 'hold').sort((a, b) => a.at - b.at);
    const mark = new Array(ev.length).fill(false);
    for (let j = t.stormCount - 1; j < ev.length; j++) {
      if (ev[j].at - ev[j - t.stormCount + 1].at <= t.stormWindowMs) for (let i = j - t.stormCount + 1; i <= j; i++) mark[i] = true;
    }
    const storms = [];
    for (let i = 0; i < ev.length; i++) {
      if (!mark[i]) continue;
      const cur = storms.at(-1);
      if (cur && mark[i - 1] && ev[i].at - cur.at(-1).at <= t.stormWindowMs) cur.push(ev[i]); else storms.push([ev[i]]);
    }
    const said = new Set();
    for (const st of storms) {
      const calls = new Set(st.map((e) => e.call).filter((c) => c > 0));
      for (const c of [...calls]) for (let i = c + 1; i <= Math.min(n, c + 8); i++) if (col?.retryOf?.[i - 1] === c) calls.add(i);
      const t0 = st[0].at, t1 = st.at(-1).at;
      for (const c of bad) if (m.calls.start(c) <= t1 + t.stormWindowMs && m.calls.start(c) + (col.ms[c - 1] || 0) >= t0 - t.stormWindowMs) calls.add(c);
      for (const c of calls) said.add(c);
      const list = [...calls].sort((a, b) => a - b);
      const heldMs = st.filter((e) => e.kind === 'hold').reduce((s, e) => s + (e.ms || 0), 0);
      const retries = st.filter((e) => e.kind === 'retry').length, holds = st.length - retries;
      const words = [holds ? count(holds, 'hold') : '', retries ? count(retries, 'retry', 'retries') : ''].filter(Boolean).join(' and ');
      emit({
        key: `storm-${st[0].seq}`, severity: heldMs >= t.badHeldMs || list.some((c) => held(c) >= t.badHeldMs) ? 'bad' : 'warn',
        title: `${words[0].toUpperCase()}${words.slice(1)} in ${dur(Math.max(1000, t1 - t0))}`,
        text: `${words} came within ${dur(Math.max(1000, t1 - t0))}${heldMs ? `, held ${dur(heldMs)} in all` : ''}${list.length ? `, around ${list.length === 1 ? `call ${list[0]}` : `calls ${list.join(', ')}`}` : ''}: ${st.map((e) => e.reason).filter(Boolean)[0] || 'the provider refused and the call was made again'}.`,
        refs: [...list.map((c) => `call:${c}`), ...st.map((e) => `step:${e.seq}`)],
        calls: list.length ? span(list[0], list.at(-1)) : null,
        data: { events: st.length, holds, retries, heldMs, calls: list, attempts: list.map((c) => attempts(c)) },
      });
    }
    for (const c of bad) {
      if (said.has(c)) continue;
      const a = attempts(c), h = held(c);
      emit({
        key: `call-${c}`, severity: h >= t.badHeldMs ? 'bad' : 'warn',
        title: h > t.maxHeldMs ? `A call was held ${dur(h)}${a > 1 ? ` over ${a} attempts` : ''}` : `A call was sent ${a} times`,
        text: `Call ${c} ${a > 1 ? `was sent ${a} times` : 'was sent once'}${h > 0 ? ` and held ${dur(h)}` : ''} before it was answered.`,
        refs: [`call:${c}`], calls: span(c), data: { call: c, attempts: a, heldMs: h },
      });
    }
  },
};
