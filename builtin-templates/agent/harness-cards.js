// harness-cards.js — a coding harness's conversation on the web, beside its
// transcript (D147 §3.4, §8 U3), hooked on the web's seams (web-ext.js):
//
//   top    the context in use as a ring, the cost beside it, and in their
//          tip the figures and what the conversation changed (D413)
//   pin    the harness's live plan, folded to a line beside the pinned task
//          (D133's pattern), unfolding to its entries
//
// Its calls' cards are xbind's chat kit's (D224: /vendor/chat/cards.js,
// through chat-kit.js) — one card per ACP tool kind (execute: the command,
// its output's tail, the exit code; edit: its patches, +a −d; read, search,
// fetch, delete / move, think, switch_mode, other), a harness-internal
// subagent (a Claude Task) with the blocks that ran under it nested inside —
// the same card the template's own tools get. The words are the kit's, read
// from the call's record (model/harness-heads.js acpRecord).
import { html, nothing } from '/vendor/lit-all.min.js';
import { ext, ctx } from './web-ext.js';
import { harnessOf, planOf, usageBadge, countsWords } from './model/harness.js';
import { factsLine } from './facts.js';

const icon = (name) => (name ? html`<bx-icon name=${name}></bx-icon>` : nothing);
// a plan entry's state, said by its square's title (the square's fill is the colour)
const PLAN_WORD = { pending: 'to do', in_progress: 'in progress', completed: 'done' };

ext.register({
  top: (v) => (v ? topTpl(v) : null),
  pin: (v) => { const p = v && planOf(harnessOf(v.run)); return p ? planTpl(v.run.id, p) : null; },
});

// The ring is xbind's (/vendor/chat/gauge.js, chat kit revision 14); an instance on an older xbind says the share in figures.
let gauge = null;
import('/vendor/chat/gauge.js').then((m) => { gauge = m; ctx.paint(); }, () => {});

// --- the head: usage, what changed; the plan pin ------------------------------------------------

let planOpen = 0; // the run whose plan is unfolded

function topTpl(v) {
  const h = harnessOf(v.run);
  if (!h) return null;
  const u = usageBadge(h.usage), c = countsWords(h.counts);
  if (!u && !c.length) return null;
  const x = h.usage || {}, used = Number(x.used) || 0, of = Number(x.size) || 0;
  const cost = u && u.cost;
  const did = c.length ? `${c.join(', ')}${cost ? `, ${cost}` : ''}.` : cost ? `${cost} so far.` : '';
  const figures = used || of ? `Context ${gauge ? gauge.figures({ used, of }) : u.head}.` : '';
  return html`<span class="hmark husage ${u ? u.tone : ''}" data-tip=${[figures, did].filter(Boolean).join(' ')}>${gauge && figures ? gauge.ring({ used, of, label: 'Context' })
    : u ? html`<span>${u.head}</span>` : html`<bx-icon name="diff" label="What it did"></bx-icon>`}${cost ? html`<span class="w hcost">${cost}</span>` : nothing}</span>`;
}

function planTpl(id, p) {
  const open = planOpen === id;
  const toggle = () => { planOpen = open ? 0 : id; ctx.paint(); };
  const next = p.entries.find((e) => e.status !== 'completed');
  const line = p.now ? `now: ${p.now}` : next ? `next: ${next.content}` : 'all done';
  return html`<div class="taskpin planpin ${open ? 'open' : ''}">
    <button class="tasktoggle" aria-expanded=${open ? 'true' : 'false'} data-tip="The plan. The coding agent's own, as it keeps it." @click=${toggle}>${icon('clipboard')}${factsLine(['Plan', `${p.done}/${p.total}`])}${icon(open ? 'caret-down' : 'caret-right')}</button>
    ${open ? html`<ol class="planlist">${p.entries.map((e) => html`<li class="pe ${e.status || 'pending'}">
        <span class="pg" role="img" aria-label=${PLAN_WORD[e.status] || PLAN_WORD.pending} data-tip=${PLAN_WORD[e.status] || PLAN_WORD.pending}></span><span class="pt">${e.content}</span>${e.priority === 'high' ? html`<span class="pp">high</span>` : nothing}</li>`)}</ol>`
      : html`<span class="taskline" data-tip=${line}>${line}</span>`}
  </div>`;
}

// --- styles -----------------------------------------------------------------------------------

const CSS = `
.top .planpin .planlist { margin: 2px 0 0; padding: 0; list-style: none; display: grid; gap: 2px; max-height: 40vh; overflow: auto; }
.top .planpin .pe { display: flex; gap: 8px; align-items: baseline; }
/* a plan entry's square: hollow to do, the accent in progress, filled done */
.top .planpin .pg { flex: none; align-self: center; box-sizing: border-box; width: 8px; height: 8px; border: 1px solid var(--bx-muted); }
.top .planpin .pe.in_progress .pg { border-color: var(--bx-accent); background: var(--bx-accent); }
.top .planpin .pe.completed .pg { border-color: var(--bx-ok); background: var(--bx-ok); }
.top .planpin .pe.completed .pt { color: var(--bx-muted); }
.top .planpin .pp { font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted);
  border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); padding: 0 4px; }
.husage { font-variant-numeric: tabular-nums; }
`;
const style = document.createElement('style');
style.dataset.of = 'harness-cards';
style.textContent = CSS;
document.head.append(style);
