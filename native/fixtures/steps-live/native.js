// steps-live — a coding agent at work, from a phone: the answered question
// folded to its line and its glyphs, the turn under way as one live line with
// its newest steps, a button back to the end for a reader who scrolled up.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let run = null;
const open = new Map(); // turn → its fold, as the person left it

async function load() {
  run = await (await xbin.fetch(`/api/${xbin.self}/run`)).json();
  paint();
}

const line = (s) => html`<toolcard style="line" icon=${s.icon} title=${s.title} detail=${s.took ?? nothing} state=${s.state} live=${s.live ?? nothing}/>`;
const step = (s) => (s.thought ? html`<thinking seconds=${s.thought}/>` : line(s));

const work = (t) => html`
  <steps title=${t.title} detail=${t.detail} at=${t.live ? t.at : nothing} live=${t.live ?? nothing} tone=${t.tone ?? nothing} peek=${t.live ? 2 : nothing}
    open=${open.get(t.id) ?? false} @toggle=${(e) => { open.set(t.id, e.open); paint(); }}>
    ${repeat(t.steps, (s) => s.id, step)}
  </steps>`;

const answer = (t) => html`
  <message key=${t.id} role="assistant" markdown text=${t.answer} meta=${t.took}>
    <actions menu="foot">
      <button label="Copy" icon="copy" copy=${t.answer}/>
      <button label="Share" icon="share" @tap=${() => xbin.native.share({ text: t.answer })}/>
      <button label="Quote" icon="quote" @tap=${() => {}}/>
      <button label="Select a part" icon="list" place="menu" @tap=${() => {}}/>
      <divider/>
      <button label="Why this answer" icon="question" @tap=${() => {}}/>
    </actions>
  </message>`;

const paint = () => render(html`
  <screen title=${run.title} subtitle=${run.state}>
    <transcript follow latest=${{ count: run.since }} @latest=${() => { run.since = 0; paint(); }}>
      ${repeat(run.turns, (t) => t.id, (t) => html`
        <message role="user" text=${t.ask}/>
        ${work(t)}
        ${t.answer ? answer(t) : nothing}`)}
    </transcript>
    <composer placeholder="Message" busy=${run.turns.some((t) => t.live)} @send=${() => {}} @stop=${() => {}}/>
  </screen>`);

load();
