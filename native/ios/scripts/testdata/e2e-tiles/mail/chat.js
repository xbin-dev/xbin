// The assistant: a chat with days, a suggested rewrite to go through change
// by change, a file that opens.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { CHAT, DRAFT, minutesAgo } from './data.js';
import { s, set, hear, paint, letters } from './state.js';

const chat = { value: '', about: null, decisions: [], messages: CHAT.map((m) => ({ ...m, at: minutesAgo(m.ago) })) };
const day = (t) => new Date(t).toDateString();

function message(m) {
  return html`
    <message key=${m.id} role=${m.role} text=${m.text} time=${m.at} links files=${m.files ?? nothing} status=${m.status ?? nothing}
        avatar=${m.role === 'assistant' ? { name: 'Mail assistant', tone: 'accent' } : nothing} quote=${m.quote ?? nothing}
        reactions=${m.mine ? [{ emoji: m.mine, count: 1, mine: true, label: 'you' }] : nothing} emojis=${m.role === 'assistant' ? ['👍', '👎', '🎉'] : nothing}
        @react=${(e) => { m.mine = m.mine === e.emoji ? null : e.emoji; hear(`react ${e.emoji}`); }} @reply=${() => { chat.about = m; paint(); }}>
      <actions menu="press">
        <button icon="copy" copy=${m.text}>Copy</button>
        <button icon="compose" @tap=${() => hear(`use ${m.id}`)}>Use in a letter</button>
      </actions>
    </message>`;
}

export function assistant() {
  let last = '';
  const rows = chat.messages.flatMap((m) => {
    const d = day(m.at);
    const out = d === last ? [] : [html`<separator key=${`d${d}`} at=${m.at}/>`];
    if (m.id === 'c4') out.push(html`<separator key="new" text="New" tone="accent"/>`);
    last = d;
    return [...out, message(m)];
  });
  return html`
    <screen title="Assistant" subtitle="Knows this mailbox">
      <transcript follow>
        ${rows}
        <edits before=${DRAFT.before} after=${DRAFT.after} decisions=${chat.decisions}
          @decide=${(e) => { chat.decisions = e.decisions; if (!e.open) hear('all decided'); else paint(); chat.result = e.text; }}/>
      </transcript>
      <composer value=${chat.value} placeholder="Ask about your mail" context=${chat.about ? [{ id: chat.about.id, label: chat.about.text.slice(0, 40), icon: 'reply' }] : nothing}
        focus=${chat.about ? chat.about.id : nothing} @remove-context=${() => { chat.about = null; paint(); }} @input=${(e) => { chat.value = e.value; paint(); }}
        @send=${(e) => { chat.messages.push({ id: `m${chat.messages.length}`, role: 'user', text: e.value, at: Date.now(), status: 'sent',
          quote: chat.about ? { sender: 'Assistant', text: chat.about.text } : undefined }); chat.value = ''; chat.about = null; paint(); }}/>
    </screen>`;
}
