// ux-chat — a chat between people for the UI tests (XbinUxChatTests): a room
// with something for each of a finger's gestures, one of plain messages, and
// one of 500.
// Every event the tile hears is numbered and shown under the composer.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

const PEOPLE = {
  ben: { name: 'Ben Ochieng', tone: 'accent' }, chloe: { name: 'Chloé Martin', tone: 'ok' }, dara: { name: 'Dara', tone: 'warn' },
};
const EMOJIS = ['👍', '❤️', '😂', '😮', '🙏', '🌱'];
const WIDE = '```\n' + `const wide = ${JSON.stringify('x'.repeat(160))};\n` + '```';

const older = (n) => Array.from({ length: n }, (_, i) => ({
  id: `old-${i}`, by: ['ben', 'ben', 'me', 'chloe'][i % 4], text: `Earlier line ${i}`,
  reactions: i % 3 ? null : [{ emoji: '🌱', count: 1 + (i % 4), mine: i % 2 === 0 }],
}));
const rooms = {
  allotment: [
    ...older(24),
    { id: 'new', mark: 'New' },
    { id: 'code', by: 'ben', text: `Paste this:\n\n${WIDE}`, markdown: true },
    { id: 'crates', by: 'chloe', text: 'Two crates by the shed.', reactions: [{ emoji: '👍', count: 2 }] },
    { id: 'lost', by: 'me', text: 'Are you there?', status: 'failed' },
    { id: 'answer', by: 'dara', text: 'Yes, that one.', answers: { sender: 'Ben Ochieng', text: 'Earlier line 1', id: 'old-1' } },
    { id: 'plan', by: 'dara', text: 'The plan:', files: [{ name: 'beds.pdf', mime: 'application/pdf', src: 'beds.pdf' }, { name: 'seeds.csv', mime: 'text/csv', src: 'seeds.csv' }] },
    { id: 'key', by: 'dara', text: 'Who has the key on Friday?' },
  ],
  plain: Array.from({ length: 30 }, (_, i) => ({ id: `p-${i}`, by: i % 2 ? 'me' : '', plain: true, text: i === 26 ? `Code:\n\n${WIDE}` : `Plain line ${i}`, markdown: i === 26 })),
  long: older(500).flatMap((m, i) => (i % 50 ? [m] : [{ id: `day-${i}`, mark: `Page ${i / 50}` }, m])),
};

let at = null;
let heard = [];
let caret = 0;
let jump = '';
let draft = '';
let count = 0;
const hear = (what) => { heard = [...heard, `${++count}: ${what}`].slice(-3); paint(); };

const message = (m) => (m.plain ? html`<message role=${m.by === 'me' ? 'user' : 'assistant'} text=${m.text} markdown=${m.markdown || nothing}/>` : html`
  <message role=${m.by === 'me' ? 'user' : 'assistant'} avatar=${PEOPLE[m.by] ?? nothing} text=${m.text} markdown=${m.markdown ?? nothing}
           status=${m.status ?? nothing} files=${m.files ?? nothing}
           quote=${m.answers ? { sender: m.answers.sender, text: m.answers.text } : nothing}
           reactions=${m.reactions ?? nothing} emojis=${EMOJIS}
           @react=${(e) => hear(`react ${m.id} ${e.emoji}`)} @retry=${() => { m.status = 'sent'; hear(`retry ${m.id}`); }}
           @quote=${() => { jump = m.answers.id; hear(`quote ${m.id}`); }}
           @file=${m.files ? (e) => hear(`file ${m.id} ${e.index}`) : nothing}
           @reply=${() => { caret++; hear(`reply ${m.id}`); }}>
    <actions menu="press">
      <button icon="copy" copy=${m.text}>Copy</button>
      <menu label="Remind me" icon="clock">
        <button @tap=${() => hear(`remind ${m.id} tonight`)}>Tonight</button>
        <button @tap=${() => hear(`remind ${m.id} tomorrow`)}>Tomorrow</button>
      </menu>
      <divider/>
      <button role="destructive" icon="trash" @tap=${() => hear(`delete ${m.id}`)}>Delete</button>
    </actions>
  </message>`);

const TITLES = { allotment: 'Allotment', plain: 'The plain one', long: 'The long one' };
const paint = () => render(html`
  <nav @pop=${() => { at = null; jump = ''; paint(); }}>
    <screen title="Rooms" style="list">
      <section>
        ${Object.entries(TITLES).map(([k, title]) => html`<row title=${title} nav @tap=${() => { at = k; paint(); }}/>`)}
      </section>
    </screen>
    ${at ? html`<screen title=${TITLES[at]} style="scroll">
      <transcript follow scrollTo=${jump || nothing}>${repeat(rooms[at], (m) => m.id, (m) => (m.mark ? html`<separator text=${m.mark} tone="accent"/>` : message(m)))}</transcript>
      <composer value=${draft} placeholder="Message" focus=${caret ? String(caret) : nothing} hint=${heard.join('   ') || 'nothing yet'}
                @focus=${(e) => hear(`caret ${e.value}`)} @input=${(e) => { draft = e.value; paint(); }}
                @send=${(e) => { draft = ''; hear(`send ${e.value}`); }}/>
    </screen>` : nothing}
  </nav>`);

paint();
