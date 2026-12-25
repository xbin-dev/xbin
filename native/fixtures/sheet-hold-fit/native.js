// sheet-hold-fit — a note's sheet (D419): as tall as what it holds
// (`detents="fit"`), and one that asks before it throws a text away: while
// something is written the sheet holds, a swipe down reports `attempt`, and
// the tile's question stands in the sheet. The list behind it is empty and
// offers what to do.
import { html, render, nothing } from '/vendor/xb-native.js';

let text = '';
let open = false;
let asking = false;
const paint = () => render(html`
  <screen title="Notes">
    <empty icon="book" title="No notes yet" text="A note is a few words kept for later.">
      <button role="primary" icon="plus" @tap=${() => { open = true; paint(); }}>New note</button>
      <button @tap=${() => {}}>Import</button>
    </empty>
  </screen>
  <sheet open=${open} title="New note" detents="fit" ?hold=${text !== ''} @attempt=${() => { asking = true; paint(); }} @dismiss=${() => { open = false; paint(); }}>
    <toolbar><button role="primary" ?disabled=${!text} @tap=${() => { open = false; paint(); }}>Save</button></toolbar>
    ${asking ? html`<notice tone="warn" title="Discard this note?">
      <button role="destructive" @tap=${() => { text = ''; asking = false; open = false; paint(); }}>Discard</button>
      <button @tap=${() => { asking = false; paint(); }}>Keep writing</button>
    </notice>` : nothing}
    <field label="Note" kind="multiline" value=${text} @input=${(e) => { text = e.value; paint(); }}/>
    <text style="footnote" tone="muted">Only you see your notes.</text>
  </sheet>`);
paint();
