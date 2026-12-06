// model/project-workspace.js — the project's own workspace as the page says it (ProjectView.workspace,
// derived by the backend from the sandbox and repo jobs): a line — "creating the project workspace…
// 3m 10s", "workspace ready" — and, while it is made, a placeholder card on the board for the starter
// task that is made once it is ready. Display only: the real task comes when the backend makes it.
// Shared by the web page and the native view.

const WAITING = new Set(['pending', 'queued', 'creating']);

/** waiting(ws): is the workspace still being made? */
export const waiting = (ws) => !!ws && WAITING.has(ws.state);

/** ageWords(ms): "42s", "3m 10s", "1h 5m". */
export function ageWords(ms) {
  const s = Math.max(0, Math.floor((ms || 0) / 1000));
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}

/** workspaceWords(ws, now): {text, tone, state} for the page's line; null when the view has none (an older
 * backend, a team's definition). tone: run | ok | bad | idle. */
export function workspaceWords(ws, now = Date.now()) {
  if (!ws || !ws.state) return null;
  const age = ws.since ? ` ${ageWords(now - ws.since)}` : '';
  switch (ws.state) {
    case 'ready': return { state: ws.state, text: 'workspace ready', tone: 'ok' };
    case 'failed': return { state: ws.state, text: 'the project workspace could not be made', tone: 'bad' };
    case 'creating': return { state: ws.state, text: `creating the project workspace…${age}`, tone: 'run' };
    default: return { state: ws.state, text: `waiting to create the project workspace…${age}`, tone: 'idle' };
  }
}

/** placeholderTask(ws): the starter task's card while the workspace is made (null: none to show). It sits
 * in the Queued column; n 0 and `placeholder` mark it as no task yet (no conversation to open). */
export function placeholderTask(ws) {
  if (!ws || !ws.waiting || !(waiting(ws) || ws.state === 'ready')) return null;
  return { n: 0, placeholder: true, title: ws.waiting, column: 'queued', state: 'queued', stateText: 'waiting for the project workspace' };
}
