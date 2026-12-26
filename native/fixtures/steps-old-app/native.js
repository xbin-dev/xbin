// steps-old-app — a conversation in an app from before `steps`: asked for with
// supports(), so each step is the framed card it was; what is soft (a line
// under the answer, a button back to the end, a mark on a row) is left out.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';

let turn = null;
async function load() {
  turn = await (await xbin.fetch(`/api/${xbin.self}/turn`)).json();
  paint();
}

const tool = (s) => html`<toolcard style="line" icon=${s.icon} title=${s.title} detail=${s.took} chips=${[{ text: s.took }]} state=${s.state}/>`;
const work = (t) => (native.supports('steps') ? html`<steps title=${`Worked for ${t.took}`}>${repeat(t.steps, (s) => s.id, tool)}</steps>` : repeat(t.steps, (s) => s.id, tool));

const paint = () => render(html`
  <screen title="Disk space">
    <transcript follow latest=${{ count: 2 }} @latest=${() => {}}>
      <message role="user" text=${turn.ask}/>
      ${work(turn)}
      <message role="assistant" text=${turn.answer} meta=${turn.took}>
        <actions menu="foot"><button label="Copy" icon="copy" copy=${turn.answer}/><button label="Quote" icon="quote" @tap=${() => {}}/></actions>
      </message>
    </transcript>
    <composer placeholder="Message" value=${nothing} @send=${() => {}}/>
  </screen>`);

load();
