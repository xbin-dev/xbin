// native/runs.js — the runs below a conversation: every subagent and
// workflow it started, where each stands, what it costs, and Stop for all of
// them ({kind: 'tree', root}: a screen of ui.stack). The web's is workflow.js;
// a workflow's own agents are native/flow.js.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx, fmtN, clip } from './ui.js';
import { flowKit } from '../model/flows.js';

// load runs the screen's loader once (and again on refresh), saying why it failed.
function load(s, fn) {
  if (s.loaded) return;
  s.loaded = true;
  s.err = '';
  Promise.resolve().then(() => fn(s)).catch((e) => { s.err = e.message; }).finally(() => ctx.paint());
}
const reload = (s) => () => { s.loaded = false; ctx.paint(); };
const errTpl = (s) => (s.err ? html`<section><notice tone="danger" text=${s.err}/></section>` : nothing);
const act = (s, fn) => async (...a) => {
  s.err = '';
  try { await fn(...a); } catch (e) { s.err = e.message; }
  ctx.paint();
};

const WF_WORDS = { dep: 'waiting on', slot: 'queued, at the concurrency limit', human: 'waiting for you', sleeping: 'sleeping', cancelling: 'cancelling…' };
// a run below another is indented by its depth: em spaces, never a glyph
const INDENT = '\u2003';
const DOT = { running: 'accent', queued: 'muted', blocked: 'warn', done: 'ok', error: 'danger', cancelled: 'muted' };
const costOf = (n) => (Number(n.promptTokens) || 0) + (Number(n.completionTokens) || 0);

// treeDirty re-reads an open tree after the stream said something changed:
// one request in flight, one more if anything changed meanwhile.
export function treeDirty(s) {
  if (s.busy) { s.again = true; return; }
  s.busy = true;
  ctx.app.actions.tree(s.root).then((t) => { s.tree = t; }).catch(() => {}).finally(() => {
    s.busy = false;
    ctx.paint();
    if (s.again) { s.again = false; treeDirty(s); }
  });
}

function treeTpl(s) {
  load(s, async () => { s.tree = await ctx.app.actions.tree(s.root); });
  const t = s.tree || { nodes: [], totals: {} };
  const nodes = t.nodes || [];
  const tot = t.totals || {};
  const by = tot.byStatus || {};
  const counts = ['running', 'queued', 'blocked', 'done', 'error', 'cancelled'].filter((k) => by[k]).map((k) => `${by[k]} ${k}`).join(', ') || 'idle';
  const root = nodes.find((n) => n.id === t.root);
  const maxCost = Math.max(1, ...nodes.map(costOf));
  const byParent = new Map();
  for (const n of nodes) {
    const k = n.id === t.root ? -1 : n.parentId;
    if (!byParent.has(k)) byParent.set(k, []);
    byParent.get(k).push(n);
  }
  const rows = [];
  const walk = (list) => { for (const n of (list || []).sort((a, b) => a.created - b.created)) { rows.push(n); walk(byParent.get(n.id)); } };
  walk(byParent.get(-1));
  const sub = (n) => {
    if (n.workflow && flowKit()) return flowKit().countWords(n.workflow);
    if (n.blockReason === 'dep' && (n.blockedOn || []).length) return `waiting on ${n.blockedOn.map((i) => '#' + i).join(', ')}`;
    if (n.blockReason) return WF_WORDS[n.blockReason] || n.blockReason;
    if (n.status === 'error') return n.result || 'failed';
    return n.lastStep || '';
  };
  const app = ctx.app;
  return html`<screen title="Runs" subtitle=${counts} style="list" refreshable @refresh=${reload(s)}>
    <toolbar><button icon="stop" role="destructive" confirm=${{ title: 'Stop this conversation and every run below it?', label: 'Stop all', destructive: true }}
      @tap=${act(s, async () => { await app.actions.cancelTree(s.root); s.loaded = false; })}>Stop</button></toolbar>
    ${errTpl(s)}
    <section>
      <row title="Tokens in" detail=${fmtN(tot.promptTokens)}/>
      <row title="Tokens out" detail=${fmtN(tot.completionTokens)}/>
      <row title="Model calls" detail=${fmtN(tot.llmCalls)}/>
    </section>
    <section title="Runs" badge=${String(tot.nodes || nodes.length)}>${rows.length ? repeat(rows, (n) => n.id, (n) => html`
      <row title=${INDENT.repeat(Math.min(Number(n.depth) || 0, 4)) + (n.engine === 'workflow' ? 'workflow ' : '') + (n.title || 'run ' + n.id)} subtitle=${clip(sub(n), 160) || nothing}
        tone=${DOT[n.status] || 'muted'} detail=${costOf(n) ? fmtN(costOf(n)) : nothing} nav
        @tap=${() => app.select(n.id)}>
        ${costOf(n) ? html`<progress value=${costOf(n) / maxCost}/>` : nothing}
      </row>`) : html`<empty title=${s.tree ? 'No runs' : 'Loading…'}/>`}</section>
  </screen>`;
}

export const runsScreens = { tree: treeTpl };
