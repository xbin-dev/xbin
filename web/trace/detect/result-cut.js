/**
 * trace/detect/result-cut.js — a tool result a cap cut, and the agent did
 * not read the rest (the study's finding 2).
 *
 * The source says a result was cut (ToolCall.cut: our engine and the
 * connector know it; over ACP the event log's text holds the cap's line,
 * which fromAcpLog reads). The agent read on when, within its next
 * T.readOnCalls model calls (over an event log: tool calls), a tool call of
 * the same run asks for a range, an offset, a head or tail, or reads a
 * masked message back. A turn that ended first did not read on.
 */
import { T, CUT_MARKERS, READ_ON, STUB_READ_TOOLS } from './thresholds.js';
import { clip } from './text.js';
import { toolsByRun, positions, span } from './util.js';

/** The line of a text a cap wrote, '' when none is found. */
export function cutLine(text) {
  for (const line of String(text || '').split('\n').reverse()) if (CUT_MARKERS.some((re) => re.test(line))) return line.trim();
  return '';
}

export const resultCut = {
  id: 'result-cut',
  title: 'A tool result was cut by a cap and not read on',
  severity: 'warn',
  needs: ['steps', 'parts'],
  async run(m, emit, t = T) {
    for (const [, list] of toolsByRun(m)) {
      const { pos, byCall } = positions(list);
      for (let i = 0; i < list.length; i++) {
        const s = list[i];
        if (!s.cut || !s.result) continue;
        let read = false;
        for (let j = i + 1; j < list.length && pos[j] - pos[i] <= t.readOnCalls; j++) {
          const n = list[j];
          if (STUB_READ_TOOLS.includes(n.name) || READ_ON.test(n.argsPreview || '')) { read = true; break; }
        }
        if (read) continue;
        const line = cutLine(await m.text(s.result));
        emit({
          key: s.id,
          text: `The result of ${s.name} ${clip(s.argsPreview, 80)} was cut by a cap${line ? ` ("${clip(line, 140)}")` : ''}, and the agent's next calls did not read the rest: it went on with part of the output.`,
          refs: [`tool:${s.id}`, `part:${s.result}`],
          calls: byCall ? span(s.call) : null,
          data: { tool: s.id, name: s.name, part: s.result, marker: line, call: s.call || 0 },
        });
      }
    }
  },
};
