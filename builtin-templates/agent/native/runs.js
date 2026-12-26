// native/runs.js — the runs below a conversation: every subagent and
// workflow it started, each under the one that started it — how it stands,
// what it is at, how long it took, what it spent where that is much — and Stop for all of them
// ({kind: 'tree', root}: a screen of ui.stack; the web's is workflow.js). A
// tap opens a run's conversation, a workflow's its own screen
// (native/flow.js). The rows are model/run-tree.js.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx, push } from './ui.js';
import { rev } from './caps.js';
import { flowKit } from '../model/flows.js';
import { treeRows } from '../model/run-tree.js';
import { fmtTokens } from '../model/project-overview.js';

const ICON = { root: 'chat', workflow: 'branch', coding: 'terminal', agent: 'agent' };

// treeDirty re-reads an open tree after the stream said something changed:
// one request in flight, one more if anything changed meanwhile.
export function treeDirty(s) {
  if (s.busy) { s.again = true; return; }
  s.busy = true;
  ctx.app.actions.tree(s.root).then((t) => { s.tree = t; s.err = ''; }, (e) => { if (!s.tree) s.err = e.message; }).finally(() => {
    s.busy = false;
    ctx.paint();
    if (s.again) { s.again = false; treeDirty(s); }
  });
}

function treeTpl(s) {
  if (!s.tree && !s.busy && !s.err) treeDirty(s);
  const app = ctx.app, kit = flowKit(), only = s.only || '';
  const t = s.tree ? treeRows(s.tree, { only, words: kit }) : null, c = t && t.counts, live = !!c && c.work + c.waits > 0;
  const stop = async () => { s.err = ''; try { await app.actions.cancelTree(s.root); treeDirty(s); } catch (e) { s.err = e.message; ctx.paint(); } };
  const tree = rev('row', 4);
  return html`<screen title="Runs" subtitle=${t ? t.words : nothing} style="list" refreshable @refresh=${() => treeDirty(s)}>
    ${live ? html`<toolbar><button icon="stop" role="destructive" confirm=${{ title: 'Stop this conversation and every run below it?', label: 'Stop all', destructive: true }} @tap=${stop}>Stop</button></toolbar>` : nothing}
    ${s.err ? html`<notice tone="danger" text=${s.err}><button @tap=${() => { s.err = ''; treeDirty(s); }}>Try again</button></notice>` : nothing}
    ${c && c.all > 6 && (c.failed || live) && rev('picker', 4) ? html`<picker style="chips" value=${only || 'all'} options=${[{ value: 'all', label: 'All', badge: String(c.all) }, ...(live ? [{ value: 'work', label: 'At work', badge: String(c.work + c.waits) }] : []), ...(c.failed ? [{ value: 'failed', label: 'Failed', badge: String(c.failed), tone: 'danger' }] : [])]}
      @change=${(e) => { s.only = e.value === 'all' ? '' : String(e.value); ctx.paint(); }}/>` : nothing}
    ${!t ? (s.err ? nothing : html`<list style="plain"><section><skeleton kind="row"/><skeleton kind="row"/><skeleton kind="row"/></section></list>`) : html`<list style="plain">
      <section>${t.rows.length ? repeat(t.rows, (r) => r.id, (r) => html`<row title=${tree || !r.level ? r.title : '\u2003'.repeat(Math.min(r.level, 4)) + r.title} titleLines="2" level=${tree ? r.level : nothing} subtitle=${r.line || nothing} subtitleLines="2"
          icon=${ICON[r.kind]} tone=${r.tone || 'muted'} live=${r.live || nothing} detail=${r.took || nothing} detailPlace="title" chips=${r.much ? [{ text: `${fmtTokens(r.tokens)} tokens` }] : nothing} nav
          @tap=${() => (r.kind === 'workflow' ? push({ kind: 'flow', run: r.id }) : app.select(r.id))}/>`) : html`<empty title="Nothing here"/>`}</section>
      <section title="Spent"><kv rows=${[{ label: 'Tokens in', value: fmtTokens(t.spent.in) }, { label: 'Tokens out', value: fmtTokens(t.spent.out) }, { label: 'Model calls', value: String(t.spent.calls) }, ...(t.places ? [{ label: 'At the model now', value: `${t.places.used} of ${t.places.max}` }] : [])]}/></section>
    </list>`}
  </screen>`;
}

export const runsScreens = { tree: treeTpl };
