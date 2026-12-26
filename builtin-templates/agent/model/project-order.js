// model/project-order.js — the line of a project's tasks that wait to start:
// which comes next is its person's to say (POST /projects/{pid}/tasks/order).
// The list shows the new order at once and keeps what the backend answers.
// No lit, no DOM.
//
//   waitingOrder(pj, pid)          the numbers in line, the next one first
//   orderTask(pj, pid, n, before)  n stands before `before` (null: last) → true, or false (why: pj.err)
import { projectApi } from './project-api.js';
import { movedBefore } from './project-rows.js';

const inLine = (pj, pid) => (pj.taskList(pid).items || []).filter((t) => t.place > 0);

export const waitingOrder = (pj, pid) => inLine(pj, pid).sort((a, b) => a.place - b.place).map((t) => t.n);

// put: the places of the list as `order` has them (a task that isn't in it any more has started)
function put(pj, pid, order) {
  for (const t of inLine(pj, pid)) t.place = order.indexOf(t.n) + 1;
  pj.changed();
}

export async function orderTask(pj, pid, n, before = null) {
  const was = waitingOrder(pj, pid);
  put(pj, pid, movedBefore(was, n, before));
  try {
    const r = await projectApi(pj.app, pid).order(n, before);
    if (r && Array.isArray(r.items)) put(pj, pid, r.items.map(Number));
    return true;
  } catch (e) {
    put(pj, pid, was);
    pj.err = e.message;
    return false;
  }
}
