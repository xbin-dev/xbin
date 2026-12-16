/**
 * trace/detect/switch.js — mid-run switches (the study's finding 15): the
 * model, the wire (a Responses → Chat Completions fallback) or the
 * reasoning replay (refused, so the model went on without its own
 * reasoning) changed while the run went on.
 *
 * The timeline's `switch` events say it where the source saw it (our
 * engine; an event log's model option). Without them (a connector
 * capture) the call index does: a run whose calls move to another model
 * and stay on it for T.switchLasting calls, the prompt keeping its size
 * (T.keptPrompt) — one call on another model is a side call (a titler, a
 * summariser), and a few calls on a small prompt of their own a side task
 * (a sub-agent the harness ran), not a switch. A replay refused is a
 * warning (the model lost its own reasoning); the others are information.
 */
import { T } from './thresholds.js';
import { callOf, span, groupBy } from './util.js';

const WORDS = {
  model: (e) => [`The model changed mid-run`, `The run moved from ${e.from} to ${e.to}`],
  wire: (e) => [`The wire fell back mid-run`, `The run's calls moved from ${e.from} to ${e.to}`],
  replay: (e) => [`The reasoning replay was refused`, `The provider refused the model's own reasoning sent back (${e.from} → ${e.to}): it went on without it`],
};

export const switches = {
  id: 'switch',
  title: 'A mid-run switch',
  severity: 'info',
  needs: ['steps'],
  wants: ['calls'],
  cols: ['wire'],
  run(m, emit, t = T) {
    const ev = m.of('switch');
    for (const e of ev) {
      const [title, text] = (WORDS[e.reason] || ((x) => [`The ${x.reason} changed mid-run`, `${x.from} → ${x.to}`]))(e);
      const n = e.call > 0 ? e.call : callOf(m, e);
      emit({
        key: `step-${e.seq}`, severity: e.reason === 'replay' ? 'warn' : 'info', title,
        text: `${text}${n ? `, from call ${n}` : ''}.`,
        refs: [...(n ? [`call:${n}`] : []), `step:${e.seq}`], calls: span(n),
        data: { reason: e.reason, from: e.from, to: e.to, call: n },
      });
    }
    if (ev.length || !m.calls) return;
    // no events: the call index, a lasting move of a run's model or wire
    const { col, count } = m.calls;
    const turns = [];
    for (let n = 1; n <= count; n++) if (['turn', 'harness'].includes(col.purpose[n - 1])) turns.push(n);
    for (const [, list] of groupBy(turns, (n) => col.run[n - 1])) {
      for (const field of ['model', 'wire']) {
        const v = col[field];
        if (!v) continue;
        let cur = v[list[0] - 1], last = list[0];
        for (let i = 1; i < list.length; i++) {
          const x = v[list[i] - 1];
          if (x === cur) { last = list[i]; continue; }
          let lasts = true;
          for (let k = 1; k < t.switchLasting; k++) if (i + k >= list.length || v[list[i + k] - 1] !== x) { lasts = false; break; }
          // the same conversation goes on: its prompt keeps its size (a side task starts a small prompt of its own)
          if (!lasts || !(col.in[list[i] - 1] >= t.keptPrompt * col.in[last - 1])) continue;
          const n = list[i];
          const [title, text] = WORDS[field]({ from: cur, to: x });
          emit({
            key: `${field}-${n}`, title, text: `${text}, from call ${n} (read from the calls: the source records no switch).`,
            refs: [`call:${n}`], calls: span(n), possible: false,
            data: { reason: field, from: cur, to: x, call: n, rule: 'index' },
          });
          cur = x;
          last = n;
        }
      }
    }
  },
};
