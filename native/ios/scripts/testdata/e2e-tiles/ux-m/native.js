// ux-m — files, sound, film, places and attaching, a part per deep link, for
// the UI tests (XbinUxMTests, D419). Whatever the tile hears it writes in a
// row at the top.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

const mine = `/api/${xbin.self}`;
const heard = [];
const added = [];
let note = '', words = '', sheet = false, letter = '';
const say = (w) => { heard.unshift({ id: heard.length, w }); paint(); };
const up = { method: 'PUT', path: 'up/{name}' };
const came = (where) => (e) => { if (e.response?.src) added.push(e.response); say(`${where} ${e.name} ${e.response?.size ?? e.response?.error}`); };

const papers = [
  { id: 'offer', name: 'Offer.pdf', mime: 'application/pdf', src: `${mine}/files/offer`, size: 700 },
  { id: 'page', name: 'page.html', mime: 'text/html', src: `${mine}/files/page.html` },
  { id: 'notes', name: 'notes.txt', mime: 'text/plain', src: `${mine}/files/notes.txt`, size: 27 },
  { id: 'core', name: 'core.bin', src: `${mine}/files/core.bin`, size: 11 },
  { id: 'gone', name: 'gone.pdf', mime: 'application/pdf', src: `${mine}/files/gone.pdf` },
  { id: 'half', name: 'half.txt', mime: 'text/plain', src: `${mine}/half/half.txt` },
];
const pictures = [{ id: 'still', name: 'poster.jpg', mime: 'image/jpeg', src: 'poster.jpg', size: 4480, w: 320, h: 180 },
  { id: 'tour', name: 'film.mp4', mime: 'video/mp4', src: 'film.mp4', size: 50720 }, { id: 'sums', name: 'sums.xlsx', src: `${mine}/files/sums.xlsx` },
  { id: 'card', name: 'ada.vcf', mime: 'text/vcard', src: `${mine}/files/ada.vcf`, size: 86 }, { id: 'far', name: 'far.mov', mime: 'video/quicktime', progress: 0.42 }];
const places = [{ id: 'castle', lat: 52.24795, lon: 21.01528, title: 'Castle', icon: 'flag', tone: 'accent' },
  { id: 'gate', lat: 52.25246, lon: 21.01452, title: 'Gate', icon: 'warning', tone: 'danger' }];

const parts = {
  files: () => html`
    <section title="Papers"><files files=${papers}/></section>
    <section title="Pictures"><files style="grid" files=${pictures} @remove=${(e) => say(`remove ${e.id}`)}/></section>
    <section title="Told"><files style="chips" files=${papers.slice(0, 2)} @open=${(e) => say(`open ${e.id}`)}/></section>`,
  attach: () => html`
    <section title="Attach">
      <button label="Add" icon="paperclip" attach=${{ ...up, from: ['photos', 'files'] }} @uploaded=${came('add')}/>
      <button label="One picture" icon="photo" attach=${{ ...up, accept: 'image/*', multiple: false, from: ['photos'] }} @uploaded=${came('one')}/>
      <button label="Paper" icon="scan" attach=${{ ...up, from: ['scan'] }} @uploaded=${came('paper')}/>
      <field label="Note" kind="multiline" value=${note} @input=${(e) => { note = e.value; words = e.value; paint(); }}/>
      <row title="Words" detail=${words || 'none'}/>
      <button label="Reply" @tap=${() => { sheet = true; paint(); }}/>
    </section>
    ${added.length ? html`<section title="Added"><files files=${added}/></section>` : nothing}`,
  play: () => html`
    <section title="Sound">
      <player title="Bell" src=${`${mine}/files/bell.wav`} @ended=${() => say('ended')}/>
      <player title="Long" src=${`${mine}/files/long.wav`} duration=${90}/>
      <player title="Whole" src=${`${mine}/whole/long.wav`}/>
      <player title="Missing" src=${`${mine}/files/missing.wav`}/>
    </section>
    ${repeat(Array.from({ length: 24 }, (_, i) => i), (i) => i, (i) => html`<text>${`Line ${i}`}</text>`)}`,
  film: () => html`<player kind="video" title="Test card" src="film.mp4" poster="poster.jpg" w=${320} h=${180} duration=${6} @ended=${() => say('film ended')}/>`,
  map: () => html`
    <section title="Still"><map markers=${places}/></section>
    <section title="Moves"><map markers=${places} height="l" interactive @tap=${(e) => say(`place ${e.id}`)}/></section>`,
};

// a conversation: what is pasted into its composer goes up by itself
const talk = () => html`
  <screen title="Media talk" style="scroll">
    <transcript follow>${repeat([...heard].reverse(), (h) => h.id, (h) => html`<message role="assistant" text=${h.w}/>`)}</transcript>
    <composer placeholder="Message" upload=${up} @uploaded=${came('talk')} @send=${(e) => say(`sent ${e.text}`)}/>
  </screen>`;

const paint = () => {
  const at = location.hash.slice(1) || 'files';
  render(at === 'talk' ? talk() : html`
    <screen title=${`Media ${at}`} style="list">
      <section title="Heard">${heard.length ? repeat(heard.slice(0, 3), (h) => h.id, (h) => html`<text style="footnote">${h.w}</text>`) : html`<text style="footnote" tone="muted">nothing</text>`}</section>
      ${(parts[at] ?? parts.files)()}
      <sheet open=${sheet} title="Reply" @dismiss=${() => { sheet = false; paint(); }}>
        <field label="Letter" kind="multiline" value=${letter} @input=${(e) => { letter = e.value; paint(); }}/>
        <button label="Clip" icon="paperclip" attach=${{ ...up, from: ['photos'] }} @uploaded=${came('clip')}/>
      </sheet>
    </screen>`);
};
addEventListener('hashchange', paint);
paint();
