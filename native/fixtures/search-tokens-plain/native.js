// search-tokens-plain — an archive as a plain list (D419): on a scroll
// screen a line of filters and one `list` after it are the screen's lazy
// list, the filters its first line, from edge to edge; two are chosen at
// once.
import { html, render, repeat } from '/vendor/xb-native.js';

const YEARS = ['2026', '2025', '2024', '2023', '2022', '2021', '2020'].map((y) => ({ value: y, label: y, badge: String(Number(y) % 9 * 7 + 3) }));
const letters = Array.from({ length: 14 }, (_, i) => ({ id: `a${i}`, from: ['Ada Lovelace', 'Grace Hopper', 'Katherine Johnson'][i % 3], subject: `Letter ${i + 1}` }));
let years = ['2026'];
const paint = () => render(html`
  <screen title="Archive" search="" searchPlaceholder="Search the archive">
    <picker style="chips" multiple .values=${years} .options=${YEARS} @select=${(e) => { years = e.values; paint(); }}/>
    <list style="plain">${repeat(letters, (l) => l.id, (l) => html`<row title=${l.from} subtitle=${l.subject} nav @tap=${() => {}}/>`)}</list>
  </screen>`);
paint();
