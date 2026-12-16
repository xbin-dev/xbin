/**
 * trace/detect/waited.js — an approval or a question that waited more than
 * T.waitMs (the study's finding 8): the run stood still on the person.
 * Information, not a fault — it explains a gap in the timeline. A
 * sub-agent's wait for its person is sub-run's to say.
 */
import { T } from './thresholds.js';
import { clip } from './text.js';
import { callOf, dur, span } from './util.js';

export const waited = {
  id: 'waited',
  title: 'An approval or a question waited long',
  severity: 'info',
  needs: ['steps'],
  run(m, emit, t = T) {
    for (const s of m.of('approval', 'ask')) {
      if (!(s.ms > t.waitMs) || s.ref || m.isSub(s.run)) continue;
      const tool = s.tool ? m.tool(s.tool) : null;
      const n = tool?.call > 0 ? tool.call : callOf(m, s);
      const what = s.kind === 'approval' ? 'An approval' : 'A question';
      const answered = s.outcome ? `, answered ${s.outcome}${s.by ? ` by ${s.by}` : ''}` : '';
      emit({
        key: `step-${s.seq}`,
        title: `${what} waited ${dur(s.ms)}`,
        text: `${s.text ? `"${clip(s.text, 120)}"` : what} waited ${dur(s.ms)} for the person${answered}: the run stood still meanwhile.`,
        refs: [...(s.tool ? [`tool:${s.tool}`] : []), `step:${s.seq}`],
        calls: span(n), data: { kind: s.kind, ms: s.ms, outcome: s.outcome || '', by: s.by || '', tool: s.tool || '' },
      });
    }
  },
};
