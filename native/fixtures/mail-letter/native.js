// mail-letter — an original HTML letter among native rows (canvas rev 3,
// D419): `fit` makes the island as tall as its page, so the screen scrolls
// and the letter's own table of 600 is scaled down to it; its pictures from
// the web load once the person said so (`images`); words selected in it can
// be quoted (`selectionMenu`). Under it the letter before, short, with no
// pictures asked for.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let thread = null;
const pictures = new Set(); // the letters whose pictures the person asked for
let quoted = '';

const MENU = [{ id: 'quote', label: 'Quote', icon: 'quote' }, { id: 'task', label: 'Make a task', icon: 'check-square' }];

async function load() {
  thread = await selfApi('/threads/t-81');
  paint();
}

const letter = (m) => html`
  <section>
    <row title=${m.from} subtitle=${`to ${m.to}`} detail=${m.time} icon="contact"/>
    ${m.remote && !pictures.has(m.id) ? html`
      <row title="Pictures are not loaded" icon="photo" tone="muted">
        <actions><button @tap=${() => { pictures.add(m.id); paint(); }}>Load</button></actions>
      </row>` : nothing}
    <canvas html=${m.html} fit height="l" images=${pictures.has(m.id) ? 'web' : 'none'} selectionMenu=${MENU}
      @link=${() => {}} @selection=${(e) => { quoted = e.id === 'quote' ? e.text : quoted; paint(); }}/>
  </section>`;

const paint = () => render(!thread ? nothing : html`
  <screen title=${thread.subject} subtitle=${`${thread.messages.length} messages`}>
    ${repeat(thread.messages, (m) => m.id, letter)}
    ${quoted ? html`<section title="Quoted"><text tone="muted">${quoted}</text></section>` : nothing}
  </screen>`);

load();
