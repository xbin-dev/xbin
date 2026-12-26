// field-days — a month that shows which days have something on: a mark a day,
// two kinds on one day, the month the person turned to fetched when it is.
import { html, render, repeat } from '/vendor/xb-native.js';

let day = '2026-12-26', month, days = [];
async function load(m) {
  days = await (await xbin.fetch(`/api/${xbin.self}/days?month=${m}`)).json();
  paint();
}
const turn = (m) => { month = m; paint(); load(m); };

const paint = () => render(html`
  <screen title="Calendar" style="list">
    <toolbar place="bottom"><button @tap=${() => { day = '2026-12-26'; turn('2026-12'); }}>Today</button></toolbar>
    <field kind="date" calendar value=${day} month=${month} days=${days} @month=${(e) => turn(e.value)} @change=${(e) => { day = e.value; paint(); }}/>
    <list style="plain">
      ${repeat(days.filter((d) => d.day === day), (d) => d.label, (d) => html`<row title=${d.label} icon="calendar"/>`)}
    </list>
  </screen>`);

paint();
load('2026-12');
