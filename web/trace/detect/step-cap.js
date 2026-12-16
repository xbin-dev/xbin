/**
 * trace/detect/step-cap.js — a turn stopped at its step cap (the study's
 * finding 7): our engine's `cap` event (its maxTurnSteps, its turn request
 * cap), or a turn whose stop reason is ACP's `max_turn_requests` — the
 * agent did not finish; the person has to say "go on".
 */
import { callOf, span } from './util.js';

export const stepCap = {
  id: 'step-cap',
  title: 'A turn stopped at its step cap',
  severity: 'warn',
  needs: ['steps'],
  run(m, emit) {
    let pending = null;
    const say = (cap, end) => {
      const s = cap || end;
      const n = callOf(m, s);
      emit({
        key: `step-${s.seq}`,
        text: `The turn stopped at its cap${cap?.reason ? ` (${cap.reason})` : ''}${n ? ` after call ${n}` : ''}${end ? `, its stop reason ${end.stopReason}` : ''}: the agent had not finished, and waited for the person to say go on.`,
        refs: [...(n ? [`call:${n}`] : []), ...(cap ? [`step:${cap.seq}`] : []), ...(end ? [`step:${end.seq}`] : [])],
        calls: span(n), data: { reason: cap?.reason || '', stopReason: end?.stopReason || '', call: n },
      });
    };
    for (const s of m.steps) {
      if (s.kind === 'cap') { if (pending) say(pending, null); pending = s; continue; }
      if (s.kind !== 'turnEnd') continue;
      if (pending && s.run === pending.run) { say(pending, s); pending = null; continue; }
      if (s.stopReason === 'max_turn_requests') say(null, s);
    }
    if (pending) say(pending, null);
  },
};
