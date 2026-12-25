// chat-people-old-app — a chat between people in an app from before message
// rev 4. What it lacks is soft (the picture, what a message answers, its
// reactions and status, the swipe that replies, the caret): left out, and the
// sender's name says whom it is from. The day between messages is a child
// that app's transcript doesn't know, so the tile asks first; and where no
// swipe replies, Reply is a button of the message's menu.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';

const base = `/api/${xbin.self}/rooms/allotment`;
const between = native.supports('transcript', 4); // separator, files, player, edits among the messages
let room = null;
let caret = 0;

const day = (m) => (between ? html`<separator text=${m.day}/>` : html`<text style="caption" tone="muted">${m.day}</text>`);

const message = (m) => {
  const mine = m.by === 'Ana';
  return html`
  <message role=${mine ? 'user' : 'assistant'} avatar=${mine ? nothing : { name: m.by }} sender=${mine ? nothing : m.by} text=${m.text}
           status=${m.status ?? nothing} quote=${m.quote ?? nothing} reactions=${m.reactions ?? nothing} emojis=${['👍', '❤️']}
           @react=${() => {}} @quote=${() => {}} @retry=${() => {}} @reply=${() => { caret++; paint(); }}>
    <actions menu="press">
      ${native.supports('message', 4) ? nothing : html`<button icon="reply" @tap=${() => { caret++; paint(); }}>Reply</button>`}
      <button icon="copy" copy=${m.text}>Copy</button>
    </actions>
  </message>`;
};

const paint = () => render(!room ? nothing : html`
  <screen title="Allotment" style="scroll">
    <transcript follow>${repeat(room, (m) => m.id, (m) => (m.day ? day(m) : message(m)))}</transcript>
    <composer placeholder="Message" focus=${caret ? String(caret) : nothing} @focus=${() => {}} @send=${() => {}}/>
  </screen>`);

room = await (await xbin.fetch(base)).json();
paint();
