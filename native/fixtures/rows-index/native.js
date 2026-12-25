// rows-index — a long list by letter: a plain list whose sections carry an
// `index` (the strip along the edge), headers that stay, a header's own button.
import { html, render, repeat } from '/vendor/xb-native.js';

const people = ['Ada Okafor', 'Alan Reyes', 'Bea Lindqvist', 'Bo Tanaka', 'Chidi Eze', 'Dana Novak', 'Eli Brandt', 'Farah Aziz', 'Goran Ilic', 'Hana Sato', 'Ines Costa', 'Jonas Berg', 'Mo Farah', 'Priya Raman'];
const letters = [...new Set(people.map((p) => p[0]))];
render(html`
  <screen title="People" style="list" search="">
    <list style="plain" density="regular">
      <section title="Favourites" more="Edit" @more=${() => {}} index="\u2605"><row title="Ada Okafor" avatar=${{ name: 'Ada Okafor' }}/></section>
      ${repeat(letters, (l) => l, (l) => html`<section title=${l} index=${l}>${people.filter((p) => p[0] === l).map((p) => html`<row key=${p} title=${p} avatar=${{ name: p }} @tap=${() => {}}/>`)}</section>`)}
    </list>
  </screen>`);
