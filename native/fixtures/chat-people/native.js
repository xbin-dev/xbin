// chat-people — a chat between people (message rev 4, D419): whom each
// message is from (a picture, else initials, shown once by the last of a
// sender's messages in a row), the day and "New" between them, what a
// message answers, reactions, what became of the person's own, and files. A
// long press opens a message's menu — reactions, Reply, the tile's own items
// with a submenu — so nothing stands by the bubbles. The script reacts,
// answers a message (the composer takes the caret), sends, sees it fail and
// tries again, opens a file and looks up what an answer refers to.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

const base = `/api/${xbin.self}/rooms/allotment`;
let room = null;
let draft = '';
let answering = null; // the message being answered
let caret = 0; // a new value puts the caret in the composer
let writing = false;
let jump = '';
let said = '';

const by = (id) => room.people[id];
const find = (id) => room.messages.find((m) => m.id === id);
const hhmm = (t) => new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(t));

async function load() {
  room = await (await xbin.fetch(base)).json();
  paint();
}

async function react(m, emoji) {
  const r = (m.reactions ||= []).find((x) => x.emoji === emoji);
  if (!r) m.reactions.push({ emoji, count: 1, mine: true });
  else { r.count += r.mine ? -1 : 1; r.mine = !r.mine; }
  paint();
  await xbin.fetch(`${base}/messages/${m.id}/reactions`, { method: 'POST', body: JSON.stringify({ emoji }) });
}

async function deliver(m) {
  m.status = 'sending';
  paint();
  const r = await xbin.fetch(`${base}/messages`, { method: 'POST', body: JSON.stringify({ text: m.text, answers: m.answers }) });
  m.status = r.ok ? 'sent' : 'failed';
  paint();
}

function send(text) {
  const m = { id: `mine-${room.messages.length}`, by: room.me, at: Date.now(), text, answers: answering?.id };
  room.messages.push(m);
  draft = ''; answering = null;
  deliver(m);
}

function reply(m) { answering = m; caret++; paint(); }

const quoteOf = (m) => { const q = m.answers && find(m.answers); return q ? { sender: by(q.by).name, text: q.text || q.files[0].name } : nothing; };

const message = (m) => {
  const mine = m.by === room.me, who = by(m.by);
  return html`
  <message role=${mine ? 'user' : 'assistant'} avatar=${mine ? nothing : who} sender=${mine || m.again ? nothing : who.name}
           time=${m.again ? nothing : hhmm(m.at)} text=${m.text} files=${m.files ?? nothing} status=${m.status ?? nothing}
           quote=${quoteOf(m)} @quote=${() => { jump = m.answers; paint(); }}
           reactions=${m.reactions?.filter((r) => r.count > 0) ?? nothing} emojis=${['👍', '❤️', '😂', '😮', '🙏', '🌱']} @react=${(e) => react(m, e.emoji)}
           @reply=${() => reply(m)} @retry=${() => deliver(m)}
           @file=${m.files ? (e) => { said = `opened ${m.files[e.index].name}`; paint(); } : nothing}>
    <actions menu="press">
      <button icon="copy" copy=${m.text}>Copy</button>
      <menu label="Remind me" icon="clock">
        <button @tap=${() => {}}>Tonight</button>
        <button @tap=${() => {}}>Tomorrow</button>
      </menu>
      ${mine ? html`<divider/><button role="destructive" icon="trash" @tap=${() => {}}>Delete</button>` : nothing}
    </actions>
  </message>`;
};

const item = (m) => {
  if (m.day) return html`<separator at=${m.day}/>`;
  if (m.mark) return html`<separator text=${m.mark} tone="accent"/>`;
  if (m.album) return html`<files style="chips" files=${m.album}/>`;
  if (m.voice) return html`<player src=${m.voice.src} title=${m.voice.title} duration=${m.voice.seconds}/>`;
  if (m.rewrite) return html`<edits before=${m.rewrite.before} after=${m.rewrite.after}/>`;
  return message(m);
};

const paint = () => render(!room ? nothing : html`
  <screen title=${room.title} subtitle=${said || `${Object.keys(room.people).length} people`} style="scroll">
    <transcript follow scrollTo=${jump || nothing}>${repeat(room.messages, (m) => m.id, item)}</transcript>
    <composer value=${draft} placeholder=${writing ? 'To everyone here' : 'Message'} focus=${caret ? String(caret) : nothing}
              context=${answering ? [{ id: 'answer', label: `To ${by(answering.by).name}`, icon: 'reply' }] : nothing}
              @remove-context=${() => { answering = null; paint(); }}
              @focus=${(e) => { writing = e.value; paint(); }}
              @input=${(e) => { draft = e.value; paint(); }} @send=${(e) => send(e.value)}/>
  </screen>`);

load();
