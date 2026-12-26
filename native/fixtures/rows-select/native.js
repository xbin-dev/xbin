// rows-select — picking and ordering: a compact list whose rows are picked
// (circles, how many in the title, what to do with them below) and dragged to
// another place. The keys are the tile's own and may hold anything. The script
// picks two, lets one go and drops the last step on top.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let steps = [['db:copy', 'Copy the database', 'takes about 4 min'], ['app.stop', 'Stop the old version', ''], ['dns', 'Point the name at the new one', 'TTL 60 s'], ['app.start', 'Start the new version', ''], ['mail/all', 'Write to everybody', 'draft ready']];
let picking = true, picked = ['dns', 'gone'];
const move = ({ key, before }) => {
  const s = steps.find((x) => x[0] === key);
  const rest = steps.filter((x) => x !== s);
  rest.splice(before === null ? rest.length : rest.findIndex((x) => x[0] === before), 0, s);
  steps = rest;
  paint();
};
const paint = () => render(html`
  <screen title=${picking ? `${picked.length} selected` : 'Runbook'} style="list">
    <toolbar><button @tap=${() => { picking = !picking; picked = []; paint(); }}>${picking ? 'Done' : 'Select'}</button></toolbar>
    <list density="compact" selecting=${picking} selected=${picked} reorder
          @selecting=${(e) => { picking = e.value; paint(); }} @select=${(e) => { picked = e.keys; paint(); }} @move=${move}>
      ${repeat(steps, (s) => s[0], ([, title, note], i) => html`<row title=${`${i + 1}. ${title}`} subtitle=${note || nothing} @tap=${() => {}}/>`)}
      <section title="Later" reorder><row title="Delete the old one" subtitle="in a week" @tap=${() => {}}/><row title="Tell the team" @tap=${() => {}}/></section>
      <section title="Done" reorder=${false}><row title="Book the hour" subtitle="yesterday" @tap=${() => {}}/></section>
    </list>
    ${picking ? html`<toolbar place="bottom"><button icon="check" disabled=${!picked.length}>Mark done</button><button icon="trash" role="destructive" disabled=${!picked.length}>Delete</button></toolbar>` : nothing}
  </screen>`);
paint();
