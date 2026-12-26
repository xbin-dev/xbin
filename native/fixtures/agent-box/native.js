// agent-box — a conversation whose composer is one box (composer rev 5,
// `style="box"`): idle, on one line, its controls beside the words; the mic
// where Send is while nothing is written (`dictate`). The words the person
// said and accepted arrive as an `input`, like typing.
import { html, render } from '/vendor/xb-native.js';

const st = { draft: '', model: 'maple-4.1', effort: 'high', turns: [
  { role: 'user', text: 'Why does the invoice export run twice on Mondays?' },
  { role: 'assistant', text: 'Two schedules match on a Monday: **the daily one** at 03:00 and **the weekly one** at 03:00 on the first day of the week.\n\nBoth call `export()` with the same range, so the second run writes the same rows again. The file in `finance/exports` is replaced, which is why nobody saw it, but the mail goes out twice.\n\nI would keep the daily schedule and give the weekly one its own report:\n\n1. `export(day)` stays as it is.\n2. `report(week)` reads the seven files that are there.\n3. The Monday mail is sent by the report alone.' },
  { role: 'user', text: 'Do that.' },
  { role: 'assistant', text: 'Done. The weekly schedule now calls `report(week)`; the test for a Monday passes, and the mail of last Monday, sent again to me only, holds one table instead of two.' },
] };
const send = (e) => { st.turns.push({ role: 'user', text: e.value }); st.draft = ''; paint(); };

const paint = () => render(html`<screen title="Invoice export" style="scroll">
  <toolbar><button icon="ellipsis" @tap=${() => {}}>More</button></toolbar>
  <transcript follow>${st.turns.map((t) => html`<message role=${t.role} markdown=${t.role === 'assistant'} text=${t.text}/>`)}</transcript>
  <composer style="box" dictate value=${st.draft} placeholder="Follow up" upload=${{ method: 'PUT', path: 'upload?name={name}' }}
    @input=${(e) => { st.draft = e.value; paint(); }} @send=${send}>
    <toolbar>
      <picker label="Model" value=${st.model} options=${[{ value: 'maple-4.1', label: 'maple-4.1' }, { value: 'birch-k3', label: 'birch-k3' }]} @change=${(e) => { st.model = e.value; paint(); }}/>
      <picker label="Effort" value=${st.effort} options=${[{ value: 'low', label: 'Low' }, { value: 'high', label: 'High' }]} @change=${(e) => { st.effort = e.value; paint(); }}/>
    </toolbar>
  </composer>
</screen>`);
paint();
