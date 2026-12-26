// examples/email/compose.js — a letter to write, as a sheet over the inbox: people as tokens, a subject, a page that
// grows. What was typed is kept until it is sent or deleted, through a restart too.
import { html, nothing, native } from '/vendor/xb-native.js';
import { selfApi, jbody } from '/vendor/bx-kit.js';

let draft = null;    // {to: [token], typed, subject, text, first: {…} as it opened, n}
let failed = '';
let paint = () => {};
let n = 0;           // each opening its own: a new word for `focus` puts the caret in

const ADDRESS = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;
const token = ({ name, email }) => ({ id: email, text: name || email, detail: email, avatar: { name: name || email }, ...(ADDRESS.test(email) ? {} : { tone: 'danger' }) });
const keep = () => { native.store.set('draft', draft).catch(() => {}); paint(); };
const edit = (o) => { Object.assign(draft, o); keep(); };
const touched = () => ['to', 'subject', 'text'].some((k) => JSON.stringify(draft[k]) !== JSON.stringify(draft.first[k]));

// write(letter): a new letter, an answer ({to: [{name, email}], subject, text}), or the one left unfinished
export async function write(o) {
  const kept = o ? null : await native.store.get('draft');
  const first = { to: (o?.to ?? []).map(token), subject: o?.subject ?? '', text: o?.text ?? '' };
  draft = { typed: '', ...first, first, ...kept, n: `n${++n}` };
  failed = '';
  paint();
}
async function close() {
  if (touched()) {
    const what = await native.choose({ title: 'This letter is not sent', cancel: 'Keep writing',
      options: [{ id: 'keep', label: 'Save draft', icon: 'save' }, { id: 'bin', label: 'Delete draft', icon: 'trash', role: 'destructive' }] });
    if (!what) return;
    if (what === 'keep') { draft = null; paint(); return; }
  }
  draft = null;
  keep();
}
async function send() {
  const sent = draft;
  try {
    const { id } = await selfApi('/letters', jbody({ to: sent.to.map((t) => ({ name: t.text, email: t.id })), subject: sent.subject, text: sent.text }, 'POST'));
    draft = null;
    keep();
    native.haptic('success');
    native.toast({ text: 'Sent', icon: 'send', seconds: 10, undo: async () => { await selfApi(`/letters/${id}`, { method: 'DELETE' }); draft = sent; keep(); } }).catch(() => {});
  } catch (e) { failed = String(e.message ?? e); paint(); }
}

export function compose(mail, repaint) {
  paint = repaint;
  if (!draft) return html`<sheet open=${false}/>`;
  const people = new Map((mail?.letters ?? []).flatMap((l) => [l.from, ...l.to]).map((p) => [p.email, p]));
  const found = [...people.values()].filter((p) => draft.typed && !draft.to.some((t) => t.id === p.email)
    && `${p.name} ${p.email}`.toLowerCase().includes(draft.typed.toLowerCase()));
  const add = (e) => edit({ typed: '', to: [...draft.to.filter((t) => t.id !== (e.value || e.text)), token(people.get(e.value || e.text) ?? { name: e.name, email: e.value || e.text })] });
  return html`
    <sheet open detents="large" ?hold=${touched()} @attempt=${close} @dismiss=${() => { draft = null; paint(); }}>
      <screen title=${draft.subject || 'New message'}>
        <toolbar><button icon="arrow-up" style="filled" shortcut="cmd+return" ?disabled=${!draft.to.length || draft.to.some((t) => t.tone)} @tap=${send}>Send</button></toolbar>
        ${failed ? html`<notice tone="danger" title="Not sent" text=${failed}/>` : nothing}
        <tokenfield label="To" kind="email" contacts="email" value=${draft.to} query=${draft.typed} focus=${draft.to.length ? nothing : draft.n}
          suggestions=${found.map((p) => ({ value: p.email, label: p.name, detail: p.email, avatar: { name: p.name } }))}
          @input=${(e) => edit({ typed: e.value })} @add=${add} @remove=${(e) => edit({ to: draft.to.filter((t) => t.id !== e.id) })}/>
        <divider/>
        <field label="Subject" inline align="start" plain capitalize="sentences" submit="next" value=${draft.subject} @input=${(e) => edit({ subject: e.value })}/>
        <divider/>
        <field kind="multiline" plain format="markdown" minLines="8" maxLines="0" placeholder="Write…" caret="start"
          focus=${draft.to.length ? draft.n : nothing} value=${draft.text} @input=${(e) => edit({ text: e.value })}/>
      </screen>
    </sheet>`;
}
