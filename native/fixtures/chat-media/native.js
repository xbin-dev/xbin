// chat-media — a conversation with its files between the messages: the papers
// a question came with, a spoken answer, and a composer that uploads what is
// picked, pasted or dropped into it.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let talk = null;
let sent = [];

async function load() {
  talk = await (await xbin.fetch(`/api/${xbin.self}/talks/5`)).json();
  paint();
}

const item = (m) => (m.voice ? html`<player src=${m.voice.src} title=${m.voice.title} duration=${m.voice.seconds}/>`
  : m.files ? html`<files style=${m.style} files=${m.files}/>` : html`<message role=${m.me ? 'user' : 'assistant'} sender=${m.from} text=${m.text}/>`);

const paint = () => render(!talk ? nothing : html`
  <screen title=${talk.title} style="scroll">
    <transcript follow>${repeat(talk.items, (m) => m.id, item)}</transcript>
    <composer placeholder="Message" upload=${{ method: 'PUT', path: `/api/${xbin.self}/talks/5/files?name={name}` }} accept="image/*,.pdf"
              attachments=${sent} @uploaded=${(e) => { sent = [...sent, { id: e.response.id, name: e.name, mime: e.response.mime }]; paint(); }}
              @remove=${(e) => { sent = sent.filter((f) => f.id !== e.id); paint(); }} @send=${() => { sent = []; paint(); }}/>
  </screen>`);

load();
