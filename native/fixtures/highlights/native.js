// highlights — words marked as with a highlighter (D433): a support inbox
// where every message says what was noted in it. `text` finds what is being
// searched for and the stretches a check of its own marked (`start`, `end`),
// `markdown` a passage that runs over bold and into the next paragraph, a
// list, a table and code, a `message` what was agreed. A tap on a passage
// that has an `id` says why it is marked.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let inbox = null, query = 'invoice', why = null;

const load = async () => { inbox = await selfApi('/messages'); paint(); };
const show = (e) => { why = inbox.notes[e.id]; paint(); };
// what the search found stands on top of what was noted
const marks = (m) => [...(m.notes ?? []), { text: query, tone: query === 'invoice' ? undefined : 'accent' }];

const paint = () => render(!inbox ? nothing : html`
  <screen title="To review" style="list">
    <section>
      <field kind="search" label="Search" value=${query} @input=${(e) => { query = e.value; paint(); }}/>
      ${why ? html`<notice tone=${why.tone} title=${why.title} text=${why.text} @dismiss=${() => { why = null; paint(); }}/>` : nothing}
    </section>
    <section title="Letters">
      ${repeat(inbox.letters, (m) => m.id, (m) => html`<text links=${!!m.links} highlights=${marks(m)} @highlight=${show}>${m.text}</text>`)}
      <text style="footnote" tone="muted" lines="2" highlights=${[{ text: 'last week' }]}>${inbox.foot}</text>
    </section>
    <section title="The report">
      <markdown source=${inbox.report} highlights=${inbox.reportNotes} @highlight=${show}/>
    </section>
    <transcript>
      <message role="user" text=${inbox.ask} highlights=${[{ text: 'Friday', tone: 'ok', label: 'the date' }]}/>
      <message role="assistant" markdown text=${inbox.answer} highlights=${[{ text: 'on friday', tone: 'ok', id: 'date' }, { text: 'refund', nth: 2 }]} @highlight=${show}/>
    </transcript>
  </screen>`);

load();
