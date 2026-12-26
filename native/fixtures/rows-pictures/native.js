// rows-pictures — files and products with a small picture where an icon stands:
// rows of one, two and three lines, in a tree, one still on its way, one that
// can't be loaded, one without a picture among the others.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

const small = await (await xbin.fetch(`/api/${xbin.self}/pictures`)).json(); // (the small copies, by name)
const pic = (name) => ({ src: `files/${name}.jpg`, low: small[name] });
const TREE = [
  { name: 'holiday', open: true, level: 0, icon: 'folder' },
  { name: 'harbour.jpg', level: 1, picture: pic('harbour') },
  { name: 'gone.jpg', level: 1, picture: { src: 'files/gone.jpg' } },
  { name: 'route.md', level: 1, icon: 'doc' }];
const FILES = [
  { name: 'dunes.jpg', facts: '2.4 MB', at: '2026-12-24T09:12:00Z', picture: pic('dunes'), live: 'work' },
  { name: 'slow.jpg', facts: '8.1 MB', at: '2026-12-23T17:40:00Z', picture: { low: 'thumbs/slow.jpg' }, unread: true },
  { name: 'budget.xlsx', facts: '18 KB', at: '2026-12-20T08:00:00Z', picture: {}, icon: 'doc' }];
const THINGS = [
  { name: 'Desk lamp, brass', by: 'Workshop north', text: 'Dimmable, with a cloth cable two metres long. The shade turns.', price: '€89', picture: pic('lamp') },
  { name: 'Kettle', by: 'Workshop south', text: 'One litre.', price: '€42', picture: pic('kettle') }];

render(html`
  <screen title="Pictures" style="list">
    <list style="plain">
      <section title="Tree">${repeat(TREE, (f) => f.name, (f) => html`
        <row title=${f.name} level=${f.level} open=${f.open ?? nothing} icon=${f.icon ?? nothing} picture=${f.picture ?? nothing} @tap=${() => {}}/>`)}</section>
      <section title="Files">${repeat(FILES, (f) => f.name, (f) => html`
        <row title=${f.name} subtitle=${f.facts} detailAt=${f.at} detailFormat="date" detailPlace="title" picture=${f.picture} icon=${f.icon ?? nothing}
          live=${f.live ?? nothing} unread=${f.unread ?? nothing} nav @tap=${() => {}}/>`)}</section>
      <section title="Things">${repeat(THINGS, (t) => t.name, (t) => html`
        <row title=${t.name} subtitle=${t.by} text=${t.text} detail=${t.price} detailPlace="title" picture=${t.picture} @tap=${() => {}}/>`)}</section>
    </list>
  </screen>`);
