// agent-dock-kinds — a dock at a screen's foot with no composer: everything
// it may hold, past half of the screen, where it scrolls in itself.
import { html, render } from '/vendor/xb-native.js';

const paint = () => render(html`<screen title="Release 41" style="list">
  <list style="plain">
    ${['Tests', 'Build for the phone', 'Notes for the shop', 'Sign and send'].map((t, i) => html`<row title=${t} detail=${['4 min', '11 min', '', ''][i]} tone=${['ok', 'ok', 'warn', 'muted'][i]}/>`)}
  </list>
  <dock tone="accent">
    <notice tone="info" title="Nothing is sent before you say so"/>
    <text style="footnote" tone="muted">Asked 6 minutes ago</text>
    <question title="Which shop?" style="rows" schema=${{ type: 'object', required: ['shop'], properties: { shop: { type: 'string', enum: ['test', 'open'], enumNames: ['The testers', 'Everybody'] } } }} @submit=${() => {}} @skip=${() => {}}/>
    <plan title="Release" entries=${[{ text: 'Tests', status: 'completed' }, { text: 'Notes for the shop', status: 'in_progress' }, { text: 'Sign and send', status: 'pending' }]}/>
    <row icon="doc" title="Notes for the shop" subtitle="412 words" nav @tap=${() => {}}/>
    <steps title="Building"><step glyph="+" text="Signed with the test key"/></steps>
    <card title="Price" subtitle="as before"/>
    <request kind="call" id="rq-41"/>
    <button @tap=${() => {}}>Not now</button>
  </dock>
</screen>`);
paint();
