// native.example.js — the start of a native view for the xbin app, to copy and grow. Under this name nothing loads
// it: the app opens the tile's page (index.html). When it shows what your tile does, name it native.js, and the app
// draws it instead (docs/native.md; the page stays the tile's UI in the browser).
//
// It is a list of things: a row each, a swipe that can be taken back, a form with one button, a word where there is
// nothing yet. The things live in this phone's own store; the comments say what to put there once the tile has a
// backend. Next to read: examples/email in the xbin repository, and docs/native-patterns.md.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import './card.js'; // the tile's card on the app's mobile screens

let things = null;  // [{id, title, note, at}], the newest first; null: not here yet
let draft = null;   // the open form: {id?, title, note}, and how it was when it opened
let opened = 0;

// With a backend: things = (await peekCached('/things'))?.data, paint(), then (await cachedApi('/things')).data
// (/vendor/bx-kit.js), and a notice with Try again where that fails. native.on('changed', load) hears its TileChanged.
async function load() {
  things = (await native.store.get('things')) ?? [];
  paint();
}
// With a backend: selfApi('/things', jbody(…, 'POST')) here, after the paint.
function keep(next) {
  things = next;
  paint();
  native.store.set('things', things).catch(() => {});
}
function remove(t) {                              // it can be taken back: at once, and nothing asks first
  const was = things;
  keep(things.filter((x) => x.id !== t.id));
  native.toast({ text: 'Deleted', undo: () => keep(was) }).catch(() => {});
}
const write = (t = { title: '', note: '' }) => { draft = { ...t, first: `${t.title}\n${t.note}` }; opened++; paint(); };
const edit = (o) => { Object.assign(draft, o); paint(); };
const touched = () => !!draft && `${draft.title}\n${draft.note}` !== draft.first;
function save() {
  const { id, title, note } = draft;
  draft = null;
  const t = { id: id ?? String(Date.now()), title: title.trim(), note: note.trim(), at: Date.now() };
  keep([t, ...things.filter((x) => x.id !== id)]);
}
async function leave() {                          // a swipe down on a form with something in it: ask
  if (await native.choose({ title: 'This is not saved', options: [{ id: 'drop', label: 'Discard', role: 'destructive' }], cancel: 'Keep editing' })) { draft = null; paint(); }
}

const row = (t) => html`
  <row title=${t.title} titleLines="1" subtitle=${t.note || nothing} subtitleLines="2" detailAt=${t.at} detailPlace="title" @tap=${() => write(t)}>
    <actions full menu="press"><button icon="trash" role="destructive" @tap=${() => remove(t)}>Delete</button></actions>
  </row>`;

const list = () => html`
  <screen title="Things" style="list">
    <toolbar><button icon="plus" style="filled" ?disabled=${!things} @tap=${() => write()}>New</button></toolbar>
    <list style="plain">${things ? repeat(things, (t) => t.id, row) : nothing}</list>
    ${!things ? html`<section><stack gap="l">${[1, 2, 3].map(() => html`<skeleton kind="row"/>`)}</stack></section>`
      : things.length ? nothing : html`<empty icon="list" title="Nothing here yet"><button @tap=${() => write()}>Add the first</button></empty>`}
  </screen>`;

const form = () => html`
  <sheet open=${!!draft} title=${draft?.id ? 'Edit' : 'New'} detents="fit" ?hold=${touched()} @attempt=${leave} @dismiss=${() => { draft = null; paint(); }}>
    <toolbar><button role="primary" ?disabled=${!touched() || !draft.title.trim()} @tap=${save}>Save</button></toolbar>
    ${draft ? html`<section>
      <field label="Title" value=${draft.title} focus=${`t${opened}`} submit="next" @input=${(e) => edit({ title: e.value })}/>
      <field label="Note" kind="multiline" value=${draft.note} @input=${(e) => edit({ note: e.value })}/>
    </section>` : nothing}
  </sheet>`;

const paint = () => render(html`${list()}${form()}`);

paint();   // something at once: the app draws it while the rest is on its way
load();
