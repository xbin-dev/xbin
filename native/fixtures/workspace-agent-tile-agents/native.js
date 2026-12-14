// workspace-agent-tile-agents — the bar's control for a session's tile agents
// (D313, in the app D324): what waits for the person first ("1 needs you"),
// then what works ("1 working") — nothing when none is active — and the
// sheet it opens: a card a tile agent, each with its live mark (`live`:
// needs, agent) beside its words (the tile, the coding agent, the status
// with its running time, the last line), Answer (Open when it doesn't wait)
// and Show in conversation. The conversation behind is quiet.
//
// The script taps the control; the sheet opens.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let v = null;
let open = false;

async function load() { v = await selfApi('/ws/agents'); paint(); }

const said = () => [v.needs ? `${v.needs} ${v.needs === 1 ? 'needs' : 'need'} you` : '', v.working ? `${v.working} working` : ''].filter(Boolean).join(', ');

const agent = (a) => html`<card icon="box" title=${a.tile} subtitle=${a.harness} badge=${a.word} tone=${a.waits ? 'warn' : nothing} note=${a.note ?? nothing}
    live=${a.waits ? 'needs' : 'agent'}>
  <text style="footnote">${a.line}</text>
  <button role=${a.waits ? 'primary' : nothing} icon="external">${a.waits ? 'Answer' : 'Open'}</button>
  <button role="plain" @tap=${() => { open = false; paint(); }}>Show in conversation</button>
</card>`;

const paint = () => render(!v ? nothing : html`
  <screen title="Main" style="scroll">
    <toolbar>
      ${v.needs || v.working ? html`<button icon=${v.needs ? 'bell' : 'box'} role=${v.needs ? 'primary' : nothing} @tap=${() => { open = true; paint(); }}>${said()}</button>` : nothing}
      <button icon="list">Sessions</button>
    </toolbar>
    <transcript follow>
      <message role="user" text="Add the company name to the invoices, and keep the calendar in sync."/>
      <message role="assistant" markdown text="Two tile agents are on it: Invoices’ and Team calendar’s."/>
      <activity live text="2 tile agents working"/>
    </transcript>
    <composer value="" placeholder="Reply, or ask for something else…"/>
  </screen>
  <sheet open=${open} title="Tile agents of this session" detents=${['medium', 'large']} @dismiss=${() => { open = false; paint(); }}>
    <screen title="Tile agents of this session" style="scroll">${repeat(v.agents, (a) => a.id, agent)}</screen>
  </sheet>`);

load();
