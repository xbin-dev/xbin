// words-selected — words a person can tap and select (D419): plain text
// whose web address, mail address and phone number are links (`links`), a
// document selected across its paragraphs (`markdown` `selectable`) with the
// tile's own items over the selection (`selectionMenu`: Quote, Make a task),
// and the same on a message. A choice became a quote and a task.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

const MENU = [{ id: 'quote', label: 'Quote', icon: 'quote' }, { id: 'task', label: 'Make a task', icon: 'check-square' }];
let note = null, quote = '';
const tasks = [];

const chosen = (e) => { if (e.id === 'quote') quote = e.text; else tasks.push(e.text); paint(); };

async function load() {
  note = await selfApi('/notes/n-3');
  paint();
}

const paint = () => render(!note ? nothing : html`
  <screen title=${note.title} style="scroll">
    <text links selectionMenu=${MENU} @link=${() => {}} @selection=${chosen}>${note.contact}</text>
    <markdown source=${note.body} selectable selectionMenu=${MENU} @selection=${chosen}/>
    <message role="user" sender="Grace" text=${note.comment} links selectionMenu=${MENU} @link=${() => {}} @selection=${chosen}/>
    ${quote ? html`<text style="callout" tone="muted">${`“${quote}”`}</text>` : nothing}
    ${tasks.length ? html`<section title="Tasks">${repeat(tasks, (t) => t, (t) => html`<row icon="square" title=${t}/>`)}</section>` : nothing}
  </screen>`);

load();
