// steps-open — the work behind an answer, opened: a thought, tool calls that
// ran, failed and were stopped, one of them open, a sub-agent whose own steps
// step in under it, a remark said on the way, and a turn that was stopped.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let turns = [];
const open = new Set();

async function load() {
  ({ turns } = await (await xbin.fetch(`/api/${xbin.self}/turns`)).json());
  for (const t of turns) for (const k of t.open ?? []) open.add(k);
  paint();
}

const fold = (id) => (e) => { if (e.open) open.add(id); else open.delete(id); paint(); };
const isOpen = (id) => open.has(id);

const KINDS = {
  thought: (s) => html`<thinking seconds=${s.seconds} text=${s.text} open=${isOpen(s.id)} @toggle=${fold(s.id)}/>`,
  said: (s) => html`<message role="assistant" markdown text=${s.text}/>`,
  note: (s) => html`<step glyph=${s.glyph} text=${s.text} tone="warn"/>`,
  shown: (s) => html`<image src=${s.src} alt=${s.text} height="s"/>`,
  tool: (s) => html`
    <toolcard style="line" icon=${s.icon} title=${s.title} detail=${s.took ?? nothing} state=${s.state} live=${s.live ?? nothing} muted=${s.old ?? nothing}
      chips=${s.chips ?? nothing} open=${isOpen(s.id)} @toggle=${fold(s.id)} @open=${s.goes ? () => xbin.native.open(`#run=${s.goes}`) : nothing}>
      ${s.out ? html`<code wrap>${s.out}</code>` : nothing}
      ${s.steps ? work(s) : nothing}
    </toolcard>`,
};
const work = (t) => html`
  <steps title=${t.work ?? t.title} detail=${t.detail ?? nothing} at=${t.at ?? nothing} live=${t.live ?? nothing} tone=${t.tone ?? nothing} muted=${t.old ?? nothing}
    peek=${t.peek ?? nothing} open=${isOpen(`${t.id}/w`)} @toggle=${fold(`${t.id}/w`)}>
    ${repeat(t.steps, (s) => s.id, (s) => KINDS[s.kind](s))}
  </steps>`;

const paint = () => render(html`
  <screen title="Release notes">
    <transcript follow>
      ${repeat(turns, (t) => t.id, (t) => html`
        <message role="user" text=${t.ask}/>
        ${work(t)}
        ${t.answer ? html`<message role="assistant" text=${t.answer} meta=${t.took}/>` : nothing}`)}
    </transcript>
    <composer placeholder="Message" @send=${() => {}}/>
  </screen>`);

load();
