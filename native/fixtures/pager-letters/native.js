// pager-letters — one letter after another (D419): a `pager` alone in a
// scroll screen takes the rest of it, each letter scrolling by itself; a
// swipe over a wide table stays in the table. Reply is a button with a menu
// behind it (held: Reply all, Forward).
import { html, render, repeat } from '/vendor/xb-native.js';

const table = `| Region | Q1 | Q2 | Q3 | Q4 | Total | Change on last year | Owner |
| --- | ---: | ---: | ---: | ---: | ---: | --- | --- |
| Europe | 1,204 | 1,310 | 1,422 | 1,518 | 5,454 | up 12 per cent | Katherine Johnson |
| North America | 2,011 | 1,987 | 2,044 | 2,130 | 8,172 | flat | Grace Hopper |`;
const letters = Array.from({ length: 24 }, (_, i) => ({ id: `m${i + 1}`, subject: `Letter ${i + 1}`, text: 'Short and sweet.' }));
letters[1] = { id: 'm2', subject: 'Numbers for the board', text: `Hello,\n\nthe figures by region are below. They are before the last week of December.\n\n${table}\n\nThe change column compares with the same quarter a year ago.\n\nKatherine` };
let front = 'm1';
const paint = () => {
  const i = letters.findIndex((l) => l.id === front);
  render(html`
  <screen title=${letters[i].subject}>
    <toolbar place="bottom">
      <button icon="archive" shortcut="delete" @tap=${() => {}}>Archive</button>
      <text>${`${i + 1} of ${letters.length}`}</text>
      <menu label="Reply" icon="reply" @tap=${() => {}}>
        <button icon="reply-all" shortcut="cmd+shift+r" @tap=${() => {}}>Reply all</button>
        <button icon="forward-mail" @tap=${() => {}}>Forward</button>
      </menu>
    </toolbar>
    <pager selected=${front} @change=${(e) => { front = e.key; paint(); }}>
      ${repeat(letters, (l) => l.id, (l) => html`<stack><text style="title3">${l.subject}</text><markdown source=${l.text}/></stack>`)}
    </pager>
  </screen>`);
};
paint();
