// files — an insurance claim: its papers as a list (one still on its way, one
// that failed), its pictures as a grid from small copies, the letter's files
// as chips, and what adds more: a button that takes pictures from the photo
// library or the camera, one that scans paper, one in the bar with every
// source. A picture pasted into the note goes the same way.
import { html, render, nothing } from '/vendor/xb-native.js';

const base = `/api/${xbin.self}/claims/88`;
let claim = null;
let note = '';
let opened = '';

async function load() {
  claim = await (await xbin.fetch(base)).json();
  paint();
}

const add = (e) => {
  claim.papers = [...claim.papers, e.response?.error ? { id: e.name, name: e.name, error: e.response.error } : e.response];
  paint();
};
const remove = (e) => { claim.papers = claim.papers.filter((f) => f.id !== e.id); paint(); };
const up = { method: 'PUT', path: `${base}/files?name={name}` };

const paint = () => render(!claim ? nothing : html`
  <screen title=${`Claim ${claim.id}`} subtitle=${claim.about} style="list">
    <toolbar><button label="Add files" icon="paperclip" attach=${{ ...up, multiple: true }} @uploaded=${add}/></toolbar>
    <section title="Papers">
      <files style="list" files=${claim.papers} @remove=${remove}/>
      <button label="Scan paper" icon="scan" attach=${{ ...up, accept: '.pdf', multiple: false, from: ['scan', 'files'] }} @uploaded=${add}/>
    </section>
    <section title="Pictures">
      <files style="grid" files=${claim.pictures} @open=${(e) => { opened = e.id; paint(); }}/>
      <button label="Add pictures" icon="photo" attach=${{ ...up, accept: 'image/*', from: ['photos', 'camera'] }} @uploaded=${add}/>
      ${opened ? html`<text style="footnote" tone="muted">${`Opened ${opened}`}</text>` : nothing}
    </section>
    <section title="Letter">
      <files style="chips" files=${claim.letter}/>
      <field label="Note" kind="multiline" value=${note} placeholder="What else they should know" @input=${(e) => { note = e.value; paint(); }}/>
    </section>
  </screen>`);

load();
