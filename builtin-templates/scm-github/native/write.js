// native/write.js — the sheet to write in: a comment, an answer to one, an
// approval with words, what should change. What was written is kept until it
// is sent or thrown away.
import { html, native } from '/vendor/xb-native.js';
import { s, set, paint, act, comment, review } from './state.js';
import { itemKey } from '../model/inbox.js';
import { quoted } from '../model/pull.js';

const KIND = {
  comment: { title: (w) => (w.to ? `Reply to ${w.to}` : 'Comment'), button: 'Send', said: 'Said', hint: 'Write…' },
  approve: { title: () => 'Approve', button: 'Approve', said: 'Approved', hint: 'Anything to say with it?' },
  changes: { title: () => 'Ask for changes', button: 'Send', said: 'Asked for changes', hint: 'What should change?' },
};
const drafts = {};
let n = 0;

export function write(it, { kind, quote = '', replyTo = '', to = '' }) {
  const id = `${itemKey(it)} ${kind} ${replyTo}`;
  const kept = drafts[id]?.text ?? '';
  const first = quote ? quoted(quote) : '';
  set({ write: { it: { kind: it.kind, repo: it.repo, number: it.number }, kind, replyTo, to, id, n: ++n, first, text: kept ? `${kept.trimEnd()}\n\n${first}`.trimStart() : first } });
}
const dirty = (w) => w.text.trim() !== w.first.trim();
async function leave() {
  const w = s.write;
  if (!dirty(w)) { delete drafts[w.id]; set({ write: null }); return; }
  const a = await native.choose({ title: 'This is not sent yet', options: [{ id: 'keep', label: 'Keep it for later', icon: 'save' }, { id: 'bin', label: 'Delete', role: 'destructive', icon: 'trash' }], cancel: 'Go on writing' });
  if (!a) return;
  if (a === 'keep') drafts[w.id] = { text: w.text }; else delete drafts[w.id];
  set({ write: null });
}
async function send() {
  const w = s.write;
  drafts[w.id] = { text: w.text }; // until GitHub has it
  s.write = null; paint();
  const ok = await act('write', w.it, () => (w.kind === 'comment' ? comment(w.it, w.text.trim(), w.replyTo) : review(w.it, w.kind, w.text.trim())), KIND[w.kind].said);
  if (ok) delete drafts[w.id];
}

export function writing() {
  const w = s.write;
  if (!w) return html`<sheet open=${false} title="Comment"/>`;
  const k = KIND[w.kind];
  const ready = w.kind === 'approve' ? true : !!w.text.trim() && dirty(w);
  return html`
    <sheet open title=${k.title(w)} detents=${['medium', 'large']} ?hold=${dirty(w)} @attempt=${leave} @dismiss=${() => set({ write: null })}>
      <toolbar>
        <button role="plain" @tap=${leave}>Cancel</button>
        <button label=${k.button} style="filled" ?disabled=${!ready} shortcut="cmd+return" @tap=${send}/>
      </toolbar>
      <section>
        <field kind="multiline" plain format="markdown" minLines="6" maxLines="0" value=${w.text} placeholder=${k.hint} focus=${`w${w.n}`} caret="end" @input=${(e) => { w.text = e.value; paint(); }}/>
      </section>
    </sheet>`;
}
