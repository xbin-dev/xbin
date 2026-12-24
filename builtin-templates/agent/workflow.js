// workflow.js — the run tree (#workflow, as the pane has been called since
// before there were workflows; those are a card in the chat: chat-kit.js,
// model/flows.js): the tree of a conversation's runs — its root, their
// subagents and theirs (GET /runs/{root}/tree) — a row per run with its
// status, its spend and what it waits on; a click opens that run, Stop
// cancels the whole subtree. makeWorkflow({selectRun}) wires the pane and
// answers open(rootId) (the head's Runs), close(), dirty() (re-read
// after the stream reported a change: agent.js paint), load() and shown.
import { esc } from '/vendor/bx-kit.js';
import * as actions from './model/actions.js';
import { flowKit } from './model/flows.js'; // a workflow's node in a line (D411)
import { debugMenu } from './debug-open.js'; // a row's right-click: Diagnose context on that run (D355)

const $ = (id) => document.getElementById(id);
const num = (v) => Number(v) || 0;
const clip = (s, n) => { s = String(s ?? ''); return s.length > n ? s.slice(0, n) + '…' : s; };
// Group digits for readability: 123123 → "123 123" (narrow no-break space).
const fmtN = (n) => String(Math.round(Number(n) || 0)).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');

const WF_WORDS = { dep: 'waiting on', slot: 'queued: at the limit of model calls',
                   human: 'waiting for you', sleeping: 'sleeping', cancelling: 'cancelling…' };

// A run with no relatives gets no button at all, so the tree costs a
// plain single run nothing: no extra element in the head, and no /tree request.
function wfCostOf(n) { return num(n.promptTokens) + num(n.completionTokens); }

// nodeRow is a row of the pane; wfSel: the selected run.
function nodeRow(n, maxCost, wfSel) {
  const cost = wfCostOf(n);
  const pct = maxCost > 0 ? Math.round(100 * cost / maxCost) : 0;
  const blocked = n.blockReason === 'dep' && (n.blockedOn || []).length;
  // the second line: what holds it, or what it last did — with its glyph (D184)
  let sub = '', cls = '', ic = '';
  if (n.workflow && flowKit()) sub = flowKit().countWords(n.workflow);
  else if (blocked) { sub = `waiting on ${n.blockedOn.map((i) => '#' + i).join(', ')}`; cls = 'blk'; ic = 'error'; }
  else if (n.blockReason) { sub = WF_WORDS[n.blockReason] || n.blockReason; cls = 'blk'; ic = 'wait'; }
  else if (n.status === 'error') { sub = n.result || 'failed'; cls = 'bad'; ic = 'warning'; }
  else if (n.lastStep) { sub = n.lastStep; }
  return `<div class="wfn${wfSel === n.id ? ' on' : ''}" data-n="${num(n.id)}" style="--d:${Math.min(num(n.depth), 4)}">
    <span class="nm"><span class="dot ${esc(n.status)}"></span>${n.engine === 'workflow' ? '<span class="muted">workflow</span>' : ''}<span class="tt">${esc(n.title || 'run ' + n.id)}</span></span>
    <span class="cost">${cost ? fmtN(cost) : ''}${cost ? `<i class="share"><i style="width:${pct}%"></i></i>` : ''}</span>
    <span class="sub ${cls}">${ic ? `<bx-icon name="${ic}"></bx-icon>` : ''}${esc(clip(sub, 160))}</span>
  </div>`;
}

export function makeWorkflow({ selectRun }) {
  let wfOpen = false, wfRoot = null, wfSetKey = '', wfValKey = '', wfSel = null;

  function openWorkflow(rootId) {
    if (rootId == null) return;
    wfOpen = true; wfRoot = rootId; wfSetKey = ''; wfValKey = '';
    $('workflow').hidden = false;
    $('main').classList.add('wfon');
    loadTree();
  }

  function closeWorkflow() {
    wfOpen = false;
    $('workflow').hidden = true;
    $('main').classList.remove('wfon');
  }

  async function loadTree() {
    if (!wfOpen || wfRoot == null) return;
    let t;
    try { t = await actions.tree(wfRoot); } catch { return; }
    if (!wfOpen) return;
    renderWorkflow(t);
  }

  // treeDirty re-reads the tree after the stream reported a change: at most one
  // request in flight, and one more if anything changed while it was.
  let treeBusy = false, treeAgain = false;
  function treeDirty() {
    if (treeBusy) { treeAgain = true; return; }
    treeBusy = true;
    loadTree().finally(() => {
      treeBusy = false;
      if (treeAgain) { treeAgain = false; treeDirty(); }
    });
  }

  // The tree is re-read on every link/status event. A wholesale rebuild would
  // drop the hovered row out from under the pointer and kill a button
  // mid-click, so rebuild only when the node SET changes, and patch values
  // otherwise.
  function renderWorkflow(t) {
    const nodes = t.nodes || [];
    const setKey = nodes.map((n) => n.id).join(',');
    const valKey = JSON.stringify(nodes.map((n) => [n.status, n.updated, n.promptTokens, n.blockReason, n.workflow]));
    paintWorkflowHeader(t);
    if (setKey !== wfSetKey) { wfSetKey = setKey; wfValKey = valKey; return buildWorkflow(t); }
    if (valKey === wfValKey) return;
    wfValKey = valKey;
    patchWorkflow(t);
  }

  function paintWorkflowHeader(t) {
    const by = (t.totals && t.totals.byStatus) || {};
    const root = (t.nodes || []).find((n) => n.id === t.root);
    $('wf-title').textContent = root ? (root.title || 'run ' + t.root) : 'runs';
    $('wf-title').dataset.tip = $('wf-title').textContent;
    const parts = [];
    for (const k of ['running', 'queued', 'blocked', 'done', 'error', 'cancelled']) {
      if (by[k]) parts.push(`${by[k]} ${k}`);
    }
    const n = (t.totals || {}).nodes || 0;
    $('wf-counts').textContent = [`${n} run${n === 1 ? '' : 's'}`, ...parts].join(', ');
    const tot = t.totals || {};
    // A rate, not just a total: a total is alarming, a rate is actionable. Each fact its own element, as facts.js's
    // factsLine draws them (#wf-cost is a .facts.line: one line)
    const el = (className, textContent) => Object.assign(document.createElement('span'), { className, textContent });
    $('wf-cost').replaceChildren(...[`Σ ${fmtN(tot.promptTokens)}↑ ${fmtN(tot.completionTokens)}↓`, `${fmtN(tot.llmCalls)} calls`, `${tot.active}/${tot.limit} running`]
      .flatMap((x, i) => [...(i ? [el('fsep', ' ')] : []), el('fact', x)]));
  }

  function buildWorkflow(t) {
    const nodes = t.nodes || [];
    const maxCost = Math.max(1, ...nodes.map(wfCostOf));
    // Sorted by creation within a parent, never by status: status-sorting makes
    // rows jump under the cursor on every poll.
    const byParent = new Map();
    for (const n of nodes) {
      const k = n.id === t.root ? -1 : n.parentId;
      if (!byParent.has(k)) byParent.set(k, []);
      byParent.get(k).push(n);
    }
    const out = [];
    const walk = (list) => {
      for (const n of (list || []).sort((a, b) => a.created - b.created)) {
        out.push(nodeRow(n, maxCost, wfSel));
        walk(byParent.get(n.id));
      }
    };
    walk(byParent.get(-1));
    const body = $('wf-body');
    body.innerHTML = out.join('') || '<div class="empty">No runs below it</div>';
    body.querySelectorAll('[data-n]').forEach((el) => {
      el.onclick = () => selectRun(+el.dataset.n);
      el.oncontextmenu = (e) => debugMenu(e, +el.dataset.n, el.textContent.trim().slice(0, 80), 'workflow');
    });
  }

  function patchWorkflow(t) {
    const nodes = t.nodes || [];
    const maxCost = Math.max(1, ...nodes.map(wfCostOf));
    for (const n of nodes) {
      const el = $('wf-body').querySelector(`[data-n="${num(n.id)}"]`);
      if (!el) continue;
      const dot = el.querySelector('.dot');
      if (dot) dot.className = 'dot ' + n.status;
      const tmp = document.createElement('div');
      tmp.innerHTML = nodeRow(n, maxCost, wfSel);
      el.querySelector('.cost').innerHTML = tmp.querySelector('.cost').innerHTML;
      const sub = tmp.querySelector('.sub');
      el.querySelector('.sub').className = sub.className;
      el.querySelector('.sub').textContent = sub.textContent;
    }
  }

  // The pane's header: ✕ closes it; Stop cancels the whole subtree, after a confirm.
  $('wf-close').onclick = () => closeWorkflow();
  $('wf-stop').onclick = async () => {
    if (wfRoot == null || !confirm('Stop this conversation and every run below it?')) return;
    try { await actions.cancelTree(wfRoot); }
    catch (e) { return alert(e.message); }
    loadTree();
  };

  return { open: openWorkflow, close: closeWorkflow, dirty: treeDirty, load: loadTree, get shown() { return wfOpen; } };
}
