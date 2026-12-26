// steps-kinds — everything the work behind an answer may hold: remarks,
// pictures, files, a card, a framed tool call among the lines, work within the
// work; how a turn that went well, is noted or is quieter looks; three newest
// steps under a live line that say nothing alike.
import { html, render, repeat } from '/vendor/xb-native.js';

let run = null;
const open = new Set(['w']);
async function load() {
  run = await (await xbin.fetch(`/api/${xbin.self}/run`)).json();
  paint();
}
const fold = (id) => (e) => { if (e.open) open.add(id); else open.delete(id); paint(); };

const KINDS = {
  markdown: (s) => html`<markdown source=${s.text}/>`,
  text: (s) => html`<text style="footnote" tone="muted">${s.text}</text>`,
  notice: (s) => html`<notice tone="warn" text=${s.text}/>`,
  image: (s) => html`<image src=${s.src} alt=${s.text} height="s"/>`,
  files: (s) => html`<files files=${s.files}/>`,
  card: (s) => html`<card title=${s.title} icon="list-checks" badge=${s.badge}><text>${s.text}</text></card>`,
  message: (s) => html`<message role="assistant" text=${s.text}/>`,
  framed: (s) => html`<toolcard style="card" icon="globe" title=${s.title} state="ok"/>`,
  tool: (s) => html`<toolcard style="line" icon="photo" title=${s.title} detail=${s.took} state="ok" open=${open.has(s.id)} @toggle=${fold(s.id)}><files files=${s.files}/></toolcard>`,
  steps: (s) => html`<steps title=${s.title} detail=${s.took} tone=${s.tone}><text>${s.text}</text></steps>`,
};

const paint = () => render(html`
  <screen title="Site check" style="scroll">
    <transcript>
      <steps title="Worked for 40 s" detail=${`${run.steps.length} steps`} tone="ok" open=${open.has('w')} @toggle=${fold('w')}>
        ${repeat(run.steps, (s) => s.id, (s) => KINDS[s.kind](s))}
      </steps>
      <steps title="Watching the deploy" live="agent" peek=${3}>${repeat(run.now, (s) => s.id, (s) => KINDS[s.kind](s))}</steps>
    </transcript>
  </screen>`);

load();
