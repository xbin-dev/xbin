// workspace-agent-starting — the workspace agent's native view while it
// starts (D319, in the app D324): xbind holds the first read while it builds
// and starts the person's backend, and the view is already the agent's — its
// screen, the status under the live mark (`live` work), and a message box the
// person types into at once; its text becomes the session's draft when the
// view takes over. After 20 s the status says it takes longer, and why.
//
// The script types into the box and waits past 20 s.
import { html, render, nothing } from '/vendor/xb-native.js';

const WORDS = {
  starting: 'Starting your workspace agent…',
  slow: 'Still starting your workspace agent. Its first start sets it up, and some installs compile it first, so this can take a while. This page keeps trying.',
  hint: 'Your message stays here while the agent starts.',
};
let state = 'starting';
let draft = '';
setTimeout(() => { state = 'slow'; paint(); }, 20000);

const paint = () => render(html`<nav>
  <screen title="Workspace agent" style="scroll">
    <card live="work"><text>${WORDS[state]}</text></card>
    <composer value=${draft} placeholder="Ask for an outcome…" hint=${WORDS.hint} @input=${(e) => { draft = e.value; paint(); }}/>
  </screen></nav>${nothing}`);

paint();
