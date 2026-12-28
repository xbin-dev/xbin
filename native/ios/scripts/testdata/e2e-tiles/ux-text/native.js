// Words and letters for the UI tests (XbinUxTextTests, D419): each screen
// says in its first row what the tile heard last.
//   #words   `text` and `message` `links`, `markdown` `selectable`, `selectionMenu`
//   #letter  `canvas` `fit` with an HTML letter among a list's rows
//   #page    `canvas` `fit` with a page of the tile's own
//   #edits   `edits`
//   #marks   `highlights` in a text, a document, one to select in, and a message
// Static data; an older app falls back to index.html.
import { html, render, repeat } from '/vendor/xb-native.js';

let heard = 'nothing yet', times = 0;
const hear = (what) => { heard = what; times++; paint(); };
const MENU = [{ id: 'quote', label: 'Quote', icon: 'quote' }, { id: 'task', label: 'Make a task', icon: 'check-square' }];
const selected = (e) => hear(`${e.id}: ${e.text.replace(/\n/g, ' / ')}`);
const said = () => html`<row key="heard" title=${heard} subtitle=${`heard ${times}`}/>`;

const DOC = '## What moves\n\nThe archive goes to the **new store** on Friday.\n\n1. Stop the importer.\n2. Compare the counts.\n\n> If a count is off, stop and call Ada.\n\nThen the old store is read only.';
const words = () => html`
  <screen title="Words">
    <section>${said()}</section>
    <section><text links @link=${(e) => hear(`link ${e.href}`)}>Mail ada@example.com or call +420 777 123 456.</text></section>
    <section><markdown source=${DOC} selectable selectionMenu=${MENU} @selection=${selected}/></section>
    <section><text selectionMenu=${MENU} @selection=${selected}>Plainwords here.</text></section>
  </screen>`;

const LETTER = '<html><head><style>body{margin:0;background:#ffffff}td{padding:16px 24px;font:16px/24px Helvetica;color:#1c1c22}</style></head><body>'
  + '<table width="600" cellspacing="0" style="min-height:100vh"><tr><td style="background:#1c1c22;color:#ffffff"><b>Paper and Ink</b></td></tr>'
  + '<tr><td><p id="w">Yourparcel is on its way.</p><p><a href="https://shop.example/track/77120">Track the parcel</a></p></td></tr>'
  + Array.from({ length: 12 }, (_, i) => `<tr><td style="background:${i % 2 ? '#f2f2f4' : '#ffffff'}">Line ${i + 1} of the order</td></tr>`).join('')
  + '<tr><td style="background:#1f3dff;color:#ffffff">The end of the letter</td></tr></table></body></html>';
const letter = () => html`
  <screen title="Letter">
    <section>${said()}</section>
    <section>
      <row title="Before the letter"/>
      <canvas html=${LETTER} fit height="m" selectionMenu=${MENU} @link=${(e) => hear(`link ${e.href}`)} @selection=${selected}/>
      <row title="After the letter"/>
    </section>
    <section>${repeat(Array.from({ length: 40 }, (_, i) => i + 1), (i) => i, (i) => html`<row title=${`Row ${i}`}/>`)}</section>
  </screen>`;

const page = () => html`
  <screen title="Page">
    <section><row title="Before the page"/><canvas src="page.html" fit height="m"/><row title="After the page"/></section>
  </screen>`;

const BEFORE = 'Hi Marta,\n\nthanks for the photos. We was hoping to come by next week. Is Friday after 5 ok for you?\n\nCheers\nJan';
const AFTER = 'Hi Marta,\n\nThank you for the photos. We were hoping to come by next week. Would Friday after 5 suit you?\n\nBest regards,\nJan';
let state = { decisions: [], text: BEFORE, open: -1 };
const edits = () => html`
  <screen title="Edits">
    <section><edits before=${BEFORE} after=${AFTER} decisions=${state.decisions}
      @decide=${(e) => { state = e; hear(`${e.open} open`); }}/></section>
    <section>${said()}<text>${state.text}</text></section>
  </screen>`;

const NOTES = [{ text: 'by Friday', tone: 'danger', id: 'threat', label: 'a deadline' }, { text: 'invoice' }];
const REPORT = 'The credit was **promised twice**\n\nand never booked: see [the invoice](https://example.com/2041) or `CREDIT_NOTE`.';
const FOUND = [{ text: 'promised twice and never booked', tone: 'warn', id: 'promise' }, { text: 'the invoice', tone: 'accent' }, { text: 'credit_note', tone: 'ok', id: 'code' }];
const hit = (e) => hear(`mark ${e.id}`), link = (e) => hear(`link ${e.href}`);
const marks = () => html`
  <screen title="Marks">
    <section>${said()}</section>
    <section><text highlights=${NOTES} @highlight=${hit}>Correct the invoice by Friday, or we leave.</text></section>
    <section><markdown source=${REPORT} highlights=${FOUND} @highlight=${hit} @link=${link}/></section>
    <section><markdown source=${REPORT.replace('The credit', 'Again, the credit')} selectable selectionMenu=${MENU} @selection=${selected} highlights=${FOUND} @highlight=${hit} @link=${link}/></section>
    <transcript><message role="assistant" text="Agreed: the refund goes out on Monday." highlights=${[{ text: 'on monday', tone: 'ok', id: 'date' }, { text: 'refund' }]} @highlight=${hit}/></transcript>
  </screen>`;

const paint = () => render(({ '#marks': marks, '#letter': letter, '#page': page, '#edits': edits }[location.hash] ?? words)());
addEventListener('hashchange', paint);
paint();
