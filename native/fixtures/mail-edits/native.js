// mail-edits — an assistant's rewrite of a draft (`edits`, D419): the runtime
// compares the two texts word by word, the person accepts and rejects change
// by change, and what stands so far is the reply. One change was taken, one
// refused, the third is in focus. Under it the subject's rewrite while it is
// being saved (`disabled`).
import { html, render, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let draft = null, now = null, saving = false;
let state = { decisions: [], text: '', open: 0 };

async function load() {
  draft = await selfApi('/drafts/d-7');
  state.text = draft.body;
  paint();
}

async function apply() {
  saving = true;
  paint();
  await selfApi('/drafts/d-7', { method: 'PUT', body: { body: state.text } });
  now = 'Saved';
  paint();
}

const paint = () => render(!draft ? nothing : html`
  <screen title="Reply to Marta" subtitle="Draft">
    <toolbar><button role="primary" ?disabled=${state.open > 0 || saving} @tap=${apply}>Apply</button></toolbar>
    <transcript>
      <message role="user" text="Fix my grammar and make it a bit more formal."/>
      <edits before=${draft.body} after=${draft.suggestion} decisions=${state.decisions}
        @decide=${(e) => { state = e; paint(); }}/>
      <text style="footnote" tone="muted">Subject</text>
      <edits before=${draft.subject} after=${draft.subjectSuggestion} disabled/>
      ${now ? html`<text>${now}</text>` : nothing}
    </transcript>
  </screen>`);

load();
