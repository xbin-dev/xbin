// native/talk.js — one conversation: what people wrote on the left, the
// agent's replies on the right (the bridge's own voice), why one was not
// sent with Try again, why one was ignored. With the console running you are
// the chat platform: a composer speaks as a pretend person. Elsewhere ⋯ posts
// a test.
import { repeat } from '/vendor/xb-native.js';
import * as B from '../model/bridge.js';
import { s, set, act, said, post, load, banner, blank, can, mayWrite, html, nothing } from './ui.js';
import { retry } from './list.js';

// The console's people and places, as its page has them.
const ME = { id: 'u1', name: 'Uma' };

const item = (x) => {
  if (x.day) return can.day() ? html`<separator at=${x.day}/>` : html`<text style="caption" tone="muted">${new Date(x.day).toLocaleDateString()}</text>`;
  return html`<message role=${x.out ? 'user' : 'assistant'} text=${x.text} ?markdown=${x.out && !x.hidden} muted=${x.hidden || nothing} files=${x.files.length ? x.files : nothing} time=${x.first ? x.m.at : nothing}
      avatar=${x.out ? nothing : { name: x.by }} sender=${!x.out && x.first ? x.by : nothing} status=${x.status || nothing} links @retry=${() => retry(x.id)}>
    ${x.text && !x.hidden ? html`<actions menu="press"><button icon="copy" copy=${x.text}>Copy</button>${x.retry ? html`<button icon="refresh" @tap=${() => retry(x.id)}>Try again</button>` : nothing}</actions>` : nothing}
  </message>`;
};
const why = (x) => html`<text style="footnote" tone=${x.bad ? 'danger' : 'muted'}>${x.why}</text>`;

async function say(conv) {
  const text = s.draft.trim();
  if (!text) return;
  s.draft = '';
  if (!await act('say', () => post('/console/send', { as: ME, conversation: conv, mentioned: true, text }))) { set({ draft: text }); return; }
  await load();
}
const test = () => act('test', async () => { await post('/test', { account: s.open.account, conversation: s.open.id }); said('Posted', 'check'); await load(); }).then((ok) => { if (!ok) load(); });

export function talkScreen() {
  const o = s.open;
  const c = (s.list || []).find((x) => x.account === o.account && x.conversation.id === o.id);
  const r = c && B.row(c);
  const playing = s.st?.state?.platform === 'console';
  const conv = c ? c.conversation : { id: o.id, type: 'dm' };
  const account = (s.st?.state?.accounts || []).find((a) => a.id === o.account);
  const msgs = s.msgs || (c || !playing ? null : []);
  return html`<screen title=${r ? r.title : playing ? ME.name : 'Conversation'} subtitle=${account ? account.name : nothing} style="scroll">
    ${playing || !c || !mayWrite() ? nothing : html`<toolbar><menu icon="ellipsis" label="More"><button icon="send" ?busy=${s.busy === 'test'} @tap=${test}>Post a test</button></menu></toolbar>`}
    ${banner()}
    ${!msgs ? html`<stack gap="m">${[2, 3, 1].map((n) => html`<skeleton kind="text" lines=${n}/>`)}</stack>`
      : !msgs.length ? blank('chat', playing ? 'Say something to the agent' : 'No message kept')
      : html`<transcript follow>${repeat(B.thread(msgs).flatMap((x) => (x.why ? [x, { id: `${x.id}-why`, why: x.why, bad: x.bad }] : [x])), (x) => x.id, (x) => (x.m || x.day ? item(x) : why(x)))}</transcript>`}
    ${playing && mayWrite() ? html`<composer value=${s.draft} placeholder=${`As ${ME.name}`} focus=${`${o.id}`} style="box" busy=${s.busy === 'say'} @input=${(e) => set({ draft: e.value })} @send=${(e) => { s.draft = e.value; say(conv); }}/>` : nothing}
  </screen>`;
}
